package proxyservice

import (
	"io"

	bodycache "github.com/josexy/flowlens/internal/pkg/body_cache"
	breakpointservice "github.com/josexy/flowlens/internal/services/breakpoint_service"
)

// retainBreakpointBody copies only a complete local snapshot. The caller still
// owns the breakpoint spool and exchange hold; this phase's transport capture
// has not started. Neither forwarding readers nor transport callbacks are used.
func (s *ProxyService) retainBreakpointBody(entry *TrafficEntry, owner *breakpointBodyOwner, request bool) error {
	if entry == nil || owner == nil || !owner.buffered || owner.info.Availability != "available" {
		return nil
	}
	if !owner.decodedOK && owner.info.Size != 0 && !hasUnsupportedContentEncoding(owner.info.ContentEncoding) {
		return nil
	}
	payload := owner.decoded
	if payload.Size() < 0 || payload.Size() > breakpointservice.MaxBodyBytes {
		return nil
	}
	threshold := s.getCacheThreshold()
	s.captureLifecycleMu.RLock()
	defer s.captureLifecycleMu.RUnlock()
	if !s.isCurrentTrafficEntryLocked(entry) {
		return nil
	}
	if s.captureAttachPrecheckHook != nil {
		s.captureAttachPrecheckHook()
	}
	// Abort has already canceled the reservation context. Open the owned local
	// payload directly, and close it before the caller cleans up its spool.
	reader, err := payload.Open()
	if err != nil {
		return err
	}
	defer reader.Close()
	s.bodyCacheMu.RLock()
	defer s.bodyCacheMu.RUnlock()
	cache := s.bodyCache
	kind := bodycache.KindRequest
	if !request {
		kind = bodycache.KindResponse
	}
	captured := newCapturedBody(entry.ID, kind, threshold, cache)
	attached := false
	defer func() {
		if !attached {
			captured.Abort()
			if cache != nil {
				cache.DeleteKind(entry.ID, kind)
			}
		}
	}()
	buffer := make([]byte, CHUNK_SIZE)
	for remaining := payload.Size(); remaining > 0; {
		n, err := io.ReadFull(reader, buffer[:min(int64(len(buffer)), remaining)])
		if err != nil {
			return err
		}
		captured.Write(buffer[:n])
		remaining -= int64(n)
	}
	captured.Close()

	value, _ := s.trafficBodies.LoadOrStore(entry.ID, &TrafficBodies{liveState: 1})
	bodies := value.(*TrafficBodies)
	mu, target := &bodies.lockReqBody, &bodies.requestBody
	if !request {
		mu, target = &bodies.lockRespBody, &bodies.responseBody
	}
	mu.Lock()
	// Deletion marks the entry before removing its bodies. Recheck after
	// attachment just as live stream capture does, so either side cleans up.
	if s.isCurrentTrafficEntryLocked(entry) {
		*target = captured
		attached = true
	}
	mu.Unlock()
	if !attached {
		s.trafficBodies.CompareAndDelete(entry.ID, bodies)
		abortTrafficBodies(bodies)
	}
	return nil
}
