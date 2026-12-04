package proxyservice

import (
	"fmt"
	"io"
	"slices"
	"testing"

	breakpointservice "github.com/josexy/flowlens/internal/services/breakpoint_service"
)

func TestNormalizeBreakpointHeaders(t *testing.T) {
	original := []HTTPHeaderField{{":status", "200"}, {"X-A", "one"}, {"cOnTent-Length", "4"}, {"x-a", ""}, {"Trailer", "X-End"}, {"Transfer-Encoding", "chunked"}, {"X-Z", "last"}, {"CONTENT-LENGTH", "4"}}
	ordinary := []breakpointservice.HeaderField{{Name: "X-A", Value: "one"}, {Name: "x-a", Value: ""}, {Name: "X-Z", Value: "last"}}
	for _, tt := range []struct {
		name     string
		original []HTTPHeaderField
		draft    []breakpointservice.HeaderField
		want     []HTTPHeaderField
	}{
		{"remove", original, ordinary, original},
		{"changed-empty-nonnumeric-duplicates", original, append(slices.Clone(ordinary),
			breakpointservice.HeaderField{Name: "CONTENT-LENGTH", Value: ""},
			breakpointservice.HeaderField{Name: "content-length", Value: "not a number"},
			breakpointservice.HeaderField{Name: "Transfer-Encoding", Value: "identity"},
			breakpointservice.HeaderField{Name: "tRaIlEr", Value: "Made-Up"}), original},
		{"clear", original, nil, []HTTPHeaderField{{":status", "200"}, {"cOnTent-Length", "4"}, {"Trailer", "X-End"}, {"Transfer-Encoding", "chunked"}, {"CONTENT-LENGTH", "4"}}},
		{"absent-stays-absent", []HTTPHeaderField{{"X-A", "one"}}, []breakpointservice.HeaderField{{Name: "Content-Length", Value: "12"}, {Name: "X-A", Value: "one"}, {Name: "Transfer-Encoding", Value: "chunked"}, {Name: "Trailer", Value: "X-End"}}, []HTTPHeaderField{{"X-A", "one"}}},
		{"ordinary-order-and-extra", original, []breakpointservice.HeaderField{{Name: "X-Z", Value: ""}, {Name: "X-B", Value: "2"}, {Name: "x-b", Value: "3"}, {Name: "Extra", Value: "4"}}, []HTTPHeaderField{{":status", "200"}, {"X-Z", ""}, {"cOnTent-Length", "4"}, {"X-B", "2"}, {"Trailer", "X-End"}, {"Transfer-Encoding", "chunked"}, {"x-b", "3"}, {"CONTENT-LENGTH", "4"}, {"Extra", "4"}}},
		{"fewer-ordinary", original, []breakpointservice.HeaderField{{Name: "Only", Value: ""}}, []HTTPHeaderField{{":status", "200"}, {"Only", ""}, {"cOnTent-Length", "4"}, {"Trailer", "X-End"}, {"Transfer-Encoding", "chunked"}, {"CONTENT-LENGTH", "4"}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			before := slices.Clone(tt.original)
			got := normalizeBreakpointHeaders(tt.original, tt.draft)
			if !slices.Equal(got, tt.want) {
				t.Fatalf("got %#v, want %#v", got, tt.want)
			}
			if len(got) > 0 {
				got[0].Value = "detached"
			}
			if !slices.Equal(tt.original, before) {
				t.Fatal("normalization mutated the effective message")
			}
		})
	}
	for _, name := range []string{"TE", "Host", "Content-Encoding", " Content-Length", "Trailer "} {
		if breakpointManagedHeader(name) {
			t.Errorf("ordinary/invalid name classified as managed: %q", name)
		}
	}
}

// Deliberately invalid framing values are valid field syntax and must never
// become outgoing values. Keep ordinary fields in exactly their submitted order.
func conflictingBreakpointFraming(fields []breakpointservice.HeaderField) []breakpointservice.HeaderField {
	draft := slices.DeleteFunc(slices.Clone(fields), func(f breakpointservice.HeaderField) bool { return breakpointManagedHeader(f.Name) })
	return append(draft,
		breakpointservice.HeaderField{Name: "content-length", Value: "not a number"},
		breakpointservice.HeaderField{Name: "CONTENT-LENGTH", Value: ""},
		breakpointservice.HeaderField{Name: "Transfer-Encoding", Value: "chunked"},
		breakpointservice.HeaderField{Name: "tRaIlEr", Value: "X-Fabricated"})
}

