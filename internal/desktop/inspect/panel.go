// Package inspect builds the traffic detail panel.
package inspect

import (
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/logic"
	"github.com/josexy/flowlens/internal/desktop/protolibrary"
	"github.com/josexy/flowlens/internal/desktop/store"
	apptheme "github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	proxyservice "github.com/josexy/flowlens/internal/services/proxy_service"
	settingservice "github.com/josexy/flowlens/internal/services/setting_service"
	"github.com/josexy/flowlens/locales"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

// Data is the entry a panel shows.
type Data interface {
	SelectedEntry() *logic.TrafficEntry
	BodyView() *proxyservice.TrafficBodyView
	// BodyVersion changes whenever BodyView does.
	BodyVersion() uint64
	BodyLoading() bool
}

// DetailSource publishes accepted metadata, body and selection changes.
type DetailSource interface {
	Data
	ObserveDetail() uint64
	// PendingEntry is only a target for the loading layout. RetainedDetail
	// belongs to the disabled panes until CommitDetail or forced disposal.
	PendingEntry() *logic.TrafficEntry
	RetainedDetail() *store.DetailSnapshot
	CommitDetail()
	// SetBodyDemand reports when the source releases its full HTTP body.
	SetBodyDemand(want bool) (released bool)
}

// LiveData shows the selection of the live capture.
type LiveData struct{ Traffic *store.TrafficStore }

// ObserveDetail isolates the active record from other table changes.
func (d LiveData) ObserveDetail() uint64 { return d.Traffic.ObserveDetail() }

// RetainedDetail keeps the current panes stable while the next row loads.
func (d LiveData) RetainedDetail() *store.DetailSnapshot { return d.Traffic.RetainedDetail() }

// CommitDetail releases the previous snapshot after a successful handoff.
func (d LiveData) CommitDetail() { d.Traffic.CommitDetail() }

// PendingEntry identifies a row still inside the keyboard delay.
func (d LiveData) PendingEntry() *logic.TrafficEntry {
	if d.Traffic.DetailDeferred() {
		return d.Traffic.Selected
	}
	return nil
}

// SelectedEntry excludes a closed detail and intermediate keyboard targets.
// The traffic table can retain its selection after the panel closes.
func (d LiveData) SelectedEntry() *logic.TrafficEntry {
	if !d.Traffic.ShowDetailPanel || d.Traffic.DetailDeferred() {
		return nil
	}
	return d.Traffic.Selected
}

// SetBodyDemand follows the active panes of the selected live row.
func (d LiveData) SetBodyDemand(want bool) bool { return d.Traffic.SetBodyDemand(want) }

// BodyView implements Data.
func (d LiveData) BodyView() *proxyservice.TrafficBodyView { return d.Traffic.BodyView }

// BodyVersion implements Data.
func (d LiveData) BodyVersion() uint64 { return d.Traffic.BodyViewVersion }

// BodyLoading implements Data.
func (d LiveData) BodyLoading() bool { return d.Traffic.BodyViewLoading }

// Dependencies are what a panel needs besides its data.
type Dependencies struct {
	Library  *protolibrary.Manager
	OpenGRPC func(id uint64) GRPCSource
	EditGRPC func(GRPCEdit)
	Runtime  store.Runtime
	Settings *store.SettingsStore
	Notifier *widgets.Notifier
	Icons    *widgets.ProcessIcons
	// PickSavePath asks where to save a file; an empty path means canceled.
	PickSavePath func(filename string) (string, error)
	// SaveBody writes a body to a file.
	SaveBody func(proxyservice.SaveBodyToFileRequest) error
}

// Tabs of the two halves of the panel.
const (
	tabOverview        = "request-overview"
	tabRequestRaw      = "request-raw"
	tabRequestHeaders  = "request-headers"
	tabRequestQuery    = "request-query"
	tabRequestCookies  = "request-cookies"
	tabRequestBody     = "request-body"
	tabWebSocket       = "websocket"
	tabResponseError   = "response-error"
	tabResponseRaw     = "response-raw"
	tabResponseHeaders = "response-headers"
	tabResponseCookies = "response-cookies"
	tabResponseTrailer = "response-trailers"
	tabResponseBody    = "response-body"

	splitRequestResponse = "requestResponse"
	defaultSplit         = 50
	minSplit             = 30
	maxSplit             = 70
)

// Panel shows one traffic entry.
type Panel struct {
	// OnClose hides this panel in its owning workspace.
	OnClose func()
	data    DetailSource
	deps    Dependencies
	window  *windowLayout

	entryID      uint64
	requestTab   string
	responseTab  string
	requestSort  logic.HeaderSortOrder
	responseSort logic.HeaderSortOrder
	trailerSort  logic.HeaderSortOrder
	split        float32
	splitLayout  settingservice.TrafficDetailLayout
	splitLoaded  bool
	overview     overviewState
	requestBody  *BodyViewer
	responseBody *BodyViewer
	requestRaw   *rawPane
	responseRaw  *rawPane
	messages     *MessageStream
	rpc          *ui.Signal[*Conversation]
	pendingRPC   *ui.Signal[*Conversation]
	rpcTab       [2]*ui.Signal[string]
	rpcPositions GRPCPositions
	// A mounted panel keeps its bindings across payload resets.
	requestChoice, responseChoice *ui.Signal[string]
	retaining                     *ui.Signal[bool]
	payload                       *ui.Signal[bodyRevision]
	generation                    uint64
	requestTabIDs                 []string
	responseTabIDs                []string
	pendingID                     uint64
	detailWait                    loadingDelay
	bodyWait                      loadingDelay
	retained                      *store.DetailSnapshot
	preparing                     *ui.Signal[preparedPanes]
}

// NewPanel returns a panel of data.
func NewPanel(data DetailSource, deps Dependencies) *Panel {
	return &Panel{
		data: data, deps: deps, requestTab: tabOverview, responseTab: tabResponseHeaders,
		overview:    overviewState{timeline: true},
		requestBody: NewBodyViewer(deps, false), responseBody: NewBodyViewer(deps, true),
		requestRaw: newRawPane(), responseRaw: newRawPane(), messages: NewMessageStream(deps),
		requestChoice: ui.NewSignal(tabOverview), responseChoice: ui.NewSignal(tabResponseHeaders),
		retaining: ui.NewSignal(false), payload: ui.NewSignal(bodyRevision{}),
		preparing:  ui.NewSignal(preparedPanes{}),
		rpc:        ui.NewSignal[*Conversation](nil),
		pendingRPC: ui.NewSignal[*Conversation](nil),
		rpcTab:     [2]*ui.Signal[string]{ui.NewSignal(rpcMessages), ui.NewSignal(rpcMessages)},
	}
}

// Release drops every viewer's data when its selection closes or is
// replaced. Cancel decoding/parsing before replacing the viewers so a posted
// background result cannot repopulate a hidden panel. Tab choices stay.
func (p *Panel) Release() {
	p.releaseRPC()
	p.messages.closeDetail()
	p.requestBody.release()
	p.responseBody.release()
	next := NewPanel(p.data, p.deps)
	next.OnClose = p.OnClose
	next.window = p.window
	next.rpc, next.pendingRPC, next.rpcTab = p.rpc, p.pendingRPC, p.rpcTab
	if p.retained == nil || !p.retained.Expired {
		p.cancelPendingRPC()
	}
	// Switching workspace tabs hides live capture without closing its detail.
	if entry := p.data.SelectedEntry(); entry != nil && entry.ID == p.entryID {
		next.rpcPositions = p.rpcPositions
	}
	next.requestChoice, next.responseChoice = p.requestChoice, p.responseChoice
	next.retaining, next.payload = p.retaining, p.payload
	next.preparing = p.preparing
	next.generation = p.generation + 1
	next.entryID = p.entryID
	next.requestTab, next.responseTab = p.requestTab, p.responseTab
	// Keep only small layout identifiers; no record, labels, or payloads.
	next.requestTabIDs, next.responseTabIDs = p.requestTabIDs, p.responseTabIDs
	// Expiring a retained view must not start a second loading delay.
	if p.retained != nil {
		// More arrow movements can change the target without rebuilding
		// the retained view. Carry its deadline to the latest row.
		if pending := p.data.PendingEntry(); pending != nil {
			next.pendingID, next.detailWait = pending.ID, p.detailWait
		}
		if next.pendingID != 0 || p.data.BodyLoading() || p.preparing.Peek() != (preparedPanes{}) || p.pendingRPC.Peek() != nil {
			next.bodyWait = p.bodyWait
		}
	}
	// A deadline can fire during preparation. The old viewers go away,
	// but the selected body's job must not restart.
	if p.retained == nil || p.data.BodyView() == nil || p.data.SelectedEntry() == nil {
		p.cancelPreparation()
	}
	next.requestSort, next.responseSort, next.trailerSort = p.requestSort, p.responseSort, p.trailerSort
	next.requestBody.copyPreferences(p.requestBody)
	next.responseBody.copyPreferences(p.responseBody)
	next.requestRaw.view.SetWordWrap(p.requestRaw.view.WordWrap())
	next.responseRaw.view.SetWordWrap(p.responseRaw.view.WordWrap())
	next.messages.filter = p.messages.filter
	*p = *next
}

func (p *Panel) copyText(text, success string) {
	if p.retained != nil {
		return
	}
	ui.Current().WriteClipboard(text)
	p.deps.Notifier.Success(success)
}

func splitName(layout settingservice.TrafficDetailLayout) string {
	return splitRequestResponse + ":" + string(layout)
}

func (p *Panel) reconcileTabs(entry *logic.TrafficEntry, entryChanged bool) {
	if entryChanged {
		p.requestSort, p.responseSort, p.trailerSort = logic.HeaderSortDefault, logic.HeaderSortDefault, logic.HeaderSortDefault
	}
	if p.requestTab == tabRequestQuery && len(logic.ParseURLQuery(entry.URL).Fields) == 0 {
		p.requestTab = tabRequestHeaders
	}
	if p.requestTab == tabRequestCookies && !hasRequestCookies(entry) {
		p.requestTab = tabRequestHeaders
	}
	websocket := logic.IsWebSocket(entry)
	if p.window != nil && !p.window.responseChosen {
		if entryChanged && proxyservice.IsGRPC(entry) {
			p.requestTab, p.responseTab = tabRequestBody, tabResponseBody
		} else if entry.Response != nil && p.responseTab == tabResponseHeaders {
			if ct, _ := logic.FirstHeaderValue(entry.Response.HeaderFields, "Content-Type"); logic.IsEventStream(ct) {
				p.responseTab = tabResponseBody
			}
		}
	}
	switch {
	case entry.Error != nil && (!proxyservice.IsGRPC(entry) || entryChanged):
		p.responseTab = tabResponseError
	case entryChanged && websocket && (p.window == nil || !p.window.responseChosen):
		p.responseTab = tabWebSocket
	case p.responseTab == tabResponseCookies && !hasResponseCookies(entry):
		p.responseTab = tabResponseHeaders
	case (p.responseTab == tabResponseError && entry.Error == nil && !websocket) || (p.responseTab == tabWebSocket && !websocket) || (p.responseTab == tabResponseTrailer && !hasTrailers(entry)):
		p.responseTab = tabResponseHeaders
	case p.responseTab == tabResponseError && websocket:
		p.responseTab = tabWebSocket
	}
}

func hasRequestCookies(entry *logic.TrafficEntry) bool {
	return entry.Request != nil && logic.HasCookieHeader(entry.Request.HeaderFields, "cookie")
}

func hasResponseCookies(entry *logic.TrafficEntry) bool {
	return entry.Response != nil && logic.HasCookieHeader(entry.Response.HeaderFields, "set-cookie")
}

func hasTrailers(entry *logic.TrafficEntry) bool {
	return entry.Response != nil && len(entry.Response.TrailerFields) > 0
}

func (p *Panel) loadSplit() {
	layout := p.deps.Settings.TrafficDetailLayout()
	if p.splitLoaded && layout == p.splitLayout {
		return
	}
	p.splitLoaded, p.splitLayout = true, layout
	p.split = p.deps.Settings.TrafficDetailSplit(splitName(layout), defaultSplit)
}

type bodyRevision struct {
	version        uint64
	loading, ready bool
	preparing      bool
}

type detailRevision struct {
	entry    *logic.TrafficEntry
	revision uint64
}

type detailKey struct {
	record                 *ui.Signal[detailRevision]
	pending                *logic.TrafficEntry
	generation             uint64
	raw, loading, closable bool
}

// Build mounts the embedded inspector on the same surface as a detail window.
func (p *Panel) Build(theme nui.Theme) {
	widgets.MutedPage(theme, p.buildContent)
}

// A stream chunk updates the body dependency only. Editors, tab bars and
// the other pane stay mounted.
func (p *Panel) buildContent(theme nui.Theme) {
	ui.OnCleanup(p.releaseRPC)
	ui.DynamicOn(p.rpc.Get, func(c *Conversation) {
		if c != nil {
			c.watchLibrary()
			c.Dialogs(theme)
		}
	})
	key := ui.NewSignal(detailKey{})
	source := p.data
	ui.OnCleanup(p.cancelPreparation)
	refresh := func() {
		p.prepareTransition()
		data := p.displayData()
		entry := data.SelectedEntry()
		next := detailKey{generation: p.generation, closable: p.OnClose != nil}
		if entry == nil {
			p.releaseRPC()
			next.pending = p.data.PendingEntry()
			next.loading = data.BodyLoading()
			if next.pending == nil {
				p.pendingID, p.entryID = 0, 0
			}
		} else {
			next.raw = logic.IsRawTCP(entry)
			// Record changes update the documents inside compatible panes.
			revision := detailRevision{entry, entry.Revision}
			if old := key.Peek(); old.record != nil && old.generation == next.generation && old.raw == next.raw {
				next.record = old.record
				next.record.Set(revision)
			} else {
				next.record = ui.NewSignal(revision)
			}
			if p.retained == nil {
				p.pendingID, p.detailWait = 0, loadingDelay{}
			}
			changed := p.entryID != entry.ID
			if changed {
				p.rpcPositions = GRPCPositions{}
				if p.window == nil {
					p.rpcTab[0].Set(rpcMessages)
					p.rpcTab[1].Set(rpcMessages)
				}
			}
			p.reconcileTabs(entry, changed)
			if changed {
				p.dropHiddenContent(entry, data.BodyView() != nil)
			}
			p.entryID = entry.ID
			p.syncBodyDemand(entry)
		}
		preparing := p.preparing.Peek() != (preparedPanes{})
		if p.retained != nil {
			// A body read can finish before its first preview. If the user
			// leaves then, retain the loading pane without mounting the
			// canceled decoder or parser again for the previous record.
			preparing = p.payload.Peek().preparing
		}
		if !data.BodyLoading() && !preparing && p.retained == nil && next.pending == nil && p.pendingRPC.Peek() == nil {
			p.bodyWait = loadingDelay{}
		}
		p.requestChoice.Set(p.requestTab)
		p.responseChoice.Set(p.responseTab)
		p.retaining.Set(p.retained != nil)
		key.Set(next)
		p.payload.Set(bodyRevision{data.BodyVersion(), data.BodyLoading(), data.BodyView() != nil, preparing})
	}
	p.watchPendingRPC(refresh)
	type update struct {
		revision          uint64
		waiting           bool
		request, response string
	}
	ui.Watch(func() update {
		u := update{revision: source.ObserveDetail(), waiting: p.preparing.Get().waiting()}
		if u.waiting {
			// Once retention expires the tabs are interactive again.
			u.request, u.response = p.requestChoice.Get(), p.responseChoice.Get()
		}
		return u
	}, func(_, _ update) { refresh() })
	ui.Dynamic(func() {
		current := key.Get()
		if current.record == nil {
			if current.pending != nil {
				p.pendingDetail(theme, current.pending)
				return
			}
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
				if current.closable {
					widgets.PaneToolbar(nil, func() { p.closeButton(theme) })
				}
				if current.loading {
					ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() { p.bodyWait.spinner(theme) })
				} else {
					p.detailWait = loadingDelay{}
					emptyState(theme, lucide.MousePointerClick(), locales.DetailSelectRequest())
				}
			})
			return
		}
		read := func() *logic.TrafficEntry { return current.record.Get().entry }
		if current.raw {
			ui.Dynamic(func() { p.rawTCP(theme, read()) })
			return
		}
		p.splitPanes(theme, func() { p.requestPane(theme, read) }, func() { p.responsePane(theme, read) })
	})
}

