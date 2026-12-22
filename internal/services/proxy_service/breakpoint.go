package proxyservice

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/josexy/flowlens/internal/pkg/grpcwire"
	"github.com/josexy/flowlens/internal/pkg/logger"
	breakpointservice "github.com/josexy/flowlens/internal/services/breakpoint_service"
	"github.com/josexy/mitmproxy-go/v2"
	http "github.com/josexy/xhttp"
)

// SetBreakpointService wires the live proxy to rule readiness and the pause
// broker. Synthetic sends and resend do not consult this service.
func SetBreakpointService(s *ProxyService, rules *breakpointservice.BreakpointService) {
	s.breakpointService = rules
}

type BreakpointExecution = breakpointservice.BreakpointExecution

func breakpointExecutionsLiveSize(executions []BreakpointExecution) int {
	size := len(executions) * liveFieldOverhead
	for _, e := range executions {
		size += len(e.Phase) + len(e.RuleID) + len(e.RuleName) + len(e.Outcome) + len(e.Reason)
	}
	return size
}

func initialTransformLayout(blocks []http.HeaderBlock) []http.HeaderField {
	for _, block := range blocks {
		if block.Kind == http.HeaderBlockInitial {
			return slices.Clone(block.Fields)
		}
	}
	return nil
}
func (r rewriteResult) block() http.HeaderBlock {
	block := rewriteBlock(r.fields, "")
	used := make([]bool, len(r.layout))
	assigned := make([]bool, len(block.Fields))
	// Preserve HPACK sensitivity across value changes without borrowing the
	// original field ordering again after a preceding transform.
	for _, exact := range []bool{true, false} {
		for i, f := range block.Fields {
			if assigned[i] {
				continue
			}
			for j, old := range r.layout {
				if !used[j] && strings.EqualFold(old.Name, f.Name) && (!exact || old.Value == f.Value) {
					block.Fields[i].Sensitive = old.Sensitive
					used[j], assigned[i] = true, true
					break
				}
			}
		}
	}
	return block
}
func eligibleHTTPExchange(req *http.Request) bool {
	return req != nil && req.URL != nil && req.Method != http.MethodConnect && !strings.EqualFold(req.Header.Get("Upgrade"), "websocket") &&
		!grpcwire.Native(req.Method, req.ProtoMajor, req.Header.Get("Content-Type"))
}
func (s *ProxyService) matchBreakpointRequest(req *http.Request) []breakpointservice.Rule {
	if s.breakpointService == nil || !eligibleHTTPExchange(req) {
		return nil
	}
	return s.breakpointService.Snapshot().Match(req.Method, req.URL.String())
}

// breakpointEscapedPath is the path of a request target, "/" when empty.
func breakpointEscapedPath(u *url.URL) string {
	if path := u.EscapedPath(); path != "" {
		return path
	}
	return "/"
}
func hasResponseBreakpoint(rules []breakpointservice.Rule) bool {
	return slices.ContainsFunc(rules, func(r breakpointservice.Rule) bool { return r.BreakResponse })
}

