package store

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/josexy/flowlens/internal/desktop/logic"
	"github.com/josexy/flowlens/internal/desktop/runtime"
	"github.com/josexy/flowlens/internal/pkg/logger"
	proxyservice "github.com/josexy/flowlens/internal/services/proxy_service"
)

// TrafficEntryCap is how many requests the interface keeps.
const TrafficEntryCap = 5000

const (
	trafficEntryBatchInterval  = 100 * time.Millisecond
	liveUpdateBatchInterval    = 100 * time.Millisecond
	statisticsDebounceInterval = 300 * time.Millisecond
	trafficPatchBufferPerEntry = 16

	jobTrafficBody      = "traffic:inspection"
	maxPendingLive      = 512
	maxPendingLiveBytes = 4 << 20

	jobTrafficInitial    = "traffic:initial"
	jobTrafficRecover    = "traffic:recover"
	jobTrafficStatistics = "traffic:statistics"
	jobTrafficClear      = "traffic:clear"
)

// TrafficBackend is the capture service as the traffic store uses it.
type TrafficBackend interface {
	GetTraffic() []*logic.TrafficEntry
	GetStatistics() proxyservice.TrafficStatistics
	ClearTraffic() error
	DeleteTraffic(ids []uint64)
	SubscribeTrafficDetail(id, generation uint64) func()
	InspectTrafficEntry(ctx context.Context, id, generation uint64) (*logic.TrafficEntry, error)
	InspectTrafficBody(ctx context.Context, id, generation uint64) (*proxyservice.TrafficBodyView, error)
	GetTrafficBodyView(id uint64) (*proxyservice.TrafficBodyView, error)
}

type initialTrafficBuffer struct {
	active     bool
	entries    *orderedMap[*logic.TrafficEntry]
	patches    *orderedMap[[]*logic.TrafficPatch]
	deletedIDs *orderedMap[struct{}]
	evicted    uint64
}

func (b *initialTrafficBuffer) clear() {
	b.entries.Clear()
	b.patches.Clear()
	b.deletedIDs.Clear()
	b.evicted = 0
}

// utf8StreamDecoder decodes text arriving in arbitrary chunks. A character
// split across chunks is held until its remaining bytes arrive, a byte order
// mark at the start is removed, and invalid bytes become U+FFFD.
type utf8StreamDecoder struct {
	pending []byte
	started bool
}

func (d *utf8StreamDecoder) decode(chunk []byte) string {
	data := chunk
	if len(d.pending) > 0 {
		data = append(d.pending, chunk...)
		d.pending = nil
	}
	if !d.started {
		if len(data) < 3 && len(data) > 0 && strings.HasPrefix("\xef\xbb\xbf", string(data)) {
			d.pending = append([]byte(nil), data...)
			return ""
		}
		d.started = len(data) > 0
		data = []byte(strings.TrimPrefix(string(data), "\xef\xbb\xbf"))
	}
	end := len(data)
	for back := 1; back < utf8.UTFMax && back <= len(data); back++ {
		position := len(data) - back
		if utf8.RuneStart(data[position]) {
			if !utf8.FullRune(data[position:]) {
				end = position
			}
			break
		}
	}
	if end < len(data) {
		d.pending = append([]byte(nil), data[end:]...)
	}
	return strings.ToValidUTF8(string(data[:end]), "�")
}

// TrafficStore holds the live capture: at most TrafficEntryCap entries in
// ascending ID order. Newer events and backend snapshots are reconciled by
// revision, and a lost event leads to recovery from a backend snapshot.
type TrafficStore struct {
	trafficChanges
	detailTransition
	pendingChanges, statisticsChanges changes
	rt                                Runtime
	backend                           TrafficBackend
	clock                             Clock
	router                            *EventRouter

	// Entries is in ascending ID order. Treat it as read-only.
	Entries []*logic.TrafficEntry
	// EntriesVersion changes whenever Entries does.
	EntriesVersion uint64
	// EvictionVersion changes whenever old entries leave the window.
	EvictionVersion uint64

	Selected        *logic.TrafficEntry
	SelectedCount   int
	BodyView        *proxyservice.TrafficBodyView
	BodyViewLoading bool
	// BodyViewVersion changes whenever BodyView does.
	BodyViewVersion uint64
	ShowDetailPanel bool
	Statistics      proxyservice.TrafficStatistics
	Highlights      map[uint64]string
	// PendingFocusID asks the table to reveal an entry; zero means none.
	PendingFocusID uint64
	// OnReset releases views derived from a discarded capture, even when hidden.
	OnReset func()

	index          map[uint64]int
	surfaceActive  bool
	paused         bool
	pausedEntries  *orderedMap[*logic.TrafficEntry]
	pending        *orderedMap[*logic.TrafficEntry]
	stopBatch      func()
	evictedThrough uint64

	generation      uint64
	snapshotEpoch   uint64
	recoveryEpoch   uint64
	initial         *initialTrafficBuffer
	offs            []func()
	resyncRequested bool
	resyncInFlight  bool

	loadedBodyEntry uint64
	bodyWanted      bool
	bodyRead        chan struct{}
	bodySequence    uint64
	deleteSequence  uint64
	terminalRefresh logic.TerminalBodyRefreshQueue
	stopStats       func()

	pendingLive      []proxyservice.TrafficLiveUpdate
	grpc             *rpcSubscription
	stopLive         func()
	liveCursorEntry  uint64
	liveSSEOffset    int64
	liveSSEDecoder   *utf8StreamDecoder
	liveSSEBody      *strings.Builder // the published live SSE body, appended per chunk
	liveSSEReady     bool
	liveWSCount      int
	pendingLiveBytes int
	resnapshot       bool
	liveReady        bool
	desiredLive      uint64
	appliedLive      uint64
	offLive          func()
	inspectionJob    string

	watched    bool
	watchEntry uint64
	watchPanel bool
}

// NewTrafficStore returns an empty store.
func NewTrafficStore(rt Runtime, backend TrafficBackend, router *EventRouter, clock Clock) *TrafficStore {
	if clock == nil {
		clock = dispatcherClock{dispatcher: rt.Dispatcher}
	}
	s := newLiveInspector(rt, backend, clock)
	s.router = router
	s.Highlights = map[uint64]string{}
	s.index = map[uint64]int{}
	s.pausedEntries = newOrderedMap[*logic.TrafficEntry]()
	s.pending = newOrderedMap[*logic.TrafficEntry]()
	return s
}