func (p *Panel) splitPanes(theme nui.Theme, request, response func()) {
	if w := p.window; w != nil {
		widgets.PercentSplitter(theme, w.share, widgets.SplitOptions{
			Min: minSplit, Max: maxSplit, Vertical: w.stacked.Get,
		}, request, response).Key("detail-split").Style(s.Width(s.Fill), s.Height(s.Fill))
		return
	}
	share := ui.NewSignal(float32(defaultSplit))
	ui.Watch(p.deps.Settings.TrafficDetailLayout, func(_, _ settingservice.TrafficDetailLayout) {
		p.loadSplit()
		share.Set(p.split)
	})
	widgets.PercentSplitter(theme, share, widgets.SplitOptions{
		Min: minSplit, Max: maxSplit,
		Vertical: func() bool {
			return p.deps.Settings.TrafficDetailLayout() == settingservice.TrafficDetailLayoutVertical
		},
		OnChange: func(percent float32) {
			p.split = percent
			p.deps.Settings.SetTrafficDetailSplit(splitName(p.splitLayout), percent)
		},
	}, request, response).Key("detail-split").Style(s.Width(s.Fill), s.Height(s.Fill))
}

func countLabel(label string, count int) string { return label + "(" + strconv.Itoa(count) + ")" }

func detailPane() ui.Element {
	return ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0))
}