func (x *captureExchange) breakpointTrafficRef() *breakpointservice.TrafficRef {
	if x == nil {
		return nil
	}
	return &breakpointservice.TrafficRef{CaptureGeneration: x.entry.captureGeneration, TrafficID: x.entry.ID}
}
func (x *captureExchange) publishBreakpoint(state string, execution *BreakpointExecution) {
	if x == nil {
		return
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	x.entry.BreakpointState = state
	if execution != nil {
		value := *execution
		runes := []rune(value.Reason)
		value.Reason = string(runes[:min(len(runes), 512)])
		next := append(slices.Clone(x.entry.BreakpointExecutions), value)
		if len(next) > 64 {
			next = slices.Clone(next[len(next)-64:])
		}
		x.entry.BreakpointExecutions = next
	}
	x.service.trafficPublishMu.Lock()
	defer x.service.trafficPublishMu.Unlock()
	if x.service.storeTrafficEntry(x.entry) {
		x.service.emitTraffic(x.entry)
	}
}
func (x *captureExchange) installBreakpointMessage(m *effectiveHTTPMessage) {
	if x == nil {
		return
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	if m.resp == nil {
		x.entry.Method, x.entry.URL, x.entry.Host, x.entry.Path = m.req.Method, m.req.URL.String(), m.req.Host, m.req.URL.Path
		x.entry.Request.HeaderFields = slices.Clone(m.result.fields)
		x.entry.Request.HeadersTruncated, x.entry.Request.HeaderOrderUnavailable = m.result.truncated, m.result.unavailable
	} else {
		x.entry.StatusCode, x.entry.Status = m.resp.StatusCode, m.resp.Status
		x.entry.Response.HeaderFields = slices.Clone(m.result.fields)
		x.entry.Response.HeadersTruncated, x.entry.Response.HeaderOrderUnavailable = m.result.truncated, m.result.unavailable
		x.responseBodyRewritten = x.responseBodyRewritten || m.result.bodyChanged
	}
	x.service.trafficPublishMu.Lock()
	defer x.service.trafficPublishMu.Unlock()
	if x.service.storeTrafficEntry(x.entry) {
		x.service.emitTraffic(x.entry)
	}
}

func (m *effectiveHTTPMessage) apply(p *preparedBreakpointDecision) error {
	if p != nil {
		m.result.fields = p.fields
		m.result.changed = m.result.changed || p.changed
		m.result.bodyChanged = m.result.bodyChanged || p.bodyChanged
		if p.bodyChanged {
			_ = m.body.Close()
			m.body.forward, p.body = p.body, nil
		}
	}
	if m.resp == nil {
		m.req.Body = m.body.take()
		if p == nil || !p.changed {
			return nil
		}
		m.req = m.req.Clone(m.req.Context())
		m.req.Method, m.req.Host = p.method, p.host
		m.req.URL.Path, m.req.URL.RawPath, m.req.URL.RawQuery = p.path, p.rawPath, p.rawQuery
		m.req.Header = rewriteHeaderMap(p.fields)
		if p.bodyChanged {
			m.req.ContentLength = p.length
			m.req.GetBody = nil
			m.req.TransferEncoding = nil
			m.req.Trailer = nil
		}
		next, err := mitmproxy.WithRequestHeaderBlock(m.req, m.result.block())
		if err != nil {
			return err
		}
		m.req = next
	} else {
		m.resp.Body = m.body.take()
		if p == nil || !p.changed {
			return nil
		}
		m.resp.Header = rewriteHeaderMap(p.fields)
		if m.resp.StatusCode != p.status {
			m.resp.StatusCode = p.status
			m.resp.Status = fmt.Sprintf("%d %s", p.status, http.StatusText(p.status))
		}
		if p.bodyChanged {
			m.resp.ContentLength = p.length
			m.resp.TransferEncoding = nil
			m.resp.Trailer = nil
		}
		if err := mitmproxy.SetResponseHeaderBlock(m.resp, m.result.block()); err != nil {
			return err
		}
	}
	// Future pauses inherit this effective layout and its sensitivity metadata.
	m.result.layout = m.result.block().Fields
	return nil
}

func (s *ProxyService) runBreakpoints(ctx context.Context, m *effectiveHTTPMessage, rules []breakpointservice.Rule, originalMethod, originalURL string, x *captureExchange) (paused bool, err error) {
	phase := breakpointservice.Request
	if m.resp != nil {
		phase = breakpointservice.Response
	}
	matched := make([]breakpointservice.Rule, 0, len(rules))
	for _, r := range rules {
		if phase == breakpointservice.Request && r.BreakRequest || phase == breakpointservice.Response && r.BreakResponse {
			matched = append(matched, r)
		}
	}
	for i, rule := range matched {
		reservation, reserveErr := s.breakpointService.Broker.Reserve(ctx, phase)
		summary := BreakpointExecution{Phase: phase, RuleID: rule.ID, RuleName: rule.Name}
		if reserveErr != nil {
			if errors.Is(reserveErr, breakpointservice.ErrDisabled) {
				break
			}
			var full *breakpointservice.QueueFullError
			if errors.As(reserveErr, &full) {
				summary.Outcome, summary.Reason = "skipped", breakpointservice.SkipQueueFull
				x.publishBreakpoint("", &summary)
				if full.Notify {
					s.breakpointService.Events.Skipped.Publish(breakpointservice.Skipped{Traffic: x.breakpointTrafficRef(), Execution: summary, QueueRevision: full.QueueRevision})
				}
				break
			}
			return paused, fmt.Errorf("breakpoint %q: %v: %w", rule.Name, reserveErr, mitmproxy.ErrDropHTTP)
		}
		var skipRemaining bool
		err = func() error {
			defer reservation.Release()
			prepareCtx, cancel := context.WithCancel(ctx)
			defer cancel()
			stop := context.AfterFunc(reservation.Context(), func() {
				if !reservation.Forwarding() {
					cancel()
				}
			})
			defer stop()
			body, length := m.req.Body, m.req.ContentLength
			if m.resp != nil {
				body, length = m.resp.Body, m.resp.ContentLength
				if responseHasNoEntityBody(m.req.Method, m.resp) {
					length = 0
					body = http.NoBody
				}
			}
			owner, skip, prepareErr := prepareBreakpointBody(prepareCtx, m.req, body, length, m.result.fields, m.resp == nil)
			m.body = owner
			defer owner.Close()
			if prepareErr != nil {
				return prepareErr
			}
			if skip {
				summary.Outcome, summary.Reason = "skipped", breakpointservice.SkipRequestTooLarge
				if owner.info.Availability == breakpointBodyTimedOut {
					summary.Reason = breakpointservice.SkipRequestTimedOut
				}
				x.publishBreakpoint("", &summary)
				s.breakpointService.Events.Skipped.Publish(breakpointservice.Skipped{Traffic: x.breakpointTrafficRef(), Execution: summary})
				skipRemaining = true
				return m.apply(nil)
			}
			m.query = breakpointservice.ParseQuery(m.req.URL.RawQuery)
			pending := breakpointservice.Pending{RuleID: rule.ID, RuleName: rule.Name, RuleIndex: i + 1, RuleCount: len(matched), Method: m.req.Method, OriginalMethod: originalMethod, URL: m.req.URL.String(), OriginalURL: originalURL, Path: breakpointEscapedPath(m.req.URL), Protocol: m.req.Proto, Headers: breakpointOrdinaryHeaders(m.result.fields), Body: owner.info, Traffic: x.breakpointTrafficRef()}
			if m.resp == nil {
				pending.Query = m.query
			} else {
				pending.StatusCode = m.resp.StatusCode
			}
			var reader breakpointservice.BodyReader
			if owner.buffered {
				reader = owner
			}
			var started time.Time
			result, actuallyPaused, pauseErr := reservation.Pause(pending, reader, m.validate, func() {
				started = time.Now()
				x.publishBreakpoint(string(phase), nil)
			})
			paused = paused || actuallyPaused
			if actuallyPaused {
				summary.WaitDurationMicros = time.Since(started).Microseconds()
			}
			if result.Prepared != nil {
				defer result.Prepared.Close()
			}
			if pauseErr != nil || result.Action == breakpointservice.Abort {
				if pauseErr == nil && actuallyPaused && x != nil {
					if err := s.retainBreakpointBody(x.entry, owner, m.resp == nil); err != nil {
						logger.G().Warnf("[%d] retain aborted breakpoint body: %v", x.entry.ID, err)
					}
				}
				summary.Outcome, summary.Reason = "aborted", "aborted by breakpoint"
				if pauseErr != nil {
					summary.Reason = pauseErr.Error()
				}
				x.publishBreakpoint("", &summary)
				return errors.New(summary.Reason)
			}
			prepared, _ := result.Prepared.(*preparedBreakpointDecision)
			if err := m.apply(prepared); err != nil {
				return err
			}
			summary.Outcome = "executed"
			x.installBreakpointMessage(m)
			x.publishBreakpoint("", &summary)
			skipRemaining = result.Action == breakpointservice.ExecuteSkipRemaining
			return nil
		}()
		if err != nil {
			x.publishBreakpoint("", nil)
			return paused, fmt.Errorf("breakpoint %q: %v: %w", rule.Name, err, mitmproxy.ErrDropHTTP)
		}
		if skipRemaining {
			break
		}
	}
	return paused, nil
}
