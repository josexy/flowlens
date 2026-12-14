package editor

import (
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/inspect"
	"github.com/josexy/flowlens/internal/desktop/logic"
	apptheme "github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	"github.com/josexy/flowlens/locales"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

// responseView is the response half of an HTTP tab.
type responseView struct {
	editor   *Editor
	key      string
	state    *logic.HTTPEditorState
	body     *inspect.BodyViewer
	cookies  *inspect.CookieList
	console  *consoleView
	seen     *logic.HTTPResponseView
	identity uint64
}

func newResponseView(e *Editor, key string, state *logic.HTTPEditorState) *responseView {
	r := &responseView{
		editor: e, key: key, state: state, body: inspect.NewBodyViewer(e.Host.Inspect, true),
		cookies: inspect.NewCookieList(e.Host.Inspect), console: newConsoleView(e, key, state),
	}
	r.body.SuspendPreview = func() *inspect.PreviewCache {
		if e.Data.Workspace.ActiveKey != key && state.Response == r.seen {
			return &e.previews
		}
		return nil
	}
	return r
}

func formatElapsed(micros int64) string {
	if micros <= 0 {
		return ""
	}
	return time.Duration(micros * int64(time.Microsecond)).Round(time.Millisecond).String()
}

func statusColor(code int) nui.Color {
	switch {
	case code >= 500 || code >= 400:
		return nui.Error
	case code >= 300:
		return nui.Warning
	case code >= 200:
		return nui.Success
	default:
		return nui.Neutral
	}
}

func (r *responseView) syncResponse() {
	if r.state.Response != r.seen {
		r.body.Reset()
		r.cookies = inspect.NewCookieList(r.editor.Host.Inspect)
		r.seen = r.state.Response
		r.identity++
	}
}

func (r *responseView) observe() {
	workspace := r.editor.Data.Workspace
	workspace.ObserveTab(r.key)
	workspace.ObserveDraft(r.key)
}

func (r *responseView) build(theme nui.Theme) {
	state := r.state
	// The response pointer owns the derived viewers. Keeping this independent
	// of the content revision allows an SSE append to retain its editor.
	response := ui.NewMemo(func() *logic.HTTPResponseView { r.observe(); return state.Response })
	ui.Watch(response.Get, func(_, _ *logic.HTTPResponseView) { r.syncResponse() })
	fields := ui.NewMemoFunc(func() []logic.HeaderField { return logic.ResponseSetCookieFields(response.Get()) }, nil)
	hasCookies := ui.NewMemo(func() bool { return logic.HasCookieHeader(fields.Get(), "set-cookie") })
	selected := widgets.EditValue(func() string {
		r.observe()
		return logic.VisibleResponseTab(state, hasCookies.Get())
	}, func(id string) { state.ActiveResponseTab = id; r.editor.Data.Workspace.TabChanged(r.key) })
	type panelState struct{ sending, empty, cancelled bool }
	ui.Column().Key("response-panel").Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0)).Children(func() {
		ui.DynamicOn(func() panelState {
			r.observe()
			cancelled := state.Response != nil && state.Response.Kind == logic.ResponseKindCancelled
			console := selected.Get() == logic.ResponseTabConsole
			return panelState{state.IsSending && !console, !logic.HasResponse(state) && !logic.HasRequestConsole(state) && !cancelled, cancelled && !console}
		}, func(model panelState) {
			switch {
			case model.sending:
				ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(8)).Children(func() {
					widgets.Spinner(theme)
					ui.Text(locales.WorkspaceHttpRequestResponseSendingTitle).Style(apptheme.FontSize(14), s.TextColor(func() s.Color { return theme.Get().Muted }))
				})
			case model.empty:
				ui.Dynamic(func() { emptyPane(theme, lucide.Send(), locales.WorkspaceHttpRequestRequestNotStarted(), "") })
			case model.cancelled:
				ui.Dynamic(func() {
					emptyPane(theme, lucide.CircleStop(), locales.WorkspaceHttpRequestRequestCancelledTitle(), locales.WorkspaceHttpRequestRequestCancelledDescription())
				})
			default:
				type metadata struct {
					response        *logic.HTTPResponseView
					trailers        int
					stream, problem string
				}
				header := ui.NewMemo(func() metadata {
					r.observe()
					result := metadata{response: state.Response}
					if res := state.Response; res != nil {
						result.trailers = len(res.Trailers)
						result.stream = string(res.StreamState)
						result.problem = res.ErrorMessage
					}
					return result
				})
				widgets.TabStrip(theme, selected, func() []nui.TabItem { header.Get(); return r.tabItems(hasCookies.Get()) }, widgets.TabStripOptions{
					Label: locales.DetailResponseBody, PaddingX: 10, Trailing: func() { ui.Dynamic(func() { header.Get(); r.chips(theme) }) },
				})
				ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
					ui.Dynamic(func() {
						tab := selected.Get()
						if tab == logic.ResponseTabConsole {
							r.console.build(theme)
							return
						}
						if response.Get() == nil {
							return
						}
						if tab == logic.ResponseTabTrailers || tab == logic.ResponseTabError {
							header.Get()
						}
						r.content(theme, tab, fields.Get())
					})
				})
			}
		})
	})
}

