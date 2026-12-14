package proxyservice

import (
	"context"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"sync"
	"sync/atomic"

	"github.com/google/uuid"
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

// A direction occupies one contiguous file. Only its newest write needs a
// completion signal, since the single worker processes writes in FIFO order.
type grpcPage struct {
	done chan struct{}
	file uint64
	err  error
}

type pageWrite struct {
	target *grpcPage
	side   grpcwire.Direction
	offset int64
	data   []byte
	failed *atomic.Bool
}

type grpcJournal struct {
	dir        string
	next       atomic.Uint64
	pending    chan pageWrite
	wake, stop sync.Once
	gate       sync.RWMutex
	closed     bool
	done       chan struct{}

	disk    sync.Mutex
	created bool
	retired bool
	// Share at most two page writers across every call in a capture.
	writers  [2]*os.File
	ids      [2]uint64
	file     *os.File // contiguous history rebuild or spill metadata and tails
	position int64
	free     []grpcExtent
}

func newGRPCJournal(dir string) *grpcJournal {
	if dir != "" {
		dir = filepath.Join(dir, uuid.NewString())
	}
	return &grpcJournal{dir: dir, done: make(chan struct{})}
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
	j.wake.Do(func() {
		if j.pending == nil {
			j.pending = make(chan pageWrite, grpcQueuePages)
		}
		go j.run()
	})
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
		p.target.err = j.writePage(p)
		if p.target.err != nil && !p.failed.Swap(true) {
			logger.G().Warnf("gRPC message page write failed: %v", p.target.err)
		}
		close(p.target.done)
	}
}

func (j *grpcJournal) ensureDir() error {
	if j.retired {
		return errGRPCMessages
	}
	if !j.created {
		if err := openGRPCCacheDir(j.dir); err != nil {
			return err
		}
		j.created = true
	}
	return nil
}

func (j *grpcJournal) pagePath(id uint64) string {
	return filepath.Join(j.dir, strconv.FormatUint(id, 10)+".pages")
}

func (j *grpcJournal) writePage(p pageWrite) error {
	j.disk.Lock()
	defer j.disk.Unlock()
	if err := j.ensureDir(); err != nil {
		return err
	}
	d, id := p.side, p.target.file
	if j.writers[d] == nil || j.ids[d] != id {
		if f := j.writers[d]; f != nil {
			f.Close()
			j.writers[d] = nil
		}
		path := j.pagePath(id)
		flags := os.O_WRONLY
		if p.offset == 0 {
			flags |= os.O_CREATE | os.O_EXCL
		}
		f, err := os.OpenFile(path, flags, fs.PrivateFileMode)
		if err != nil {
			return err
		}
		j.writers[d], j.ids[d] = f, id
	}
	_, err := j.writers[d].WriteAt(p.data, p.offset)
	return err
}

func (j *grpcJournal) readPage(id uint64, n uint64, buf []byte) error {
	j.disk.Lock()
	defer j.disk.Unlock()
	f, err := os.Open(j.pagePath(id))
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.ReadAt(buf, int64(n)*grpcPageSize)
	return err
}

func (j *grpcJournal) removePages(id uint64) {
	if id == 0 {
		return
	}
	j.disk.Lock()
	defer j.disk.Unlock()
	for d, f := range j.writers {
		if f != nil && j.ids[d] == id {
			f.Close()
			j.writers[d] = nil
		}
	}
	if err := os.Remove(j.pagePath(id)); err != nil && !os.IsNotExist(err) {
		logger.G().Warnf("remove gRPC pages: %v", err)
	}
}

// Only spill records can be deleted individually. The free list holds
// disjoint holes between live records, never an entry for each past deletion.
type grpcExtent struct{ start, end int64 }

func (j *grpcJournal) write(data []byte) (int64, error) {
	j.disk.Lock()
	defer j.disk.Unlock()
	if j.file == nil {
		if err := j.ensureDir(); err != nil {
			return 0, err
		}
		f, err := openPrivateRPCLog(filepath.Join(j.dir, "index.pages"))
		if err != nil {
			return 0, err
		}
		j.file = f
	}
	size := int64(len(data))
	for i, region := range j.free {
		if region.end-region.start < size {
			continue
		}
		if _, err := j.file.WriteAt(data, region.start); err != nil {
			return 0, err
		}
		j.free[i].start += size
		if j.free[i].start == region.end {
			j.free = slices.Delete(j.free, i, i+1)
		}
		return region.start, nil
	}
	pos := j.position
	if _, err := j.file.WriteAt(data, pos); err != nil {
		return 0, err
	}
	j.position += size
	return pos, nil
}

func (j *grpcJournal) readAt(data []byte, offset int64, record *grpcExtent) error {
	j.disk.Lock()
	defer j.disk.Unlock()
	if j.file == nil {
		return errGRPCMessages
	}
	if record != nil {
		// An old snapshot must never read a different call after slot reuse.
		if record.end == 0 || offset < 0 || offset+int64(len(data)) > record.end-record.start {
			return errGRPCMessages
		}
		offset += record.start
	}
	_, err := j.file.ReadAt(data, offset)
	return err
}

func (j *grpcJournal) erase(record *grpcExtent) {
	j.disk.Lock()
	defer j.disk.Unlock()
	if j.file == nil || record == nil || record.end == 0 {
		return
	}
	region := *record
	end := record.end
	record.end = 0
	i := sort.Search(len(j.free), func(i int) bool { return j.free[i].start > region.start })
	if i > 0 && j.free[i-1].end == region.start {
		i--
		region.start = j.free[i].start
		j.free = slices.Delete(j.free, i, i+1)
	}
	if i < len(j.free) && j.free[i].start == region.end {
		region.end = j.free[i].end
		j.free = slices.Delete(j.free, i, i+1)
	}
	if region.end == j.position && j.file.Truncate(region.start) == nil {
		j.position = region.start
		return
	}
	j.free = slices.Insert(j.free, i, region)
	var zeros [grpcPageSize]byte
	for pos := record.start; pos < end; {
		n, err := j.file.WriteAt(zeros[:min(end-pos, int64(len(zeros)))], pos)
		if err != nil {
			return
		}
		pos += int64(n)
	}
}

// finish drains the writer without destroying readable result files.
func (j *grpcJournal) finish() {
	j.stop.Do(func() {
		j.gate.Lock()
		j.closed = true
		j.wake.Do(func() { close(j.done) })
		if j.pending != nil {
			close(j.pending)
		}
		j.gate.Unlock()
		<-j.done
		j.pending = nil
		j.disk.Lock()
		defer j.disk.Unlock()
		for d, f := range j.writers {
			if f != nil {
				f.Close()
				j.writers[d] = nil
			}
		}
	})
}

func (j *grpcJournal) close() string {
	if j == nil {
		return ""
	}
	j.finish()
	j.disk.Lock()
	defer j.disk.Unlock()
	j.retired = true
	if j.file != nil {
		j.file.Close()
		j.file = nil
	}
	j.free = nil
	if j.created {
		if err := removeGRPCCacheDir(j.dir); err != nil {
			logger.G().Warnf("retire gRPC journal: %v", err)
			return j.dir
		}
		j.created = false
	}
	return ""
}

func (p *grpcPage) read(ctx context.Context, j *grpcJournal, n uint64, buf []byte) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-p.done:
	}
	if p.err != nil {
		return p.err
	}
	return j.readPage(p.file, n, buf)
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