// Keep the entire viewer on the data surface, including space below short lists.
func viewerFrame(theme nui.Theme) s.Attr {
	return s.Of(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0), s.BorderWidth(1), theme.Style(func(t nui.Tokens) s.Attr {
		return s.Of(s.Background(t.Background), s.BorderColor(t.Border))
	}))
}

func (p *Panel) tabBar(theme nui.Theme, key string, value *ui.Signal[string], items func() []nui.TabItem, trailing func()) {
	ui.Box().Key(key).Style(s.Width(s.Fill), s.NoShrink(true)).Children(func() {
		widgets.TabStrip(theme, value, items, widgets.TabStripOptions{Label: func() string { return key }, PaddingX: 10, Trailing: trailing, Disabled: p.retaining.Get,
			OnChange: func(id string) {
				if p.retained != nil {
					return
				}
				switch value {
				case p.requestChoice:
					p.requestTab = id
				case p.responseChoice:
					p.responseTab = id
					if p.window != nil {
						p.window.responseChosen = true
					}
				default:
					return
				}
				if entry := p.data.SelectedEntry(); entry != nil {
					p.syncBodyDemand(entry)
				}
			}})
	})
}

func requestItems(entry *logic.TrafficEntry) []nui.TabItem {
	headers := []logic.HeaderField{}
	if entry.Request != nil {
		headers = entry.Request.HeaderFields
	}
	items := []nui.TabItem{
		{ID: tabOverview, Label: locales.DetailOverview()},
		{ID: tabRequestRaw, Label: locales.DetailRaw()},
		{ID: tabRequestHeaders, Label: countLabel(locales.DetailRequestHeaders(), len(headers))},
	}
	query := logic.ParseURLQuery(entry.URL)
	if len(query.Fields) > 0 {
		items = append(items, nui.TabItem{ID: tabRequestQuery, Label: countLabel(locales.DetailQuery(), len(query.Fields))})
	}
	if hasRequestCookies(entry) {
		items = append(items, nui.TabItem{ID: tabRequestCookies, Label: countLabel(locales.DetailCookies(), len(logic.HeadersRecordToFields(logic.RequestCookiesRecord(headers))))})
	}
	return append(items, nui.TabItem{ID: tabRequestBody, Label: locales.DetailRequestBody()})
}

