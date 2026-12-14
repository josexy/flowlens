package proxyservice

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"

	"github.com/google/uuid"
	"github.com/josexy/flowlens/internal/pkg/fs"
	"github.com/josexy/flowlens/internal/pkg/grpcwire"
	"github.com/josexy/flowlens/internal/pkg/logger"
	"github.com/josexy/flowlens/internal/pkg/protoschema"
	"google.golang.org/protobuf/proto"
)

// A client log contains application payloads. A private length prefix allows
// reuse of the conversation reader. It is never exported as captured traffic.
type grpcClientLog struct {
	mu        sync.RWMutex
	dir       string
	closed    bool
	threshold int64
	bytes     [2]int64
	memory    [2][]byte
	files     [2]*os.File
	track     grpcTrack
}

func newGRPCClientLog(threshold int64, ref protoschema.Ref) (*grpcClientLog, error) {
	root, err := fs.GetBaseStorageDir()
	if err != nil {
		return nil, err
	}
	l := &grpcClientLog{dir: filepath.Join(root, "grpc-client-cache", uuid.NewString()), threshold: threshold}
	if err = fs.EnsurePrivateDir(l.dir); err != nil {
		return nil, err
	}
	l.track.journal = newGRPCJournal(l.dir)
	l.track.info.Framed = [2]bool{true, true}
	l.track.info.Match = protoschema.Match{Ref: ref, State: protoschema.Matched}
	return l, nil
}

func (l *grpcClientLog) record(d grpcwire.Direction, payload any) error {
	msg, ok := payload.(proto.Message)
	if !ok {
		return errors.New("invalid gRPC application message")
	}
	data, err := proto.MarshalOptions{Deterministic: true}.MarshalAppend(make([]byte, 5), msg)
	if err != nil {
		return err
	}
	binary.BigEndian.PutUint32(data[1:], uint32(len(data)-5))
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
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
	if l.closed {
		return context.Canceled
	}
	n := l.bytes[d]
	if offset > uint64(n) {
		return io.ErrUnexpectedEOF
	}
	var ra io.ReaderAt = bytes.NewReader(l.memory[d])
	if l.files[d] != nil {
		ra = l.files[d]
	}
	return read(interruptibleReader{ctx, io.NewSectionReader(ra, int64(offset), n-int64(offset))}, uint64(n), false)
}

func (l *grpcClientLog) snapshot(ctx context.Context) (*GRPCSnapshot, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	snap := l.track.snapshot()
	snap.source = &grpcPayload{side: l.reader, current: func() bool { l.mu.RLock(); defer l.mu.RUnlock(); return !l.closed }}
	return snap, nil
}
func (l *grpcClientLog) close() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return
	}
	l.closed = true
	l.track.journal.close()
	for _, f := range l.files {
		if f != nil {
			f.Close()
		}
	}
	l.memory = [2][]byte{}
	if err := os.RemoveAll(l.dir); err != nil {
		logger.G().Warnf("remove gRPC client cache: %v", err)
	}
}
