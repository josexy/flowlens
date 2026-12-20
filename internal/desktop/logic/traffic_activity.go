package logic

import (
	"context"
	"io"
	"math"
	"strings"
	"time"

	proxy "github.com/josexy/flowlens/internal/services/proxy_service"
)

const MaxActivityBuckets = 160

type ActivityWindow struct {
	Live    bool
	Now     int64         // Unix microseconds at this refresh
	Range   time.Duration // zero spans all usable intervals
	Buckets int
}

type ActivityBucket struct {
	TimelineSpan
	Total, Abnormal int
}

type TrafficActivity struct {
	Buckets                                   []ActivityBucket
	InRange, Unavailable, UnavailableAbnormal int
	Open                                      bool
}

func messageState(m *proxy.HTTPMessage) proxy.HTTPMessageState {
	if m == nil || m.Metrics == nil {
		return ""
	}
	return m.Metrics.State
}

func abnormalExchange(e *TrafficEntry) bool {
	req, res := messageState(e.Request), messageState(e.Response)
	if e.StatusCode >= 400 && e.StatusCode < 600 || req == proxy.HTTPMessageStateFailed || res == proxy.HTTPMessageStateFailed {
		return true
	}
	if e.Error != nil {
		if req != proxy.HTTPMessageStateCanceled && res != proxy.HTTPMessageStateCanceled {
			return true
		}
		// Older recordings retained the cause, but marked a simultaneous
		// timeout or truncation as canceled. Match only known causes.
		msg := e.Error.Error
		for _, cause := range []error{context.DeadlineExceeded, io.ErrUnexpectedEOF, io.EOF} {
			if msg == cause.Error() || strings.HasSuffix(msg, ": "+cause.Error()) {
				return true
			}
		}
	}
	code, open := proxy.GRPCResult(e)
	return !open && code.Present && !code.Invalid && code.Value != 0
}

// Only live HTTP calls can use a provisional endpoint. An absent response
// after a successful write is still waiting for the first byte.
func (w ActivityWindow) interval(e *TrafficEntry) (span TimelineSpan, open bool) {
	span = TimelineSpan{-1, -1}
	if (!IsHTTP(e) && !IsWebSocket(e)) || e.Request == nil || e.Request.Metrics == nil {
		return
	}
	span.Start = e.Request.Metrics.StartedAtMicros
	if span.Start < 0 {
		return
	}
	if e.Response != nil && e.Response.Metrics != nil {
		span.End = e.Response.Metrics.EndedAtMicros
		if span.End != -1 {
			return
		}
	}
	if !w.Live || !IsHTTP(e) || e.Error != nil || w.Now < span.Start {
		return
	}
	req, res := messageState(e.Request), messageState(e.Response)
	if req == proxy.HTTPMessageStateFailed || req == proxy.HTTPMessageStateCanceled {
		return
	}
	if res == proxy.HTTPMessageStatePending || (e.Response == nil && (req == proxy.HTTPMessageStatePending || req == proxy.HTTPMessageStateCompleted)) {
		span.End, open = w.Now, true
	}
	return
}

// Give a point one display tick. This leaves the source measurements intact.
func activityEnd(span TimelineSpan) int64 {
	if span.Start == span.End && span.End < math.MaxInt64 {
		return span.End + 1
	}
	return span.End
}

// OverlapsActivity uses the same half-open boundaries as the chart. An
// in-flight request need only extend to the end of this already observed
// interval. No wall clock is needed when the table refreshes later.
func OverlapsActivity(row *TrafficEntry, selection TimelineSpan, live bool) bool {
	span, _ := (ActivityWindow{Live: live, Now: selection.End}).interval(row)
	return overlapsActivity(span, selection)
}

func overlapsActivity(span, selection TimelineSpan) bool {
	return span.Known() && span.Start < selection.End && activityEnd(span) > selection.Start
}

// HistoryActivityIndex summarizes one immutable set of timeline rows. Discard
// it whenever the source or ordinary filters change, even for equal row IDs.
// Each block costs 32 bytes and holds no record references.
type HistoryActivityIndex []activityBounds

const activityBlockSize = 128

type activityBounds struct {
	firstStart, lastStart int64
	firstEnd, lastEnd     int64
}

