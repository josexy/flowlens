package proxyservice

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"hash/crc32"
	"io"

	"github.com/josexy/flowlens/internal/pkg/grpcwire"
	"github.com/josexy/flowlens/internal/pkg/logger"
)

const grpcMetaMax = 64 << 10

// Spill keeps a small locator. The session journal holds metadata, two
// consecutive page-offset tables and the two final partial pages.
type grpcSeal struct {
	offset      int64
	meta        uint32
	pages, tail [2]uint32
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
	if c.journal == nil || s.Degraded {
		return grpcSeal{}, errGRPCMessages
	}
	meta, err := json.Marshal(s.GRPCInfo)
	if err != nil || len(meta) > grpcMetaMax {
		return grpcSeal{}, errGRPCMessages
	}
	meta = binary.BigEndian.AppendUint32(meta, crc32.ChecksumIEEE(meta))
	// A body hold must settle before the spill batch can reach this point.
	c.mu.Lock()
	pages := c.pages
	var tails [2][]byte
	for d := range pages {
		tails[d] = encodePage(c.tail[d], uint64(len(pages[d]))*grpcPageRows)
	}
	c.mu.Unlock()
	ref := grpcSeal{meta: uint32(len(meta))}
	for d, side := range pages {
		ref.pages[d] = uint32(len(side))
		ref.tail[d] = uint32(len(tails[d]))
		for _, p := range side {
			<-p.done
			if p.err != nil {
				return grpcSeal{}, p.err
			}
			meta = binary.BigEndian.AppendUint64(meta, uint64(p.offset))
		}
	}
	ref.offset, err = c.journal.write(append(append(meta, tails[0]...), tails[1]...))
	if err != nil {
		return grpcSeal{}, err
	}
	return ref, nil
}

func (s grpcSeal) tailStart() int64 {
	return s.offset + int64(s.meta) + int64(s.pages[0]+s.pages[1])*8
}

func (s grpcSeal) pageOffset(j *grpcJournal, side grpcwire.Direction, n uint64) (int64, error) {
	if n == uint64(s.pages[side]) && s.tail[side] != 0 {
		start := s.tailStart()
		if side == grpcwire.Response {
			start += int64(s.tail[0])
		}
		return start, nil
	}
	if n >= uint64(s.pages[side]) {
		return 0, io.EOF
	}
	if side == grpcwire.Response {
		n += uint64(s.pages[0])
	}
	var ptr [8]byte
	if err := j.readAt(ptr[:], s.offset+int64(s.meta)+int64(n)*8); err != nil {
		return 0, err
	}
	off := int64(binary.BigEndian.Uint64(ptr[:]))
	if off < 0 || off > s.offset-grpcPageSize {
		return 0, errGRPCMessages
	}
	return off, nil
}

func (s grpcSeal) erase(j *grpcJournal) {
	if s.meta == 0 {
		return
	}
	for d, count := range s.pages {
		for i := range count {
			if offset, err := s.pageOffset(j, grpcwire.Direction(d), uint64(i)); err == nil {
				j.erase(offset, grpcPageSize)
			}
		}
	}
	j.erase(s.offset, s.tailStart()-s.offset+int64(s.tail[0]+s.tail[1]))
}

func (s grpcSeal) snapshot(j *grpcJournal) *GRPCSnapshot {
	snap := &GRPCSnapshot{GRPCInfo: GRPCInfo{Degraded: true}}
	if s.meta <= 4 || s.meta > grpcMetaMax+4 || j == nil {
		return snap
	}
	data := make([]byte, s.meta)
	meta := data[:len(data)-4]
	if j.readAt(data, s.offset) != nil || crc32.ChecksumIEEE(meta) != binary.BigEndian.Uint32(data[len(meta):]) || json.Unmarshal(meta, &snap.GRPCInfo) != nil {
		snap.Degraded = true
		return snap
	}
	snap.readPage = func(ctx context.Context, d grpcwire.Direction, n uint64, buf []byte) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		pos, err := s.pageOffset(j, d, n)
		if err != nil {
			return err
		}
		return j.readAt(buf, pos)
	}
	return snap
}
