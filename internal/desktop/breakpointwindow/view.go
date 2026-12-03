// Package breakpointwindow builds the secondary breakpoint executor window.
package breakpointwindow

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/logic"
	"github.com/josexy/flowlens/internal/desktop/runtime"
	"github.com/josexy/flowlens/internal/desktop/store"
	apptheme "github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	breakpointservice "github.com/josexy/flowlens/internal/services/breakpoint_service"
	"github.com/josexy/flowlens/locales"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
	"golang.org/x/net/http/httpguts"
)

type View struct {
	Notifier widgets.Notifier
	Data     *store.Store
	Frame    widgets.WindowFrame
	Close    func()
	// PickFile asks for a body file; an empty path means canceled.
	PickFile func() (string, error)
	// ResolveFile reads the facts of a chosen body file.
	ResolveFile    func(path string) (*logic.RequestFileValue, error)
	Now            time.Time
	selected       uint64
	tab            string
	code           *widgets.CodeView
	codePlain      bool // code holds text too large to highlight, checked per edit
	locked         bool
	bodyRevision   uint64
	queueWidth     float32
	status         widgets.SelectState[int]
	method         widgets.SelectState[string]
	bodyType       widgets.SelectState[breakpointservice.BodyKind]
	list           ui.ListState
	active, prompt bool
	quit           func(bool)
}

func New(data *store.Store) *View {
	return &View{Data: data, Now: time.Now(), tab: "headers", queueWidth: 290}
}

// SetActive runs the elapsed-time ticker only while visible with waiting work.
func (v *View) SetActive(active bool) {
	if active == v.active {
		return
	}
	v.active = active
	jobs, dispatcher := v.Data.Runtime.Jobs, v.Data.Runtime.Dispatcher
	if !active {
		jobs.Cancel("breakpoint-window:ticker")
		return
	}
	tick := func() { v.Now = time.Now() }
	runtime.Run(jobs, "breakpoint-window:ticker", func(ctx context.Context) (bool, error) {
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return false, ctx.Err()
			case <-ticker.C:
				dispatcher.Post(tick)
			}
		}
	}, nil)
}
func (v *View) ResetBody() {
	v.code, v.selected = nil, 0
	v.Data.Runtime.Jobs.Cancel("breakpoint-window:file")
}
func (v *View) Cleanup()                { v.SetActive(false); v.ResetBody() }
func (v *View) AskClose()               { v.prompt = true; v.quit = nil }
func (v *View) AskQuit(done func(bool)) { v.prompt = true; v.quit = done }
func (v *View) PromptPending() bool     { return v.prompt }

func (v *View) Build(c *ui.Context) {
	theme := apptheme.Begin(c, v.Data.Settings.Theme().Config)
	queue := v.Data.BreakpointQueue
	if v.selected != queue.SelectedID {
		v.ResetBody()
		v.selected = queue.SelectedID
		v.tab = "headers"
		v.status, v.method = widgets.SelectState[int]{}, widgets.SelectState[string]{}
	}
	ui.Column(c.Key("breakpoint-window")).Fill().Background(theme.Background).Children(func() {
		v.Frame.Build(c, theme)
		nui.Splitter(c.Key("panes"), theme, &v.queueWidth, nui.SplitterOptions{
			Min: nui.Set[float32](220), Max: nui.Set[float32](420),
		}, func() {
			ui.Column(c.Key("queue")).Fill().MinWidth(0).MinHeight(0).Children(func() {
				v.waiting(c, theme)
				v.queueStatus(c, theme)
			})
		}, func() {
			ui.Column(c.Key("editor")).Fill().MinWidth(0).MinHeight(0).Children(func() { v.editor(c, theme) })
		}).FillWidth().Grow(1).Basis(0).MinHeight(0)
	})
	v.dialog(c, theme)
	v.Notifier.Show(c, theme)
	nui.ToastViewport(c, theme, nui.ToastViewportOptions{Limit: 3})
}

