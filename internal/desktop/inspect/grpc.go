package inspect

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/logic"
	"github.com/josexy/flowlens/internal/desktop/protolibrary"
	"github.com/josexy/flowlens/internal/desktop/runtime"
	"github.com/josexy/flowlens/internal/pkg/grpcwire"
	"github.com/josexy/flowlens/internal/pkg/protoschema"
	protoservice "github.com/josexy/flowlens/internal/services/proto_service"
	proxyservice "github.com/josexy/flowlens/internal/services/proxy_service"
	"github.com/josexy/flowlens/locales"
)

const rpcMessages = "grpc"

type GRPCSource struct {
	Load      func(context.Context) (*proxyservice.GRPCSnapshot, error)
	Subscribe func(refresh func()) func()
	Client    bool
	Path      string
}

func (p *Panel) releaseRPC() {
	if c := p.rpc.Peek(); c != nil {
		c.Close()
		p.rpc.Set(nil)
	}
}
func (p *Panel) canInspectRPC(e *logic.TrafficEntry, d int) bool {
	if p.deps.OpenGRPC == nil || !proxyservice.IsGRPC(e) {
		return false
	}
	if d == 0 || e.Response == nil {
		return true
	}
	ct, _ := logic.FirstHeaderValue(e.Response.HeaderFields, "Content-Type")
	return grpcwire.Codec(ct) != ""
}

// A new selection starts in gRPC even if the retained entry is
// showing Hex. It should not trigger a full body read before the handoff.
func (p *Panel) showingRPC(e *logic.TrafficEntry, side int) bool {
	return p.canInspectRPC(e, side) && (p.entryID != e.ID || p.rpcTab[side].Peek() == rpcMessages)
}

func rpcStatus(entry *logic.TrafficEntry) string {
	code, open := proxyservice.GRPCResult(entry)
	if open {
		return locales.GrpcPending()
	}
	if code.Invalid || !code.Present {
		return locales.GrpcStatusUnknown()
	}
	return strings.TrimSpace(code.Label() + " " + proxyservice.GRPCMessage(entry))
}

func (p *Panel) rpcSides(e *logic.TrafficEntry) [2]bool {
	return [2]bool{
		p.requestTab == tabRequestBody && p.showingRPC(e, 0),
		p.responseTab == tabResponseBody && p.showingRPC(e, 1),
	}
}

func (p *Panel) cancelPendingRPC() {
	p.pendingRPC.Peek().Close()
	p.pendingRPC.Set(nil)
}

func (p *Panel) watchPendingRPC(refresh func()) {
	ui.OnCleanup(p.cancelPendingRPC)
	ui.Watch(p.pendingRPC.Get, func(c, _ *Conversation) {
		if c == nil {
			return
		}
		c.watchLibrary()
		for _, list := range c.lists {
			if list != nil {
				list.watchPreview()
			}
		}
		ui.Watch(c.ready, func(ready, _ bool) {
			if ready && p.pendingRPC.Peek() == c {
				refresh()
			}
		})
	})
}

func (p *Panel) pendingRPCFor(id uint64, sides [2]bool) *Conversation {
	c := p.pendingRPC.Peek()
	if c != nil && (c.id != id || sides != [2]bool{c.lists[0] != nil, c.lists[1] != nil}) {
		p.cancelPendingRPC()
		return nil
	}
	return c
}

// Read only the incoming visible directions. The normal pane mounts take
// over these same lists once their pages and inline previews are ready.
func (p *Panel) prepareRPC(e *logic.TrafficEntry) bool {
	sides := p.rpcSides(e)
	c := p.pendingRPCFor(e.ID, sides)
	if c == nil && sides != [2]bool{} {
		c = NewConversation(p.deps, p.deps.OpenGRPC(e.ID), &GRPCPositions{})
		c.id = e.ID
		for side, visible := range sides {
			if visible {
				c.prepareList(grpcwire.Direction(side))
			}
		}
		p.pendingRPC.Set(c)
	}
	return c.ready()
}