// Keep an unchanged field grid and its focused cell mounted across patches.
func headerFields(message func() *proxyservice.HTTPMessage, trailers bool) *ui.Memo[[]logic.HeaderField] {
	return ui.NewMemoFunc(func() []logic.HeaderField {
		m := message()
		if m == nil {
			return nil
		}
		if trailers {
			return m.TrailerFields
		}
		return m.HeaderFields
	}, slices.Equal[[]logic.HeaderField])
}

func (p *Panel) requestPane(theme nui.Theme, read func() *logic.TrafficEntry) {
	id := ui.NewMemo(func() uint64 { return read().ID })
	headers := headerFields(func() *proxyservice.HTTPMessage { return read().Request }, false)
	items := ui.NewMemoFunc(func() []nui.TabItem { return requestItems(read()) }, nil)
	ui.WatchFunc(items.Get, func(next, _ []nui.TabItem) { p.requestTabIDs = rememberTabIDs(p.requestTabIDs, next) }, nil)
	detailPane().Children(func() {
		p.tabBar(theme, "request-tabs", p.requestChoice, items.Get, nil)
		ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Disabled(p.retaining).DimDisabled(false).Busy(p.retaining).Children(func() {
			ui.Dynamic(func() {
				switch p.requestChoice.Get() {
				case tabRequestRaw:
					p.buildRaw(theme, read, p.requestRaw, false)
				case tabRequestHeaders:
					id.Get()
					p.headersPane(theme, headersPaneOptions{
						title: locales.WorkspaceHttpRequestRequestHeaderList(), fields: headers.Get(), sort: &p.requestSort,
						jsonLabel: locales.DetailCopyRequestHeadersJson(), sortLabel: locales.DetailSortRequestHeaders(), textLabel: locales.DetailCopyRequestHeadersText(),
						jsonCopied: locales.DetailRequestHeadersCopiedJson(), textCopied: locales.DetailRequestHeadersCopiedText(), sorted: locales.DetailRequestHeadersSortedState,
					})
				case tabRequestQuery:
					p.queryPane(theme, logic.ParseURLQuery(read().URL))
				case tabRequestCookies:
					id.Get()
					p.requestCookiesPane(theme, headers.Get())
				case tabRequestBody:
					p.bodyPane(theme, read, false)
				default:
					id.Get()
					p.overviewPane(theme, read)
				}
			})
		})
	})
}

