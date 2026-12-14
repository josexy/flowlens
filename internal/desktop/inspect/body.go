package inspect

import (
	"context"
	"fmt"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/logic"
	"github.com/josexy/flowlens/internal/desktop/runtime"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	"github.com/josexy/flowlens/internal/pkg/grpcwire"
	proxyservice "github.com/josexy/flowlens/internal/services/proxy_service"
	"github.com/josexy/flowlens/locales"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

// Form bodies and SSE chunks at or above this byte count parse off the UI thread.
const asyncParseThreshold = 256 * 1024

// BodyContent is the body a viewer shows.
type BodyContent struct {
	Identity uint64
	// Body holds the body's raw bytes.
	Body string
	// Binary marks a body that cannot be shown as text.
	Binary      bool
	ContentType string
	SourcePath  string
	// Unavailable tells that the stored payload is missing.
	Unavailable bool
}

// BodyViewer shows one body in its applicable modes.
type BodyViewer struct {
	// SuspendPreview returns a cache only when switching away from an HTTP
	// tab that still owns this response.
	SuspendPreview func() *PreviewCache

	deps      Dependencies
	enableSSE bool

	content  BodyContent
	shown    bool
	tabs     []logic.BodyTab
	active   logic.BodyTab
	category logic.BodyCategory

	formatted                *widgets.CodeView
	raw                      *widgets.CodeView
	bodyText                 string
	rawReady, formattedReady bool

	hex       *HexView
	sse       *SSEView
	form      *formView
	image     imagePreview
	exporting *ui.Signal[bool]
	choice    *ui.Signal[string]
}

// NewBodyViewer returns an empty viewer.
func NewBodyViewer(deps Dependencies, enableSSE bool) *BodyViewer {
	return &BodyViewer{
		deps: deps, enableSSE: enableSSE, active: logic.BodyTabRaw, exporting: ui.NewSignal(false), choice: ui.NewSignal(""),
		formatted: widgets.NewCodeView("plaintext", true), raw: widgets.NewCodeView("plaintext", true),
		hex: NewHexView(deps), sse: NewSSEView(deps), form: newFormView(deps),
	}
}

func (b *BodyViewer) release() {
	if jobs := b.deps.Runtime.Jobs; jobs != nil {
		jobs.Cancel(b.image.jobKey())
		jobs.Cancel(b.hex.copyJob())
		jobs.Cancel(fmt.Sprintf("inspect:sse:%p", b.sse))
	}
	b.form.cancel()
}

// Reset releases the previous body's viewers and jobs even while hidden.
// Viewing preferences and a save already in progress belong to this viewer.
func (b *BodyViewer) Reset() {
	b.release()
	b.image.detach()
	next := NewBodyViewer(b.deps, b.enableSSE)
	next.SuspendPreview = b.SuspendPreview
	next.copyPreferences(b)
	next.exporting = b.exporting
	*b = *next
}

func (b *BodyViewer) copyPreferences(previous *BodyViewer) {
	b.active, b.tabs = previous.active, previous.tabs
	b.raw.SetWordWrap(previous.raw.WordWrap())
	b.formatted.SetWordWrap(previous.formatted.WordWrap())
	b.sse.columnsLayout = previous.sse.columnsLayout
}

// Active returns the viewing mode on show.
func (b *BodyViewer) Active() logic.BodyTab { return b.active }

func (b *BodyViewer) set(content BodyContent) {
	changed := !b.shown || content.Identity != b.content.Identity || content.Body != b.bodyText ||
		content.Binary != b.content.Binary || content.ContentType != b.content.ContentType
	streamingText := b.enableSSE && !content.Binary && logic.IsEventStream(content.ContentType)
	previousBody := b.bodyText
	appended := b.shown && content.Identity == b.content.Identity && content.Binary == b.content.Binary &&
		content.ContentType == b.content.ContentType && strings.HasPrefix(content.Body, previousBody)
	grew := streamingText && appended
	tabs := logic.BodyTabs(content.ContentType, content.Binary, content.Body, b.enableSSE)
	b.active = logic.NextBodyTab(b.active, tabs, b.tabs)
	b.tabs = tabs
	b.content, b.shown = content, true
	b.category = logic.ClassifyBody(content.ContentType, content.Binary)
	if !changed {
		b.prepareText()
		return
	}
	b.bodyText = content.Body
	if !appended {
		// A hidden Hex, SSE, form, or image tab must not keep the previous
		// body's payload or accept its queued result after replacement.
		b.release()
		if b.hex.source != nil {
			b.hex.clearChoice()
			b.hex.first, b.hex.source, b.hex.body = 0, nil, ""
		}
		b.sse.reset()
		b.sse.identity, b.sse.body, b.sse.binary = 0, "", false
		b.form.reset()
		b.image.reset()
	}
	if b.formattedReady {
		if b.active != logic.BodyTabFormatted {
			b.formatted.SetText("")
		}
		b.formattedReady = false
	}
	if b.rawReady {
		if grew {
			appendStreamText(b.raw, previousBody, content.Body)
		} else {
			if b.active != logic.BodyTabRaw {
				b.raw.SetText("")
			}
			b.rawReady = false
		}
	}
	b.prepareText()
}

func appendStreamText(view *widgets.CodeView, previous, current string) {
	chunk := current[len(previous):]
	// The editor normalized a preceding CR to LF already.
	if strings.HasSuffix(previous, "\r") && strings.HasPrefix(chunk, "\n") {
		chunk = chunk[1:]
	}
	view.AppendText(chunk)
}

// prepareText materializes only the requested mode, and never formats a
// body whose Formatted tab is unavailable (notably large JSON responses).
func (b *BodyViewer) prepareText() {
	switch {
	case b.active == logic.BodyTabRaw && !b.rawReady && slices.Contains(b.tabs, logic.BodyTabRaw):
		b.raw.SetText(b.content.Body)
		b.rawReady = true
	case b.active == logic.BodyTabFormatted && !b.formattedReady && slices.Contains(b.tabs, logic.BodyTabFormatted):
		b.formatted.SetLanguage(logic.EditorLanguage(b.category))
		b.formatted.SetText(logic.FormatBody(b.content.Body, b.category))
		b.formattedReady = true
	}
}

func tabLabel(tab logic.BodyTab) string {
	switch tab {
	case logic.BodyTabFormatted:
		return locales.DetailFormatted()
	case logic.BodyTabForm:
		return locales.DetailForm()
	case logic.BodyTabMultipart:
		return locales.DetailMultipart()
	case logic.BodyTabImage:
		return locales.DetailPreview()
	case logic.BodyTabSSE:
		return locales.DetailSseTab()
	case logic.BodyTabHex:
		return locales.DetailHex()
	default:
		return locales.DetailBodyRaw()
	}
}

func paneContent(entry *logic.TrafficEntry, body *proxyservice.TrafficBodyView, response bool) BodyContent {
	content := BodyContent{Identity: entry.ID, SourcePath: entry.Path}
	if body == nil {
		return content
	}
	message := entry.Request
	if response {
		message = entry.Response
		content.Body, content.Binary, content.Unavailable = body.ResponseBody, body.ResponseBodyBinary, body.ResponseBodyUnavailable
	} else {
		content.Body, content.Binary, content.Unavailable = body.RequestBody, body.RequestBodyBinary, body.RequestBodyUnavailable
	}
	if message != nil {
		content.ContentType, _ = logic.FirstHeaderValue(message.HeaderFields, "Content-Type")
	}
	return content
}

func (p *Panel) bodyPane(theme nui.Theme, read func() *logic.TrafficEntry, response bool) {
	side := 0
	if response {
		side = 1
	}
	ui.DynamicOn(func() bool { return p.canInspectRPC(read(), side) }, func(native bool) {
		if !native {
			p.storedBodyPane(theme, read, response)
			return
		}
		tab := p.rpcTab[side]
		hex := func() bool { return tab.Get() == string(logic.BodyTabHex) }
		ui.Watch(tab.Get, func(next, previous string) {
			if previous == "" || next == previous {
				return
			}
			if e := p.data.SelectedEntry(); e != nil {
				p.syncBodyDemand(e)
			}
		})
		viewer := p.requestBody
		if response {
			viewer = p.responseBody
		}
		// Keep the mode strip mounted when the reader changes or Hex
		// requests the complete body. Only the visible side owns a cursor.
		pane := ui.NewSignal[*rpcList](nil)
		ui.Watch(func() *Conversation {
			if hex() {
				return nil
			}
			return p.rpc.Get()
		}, func(c, _ *Conversation) {
			if c == nil {
				pane.Set(nil)
				return
			}
			v := c.mount(grpcwire.Direction(side))
			v.watchPreview()
			pane.Set(v)
		})
		content := ui.NewSignal(BodyContent{})
		ui.Watch(func() BodyContent {
			if !hex() || !p.bodyReady() {
				return BodyContent{}
			}
			entry := read()
			v := paneContent(entry, p.loadedBody(entry), response)
			// Native framing is binary even when the payload happens to be UTF-8.
			v.Binary = true
			return v
		}, func(v, _ BodyContent) {
			if v.Body != "" && !v.Unavailable {
				viewer.set(v)
			} else if viewer.shown {
				viewer.Reset()
			}
			content.Set(v)
		})
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0)).Children(func() {
			widgets.PaneToolbar(func() {
				tabs := widgets.PillTabs(theme, tab, func() []nui.TabItem {
					return []nui.TabItem{{ID: rpcMessages, Label: "gRPC"}, {ID: string(logic.BodyTabHex), Label: locales.DetailHex()}}
				}, locales.DetailBodyViews)
				nui.Tooltip(theme, tabs, func() string {
					if v := pane.Get(); v != nil && v.page.Get() != nil {
						return v.info()
					}
					return ""
				}, nui.TooltipOptions{})
				ui.DynamicOn(pane.Get, func(v *rpcList) {
					if v != nil {
						v.unresolvedPath(theme)
					}
				})
			}, func() {
				ui.DynamicOn(pane.Get, func(v *rpcList) {
					if v != nil {
						v.actions(theme)
					}
				})
				ui.Show(func() bool { v := content.Get(); return !v.Unavailable && v.Body != "" }, func() {
					ui.Dynamic(func() { viewer.actions(theme) })
				})
			})
			ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
				ui.Show(hex, func() {
					widgets.PaneContent(func() { p.rpcHex(theme, viewer, content.Get) })
				}, func() {
					ui.DynamicOn(pane.Get, func(v *rpcList) {
						if v != nil {
							v.build(theme)
						} else {
							p.bodyLoading(theme)
						}
					})
				})
			})
		})
	})
}