func TestBreakpointFramingValidation(t *testing.T) {
	for _, proto := range []int{1, 2} {
		for _, status := range []int{0, 200} {
			t.Run(fmt.Sprintf("http%d/status=%d", proto, status), func(t *testing.T) {
				fields := []HTTPHeaderField{{"Content-Type", "text/plain"}, {"Content-Length", "4"}}
				if status == 0 {
					fields = append([]HTTPHeaderField{{"Host", "example.com"}}, fields...)
				}
				m := breakpointBodyMessage(t, "POST", status, fields, []byte("body"))
				m.req.ProtoMajor = proto
				if proto == 2 {
					m.req.Proto = "HTTP/2.0"
				}
				reader := m.body.forward
				headers := conflictingBreakpointFraming(breakpointOrdinaryHeaders(fields))
				invalid := []breakpointservice.HeaderField{
					{Name: "Content-Length", Value: "4\r\nX: injected"},
					{Name: "Trailer", Value: "bad\nvalue"},
					{Name: " Content-Length", Value: "4"},
				}
				if proto == 2 {
					invalid = append(invalid, breakpointservice.HeaderField{Name: "Connection", Value: "close"}, breakpointservice.HeaderField{Name: "TE", Value: "gzip"})
				}
				for _, bad := range invalid {
					draft := append(slices.Clone(headers), bad)
					if _, err := m.validate(t.Context(), breakpointservice.Decision{Headers: &draft}); err == nil {
						t.Fatalf("accepted invalid field: %+v", bad)
					}
				}
				// A corrected managed-only draft is a no-op, even after failed validation.
				prepared, err := m.validate(t.Context(), breakpointservice.Decision{Headers: &headers})
				if err != nil {
					t.Fatal(err)
				}
				p := prepared.(*preparedBreakpointDecision)
				if p.changed || p.bodyChanged || p.body != nil || m.body.forward != reader || !slices.Equal(p.fields, fields) || !slices.Equal(m.result.fields, fields) {
					t.Fatalf("validation changed the message: %+v", p)
				}
				prepared.Close()
				cleared := []breakpointservice.HeaderField{}
				prepared, err = m.validate(t.Context(), breakpointservice.Decision{Headers: &cleared})
				if err != nil {
					t.Fatal(err)
				}
				defer prepared.Close()
				p = prepared.(*preparedBreakpointDecision)
				want := []HTTPHeaderField{{"Content-Length", "4"}}
				if status == 0 && proto == 1 {
					want = append([]HTTPHeaderField{{"Host", "example.com"}}, want...)
				}
				if p.bodyChanged || !slices.Equal(p.fields, want) {
					t.Fatalf("clear lost framing/routing: %+v", p)
				}
				if data, err := io.ReadAll(reader); err != nil || string(data) != "body" {
					t.Fatal("validation consumed the body", string(data), err)
				}
			})
		}
	}
}

func TestBreakpointFramingLayoutMetadata(t *testing.T) {
	fields := []HTTPHeaderField{{":status", "200"}, {"X-Token", "secret"}, {"content-length", "4"}, {"x-repeat", ""}, {"X-Repeat", "two"}}
	m := breakpointBodyMessage(t, "POST", 200, fields, []byte("body"))
	m.req.Proto, m.req.ProtoMajor = "HTTP/2.0", 2
	m.result.truncated, m.result.unavailable = true, true
	m.result.layout = rewriteBlock(fields, "").Fields
	m.result.layout[1].Sensitive, m.result.layout[2].Sensitive = true, true
	draft := conflictingBreakpointFraming(breakpointOrdinaryHeaders(fields))
	draft[0].Value = "changed"
	want := slices.Clone(fields)
	want[1].Value = "changed"
	p, err := m.validate(t.Context(), breakpointservice.Decision{Headers: &draft})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if err := m.apply(p.(*preparedBreakpointDecision)); err != nil {
		t.Fatal(err)
	}
	defer m.resp.Body.Close()
	if !slices.Equal(m.result.fields, want) || !m.result.layout[1].Sensitive || !m.result.layout[2].Sensitive || m.result.bodyChanged || !m.result.truncated || !m.result.unavailable {
		t.Fatalf("effective layout metadata changed: %+v", m.result)
	}
	s := newTestProxyService(t, nil)
	entry := s.newTrafficEntry(TrafficEntry{Request: &HTTPMessage{}, Response: &HTTPMessage{}})
	x := newCaptureExchange(s, t.Context(), entry)
	x.installBreakpointMessage(m)
	if !slices.Equal(entry.Response.HeaderFields, want) || !entry.Response.HeadersTruncated || !entry.Response.HeaderOrderUnavailable {
		t.Fatal("capture lost effective metadata", entry.Response)
	}
}
