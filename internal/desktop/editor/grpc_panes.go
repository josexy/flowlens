package editor

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/inspect"
	"github.com/josexy/flowlens/internal/desktop/logic"
	"github.com/josexy/flowlens/internal/desktop/store"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	"github.com/josexy/flowlens/internal/pkg/grpcwire"
	proxyservice "github.com/josexy/flowlens/internal/services/proxy_service"
	"github.com/josexy/flowlens/locales"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

// Counts, status and metadata must all belong to the same displayed call.
type grpcResult struct {
	call     *proxyservice.GRPCCall
	messages *inspect.Conversation
	state    proxyservice.GRPCState
	starting bool
	problem  string
	pane     string
}

type grpcView struct {
	shown    *ui.Signal[grpcResult]
	messages *ui.Memo[*inspect.Conversation]
	holding  *ui.Memo[bool]
}

func (p *grpcPane) conversation(call *proxyservice.GRPCCall) *inspect.Conversation {
	if p.positionCall != call.ID {
		p.positionCall = call.ID
		p.positions = inspect.GRPCPositions{}
	}
	return inspect.NewConversation(p.editor.Host.Inspect, inspect.GRPCSource{
		Load: call.Snapshot, Client: true, Path: p.g.Current.Method,
	}, &p.positions)
}

func (p *grpcPane) presentation(t nui.Theme) grpcView {
	g := p.g
	shown := ui.NewSignalFunc(grpcResult{}, nil)
	active := func() *proxyservice.GRPCCall { p.activity(); return g.Call }
	view := grpcView{
		shown:    shown,
		messages: ui.NewMemo(func() *inspect.Conversation { return shown.Get().messages }),
		holding:  ui.NewMemo(func() bool { return active() != shown.Get().call }),
	}
	ui.Watch(active, func(call, _ *proxyservice.GRPCCall) {
		// Retire the old reader immediately. Only its inert rows survive until
		// a fast unary reply is ready, or the normal progress deadline expires.
		var messages *inspect.Conversation
		var sequence uint64
		ui.OnCleanup(func() { messages.Close() })
		method, ok := p.methodFor(&g.Current)
		hold := ui.NewSignal(g.Starting && ok && !method.ClientStreaming && !method.ServerStreaming)
		if hold.Peek() {
			ui.OnCleanup(ui.Current().After(store.DetailTransitionDelay, func() { hold.Set(false) }))
		}
		type progress struct {
			revision uint64
			hold     bool
		}
		ui.Watch(func() progress { return progress{p.activity(), hold.Get()} }, func(next, _ progress) {
			if g.Call != call || next.hold && g.Running() {
				return
			}
			problem := g.ErrorDetails()
			switch {
			case call == nil || g.Starting || problem != "" && g.State.Sequence == 0:
				messages.Close()
				messages = nil
			case messages == nil:
				messages = p.conversation(call)
			case sequence != g.State.Sequence:
				messages.Refresh()
			}
			sequence = g.State.Sequence
			if next.hold && messages != nil && problem == "" {
				ui.Watch(messages.PrepareResponse(), func(ready, _ bool) {
					if ready {
						hold.Set(false)
					}
				})
				return
			}
			shown.Set(grpcResult{
				call: call, messages: messages, state: g.State,
				starting: g.Starting, problem: problem, pane: g.ResultPane,
			})
		})
	})
	ui.DynamicOn(func() *inspect.Conversation {
		if view.holding.Get() {
			return nil
		}
		return view.messages.Get()
	}, func(c *inspect.Conversation) {
		if c != nil {
			c.Dialogs(t)
		}
	})
	return view
}

func (v grpcView) messageList(t nui.Theme, side grpcwire.Direction) {
	ui.DynamicOn(v.messages.Get, func(c *inspect.Conversation) {
		// Keep already mounted rows during a unary handoff, but never mount
		// the retired reader when the user switches panes.
		if c != nil && !v.holding.Peek() {
			c.Build(t, side)
		}
	})
}

