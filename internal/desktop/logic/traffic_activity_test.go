package logic

import (
	"math"
	"slices"
	"testing"
	"time"

	proxy "github.com/josexy/flowlens/internal/services/proxy_service"
)

func measuredRow(a, b int64) *TrafficEntry {
	return &TrafficEntry{Type: "https", StatusCode: 200, Request: &proxy.HTTPMessage{Metrics: metrics(a, -1, 0, 0, proxy.HTTPMessageStateCompleted)}, Response: &proxy.HTTPMessage{Metrics: metrics(-1, b, 0, 0, proxy.HTTPMessageStateCompleted)}}
}

func TestHistoryActivityIndexMatchesIndividualIntervals(t *testing.T) {
	rows := make([]*TrafficEntry, 7*activityBlockSize+3)
	for i := range rows {
		start := int64(i)
		rows[i] = measuredRow(start, start+1)
	}
	rows[0] = measuredRow(0, 900) // Extends far beyond its block.
	rows[5] = measuredRow(5, 5)
	rows[6] = measuredRow(7, 6)
	rows[7] = measuredRow(-1, 20)
	rows[8] = measuredRow(8, -1)
	rows[9] = &TrafficEntry{Type: "tcp"}
	rows[11], rows[570] = rows[570], rows[11]
	clear(rows[activityBlockSize : 2*activityBlockSize])
	rows[len(rows)-1] = measuredRow(math.MaxInt64, math.MaxInt64)
	var index HistoryActivityIndex
	var got, want []*TrafficEntry
	for _, selection := range []TimelineSpan{
		{5, 6}, {4, 5}, {6, 7}, {0, 901}, {257, 780}, {256, 768}, {127, 129},
		{11, 12}, {570, 571}, {899, 900}, {900, 901}, {0, math.MaxInt64}, {-10, 2},
	} {
		got = got[:0]
		last := -1
		index.MatchRanges(rows, selection, func(lo, hi int) {
			if lo <= last || hi <= lo {
				t.Fatalf("%+v: invalid run [%d,%d) following %d", selection, lo, hi, last)
			}
			got = append(got, rows[lo:hi]...)
			last = hi
		})
		want = want[:0]
		for _, entry := range rows {
			if OverlapsActivity(entry, selection, false) {
				want = append(want, entry)
			}
		}
		if !slices.Equal(got, want) {
			t.Fatalf("%+v: got %d rows, want %d in source order", selection, len(got), len(want))
		}
	}
}

func TestActivityCanceledTransferCauses(t *testing.T) {
	for _, tc := range []struct {
		message string
		want    int
	}{
		{"context canceled", 0}, {"downstream response canceled", 0}, {"wrapped: context canceled", 0},
		{"context deadline exceeded", 1}, {"read: unexpected EOF", 1}, {"EOF", 1},
	} {
		t.Run(tc.message, func(t *testing.T) {
			r := measuredRow(10, 30)
			r.Response.Metrics.State = proxy.HTTPMessageStateCanceled
			r.Error = &proxy.TrafficError{Error: tc.message}
			for _, live := range []bool{false, true} {
				w := ActivityWindow{Live: live, Now: 100, Buckets: 2}
				a, err := BuildTrafficActivity(t.Context(), []*TrafficEntry{r}, w)
				if err != nil || a.Open || len(a.Buckets) != 2 || a.Buckets[0].Abnormal != tc.want || a.Buckets[1].Abnormal != tc.want {
					t.Fatalf("measured: %+v, %v", a, err)
				}
				r.Response.Metrics.EndedAtMicros = -1
				a, err = BuildTrafficActivity(t.Context(), []*TrafficEntry{r}, w)
				if err != nil || a.Open || a.Unavailable != 1 || a.UnavailableAbnormal != tc.want {
					t.Fatalf("incomplete: %+v, %v", a, err)
				}
				r.Response.Metrics.EndedAtMicros = 30
			}
		})
	}
}

