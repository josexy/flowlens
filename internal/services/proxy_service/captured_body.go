package proxyservice

import (
	"bytes"
	"io"
	"unicode/utf8"

	bodycache "github.com/josexy/flowlens/internal/pkg/body_cache"
	"github.com/josexy/flowlens/internal/pkg/logger"
)

// capturedBody owns the storage for one request or response body.
//
// The normal lifecycle is:
//  1. start with memory buffer;
//  2. once the next chunk would exceed threshold, create a body-cache writer;
//  3. write the already buffered bytes to disk first, then the new chunk;
//  4. release the memory buffer and stream later chunks directly to disk;
//  5. Close commits the tmp cache file so readers can open it.
//
// On a disk error, keep the written prefix on disk and only buffer the
// unwritten tail. Retry spooling as data arrives without dropping bytes.
//
// Once closed, the bytes of the memory buffer never change: Write returns
// early, Abort only drops the reference, and nothing outside this file reaches
// the buffer. Reader therefore shares them read-only with every reader, which
// must not modify them.
type capturedBody struct {
	// onStored advances the observation watermark before releasing this side's lock.
	onStored  func([]byte)
	flowID    uint64
	kind      string
	threshold int64
	cache     *bodycache.BodyCache
	// memory is non-nil while the body is still below the threshold, or when
	// disk spooling has failed and we deliberately fall back to memory.
	memory *bytes.Buffer
	// writer is non-nil after the body crosses the threshold and subsequent
	// chunks are being streamed directly to body cache.
	writer       *bodycache.BodyCacheWriter
	diskPrefix   bool
	retryAt      int
	closed       bool
	utf8Valid    bool
	utf8Pending  [utf8.UTFMax]byte
	utf8PendingN int
}

func newCapturedBody(flowID uint64, kind string, threshold int64, cache *bodycache.BodyCache) *capturedBody {
	return &capturedBody{
		flowID:    flowID,
		kind:      kind,
		threshold: threshold,
		cache:     cache,
		memory:    new(bytes.Buffer),
		utf8Valid: true,
	}
}

// Write appends a decoded body chunk to the active storage.
//
// It is called under TrafficBodies' request/response lock, so capturedBody does
// not carry its own mutex. Keeping locking outside avoids mixing request and
// response lock order with body-cache cleanup locks.
func (b *capturedBody) Write(p []byte) {
	if b == nil || b.closed || len(p) == 0 {
		return
	}
	if b.onStored != nil {
		defer b.onStored(p)
	}
	b.observeUTF8(p)

	if b.memory != nil {
		size := b.memory.Len() + len(p)
		if b.cache == nil || b.threshold <= 0 || b.retryAt == 0 && int64(size) <= b.threshold || size < b.retryAt {
			b.memory.Write(p)
			return
		}
		if b.writer == nil {
			writer, err := b.cache.Writer(b.flowID, b.kind)
			if err != nil {
				logger.G().Warnf("[%d] body cache stream open failed: %v", b.flowID, err)
				b.memory.Write(p)
				b.deferRetry()
				return
			}
			b.writer, b.diskPrefix = writer, true
		}
		if !b.flushTail() {
			b.memory.Write(p)
			b.deferRetry()
			return
		}
	}
	if b.writer == nil {
		return
	}
	if n, err := b.writer.Write(p); err != nil {
		logger.G().Warnf("[%d] body cache stream write failed: %v", b.flowID, err)
		b.memory = new(bytes.Buffer)
		b.memory.Write(p[n:])
		b.deferRetry()
	}
}

// Retry after another MiB, not on every small network read during a disk outage.
func (b *capturedBody) deferRetry() {
	b.retryAt = b.memory.Len() + (1 << 20)
}

func (b *capturedBody) flushTail() bool {
	if b.memory == nil {
		return true
	}
	n, err := b.writer.Write(b.memory.Bytes())
	if err != nil {
		// A gRPC reader may still hold an immutable view of the old prefix.
		if n > 0 {
			b.memory = bytes.NewBuffer(bytes.Clone(b.memory.Bytes()[n:]))
		}
		logger.G().Warnf("[%d] body cache stream flush failed: %v", b.flowID, err)
		return false
	}
	b.memory = nil
	return true
}