func (v *View) waiting(c *ui.Context, theme nui.Theme) {
	queue := v.Data.BreakpointQueue
	ui.List(c.Key("waiting"), &v.list, len(queue.Items)).FillWidth().Grow(1).Basis(0).MinHeight(0).ItemKey(func(i int) any { return queue.Items[i].PauseID }).Rows(func(row ui.ListRow) {
		item := queue.Items[row.Index]
		selected := queue.SelectedID == item.PauseID
		background, indicator := theme.Background, ui.Transparent
		if selected {
			background, indicator = theme.Primary.Alpha(0.12).Over(theme.Background), theme.Primary
		} else if row.Hovered() {
			background = theme.MutedBackground
		}
		ui.ButtonBase(row.Context.Key(item.PauseID)).Column().AlignItems(ui.Stretch).Justify(ui.Start).FillWidth().Padding(10, 10, 10, 8).Gap(7).
			Background(background).BorderWidth(0, 0, 0, 3).BorderColor(indicator).AccessSelected(selected).
			Label(item.Method + " " + item.URL).OnClick(func() { queue.Select(item.PauseID) }).Children(func() {
			ui.Row(c.Key("url")).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
				icon, color := lucide.ArrowUp(), theme.Success
				if item.Phase == breakpointservice.Response {
					icon, color = lucide.ArrowDown(), theme.Info
				}
				ui.Icon(c, icon).Size(14, 14).Shrink(0).TextColor(color)
				ui.Text(c, item.URL).SingleLine().Grow(1).Basis(0).MinWidth(0).FontSize(apptheme.TextSize(c, 12)).TextColor(theme.Text)
			})
			ui.Row(c.Key("rule")).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
				ui.Text(c, fmt.Sprintf("%s · %d/%d", item.RuleName, item.RuleIndex, item.RuleCount)).SingleLine().Grow(1).Basis(0).MinWidth(0).FontSize(apptheme.TextSize(c, 11)).TextColor(theme.Muted)
				elapsed := logic.FormatElapsedMicros(v.Now.UnixMicro() - item.StartedAtMicros)
				ui.Text(c, elapsed).Shrink(0).FontSize(apptheme.TextSize(c, 11)).TextColor(theme.Muted)
			})
		})
	})
}

func (v *View) queueStatus(c *ui.Context, theme nui.Theme) {
	queue := v.Data.BreakpointQueue
	ui.Row(c.Key("queue-status")).FillWidth().Shrink(0).Padding(4, 6).Gap(4).AlignItems(ui.Center).BorderWidth(1, 0, 0, 0).BorderColor(theme.Border).Children(func() {
		color := theme.Muted
		full := queue.CapacityWarning || len(queue.Items) >= breakpointservice.MaxPausedExchanges
		if full {
			color = theme.Warning
		}
		count := ui.Text(c, locales.BreakpointsWaiting(strconv.Itoa(len(queue.Items)))).SingleLine().Grow(1).Basis(0).MinWidth(0).FontSize(apptheme.TextSize(c, 11)).TextColor(color)
		if full {
			nui.Tooltip(c, theme, count, locales.BreakpointsQueueFull(), nui.TooltipOptions{})
		}
		disabled := len(queue.Items) == 0 || queue.BulkBusy
		nui.Button(c.Key("execute-all"), theme, locales.BreakpointsExecuteAll(), nui.ButtonOptions{Size: nui.XS, Variant: nui.Ghost, Disabled: disabled}).Shrink(0).OnClick(func() { queue.ResolveAll(breakpointservice.Execute, nil) })
		nui.Button(c.Key("abort-all"), theme, locales.BreakpointsAbortAll(), nui.ButtonOptions{Size: nui.XS, Color: nui.Error, Variant: nui.Ghost, Disabled: disabled}).Shrink(0).OnClick(func() { queue.ResolveAll(breakpointservice.Abort, nil) })
	})
}