// A window uses only the inspector. It never loads a table or subscribes
// another copy of the capture list to the event router.
func newLiveInspector(rt Runtime, backend TrafficBackend, clock Clock) *TrafficStore {
	s := &TrafficStore{
		rt: rt, backend: backend, clock: clock, surfaceActive: true,
		liveSSEDecoder: &utf8StreamDecoder{}, bodyRead: make(chan struct{}, 1),
	}
	s.inspectionJob = fmt.Sprintf("%s:%p", jobTrafficBody, s)
	s.syncDetail()
	return s
}

// PendingLiveEntryCount returns how many new requests wait while reading.
func (s *TrafficStore) PendingLiveEntryCount() int {
	s.pendingChanges.Observe()
	return s.pausedEntries.Len()
}

// LiveEvictionPaused reports whether the window is held for reading.
func (s *TrafficStore) LiveEvictionPaused() bool { return s.paused }

func (s *TrafficStore) selectedID() uint64 {
	if s.Selected == nil {
		return 0
	}
	return s.Selected.ID
}

func (s *TrafficStore) setBodyView(view *proxyservice.TrafficBodyView) {
	s.BodyView = view
	s.BodyViewVersion++
}

// trafficChanges separates batch delivery from selection and presentation.
// An installation may reuse all the numeric IDs of the previous source.
type trafficChanges struct {
	entries, marks, focus, counts changes
	sourceEpoch                   uint64
	connections                   connectionOwners
	connectionSource              *trafficChanges
	pinned                        map[uint64]*PinnedDetail
}

func (t *trafficChanges) ObserveEntries() uint64 { return t.entries.Observe() }
func (t *trafficChanges) ObserveMarks() uint64   { return t.marks.Observe() }
func (t *trafficChanges) ObserveFocus() uint64   { return t.focus.Observe() }
func (t *trafficChanges) ObserveCounts() uint64  { return t.counts.Observe() }
func (t *trafficChanges) Generation() uint64     { return t.sourceEpoch }

func (s *TrafficStore) ObserveStatistics() uint64 { return s.statisticsChanges.Observe() }
func (s *TrafficStore) SetSelectedCount(n int) {
	if s.SelectedCount != n {
		s.SelectedCount = n
		s.counts.publish()
	}
}

func (s *TrafficStore) entriesChanged() { s.EntriesVersion++; s.entries.publish() }

// syncDetail reacts to a change of the selected entry or the detail panel.
func (s *TrafficStore) syncDetail() {
	id := s.selectedID()
	first := !s.watched
	// Returning to the starting row still needs a fresh live subscription
	// and snapshot because the stream was detached during navigation.
	resuming := s.deferred
	if !first && !resuming && id == s.watchEntry && s.ShowDetailPanel == s.watchPanel {
		return
	}
	s.deferred = false
	defer s.detailChanges.publish()
	changed := id != s.watchEntry
	opening := !s.watchPanel && s.ShowDetailPanel && !changed
	s.watched, s.watchEntry, s.watchPanel = true, id, s.ShowDetailPanel
	if !opening {
		// Detach before releasing any viewer. Only the incoming panes
		// can request a subscription for the new selection.
		s.setDesiredLive(0)
		s.terminalRefresh.Cancel()
		s.resetBody()
	}
	if s.retained != nil {
		if !s.inspecting() || s.retained.Body == nil && !s.retained.grpc {
			s.ReleaseRetainedDetail()
		} else {
			// Keyboard navigation defers the read. Once it starts, all
			// subsequent changes share this snapshot and deadline.
			s.startDeadline(s.clock)
		}
	} else if (changed || !s.ShowDetailPanel) && s.OnDetailReset != nil {
		s.OnDetailReset()
	}
}

// SetBodyDemand reports when the panel should drop its full-body viewers.
// A gRPC reader of the same selection owns its subscription separately.
func (s *TrafficStore) SetBodyDemand(want bool) (released bool) {
	want = want && s.inspecting() && logic.CapabilitiesOf(s.Selected).CanLoadBody
	if s.bodyWanted == want {
		return false
	}
	defer s.detailChanges.publish()
	if !want {
		if s.grpc == nil {
			s.setDesiredLive(0)
		}
		s.terminalRefresh.Cancel()
		s.resetHTTPBody()
		return true
	}
	s.bodyWanted = true
	s.terminalRefresh.Activate(s.selectedID())
	s.ensureBodyLoaded()
	return false
}

func (s *TrafficStore) setDesiredLive(id uint64) {
	s.desiredLive = id
	if !s.liveReady || s.appliedLive == id {
		return
	}
	s.appliedLive = id
	if s.offLive != nil {
		s.offLive()
		s.offLive = nil
	}
	if id != 0 {
		s.offLive = s.backend.SubscribeTrafficDetail(id, s.Selected.CaptureGeneration())
	}
}

// SetShowDetailPanel opens or closes the detail panel.
func (s *TrafficStore) SetShowDetailPanel(show bool) {
	if !show {
		s.rt.releaseTrafficMemory(0, s.BodyView)
	}
	s.ShowDetailPanel = show
	s.syncDetail()
}

func (s *TrafficStore) resetBody() {
	s.stopGRPC()
	s.resetHTTPBody()
}

func (s *TrafficStore) resetHTTPBody() {
	if s.rt.Jobs != nil {
		s.rt.Jobs.Cancel(s.inspectionJob)
	}
	s.bodyWanted = false
	if s.BodyView != nil {
		s.setBodyView(nil)
	}
	s.BodyViewLoading = false
	s.loadedBodyEntry = 0
	s.resetLiveReconciliation()
}

// DeferDetail follows keyboard selection without subscribing to each row.
// Keep the original view inert and invalidate any outstanding body read.
func (s *TrafficStore) DeferDetail(entry *logic.TrafficEntry) {
	if !s.deferred {
		s.deferred = true
		s.retainDetail()
		s.setDesiredLive(0)
		s.terminalRefresh.Cancel()
		s.resetBody()
		defer s.detailChanges.publish()
	}
	s.Selected = entry
}

func (s *TrafficStore) retainDetail() {
	if s.retained == nil {
		s.retained = &DetailSnapshot{
			Entry: s.Selected, Body: s.BodyView, Version: s.BodyViewVersion,
			Loading: s.BodyViewLoading, grpc: s.grpc != nil,
		}
	}
}

// Select makes entry the selected one; nil clears the selection and closes the
// detail panel.
func (s *TrafficStore) Select(entry *logic.TrafficEntry) {
	previous := s.selectedID()
	if entry != nil && previous == entry.ID && s.Selected != entry {
		defer s.detailChanges.publish()
	}
	// Native gRPC panes read frames through their own subscription. They
	// have a displayed payload even when no full HTTP body was requested.
	if entry != nil && previous != entry.ID && s.inspecting() && (s.BodyView != nil || s.grpc != nil) {
		s.retainDetail()
	}
	s.Selected = entry
	if entry == nil {
		s.ShowDetailPanel = false
	}
	s.syncDetail()
}

