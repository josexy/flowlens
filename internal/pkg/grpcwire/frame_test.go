package grpcwire

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"errors"
	"math"
	"slices"
	"testing"
)

func parse(parts ...[]byte) ([]Frame, Pending) {
	var p Parser
	var frames []Frame
	for _, part := range parts {
		p.Feed(part, func(f Frame) { frames = append(frames, f) })
	}
	return frames, p.Pending()
}

func TestSplitAndIncomplete(t *testing.T) {
	raw := []byte("\x00\x00\x00\x00\x03abc\x00\x00\x00\x00\x00\x01\x00\x00\x00\x01x")
	want := []Frame{{Length: 3}, {Offset: 8}, {Offset: 13, Length: 1, Compressed: true}}
	for i := 0; i <= len(raw); i++ {
		for j := i; j <= len(raw); j++ {
			frames, rem := parse(raw[:i], raw[i:j], raw[j:])
			if !slices.Equal(frames, want) || rem != (Pending{Offset: 19}) {
				t.Fatalf("%d %d: %v %v", i, j, frames, rem)
			}
		}
	}
	for i := 1; i < 8; i++ {
		f, r := parse(raw[:i])
		if len(f) > 0 || int(r.Prefix) != min(i, 5) || int(r.Received) != max(0, i-5) {
			t.Fatal(i, r)
		}
	}
	_, partial := parse([]byte{0, 255, 255, 255, 255, 1})
	if partial.Length != math.MaxUint32 || partial.Received != 1 {
		t.Fatal(partial)
	}
	f, r := parse(raw[:8], []byte{2}, raw)
	if len(f) != 1 || !r.Invalid || r.Offset != 8 {
		t.Fatal(f, r)
	}
}

func TestMessageCompression(t *testing.T) {
	for _, size := range []int{12, PreviewLimit + 1} {
		var buf bytes.Buffer
		buf.Write([]byte{1, 0, 0, 0, 0})
		z := gzip.NewWriter(&buf)
		if _, err := z.Write(make([]byte, size)); err != nil {
			t.Fatal(err)
		}
		if err := z.Close(); err != nil {
			t.Fatal(err)
		}
		raw := buf.Bytes()
		binary.BigEndian.PutUint32(raw[1:], uint32(len(raw)-5))
		frames, _ := parse(raw)
		f := frames[0]
		body, err := f.Payload(raw, "gzip")
		if size > PreviewLimit {
			if !errors.Is(err, ErrTooLarge) {
				t.Fatal(err)
			}
			continue
		}
		if err != nil || len(body) != size {
			t.Fatal(len(body), err)
		}
		for _, algo := range []string{"", "identity", "unknown"} {
			if _, err := f.Payload(raw, algo); err == nil {
				t.Fatal(algo)
			}
		}
		raw[len(raw)-5] ^= 1
		if _, err := f.Payload(raw, "gzip"); err == nil {
			t.Fatal("checksum accepted")
		}
		raw[0] = 0
		if _, err := f.Payload(raw, "gzip"); err == nil {
			t.Fatal("incorrect prefix")
		}
		f.Compressed = false
		if data, err := f.Payload(raw, "gzip"); err != nil || !bytes.Equal(data, raw[5:]) {
			t.Fatal(err)
		}
	}
}

func TestStatus(t *testing.T) {
	var early, late Code
	early.Add("7")
	late.Add("13")
	if Final(early, Code{}, false, false, false).Label() != "7 PERMISSION_DENIED" || Final(Code{}, late, true, true, false).Label() != "13 INTERNAL" {
		t.Fatal(early, late)
	}
	if !Final(early, late, true, false, false).Invalid || !Final(early, Code{}, false, true, false).Invalid || !Final(Code{}, late, true, true, true).Invalid {
		t.Fatal("trusted conflicting result")
	}
	for _, s := range []string{"", "01", "-2", "12x", "99999999999"} {
		var c Code
		c.Add(s)
		if !c.Invalid {
			t.Fatal(s)
		}
	}
	late.Add("13")
	if !late.Invalid {
		t.Fatal("duplicate accepted")
	}
	if StatusMessage("bad%2Barg+%E6%B5%8B") != "bad+arg+测" || StatusMessage("broken%zz") != "broken%zz" {
		t.Fatal("message escaping")
	}
}

func FuzzFrameBoundaries(f *testing.F) {
	f.Add([]byte{0, 0, 0, 0, 0, 1, 0, 0, 0, 1, 0}, uint8(3))
	f.Add([]byte{0, 255, 255, 255, 255}, uint8(0))
	f.Add([]byte{2, 0}, uint8(1))
	f.Fuzz(func(t *testing.T, data []byte, part uint8) {
		cut := min(len(data), int(part))
		a, x := parse(data)
		b, y := parse(data[:cut], data[cut:])
		if !slices.Equal(a, b) || x != y {
			t.Fatalf("inconsistent framing at %d: %v %v", cut, x, y)
		}
	})
}