func (v *View) editor(c *ui.Context, theme nui.Theme) {
	queue := v.Data.BreakpointQueue
	d := queue.Selected()
	if d == nil {
		ui.Column(c.Key("empty")).Fill().Center().Children(func() {
			widgets.EmptyState(c, theme, nui.EmptyOptions{Title: locales.BreakpointsEmptyQueue()})
		})
		return
	}
	busy := d.Resolving || queue.BulkBusy
	request := d.Original.Phase == breakpointservice.Request
	if request {
		d.SyncTarget()
	}
	ui.Row(c.Key("request-line")).FillWidth().Shrink(0).AlignItems(ui.Center).Gap(6).Padding(4, 8).Background(theme.MutedBackground).BorderWidth(0, 0, 1, 0).BorderColor(theme.Border).Children(func() {
		ui.Row(c.Key("url-group")).Grow(1).Basis(0).MinWidth(0).Height(max(32, apptheme.TextSize(c, 14)*1.5+8)).AlignItems(ui.Center).Border(1, theme.Border).Radius(4).Background(theme.Background).Clip().Children(func() {
			if request {
				widgets.MethodSelect(c, theme, &d.Method, &v.method, methodOptions(d.Original.Method), busy || d.Original.Method == "HEAD")
				v.target(c, theme, d, busy)
			} else {
				options := v.status.Prepare(strconv.Itoa(d.Original.StatusCode), func() []nui.Option[int] { return statusOptions(d.Original.StatusCode) })
				ui.Box(c.Key("status-group")).Width(80).Shrink(0).FillHeight().Background(theme.MutedBackground).BorderWidth(0, 1, 0, 0).BorderColor(theme.Border).Children(func() {
					nui.Select(c.Key("status"), theme, &d.StatusCode, options, nui.SelectOptions{
						Label: locales.DetailStatusCode(), Size: nui.SM, Variant: nui.Ghost, Color: nui.Neutral, Disabled: busy,
						UI: nui.Styles{nui.Root: {Radius: nui.Set[float32](0), FontSize: nui.Set(apptheme.TextSize(c, 13)), Weight: nui.Set(600), Foreground: nui.Set(theme.Text)}},
					}).Fill()
				})
				ui.Box(c.Key("url")).Grow(1).Basis(0).MinWidth(0).PaddingX(8).Children(func() { highlightedURL(c, theme, d.Original.URL) })
			}
			if d.Original.OriginalURL != d.Original.URL {
				nui.Badge(c, theme, locales.BreakpointsRewritten(), nui.BadgeOptions{Color: nui.Info, Variant: nui.Soft, Size: nui.XS}).Shrink(0)
			}
		})
		nui.Button(c.Key("execute"), theme, locales.BreakpointsExecute(), nui.ButtonOptions{Size: nui.SM, Leading: lucide.Play(), Disabled: busy, Loading: d.Resolving}).Shrink(0).OnClick(func() { queue.Resolve(breakpointservice.Execute) })
		skip := nui.Button(c.Key("skip"), theme, locales.BreakpointsExecuteSkip(), nui.ButtonOptions{Size: nui.SM, Disabled: busy, Color: nui.Neutral, Variant: nui.Outline}).Shrink(0).OnClick(func() { queue.Resolve(breakpointservice.ExecuteSkipRemaining) })
		nui.Tooltip(c, theme, skip, locales.BreakpointsExecuteSkipHint(), nui.TooltipOptions{})
		nui.Button(c.Key("abort"), theme, locales.BreakpointsAbort(), nui.ButtonOptions{Size: nui.SM, Leading: lucide.Ban(), Disabled: busy, Color: nui.Error, Variant: nui.Outline}).Shrink(0).OnClick(func() { queue.Resolve(breakpointservice.Abort) })
	})
	// The text editor survives body type switches, but not a revert or a
	// change in whether the body can be replaced.
	if v.locked != d.BodyLocked() || v.bodyRevision != d.BodyRevision {
		v.code = nil
		v.locked, v.bodyRevision = d.BodyLocked(), d.BodyRevision
	}
	if d.Error != "" || queue.Error != "" {
		ui.Column(c.Key("errors")).FillWidth().Padding(6, 8).Gap(4).Children(func() {
			if d.Error != "" {
				nui.Alert(c.Key("error"), theme, nui.AlertOptions{Description: d.Error, Color: nui.Error})
			}
			if queue.Error != "" {
				nui.Alert(c.Key("queue-error"), theme, nui.AlertOptions{Description: queue.Error, Color: nui.Error})
			}
		})
	}
	headerTitle, headerTab, bodyTitle := locales.RewriteRulesRequestHeaders(), locales.DetailRequestHeaders(), locales.DetailRequestBody()
	if d.Original.Phase == breakpointservice.Response {
		headerTitle, headerTab, bodyTitle = locales.RewriteRulesResponseHeaders(), locales.DetailResponseHeaders(), locales.DetailResponseBody()
	}
	if bodyMarked(d) {
		bodyTitle += " •"
	}
	tabs := []nui.TabItem{{ID: "headers", Label: fmt.Sprintf("%s(%d)", headerTab, len(d.HeaderRows))}, {ID: "body", Label: bodyTitle}}
	if d.Original.Phase == breakpointservice.Request {
		tabs = append([]nui.TabItem{{ID: "query", Label: fmt.Sprintf("%s(%d)", locales.DetailQuery(), len(d.QueryRows))}}, tabs...)
	} else {
		tabs = append(tabs, nui.TabItem{ID: "original", Label: locales.BreakpointsOriginalRequest()})
	}
	widgets.TabStrip(c.Key("tabs"), theme, &v.tab, tabs, widgets.TabStripOptions{})
	ui.Column(c.Key(v.tab)).FillWidth().Grow(1).Basis(0).MinHeight(0).Disabled(busy).Children(func() {
		switch v.tab {
		case "query":
			v.query(c, theme, d)
		case "headers":
			v.headers(c, theme, d, headerTitle)
		case "body":
			v.body(c, theme, d, busy)
		case "original":
			v.originalRequest(c, theme, d)
		}
	})
	ui.Row(c.Key("statusbar")).FillWidth().Shrink(0).Padding(4, 8).Gap(6).AlignItems(ui.Center).BorderWidth(1, 0, 0, 0).BorderColor(theme.Border).Children(func() {
		ui.Box(c).Size(6, 6).Shrink(0).Radius(3).Background(theme.Success)
		status := fmt.Sprintf("%s · %s (%d/%d) · %s", locales.BreakpointsPaused(), d.Original.RuleName, d.Original.RuleIndex, d.Original.RuleCount, d.Original.Protocol)
		ui.Text(c, status).Grow(1).Basis(0).MinWidth(0).SingleLine().FontSize(apptheme.TextSize(c, 12)).TextColor(theme.Muted)
		if strings.HasPrefix(d.Original.Protocol, "HTTP/1") {
			iconAction(c, theme, "http1-note", lucide.Info(), locales.BreakpointsHTTP1Note(), false, nil)
		}
		iconAction(c, theme, "restore", lucide.RotateCcw(), locales.BreakpointsRestore(), busy || !d.HasChanges(), d.Restore)
	})
}