func (c *Conversation) ready() bool {
	if c == nil || c.problem.Get() != "" {
		return true
	}
	for _, list := range c.lists {
		if list == nil || list.pageErr.Get() != "" {
			continue
		}
		if list.page.Get() == nil {
			return false
		}
		// A page can arrive one frame before its preview watcher runs.
		if target := list.previewTarget(); target.row.Position != 0 {
			if preview := list.preview.Get(); preview == nil || preview.rpcPreviewTarget != target || preview.loading {
				return false
			}
		}
	}
	return true
}

func (p *Panel) syncRPC(e *logic.TrafficEntry) {
	sides := p.rpcSides(e)
	if next := p.pendingRPCFor(e.ID, sides); next != nil {
		// After the deadline show the shared loading pane until the same
		// reader finishes, without restarting the snapshot or either decode.
		if !next.ready() {
			return
		}
		p.pendingRPC.Set(nil)
		p.rpc.Peek().Close()
		p.rpcPositions = *next.positions
		next.positions = &p.rpcPositions
		p.rpc.Set(next)
		return
	}
	c := p.rpc.Peek()
	same := c != nil && !c.disposed && c.id == e.ID
	if sides == [2]bool{} {
		if same && p.canInspectRPC(e, 0) && c.previews != [2]*rpcPreview{} {
			c.suspend()
			return
		}
		p.releaseRPC()
		return
	}
	if same {
		c.listen()
		return
	}
	p.releaseRPC()
	c = NewConversation(p.deps, p.deps.OpenGRPC(e.ID), &p.rpcPositions)
	c.id = e.ID
	p.rpc.Set(c)
}

type GRPCEdit struct {
	Entry      *proxyservice.TrafficEntry
	Ref        protoschema.Ref
	Path, JSON string
	Unknown    bool

	// Row edits may pause a batch for confirmation. These callbacks run
	// only on the main thread and are absent for explicit message edits.
	Background bool
	Current    func() bool
	Done       func(key string, err error)
}

type rpcPage struct {
	start uint64
	rows  []proxyservice.GRPCRow
}

func (p *rpcPage) end() uint64 { return p.start + uint64(len(p.rows)) }

// GRPCPositions keeps only navigation state for one selected call. The reader,
// page rows and mounted list elements can all be released between tabs.
type GRPCPositions struct {
	sides [2]*rpcPosition
}

type rpcPosition struct {
	start    uint64
	follow   *ui.Signal[bool]
	scroll   *ui.ScrollState
	selected *ui.Signal[string]
}

// Conversation shares the snapshot, subscription, matched method and message detail
// across the mounted lists for a single call.
type Conversation struct {
	deps             Dependencies
	src              GRPCSource
	id               uint64
	off              func()
	disposed         bool
	suspended        bool
	again            bool
	pending, release context.CancelFunc
	snapshot         *ui.Signal[*proxyservice.GRPCSnapshot]
	lists            [2]*rpcList
	positions        *GRPCPositions
	previews         [2]*rpcPreview
	current          *ui.Signal[proxyservice.GRPCRow]
	detail           *ui.Signal[*rpcDetail]
	opened, saving   *ui.Signal[bool]
	problem          *ui.Signal[string]
	match            *ui.Signal[protoschema.Match]
}

// Each pane owns a cursor for its direction.
type rpcList struct {
	*Conversation
	*rpcPosition
	side    grpcwire.Direction
	pageJob string
	page    *ui.Signal[*rpcPage]
	preview *ui.Signal[*rpcPreview]
	list    *ui.ListElement[proxyservice.GRPCRow, string]
	pageErr *ui.Signal[string]
}

func NewConversation(deps Dependencies, src GRPCSource, positions *GRPCPositions) *Conversation {
	c := &Conversation{deps: deps, src: src, positions: positions,
		snapshot: ui.NewSignal[*proxyservice.GRPCSnapshot](nil),
		current:  ui.NewSignal(proxyservice.GRPCRow{}),
		opened:   ui.NewSignal(false), saving: ui.NewSignal(false), problem: ui.NewSignal(""),
		detail: ui.NewSignal[*rpcDetail](nil), match: ui.NewSignal(protoschema.Match{})}
	c.listen()
	c.Refresh()
	return c
}

