package proxyservice

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/josexy/flowlens/internal/pkg/compresspool"
	"github.com/josexy/flowlens/internal/pkg/grpcwire"
	"github.com/klauspost/compress/zstd"
)

// grpcReadSide receives a borrowed reader starting at the requested offset,
// the full size of this direction, and whether its body is unavailable.
type grpcReadSide func(io.Reader, uint64, bool) error
type grpcPayload struct {
	mu      sync.Mutex
	closed  atomic.Bool
	side    func(context.Context, grpcwire.Direction, uint64, grpcReadSide) error
	current func() bool
	release func()
}

func (g *GRPCSnapshot) Close() {
	if g == nil || g.source == nil {
		return
	}
	p := g.source
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed.Swap(true) {
		return
	}
	grpcRanges.drop(p)
	if p.release != nil {
		p.release()
	}
	p.side, p.release = nil, nil
}

func (g *GRPCSnapshot) check(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if p := g.source; p != nil && (p.closed.Load() || p.current != nil && !p.current()) {
		return errGRPCMessages
	}
	return nil
}

type cachedFrame struct {
	source *grpcPayload
	frame  grpcwire.Frame
	data   []byte
}
type rpcRanges struct {
	mu    sync.Mutex
	used  int
	items []cachedFrame
}

var grpcRanges rpcRanges

func (c *rpcRanges) get(p *grpcPayload, f grpcwire.Frame) []byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i, v := range c.items {
		if v.source == p && v.frame == f {
			c.items = append(slices.Delete(c.items, i, i+1), v)
			return v.data
		}
	}
	return nil
}
func (c *rpcRanges) put(v cachedFrame) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.items = append(c.items, v)
	c.used += cap(v.data)
	for c.used > 32<<20 || len(c.items) > 512 {
		c.used -= cap(c.items[0].data)
		c.items = slices.Delete(c.items, 0, 1)
	}
}
func (c *rpcRanges) drop(p *grpcPayload) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.items = slices.DeleteFunc(c.items, func(v cachedFrame) bool {
		if v.source != p {
			return false
		}
		c.used -= cap(v.data)
		return true
	})
}