func highlightedURL(c *ui.Context, theme nui.Theme, raw string) {
	colors, parsed := apptheme.URLPalette(theme.Dark), logic.ParseHighlightedURL(raw)
	span := func(text string, color ui.Color) ui.Span {
		return ui.Span{Text: text, Color: color, Size: apptheme.TextSize(c, 13)}
	}
	spans := []ui.Span{span(parsed.Scheme, theme.Muted), span(parsed.Host, colors.Host), span(parsed.Path, colors.Path)}
	if parsed.HasQuery {
		spans = append(spans, span("?", colors.QueryPunct))
		for i, item := range parsed.QueryItems {
			if i > 0 {
				spans = append(spans, span("&", colors.QueryPunct))
			}
			spans = append(spans, span(item.Key, colors.QueryKey))
			if item.HasEquals {
				spans = append(spans, span("=", colors.QueryPunct), span(item.Value, colors.QueryValue))
			}
		}
	}
	spans = append(spans, span(parsed.Hash, colors.Hash))
	ui.RichText(c, spans...).SingleLine().FillWidth().MinWidth(0).Selectable()
}

func iconAction(c *ui.Context, theme nui.Theme, key string, icon *ui.SVG, label string, disabled bool, run func()) {
	button := nui.Button(c.Key(key), theme, "", nui.ButtonOptions{Variant: nui.Ghost, Color: nui.Neutral, Size: nui.XS, Square: true, Leading: icon, AccessibleLabel: label, Disabled: disabled})
	if run != nil {
		button.OnClick(run)
	}
	nui.Tooltip(c, theme, button, label, nui.TooltipOptions{})
}

