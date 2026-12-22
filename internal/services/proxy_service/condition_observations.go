package proxyservice

import (
	"time"

	conditions "github.com/josexy/flowlens/internal/services/network_condition_service"
	"github.com/josexy/mitmproxy-go/v2"
)

// NetworkObservation preserves upstream events even when a rewrite or
// breakpoint gives the downstream send authority over the primary timeline.
// Published snapshots are immutable and live only.
type NetworkObservation struct {
	Profile                       conditions.Profile
	RuleID, RuleName              string
	OffsetMS                      int64
	Upload, Download              ConditionWaits
	Request, Response, Downstream HTTPMessageMetrics
	Attempt                       int
}
type ConditionWaits struct {
	DelayMicros, BandwidthMicros int64
	Interrupted                  bool
}

func (t *conditionTotals) snapshot() ConditionWaits {
	return ConditionWaits{time.Duration(t.delay.Load()).Microseconds(), time.Duration(t.bandwidth.Load()).Microseconds(), t.interrupted.Load()}
}
func (s *conditionExchange) attach(x *captureExchange) {
	x.sim = s
	s.capture = x
	p := *newPendingHTTPMessageMetrics(-1)
	x.observation = &NetworkObservation{Profile: s.selection.Profile, RuleID: s.selection.RuleID, RuleName: s.selection.RuleName, OffsetMS: s.offset, Request: p, Response: p, Downstream: p}
	x.snapshotConditionLocked()
}
func (x *captureExchange) snapshotConditionLocked() {
	if x.sim == nil {
		return
	}
	o := *x.observation
	o.Upload = x.sim.upload.snapshot()
	o.Download = x.sim.download.snapshot()
	x.entry.NetworkConditions = &o
}
func (x *captureExchange) observeConditionSend(sent mitmproxy.HTTPResponseSendResult, primary bool) {
	x.mu.Lock()
	defer x.mu.Unlock()
	m := &x.observation.Downstream
	if !sent.StartedAt.IsZero() {
		m.StartedAtMicros = sent.StartedAt.UnixMicro()
		m.BodySize = sent.BodyBytes
	}
	if !sent.EndedAt.IsZero() {
		m.EndedAtMicros = sent.EndedAt.UnixMicro()
	}
	if sent.Err != nil || sent.Canceled {
		m.State = transferErrorState(x.ctx, sent.Err, sent.Canceled)
	} else {
		m.State = HTTPMessageStateCompleted
	}
	if !primary {
		x.publishMetricsLocked(true)
	} else {
		x.snapshotConditionLocked()
	}
}

func (x *captureExchange) conditionTimingLocked(e mitmproxy.HTTPExchangeTimingEvent) {
	o := x.observation
	switch e.Phase {
	case mitmproxy.HTTPExchangeRequestStarted:
		start := o.Request.StartedAtMicros
		o.Attempt = e.Attempt
		o.Request = *newPendingHTTPMessageMetrics(-1)
		o.Response = *newPendingHTTPMessageMetrics(-1)
		if x.requestBodyless {
			o.Request.BodySize = 0
		}
		if start < 0 {
			start = e.Timestamp.UnixMicro()
		}
		o.Request.StartedAtMicros = start
	case mitmproxy.HTTPExchangeResponseStarted:
		o.Response.StartedAtMicros = e.Timestamp.UnixMicro()
	case mitmproxy.HTTPExchangeRequestEnded, mitmproxy.HTTPExchangeResponseEnded:
		m := &o.Response
		if e.Phase == mitmproxy.HTTPExchangeRequestEnded {
			m = &o.Request
		}
		m.EndedAtMicros = e.Timestamp.UnixMicro()
		switch {
		case e.Error != nil:
			m.State = stateForCaptureError(x.ctx, e.Error)
		case !e.Complete:
			m.State = HTTPMessageStateCanceled
		default:
			m.State = HTTPMessageStateCompleted
		}
	}
}

func (x *captureExchange) rawBodyFinished(n int64, complete bool, _ error) {
	if n == 0 && !complete {
		return // Closing an unread stream does not establish an empty body.
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	x.observation.Response.BodySize = n
	if !x.downstreamResponse && !x.deferResponseTiming {
		if x.deferredResponseEnd != nil {
			return // The capture callback publishes the count with the upstream end.
		}
		if x.entry.Response != nil {
			ensureHTTPMessageMetrics(x.entry.Response).BodySize = n
		}
	}
	x.publishMetricsLocked(true)
}

// Release the upstream end after storing the effective body, or immediately
// if the response was canceled before the capture reader could be attached.
func (x *captureExchange) finishResponseCapture() {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.awaitResponseCapture = false
	if end := x.deferredResponseEnd; end != nil {
		x.deferredResponseEnd = nil
		x.responseEnded(*end)
	}
}

// The remaining fields are cumulative measurements, including attempt resets.
// An unchanged selection also preserves the event's liveSize charge.
func sameNetworkSelection(a, b *NetworkObservation) bool {
	return a == b || a != nil && b != nil && a.Profile == b.Profile &&
		a.RuleID == b.RuleID && a.RuleName == b.RuleName && a.OffsetMS == b.OffsetMS
}
func (o *NetworkObservation) liveSize() int {
	if o == nil {
		return 0
	}
	return 320 + len(o.RuleID) + len(o.RuleName) + len(o.Profile.Preset)
}
