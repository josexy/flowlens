package editor

import (
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/inspect"
	"github.com/josexy/flowlens/internal/desktop/logic"
	"github.com/josexy/flowlens/internal/desktop/shortcuts"
	apptheme "github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	"github.com/josexy/flowlens/locales"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

// Tabs of a WebSocket Client.
const (
	socketTabMessage         = "message"
	socketTabHeaders         = "headers"
	socketTabQuery           = "query"
	socketTabCookies         = "cookies"
	socketTabSettings        = "settings"
	socketTabResponseHeaders = "response-headers"
	socketTabResponseCookies = "response-cookies"
	socketTabResponse        = "response"
	socketTabResponseError   = "response-error"
	socketStatusConnected    = logic.WebSocketConnected
	socketStatusConnecting   = logic.WebSocketConnecting
	socketStatusError        = logic.WebSocketError
	socketStatusCancelled    = logic.WebSocketCancelled
	socketStatusClosed       = logic.WebSocketClosed
	socketStatusIdle         = logic.WebSocketIdle
	draftTypeBinaryFile      = "binary-file"
)

// socketPane shows one WebSocket Client tab.
type socketPane struct {
	editor *Editor
	key    string
	tab    *logic.WorkspaceTab
	state  *logic.WebSocketClientState
	requestRows
	draft                 *widgets.CodeView
	draftText             string
	fileGuard             int
	split                 *ui.Signal[float32]
	restoreProxy, seenURL string
	stream                *inspect.MessageStream
	cookiesView           *inspect.CookieList
	seenCount             int
	seenFirst, seenLast   string
}

func draftLanguage(kind string) string {
	switch kind {
	case "json":
		return "json"
	case "xml":
		return "xml"
	default:
		return "plaintext"
	}
}

func newSocketPane(e *Editor, tab *logic.WorkspaceTab) *socketPane {
	state := tab.WebSocket
	p := &socketPane{editor: e, key: tab.Key, tab: tab, state: state, split: ui.NewSignal(defaultEditorSplit), seenCount: -1}
	p.doc, p.tabKey = e.Data.Workspace, tab.Key
	p.initQuery(&state.URL, &state.Params)
	p.seenURL = state.URL
	p.draft = widgets.NewCodeView(draftLanguage(state.DraftType), false)
	p.draft.State().OnInput = e.Dispatcher.EditorInput
	p.draft.SetText(state.DraftText)
	p.draftText = state.DraftText
	p.draft.OnChange = func(text string) { p.draftText, state.DraftText = text, text; p.commit() }
	p.stream = inspect.NewMessageStream(e.Host.Inspect)
	p.stream.OnClear = func() { e.Data.Workspace.ClearWebSocketMessages(tab.Key) }
	p.cookiesView = inspect.NewCookieList(e.Host.Inspect)
	return p
}

func (p *socketPane) syncState() {
	state := p.state
	p.syncQuery(&state.URL, &state.Params)
	if state.URL != p.seenURL {
		p.seenURL = state.URL
		p.editor.Data.Workspace.UpdateRequestTabTitle(p.key, state.URL)
	}
	p.syncCookies(&state.Headers)
	if state.DraftText != p.draftText {
		p.draftText = state.DraftText
		p.draft.SetText(state.DraftText)
	}
	p.draft.SetLanguage(draftLanguage(state.DraftType))
}

func (p *socketPane) syncMessages() {
	state := p.state
	first, last := "", ""
	if len(state.Messages) > 0 {
		first, last = state.Messages[0].ID, state.Messages[len(state.Messages)-1].ID
	}
	if len(state.Messages) != p.seenCount || first != p.seenFirst || last != p.seenLast {
		p.seenLast = last
		p.seenCount, p.seenFirst = len(state.Messages), first
		p.stream.SetMessages(state.Messages)
	}
}

func (p *socketPane) canSend() bool {
	state := p.state
	if state.ConnectionStatus != socketStatusConnected || state.SessionID == "" {
		return false
	}
	return state.DraftType != draftTypeBinaryFile || state.DraftFile != nil
}

func (p *socketPane) send() {
	state := p.state
	if state.IsSendingMessage {
		return
	}
	if !p.canSend() {
		if state.DraftType == draftTypeBinaryFile && state.DraftFile == nil {
			p.editor.Notifier.Error(locales.WorkspaceHttpRequestFileRequired())
			return
		}
		p.editor.Notifier.Error(locales.WorkspaceWebsocketClientNotConnected())
		return
	}
	p.editor.Data.Workspace.SendWebSocketMessage(p.key, func(err error) {
		if err != nil {
			p.editor.Notifier.Error(locales.WorkspaceWebsocketClientSendFailed(err.Error()))
		}
	})
}

func (p *socketPane) toggleConnection() {
	state := p.state
	workspace := p.editor.Data.Workspace
	switch state.ConnectionStatus {
	case socketStatusConnecting:
		workspace.CancelWebSocketConnection(p.key)
		return
	case socketStatusConnected:
		workspace.DisconnectWebSocket(p.key, func(err error) {
			if err != nil {
				p.editor.Notifier.Error(err.Error())
			}
		})
		return
	}
	if problem := logic.ValidateWebSocketURL(state.URL); problem != "" {
		p.editor.Notifier.Error(problem)
		return
	}
	if name, invalid := logic.FindInvalidRequestHeaderName(state.Headers, logic.ProtocolAuto); invalid {
		state.ActiveLeftTab = socketTabHeaders
		workspace.TabChanged(p.key)
		p.editor.Notifier.Error(locales.WorkspaceHttpRequestHeaderInvalidName(name))
		return
	}
	workspace.ConnectWebSocket(p.key, func(err error) {
		if err != nil {
			p.editor.Notifier.Error(locales.WorkspaceWebsocketClientConnectFailed(err.Error()))
		}
	})
}

func (p *socketPane) declareShortcuts() {
	workspace := p.editor.Data.Workspace
	p.editor.Dispatcher.Handle(shortcuts.Handler{
		CommandID: shortcuts.RequestEditorSend,
		When: func() bool {
			p.activity()
			p.observe()
			return workspace.ActiveKey == p.key && p.canSend() && !p.state.IsSendingMessage
		},
		Run: p.send,
	})
}

func (p *socketPane) build(theme nui.Theme) {
	p.declareShortcuts()
	ui.Watch(p.observe, func(_, _ uint64) { p.syncState() })
	ui.Watch(func() [2]uint64 { return [2]uint64{p.activity(), p.observe()} }, func(_, _ [2]uint64) { p.syncMessages() })
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0), s.Background(func() s.Color { return theme.Get().Background })).Children(func() {
		p.connectionLine(theme)
		nui.Splitter(theme, p.split, nui.SplitterOptions{Percent: true, Min: nui.Set[float32](30), Max: nui.Set[float32](82)},
			func() { p.leftPanel(theme) },
			func() { p.rightPanel(theme) },
		).Style(s.Width(s.Fill), s.Height(s.Fill))
	})
}