func (p *Panel) rpcHex(theme nui.Theme, viewer *BodyViewer, read func() BodyContent) {
	type state struct{ ready, empty, unavailable bool }
	ui.DynamicOn(func() state {
		v := read()
		return state{p.bodyReady(), v.Body == "", v.Unavailable}
	}, func(v state) {
		switch {
		case !v.ready:
			p.bodyPlaceholder(theme)
		case v.unavailable:
			ui.Dynamic(func() { emptyState(theme, lucide.TriangleAlert(), locales.DetailBodyUnavailable()) })
		case v.empty:
			ui.Dynamic(func() { emptyState(theme, lucide.File(), locales.DetailBodyEmpty()) })
		default:
			viewer.hexPane(theme, read)
		}
	})
}

func (p *Panel) bodyReady() bool {
	state := p.payload.Get()
	return state.ready && !state.preparing
}

func (p *Panel) bodyLoading(theme nui.Theme) {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() { p.bodyWait.spinner(theme) })
}

func (p *Panel) bodyPlaceholder(theme nui.Theme) {
	ui.Show(func() bool { state := p.payload.Get(); return state.loading || state.preparing }, func() {
		p.bodyLoading(theme)
	}, func() { ui.Dynamic(func() { emptyState(theme, lucide.FileX(), locales.DetailBodyEmpty()) }) })
}

