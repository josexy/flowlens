package proxyservice

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/josexy/flowlens/internal/pkg/fs"
	"github.com/josexy/flowlens/internal/pkg/grpcwire"
)

func grpcFramed(m *HTTPMessage) bool {
	return m != nil && grpcwire.Codec(firstHeaderFieldValue(m.HeaderFields, "Content-Type")) != "" && !hasUnsupportedContentEncoding(strings.Join(headerValues(m.HeaderFields, "Content-Encoding"), ","))
}

// Rebuild only the selected call. Full pages are contiguous within each
// direction. Keep at most one partial page per side in memory.
func (g *GRPCSnapshot) rebuild(ctx context.Context) error {
	g.Degraded = false
	g.Count = [2]uint64{}
	g.Pending = [2]grpcwire.Pending{}
	baseDir, err := fs.GetBaseStorageDir()
	if err != nil {
		return err
	}
	j := newGRPCJournal(filepath.Join(baseDir, grpcReaderCache))
	release := g.source.release
	g.source.release = func() {
		j.close()
		if release != nil {
			release()
		}
	}
	var base [2]int64
	var last [2][]byte
	for d, m := range []*HTTPMessage{g.Entry.Request, g.Entry.Response} {
		side := grpcwire.Direction(d)
		base[d] = j.position
		g.Framed[d] = grpcFramed(m)
		if m != nil && m.Metrics != nil {
			g.Ended[d] = m.Metrics.State != HTTPMessageStatePending
		}
		var parser grpcwire.Parser
		var tail []grpcwire.Frame
		err := readRPCPrefix(ctx, g, side, func(chunk []byte) error {
			var writeErr error
			parser.Feed(chunk, func(f grpcwire.Frame) {
				if writeErr != nil {
					return
				}
				f.Direction = side
				g.Count[d]++
				tail = append(tail, f)
				if len(tail) == grpcPageRows {
					_, writeErr = j.write(encodePage(tail, g.Count[d]-grpcPageRows))
					tail = tail[:0]
				}
			})
			return writeErr
		})
		if err != nil {
			return err
		}
		g.Pending[d] = parser.Pending()
		last[d] = encodePage(tail, g.Count[d]-uint64(len(tail)))
	}
	g.readPage = func(ctx context.Context, d grpcwire.Direction, page uint64, b []byte) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if len(b) < grpcPageSize {
			copy(b, last[d])
			return nil
		}
		return j.readAt(b, base[d]+int64(page)*grpcPageSize, nil)
	}
	return nil
}

// InspectGRPC opens the current capture prefix. Resolve again on every payload
// read because a completed entry may move to spill storage while selected.
func (s *ProxyService) InspectGRPC(ctx context.Context, id, generation uint64) (*GRPCSnapshot, error) {
	snap, err := s.GRPCSnapshot(ctx, id, generation)
	if err != nil {
		return nil, err
	}
	s.captureLifecycleMu.RLock()
	ref, ok := s.resolveCaptureEntry(id)
	if !ok || generation != s.captureGeneration {
		s.captureLifecycleMu.RUnlock()
		return nil, errSpillEntryNotFound
	}
	entry, err := ref.Entry()
	s.captureLifecycleMu.RUnlock()
	if err != nil {
		return nil, err
	}
	snap.Entry = entry
	cursor := &rpcStream{open: func() (io.Reader, error) { return s.captureSpillStore().BodyReader(id) }}
	p := &grpcPayload{release: cursor.close}
	snap.source = p
	p.current = func() bool {
		s.captureLifecycleMu.RLock()
		defer s.captureLifecycleMu.RUnlock()
		_, ok := s.resolveCaptureEntry(id)
		return ok && s.captureGeneration == generation
	}
	p.side = func(ctx context.Context, d grpcwire.Direction, from uint64, read grpcReadSide) error {
		s.captureLifecycleMu.RLock()
		defer s.captureLifecycleMu.RUnlock()
		if s.captureGeneration != generation {
			return errSpillEntryNotFound
		}
		if value, ok := s.trafficBodies.Load(id); ok && s.trafficEntries.Contains(id) {
			bodies := value.(*TrafficBodies)
			mu, body := &bodies.lockReqBody, &bodies.requestBody
			if d == grpcwire.Response {
				mu, body = &bodies.lockRespBody, &bodies.responseBody
			}
			mu.RLock()
			// Append-only memory retains the immutable prefix even after a spill.
			if *body != nil && (*body).memory != nil && !(*body).diskPrefix {
				data := (*body).memory.Bytes()
				mu.RUnlock()
				if from > uint64(len(data)) {
					return io.ErrUnexpectedEOF
				}
				return read(interruptibleReader{ctx, bytes.NewReader(data[from:])}, uint64(len(data)), false)
			}
			mu.RUnlock()
			r, n, err := s.loadBodyBytesAsReader(bodies, id, d == grpcwire.Request)
			if r != nil || s.trafficEntries.Contains(id) {
				if err != nil {
					return err
				}
				return readRPCSide(ctx, r, n, from, read)
			}
		}
		if s.trafficEntries.Contains(id) {
			return readRPCSide(ctx, nil, 0, from, read)
		}
		return cursor.read(ctx, d, from, read)
	}
	if snap.Degraded {
		if err := snap.rebuild(ctx); err != nil {
			snap.Close()
			return nil, err
		}
	}
	return snap, nil
}

// OpenGRPCHistory reads only the selected entry of the saved HBIN pair. Its caller owns the
// returned snapshot and must Close it on replacement, deletion or shutdown.
func OpenGRPCHistory(ctx context.Context, dir, key string, id uint64, head, body uint32, onClose func()) (*GRPCSnapshot, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if head >= body || key == "" || filepath.Base(key) != key {
		return nil, errGRPCMessages
	}
	binPath := filepath.Join(dir, fs.GetHBinFileName(key))
	file, err := os.Open(binPath)
	if err != nil {
		return nil, err
	}
	owned := false
	defer func() {
		if !owned {
			file.Close()
		}
	}()
	st, err := file.Stat()
	if err != nil {
		return nil, err
	}
	md, err := DecodeHistoryMetadata(bufio.NewReader(interruptibleReader{ctx, file}))
	if err != nil {
		return nil, err
	}
	if md.Key != key || st.Size() <= int64(body) {
		return nil, errGRPCMessages
	}
	header := io.NewSectionReader(file, int64(head), int64(body-head))
	entry, err := DecodeTrafficEntryWithVersion(bufio.NewReader(interruptibleReader{ctx, header}), md.FormatVersion)
	if err != nil {
		return nil, err
	}
	if !IsGRPC(entry) || entry.ID != id {
		return nil, errGRPCMessages
	}
	cursor := &rpcStream{open: func() (io.Reader, error) { return io.NewSectionReader(file, int64(body), st.Size()-int64(body)), nil }}
	payload := &grpcPayload{side: cursor.read, current: func() bool {
		current, e := os.Stat(binPath)
		return e == nil && os.SameFile(current, st) && current.Size() == st.Size() && current.ModTime().Equal(st.ModTime())
	}}
	payload.release = func() {
		cursor.close()
		file.Close()
	}
	snap := &GRPCSnapshot{Entry: entry, source: payload}
	// Close owns the file from this point on, including failed rebuilds.
	owned = true
	if err := snap.rebuild(ctx); err != nil {
		snap.Close()
		return nil, err
	}
	cursor.close()
	if err := snap.check(ctx); err != nil {
		snap.Close()
		return nil, err
	}
	if onClose != nil {
		release := payload.release
		payload.release = func() { release(); onClose() }
	}
	return snap, nil
}