func emptyPane(theme nui.Theme, icon *ui.SVG, title, description string) {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
		widgets.EmptyState(theme, func() nui.EmptyOptions { return nui.EmptyOptions{Icon: icon, Title: title, Description: description} })
	})
}

func (r *responseView) tabItems(hasCookies bool) []nui.TabItem {
	state := r.state
	consoleItem := nui.TabItem{ID: logic.ResponseTabConsole, Label: locales.WorkspaceHttpRequestConsole()}
	errorItem := nui.TabItem{ID: logic.ResponseTabError, Label: locales.CommonError()}
	if logic.HasErrorResponse(state) {
		return []nui.TabItem{errorItem, consoleItem}
	}
	if !logic.HasResponse(state) {
		return []nui.TabItem{consoleItem}
	}
	var items []nui.TabItem
	if logic.HasResponseErrorDetails(state) {
		items = append(items, errorItem)
	}
	items = append(items, nui.TabItem{ID: logic.ResponseTabHeaders, Label: locales.DetailResponseHeaders() + "(" + strconv.Itoa(len(state.Response.Headers)) + ")"})
	if hasCookies {
		items = append(items, nui.TabItem{ID: logic.ResponseTabCookies, Label: locales.DetailCookies() + "(" + strconv.Itoa(len(logic.ParseResponseCookies(logic.ResponseSetCookieFields(r.state.Response)))) + ")"})
	}
	if count := logic.ResponseTrailerCount(state.Response); count > 0 {
		items = append(items, nui.TabItem{ID: logic.ResponseTabTrailers, Label: locales.DetailResponseTrailers() + "(" + strconv.Itoa(len(state.Response.Trailers)) + ")"})
	}
	return append(items, nui.TabItem{ID: logic.ResponseTabBody, Label: locales.DetailResponseBody()}, consoleItem)
}

func (r *responseView) chips(theme nui.Theme) {
	state := r.state
	if !logic.HasResponse(state) || logic.HasErrorResponse(state) {
		return
	}
	response := state.Response
	ui.Row().Key("chips").Style(s.NoShrink(true), s.Gap(4), s.Align(s.Center)).Children(func() {
		status := "-"
		if response.StatusCode != 0 {
			status = strconv.Itoa(response.StatusCode)
		}
		badge := nui.Badge(theme, status, nui.BadgeOptions{Color: statusColor(response.StatusCode), Variant: nui.Soft})
		if text := strings.TrimSpace(response.StatusText); text != "" {
			nui.Tooltip(theme, badge, text, nui.TooltipOptions{})
		}
		protocol := response.Protocol
		if protocol == "" {
			protocol = "-"
		}
		nui.Badge(theme, protocol, nui.BadgeOptions{Color: nui.Neutral, Variant: nui.Soft})
		if elapsed := formatElapsed(response.ElapsedMicros); elapsed != "" {
			nui.Badge(theme, elapsed, nui.BadgeOptions{Color: nui.Neutral, Variant: nui.Soft})
		}
		switch response.StreamState {
		case logic.StreamStateStreaming:
			nui.Badge(theme, locales.WorkspaceHttpRequestStreaming(), nui.BadgeOptions{Color: nui.Info, Variant: nui.Soft})
		case logic.StreamStateStopped:
			nui.Badge(theme, locales.WorkspaceHttpRequestStreamStopped(), nui.BadgeOptions{Color: nui.Neutral, Variant: nui.Soft})
		case logic.StreamStateCompleted:
			nui.Badge(theme, locales.WorkspaceHttpRequestStreamCompleted(), nui.BadgeOptions{Color: nui.Success, Variant: nui.Soft})
		case logic.StreamStateError:
			nui.Badge(theme, locales.WorkspaceHttpRequestStreamError(), nui.BadgeOptions{Color: nui.Error, Variant: nui.Soft})
		}
	})
}

func (r *responseView) content(theme nui.Theme, visible string, fields []logic.HeaderField) {
	state := r.state
	switch visible {
	case logic.ResponseTabError:
		r.errorPane(theme)
	case logic.ResponseTabCookies:
		r.cookies.Build(theme, fields)
	case logic.ResponseTabTrailers:
		trailers := logic.EditableRowsToHeaderFields(state.Response.Trailers)
		warning := ""
		if state.Response.TrailersTruncated {
			warning = locales.DetailTrailerFieldsTruncated()
		}
		r.fieldsPane(theme, locales.DetailResponseTrailerList(), trailers, warning, locales.DetailCopyResponseTrailersJson(), locales.DetailCopyResponseTrailersText(), locales.DetailResponseTrailersCopiedJson(), locales.DetailResponseTrailersCopiedText())
	case logic.ResponseTabBody:
		response, identity := state.Response, r.identity
		contentType, _ := logic.FirstHeaderValue(fields, "content-type")
		r.body.Build(theme, func() inspect.BodyContent {
			r.observe()
			return inspect.BodyContent{Identity: identity, Body: response.Body, Binary: response.BodyBinary, SourcePath: state.URL, ContentType: contentType}
		})
	default:
		r.fieldsPane(theme, locales.WorkspaceHttpRequestResponseHeaderList(), fields, "", locales.DetailCopyResponseHeadersJson(), locales.DetailCopyResponseHeadersText(), locales.DetailResponseHeadersCopiedJson(), locales.DetailResponseHeadersCopiedText())
	}
}