func (p *Panel) storedBodyPane(theme nui.Theme, read func() *logic.TrafficEntry, response bool) {
	ui.DynamicOn(func() *BodyViewer {
		if !p.bodyReady() {
			return nil
		}
		if response {
			return p.responseBody
		}
		return p.requestBody
	}, func(viewer *BodyViewer) {
		if viewer == nil {
			p.bodyPlaceholder(theme)
			return
		}
		viewer.Build(theme, func() BodyContent {
			p.payload.Get()
			entry := read()
			return paneContent(entry, p.loadedBody(entry), response)
		})
	})
}

// Build follows the active mode independently of incoming chunks. Append
// directly to a materialized editor, keeping its selection and scroll state.
func (b *BodyViewer) Build(theme nui.Theme, read func() BodyContent) {
	type input struct {
		body BodyContent
		tab  string
	}
	type presentation struct {
		mode                       logic.BodyTab
		empty, unavailable, binary bool
	}
	content := ui.NewMemo(read)
	mode := ui.NewSignal(presentation{})
	choices := ui.NewSignalFunc([]logic.BodyTab(nil), slices.Equal)
	ui.Watch(func() input {
		return input{content.Get(), b.choice.Get()}
	}, func(v, _ input) {
		current := v.body
		if current.Unavailable {
			current = BodyContent{Identity: current.Identity, ContentType: current.ContentType}
		}
		if v.tab != "" {
			b.active = logic.BodyTab(v.tab)
		}
		b.set(current)
		if current.Body != "" && (b.active == logic.BodyTabForm || b.active == logic.BodyTabMultipart) {
			b.form.ensure(current, b.active)
		}
		b.choice.Set(string(b.active))
		choices.Set(b.tabs)
		mode.Set(presentation{b.active, current.Body == "", v.body.Unavailable, current.Binary})
	})
	ui.Show(func() bool { return mode.Get().unavailable }, func() {
		ui.Dynamic(func() { emptyState(theme, lucide.TriangleAlert(), locales.DetailBodyUnavailable()) })
	}, func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0)).Children(func() {
			widgets.PaneToolbar(func() {
				strip := ui.ScrollView().Key("body-tabs-scroll").Style(s.Direction(s.Horizontal), s.Overflow(s.ScrollX), s.Grow(1), s.Basis(0), s.MinWidth(0)).Scrollbars(false)
				widgets.WheelScroll(strip).Children(func() {
					widgets.PillTabs(theme, b.choice, func() []nui.TabItem {
						tabs := choices.Get()
						items := make([]nui.TabItem, len(tabs))
						for i, tab := range tabs {
							items[i] = nui.TabItem{ID: string(tab), Label: tabLabel(tab)}
						}
						return items
					}, locales.DetailBodyViews)
				})
			}, func() { ui.Dynamic(func() { mode.Get(); b.actions(theme) }) })
			widgets.PaneContent(func() {
				ui.DynamicOn(mode.Get, func(state presentation) {
					if state.empty && state.mode != logic.BodyTabSSE {
						ui.Dynamic(func() { emptyState(theme, lucide.File(), locales.DetailBodyEmpty()) })
						return
					}
					switch state.mode {
					case logic.BodyTabForm, logic.BodyTabMultipart:
						ui.DynamicOn(content.Get, func(v BodyContent) { b.form.build(theme, v, state.mode) })
					case logic.BodyTabImage:
						ui.DynamicOn(content.Get, func(_ BodyContent) { b.image.build(theme, b.deps.Runtime.Jobs, b.imageSource()) })
					case logic.BodyTabSSE:
						b.sse.Build(theme, content.Get)
					case logic.BodyTabHex:
						b.hexPane(theme, content.Get)
					default:
						view := b.raw
						if state.mode == logic.BodyTabFormatted {
							view = b.formatted
						}
						view.Build(theme, b.deps.Settings.CodeFont)
					}
				})
			})
			ui.Dynamic(func() {
				state := mode.Get()
				if !state.empty && (state.mode == logic.BodyTabForm || state.mode == logic.BodyTabMultipart) {
					b.form.changed.Get()
					for _, notice := range b.form.notices(state.mode) {
						widgets.PaneWarning(theme, func() string { return notice })
					}
				}
			})
		})
	})
}