func (p *grpcPane) input(t nui.Theme, view grpcView) {
	g := p.g
	ui.Column().Key("grpc-input").Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0), s.MinWidth(0)).Children(func() {
		selected := p.activePane(&g.InputPane)
		widgets.TabStrip(t, selected, func() []nui.TabItem {
			p.observe()
			items := []nui.TabItem{{ID: "input", Label: locales.GrpcMsgInput()}}
			if n := view.messages.Get().Count(grpcwire.Request); n > 0 || selected.Get() == "sent" {
				items = append(items, nui.TabItem{ID: "sent", Label: fmt.Sprintf("%s (%d)", locales.GrpcSent(), n)})
			}
			return append(items, nui.TabItem{ID: "metadata", Label: fmt.Sprintf("%s (%d)", locales.GrpcMetadata(), enabledRowCount(g.Metadata))},
				nui.TabItem{ID: "settings", Label: locales.WorkspaceHttpRequestSettings()})
		}, widgets.TabStripOptions{Label: locales.GrpcRequest, PaddingX: 10})
		ui.Column().Style(s.Width(s.Fill), s.MinHeight(0), s.Grow(1), s.Basis(0)).Children(func() {
			ui.DynamicOn(selected.Get, func(tab string) {
				switch tab {
				case "sent":
					view.messageList(t, grpcwire.Request)
				case "metadata":
					widgets.PaneTitle(t, locales.GrpcMetadata, func() {
						iconAction(t, "add", lucide.Plus(), locales.GrpcMetadataAdd, nil, func() { g.Metadata = append(g.Metadata, logic.EditableRow{Enabled: true}); p.commit() })
					})
					p.editableRows(t, &g.Metadata, rowsOptions{})
				case "settings":
					p.settings(t)
				default:
					widgets.PaneToolbar(func() {
						ui.Text(func() string {
							if m, ok := p.method(); ok {
								return m.Input
							}
							return "ProtoJSON"
						}).Style(s.MinWidth(0), s.SingleLine(true))
					}, func() {
						iconAction(t, "grpc-template", lucide.FileCode(), locales.GrpcTemplate, func() bool { _, ok := p.method(); return !ok }, p.template)
						widgets.WordWrapButton(t, p.body)
					})
					widgets.PaneContent(func() { p.body.Build(t, p.editor.Data.Settings.CodeFont) })
				}
			})
		})
	})
}
func (p *grpcPane) settings(t nui.Theme) {
	d := &p.g.Draft
	settingsContent(t, locales.WorkspaceHttpRequestSettings, func() {
		p.proxySettings(t, (*string)(&d.ProxyMode), &d.CustomProxy)
		settingRow(t, "skip-tls", locales.WorkspaceHttpRequestSkipVerifyTls, func() {
			nui.Switch(t, bindField(&p.requestRows, &d.SkipVerifyTLS), nui.SwitchOptions{Size: nui.SM}).Label(locales.WorkspaceHttpRequestSkipVerifyTls)
		})
		numberField(&p.requestRows, t, "grpc-deadline", locales.WorkspaceHttpRequestRequestTimeout, locales.WorkspaceHttpRequestRequestTimeoutPlaceholder, &d.TimeoutMS, 100, func(n float64) int { return min(86400000, max(0, int(n))) })
		selectRow(t, "grpc-compression", locales.GrpcCompression, bindField(&p.requestRows, &d.Compression), func() []nui.Option[string] {
			return []nui.Option[string]{{Value: "identity", Label: locales.GrpcNoCompression()}, {Value: "gzip", Label: "gzip"}}
		})
		bound := func(n float64) int { return min(64, max(1, int(n))) }
		numberField(&p.requestRows, t, "grpc-max-send", locales.GrpcMessageLimitSend, nil, &d.SendLimitMiB, 1, bound)
		numberField(&p.requestRows, t, "grpc-max-receive", locales.GrpcMessageLimitReceive, nil, &d.ReceiveLimitMiB, 1, bound)
	})
}
func (g grpcResult) status() string {
	switch {
	case g.starting:
		return locales.GrpcStarting()
	case g.state.Terminal:
		return g.state.Code.Label()
	case g.state.HalfClosed:
		return locales.GrpcEndWait()
	case g.call != nil:
		return locales.GrpcPending()
	}
	return ""
}

