package proxyservice

import (
	"context"
	"errors"
	"io"
	"sync"
	"time"

	"github.com/josexy/mitmproxy-go/v2"
	http "github.com/josexy/xhttp"
)

// captureExchange serializes the independently delivered transport trace and
// body lifecycle callbacks for one logical traffic entry. entry is a private
// working copy; every publish stores a deep-cloned immutable snapshot.
type captureExchange struct {
	sim                   *conditionExchange
	observation           *NetworkObservation
	attempt               int
	bodyRevision          int
	releaseRequest        func()
	responseBodyRewritten bool
	service               *ProxyService
	entry                 *TrafficEntry
	ctx                   context.Context
	mu                    sync.Mutex
	requestBodyless       bool
	published             bool
	deferResponseTiming   bool
	awaitResponseCapture  bool
	downstreamResponse    bool
	deferredResponseStart *mitmproxy.HTTPExchangeTimingEvent
	deferredResponseEnd   *mitmproxy.HTTPExchangeTimingEvent
	// release ends the exchange's hold on its entry. It runs once, at the
	// exchange's last update: a failure, a bodyless response, the end of the
	// response body, or, with awaitDownstreamSend, the downstream send result.
	release             func()
	awaitDownstreamSend bool
}

func newCaptureExchange(service *ProxyService, ctx context.Context, entry *TrafficEntry) *captureExchange {
	return &captureExchange{
		service:   service,
		entry:     entry,
		ctx:       ctx,
		published: entry.Revision > 0,
	}
}

func newPendingHTTPMessageMetrics(headerSize int64) *HTTPMessageMetrics {
	return &HTTPMessageMetrics{
		StartedAtMicros: -1,
		EndedAtMicros:   -1,
		HeaderSize:      headerSize,
		BodySize:        -1,
		State:           HTTPMessageStatePending,
	}
}

func ensureHTTPMessageMetrics(message *HTTPMessage) *HTTPMessageMetrics {
	if message.Metrics == nil {
		message.Metrics = newPendingHTTPMessageMetrics(-1)
	}
	return message.Metrics
}

func completedHandshakeMetrics(
	headerSize int64,
	startedAt time.Time,
	endedAt time.Time,
	bodySize int64,
) *HTTPMessageMetrics {
	metrics := newPendingHTTPMessageMetrics(headerSize)
	if !startedAt.IsZero() {
		metrics.StartedAtMicros = startedAt.UnixMicro()
	}
	if !endedAt.IsZero() {
		metrics.EndedAtMicros = endedAt.UnixMicro()
	}
	metrics.BodySize = bodySize
	metrics.State = HTTPMessageStateCompleted
	return metrics
}

// settle ends the exchange's hold on its entry.
func (x *captureExchange) settle() {
	if x.release != nil {
		x.release()
	}
}

func (x *captureExchange) setRequestBodyless(bodyless bool) {
	x.mu.Lock()
	x.requestBodyless = bodyless
	x.mu.Unlock()
}

func (x *captureExchange) observeHTTPExchangeTiming(event mitmproxy.HTTPExchangeTimingEvent) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if event.Attempt < x.attempt {
		return
	}
	if event.Phase == mitmproxy.HTTPExchangeRequestStarted {
		x.attempt = event.Attempt
		x.deferredResponseStart = nil
		x.deferredResponseEnd = nil
		if x.sim != nil && x.releaseRequest == nil {
			x.releaseRequest = x.entry.lifecycle.hold()
		}
	}
	if x.sim != nil {
		x.conditionTimingLocked(event)
	}
	if event.Phase == mitmproxy.HTTPExchangeResponseStarted || event.Phase == mitmproxy.HTTPExchangeResponseEnded {
		if x.sim != nil && (x.downstreamResponse || x.deferResponseTiming) {
			x.publishMetricsLocked(true)
		}
		if x.downstreamResponse {
			return
		}
		if x.deferResponseTiming {
			if event.Phase == mitmproxy.HTTPExchangeResponseStarted {
				x.deferredResponseStart = &event
				x.deferredResponseEnd = nil
			} else {
				x.deferredResponseEnd = &event
			}
			return
		}
	}
	switch event.Phase {
	case mitmproxy.HTTPExchangeRequestStarted:
		x.requestStarted(event.Timestamp, event.Attempt)
	case mitmproxy.HTTPExchangeRequestEnded:
		x.requestEnded(event.Timestamp, event.Complete, event.Error)
	case mitmproxy.HTTPExchangeResponseStarted:
		x.responseStarted(event.Timestamp)
	case mitmproxy.HTTPExchangeResponseEnded:
		x.responseEnded(event)
	}
}