func (b *BodyViewer) hexPane(theme nui.Theme, read func() BodyContent) {
	ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0), s.BorderWidth(1), s.BorderColor(func() s.Color { return theme.Get().Border }), s.Overflow(s.Clip)).Children(func() {
		b.hex.bind(theme, read)
	})
}

func (b *BodyViewer) wrapTarget() *widgets.CodeView {
	switch b.active {
	case logic.BodyTabRaw:
		return b.raw
	case logic.BodyTabFormatted:
		return b.formatted
	default:
		return nil
	}
}

func (b *BodyViewer) copyable() string {
	b.prepareText()
	if b.content.Body == "" {
		return ""
	}
	switch {
	case b.active == logic.BodyTabFormatted:
		return b.formatted.Text()
	case (b.active == logic.BodyTabRaw || b.active == logic.BodyTabSSE || b.active == logic.BodyTabForm) && !b.content.Binary:
		return b.content.Body
	default:
		return ""
	}
}

// saveTarget returns the bytes Save writes: the formatted text on the
// Formatted tab, and the raw body otherwise.
func (b *BodyViewer) saveTarget() (body string, ok bool) {
	b.prepareText()
	if b.content.Body == "" {
		return "", false
	}
	if b.active == logic.BodyTabFormatted {
		return b.formatted.Text(), true
	}
	return b.content.Body, true
}