func (p *socketPane) connectionLine(theme nui.Theme) {
	state := p.state
	requestLine(theme, "connection-line", func() {
		urlField{
			url: bindField(&p.requestRows, &state.URL), label: locales.WorkspaceWebsocketClientUrlPlaceholder,
			mitm: func() bool { p.observe(); return state.Settings.ProxyMode == logic.ProxyModeMITM },
			toggleMITM: func() {
				state.Settings.ProxyMode = logic.ToggleMITMProxyMode(state.Settings.ProxyMode, &p.restoreProxy)
				p.commit()
			},
		}.build(theme)
		primaryAction(theme, func() lineAction {
			p.activity()
			label, tooltip, icon, color := locales.WorkspaceWebsocketClientConnect(), locales.WorkspaceWebsocketClientConnect(), lucide.Link(), nui.Primary
			switch state.ConnectionStatus {
			case socketStatusConnecting:
				label, tooltip, icon, color = locales.CommonStop(), locales.WorkspaceWebsocketClientStopConnecting(), lucide.Square(), nui.Error
			case socketStatusConnected:
				label, tooltip, icon, color = locales.WorkspaceWebsocketClientDisconnect(), locales.WorkspaceWebsocketClientDisconnect(), lucide.CircleStop(), nui.Error
			}
			return lineAction{label, tooltip, icon, color, nil, p.toggleConnection}
		})
	})
}

func (p *socketPane) leftPanel(theme nui.Theme) {
	state := p.state
	selected := p.activePane(&state.ActiveLeftTab)
	items := func() []nui.TabItem {
		p.observe()
		return []nui.TabItem{
			{ID: socketTabMessage, Label: locales.WorkspaceWebsocketClientMessage()},
			{ID: socketTabHeaders, Label: locales.DetailRequestHeaders() + "(" + strconv.Itoa(enabledRowCount(state.Headers)) + ")"},
			{ID: socketTabQuery, Label: locales.DetailQuery() + "(" + strconv.Itoa(logic.CountRequestQueryRows(state.Params)) + ")"},
			{ID: socketTabCookies, Label: locales.DetailCookies() + "(" + strconv.Itoa(logic.CountRequestCookieRows(state.Headers)) + ")"},
			{ID: socketTabSettings, Label: locales.WorkspaceWebsocketClientSettings()},
		}
	}
	ui.Column().Key("left-panel").Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0)).Children(func() {
		widgets.TabStrip(theme, selected, items, widgets.TabStripOptions{Label: locales.WorkspaceWebsocketClientMessage, PaddingX: 10})
		ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
			ui.DynamicOn(selected.Get, func(tab string) {
				switch tab {
				case socketTabHeaders:
					p.editor.headersPane(theme, &p.requestRows, &state.Headers, func() logic.RequestProtocol { return logic.ProtocolAuto })
				case socketTabQuery:
					p.editor.queryPane(theme, &p.requestRows, &state.Params)
				case socketTabCookies:
					p.editor.cookiesPane(theme, &p.requestRows, &state.Headers)
				case socketTabSettings:
					p.settingsPane(theme)
				default:
					p.messagePane(theme)
				}
			})
		})
	})
}

