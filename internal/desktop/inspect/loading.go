package inspect

import (
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/logic"
	"github.com/josexy/flowlens/internal/desktop/store"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	"github.com/josexy/flowlens/locales"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

const loadingIndicatorDelay = store.DetailTransitionDelay

func (p *Panel) displayData() Data {
	if p.retained != nil {
		return p.retained
	}
	return p.data
}

func (p *Panel) prepareTransition() {
	p.retained = p.data.RetainedDetail()
	prev := p.payload.Peek()
	// A first read or a slow replacement may already be showing the
	// loading pane. Keep it through the initial decode or parse as well.
	reading := prev.loading && !prev.ready
	if p.retained == nil && !reading && p.preparing.Peek() == (preparedPanes{}) && p.pendingRPC.Peek() == nil {
		return
	}
	if p.retained != nil {
		if !p.retaining.Peek() {
			p.freezeContent()
		}
		p.detailWait.start()
		p.bodyWait.start()
	}
	entry := p.data.SelectedEntry()
	if entry == nil {
		p.cancelPendingRPC()
		p.cancelPreparation()
		return
	}
	// Resolve the incoming tabs without changing those of the retained view.
	next := *p
	next.reconcileTabs(entry, entry.ID != p.entryID)
	want := next.wantHTTPBody(entry)
	if p.retained != nil {
		p.data.SetBodyDemand(want)
		if !next.prepareRPC(entry) {
			p.cancelPreparation()
			return
		}
	}
	if want && p.data.BodyLoading() && p.data.BodyView() == nil {
		p.cancelPreparation()
		return
	}
	if p.prepareBodies(entry, want && next.requestTab == tabRequestBody, want && next.responseTab == tabResponseBody) {
		return
	}
	if p.retained != nil {
		p.data.CommitDetail()
		p.retained = nil
	}
}

func (p *Panel) freezeContent() {
	// Menus and dialogs are hosted outside the disabled pane. Retire their
	// actions before a shortcut or a click could copy the previous record.
	p.messages.closeDetail()
	if c := p.rpc.Peek(); c != nil {
		// Retire the reader and dialog while its disabled panes stay mounted.
		c.opened.Set(false)
		c.Close()
	}
	for _, viewer := range []*BodyViewer{p.requestBody, p.responseBody} {
		viewer.release()
		viewer.sse.closeDetail()
		viewer.form.detail.release()
		viewer.hex.menu.Set(false)
		if menu := viewer.image.menu; menu != nil {
			menu.Set(false)
		}
	}
}

// Only modes that need asynchronous work get a separate incoming viewer.
// Its existing parser or decoder and its result move together on handoff.
type preparedPanes struct {
	request, response *BodyViewer
}

func (v preparedPanes) waiting() bool {
	for _, b := range []*BodyViewer{v.request, v.response} {
		if b != nil {
			switch b.active {
			case logic.BodyTabImage:
				b.image.changed.Get()
			case logic.BodyTabSSE:
				b.sse.changed.Get()
			default:
				b.form.changed.Get()
			}
		}
	}
	return v.busy()
}

func (v preparedPanes) busy() bool {
	for _, b := range []*BodyViewer{v.request, v.response} {
		if b != nil && (b.image.loading || b.sse.parsing || b.form.parsing) {
			return true
		}
	}
	return false
}

func (p *Panel) cancelPreparation() {
	pending := p.preparing.Peek()
	for _, b := range []*BodyViewer{pending.request, pending.response} {
		if b != nil {
			b.release()
		}
	}
	p.preparing.Set(preparedPanes{})
}

func (p *Panel) prepareBodies(entry *logic.TrafficEntry, request, response bool) bool {
	body := p.data.BodyView()
	if body == nil || !request && !response {
		p.cancelPreparation()
		return false
	}
	v := p.preparing.Peek()
	v.request = p.requestBody.prepare(v.request, paneContent(entry, body, false), request)
	v.response = p.responseBody.prepare(v.response, paneContent(entry, body, true), response)
	if v.busy() {
		p.preparing.Set(v)
		return true
	}
	if v.request != nil {
		p.requestBody = v.request
	}
	if v.response != nil {
		p.responseBody = v.response
	}
	p.preparing.Set(preparedPanes{})
	return false
}

func (b *BodyViewer) prepare(pending *BodyViewer, content BodyContent, visible bool) *BodyViewer {
	if pending != nil {
		if visible && pending.content == content {
			return pending
		}
		if visible && pending.active == logic.BodyTabSSE && pending.content.Identity == content.Identity &&
			pending.content.ContentType == content.ContentType && !content.Binary && !content.Unavailable &&
			strings.HasPrefix(content.Body, pending.content.Body) {
			pending.set(content)
			pending.sse.update(content)
			return pending
		}
		pending.release()
	}
	if !visible || content.Body == "" || content.Unavailable {
		return nil
	}
	tabs := logic.BodyTabs(content.ContentType, content.Binary, content.Body, b.enableSSE)
	mode := logic.NextBodyTab(b.active, tabs, b.tabs)
	switch mode {
	case logic.BodyTabImage:
	case logic.BodyTabForm, logic.BodyTabMultipart, logic.BodyTabSSE:
		if len(content.Body) < asyncParseThreshold || mode == logic.BodyTabSSE && content.Binary {
			return nil
		}
	default:
		return nil
	}
	next := NewBodyViewer(b.deps, b.enableSSE)
	next.copyPreferences(b)
	next.exporting = b.exporting
	next.set(content)
	switch mode {
	case logic.BodyTabImage:
		next.image.changed = ui.NewSignal(uint64(0))
		next.image.ensure(b.deps.Runtime.Jobs, next.imageSource())
	case logic.BodyTabSSE:
		next.sse.update(content)
	default:
		next.form.ensure(content, mode)
	}
	return next
}

// Mounted viewers replace their own documents. Hidden panes have no binding
// that can release payloads left over from a different record.
func (p *Panel) dropHiddenContent(entry *logic.TrafficEntry, ready bool) {
	p.overview = overviewState{timeline: p.overview.timeline}
	tcp := logic.IsRawTCP(entry)
	if tcp || p.requestTab != tabRequestRaw {
		p.requestRaw.set("")
	}
	if tcp || p.responseTab != tabResponseRaw || !hasRawResponse(entry) {
		p.responseRaw.set("")
	}
	if (tcp || !ready || p.requestTab != tabRequestBody || p.showingRPC(entry, 0)) && p.requestBody.shown {
		p.requestBody.Reset()
	}
	if (tcp || !ready || p.responseTab != tabResponseBody || p.showingRPC(entry, 1)) && p.responseBody.shown {
		p.responseBody.Reset()
	}
	if tcp || p.responseTab != tabWebSocket {
		p.messages.closeDetail()
		p.messages.source, p.messages.filtered = nil, nil
	}
}

func (p *Panel) wantHTTPBody(entry *logic.TrafficEntry) bool {
	if logic.IsRawTCP(entry) {
		return false
	}
	return p.requestTab == tabRequestRaw || p.responseTab == tabResponseRaw || p.responseTab == tabWebSocket ||
		p.requestTab == tabRequestBody && !p.showingRPC(entry, 0) ||
		p.responseTab == tabResponseBody && !p.showingRPC(entry, 1)
}

type loadingDelay struct{ started time.Time }

func (d *loadingDelay) start() time.Duration {
	now := ui.Current().Now()
	if d.started.IsZero() {
		d.started = now
	}
	return loadingIndicatorDelay - now.Sub(d.started)
}

func (d *loadingDelay) spinner(theme nui.Theme) { d.indicator(theme, 24) }

func (d *loadingDelay) indicator(theme nui.Theme, size float32) {
	remaining := d.start()
	ready := ui.NewSignal(remaining <= 0)
	if remaining > 0 {
		ui.OnCleanup(ui.Current().After(remaining, func() { ready.Set(true) }))
	}
	ui.Show(ready, func() {
		widgets.Spinner(theme).Style(s.Width(size), s.Height(size), s.TextColor(func() s.Color { return theme.Get().Muted })).
			Role(ui.RoleStatus).Label(locales.AppLoading).Busy(true)
	})
}

func rememberTabIDs(ids []string, items []nui.TabItem) []string {
	ids = ids[:0]
	for _, item := range items {
		ids = append(ids, item.ID)
	}
	return ids
}

func pendingTabLabel(id string) string {
	switch id {
	case tabOverview:
		return locales.DetailOverview()
	case tabRequestRaw, tabResponseRaw:
		return locales.DetailRaw()
	case tabRequestHeaders:
		return locales.DetailRequestHeaders()
	case tabResponseHeaders:
		return locales.DetailResponseHeaders()
	case tabRequestQuery:
		return locales.DetailQuery()
	case tabRequestCookies, tabResponseCookies:
		return locales.DetailCookies()
	case tabRequestBody:
		return locales.DetailRequestBody()
	case tabResponseBody:
		return locales.DetailResponseBody()
	case tabWebSocket:
		return "WebSocket"
	case tabResponseTrailer:
		return locales.DetailResponseTrailers()
	case tabResponseError:
		return locales.CommonError()
	default:
		return ""
	}
}

func (p *Panel) pendingDetail(theme nui.Theme, entry *logic.TrafficEntry) {
	if p.pendingID != entry.ID {
		p.pendingID, p.detailWait = entry.ID, loadingDelay{}
	}
	if logic.IsRawTCP(entry) {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			widgets.PaneToolbar(nil, func() { p.closeButton(theme) })
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() { p.detailWait.spinner(theme) })
		})
		return
	}
	p.splitPanes(theme,
		func() { p.pendingPane(theme, false) },
		func() { p.pendingPane(theme, true) },
	)
}