func (c *Conversation) listen() {
	c.suspended = false
	if c.src.Subscribe == nil || c.off != nil {
		return
	}
	c.off = c.src.Subscribe(c.Refresh)
	// A live call may have grown while both panes were showing other tabs.
	if g := c.snapshot.Peek(); g != nil && (!g.Ended[0] || !g.Ended[1]) {
		c.Refresh()
	}
}

// Keep the document, selection and row metadata. No reader or frame cache
// is needed to redisplay a decoded document.
func (c *Conversation) suspend() {
	c.suspended = true
	if c.off != nil {
		c.off()
		c.off = nil
	}
	c.again = false
	if c.pending != nil {
		c.deps.Runtime.Jobs.Cancel(c.job() + "load")
		c.pending()
		c.pending = nil
	}
	if c.release != nil && (c.disposed || !c.saving.Peek() && !c.opened.Peek()) {
		c.release()
		c.release = nil
	}
}

// A restored inline preview can be used immediately, before a live refresh.
// Reopen its bytes only for an explicit action or a changed definition.
func runRPCRead[T any](c *Conversation, key string, work func(context.Context, *proxyservice.GRPCSnapshot) (T, error), done func(T, error)) {
	snap, load, reopen := c.snapshot.Peek(), c.src.Load, c.release == nil
	runtime.Run(c.deps.Runtime.Jobs, key, func(ctx context.Context) (T, error) {
		if !reopen {
			return work(ctx, snap)
		}
		fresh, err := load(ctx)
		if fresh != nil {
			defer fresh.Close()
		}
		if err != nil || fresh == nil {
			var zero T
			if err == nil {
				err = context.Canceled
			}
			return zero, err
		}
		return work(ctx, fresh)
	}, done)
}

// Count reports only complete messages in this direction.
func (c *Conversation) Count(side grpcwire.Direction) uint64 {
	if c != nil {
		if g := c.snapshot.Get(); g != nil {
			return g.Count[side]
		}
	}
	return 0
}

func (c *Conversation) job() string { return fmt.Sprintf("inspect:grpc:%p:", c) }
func (c *Conversation) Close() {
	if c == nil || c.disposed {
		return
	}
	c.disposed = true
	c.previews = [2]*rpcPreview{}
	c.suspend()
	c.deps.Runtime.Jobs.CancelPrefix(c.job())
}

func (c *rpcList) atEnd(g *proxyservice.GRPCSnapshot) bool {
	p := c.page.Peek()
	if p == nil || g == nil {
		return true
	}
	if p.end() < g.Count[c.side] {
		return false
	}
	return c.scroll.Y() >= c.scroll.MaxY()
}

func (c *Conversation) busy() bool {
	if c.pending != nil || c.opened.Peek() || c.saving.Peek() {
		return true
	}
	for _, list := range c.lists {
		if list != nil && (c.deps.Runtime.Jobs.Active(list.pageJob) || c.deps.Runtime.Jobs.Active(list.previewJob())) {
			return true
		}
	}
	return false
}

func (c *Conversation) Refresh() {
	if c.disposed || c.suspended {
		return
	}
	if c.busy() {
		c.again = true
		return
	}
	c.again = false
	load := c.src.Load
	lifetime, cancel := context.WithCancel(context.Background())
	c.pending = cancel
	runtime.Run(c.deps.Runtime.Jobs, c.job()+"load", func(ctx context.Context) (*proxyservice.GRPCSnapshot, error) {
		s, err := load(ctx)
		if s != nil {
			context.AfterFunc(lifetime, s.Close)
		}
		return s, err
	}, func(g *proxyservice.GRPCSnapshot, err error) {
		c.pending = nil
		if err != nil || g == nil {
			cancel()
			if err != nil {
				c.problem.Set(err.Error())
			}
			c.resume()
			return
		}
		if c.busy() {
			cancel()
			c.again = true
			return
		}
		previous := c.snapshot.Peek()
		if c.release != nil {
			c.release()
		} else {
			previous = nil
		}
		c.release = cancel
		if previous == nil {
			c.match.Set(c.resolveMatch(g, nil))
		}
		c.snapshot.Set(g)
		c.problem.Set("")
		for _, list := range c.lists {
			if list != nil {
				list.refresh(previous, g)
			}
		}
		c.resume()
	})
}

