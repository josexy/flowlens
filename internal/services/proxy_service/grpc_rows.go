package proxyservice

import (
	"context"
	"encoding/binary"

	"github.com/josexy/flowlens/internal/pkg/grpcwire"
)

const GRPCPageSize = grpcPageRows

type GRPCRow struct {
	grpcwire.Frame
	Position uint64 // one-based within this direction
}

// Rows reads at most two pages for an unaligned window, even on a long stream.
func (g *GRPCSnapshot) Rows(ctx context.Context, side grpcwire.Direction, start uint64) ([]GRPCRow, error) {
	if err := g.check(ctx); err != nil {
		return nil, err
	}
	if side > grpcwire.Response {
		return nil, errGRPCMessages
	}
	count := g.Count[side]
	if start >= count {
		return nil, nil
	}
	if g.Degraded || g.readPage == nil {
		return nil, errGRPCMessages
	}
	rows := make([]GRPCRow, 0, min(count-start, grpcPageRows))
	var buf [grpcPageSize]byte
	var end uint64
	for first := start - start%grpcPageRows; len(rows) < cap(rows); first += grpcPageRows {
		n := min(count-first, grpcPageRows)
		b := buf[:grpcPageHeader+n*grpcFrameBytes]
		if err := g.readPage(ctx, side, first/grpcPageRows, b); err != nil {
			return nil, err
		}
		if binary.BigEndian.Uint64(b) != first || binary.BigEndian.Uint32(b[8:]) != uint32(side) || binary.BigEndian.Uint32(b[12:]) != pageCRC(b) {
			return nil, errGRPCMessages
		}
		for i := range n {
			src := b[grpcPageHeader+i*grpcFrameBytes:]
			f := grpcwire.Frame{Direction: side, Offset: binary.BigEndian.Uint64(src), Length: binary.BigEndian.Uint32(src[8:]), Compressed: src[12] == 1}
			if src[12] > 1 || f.End() < f.Offset || f.End() > g.Bytes[side] || (first == 0 || end != 0) && f.Offset != end {
				return nil, errGRPCMessages
			}
			end = f.End()
			if first+i >= start && len(rows) < cap(rows) {
				rows = append(rows, GRPCRow{Frame: f, Position: first + i + 1})
			}
		}
		if first+n == count && end != g.Pending[side].Offset {
			return nil, errGRPCMessages
		}
	}
	return rows, nil
}