func (b *capturedBody) UTF8Valid() bool {
	return b == nil || b.utf8Valid && b.utf8PendingN == 0
}

func (b *capturedBody) observeUTF8(data []byte) {
	if !b.utf8Valid {
		return
	}
	if b.utf8PendingN == 0 && utf8.Valid(data) {
		return
	}
	if b.utf8PendingN > 0 {
		for len(data) > 0 && !utf8.FullRune(b.utf8Pending[:b.utf8PendingN]) {
			b.utf8Pending[b.utf8PendingN] = data[0]
			b.utf8PendingN++
			data = data[1:]
		}
		if !utf8.FullRune(b.utf8Pending[:b.utf8PendingN]) {
			return
		}
		if runeValue, size := utf8.DecodeRune(b.utf8Pending[:b.utf8PendingN]); runeValue == utf8.RuneError && size == 1 {
			b.utf8Valid = false
			return
		}
		b.utf8PendingN = 0
	}
	for len(data) > 0 {
		if data[0] < utf8.RuneSelf {
			data = data[1:]
			continue
		}
		if !utf8.FullRune(data) {
			b.utf8PendingN = copy(b.utf8Pending[:], data)
			return
		}
		runeValue, size := utf8.DecodeRune(data)
		if runeValue == utf8.RuneError && size == 1 {
			b.utf8Valid = false
			return
		}
		data = data[size:]
	}
}

// Reader opens a read handle for the captured body.
//
// A closed body held in memory is shared without copying; one still arriving
// is copied, so the reader keeps the bytes received when it was opened.
//
// The bool result tells callers whether the reader is backed by body cache. A
// cache-backed reader must keep ProxyService.bodyCacheMu held until Close, so
// cache cleanup cannot remove the file while it is being read.
func (b *capturedBody) Reader() (io.ReadCloser, int64, bool, error) {
	if b == nil {
		return nil, 0, false, nil
	}
	var data []byte
	if b.memory != nil {
		data = b.memory.Bytes()
		if !b.closed {
			data = bytes.Clone(data)
		}
		if !b.diskPrefix {
			return io.NopCloser(bytes.NewReader(data)), int64(len(data)), false, nil
		}
	}
	var reader io.ReadCloser
	var size int64
	var err error
	if b.writer != nil {
		reader, size, err = b.writer.SnapshotReader()
	} else if b.cache != nil && b.cache.Has(b.flowID, b.kind) {
		reader, size, err = b.cache.Reader(b.flowID, b.kind)
	} else {
		return nil, 0, false, nil
	}
	if err != nil {
		return nil, 0, false, err
	}
	if len(data) > 0 {
		reader = struct {
			io.Reader
			io.Closer
		}{io.MultiReader(reader, bytes.NewReader(data)), reader}
		size += int64(len(data))
	}
	return reader, size, true, nil
}

// Close finalizes capture after EOF or reader close.
func (b *capturedBody) Close() {
	if b == nil || b.closed {
		return
	}
	b.closed = true
	b.onStored = nil
	if b.utf8PendingN != 0 {
		b.utf8Valid = false
	}
	if b.writer == nil {
		return
	}
	b.flushTail()
	// Close commits the tmp body file. If commit fails, BodyCacheWriter keeps a
	// preserved tmp entry readable so callers do not silently lose the body.
	if err := b.writer.Close(); err != nil {
		logger.G().Warnf("[%d] body cache stream close failed: %v", b.flowID, err)
	}
	b.writer = nil
}

// Abort discards any partial capture for a deleted/cleared traffic entry.
func (b *capturedBody) Abort() {
	if b == nil || b.closed {
		return
	}
	b.closed = true
	b.onStored = nil
	// Abort is used when a traffic entry is deleted/cleared before normal EOF.
	// In that case partial cached bytes should not remain visible.
	if b.writer != nil {
		b.writer.Abort()
		b.writer = nil
	}
	b.memory = nil
}