func (c *Conversation) resume() {
	if c.suspended {
		// An explicit export may have kept the reader alive while hidden.
		c.suspend()
	} else if c.again {
		c.Refresh()
	}
}

func (c *rpcList) refresh(previous, g *proxyservice.GRPCSnapshot) {
	if previous == nil && !c.follow.Peek() && c.start < g.Count[c.side] {
		c.fetch(c.start, false)
		return
	}
	if previous != nil && c.page.Peek() != nil {
		if !c.follow.Peek() || !c.atEnd(previous) {
			c.follow.Set(false)
			return
		}
		if g.Count[c.side] == previous.Count[c.side] && c.pageErr.Peek() == "" {
			return
		}
	}
	c.jump()
}

func latestStart(n uint64) uint64 {
	if n <= proxyservice.GRPCPageSize {
		return 0
	}
	return n - proxyservice.GRPCPageSize
}
func (c *rpcList) fetch(start uint64, end bool) {
	snap, side := c.snapshot.Peek(), c.side
	if snap == nil || c.disposed {
		return
	}
	runtime.Run(c.deps.Runtime.Jobs, c.pageJob, func(ctx context.Context) ([]proxyservice.GRPCRow, error) {
		return snap.Rows(ctx, side, start)
	}, func(rows []proxyservice.GRPCRow, err error) {
		defer c.resume()
		if c.snapshot.Peek() != snap || c.lists[side] != c {
			return
		}
		if err != nil {
			c.pageErr.Set(err.Error())
		} else {
			c.pageErr.Set("")
			c.start = start
			c.follow.Set(end)
			c.page.Set(&rpcPage{start, rows})
			if end {
				c.scroll.ScrollTo(0, math.MaxFloat32)
			}
		}
	})
}

func rpcKey(r proxyservice.GRPCRow) string { return fmt.Sprintf("%d/%d", r.Direction, r.Position) }

func (c *Conversation) path() string {
	if c.src.Path != "" {
		return c.src.Path
	}
	if g := c.snapshot.Get(); g != nil {
		_, path := proxyservice.GRPCTarget(g.Entry)
		return path
	}
	return ""
}

// Client logs use the invocation's types. Captures and history follow the
// current contents of the selected set, even when its name stays the same.
func (c *Conversation) schemaInfo() (protoschema.Summary, string) {
	if g := c.snapshot.Get(); g != nil && g.ClientSchema != nil {
		return g.ClientSchema.Summary, g.ClientSchema.Digest
	}
	if set, ok := c.deps.Library.Find(c.match.Get().Ref); ok {
		return set.Summary, set.Digest
	}
	return protoschema.Summary{}, ""
}

func (c *Conversation) method() (protoschema.Method, bool) {
	summary, _ := c.schemaInfo()
	return rpcMethod(summary, c.path())
}

func rpcMethod(summary protoschema.Summary, path string) (protoschema.Method, bool) {
	for _, m := range summary.Methods {
		if m.Path == path {
			return m, true
		}
	}
	return protoschema.Method{}, false
}

func (c *Conversation) name(side grpcwire.Direction) string {
	m, _ := c.method()
	if side == grpcwire.Response {
		return m.Output
	}
	return m.Input
}

func (c *Conversation) direction(d grpcwire.Direction) string {
	if c.src.Client {
		if d == 0 {
			return locales.GrpcAccepted()
		}
		return locales.GrpcReceived()
	}
	if d == 0 {
		return locales.DetailRequestSize()
	}
	return locales.DetailResponseSize()
}

// Watch once for the mounted call, regardless of which body panes are open.
func (c *Conversation) watchLibrary() {
	if lib := c.deps.Library; lib != nil {
		ui.Watch(lib.Catalog, func(_, previous *protoschema.Catalog) {
			if g := c.snapshot.Peek(); previous != nil && g != nil && !c.disposed {
				c.match.Set(c.resolveMatch(g, previous))
			}
		})
	}
}