func (s *TrafficStore) inspecting() bool {
	return s.ShowDetailPanel && s.surfaceActive && !s.deferred
}

func (s *TrafficStore) ensureBodyLoaded() {
	if !s.bodyWanted || !s.inspecting() || s.Selected == nil {
		return
	}
	if s.BodyViewLoading {
		s.resnapshot = true
		return
	}
	s.BodyViewLoading = true
	s.resnapshot = false
	id, generation, backend, gate := s.selectedID(), s.Selected.CaptureGeneration(), s.backend, s.bodyRead
	s.setDesiredLive(id)
	runtime.Run(s.rt.Jobs, s.inspectionJob, func(ctx context.Context) (*proxyservice.TrafficBodyView, error) {
		// A superseded disk read may still be unwinding. Only one worker
		// can materialize a live selection at a time.
		select {
		case gate <- struct{}{}:
			defer func() { <-gate }()
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		return backend.InspectTrafficBody(ctx, id, generation)
	}, func(view *proxyservice.TrafficBodyView, err error) {
		if !s.inspecting() || !s.bodyWanted || s.selectedID() != id {
			return
		}
		defer s.detailChanges.publish()
		s.BodyViewLoading = false
		if err == nil && view == nil {
			err = fmt.Errorf("traffic body view %d was not returned", id)
		}
		if err != nil {
			// No valid offset is available after a failed read. Stop the
			// HTTP updates without disconnecting the other gRPC pane.
			s.ReleaseRetainedDetail()
			if s.grpc == nil {
				s.setDesiredLive(0)
			}
			s.resetLiveReconciliation()
			logger.G().Errorf("Failed to get traffic entry with body: %v", err)
		} else {
			s.setBodyView(view)
			s.loadedBodyEntry = id
			s.initLiveCursors(id, view)
		}
		if s.terminalRefresh.CompleteLoad(id) || s.resnapshot {
			s.ensureBodyLoaded()
		} else if len(s.pendingLive) > 0 {
			s.scheduleLiveFlush(0)
		}
	})
}

func (s *TrafficStore) refreshBodyForTerminalMessages(previous, next *logic.TrafficEntry) {
	sides := logic.NewTerminalMessageSides(previous, next)
	if len(sides) == 0 || s.selectedID() != next.ID || !s.bodyWanted || !s.inspecting() || !logic.CapabilitiesOf(next).CanLoadBody {
		return
	}
	s.terminalRefresh.Activate(next.ID)
	if s.terminalRefresh.Request(next.ID, sides, s.BodyViewLoading) {
		s.ensureBodyLoaded()
		s.detailChanges.publish()
	}
}

// GetBodyView loads the bodies of any entry, for actions such as copying.
// done receives nil for raw TCP entries and on failure.
func (s *TrafficStore) GetBodyView(entryID uint64, done func(*proxyservice.TrafficBodyView)) {
	if index, ok := s.index[entryID]; ok && logic.IsRawTCP(s.Entries[index]) {
		done(nil)
		return
	}
	s.bodySequence++
	key := fmt.Sprintf("traffic:body:%d", s.bodySequence)
	runtime.Run(s.rt.Jobs, key, func(context.Context) (*proxyservice.TrafficBodyView, error) {
		return s.backend.GetTrafficBodyView(entryID)
	}, func(view *proxyservice.TrafficBodyView, err error) {
		if err != nil {
			logger.G().Errorf("Failed to get traffic body view: %v", err)
			done(nil)
			return
		}
		done(view)
	})
}

func (s *TrafficStore) resetLiveReconciliation() {
	if s.stopLive != nil {
		s.stopLive()
		s.stopLive = nil
	}
	s.pendingLive = nil
	s.liveCursorEntry = 0
	s.liveSSEOffset = 0
	s.liveSSEDecoder = &utf8StreamDecoder{}
	s.liveSSEBody = nil
	s.liveSSEReady = false
	s.liveWSCount = 0
	s.pendingLiveBytes = 0
	s.resnapshot = false
}

func (s *TrafficStore) initLiveCursors(entryID uint64, view *proxyservice.TrafficBodyView) {
	s.liveCursorEntry = entryID
	s.liveSSEDecoder = &utf8StreamDecoder{}
	// Seeded from the snapshot by the first SSE chunk, so bodies that never
	// stream are not copied.
	s.liveSSEBody = nil
	s.liveSSEReady = !view.ResponseBodyBinary
	s.liveSSEOffset = 0
	if s.liveSSEReady {
		s.liveSSEOffset = int64(len(view.ResponseBody))
	}
	s.liveWSCount = len(view.WebSocketMessages)
}

// prepareBinarySSESnapshot switches a snapshot first loaded as binary to
// text once SSE data arrives, decoding its bytes as the stream's start.
func (s *TrafficStore) prepareBinarySSESnapshot(view *proxyservice.TrafficBodyView) *proxyservice.TrafficBodyView {
	if s.liveSSEReady || !view.ResponseBodyBinary {
		return view
	}
	s.liveSSEDecoder = &utf8StreamDecoder{}
	decoded := s.liveSSEDecoder.decode([]byte(view.ResponseBody))
	s.liveSSEOffset = int64(len(view.ResponseBody))
	s.liveSSEReady = true
	s.liveSSEBody = &strings.Builder{}
	s.liveSSEBody.WriteString(decoded)
	copied := *view
	copied.ResponseBody = s.liveSSEBody.String()
	copied.ResponseBodyBinary = false
	return &copied
}

// liveSSEBodyFor returns the builder holding current, seeding a new one when
// the published body is not the builder's. Comparing with the builder's own
// string is constant time while the two share their bytes.
func (s *TrafficStore) liveSSEBodyFor(current string) *strings.Builder {
	if s.liveSSEBody != nil && s.liveSSEBody.String() == current {
		return s.liveSSEBody
	}
	s.liveSSEBody = &strings.Builder{}
	s.liveSSEBody.WriteString(current)
	return s.liveSSEBody
}

func (s *TrafficStore) scheduleLiveFlush(delay time.Duration) {
	if s.stopLive != nil {
		return
	}
	s.stopLive = s.clock.After(delay, func() {
		s.stopLive = nil
		s.flushLive()
	})
}

func (s *TrafficStore) recoverBodyView() {
	if !s.bodyWanted || s.desiredLive == 0 {
		return
	}
	s.pendingLive = nil
	s.pendingLiveBytes = 0
	s.ensureBodyLoaded()
	s.detailChanges.publish()
}

func (s *TrafficStore) flushLive() {
	entryID := s.selectedID()
	if entryID == 0 || !s.inspecting() || len(s.pendingLive) == 0 {
		return
	}
	view := s.BodyView
	if view == nil || s.loadedBodyEntry != entryID || s.BodyViewLoading {
		return
	}
	if s.liveCursorEntry != entryID {
		s.initLiveCursors(entryID, view)
	}
	batch := s.pendingLive
	s.pendingLive = nil
	s.pendingLiveBytes = 0

	var sseUpdates, wsUpdates []proxyservice.TrafficLiveUpdate
	truncated := false
	for _, update := range batch {
		switch {
		case update.Kind == proxyservice.TrafficLiveUpdateSSEChunk && update.Offset != nil:
			sseUpdates = append(sseUpdates, update)
		case update.Kind == proxyservice.TrafficLiveUpdateWebSocketMessage && update.MessageIndex != nil && update.Message != nil:
			wsUpdates = append(wsUpdates, update)
		case update.Kind == proxyservice.TrafficLiveUpdateWebSocketTruncated:
			truncated = true
		}
	}
	slices.SortStableFunc(sseUpdates, func(a, b proxyservice.TrafficLiveUpdate) int { return cmp.Compare(*a.Offset, *b.Offset) })
	slices.SortStableFunc(wsUpdates, func(a, b proxyservice.TrafficLiveUpdate) int { return cmp.Compare(*a.MessageIndex, *b.MessageIndex) })

	next, changed, err := s.applyLive(view, sseUpdates, wsUpdates, truncated)
	if err != nil {
		logger.G().Warnf("Live traffic updates lost ordering; reloading body snapshot: %v", err)
		s.recoverBodyView()
		return
	}
	if changed && s.selectedID() == entryID && s.ShowDetailPanel {
		s.setBodyView(next)
		s.detailChanges.publish()
	}
}

func (s *TrafficStore) applyLive(view *proxyservice.TrafficBodyView, sse, ws []proxyservice.TrafficLiveUpdate, truncated bool) (*proxyservice.TrafficBodyView, bool, error) {
	next := *view
	changed := false
	if len(sse) > 0 {
		wasBinary := next.ResponseBodyBinary
		next = *s.prepareBinarySSESnapshot(&next)
		if wasBinary && !next.ResponseBodyBinary {
			changed = true
		}
		body := s.liveSSEBodyFor(next.ResponseBody)
		for _, update := range sse {
			chunk := update.Chunk
			start := *update.Offset
			end := start + int64(len(chunk))
			if end <= s.liveSSEOffset {
				continue
			}
			if start > s.liveSSEOffset {
				return nil, false, fmt.Errorf("SSE live update gap: expected %d, received %d", s.liveSSEOffset, start)
			}
			body.WriteString(s.liveSSEDecoder.decode(chunk[max(0, s.liveSSEOffset-start):]))
			s.liveSSEOffset = end
			changed = true
		}
		next.ResponseBody = body.String()
		next.ResponseBodyBinary = false
	}
	if len(ws) > 0 {
		messages := next.WebSocketMessages
		for _, update := range ws {
			index := *update.MessageIndex
			if index < s.liveWSCount {
				continue
			}
			if index > s.liveWSCount {
				return nil, false, fmt.Errorf("WebSocket live update gap: expected %d, received %d", s.liveWSCount, index)
			}
			messages = append(messages, update.Message)
			s.liveWSCount++
			changed = true
		}
		next.WebSocketMessages = messages
	}
	if truncated {
		next.WsMsgsTruncated = true
		changed = true
	}
	return &next, changed, nil
}

func (s *TrafficStore) handleLiveUpdate(update proxyservice.TrafficLiveUpdate) {
	if update.Kind == proxyservice.TrafficLiveUpdateGRPC {
		if g := s.grpc; g != nil && update.TrafficID == g.id && update.GRPC != nil && update.GRPC.Generation == g.generation {
			s.queueGRPC()
		}
		return
	}
	entryID := s.selectedID()
	if entryID == 0 || !s.inspecting() || s.desiredLive != entryID || s.resnapshot || update.TrafficID != entryID {
		return
	}
	size := len(update.Chunk)
	if m := update.Message; m != nil {
		size += len(m.Data)
		if m.Error != nil {
			size += len(m.Error.Error)
		}
	}
	if len(s.pendingLive) >= maxPendingLive || size > maxPendingLiveBytes-s.pendingLiveBytes {
		s.recoverBodyView()
		return
	}
	s.pendingLiveBytes += size
	s.pendingLive = append(s.pendingLive, update)
	s.scheduleLiveFlush(liveUpdateBatchInterval)
}

// ResetState empties the store, as when a new capture session starts.
func (s *TrafficStore) ResetState() {
	s.expireAll()
	s.rt.releaseTrafficMemory(len(s.Entries)+s.pausedEntries.Len(), s.BodyView)
	s.sourceEpoch++
	defer s.statisticsChanges.publish()
	defer s.pendingChanges.publish()
	defer s.counts.publish()
	defer s.focus.publish()
	s.rt.Jobs.Cancel(jobTrafficStatistics)
	s.recoveryEpoch++
	s.resyncRequested = false
	s.invalidateInitialSnapshot()
	s.resetBody()
	s.terminalRefresh.Cancel()
	s.resetEntryBatch()
	s.Entries = nil
	s.connections = nil
	s.entriesChanged()
	clear(s.index)
	s.evictedThrough = 0
	s.Selected = nil
	s.SelectedCount = 0
	s.Statistics = proxyservice.TrafficStatistics{}
	clear(s.Highlights)
	s.ShowDetailPanel = false
	s.PendingFocusID = 0
	s.pausedEntries.Clear()
	s.syncDetail()
	if s.OnReset != nil {
		s.OnReset()
	}
}

// ClearAll asks the backend to clear the capture.
func (s *TrafficStore) ClearAll(done func(error)) {
	s.recoveryEpoch++
	s.invalidateInitialSnapshot()
	runtime.Run(s.rt.Jobs, jobTrafficClear, func(context.Context) (struct{}, error) {
		return struct{}{}, s.backend.ClearTraffic()
	}, func(_ struct{}, err error) {
		if err == nil {
			s.updateStatistics()
		}
		if done != nil {
			done(err)
		}
	})
}

func (s *TrafficStore) updateStatistics() {
	runtime.Run(s.rt.Jobs, jobTrafficStatistics, func(context.Context) (proxyservice.TrafficStatistics, error) {
		return s.backend.GetStatistics(), nil
	}, func(statistics proxyservice.TrafficStatistics, err error) {
		if err == nil {
			s.Statistics = statistics
			s.statisticsChanges.publish()
		}
	})
}

func (s *TrafficStore) scheduleStatistics() {
	if s.stopStats != nil {
		s.stopStats()
	}
	s.stopStats = s.clock.After(statisticsDebounceInterval, func() {
		s.stopStats = nil
		s.updateStatistics()
	})
}

func (s *TrafficStore) rebuildIndex() {
	clear(s.index)
	for position, entry := range s.Entries {
		s.index[entry.ID] = position
	}
}

func (s *TrafficStore) reconcileSelected() {
	id := s.selectedID()
	if id == 0 {
		return
	}
	if position, ok := s.index[id]; ok {
		if s.deferred {
			s.Selected = s.Entries[position]
			return
		}
		s.Select(s.Entries[position])
		return
	}
	s.Select(nil)
}

type normalizedSnapshot struct {
	entries []*logic.TrafficEntry
	evicted uint64
}

func normalizeSnapshot(snapshot []*logic.TrafficEntry) normalizedSnapshot {
	valid := make([]*logic.TrafficEntry, 0, len(snapshot))
	for _, entry := range snapshot {
		if entry != nil {
			valid = append(valid, entry)
		}
	}
	slices.SortFunc(valid, func(a, b *logic.TrafficEntry) int { return cmp.Compare(a.ID, b.ID) })
	if len(valid) <= TrafficEntryCap {
		return normalizedSnapshot{entries: valid}
	}
	overflow := len(valid) - TrafficEntryCap
	return normalizedSnapshot{entries: valid[overflow:], evicted: valid[overflow-1].ID}
}

func (s *TrafficStore) invalidateInitialSnapshot() {
	s.snapshotEpoch++
	if s.initial != nil {
		s.initial.clear()
	}
}

func processProgress(process *proxyservice.ProcessInfo) int {
	switch {
	case process == nil:
		return -1
	case process.Status == proxyservice.ProcessStatusPending:
		return 0
	case process.Status == proxyservice.ProcessStatusResolved && process.IconKey != "":
		return 2
	default:
		return 1
	}
}

func mergeInitialMessage(snapshot, buffered *proxyservice.HTTPMessage) *proxyservice.HTTPMessage {
	if snapshot == nil {
		return buffered
	}
	if buffered == nil {
		return snapshot
	}
	merged := *snapshot
	if merged.Proto == "" {
		merged.Proto = buffered.Proto
	}
	if snapshot.HeaderFields == nil {
		merged.HeaderFields = buffered.HeaderFields
		merged.HeadersTruncated = buffered.HeadersTruncated
		merged.HeaderOrderUnavailable = buffered.HeaderOrderUnavailable
	}
	if len(snapshot.TrailerFields) == 0 && len(buffered.TrailerFields) > 0 {
		merged.TrailerFields = buffered.TrailerFields
		merged.TrailersTruncated = buffered.TrailersTruncated
		merged.TrailerOrderUnavailable = buffered.TrailerOrderUnavailable
	}
	return &merged
}

func mergeInitialEntry(snapshot, buffered *logic.TrafficEntry) *logic.TrafficEntry {
	if snapshot.Revision > 0 || buffered.Revision > 0 {
		if buffered.Revision > snapshot.Revision {
			return buffered
		}
		return snapshot
	}
	// Snapshot reads and event delivery are not atomic, so keep fields that
	// only move forward.
	merged := *snapshot
	metadata := snapshot.Metadata
	if metadata == nil {
		metadata = buffered.Metadata
	}
	var snapshotProcess, bufferedProcess *proxyservice.ProcessInfo
	if snapshot.Metadata != nil {
		snapshotProcess = snapshot.Metadata.Process
	}
	if buffered.Metadata != nil {
		bufferedProcess = buffered.Metadata.Process
	}
	if metadata != nil && processProgress(bufferedProcess) > processProgress(snapshotProcess) {
		copied := *metadata
		copied.Process = bufferedProcess
		metadata = &copied
	}
	merged.Metadata = metadata
	if merged.StatusCode == 0 {
		merged.StatusCode = buffered.StatusCode
	}
	if merged.Status == "" {
		merged.Status = buffered.Status
	}
	if merged.RawTCP == nil {
		merged.RawTCP = buffered.RawTCP
	}
	merged.Request = mergeInitialMessage(snapshot.Request, buffered.Request)
	merged.Response = mergeInitialMessage(snapshot.Response, buffered.Response)
	if merged.Error == nil {
		merged.Error = buffered.Error
	}
	return &merged
}

func (s *TrafficStore) mergeRecoveredSnapshot(snapshot normalizedSnapshot) {
	currentByID := make(map[uint64]*logic.TrafficEntry, len(s.Entries))
	for _, entry := range s.Entries {
		currentByID[entry.ID] = entry
	}
	recovered := make([]*logic.TrafficEntry, 0, len(snapshot.entries))
	for _, entry := range snapshot.entries {
		if current, ok := currentByID[entry.ID]; ok {
			delete(currentByID, entry.ID)
			recovered = append(recovered, mergeInitialEntry(entry, current))
			continue
		}
		recovered = append(recovered, entry)
	}
	if s.paused && len(s.Entries) > 0 {
		// Recovery must not replace the window being read. Refresh the kept
		// entries and merge missed IDs before the queued live entries.
		queued := make(map[uint64]*logic.TrafficEntry, s.pausedEntries.Len()+len(recovered))
		s.pausedEntries.Range(func(id uint64, entry *logic.TrafficEntry) { queued[id] = entry })
		for _, entry := range recovered {
			if existing, ok := queued[entry.ID]; ok {
				queued[entry.ID] = mergeInitialEntry(entry, existing)
				continue
			}
			queued[entry.ID] = entry
		}
		s.pausedEntries.Clear()
		s.pendingChanges.publish()
		merged := make([]*logic.TrafficEntry, 0, len(queued))
		for _, entry := range queued {
			merged = append(merged, entry)
		}
		slices.SortFunc(merged, func(a, b *logic.TrafficEntry) int { return cmp.Compare(a.ID, b.ID) })
		s.applyBatch(merged)
		s.reconcileSelected()
		return
	}
	var newest uint64
	for _, entry := range recovered {
		newest = max(newest, entry.ID)
	}
	for _, current := range s.Entries {
		if _, kept := currentByID[current.ID]; !kept {
			continue
		}
		if newest != 0 && current.ID <= newest {
			continue
		}
		recovered = append(recovered, current)
	}
	var evicted uint64
	if over := len(recovered) - TrafficEntryCap; over > 0 {
		evicted = recovered[over-1].ID
		recovered = recovered[over:]
	}
	s.Entries = recovered
	s.observeConnections(recovered)
	s.advanceEviction(evicted, snapshot.evicted)
	s.entriesChanged()
	s.rebuildIndex()
	s.reconcileSelected()
	s.scheduleStatistics()
}

func (s *TrafficStore) requestRecovery() {
	s.resyncRequested = true
	if s.resyncInFlight || s.initial != nil || !s.surfaceActive {
		return
	}
	s.recoverSnapshot()
}

func (s *TrafficStore) recoveryWanted() bool {
	return s.resyncRequested && s.initial == nil && s.surfaceActive
}

func (s *TrafficStore) recoverSnapshot() {
	if s.resyncInFlight || s.initial != nil || !s.surfaceActive {
		return
	}
	s.resyncInFlight = true
	s.recoverNext()
}

func (s *TrafficStore) finishRecovery() {
	s.resyncInFlight = false
	if s.recoveryWanted() {
		s.recoverSnapshot()
	}
}

func (s *TrafficStore) recoverNext() {
	if !s.recoveryWanted() {
		s.finishRecovery()
		return
	}
	s.resyncRequested = false
	generation, epoch := s.generation, s.recoveryEpoch
	runtime.Run(s.rt.Jobs, jobTrafficRecover, func(context.Context) ([]*logic.TrafficEntry, error) {
		return s.backend.GetTraffic(), nil
	}, func(entries []*logic.TrafficEntry, err error) {
		if err != nil {
			logger.G().Errorf("Failed to recover dropped traffic events: %v", err)
			s.finishRecovery()
			return
		}
		if generation != s.generation || epoch != s.recoveryEpoch {
			s.finishRecovery()
			return
		}
		if !s.surfaceActive {
			s.resyncRequested = true
			s.finishRecovery()
			return
		}
		s.mergeRecoveredSnapshot(normalizeSnapshot(entries))
		s.recoverNext()
	})
}

func (s *TrafficStore) recoverDroppedLiveUpdates() {
	if !s.surfaceActive || s.deferred {
		return
	}
	if s.grpc != nil {
		s.queueGRPC()
		return
	}
	s.recoverBodyView()
}

// SetSurfaceActive records whether the live capture is on screen. While it is
// not, events are skipped and a snapshot is merged on return.
func (s *TrafficStore) SetSurfaceActive(active bool) {
	if s.surfaceActive == active {
		return
	}
	s.surfaceActive = active
	if !active {
		s.rt.releaseTrafficMemory(0, s.BodyView)
		s.resyncRequested = true
		// The old branch is being disposed. Do not publish into it.
		// The next panel mount will resolve its tabs and issue fresh demand.
		s.setDesiredLive(0)
		s.terminalRefresh.Cancel()
		s.resetBody()
		if s.retained != nil {
			s.ReleaseRetainedDetail()
		} else if s.ShowDetailPanel && s.OnDetailReset != nil {
			s.OnDetailReset()
		}
		return
	}
	s.requestRecovery()
}

func setBoundedEntry(target *orderedMap[*logic.TrafficEntry], entry *logic.TrafficEntry) *logic.TrafficEntry {
	var evicted *logic.TrafficEntry
	if !target.Has(entry.ID) && target.Len() >= TrafficEntryCap {
		if _, oldest, ok := target.Oldest(); ok {
			evicted = oldest
			target.DeleteOldest()
			target.compact()
		}
	}
	target.Set(entry.ID, entry)
	return evicted
}

func addBoundedDeleted(target *orderedMap[struct{}], id uint64) {
	if !target.Has(id) && target.Len() >= TrafficEntryCap {
		target.DeleteOldest()
		target.compact()
	}
	target.Set(id, struct{}{})
}

func bufferInitialPatch(buffer *initialTrafficBuffer, patch *logic.TrafficPatch) {
	if buffer.deletedIDs.Has(patch.TrafficID) {
		return
	}
	patches, ok := buffer.patches.Get(patch.TrafficID)
	if !ok && buffer.patches.Len() >= TrafficEntryCap {
		buffer.patches.DeleteOldest()
		buffer.patches.compact()
	}
	patches = append(patches, patch)
	if over := len(patches) - trafficPatchBufferPerEntry; over > 0 {
		patches = patches[over:]
	}
	buffer.patches.Set(patch.TrafficID, patches)
}

// advanceEviction moves the eviction watermark past evicted IDs and forgets
// the highlights of entries that left the window. Call it after Entries no
// longer holds the evicted entries.
func (s *TrafficStore) advanceEviction(evicted ...uint64) {
	s.evictedThrough = logic.AdvanceEvictionWatermark(s.evictedThrough, evicted...)
	for id := range s.Highlights {
		// A held window can still show entries at or below the watermark, and
		// the watermark can pass an entry before the window lets it go.
		if logic.IsTrafficEntryEvicted(id, s.evictedThrough) && !s.holdsEntry(id) {
			delete(s.Highlights, id)
		}
	}
}

func (s *TrafficStore) holdsEntry(id uint64) bool {
	_, found := slices.BinarySearchFunc(s.Entries, id, func(entry *logic.TrafficEntry, id uint64) int {
		return cmp.Compare(entry.ID, id)
	})
	return found
}

func (s *TrafficStore) outsideWindow(entry *logic.TrafficEntry) bool {
	return logic.IsTrafficEntryEvicted(entry.ID, s.evictedThrough)
}

func (s *TrafficStore) resetEntryBatch() {
	if s.stopBatch != nil {
		s.stopBatch()
		s.stopBatch = nil
	}
	s.pending.Clear()
}

func (s *TrafficStore) applyBatch(batch []*logic.TrafficEntry) {
	if len(batch) == 0 {
		return
	}
	previousSelection := s.Selected
	changed, needsSort := false, false
	for _, entry := range batch {
		if position, ok := s.index[entry.ID]; ok {
			current := s.Entries[position]
			if current.Revision > 0 && entry.Revision < current.Revision {
				continue
			}
			s.Entries[position] = entry
			s.connections.observe(entry)
			changed = true
			if s.selectedID() == entry.ID {
				s.Selected = entry
			}
			continue
		}
		if s.outsideWindow(entry) {
			continue
		}
		if s.paused && len(s.Entries) >= TrafficEntryCap {
			s.queuePaused(entry)
			continue
		}
		if count := len(s.Entries); count > 0 && entry.ID < s.Entries[count-1].ID {
			needsSort = true
		}
		s.index[entry.ID] = len(s.Entries)
		s.Entries = append(s.Entries, entry)
		s.connections.observe(entry)
		changed = true
	}
	// Snapshot recovery can fill gaps before entries already received; ordered
	// live appends and patches do not need sorting.
	if needsSort {
		s.Entries = slices.Clone(s.Entries)
		slices.SortFunc(s.Entries, func(a, b *logic.TrafficEntry) int { return cmp.Compare(a.ID, b.ID) })
	}
	reindex := needsSort
	if over := len(s.Entries) - TrafficEntryCap; over > 0 {
		evicted := s.Entries[over-1].ID
		s.Entries = slices.Clone(s.Entries[over:])
		s.advanceEviction(evicted)
		reindex = true
		s.EvictionVersion++
	}
	if reindex {
		s.rebuildIndex()
	}
	if changed {
		s.trimConnections()
		s.entriesChanged()
	}
	if previousSelection != s.Selected && !s.deferred {
		s.detailChanges.publish()
	}
	s.scheduleStatistics()
}

// FlushPending applies the entries waiting for the next batch.
func (s *TrafficStore) FlushPending() {
	if s.stopBatch != nil {
		s.stopBatch()
		s.stopBatch = nil
	}
	if s.pending.Len() == 0 {
		return
	}
	batch := s.pending.Values()
	s.pending.Clear()
	s.applyBatch(batch)
}

// AddOrUpdate queues an entry for the next batch.
func (s *TrafficStore) AddOrUpdate(entry *logic.TrafficEntry) {
	if pending, ok := s.pending.Get(entry.ID); ok && pending.Revision > 0 && entry.Revision <= pending.Revision {
		return
	}
	var current *logic.TrafficEntry
	if position, ok := s.index[entry.ID]; ok {
		current = s.Entries[position]
	} else if paused, ok := s.pausedEntries.Get(entry.ID); ok {
		current = paused
	}
	if current != nil && current.Revision > 0 && entry.Revision <= current.Revision {
		return
	}
	if evicted := setBoundedEntry(s.pending, entry); evicted != nil {
		if _, retained := s.index[evicted.ID]; !retained {
			s.advanceEviction(evicted.ID)
		}
	}
	if s.stopBatch != nil {
		return
	}
	s.stopBatch = s.clock.After(trafficEntryBatchInterval, func() {
		s.stopBatch = nil
		s.FlushPending()
	})
}

func (s *TrafficStore) updatePatch(patch *logic.TrafficPatch) {
	if pending, ok := s.pending.Get(patch.TrafficID); ok {
		updated := logic.ApplyTrafficPatch(pending, patch)
		if updated != pending {
			s.pending.Set(patch.TrafficID, updated)
			s.refreshBodyForTerminalMessages(pending, updated)
		}
		return
	}
	if paused, ok := s.pausedEntries.Get(patch.TrafficID); ok {
		if updated := logic.ApplyTrafficPatch(paused, patch); updated != paused {
			s.pausedEntries.Set(patch.TrafficID, updated)
		}
		return
	}
	position, ok := s.index[patch.TrafficID]
	if !ok {
		return
	}
	entry := s.Entries[position]
	if updated := logic.ApplyTrafficPatch(entry, patch); updated != entry {
		s.refreshBodyForTerminalMessages(entry, updated)
		s.AddOrUpdate(updated)
	}
}

func (s *TrafficStore) queuePaused(entry *logic.TrafficEntry) {
	if s.outsideWindow(entry) {
		return
	}
	if current, ok := s.pausedEntries.Get(entry.ID); ok && current.Revision > entry.Revision {
		return
	}
	defer s.pendingChanges.publish()
	if evicted := setBoundedEntry(s.pausedEntries, entry); evicted != nil {
		s.advanceEviction(evicted.ID)
	}
}

// PauseLiveEviction holds the current window while it is being read.
func (s *TrafficStore) PauseLiveEviction() { s.paused = true }

// ReleaseLiveHover ends a pointer hold without flushing work during unmount.
// Queued rows still need an explicit request to show them.
func (s *TrafficStore) ReleaseLiveHover() {
	if s.pausedEntries.Len() == 0 {
		s.paused = false
	}
}

// ResumeLiveEviction releases the window and applies the queued requests.
func (s *TrafficStore) ResumeLiveEviction() {
	s.paused = false
	defer s.pendingChanges.publish()
	queued := s.pausedEntries.Values()
	s.pausedEntries.Clear()
	s.applyBatch(queued)
	s.FlushPending()
}

// Delete removes entries here and in the backend.
func (s *TrafficStore) Delete(ids []uint64) {
	idSet := make(map[uint64]bool, len(ids))
	for _, id := range ids {
		idSet[id] = true
	}
	if len(idSet) == 0 {
		return
	}
	defer s.pendingChanges.publish()
	recoverAfter := s.resyncRequested || s.resyncInFlight
	s.recoveryEpoch++
	backendIDs := make([]uint64, 0, len(idSet))
	for id := range idSet {
		s.expire(id)
		backendIDs = append(backendIDs, id)
		if s.initial != nil {
			s.initial.entries.Delete(id)
			s.initial.patches.Delete(id)
			addBoundedDeleted(s.initial.deletedIDs, id)
		}
		s.pending.Delete(id)
		s.pausedEntries.Delete(id)
		delete(s.Highlights, id)
	}
	s.Entries = slices.DeleteFunc(slices.Clone(s.Entries), func(entry *logic.TrafficEntry) bool { return idSet[entry.ID] })
	s.entriesChanged()
	s.rebuildIndex()

	if s.Selected != nil && idSet[s.Selected.ID] {
		s.Select(nil)
	}
	s.deleteSequence++
	runtime.Run(s.rt.Jobs, fmt.Sprintf("traffic:delete:%d", s.deleteSequence), func(context.Context) (struct{}, error) {
		s.backend.DeleteTraffic(backendIDs)
		return struct{}{}, nil
	}, func(struct{}, error) {
		if recoverAfter {
			s.requestRecovery()
		}
		s.scheduleStatistics()
	})
}

// SetHighlight colors a row; an empty color removes the highlight.
func (s *TrafficStore) SetHighlight(id uint64, color string) {
	defer s.marks.publish()
	if color != "" {
		s.Highlights[id] = color
		return
	}
	delete(s.Highlights, id)
}

// FocusEntry asks the table to reveal an entry.
func (s *TrafficStore) FocusEntry(id uint64) { s.PendingFocusID = id; s.focus.publish() }

// ClearPendingFocus forgets a focus request.
func (s *TrafficStore) ClearPendingFocus() { s.PendingFocusID = 0; s.focus.publish() }

func (s *TrafficStore) releaseListeners() {
	for _, off := range s.offs {
		off()
	}
	s.offs = nil
}

// Initialize subscribes to live events, then loads a backend snapshot and
// merges what arrived meanwhile. done, if set, hears a failure to load.
func (s *TrafficStore) Initialize(done func(error)) {
	s.generation++
	generation := s.generation
	s.resetEntryBatch()
	s.releaseListeners()
	s.liveReady = false

	buffer := &initialTrafficBuffer{
		active: true, entries: newOrderedMap[*logic.TrafficEntry](),
		patches: newOrderedMap[[]*logic.TrafficPatch](), deletedIDs: newOrderedMap[struct{}](),
	}
	s.initial = buffer

	recoverDropped := func(uint64) {
		if generation == s.generation {
			for _, p := range s.pinned {
				p.recover()
			}
			s.requestRecovery()
		}
	}
	s.offs = []func(){
		s.router.OnTrafficReset(func(uint64) {
			if generation == s.generation {
				s.ResetState()
			}
		}),
		s.router.OnTrafficEntry(func(entry *logic.TrafficEntry) {
			if generation != s.generation {
				return
			}
			if p := s.pinned[entry.ID]; p != nil {
				p.update(entry)
			}
			if !s.surfaceActive {
				s.resyncRequested = true
				if s.stopStats == nil {
					s.scheduleStatistics()
				}
				return
			}
			if !buffer.active {
				s.AddOrUpdate(entry)
				return
			}
			if buffer.deletedIDs.Has(entry.ID) {
				return
			}
			if evicted := setBoundedEntry(buffer.entries, entry); evicted != nil {
				buffer.patches.Delete(evicted.ID)
				buffer.evicted = logic.AdvanceEvictionWatermark(buffer.evicted, evicted.ID)
			}
		}),
		s.router.OnDropped(proxyservice.LiveTrafficEntry, recoverDropped),
		s.router.OnTrafficPatch(func(patch *logic.TrafficPatch) {
			if generation != s.generation {
				return
			}
			if p := s.pinned[patch.TrafficID]; p != nil {
				p.update(logic.ApplyTrafficPatch(p.Live.Selected, patch))
			}
			if !s.surfaceActive {
				s.resyncRequested = true
				return
			}
			if buffer.active {
				bufferInitialPatch(buffer, patch)
				return
			}
			s.updatePatch(patch)
		}),
		s.router.OnDropped(proxyservice.LiveTrafficPatch, recoverDropped),
		s.router.OnTrafficLiveUpdate(func(update proxyservice.TrafficLiveUpdate) {
			if generation == s.generation {
				s.handleLiveUpdate(update)
				if p := s.pinned[update.TrafficID]; p != nil {
					p.Live.handleLiveUpdate(update)
				}
			}
		}),
		s.router.OnDropped(proxyservice.LiveTrafficLiveUpdate, func(uint64) {
			if generation == s.generation {
				s.recoverDroppedLiveUpdates()
				for _, p := range s.pinned {
					p.Live.recoverDroppedLiveUpdates()
				}
			}
		}),
	}
	s.loadInitialSnapshot(generation, buffer, done)
}

var errTrafficSnapshotStale = errors.New("traffic snapshot superseded")

func (s *TrafficStore) loadInitialSnapshot(generation uint64, buffer *initialTrafficBuffer, done func(error)) {
	epoch := s.snapshotEpoch
	runtime.Run(s.rt.Jobs, jobTrafficInitial, func(context.Context) ([]*logic.TrafficEntry, error) {
		return s.backend.GetTraffic(), nil
	}, func(entries []*logic.TrafficEntry, err error) {
		switch {
		case generation != s.generation:
			err = errTrafficSnapshotStale
		case err != nil:
			buffer.active = false
			s.releaseListeners()
			if s.initial == buffer {
				s.initial = nil
			}
			s.resetEntryBatch()
		case epoch != s.snapshotEpoch:
			s.loadInitialSnapshot(generation, buffer, done)
			return
		default:
			s.finishInitialSnapshot(generation, buffer, normalizeSnapshot(entries))
		}
		if done != nil && !errors.Is(err, errTrafficSnapshotStale) {
			done(err)
		}
	})
}

func (s *TrafficStore) finishInitialSnapshot(generation uint64, buffer *initialTrafficBuffer, snapshot normalizedSnapshot) {
	s.Entries = slices.DeleteFunc(snapshot.entries, func(entry *logic.TrafficEntry) bool { return buffer.deletedIDs.Has(entry.ID) })
	s.connections = nil
	s.observeConnections(s.Entries)
	s.advanceEviction(snapshot.evicted, buffer.evicted)
	s.entriesChanged()
	s.rebuildIndex()

	var buffered []*logic.TrafficEntry
	buffer.entries.Range(func(id uint64, entry *logic.TrafficEntry) {
		if buffer.deletedIDs.Has(id) {
			return
		}
		position, inSnapshot := s.index[id]
		if !inSnapshot && s.outsideWindow(entry) {
			return
		}
		if inSnapshot {
			entry = mergeInitialEntry(s.Entries[position], entry)
		}
		buffered = append(buffered, entry)
	})
	buffer.active = false
	// The subscribed closures outlive initialization. Release references after replay.
	defer buffer.clear()
	if s.initial == buffer {
		s.initial = nil
	}
	s.applyBatch(buffered)
	buffer.patches.Range(func(id uint64, patches []*logic.TrafficPatch) {
		if buffer.deletedIDs.Has(id) {
			return
		}
		for _, patch := range patches {
			s.updatePatch(patch)
		}
	})
	s.FlushPending()
	s.reconcileSelected()
	s.updateStatistics()

	if generation != s.generation {
		return
	}
	s.liveReady = true
	s.setDesiredLive(s.desiredLive)
	if s.resyncRequested {
		s.recoverSnapshot()
	}
}

// Cleanup stops listening and abandons work in progress.
func (s *TrafficStore) Cleanup() {
	s.expireAll()
	s.connections = nil
	s.generation++
	s.deferred = false
	s.rt.Jobs.Cancel(jobTrafficInitial)
	s.rt.Jobs.Cancel(jobTrafficRecover)
	s.resyncInFlight = false
	s.rt.Jobs.Cancel(jobTrafficStatistics)
	s.resetBody()
	s.ReleaseRetainedDetail()
	s.terminalRefresh.Cancel()
	s.initial = nil
	s.resyncRequested = false
	s.resetEntryBatch()
	if s.stopStats != nil {
		s.stopStats()
		s.stopStats = nil
	}
	s.paused = false
	s.pausedEntries.Clear()
	s.setDesiredLive(0)
	s.releaseListeners()
}

// ObserveDetail follows the selected record independently of unrelated traffic.
func (s *TrafficStore) ObserveDetail() uint64 { return s.detailChanges.Observe() }
