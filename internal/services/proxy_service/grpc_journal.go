package proxyservice

import (
	"context"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"os"
	"sync"
	"sync/atomic"

	"github.com/josexy/flowlens/internal/pkg/fs"
	"github.com/josexy/flowlens/internal/pkg/grpcwire"
	"github.com/josexy/flowlens/internal/pkg/logger"
)

const (
	grpcPageRows   = 256
	grpcFrameBytes = 13 // byte offset, encoded length, compression flag
	grpcPageHeader = 16 // first position (zero-based), direction, CRC32
	grpcPageSize   = grpcPageHeader + grpcPageRows*grpcFrameBytes
	grpcQueuePages = (4 << 20) / grpcPageSize
)

var errGRPCMessages = errors.New("gRPC message data unavailable")

type grpcPage struct {
	done   chan struct{}
	offset int64
	err    error
}

type pageWrite struct {
	target *grpcPage
	data   []byte
	failed *atomic.Bool
}

// Only the journal worker writes complete pages. The reader that observes a
// message never waits for disk space or for a consumer of the progress event.
type grpcJournal struct {
	dir      string
	pending  chan pageWrite
	wake     sync.Once
	gate     sync.RWMutex
	closed   bool
	done     chan struct{}
	disk     sync.Mutex
	file     *os.File
	position int64
}

func newGRPCJournal(dir string) *grpcJournal {
	return &grpcJournal{dir: dir, pending: make(chan pageWrite, grpcQueuePages), done: make(chan struct{})}
}

func (j *grpcJournal) enqueue(p pageWrite) bool {
	if j == nil || j.dir == "" {
		return false
	}
	j.gate.RLock()
	defer j.gate.RUnlock()
	if j.closed {
		return false
	}
	j.wake.Do(func() { go j.run() })
	select {
	case j.pending <- p:
		return true
	default:
		return false
	}
}

func (j *grpcJournal) run() {
	defer close(j.done)
	for p := range j.pending {
		p.target.offset, p.target.err = j.write(p.data)
		if p.target.err != nil && !p.failed.Swap(true) {
			logger.G().Warnf("gRPC message page write failed: %v", p.target.err)
		}
		close(p.target.done)
	}
}

func (j *grpcJournal) write(data []byte) (int64, error) {
	j.disk.Lock()
	defer j.disk.Unlock()
	if j.file == nil {
		f, err := os.CreateTemp(j.dir, "grpc-*.pages")
		if err != nil {
			return 0, err
		}
		if err = fs.EnsurePrivateFile(f.Name()); err != nil {
			f.Close()
			os.Remove(f.Name())
			return 0, err
		}
		j.file = f
	}
	pos := j.position
	n, err := j.file.WriteAt(data, pos)
	j.position += int64(n)
	return pos, err
}

func (j *grpcJournal) readAt(data []byte, offset int64) error {
	j.disk.Lock()
	defer j.disk.Unlock()
	if j.file == nil {
		return errGRPCMessages
	}
	_, err := j.file.ReadAt(data, offset)
	return err
}

func (j *grpcJournal) erase(offset, size int64) {
	j.disk.Lock()
	defer j.disk.Unlock()
	if j.file == nil || offset < 0 {
		return
	}
	var zeros [grpcPageSize]byte
	for size > 0 {
		n, err := j.file.WriteAt(zeros[:min(size, int64(len(zeros)))], offset)
		if err != nil {
			return
		}
		size -= int64(n)
		offset += int64(n)
	}
}

func (j *grpcJournal) close() string {
	if j == nil {
		return ""
	}
	j.gate.Lock()
	if j.closed {
		j.gate.Unlock()
		return ""
	}
	j.closed = true
	close(j.pending)
	j.wake.Do(func() { close(j.done) })
	j.gate.Unlock()
	<-j.done
	j.disk.Lock()
	defer j.disk.Unlock()
	if f := j.file; f != nil {
		j.file = nil
		f.Close()
		if err := os.Remove(f.Name()); err != nil && !errors.Is(err, os.ErrNotExist) {
			logger.G().Warnf("retire gRPC journal: %v", err)
			return f.Name()
		}
	}
	return ""
}

func (p *grpcPage) read(ctx context.Context, j *grpcJournal, buf []byte) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-p.done:
	}
	if p.err != nil {
		return p.err
	}
	return j.readAt(buf, p.offset)
}

// Temporary pages belong to one side of one call and never enter history.
func encodePage(frames []grpcwire.Frame, first uint64) []byte {
	if len(frames) == 0 {
		return nil
	}
	data := make([]byte, grpcPageHeader+len(frames)*grpcFrameBytes)
	binary.BigEndian.PutUint64(data, first)
	binary.BigEndian.PutUint32(data[8:], uint32(frames[0].Direction))
	for i, f := range frames {
		dst := data[grpcPageHeader+i*grpcFrameBytes:]
		binary.BigEndian.PutUint64(dst, f.Offset)
		binary.BigEndian.PutUint32(dst[8:], f.Length)
		if f.Compressed {
			dst[12] = 1
		}
	}
	binary.BigEndian.PutUint32(data[12:], pageCRC(data))
	return data
}

func pageCRC(data []byte) uint32 {
	return crc32.Update(crc32.ChecksumIEEE(data[:12]), crc32.IEEETable, data[grpcPageHeader:])
}