func (p *Panel) responseItems(entry *logic.TrafficEntry) []nui.TabItem {
	if entry.Error != nil && !proxyservice.IsGRPC(entry) {
		return []nui.TabItem{{ID: tabResponseError, Label: locales.CommonError()}}
	}
	var items []nui.TabItem
	if entry.Error != nil {
		items = append(items, nui.TabItem{ID: tabResponseError, Label: locales.CommonError()})
	}
	if logic.IsWebSocket(entry) {
		items = append(items, nui.TabItem{ID: tabWebSocket, Label: "WebSocket"})
	}
	headers := []logic.HeaderField{}
	if entry.Response != nil {
		headers = entry.Response.HeaderFields
	}
	items = append(items, nui.TabItem{ID: tabResponseRaw, Label: locales.DetailRaw()},
		nui.TabItem{ID: tabResponseHeaders, Label: countLabel(locales.DetailResponseHeaders(), len(headers))})
	if hasResponseCookies(entry) {
		items = append(items, nui.TabItem{ID: tabResponseCookies, Label: countLabel(locales.DetailCookies(), len(logic.ParseResponseCookies(headers)))})
	}
	if hasTrailers(entry) {
		items = append(items, nui.TabItem{ID: tabResponseTrailer, Label: countLabel(locales.DetailResponseTrailers(), len(entry.Response.TrailerFields))})
	}
	return append(items, nui.TabItem{ID: tabResponseBody, Label: locales.DetailResponseBody()})
}