// The four phase handlers run under x.mu so the live annotation and
// primary timeline are published together, including on a retry.
func (x *captureExchange) requestStarted(started time.Time, attempt int) {
	x.refreshConnectionTimingsLocked()
	if x.entry.Request == nil {
		x.entry.Request = &HTTPMessage{}
	}
	metrics := ensureHTTPMessageMetrics(x.entry.Request)
	metrics.HeaderSize = logicalHTTPRequestHeaderSize(x.entry)
	if attempt <= 1 || metrics.StartedAtMicros < 0 {
		metrics.StartedAtMicros = started.UnixMicro()
		x.entry.StartedAt = started
	}
	metrics.EndedAtMicros = -1
	metrics.BodySize = -1
	if x.requestBodyless {
		metrics.BodySize = 0
	}
	metrics.State = HTTPMessageStatePending
	if attempt > 1 && x.entry.Response != nil && x.entry.Response.Metrics != nil {
		x.entry.Response.Metrics.StartedAtMicros = -1
		x.entry.Response.Metrics.EndedAtMicros = -1
		x.entry.Response.Metrics.BodySize = -1
		x.entry.Response.Metrics.State = HTTPMessageStatePending
	}
	x.publishMetricsLocked(true)
}

// observeRetryRequestBodies preserves raw entity-payload accounting when the
// transport rewinds a replayable request through GetBody. The callback stores
// an attempt-local total, so a retry replaces the prior attempt's size instead
// of accumulating duplicate bytes.
func (x *captureExchange) observeRetryRequestBodies(request *http.Request) {
	if request == nil || request.GetBody == nil {
		return
	}
	getBody := request.GetBody
	expected := request.ContentLength
	request.GetBody = func() (io.ReadCloser, error) {
		body, err := getBody()
		if err != nil {
			return nil, err
		}
		x.mu.Lock()
		x.bodyRevision++
		version := x.bodyRevision
		x.mu.Unlock()
		return observeTransferBody(body, expected, func(n int64, _ bool, _ error) { x.requestBodyCount(version, n) }), nil
	}
}

func (x *captureExchange) requestEnded(ended time.Time, complete bool, writeErr error) {
	defer x.endRequestLocked()
	x.refreshConnectionTimingsLocked()
	if x.entry.Request == nil {
		x.entry.Request = &HTTPMessage{}
	}
	metrics := ensureHTTPMessageMetrics(x.entry.Request)
	metrics.EndedAtMicros = timestampAtOrAfter(ended.UnixMicro(), metrics.StartedAtMicros)
	if writeErr != nil {
		metrics.State = stateForCaptureError(x.ctx, writeErr)
	} else if !complete {
		metrics.State = HTTPMessageStateCanceled
	} else {
		metrics.State = HTTPMessageStateCompleted
	}

	// The upstream write can finish long before the server replies. Publish
	// its boundary even when no response headers are available yet.
	x.publishMetricsLocked(true)
}

func (x *captureExchange) responseStarted(started time.Time) {
	if x.entry.Response == nil {
		x.entry.Response = &HTTPMessage{}
	}
	metrics := ensureHTTPMessageMetrics(x.entry.Response)
	// Deferred timing can arrive after rewrite processing has already
	// published the header block. Otherwise its size is still unknown.
	if x.entry.StatusCode == 0 {
		metrics.HeaderSize = -1
	}
	metrics.StartedAtMicros = started.UnixMicro()
	metrics.EndedAtMicros = -1
	metrics.State = HTTPMessageStatePending
	x.publishMetricsLocked(true)
}