func (b *BodyViewer) actions(theme nui.Theme) {
	if b.content.Body == "" {
		return
	}
	if target := b.wrapTarget(); target != nil {
		wrapButton(theme, target)
	}
	if b.active == logic.BodyTabFormatted || (b.active == logic.BodyTabRaw || b.active == logic.BodyTabSSE || b.active == logic.BodyTabForm) && !b.content.Binary {
		iconButton(theme, "copy", lucide.Copy(), locales.DetailCopyBody(), false, func() {
			text := b.copyable()
			ui.Current().WriteClipboard(text)
			b.deps.Notifier.Success(locales.DetailBodyCopied())
		})
	}
	iconButton(theme, "save", lucide.Download(), locales.DetailSaveBody(), b.exporting.Get(), b.saveCurrent)
}

// imageSource is the body as the Image view shows it.
func (b *BodyViewer) imageSource() imageSource {
	return imageSource{
		identity: b.content.Identity, body: b.content.Body, contentType: b.content.ContentType,
		svg: b.category == logic.BodySVG, save: b.saveCurrent, saving: b.exporting.Get, framed: true, suspend: b.SuspendPreview,
	}
}

func (b *BodyViewer) suggestedName() string {
	fallback := "response-body"
	if b.active == logic.BodyTabImage {
		fallback = "response-image"
	}
	return logic.InferBodyFilename(b.content.SourcePath, b.content.ContentType, b.category, fallback)
}

func (b *BodyViewer) saveCurrent() {
	body, ok := b.saveTarget()
	if !ok || b.exporting.Peek() {
		return
	}
	saveToFile(b.deps, b.exporting, b.suggestedName(), proxyservice.SaveBodyToFileRequest{Body: body, ContentType: b.content.ContentType})
}

// saveToFile asks for a path and writes request there, off the main thread. A
// canceled dialog is not an error.
func saveToFile(deps Dependencies, busy *ui.Signal[bool], filename string, request proxyservice.SaveBodyToFileRequest) {
	savePreparedBody(deps, busy, filename, func() proxyservice.SaveBodyToFileRequest { return request })
}

func savePreparedBody(deps Dependencies, busy *ui.Signal[bool], filename string, prepare func() proxyservice.SaveBodyToFileRequest) {
	if busy.Peek() || deps.PickSavePath == nil || deps.SaveBody == nil {
		return
	}
	busy.Set(true)
	runtime.Run(deps.Runtime.Jobs, fmt.Sprintf("inspect:save:%p", busy), func(context.Context) (struct{}, error) {
		path, err := deps.PickSavePath(filename)
		if err != nil || strings.TrimSpace(path) == "" {
			return struct{}{}, err
		}
		request := prepare()
		request.Path = path
		return struct{}{}, deps.SaveBody(request)
	}, func(_ struct{}, err error) {
		busy.Set(false)
		if err != nil {
			deps.Notifier.Error(locales.DetailBodySaveFailed(err.Error()))
		}
	})
}