// summaryChip is a small label beside the response tabs.
func summaryChip(text string, foreground, background s.Color) ui.Element {
	return ui.Box().Style(s.MinHeight(20), s.Padding(0, 8, 0, 8), s.Radius(6), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true), s.Background(background)).Children(func() {
		ui.Text(text).Style(s.SingleLine(true), apptheme.FontSize(14), s.FontWeight(s.Bold), s.TextColor(foreground))
	})
}

// statusChipColors are the text and background of a status code's chip.
func statusChipColors(theme nui.Tokens, status int) (s.Color, s.Color) {
	switch {
	case status >= 500:
		return s.Hex("#dc2626"), s.RGBA(239, 68, 68, 0.14)
	case status >= 400:
		return s.Hex("#b45309"), s.RGBA(245, 158, 11, 0.16)
	case status >= 300:
		return s.Hex("#0284c7"), s.RGBA(14, 165, 233, 0.14)
	case status >= 200:
		return s.Hex("#16a34a"), s.RGBA(34, 197, 94, 0.14)
	default:
		return theme.Muted, theme.Elevated
	}
}

func (p *Panel) responseChips(theme nui.Theme, entry *logic.TrafficEntry) {
	rpc := proxyservice.IsGRPC(entry)
	if entry.Error != nil && !rpc {
		return
	}
	ui.Row().Style(s.NoShrink(true), s.Gap(6), s.Align(s.Center)).Children(func() {
		status := "-"
		if entry.StatusCode != 0 {
			status = strconv.Itoa(entry.StatusCode)
		}
		foreground, background := statusChipColors(theme.Get(), entry.StatusCode)
		tip := strings.TrimSpace(entry.Status)
		if rpc {
			status = logic.TrafficStatusLabel(entry)
			tip = strings.TrimSpace(tip + "\ngRPC " + rpcStatus(entry))
			code, open := proxyservice.GRPCResult(entry)
			switch {
			case entry.Error != nil || !open && code.Present && !code.Invalid && code.Value != 0:
				foreground = theme.Get().Error
				background = foreground.Alpha(.14)
			case open || !code.Present || code.Invalid:
				foreground = theme.Get().Warning
				background = foreground.Alpha(.14)
			}
		}
		chip := summaryChip(status, foreground, background)
		if tip != "" {
			nui.Tooltip(theme, chip, tip, nui.TooltipOptions{})
		}
		protocol := "-"
		if entry.Response != nil && entry.Response.Proto != "" {
			protocol = entry.Response.Proto
		}
		summaryChip(protocol, theme.Get().Muted, theme.Get().Elevated)
	})
}