func (v *View) originalRequest(c *ui.Context, theme nui.Theme, d *store.BreakpointMessageDraft) {
	widgets.PaneTitle(c, theme, locales.BreakpointsOriginalRequest(), nil)
	ui.Scroll(c.Key("original-summary")).FillWidth().Grow(1).Basis(0).MinHeight(0).Children(func() {
		ui.Column(c).FillWidth().Padding(12).Gap(12).Children(func() {
			methods := [][2]string{{locales.DetailMethod(), d.Original.Method}}
			if d.Original.OriginalMethod != "" && d.Original.OriginalMethod != d.Original.Method {
				methods = [][2]string{{locales.BreakpointsOriginalMethod(), d.Original.OriginalMethod}, {locales.BreakpointsFinalMethod(), d.Original.Method}}
			}
			for i, row := range append(methods, [][2]string{
				{locales.BreakpointsOriginalURL(), d.Original.OriginalURL},
				{locales.BreakpointsFinalURL(), d.Original.URL},
				{locales.DetailProtocol(), d.Original.Protocol},
				{locales.BreakpointsRule(), fmt.Sprintf("%s (%d/%d)", d.Original.RuleName, d.Original.RuleIndex, d.Original.RuleCount)},
			}...) {
				ui.Column(c.Key(i)).FillWidth().Gap(3).Children(func() {
					ui.Text(c, row[0]).FontSize(apptheme.TextSize(c, 12)).TextColor(theme.Muted)
					ui.Text(c, row[1]).FillWidth().Selectable().FontSize(apptheme.TextSize(c, 14)).TextColor(theme.Text)
				})
			}
		})
	})
}

// statusOptions lists the registered codes a response can change to, and the
// paused code when it is not one of them.
func statusOptions(original int) []nui.Option[int] {
	options := make([]nui.Option[int], 0, len(breakpointservice.EditableStatusCodes)+1)
	for _, code := range breakpointservice.EditableStatusCodes {
		options = append(options, nui.Option[int]{Value: code, Label: strconv.Itoa(code)})
	}
	if !breakpointservice.IsEditableStatus(original) {
		options = append(options, nui.Option[int]{Value: original, Label: strconv.Itoa(original)})
	}
	return options
}

// methodOptions lists the methods a request can change to, and the paused
// method when it is not one of them. HEAD is offered only to keep it.
func methodOptions(original string) []string {
	if slices.Contains(breakpointservice.EditableMethods, original) {
		return breakpointservice.EditableMethods
	}
	return append(slices.Clone(breakpointservice.EditableMethods), original)
}

