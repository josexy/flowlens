package proxyservice

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/google/uuid"
	"github.com/josexy/flowlens/internal/pkg/fs"
	"github.com/josexy/flowlens/internal/pkg/grpcwire"
	"github.com/josexy/flowlens/internal/pkg/logger"
	"github.com/josexy/flowlens/internal/pkg/protoschema"
)

// A client log contains application payloads. A private length prefix allows
// reuse of the conversation reader. It is never exported as captured traffic.
type grpcClientLog struct {
	mu               sync.RWMutex
	dir              string
	closed, finished bool
	disposed         atomic.Bool
	threshold        int64
	bytes            [2]int64
	memory           [2][]byte
	files            [2]*os.File
	track            grpcTrack
}

func newGRPCClientLog(threshold int64, ref protoschema.Ref) (*grpcClientLog, error) {
	root, err := fs.GetBaseStorageDir()
	if err != nil {
		return nil, err
	}
	l := &grpcClientLog{dir: filepath.Join(root, grpcClientCache, uuid.NewString()), threshold: threshold}
	if err = openGRPCCacheDir(l.dir); err != nil {
		return nil, err
	}
	l.track.journal = newGRPCJournal(l.dir)
	l.track.info.Framed = [2]bool{true, true}
	l.track.info.Match = protoschema.Match{Ref: ref, State: protoschema.Matched}
	return l, nil
}

func (l *grpcClientLog) record(d grpcwire.Direction, payload any) error {
	msg, ok := payload.(*grpcMessage)
	if !ok {
		return errors.New("invalid gRPC application message")
	}
	data := msg.frame
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed || l.finished {
		return context.Canceled
	}
	start := l.bytes[d]
	if l.files[d] == nil && start+int64(len(data)) > l.threshold {
		f, err := openPrivateRPCLog(filepath.Join(l.dir, fmt.Sprintf("%d.body", d)))
		if err != nil {
			return err
		}
		l.files[d] = f
		if _, err = f.Write(l.memory[d]); err != nil {
			return err
		}
		l.memory[d] = nil
	}
	if f := l.files[d]; f != nil {
		if _, err := f.Write(data); err != nil {
			return err
		}
	} else {
		l.memory[d] = append(l.memory[d], data...)
	}
	l.bytes[d] += int64(len(data))
	l.track.observe(d, start, data)
	if l.track.failed.Load() {
		return errGRPCMessages
	}
	return nil
}
func openPrivateRPCLog(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, fs.PrivateFileMode)
}
func (l *grpcClientLog) reader(ctx context.Context, d grpcwire.Direction, offset uint64, read grpcReadSide) error {
	l.mu.RLock()
	defer l.mu.RUnlock()
	if l.closed || l.disposed.Load() {
		return context.Canceled
	}
	n := l.bytes[d]
	if offset > uint64(n) {
		return io.ErrUnexpectedEOF
	}
	var ra io.ReaderAt = bytes.NewReader(l.memory[d])
	if l.files[d] != nil {
		ra = l.files[d]
	} else if l.finished && n > 0 && l.memory[d] == nil {
		f, err := os.Open(filepath.Join(l.dir, fmt.Sprintf("%d.body", d)))
		if err != nil {
			return err
		}
		defer f.Close()
		ra = f
	}
	return read(interruptibleReader{ctx, io.NewSectionReader(ra, int64(offset), n-int64(offset))}, uint64(n), false)
}

func (l *grpcClientLog) snapshot(ctx context.Context) (*GRPCSnapshot, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if l.disposed.Load() {
		return nil, context.Canceled
	}
	snap := l.track.snapshot()
	snap.source = &grpcPayload{side: l.reader, current: func() bool { return !l.disposed.Load() }}
	return snap, nil
}

// finish turns the log into an immutable result. Readers opened before
// completion can also reopen its files after the writer handles are gone.
func (l *grpcClientLog) finish() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.finished || l.closed {
		return nil
	}
	l.finished = true
	l.track.journal.finish()
	var err error
	for side, f := range l.files {
		if f != nil {
			err = errors.Join(err, f.Close())
			l.files[side] = nil
		}
	}
	l.track.mu.Lock()
	l.track.info.Ended = [2]bool{true, true}
	for i, tail := range l.track.tail {
		l.track.tail[i] = slices.Clone(tail)
	}
	l.track.mu.Unlock()
	if l.track.failed.Load() {
		err = errors.Join(err, errGRPCMessages)
	}
	return err
}

func (l *grpcClientLog) close() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return
	}
	l.closed = true
	l.disposed.Store(true)
	j, _ := l.track.detach()
	j.close()
	for _, f := range l.files {
		if f != nil {
			f.Close()
		}
	}
	l.memory = [2][]byte{}
	if err := removeGRPCCacheDir(l.dir); err != nil {
		logger.G().Warnf("remove gRPC client cache: %v", err)
	}
}