func (p *socketPane) messagePane(theme nui.Theme) {
	state := p.state
	options := func() []nui.Option[string] {
		return []nui.Option[string]{
			{Value: "text", Label: locales.WorkspaceWebsocketClientDraftTypeText()},
			{Value: "json", Label: locales.WorkspaceWebsocketClientDraftTypeJson()},
			{Value: "xml", Label: locales.WorkspaceWebsocketClientDraftTypeXml()},
			{Value: draftTypeBinaryFile, Label: locales.WorkspaceWebsocketClientDraftTypeBinaryFile()},
		}
	}
	kind := bindField(&p.requestRows, &state.DraftType)
	binary := func() bool { return kind.Get() == draftTypeBinaryFile }
	widgets.PaneToolbar(func() {
		paneSelect(theme, locales.WorkspaceWebsocketClientDraftType, kind, options)
	}, func() { ui.Show(func() bool { return !binary() }, func() { widgets.WordWrapButton(theme, p.draft) }) })
	widgets.PaneContent(func() {
		ui.Box().Key("draft-content").Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0)).Children(func() {
			ui.Show(binary, func() { p.editor.fileControl(theme, &p.requestRows, p.key+":draft", &state.DraftFile, &p.fileGuard) }, func() {
				p.draft.Build(theme, p.editor.Data.Settings.CodeFont)
			})
			ui.Box().Key("send-position").Style(s.Position(s.Absolute), s.Right(20), s.Bottom(12)).Children(func() {
				button := nui.Button(theme, "", func() nui.ButtonOptions {
					p.observe()
					p.activity()
					return nui.ButtonOptions{Size: nui.XL, Square: true, Leading: lucide.Send(), AccessibleLabel: locales.WorkspaceWebsocketClientSendMessage(),
						Disabled: !p.canSend() || state.IsSendingMessage, Loading: state.IsSendingMessage,
						Decoration: nui.Decoration{Slots: nui.Slots{nui.Root: s.Radius(100)}}}
				}).OnClick(p.send)
				nui.Tooltip(theme, button, locales.WorkspaceWebsocketClientSendMessage, func() nui.TooltipOptions { return nui.TooltipOptions{Kbds: p.editor.kbds(shortcuts.RequestEditorSend)} })
			})
		})
	})
}

func (p *socketPane) settingsPane(theme nui.Theme) {
	settings := &p.state.Settings
	settingsContent(theme, locales.WorkspaceWebsocketClientSettings, func() {
		p.proxySettings(theme, &settings.ProxyMode, &settings.CustomProxy)
		p.tlsSettings(theme, &settings.SkipVerifyTLS, &settings.TLSClientHelloID)
		p.timeoutField(theme, &settings.TimeoutMs)
	})
}

func (p *socketPane) statusLabel() string {
	switch p.state.ConnectionStatus {
	case socketStatusConnected:
		return locales.WorkspaceWebsocketClientConnectionStatusConnected()
	case socketStatusConnecting:
		return locales.WorkspaceWebsocketClientConnectionStatusConnecting()
	case socketStatusError:
		return locales.WorkspaceWebsocketClientConnectionStatusError()
	case socketStatusCancelled:
		return locales.WorkspaceWebsocketClientConnectionStatusCancelled()
	case socketStatusClosed:
		return locales.WorkspaceWebsocketClientConnectionStatusClosed()
	default:
		return locales.WorkspaceWebsocketClientConnectionStatusIdle()
	}
}

func (p *socketPane) statusColor() nui.Color {
	switch p.state.ConnectionStatus {
	case socketStatusConnected:
		return nui.Success
	case socketStatusConnecting:
		return nui.Warning
	case socketStatusError:
		return nui.Error
	default:
		return nui.Neutral
	}
}