// requestOrigin is the fixed scheme and authority of a request URL.
func requestOrigin(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

// target is the fixed origin followed by the editable path and query.
func (v *View) target(c *ui.Context, theme nui.Theme, d *store.BreakpointMessageDraft, busy bool) {
	origin := requestOrigin(d.Original.URL)
	ui.Row(c.Key("target")).Grow(1).Basis(0).MinWidth(0).FillHeight().AlignItems(ui.Center).PaddingX(8).Children(func() {
		ui.Text(c, origin).SingleLine().Shrink(1).MinWidth(0).Selectable().FontSize(apptheme.TextSize(c, 13)).TextColor(theme.Muted)
		ui.Box(c).Grow(1).Basis(0).MinWidth(80).Children(func() {
			nui.Input(c, theme, &d.Target, nui.InputOptions{
				Label: locales.BreakpointsTarget(), Placeholder: locales.BreakpointsTargetPlaceholder(), Variant: nui.None, Size: nui.SM, Disabled: busy,
				UI: nui.Styles{nui.Root: {PaddingX: nui.Set[float32](0)}},
				Style: func(_, editor, _, _ ui.Element) {
					editor.FontSize(apptheme.TextSize(c, 13)).TextRanges(widgets.TargetTextRanges(origin, d.Target, theme)...)
				},
			}).FillWidth()
		})
	})
}

// bodyMarked reports whether the body tab marks content: text to send, a
// chosen file, or an original body that is kept.
func bodyMarked(d *store.BreakpointMessageDraft) bool {
	switch {
	case d.Bodyless():
		return false
	case d.BodyLocked():
		return d.Original.Body.Size != 0
	case d.BodyType == breakpointservice.BodyText:
		return d.BodyText != "" || !d.BodyLoaded && d.InitialBodyType() == breakpointservice.BodyText && d.Original.Body.Size > 0
	case d.BodyType == breakpointservice.BodyFile:
		return d.BodyFile != nil || d.InitialBodyType() == breakpointservice.BodyFile && d.Original.Body.Size > 0
	}
	return false
}

func (v *View) query(c *ui.Context, theme nui.Theme, d *store.BreakpointMessageDraft) {
	widgets.PaneTitle(c, theme, locales.DetailQueryList(), func() {
		iconAction(c, theme, "add", lucide.Plus(), locales.CommonAdd(), false, d.AddQuery)
		iconAction(c, theme, "clear", lucide.Trash(), locales.CommonClear(), len(d.QueryRows) == 0, func() { d.QueryRows = nil })
		iconAction(c, theme, "restore-tab", lucide.RotateCcw(), locales.BreakpointsRestoreTab(), !d.QueryChanged(), d.RestoreQuery)
	})
	widgets.EditableRows(c, theme, widgets.EditableRowsOptions{Rows: len(d.QueryRows), RowKey: func(i int) any { return d.QueryRows[i].RowID }, Enabled: func(i int) *bool { return &d.QueryRows[i].Enabled }, Key: func(i int) *string { return &d.QueryRows[i].Key }, Value: func(i int) *string { return &d.QueryRows[i].Value }, Remove: func(i int) { d.QueryRows = slices.Delete(slices.Clone(d.QueryRows), i, i+1) }, KeyPlaceholder: locales.WorkspaceHttpRequestQueryKeyPlaceholder(), ValuePlaceholder: locales.WorkspaceHttpRequestQueryValuePlaceholder()})
}
func (v *View) headers(c *ui.Context, theme nui.Theme, d *store.BreakpointMessageDraft, title string) {
	widgets.PaneTitle(c, theme, title, func() {
		iconAction(c, theme, "add", lucide.Plus(), locales.CommonAdd(), false, func() { d.HeaderRows = append(d.HeaderRows, logic.EditableRow{Enabled: true}) })
		iconAction(c, theme, "clear", lucide.Trash(), locales.CommonClear(), len(d.HeaderRows) == 0, func() { d.HeaderRows = nil })
		iconAction(c, theme, "restore-tab", lucide.RotateCcw(), locales.BreakpointsRestoreTab(), !d.HeadersChanged(), d.RestoreHeaders)
	})
	widgets.EditableRows(c, theme, widgets.EditableRowsOptions{Rows: len(d.HeaderRows), Enabled: func(i int) *bool { return &d.HeaderRows[i].Enabled }, Key: func(i int) *string { return &d.HeaderRows[i].Key }, Value: func(i int) *string { return &d.HeaderRows[i].Value }, Remove: func(i int) { d.HeaderRows = slices.Delete(slices.Clone(d.HeaderRows), i, i+1) }, ValidateName: func(name string) bool { return validHeaderName(name, d.Original.Protocol) }})
}
func validHeaderName(name, protocol string) bool {
	if !httpguts.ValidHeaderFieldName(name) {
		return false
	}
	if strings.HasPrefix(protocol, "HTTP/2") {
		switch strings.ToLower(name) {
		case "connection", "keep-alive", "proxy-connection", "transfer-encoding", "upgrade":
			return false
		}
	}
	return true
}

func (v *View) body(c *ui.Context, theme nui.Theme, d *store.BreakpointMessageDraft, busy bool) {
	locked := d.BodyLocked()
	text := !locked && !d.BodyLoading && d.BodyType == breakpointservice.BodyText
	if text && v.code == nil {
		v.code = widgets.NewCodeView("plaintext", false)
		v.code.SetText(d.BodyText)
		v.configureCode(d.BodyText, draftContentType(d))
		v.code.SetWordWrap(!v.codePlain)
		v.code.OnChange = func(text string) {
			d.BodyText, d.BodyEdited = text, true
			v.configureCode(text, draftContentType(d))
		}
	} else if text {
		// Only the Content-Type header can change without an edit, so skip
		// rescanning the body text every frame.
		v.code.SetLanguage(codeLanguage(v.codePlain, draftContentType(d)))
	}
	widgets.PaneToolbar(c.Key("body-type"), func() {
		label := locales.WorkspaceHttpRequestBodyType()
		ui.Text(c, label).Shrink(1).MinWidth(0).SingleLine().FontSize(apptheme.TextSize(c, 14)).TextColor(theme.Muted)
		options := v.bodyType.Prepare(c.Locale(), func() []nui.Option[breakpointservice.BodyKind] {
			return []nui.Option[breakpointservice.BodyKind]{
				{Value: breakpointservice.BodyNone, Label: locales.WorkspaceHttpRequestBodyTypeNone()},
				{Value: breakpointservice.BodyText, Label: locales.WorkspaceHttpRequestBodyTypeText()},
				{Value: breakpointservice.BodyFile, Label: locales.WorkspaceHttpRequestBodyTypeFile()},
			}
		})
		nui.Select(c.Key("type"), theme, &d.BodyType, options, nui.SelectOptions{Label: label, Size: nui.XS, Disabled: locked || busy || d.BodyLoading}).Width(150).Shrink(1).MinWidth(0)
	}, func() {
		if text {
			widgets.WordWrapButton(c, theme, v.code)
		}
	})
	centered := func(key string, icon *ui.SVG, title string) {
		ui.Column(c.Key(key)).FillWidth().Grow(1).Basis(0).MinHeight(0).Center().Children(func() {
			widgets.EmptyState(c, theme, nui.EmptyOptions{Icon: icon, Title: title})
		})
	}
	switch {
	case d.Bodyless():
		centered("bodyless", lucide.File(), locales.BreakpointsBodyless())
	case locked:
		message := locales.BreakpointsReadOnlyBody(logic.BreakpointBodyReason(d.Original.Body.Reason))
		if d.Original.Body.Availability == "streaming" {
			message = locales.BreakpointsStreamingBody()
		}
		centered("unavailable", lucide.Lock(), message)
	case d.BodyLoading:
		ui.Column(c.Key("loading")).FillWidth().Grow(1).Basis(0).MinHeight(0).Center().Children(func() {
			ui.Text(c, locales.RewriteRulesLoading()).FontSize(apptheme.TextSize(c, 14)).TextColor(theme.Muted)
		})
	case d.BodyType == breakpointservice.BodyNone:
		centered("none", lucide.CircleSlash(), locales.BreakpointsNoBody())
	case text:
		widgets.PaneContent(c.Key("text"), func() {
			v.code.Build(c, theme, v.Data.Settings.CodeFont())
		})
	default:
		widgets.PaneContent(c.Key("file"), func() { v.fileBody(c, theme, d, busy) })
	}
}

func (v *View) fileBody(c *ui.Context, theme nui.Theme, d *store.BreakpointMessageDraft, busy bool) {
	var summary func()
	if d.InitialBodyType() == breakpointservice.BodyFile {
		body := d.Original.Body
		summary = func() {
			ui.Icon(c, lucide.FileBox()).Size(28, 28).TextColor(theme.Muted)
			ui.Text(c, locales.BreakpointsOriginalBody()).FontSize(apptheme.TextSize(c, 14)).Bold().TextColor(theme.Text)
			details := []string{locales.DetailMessageSize() + ": " + logic.FormatFileSize(body.Size)}
			if body.ContentType != "" {
				details = append(details, "Content-Type: "+body.ContentType)
			}
			for i, line := range details {
				ui.Text(c.Key(i), line).FontSize(apptheme.TextSize(c, 12)).TextColor(theme.Muted).Selectable()
			}
		}
	}
	options := widgets.FileDropOptions{
		File:    d.BodyFile,
		Summary: summary,
	}
	if !busy {
		options.OnChoose = func() { v.chooseFile(d, "") }
		options.OnDrop = func(paths []string) {
			if path := strings.TrimSpace(paths[0]); path != "" {
				v.chooseFile(d, path)
			} else {
				v.Notifier.Error(locales.WorkspaceHttpRequestFilePathUnresolved())
			}
		}
		options.OnClear = d.ClearFile
	}
	widgets.FileDropArea(c, theme, "file-drop", options)
}

// chooseFile picks a file when path is empty, then resolves it in the
// background. The result applies only to the same selected draft with no
// later choice, clear, or revert.
func (v *View) chooseFile(d *store.BreakpointMessageDraft, path string) {
	if v.ResolveFile == nil || path == "" && v.PickFile == nil {
		return
	}
	fresh, queue := d.BeginFileChoice(), v.Data.BreakpointQueue
	pick, resolve := v.PickFile, v.ResolveFile
	runtime.Run(v.Data.Runtime.Jobs, "breakpoint-window:file", func(context.Context) (*logic.RequestFileValue, error) {
		if path == "" {
			picked, err := pick()
			if err != nil || strings.TrimSpace(picked) == "" {
				return nil, err
			}
			path = picked
		}
		return resolve(path)
	}, func(file *logic.RequestFileValue, err error) {
		if queue.Selected() != d || !fresh() {
			return
		}
		if err != nil {
			v.Notifier.Error(err.Error())
			return
		}
		if file == nil {
			return
		}
		if file.Size > breakpointservice.MaxBodyBytes {
			v.Notifier.Error(locales.BreakpointsFileTooLarge(file.Name))
			return
		}
		d.BodyFile = file
	})
}

func draftContentType(d *store.BreakpointMessageDraft) string {
	for _, row := range d.HeaderRows {
		if row.Enabled && strings.EqualFold(row.Key, "Content-Type") {
			return row.Value
		}
	}
	if d.HeadersChanged() {
		return ""
	}
	return d.Original.Body.ContentType
}

func codeLanguage(plain bool, contentType string) string {
	if plain {
		return "plaintext"
	}
	return logic.EditorLanguage(logic.ClassifyBody(contentType, false))
}

func (v *View) configureCode(text, contentType string) {
	v.codePlain = widgets.RequiresPlainText(text)
	v.code.SetLanguage(codeLanguage(v.codePlain, contentType))
	if v.codePlain {
		v.code.SetWordWrap(false)
	}
}

func (v *View) dialog(c *ui.Context, theme nui.Theme) {
	if !v.prompt {
		return
	}
	queue := v.Data.BreakpointQueue
	message := locales.BreakpointsClosePrompt()
	if v.quit != nil {
		message = locales.BreakpointsQuitPrompt()
	}
	nui.ModalWithOptions(c.Key("close-prompt"), theme, &v.prompt, nui.ModalOptions{Title: locales.BreakpointsExecutor(), Width: nui.Set[float32](560), Dismissible: nui.Set(false), CloseButton: nui.Set(false), Footer: func(c *ui.Context, palette nui.Theme) {
		ui.Row(c).FillWidth().Justify(ui.End).Gap(8).Children(func() {
			nui.Button(c.Key("cancel"), palette, locales.CommonCancel(), nui.ButtonOptions{Variant: nui.Ghost, Disabled: queue.BulkBusy}).OnClick(func() { v.finishPrompt(false) })
			for _, action := range []breakpointservice.Action{breakpointservice.Execute, breakpointservice.Abort} {
				label, color := locales.BreakpointsExecuteAll(), nui.Primary
				if action == breakpointservice.Abort {
					label, color = locales.BreakpointsAbortAll(), nui.Error
				}
				nui.Button(c.Key(string(action)), palette, label, nui.ButtonOptions{Color: color, Disabled: queue.BulkBusy}).OnClick(func() {
					queue.ResolveAll(action, func(ok bool) {
						if ok {
							v.finishPrompt(true)
						}
					})
				})
			}
		})
	}}, func(palette nui.Theme) {
		ui.Text(c, message).FillWidth().TextColor(palette.Text).FontSize(apptheme.TextSize(c, 14))
	})
}
func (v *View) finishPrompt(proceed bool) {
	v.prompt = false
	done := v.quit
	v.quit = nil
	if done != nil {
		done(proceed)
	} else if proceed && v.Close != nil {
		v.Close()
	}
}