func (v grpcView) statusBadge(t nui.Theme) {
	status := func() string { return v.shown.Get().status() }
	ui.Show(func() bool { return status() != "" }, func() {
		badge := nui.Badge(t, status, func() nui.BadgeOptions {
			result := v.shown.Get()
			color := nui.Info
			if result.state.Terminal {
				color = nui.Success
				if result.state.Code.Value != 0 {
					color = nui.Error
				}
			}
			return nui.BadgeOptions{Color: color, Variant: nui.Soft}
		}).Key("grpc-status")
		nui.Tooltip(t, badge, func() string { return v.shown.Get().state.Message }, nui.TooltipOptions{})
	})
}

func (g grpcResult) tabs() []nui.TabItem {
	var items []nui.TabItem
	failed := g.problem != ""
	if failed {
		items = append(items, nui.TabItem{ID: logic.ResponseTabError, Label: locales.CommonError()})
	}
	// Keep a selected reply pane while its snapshot reloads on remount.
	if n := g.messages.Count(grpcwire.Response); !failed || n > 0 || g.messages != nil && g.pane == "messages" {
		items = append(items, nui.TabItem{ID: "messages", Label: fmt.Sprintf("%s (%d)", locales.GrpcReplies(), n)})
	}
	if !failed || len(g.state.Header) > 0 {
		items = append(items, nui.TabItem{ID: "initial", Label: locales.GrpcInitial()})
	}
	if !failed || len(g.state.Trailer) > 0 {
		items = append(items, nui.TabItem{ID: "trailing", Label: locales.GrpcTrailing()})
	}
	return items
}

func (p *grpcPane) result(t nui.Theme, view grpcView) {
	// Switch panes with the displayed result, including a held unary reply.
	selected := widgets.EditValue(func() string { return view.shown.Get().pane }, func(tab string) {
		p.g.ResultPane = tab
		p.doc.TabChanged(p.tabKey)
	})
	ui.Column().Key("grpc-results").Style(s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0)).Children(func() {
		widgets.TabStrip(t, selected, func() []nui.TabItem { return view.shown.Get().tabs() }, widgets.TabStripOptions{
			Label: locales.GrpcLocalOnly, PaddingX: 10,
			Trailing: func() { view.statusBadge(t) },
		})
		ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Basis(0)).Disabled(view.holding).DimDisabled(false).Busy(view.holding).Children(func() {
			ui.DynamicOn(selected.Get, func(tab string) {
				if tab == logic.ResponseTabError {
					ui.Dynamic(func() {
						result := view.shown.Get()
						title := locales.GrpcCallFailed()
						if result.state.Code.Value == 1 {
							title = locales.WorkspaceHttpRequestRequestCancelledTitle()
						}
						requestErrorCard(t, p.editor, title, result.problem)
					})
					return
				}
				if tab == "initial" || tab == "trailing" {
					ui.Dynamic(func() {
						state := view.shown.Get().state
						rows, title := state.Header, locales.GrpcInitial()
						if tab == "trailing" {
							rows, title = state.Trailer, locales.GrpcTrailing()
						}
						var fields []logic.HeaderField
						for _, kv := range rows {
							fields = append(fields, logic.HeaderField{Name: kv.Name, Value: kv.Value})
						}
						fieldsPane(t, p.editor, title, fields, "", locales.DetailCopyResponseHeadersJson(), locales.DetailCopyResponseHeadersText(), locales.DetailResponseHeadersCopiedJson(), locales.DetailResponseHeadersCopiedText())
					})
					return
				}
				ui.Show(func() bool { return view.shown.Get().call == nil }, func() {
					ui.Dynamic(func() {
						if _, ok := p.method(); ok {
							emptyPane(t, lucide.Network(), locales.WorkspaceHttpRequestRequestNotStarted(), locales.GrpcSendHint())
						} else {
							emptyPane(t, lucide.BookOpen(), locales.GrpcRequest(), locales.GrpcReady())
						}
					})
				})
				view.messageList(t, grpcwire.Response)
			})
		})
	})
}