func (p *socketPane) rightPanel(theme nui.Theme) {
	state := p.state
	type result struct {
		status           logic.WebSocketConnectionStatus
		session, problem string
		hasResult        bool
		response         *logic.EditableRow
		count            int
	}
	current := func() result {
		p.activity()
		p.observe()
		r := result{status: state.ConnectionStatus, session: state.SessionID, problem: state.ResponseError, count: len(state.ResponseHeaders)}
		if r.count > 0 {
			r.response = &state.ResponseHeaders[0]
		}
		r.hasResult = r.status != socketStatusIdle || r.count > 0 || len(state.Messages) > 0 || r.problem != ""
		return r
	}
	ui.Column().Key("right-panel").Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0)).Children(func() {
		ui.DynamicOn(current, func(model result) {
			fields := logic.EditableRowsToHeaderFields(state.ResponseHeaders)
			hasCookies := logic.HasCookieHeader(fields, "set-cookie")
			hasResult := model.hasResult
			failed := model.status == socketStatusError
			ui.Dynamic(func() {
				switch {
				case state.ConnectionStatus == socketStatusConnecting:
					ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(8)).Children(func() {
						widgets.Spinner(theme)
						ui.Text(locales.WorkspaceWebsocketClientConnectionStatusConnecting).Style(apptheme.FontSize(14), s.TextColor(func() s.Color { return theme.Get().Muted }))
					})
					return
				case !hasResult:
					emptyPane(theme, lucide.Link2Off(), locales.WorkspaceHttpRequestRequestNotStarted(), "")
					return
				case state.ConnectionStatus == socketStatusCancelled:
					emptyPane(theme, lucide.CircleStop(), locales.WorkspaceWebsocketClientConnectionCancelledTitle(), locales.WorkspaceWebsocketClientConnectionCancelledDescription())
					return
				}
				selected := widgets.EditValue(func() string {
					p.observe()
					p.activity()
					visible := state.ActiveRightTab
					switch {
					case failed:
						return socketTabResponseError
					case visible == socketTabResponseError, visible == socketTabResponseCookies && !hasCookies:
						return socketTabResponseHeaders
					}
					return visible
				}, func(id string) { state.ActiveRightTab = id; p.doc.TabChanged(p.key) })
				p.rightTabs(theme, selected, failed, hasCookies, fields)
				ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
					ui.Dynamic(func() {
						switch selected.Get() {
						case socketTabResponseError:
							details := state.ResponseError
							if details == "" {
								details = locales.WorkspaceWebsocketClientConnectionStatusError()
							}
							errorCard(theme, p.editor, locales.WorkspaceWebsocketClientResponseErrorTitle(), locales.WorkspaceWebsocketClientResponseErrorDescription(), locales.WorkspaceWebsocketClientResponseErrorSummary(), details, locales.WorkspaceWebsocketClientCopyResponseErrorSummary(), locales.WorkspaceWebsocketClientResponseErrorSummaryCopied())
						case socketTabResponseCookies:
							p.cookiesView.Build(theme, fields)
						case socketTabResponse:
							p.stream.Build(theme, nil)
						default:
							fieldsPane(theme, p.editor, locales.WorkspaceHttpRequestResponseHeaderList(), fields, "", locales.DetailCopyResponseHeadersJson(), locales.DetailCopyResponseHeadersText(), locales.DetailResponseHeadersCopiedJson(), locales.DetailResponseHeadersCopiedText())
						}
					})
				})
			})
		})
	})
}

func (p *socketPane) rightTabs(theme nui.Theme, selected *ui.Signal[string], failed, hasCookies bool, fields []logic.HeaderField) {
	state := p.state
	var items []nui.TabItem
	if failed {
		items = []nui.TabItem{{ID: socketTabResponseError, Label: locales.CommonError()}}
	} else {
		items = []nui.TabItem{{ID: socketTabResponseHeaders, Label: locales.DetailResponseHeaders() + "(" + strconv.Itoa(len(state.ResponseHeaders)) + ")"}}
		if hasCookies {
			items = append(items, nui.TabItem{ID: socketTabResponseCookies, Label: locales.DetailCookies() + "(" + strconv.Itoa(len(logic.ParseResponseCookies(fields))) + ")"})
		}
		items = append(items, nui.TabItem{ID: socketTabResponse, Label: locales.WorkspaceWebsocketClientResponse()})
	}
	widgets.TabStrip(theme, selected, items, widgets.TabStripOptions{
		Label: locales.WorkspaceWebsocketClientResponse, PaddingX: 10, Trailing: func() {
			nui.Badge(theme, func() string { p.activity(); return strconv.Itoa(len(state.Messages)) }, nui.BadgeOptions{Color: nui.Neutral, Variant: nui.Soft})
			nui.Badge(theme, p.statusLabel, nui.BadgeOptions{Color: p.statusColor(), Variant: nui.Soft})
		},
	})
}