func (x *captureExchange) responseHeaders(response *http.Response) {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.refreshConnectionTimingsLocked()
	x.entry.StatusCode = response.StatusCode
	x.entry.Status = response.Status
	x.service.fillResponseHTTPMessage(response, x.entry)
	metrics := ensureHTTPMessageMetrics(x.entry.Response)
	metrics.HeaderSize = logicalHTTPResponseHeaderSize(x.entry)
	x.publishResponseHeadersLocked()
}

func (x *captureExchange) responseEnded(event mitmproxy.HTTPExchangeTimingEvent) {
	// The upstream reader can return data and EOF together. Publish its
	// original end time once that last chunk has reached the capture cache.
	if x.awaitResponseCapture {
		x.deferredResponseEnd = &event
		return
	}
	created := false
	if x.entry.Response == nil {
		x.entry.Response = &HTTPMessage{}
		created = true
	}
	metrics := ensureHTTPMessageMetrics(x.entry.Response)
	if x.sim != nil {
		metrics.BodySize = x.observation.Response.BodySize
	}
	if created {
		metrics.HeaderSize = -1
	}
	metrics.EndedAtMicros = timestampAtOrAfter(event.Timestamp.UnixMicro(), metrics.StartedAtMicros)
	if event.Error != nil {
		metrics.State = stateForCaptureError(x.ctx, event.Error)
	} else if !event.Complete {
		metrics.State = HTTPMessageStateCanceled
	} else {
		metrics.State = HTTPMessageStateCompleted
	}
	x.publishMetricsLocked(x.shouldEmitResponseMetricsLocked())
}

func (x *captureExchange) markBodylessResponseSize() {
	x.mu.Lock()
	defer x.mu.Unlock()
	if !x.awaitDownstreamSend {
		defer x.settle()
	}
	if x.entry.Response == nil {
		return
	}
	metrics := ensureHTTPMessageMetrics(x.entry.Response)
	if !x.downstreamResponse || x.sim == nil {
		metrics.BodySize = 0
	}
	x.publishMetricsLocked(x.shouldEmitResponseMetricsLocked())
}

func (x *captureExchange) requestBodyFinished(size int64, complete bool, readErr error) {
	x.requestBodyCount(0, size)
}

func (x *captureExchange) requestBodyCount(version int, size int64) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if version != x.bodyRevision || x.entry.Request == nil {
		return
	}
	if x.sim != nil {
		x.observation.Request.BodySize = size
	}
	ensureHTTPMessageMetrics(x.entry.Request).BodySize = size
	x.publishMetricsLocked(false)
}

func (x *captureExchange) endRequestLocked() {
	if x.releaseRequest != nil {
		x.releaseRequest()
		x.releaseRequest = nil
	}
}

func (x *captureExchange) responseBodyFinished(size int64, complete bool, readErr error) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if !x.awaitDownstreamSend {
		defer x.settle()
	}
	if x.downstreamResponse {
		return
	}
	message := x.entry.Response
	if message == nil {
		return
	}
	metrics := ensureHTTPMessageMetrics(message)
	metrics.BodySize = size
	x.publishMetricsLocked(x.shouldEmitResponseMetricsLocked())
}

func timestampAtOrAfter(value, lowerBound int64) int64 {
	if lowerBound >= 0 && value < lowerBound {
		return lowerBound
	}
	return value
}

func (x *captureExchange) fail(err error) {
	x.mu.Lock()
	defer x.mu.Unlock()
	defer x.endRequestLocked()
	x.refreshConnectionTimingsLocked()
	now := time.Now()
	state := stateForCaptureError(x.ctx, err)
	if x.sim != nil {
		for _, m := range []*HTTPMessageMetrics{&x.observation.Request, &x.observation.Response, &x.observation.Downstream} {
			if m.State == HTTPMessageStatePending {
				m.State = state
			}
		}
	}
	if x.entry.Request != nil {
		metrics := ensureHTTPMessageMetrics(x.entry.Request)
		if metrics.State != HTTPMessageStateCompleted {
			metrics.State = state
		}
	}
	if x.entry.Response == nil {
		x.entry.Response = &HTTPMessage{}
	}
	metrics := ensureHTTPMessageMetrics(x.entry.Response)
	metrics.HeaderSize = -1
	metrics.BodySize = -1
	metrics.State = state
	x.entry.Error = &TrafficError{Timestamp: now, Error: err.Error()}
	x.publishFailureLocked()
	x.settle()
}

