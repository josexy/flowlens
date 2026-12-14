package proxyservice

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"hash/crc32"

	"github.com/josexy/flowlens/internal/pkg/grpcwire"
	"github.com/josexy/flowlens/internal/pkg/logger"
)

const grpcMetaMax = 64 << 10

// Spill keeps the file numbers of the two full-page streams. Metadata
// and the final partial pages share a session file, even for unary calls.
type grpcSeal struct {
	record *grpcExtent
	meta   uint32
	files  [2]uint64
	tail   [2]uint32
}

func (g *grpcCapture) seal(id uint64, snapshot *GRPCSnapshot) {
	g.mu.Lock()
	call := g.calls[id]
	g.mu.Unlock()
	if call == nil {
		return
	}
	sealed, err := call.seal(snapshot)
	if err != nil {
		logger.G().Warnf("gRPC %d could not retain message pages during spill: %v", id, err)
		call.retire()
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.calls[id] != call {
		return
	}
	delete(g.calls, id)
	if g.sealed == nil {
		g.sealed = make(map[uint64]grpcSeal)
	}
	g.sealed[id] = sealed
}

func (c *grpcTrack) seal(s *GRPCSnapshot) (grpcSeal, error) {
	if s.Degraded {
		return grpcSeal{}, errGRPCMessages
	}
	meta, err := json.Marshal(s.GRPCInfo)
	if err != nil || len(meta) > grpcMetaMax {
		return grpcSeal{}, errGRPCMessages
	}
	meta = binary.BigEndian.AppendUint32(meta, crc32.ChecksumIEEE(meta))
	// A body hold must settle before the spill batch can reach this point.
	c.mu.Lock()
	last, j := c.last, c.journal
	var tails [2][]byte
	for d := range last {
		tails[d] = encodePage(c.tail[d], c.info.Count[d]-uint64(len(c.tail[d])))
	}
	c.mu.Unlock()
	if j == nil {
		return grpcSeal{}, errGRPCMessages
	}
	ref := grpcSeal{meta: uint32(len(meta))}
	for d, p := range last {
		ref.tail[d] = uint32(len(tails[d]))
		if p != nil {
			<-p.done
			if p.err != nil {
				return grpcSeal{}, p.err
			}
			ref.files[d] = p.file
		}
	}
	if c.failed.Load() {
		return grpcSeal{}, errGRPCMessages
	}
	data := append(append(meta, tails[0]...), tails[1]...)
	offset, err := j.write(data)
	if err != nil {
		return grpcSeal{}, err
	}
	ref.record = &grpcExtent{offset, offset + int64(len(data))}
	return ref, nil
}

func (s grpcSeal) erase(j *grpcJournal) {
	if s.meta == 0 {
		return
	}
	for _, file := range s.files {
		j.removePages(file)
	}
	j.erase(s.record)
}

func (s grpcSeal) snapshot(j *grpcJournal) *GRPCSnapshot {
	snap := &GRPCSnapshot{GRPCInfo: GRPCInfo{Degraded: true}}
	if s.meta <= 4 || s.meta > grpcMetaMax+4 || j == nil {
		return snap
	}
	data := make([]byte, s.meta)
	meta := data[:len(data)-4]
	if j.readAt(data, 0, s.record) != nil || crc32.ChecksumIEEE(meta) != binary.BigEndian.Uint32(data[len(meta):]) || json.Unmarshal(meta, &snap.GRPCInfo) != nil {
		snap.Degraded = true
		return snap
	}
	counts := snap.Count
	snap.readPage = func(ctx context.Context, d grpcwire.Direction, n uint64, buf []byte) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if n < counts[d]/grpcPageRows {
			return j.readPage(s.files[d], n, buf)
		}
		pos := int64(s.meta)
		if d == grpcwire.Response {
			pos += int64(s.tail[0])
		}
		return j.readAt(buf, pos, s.record)
	}
	return snap
}