// ReadFrame returns the five original prefix bytes and encoded payload.
func (g *GRPCSnapshot) ReadFrame(ctx context.Context, f grpcwire.Frame) ([]byte, error) {
	if f.Length > grpcwire.PreviewLimit {
		return nil, grpcwire.ErrTooLarge
	}
	var buf bytes.Buffer
	if err := g.frame(ctx, f, &buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
func (g *GRPCSnapshot) WriteFrame(ctx context.Context, f grpcwire.Frame, out io.Writer) error {
	return g.frame(ctx, f, out)
}
func (g *GRPCSnapshot) frame(ctx context.Context, f grpcwire.Frame, out io.Writer) error {
	p := g.source
	if p == nil || f.Direction > 1 || f.End() < f.Offset || f.End() > g.Bytes[f.Direction] || g.Unavailable[f.Direction] {
		return errGRPCMessages
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := g.check(ctx); err != nil {
		return err
	}
	if data := grpcRanges.get(p, f); data != nil {
		_, err := out.Write(data)
		return err
	}
	return p.side(ctx, f.Direction, f.Offset, func(r io.Reader, n uint64, missing bool) error {
		if missing || n < f.End() {
			return io.ErrUnexpectedEOF
		}
		var prefix [grpcwire.PrefixSize]byte
		if _, err := io.ReadFull(r, prefix[:]); err != nil {
			return err
		}
		if err := f.CheckPrefix(prefix[:]); err != nil {
			return err
		}
		if _, err := out.Write(prefix[:]); err != nil {
			return err
		}
		if _, err := io.CopyN(out, interruptibleReader{ctx, r}, int64(f.Length)); err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if b, ok := out.(*bytes.Buffer); ok && b.Len() == int(f.Length)+5 && f.Length <= grpcwire.PreviewLimit {
			grpcRanges.put(cachedFrame{p, f, bytes.Clone(b.Bytes())})
		}
		return nil
	})
}

// The shared HBIN body is a single zstd stream. Retain the decoder between
// forward reads. Requests for an earlier, evicted range reopen the stream.
type rpcStream struct {
	open      func() (io.Reader, error)
	src       interruptibleReader
	decoder   *zstd.Decoder
	sideID    grpcwire.Direction
	n         uint64
	missing   bool
	remaining io.LimitedReader
}

func (s *rpcStream) close() {
	if s.decoder != nil {
		compresspool.ReleaseZstdDecoder(s.decoder)
		s.decoder = nil
	}
	s.remaining = io.LimitedReader{}
	s.src = interruptibleReader{}
}
func (s *rpcStream) next() error {
	var b [5]byte
	if _, err := io.ReadFull(s.decoder, b[:]); err != nil {
		return err
	}
	if b[0] > 2 {
		return errGRPCMessages
	}
	s.n = uint64(binary.BigEndian.Uint32(b[1:]))
	s.missing = b[0] == 2
	s.remaining = io.LimitedReader{R: s.decoder, N: int64(s.n)}
	return nil
}
func (s *rpcStream) read(ctx context.Context, d grpcwire.Direction, from uint64, fn grpcReadSide) (err error) {
	defer func() {
		if err != nil {
			s.close()
		}
	}()
	if s.decoder == nil || d < s.sideID || d == s.sideID && from < s.n-uint64(s.remaining.N) {
		s.close()
		input, err := s.open()
		if err != nil {
			return err
		}
		var n uint32
		if err := binary.Read(input, binary.BigEndian, &n); err != nil {
			return err
		}
		s.src = interruptibleReader{ctx, io.LimitReader(input, int64(n))}
		s.decoder, err = compresspool.AcquireZstdDecoder(&s.src)
		if err != nil {
			return err
		}
		s.sideID = 0
		if err = s.next(); err != nil {
			return err
		}
	}
	s.src.ctx = ctx
	skip := func(n int64) error {
		_, err := io.CopyN(io.Discard, interruptibleReader{ctx, &s.remaining}, n)
		return err
	}
	if d != s.sideID {
		if err = skip(s.remaining.N); err != nil {
			return err
		}
		s.sideID = d
		if err = s.next(); err != nil {
			return err
		}
	}
	if from > s.n {
		return io.ErrUnexpectedEOF
	}
	if err = skip(int64(from) - int64(s.n) + s.remaining.N); err != nil {
		return err
	}
	return fn(interruptibleReader{ctx, &s.remaining}, s.n, s.missing)
}

func readRPCSide(ctx context.Context, r io.ReadCloser, size int64, from uint64, fn grpcReadSide) error {
	if r == nil {
		return fn(bytes.NewReader(nil), 0, true)
	}
	defer r.Close()
	if size < 0 || from > uint64(size) {
		return io.ErrUnexpectedEOF
	}
	if shared, ok := r.(*bodyCacheReadCloser); ok {
		r = shared.ReadCloser
	}
	if ra, ok := r.(io.ReaderAt); ok {
		return fn(interruptibleReader{ctx, io.NewSectionReader(ra, int64(from), size-int64(from))}, uint64(size), false)
	}
	if _, err := io.CopyN(io.Discard, interruptibleReader{ctx, r}, int64(from)); err != nil {
		return err
	}
	return fn(interruptibleReader{ctx, r}, uint64(size), false)
}

func readRPCPrefix(ctx context.Context, g *GRPCSnapshot, d grpcwire.Direction, consume func([]byte) error) error {
	return g.source.side(ctx, d, 0, func(r io.Reader, n uint64, missing bool) error {
		if g.Bytes[d] > 0 {
			n = min(n, g.Bytes[d])
		}
		g.Bytes[d] = n
		g.Unavailable[d] = missing
		if missing || !g.Framed[d] {
			return nil
		}
		var buf [32 << 10]byte
		for n > 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
			k, err := io.ReadFull(r, buf[:min(uint64(len(buf)), n)])
			if err != nil {
				return err
			}
			if err = consume(buf[:k]); err != nil {
				return err
			}
			n -= uint64(k)
		}
		return nil
	})
}

// SaveFrame replaces the chosen destination only after all original bytes
// have been checked and written. Oversized previews can still be exported.
func (g *GRPCSnapshot) SaveFrame(ctx context.Context, f grpcwire.Frame, path string) error {
	out, err := os.CreateTemp(filepath.Dir(path), ".flowlens-frame-*")
	if err != nil {
		return err
	}
	defer os.Remove(out.Name())
	err = g.WriteFrame(ctx, f, out)
	if err == nil {
		err = out.Sync()
	}
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	return atomicReplaceHARFile(out.Name(), path)
}
