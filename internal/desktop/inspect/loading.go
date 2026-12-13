package inspect

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/logic"
	"github.com/josexy/flowlens/internal/desktop/store"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	"github.com/josexy/flowlens/locales"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

const loadingIndicatorDelay = store.HistoryDetailTransitionDelay

type transitionData interface {
	RetainedDetail() *store.DetailSnapshot
}

type historyTransition interface {
	deferredData
	ReleaseRetainedDetail()
}

func (p *Panel) displayData() Data {
	if p.retained != nil {
		return p.retained
	}
	return p.data
}

func (p *Panel) prepareTransition() {
	p.retained = nil
	data, ok := p.data.(transitionData)
	if !ok || data.RetainedDetail() == nil {
		return
	}
	// Live data releases its snapshot when the keyboard delay ends. History
	// can keep it until the incoming panes are ready or the deadline passes.
	if history, ok := p.data.(historyTransition); ok {
		if entry := p.data.SelectedEntry(); entry != nil && p.needsBody(entry) {
			history.RequestBody()
		}
		if history.PendingEntry() == nil && !p.data.BodyLoading() {
			history.ReleaseRetainedDetail()
			return
		}
		p.detailWait.start()
		p.bodyWait.start()
	}
	p.retained = data.RetainedDetail()
	// Menus and dialogs are hosted outside the disabled pane. Retire their
	// actions before a shortcut or a click could copy the previous record.
	if !p.retaining.Peek() {
		p.messages.closeDetail()
		for _, viewer := range []*BodyViewer{p.requestBody, p.responseBody} {
			// Keep rendered data, but stop parsing or decoding the old body.
			viewer.release()
			viewer.sse.closeDetail()
			viewer.form.detail.release()
			viewer.hex.menu.Set(false)
			if menu := viewer.image.menu; menu != nil {
				menu.Set(false)
			}
		}
	}
}

func (p *Panel) needsBody(entry *logic.TrafficEntry) bool {
	if logic.IsRawTCP(entry) {
		return false
	}
	// Resolve the incoming tabs without changing those of the retained view.
	next := *p
	next.reconcileTabs(entry, entry.ID != p.entryID)
	return next.bodyTabActive()
}

func (p *Panel) bodyTabActive() bool {
	return p.requestTab == tabRequestRaw || p.requestTab == tabRequestBody ||
		p.responseTab == tabResponseRaw || p.responseTab == tabResponseBody || p.responseTab == tabWebSocket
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
	want := !logic.IsRawTCP(entry) && p.bodyTabActive()
	if live, ok := p.data.(LiveData); ok {
		live.Traffic.SetBodyDemand(want)
	} else if deferred, ok := p.data.(deferredData); ok && want {
		deferred.RequestBody()
	}
}