func (r *responseView) fieldsPane(theme nui.Theme, title string, fields []logic.HeaderField, warning, copyJSON, copyText, copiedJSON, copiedText string) {
	fieldsPane(theme, r.editor, title, fields, warning, copyJSON, copyText, copiedJSON, copiedText)
}

func fieldsPane(theme nui.Theme, e *Editor, title string, fields []logic.HeaderField, warning, copyJSON, copyText, copiedJSON, copiedText string) {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0)).Children(func() {
		widgets.PaneTitle(theme, title, func() {
			iconAction(theme, "copy-json", lucide.Code(), func() string { return copyJSON }, nil, func() {
				e.copy(logic.FormatHeaderFieldsAsJSON(fields), copiedJSON)
			})
			iconAction(theme, "copy-text", lucide.Copy(), func() string { return copyText }, nil, func() {
				e.copy(logic.FormatHeaderFieldsAsText(fields), copiedText)
			})
		})
		widgets.PaneContent(func() {
			if len(fields) == 0 {
				emptyPane(theme, lucide.Rows3(), locales.DetailNoHeaders(), "")
				return
			}
			rows := make([]widgets.KeyValue, len(fields))
			for index, field := range fields {
				rows[index] = widgets.KeyValue{Key: field.Name, Value: field.Value}
			}
			widgets.FieldGrid(theme, func() []widgets.KeyValue { return rows }, widgets.FieldGridOptions{Label: title})
		})
		widgets.PaneWarning(theme, func() string { return warning })
	})
}

func errorResponseTitle(state *logic.HTTPEditorState) string {
	switch {
	case state.Response != nil && state.Response.Kind == logic.ResponseKindPlugin:
		return locales.WorkspaceHttpRequestPluginTerminalTitle()
	case state.Response != nil && state.Response.Outcome == logic.PluginOutcomeCompletedWithError:
		return locales.WorkspaceHttpRequestPluginOutcomeCompletedWithPluginError()
	default:
		return locales.WorkspaceHttpRequestResponseErrorTitle()
	}
}

func (r *responseView) errorPane(theme nui.Theme) {
	details := ""
	if r.state.Response != nil {
		details = r.state.Response.ErrorMessage
	}
	requestErrorCard(theme, r.editor, errorResponseTitle(r.state), details)
}

func requestErrorCard(theme nui.Theme, e *Editor, title, details string) {
	errorCard(theme, e, title, "", locales.WorkspaceHttpRequestResponseErrorDetails(), details, locales.WorkspaceHttpRequestCopyResponseErrorDetails(), locales.WorkspaceHttpRequestResponseErrorDetailsCopied())
}

func errorCard(theme nui.Theme, e *Editor, title, description, heading, details, copyLabel, copied string) {
	widgets.PaneToolbar(func() {
		ui.Icon(lucide.CircleAlert()).Style(s.Width(18), s.Height(18), s.NoShrink(true), s.TextColor(func() s.Color { return theme.Get().Error }))
		ui.Text(title).Style(s.Shrink(1), s.MinWidth(0), s.SingleLine(true), apptheme.FontSize(14), s.FontWeight(s.Bold), s.TextColor(func() s.Color { return theme.Get().Highlighted }))
	}, func() {
		iconAction(theme, "copy-error", lucide.Copy(), func() string { return copyLabel }, nil, func() { e.copy(details, copied) })
	})
	widgets.PaneContent(func() {
		ui.ScrollView().Key("error").Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0)).Children(func() {
			nui.Card(theme, nui.CardOptions{
				Decoration: nui.Decoration{Slots: nui.Slots{nui.Root: s.Radius(0), nui.Body: s.Of(s.Padding(10), s.Gap(6))}},
			}, func() {
				if description != "" {
					ui.Text(description).Style(apptheme.FontSize(12), s.TextColor(func() s.Color { return theme.Get().Muted }))
				}
				ui.Text(heading).Style(apptheme.FontSize(12), s.TextColor(func() s.Color { return theme.Get().Muted }))
				ui.Text(details).Style(apptheme.FontSize(14), s.Font(func() string { return theme.Get().MonoFont }), s.TextColor(func() s.Color { return theme.Get().Text }), s.Width(s.Fill)).Selectable()
			}).Style(s.Width(s.Fill))
		})
	})
}
