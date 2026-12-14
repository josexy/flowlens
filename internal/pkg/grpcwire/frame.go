package grpcwire

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"strings"
)

const (
	PrefixSize   = 5
	PreviewLimit = 16 << 20
)

type Direction uint8

const (
	Request Direction = iota
	Response
)

// Frame describes one complete envelope. Offset is in this side's captured
// HTTP body, before any grpc-encoding decompression.
type Frame struct {
	Offset     uint64
	Length     uint32
	Direction  Direction
	Compressed bool
}

func (f Frame) End() uint64 { return f.Offset + PrefixSize + uint64(f.Length) }

type Pending struct {
	Offset           uint64
	Received, Length uint32
	Prefix           uint8
	Invalid          bool
}

type Parser struct {
	prefix [PrefixSize]byte
	state  Pending
}

func (p *Parser) Pending() Pending { return p.state }

// Feed consumes the reader's borrowed bytes synchronously. An invalid flag
// invalidates only this direction. Resynchronizing by scanning would invent
// boundaries from arbitrary bytes inside the payload.
func (p *Parser) Feed(data []byte, emit func(Frame)) {
	for len(data) > 0 && !p.state.Invalid {
		s := &p.state
		if s.Prefix < PrefixSize {
			if s.Prefix == 0 && data[0] > 1 {
				s.Prefix = 1
				s.Invalid = true
				return
			}
			n := copy(p.prefix[s.Prefix:], data)
			data = data[n:]
			s.Prefix += uint8(n)
			if s.Prefix < PrefixSize {
				return
			}
			s.Length = binary.BigEndian.Uint32(p.prefix[1:])
			if s.Offset > math.MaxUint64-PrefixSize-uint64(s.Length) {
				s.Invalid = true
				return
			}
		}
		take := min(uint64(len(data)), uint64(s.Length-s.Received))
		s.Received += uint32(take)
		data = data[take:]
		if s.Received == s.Length {
			frame := Frame{Offset: s.Offset, Length: s.Length, Compressed: p.prefix[0] == 1}
			*s = Pending{Offset: frame.End()}
			emit(frame)
		}
	}
}

func (f Frame) CheckPrefix(prefix []byte) error {
	if len(prefix) < PrefixSize {
		return io.ErrUnexpectedEOF
	}
	if prefix[0] > 1 || f.Compressed != (prefix[0] == 1) || binary.BigEndian.Uint32(prefix[1:]) != f.Length {
		return errors.New("gRPC frame prefix does not match index")
	}
	return nil
}

var ErrTooLarge = errors.New("gRPC message exceeds preview limit")

// Payload returns the original payload for uncompressed frames and a fresh
// buffer for gzip. A corrupt compressed message cannot consume the next one.
func (f Frame) Payload(raw []byte, encoding string) ([]byte, error) {
	if err := f.CheckPrefix(raw); err != nil {
		return nil, err
	}
	payload := raw[PrefixSize:]
	if len(payload) > PreviewLimit {
		return nil, ErrTooLarge
	}
	if uint64(len(payload)) != uint64(f.Length) {
		return nil, errors.New("gRPC payload length mismatch")
	}
	if !f.Compressed {
		return payload, nil
	}
	if !strings.EqualFold(strings.TrimSpace(encoding), "gzip") {
		return nil, fmt.Errorf("invalid or unsupported grpc-encoding %q", encoding)
	}
	dec, err := gzip.NewReader(bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	defer dec.Close()
	data, err := io.ReadAll(io.LimitReader(dec, PreviewLimit+1))
	if err != nil {
		return nil, err
	}
	if len(data) > PreviewLimit {
		return nil, ErrTooLarge
	}
	return data, nil
}
