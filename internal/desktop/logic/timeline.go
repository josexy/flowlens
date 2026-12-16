package logic

// TimelineSpan uses the same Unix microsecond endpoints as capture metrics.
type TimelineSpan struct {
	Start, End int64
}

func (s TimelineSpan) Known() bool { return s.Start >= 0 && s.End >= s.Start }

// TimelineBounds spans the observed intervals on a single time axis.
func TimelineBounds(spans ...TimelineSpan) TimelineSpan {
	axis := TimelineSpan{-1, -1}
	for _, span := range spans {
		if !span.Known() {
			continue
		}
		if axis.Start < 0 || span.Start < axis.Start {
			axis.Start = span.Start
		}
		axis.End = max(axis.End, span.End)
	}
	return axis
}

// ConnectionSetupSpan includes intervening time without assigning it to a
// specific phase. A direct IP connection may have no DNS observations.
func ConnectionSetupSpan(dns, tcp, tls TimelineSpan, encrypted bool) TimelineSpan {
	unknown := TimelineSpan{-1, -1}
	if !tcp.Known() {
		return unknown
	}
	if (dns.Start >= 0 || dns.End >= 0) && (!dns.Known() || dns.End > tcp.Start) {
		return unknown
	}
	if (encrypted || tls.Start >= 0 || tls.End >= 0) && (!tls.Known() || tls.Start < tcp.End) {
		return unknown
	}
	return TimelineBounds(dns, tcp, tls)
}

// ExchangeTimeline keeps the two directions on one axis. The middle row
// measures either the wait for a response or concurrent upload and response.
type ExchangeTimeline struct {
	Request, Middle, Response, Total TimelineSpan
	Axis                             TimelineSpan
	Overlap                          bool
}

// NewExchangeTimeline derives intervals only from observed boundaries. A
// missing phase never counts as zero or inherits the span of another phase.
func NewExchangeTimeline(request, response TimelineSpan) ExchangeTimeline {
	t := ExchangeTimeline{
		Request: request, Response: response,
		Total:  TimelineSpan{request.Start, response.End},
		Middle: TimelineSpan{-1, -1},
	}
	switch {
	case request.Known() && response.Start >= request.End && (response.End < 0 || response.Known()):
		t.Middle = TimelineSpan{request.End, response.Start}
	case request.Known() && response.Known() && response.Start >= request.Start && response.Start < request.End:
		t.Overlap = true
		t.Middle = TimelineSpan{response.Start, min(request.End, response.End)}
	}
	// A response can finish before an upload. Include the whole upload in
	// the scale without extending Total beyond the observed response end.
	t.Axis = TimelineBounds(t.Request, t.Middle, t.Response, t.Total)
	return t
}