func (p *Panel) responsePane(theme nui.Theme, read func() *logic.TrafficEntry) {
	id := ui.NewMemo(func() uint64 { return read().ID })
	message := func() *proxyservice.HTTPMessage { return read().Response }
	waiting := ui.NewMemo(func() bool { return !hasRawResponse(read()) })
	headers, trailers := headerFields(message, false), headerFields(message, true)
	warning := ui.NewMemo(func() string { return truncatedTrailers(message()) })
	items := ui.NewMemoFunc(func() []nui.TabItem { return p.responseItems(read()) }, nil)
	ui.WatchFunc(items.Get, func(next, _ []nui.TabItem) { p.responseTabIDs = rememberTabIDs(p.responseTabIDs, next) }, nil)
	detailPane().Children(func() {
		p.tabBar(theme, "response-tabs", p.responseChoice, items.Get, func() {
			ui.Dynamic(func() { p.responseChips(theme, read()) })
			p.closeButton(theme)
		})
		ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Disabled(p.retaining).DimDisabled(false).Busy(p.retaining).Children(func() {
			ui.Dynamic(func() {
				switch p.responseChoice.Get() {
				case tabResponseError:
					p.errorPane(theme, read())
				case tabWebSocket:
					p.webSocketPane(theme)
				case tabResponseRaw:
					ui.Show(func() bool { return hasRawResponse(read()) }, func() {
						p.buildRaw(theme, read, p.responseRaw, true)
					}, func() { ui.Dynamic(func() { emptyState(theme, lucide.Clock3(), locales.DetailRawHttpWaiting()) }) })
				case tabResponseCookies:
					id.Get()
					p.responseCookiesPane(theme, headers.Get())
				case tabResponseTrailer:
					id.Get()
					p.headersPane(theme, headersPaneOptions{
						title: locales.DetailResponseTrailerList(), fields: trailers.Get(), sort: &p.trailerSort,
						warning:   warning.Get(),
						jsonLabel: locales.DetailCopyResponseTrailersJson(), sortLabel: locales.DetailSortResponseTrailers(), textLabel: locales.DetailCopyResponseTrailersText(),
						jsonCopied: locales.DetailResponseTrailersCopiedJson(), textCopied: locales.DetailResponseTrailersCopiedText(), sorted: locales.DetailResponseTrailersSortedState,
					})
				case tabResponseBody:
					p.bodyPane(theme, read, true)
				default:
					if p.window != nil && waiting.Get() {
						emptyState(theme, lucide.Clock3(), locales.DetailRawHttpWaiting())
						return
					}
					id.Get()
					p.headersPane(theme, headersPaneOptions{
						title: locales.WorkspaceHttpRequestResponseHeaderList(), fields: headers.Get(), sort: &p.responseSort,
						jsonLabel: locales.DetailCopyResponseHeadersJson(), sortLabel: locales.DetailSortResponseHeaders(), textLabel: locales.DetailCopyResponseHeadersText(),
						jsonCopied: locales.DetailResponseHeadersCopiedJson(), textCopied: locales.DetailResponseHeadersCopiedText(), sorted: locales.DetailResponseHeadersSortedState,
					})
				}
			})
		})
	})
}

func (p *Panel) closeButton(theme nui.Theme) {
	if p.OnClose == nil {
		return
	}
	button := nui.Button(theme, "", func() nui.ButtonOptions {
		return nui.ButtonOptions{
			Variant: nui.Ghost, Color: nui.Neutral, Size: nui.XS, Square: true,
			Leading: lucide.X(), AccessibleLabel: locales.DetailClosePanel(),
		}
	}).Key("close-details").OnClick(p.OnClose)
	nui.Tooltip(theme, button, locales.DetailClosePanel, nui.TooltipOptions{})
}

func (p *Panel) errorPane(theme nui.Theme, entry *logic.TrafficEntry) {
	ui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(8)).Children(func() {
		ui.Text(logic.FormatTimeRFC3339(entry.Error.Timestamp)).Style(apptheme.FontSize(14), s.TextColor(func() s.Color { return theme.Get().Muted }))
		ui.Text(entry.Error.Error).Selectable().Style(apptheme.FontSize(14), s.TextColor(func() s.Color { return theme.Get().Error }))
	})
}

func truncatedTrailers(message *proxyservice.HTTPMessage) string {
	if message != nil && message.TrailersTruncated {
		return locales.DetailTrailerFieldsTruncated()
	}
	return ""
}