func (x *captureExchange) fillResponseTrailers(response *http.Response) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if response == nil || x.entry.Response == nil || x.responseBodyRewritten {
		return
	}
	fields, truncated, orderUnavailable := completeResponseTrailerFields(
		response,
		mitmproxy.ResponseWireHeaderBlocks(response),
	)
	if fields == nil {
		return
	}
	x.entry.Response.TrailerFields = fields
	x.entry.Response.TrailersTruncated = truncated
	x.entry.Response.TrailerOrderUnavailable = orderUnavailable
	x.publishResponseTrailersLocked()
}

func (x *captureExchange) publishMetricsLocked(emit bool) {
	x.snapshotConditionLocked()
	x.service.trafficPublishMu.Lock()
	defer x.service.trafficPublishMu.Unlock()
	stored := x.service.storeTrafficMetrics(x.entry)
	if stored == nil {
		return
	}
	if !x.published {
		x.service.emitTraffic(stored)
		x.published = true
		return
	}
	if emit {
		x.service.emitTrafficPatch(stored, newTrafficMetricsPatch(stored))
	}
}

func (x *captureExchange) shouldEmitResponseMetricsLocked() bool {
	if x.entry.Response == nil || x.entry.Response.Metrics == nil {
		return false
	}
	metrics := x.entry.Response.Metrics
	if metrics.State == HTTPMessageStateCompleted {
		return metrics.EndedAtMicros >= 0 && metrics.BodySize >= 0
	}
	return metrics.State == HTTPMessageStateFailed || metrics.State == HTTPMessageStateCanceled
}

func (x *captureExchange) publishResponseHeadersLocked() {
	x.snapshotConditionLocked()
	x.service.trafficPublishMu.Lock()
	defer x.service.trafficPublishMu.Unlock()
	stored := x.service.storeTrafficResponseHeaders(x.entry)
	if stored == nil {
		return
	}
	if !x.published {
		x.service.emitTraffic(stored)
		x.published = true
		return
	}
	x.service.emitTrafficPatch(stored, newTrafficResponseHeadersPatch(stored))
}

func (x *captureExchange) publishResponseTrailersLocked() {
	x.service.trafficPublishMu.Lock()
	defer x.service.trafficPublishMu.Unlock()
	stored := x.service.storeTrafficResponseTrailers(x.entry)
	if stored == nil {
		return
	}
	if !x.published {
		x.service.emitTraffic(stored)
		x.published = true
		return
	}
	x.service.emitTrafficPatch(stored, newTrafficResponseTrailersPatch(stored))
}

func (x *captureExchange) publishFailureLocked() {
	x.snapshotConditionLocked()
	x.service.trafficPublishMu.Lock()
	defer x.service.trafficPublishMu.Unlock()
	stored := x.service.storeTrafficFailure(x.entry)
	if stored == nil {
		return
	}
	if !x.published {
		x.service.emitTraffic(stored)
		x.published = true
		return
	}
	x.service.emitTrafficPatch(stored, newTrafficFailurePatch(stored))
}

func newTrafficPatch(entry *TrafficEntry) TrafficEntryPatch {
	state := entry.BreakpointState
	return TrafficEntryPatch{TrafficID: entry.ID, Revision: entry.Revision, RewriteExecutions: entry.RewriteExecutions, BreakpointState: &state, BreakpointExecutions: entry.BreakpointExecutions, ResponseMetricsSource: entry.ResponseMetricsSource, NetworkConditions: entry.NetworkConditions}
}

func newTrafficMetricsSection(entry *TrafficEntry) *TrafficMetricsPatch {
	metrics := &TrafficMetricsPatch{}
	if entry.Metadata != nil {
		metrics.Connection = entry.Metadata.ConnectionTimings
	}
	if entry.Request != nil && entry.Request.Metrics != nil {
		metrics.Request = entry.Request.Metrics
	}
	if entry.Response != nil && entry.Response.Metrics != nil {
		metrics.Response = entry.Response.Metrics
	}
	if metrics.Request == nil && metrics.Response == nil && metrics.Connection == nil {
		return nil
	}
	return metrics
}