func (p *Panel) pendingPane(theme nui.Theme, response bool) {
	key, selected, ids := "request-tabs", p.requestTab, p.requestTabIDs
	var trailing func()
	if response {
		key, selected, ids = "response-tabs", p.responseTab, p.responseTabIDs
		trailing = func() { p.closeButton(theme) }
	}
	if len(ids) == 0 {
		ids = []string{tabOverview, tabRequestRaw, tabRequestHeaders, tabRequestBody}
		if response {
			ids = []string{tabResponseRaw, tabResponseHeaders, tabResponseBody}
		}
	}
	items := make([]nui.TabItem, 0, len(ids))
	for _, id := range ids {
		items = append(items, nui.TabItem{ID: id, Label: pendingTabLabel(id), Disabled: true})
	}
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0), s.Background(func() s.Color { return theme.Get().Background })).Children(func() {
		// Bind a local selection: disabled pending tabs cannot alter preferences.
		p.tabBar(theme, key, ui.NewSignal(selected), func() []nui.TabItem { return items }, trailing)
		ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			p.detailWait.spinner(theme)
		})
	})
}

func (p *Panel) syncBodyDemand(entry *logic.TrafficEntry) {
	if p.retained != nil {
		return
	}
	if p.data.SetBodyDemand(p.wantHTTPBody(entry)) {
		// Raw and Hex borrow the full HTTP body. A decoded gRPC document
		// belongs to the selected call and outlives that separate demand.
		if p.canInspectRPC(entry, 0) {
			p.dropHiddenContent(entry, false)
		} else {
			p.Release()
		}
	}
	p.syncRPC(entry)
}