func TestActivityTimingAndOutcome(t *testing.T) {
	w := ActivityWindow{Live: true, Now: 35, Buckets: 5}
	row := measuredRow(10, -1)
	row.Response.HeaderFields = []proxy.HTTPHeaderField{{Name: "Content-Type", Value: "text/event-stream"}}
	row.Response.Metrics.State = proxy.HTTPMessageStatePending
	if span, open := w.interval(row); !open || span != (TimelineSpan{10, 35}) || row.Response.Metrics.EndedAtMicros != -1 {
		t.Fatal(span, open)
	}
	history := w
	history.Live = false
	if s, open := history.interval(row); s.Known() || open {
		t.Fatal(s)
	}
	row.Response = nil
	if s, open := w.interval(row); !s.Known() || !open {
		t.Fatal(s)
	}
	row = measuredRow(10, 12)
	row.Type = "wss"
	if s, open := w.interval(row); open || s.End != 12 {
		t.Fatal(s)
	}
	row.Response.Metrics.EndedAtMicros = -1
	row.Error = &proxy.TrafficError{Error: "interrupted"}
	if !abnormalExchange(row) {
		t.Fatal("lost transport error")
	}
	row.Response.Metrics.State = proxy.HTTPMessageStateCanceled
	if abnormalExchange(row) {
		t.Fatal("cancellation alone")
	}
	row.Response.Metrics.State = proxy.HTTPMessageStateFailed
	if !abnormalExchange(row) {
		t.Fatal("failure")
	}
	got, err := BuildTrafficActivity(t.Context(), []*TrafficEntry{row, rawTCPEntry(), measuredRow(-1, 0), measuredRow(22, 21)}, w)
	if err != nil || got.Unavailable != 4 || got.UnavailableAbnormal != 1 || len(got.Buckets) != 0 {
		t.Fatal(got, err)
	}
	row = measuredRow(1, 10)
	row.Method = "POST"
	row.Request.Proto = "HTTP/2.0"
	row.Request.HeaderFields = []proxy.HTTPHeaderField{{Name: "Content-Type", Value: "application/grpc"}}
	for _, status := range []string{"", "7", "invalid", "0"} {
		row.Response.TrailerFields = []proxy.HTTPHeaderField{{Name: "grpc-status", Value: status}}
		if abnormalExchange(row) != (status == "7") {
			t.Fatal(status)
		}
	}
	row.Response.Metrics.State = proxy.HTTPMessageStatePending
	row.Response.TrailerFields[0].Value = "7"
	if abnormalExchange(row) {
		t.Fatal("open rpc")
	}
}

func TestActivitySelection(t *testing.T) {
	selection := TimelineSpan{Start: 20, End: 40}
	for _, tc := range []struct {
		start, end  int64
		live, saved bool
	}{
		{1, 20, false, false}, {1, 21, true, true}, {1, 100, true, true}, {20, 20, true, true},
		{39, 39, true, true}, {40, 40, false, false}, {40, 52, false, false}, {35, 34, false, false},
		{-1, 24, false, false}, {18, -1, true, false}, {40, -1, false, false},
	} {
		r := measuredRow(tc.start, tc.end)
		if tc.end < 0 {
			r.Response.Metrics.State = proxy.HTTPMessageStatePending
		}
		if OverlapsActivity(r, selection, true) != tc.live || OverlapsActivity(r, selection, false) != tc.saved {
			t.Errorf("unexpected overlap for %+v", tc)
		}
	}
}

func TestActivityBuckets(t *testing.T) {
	check := func(rows []*TrafficEntry, w ActivityWindow) *TrafficActivity {
		t.Helper()
		got, err := BuildTrafficActivity(t.Context(), rows, w)
		if err != nil {
			t.Fatal(err)
		}
		for i, b := range got.Buckets {
			if b.Start >= b.End || i > 0 && b.Start != got.Buckets[i-1].End {
				t.Fatal(i, b)
			}
			total, abnormal := 0, 0
			for _, r := range rows {
				a, z := r.Request.Metrics.StartedAtMicros, r.Response.Metrics.EndedAtMicros
				if a < b.End && (z > b.Start || a == z && a == b.Start) {
					total++
					if r.StatusCode >= 400 {
						abnormal++
					}
				}
			}
			if b.Total != total || b.Abnormal != abnormal {
				t.Fatalf("bucket %v want %d, %d", b, total, abnormal)
			}
		}
		return got
	}
	rows := []*TrafficEntry{measuredRow(0, 3_000_000), measuredRow(1_000_000, 2_000_000), measuredRow(2_000_000, 2_000_000)}
	rows[1].StatusCode = 503
	rows[1].Error = &proxy.TrafficError{}
	got := check(rows, ActivityWindow{Buckets: 3})
	if got.InRange != 3 || got.Buckets[1].Abnormal != 1 || got.Buckets[2].Total != 2 {
		t.Fatal(got)
	}
	points := []*TrafficEntry{measuredRow(33, 33), measuredRow(33, 33)}
	if v := check(points, ActivityWindow{Buckets: 160}); len(v.Buckets) != 1 || v.Buckets[0].Total != 2 {
		t.Fatal(v)
	}
	rows = append(rows, measuredRow(10, 650_000_005), measuredRow(33, 34))
	for i := range 1200 {
		a := int64(i) * 551247
		r := measuredRow(a, a+int64(i%7)*1900313)
		if i%3 == 0 {
			r.StatusCode = 404
		}
		rows = append(rows, r)
	}
	for _, seconds := range []int{0, 10, 30, 60, 300} {
		w := ActivityWindow{Buckets: 153, Range: time.Duration(seconds) * time.Second, Now: 2_000_000_000}
		h := check(rows, w)
		if h.InRange == 0 {
			t.Fatal("history advanced to live clock")
		}
		w.Live = true
		if v := check(rows, w); seconds > 0 && v.InRange != 0 {
			t.Fatal(v)
		}
	}
}