func newTrafficMetricsPatch(entry *TrafficEntry) TrafficEntryPatch {
	patch := newTrafficPatch(entry)
	if !entry.StartedAt.IsZero() {
		startedAt := entry.StartedAt
		patch.StartedAt = &startedAt
	}
	patch.Metrics = newTrafficMetricsSection(entry)
	return patch
}

func newTrafficResponseHeadersPatch(entry *TrafficEntry) TrafficEntryPatch {
	patch := newTrafficMetricsPatch(entry)
	if entry.Response != nil {
		patch.ResponseHeaders = &TrafficResponseHeadersPatch{
			StatusCode:             entry.StatusCode,
			Status:                 entry.Status,
			Proto:                  entry.Response.Proto,
			HeaderFields:           entry.Response.HeaderFields,
			HeadersTruncated:       entry.Response.HeadersTruncated,
			HeaderOrderUnavailable: entry.Response.HeaderOrderUnavailable,
		}
	}
	return patch
}

func newTrafficResponseTrailersPatch(entry *TrafficEntry) TrafficEntryPatch {
	patch := newTrafficPatch(entry)
	if entry.Response != nil {
		patch.ResponseTrailers = &TrafficResponseTrailersPatch{
			TrailerFields:           entry.Response.TrailerFields,
			TrailersTruncated:       entry.Response.TrailersTruncated,
			TrailerOrderUnavailable: entry.Response.TrailerOrderUnavailable,
		}
	}
	return patch
}

func newTrafficFailurePatch(entry *TrafficEntry) TrafficEntryPatch {
	patch := newTrafficMetricsPatch(entry)
	patch.Error = entry.Error
	return patch
}

func newTrafficProcessPatch(entry *TrafficEntry) TrafficEntryPatch {
	patch := newTrafficPatch(entry)
	if entry.Metadata != nil {
		patch.Process = entry.Metadata.Process
	}
	return patch
}

func stateForCaptureError(ctx context.Context, err error) HTTPMessageState {
	return transferErrorState(ctx, err, false)
}

// A downstream close can race a known incomplete transfer. Preserve the
// cause while it is still a typed error, before publishing or writing HBIN.
func transferErrorState(ctx context.Context, err error, canceled bool) HTTPMessageState {
	var ctxErr error
	if ctx != nil {
		ctxErr = ctx.Err()
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, context.DeadlineExceeded) || errors.Is(ctxErr, context.DeadlineExceeded) {
		return HTTPMessageStateFailed
	}
	if canceled || errors.Is(err, context.Canceled) || ctxErr != nil {
		return HTTPMessageStateCanceled
	}
	return HTTPMessageStateFailed
}

// transferCountingBody observes entity payload bytes after transfer framing
// has been removed by xhttp but before FlowLens decodes Content-Encoding.
type transferCountingBody struct {
	source   io.ReadCloser
	expected int64
	onDone   func(size int64, complete bool, err error)
	mu       sync.Mutex
	size     int64
	done     bool
	closed   bool
	closeErr error
}

func observeTransferBody(
	source io.ReadCloser,
	expected int64,
	onDone func(size int64, complete bool, err error),
) io.ReadCloser {
	if source == nil || source == http.NoBody {
		return source
	}
	return &transferCountingBody{source: source, expected: expected, onDone: onDone}
}

func (b *transferCountingBody) Read(p []byte) (int, error) {
	n, err := b.source.Read(p)
	b.mu.Lock()
	b.size += int64(n)
	if err != nil {
		b.finishLocked(err == io.EOF, err)
	}
	b.mu.Unlock()
	return n, err
}

func (b *transferCountingBody) Close() error {
	b.mu.Lock()
	if !b.closed {
		b.closeErr = b.source.Close()
		b.closed = true
	}
	if !b.done {
		complete := b.closeErr == nil && b.expected >= 0 && b.size == b.expected
		b.finishLocked(complete, b.closeErr)
	}
	err := b.closeErr
	b.mu.Unlock()
	return err
}

func (b *transferCountingBody) finishLocked(complete bool, err error) {
	if b.done {
		return
	}
	b.done = true
	if err == io.EOF {
		err = nil
	}
	if b.onDone != nil {
		b.onDone(b.size, complete, err)
	}
}