// Only live calls carry an initial match. History uses the current library.
func (c *Conversation) resolveMatch(g *proxyservice.GRPCSnapshot, previous *protoschema.Catalog) protoschema.Match {
	lib := c.deps.Library
	if lib == nil || c.src.Client {
		return g.Match
	}
	endpoint, path := proxyservice.GRPCTarget(g.Entry)
	local := lib.Catalog().Resolve(endpoint, path)
	initial := initialRPCMatch(g.Match, local, path, lib.Sets())
	if previous == nil || local.State != protoschema.Matched || local.Ref == initial.Ref {
		return initial
	}
	if local == previous.Resolve(endpoint, path) {
		// Renames and unrelated imports must not switch the active definition.
		return c.match.Peek()
	}
	return local
}

func initialRPCMatch(recorded, local protoschema.Match, path string, sets []protoservice.Set) protoschema.Match {
	if recorded.Ref.SetID == "" {
		return local
	}
	if local.State == protoschema.Unmatched {
		// Preserve the missing-definition diagnostic and disabled recorded sets.
		return recorded
	}
	if set, ok := protolibrary.FindSet(sets, recorded.Ref); ok {
		if _, usable := rpcMethod(set.Summary, path); usable {
			return recorded
		}
	}
	return local
}

func (c *Conversation) decision() string {
	g := c.snapshot.Get()
	if g == nil {
		return ""
	}
	match := c.match.Get()
	label := locales.GrpcUnmatched()
	if match.State == protoschema.Ambiguous {
		label = locales.GrpcAmbiguous()
	}
	if match.Ref.SetID != "" {
		label = locales.GrpcUnavailable()
	}
	if set, ok := c.deps.Library.Find(match.Ref); ok {
		label = set.Name
		if _, ok := c.method(); !ok {
			label += " · " + locales.GrpcMethodMissing()
		}
	}
	switch {
	case c.src.Client:
		return label
	case match.Ref != g.Match.Ref:
		return locales.GrpcLocal() + " · " + label
	}
	by := map[string]string{"method": locales.GrpcMatchMethod(), "service": locales.GrpcMatchService(), "endpoint": locales.GrpcBindTarget(), "unbound": locales.GrpcGlobalMatch()}[match.Reason]
	if match.Reason == "path" {
		return locales.GrpcMethodInvalid()
	}
	if match.Reason == "authority" {
		return locales.GrpcTargetUnavailable()
	}
	if by != "" && match.State != protoschema.Unmatched {
		label += " · " + by
	}
	return label
}

func rpcCodec(g *proxyservice.GRPCSnapshot, d grpcwire.Direction) (codec, encoding string) {
	if g.Entry == nil {
		return "proto", ""
	}
	m := g.Entry.Request
	if d == grpcwire.Response {
		m = g.Entry.Response
	}
	if m == nil {
		return "", ""
	}
	ct, _ := logic.FirstHeaderValue(m.HeaderFields, "Content-Type")
	enc, _ := logic.FirstHeaderValue(m.HeaderFields, "grpc-encoding")
	return grpcwire.Codec(ct), enc
}

func (c *rpcList) notice() string {
	g := c.snapshot.Get()
	if g == nil {
		return ""
	}
	side := c.side
	p := g.Pending[side]
	label := c.direction(side) + " · "
	codec, _ := rpcCodec(g, side)
	switch {
	case g.Unavailable[side]:
		return label + locales.GrpcMissingSide()
	case p.Invalid:
		return label + locales.GrpcFraming() + " " + strconv.FormatUint(p.Offset, 10)
	case p.Prefix != 0:
		phase := locales.GrpcPending()
		if g.Ended[side] {
			phase = locales.GrpcPartial()
		}
		part, n, total := locales.GrpcHeader(), uint32(p.Prefix), uint32(5)
		if n == 5 {
			part, n, total = locales.GrpcData(), p.Received, p.Length
		}
		return fmt.Sprintf("%s%s · %s %d/%d B", label, phase, part, n, total)
	case codec != "" && codec != "proto":
		return label + locales.GrpcOtherCodec() + " " + codec
	case !g.Framed[side] && g.Bytes[side] > 0:
		return label + locales.GrpcUnsupported()
	}
	return ""
}