func (b *activityBounds) include(span TimelineSpan) {
	if !span.Known() {
		// An untimed row prevents accepting the whole block.
		b.lastStart = math.MaxInt64
		return
	}
	end := activityEnd(span)
	b.firstStart = min(b.firstStart, span.Start)
	b.lastStart = max(b.lastStart, span.Start)
	b.firstEnd = min(b.firstEnd, end)
	b.lastEnd = max(b.lastEnd, end)
}

// MatchRanges reports maximal, non-empty runs of matching rows as [lo, hi).
// Build the bounds during the first scan. Later selections read individual
// messages only in ambiguous blocks, even with out-of-order timestamps.
func (index *HistoryActivityIndex) MatchRanges(rows []*TrafficEntry, selection TimelineSpan, visit func(lo, hi int)) {
	build := *index == nil
	if build {
		*index = make(HistoryActivityIndex, (len(rows)+activityBlockSize-1)/activityBlockSize)
	}
	start := 0
	for block := range *index {
		lo := block * activityBlockSize
		hi := min(lo+activityBlockSize, len(rows))
		b := &(*index)[block]
		switch {
		case build:
			*b = activityBounds{firstStart: math.MaxInt64, firstEnd: math.MaxInt64}
		case b.firstStart >= selection.End || b.lastEnd <= selection.Start:
			if start < lo {
				visit(start, lo)
			}
			start = hi
			continue
		case b.lastStart < selection.End && b.firstEnd > selection.Start:
			continue
		}
		for i := lo; i < hi; i++ {
			span, _ := (ActivityWindow{}).interval(rows[i])
			if build {
				b.include(span)
			}
			if !overlapsActivity(span, selection) {
				if start < i {
					visit(start, i)
				}
				start = i + 1
			}
		}
	}
	if start < len(rows) {
		visit(start, len(rows))
	}
}

// BuildTrafficActivity counts distinct requests touching each half-open bucket.
// Difference arrays avoid walking every bar for every long-running stream.
func BuildTrafficActivity(ctx context.Context, rows []*TrafficEntry, w ActivityWindow) (*TrafficActivity, error) {
	out := new(TrafficActivity)
	start, end := int64(math.MaxInt64), int64(0)
	for i, row := range rows {
		if i%512 == 0 && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		span, open := w.interval(row)
		if !span.Known() {
			out.Unavailable++
			if abnormalExchange(row) {
				out.UnavailableAbnormal++
			}
			continue
		}
		out.Open = out.Open || open
		start = min(start, span.Start)
		end = max(end, activityEnd(span))
	}
	if start >= end {
		return out, ctx.Err()
	}
	if width := w.Range.Microseconds(); width > 0 {
		if w.Live {
			end = w.Now
		}
		start = end - width
	}
	// Spread remainder ticks across the first buckets. Avoid multiplying
	// absolute times by bucket counts, even for widely separated imports.
	n := min(int64(max(1, min(w.Buckets, MaxActivityBuckets))), end-start)
	step, extra := (end-start)/n, (end-start)%n
	boundary := func(i int64) int64 { return start + i*step + min(i, extra) }
	pivot := boundary(extra)
	index := func(x int64) int64 {
		if x < pivot {
			return (x - start) / (step + 1)
		}
		return extra + (x-pivot)/step
	}
	counts := make([]ActivityBucket, n+1)
	for i, row := range rows {
		if i%512 == 0 && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		span, _ := w.interval(row)
		if !span.Known() {
			continue
		}
		lo, hi := max(start, span.Start), min(end, activityEnd(span))
		if lo >= hi {
			continue
		}
		out.InRange++
		from, to := index(lo), index(hi-1)+1
		counts[from].Total++
		counts[to].Total--
		if abnormalExchange(row) {
			counts[from].Abnormal++
			counts[to].Abnormal--
		}
	}
	for i := range n {
		counts[i].TimelineSpan = TimelineSpan{boundary(i), boundary(i + 1)}
		if i > 0 {
			counts[i].Total += counts[i-1].Total
			counts[i].Abnormal += counts[i-1].Abnormal
		}
	}
	out.Buckets = counts[:n]
	return out, ctx.Err()
}
