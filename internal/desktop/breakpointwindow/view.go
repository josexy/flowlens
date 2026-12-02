// Package breakpointwindow builds the secondary breakpoint executor window.
package breakpointwindow

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/inspect"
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
	Inspect          inspect.Dependencies
	Notifier         widgets.Notifier
	Data             *store.Store
	Frame            widgets.WindowFrame
	Close, Hide      func()
	Now              time.Time
	selected         uint64
	tab, bodyTab     string
	code             *widgets.CodeView
	hex              *inspect.HexView
	loaded, editable bool
	bodyRevision     uint64
	queueWidth       float32
	status           widgets.SelectState[int]
	list             ui.ListState
	active, prompt   bool
	quit             func(bool)
}

func New(data *store.Store) *View {
	return &View{Data: data, Now: time.Now(), tab: "headers", bodyTab: "text", queueWidth: 290}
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
func (v *View) ResetBody()              { v.code = nil; v.hex = nil; v.selected = 0; v.loaded = false }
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
		v.tab, v.bodyTab = "headers", "text"
		v.status = widgets.SelectState[int]{}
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
				elapsed := max(time.Duration(0), v.Now.Sub(time.UnixMicro(item.StartedAtMicros)))
				ui.Text(c, elapsed.Truncate(time.Second).String()).Shrink(0).FontSize(apptheme.TextSize(c, 11)).TextColor(theme.Muted)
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
		abort := nui.Button(c.Key("abort-all"), theme, locales.BreakpointsAbortAll(), nui.ButtonOptions{Size: nui.XS, Color: nui.Error, Variant: nui.Ghost, Disabled: disabled}).Shrink(0).OnClick(func() { queue.ResolveAll(breakpointservice.Abort, nil) })
		nui.Tooltip(c, theme, abort, locales.BreakpointsAbortAll(), nui.TooltipOptions{})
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
	ui.Row(c.Key("request-line")).FillWidth().Shrink(0).AlignItems(ui.Center).Gap(6).Padding(4, 8).Background(theme.MutedBackground).BorderWidth(0, 0, 1, 0).BorderColor(theme.Border).Children(func() {
		ui.Row(c.Key("url-group")).Grow(1).Basis(0).MinWidth(0).Height(max(32, apptheme.TextSize(c, 14)*1.5+8)).AlignItems(ui.Center).Border(1, theme.Border).Radius(4).Background(theme.Background).Clip().Children(func() {
			if d.Original.Phase == breakpointservice.Request {
				color := apptheme.MethodColor(d.Original.Method)
				ui.Box(c.Key("method")).Shrink(0).FillHeight().PaddingX(10).Center().Background(color.Alpha(0.1).Over(theme.Background)).BorderWidth(0, 1, 0, 0).BorderColor(theme.Border).Children(func() {
					ui.Text(c, d.Original.Method).Bold().FontSize(apptheme.TextSize(c, 13)).TextColor(color)
				})
			} else {
				options := v.status.Prepare(strconv.Itoa(d.Original.StatusCode), func() []nui.Option[int] { return statusOptions(d.Original.StatusCode) })
				ui.Box(c.Key("status-group")).Width(80).Shrink(0).FillHeight().Background(theme.MutedBackground).BorderWidth(0, 1, 0, 0).BorderColor(theme.Border).Children(func() {
					nui.Select(c.Key("status"), theme, &d.StatusCode, options, nui.SelectOptions{
						Label: locales.DetailStatusCode(), Size: nui.SM, Variant: nui.Ghost, Color: nui.Neutral, Disabled: busy,
						UI: nui.Styles{nui.Root: {Radius: nui.Set[float32](0), FontSize: nui.Set(apptheme.TextSize(c, 13)), Weight: nui.Set(600), Foreground: nui.Set(theme.Text)}},
					}).Fill()
				})
			}
			ui.Box(c.Key("url")).Grow(1).Basis(0).MinWidth(0).PaddingX(8).Children(func() { highlightedURL(c, theme, d.Original.URL) })
			if d.Original.OriginalURL != d.Original.URL {
				nui.Badge(c, theme, locales.BreakpointsRewritten(), nui.BadgeOptions{Color: nui.Info, Variant: nui.Soft, Size: nui.XS}).Shrink(0)
			}
		})
		nui.Button(c.Key("execute"), theme, locales.BreakpointsExecute(), nui.ButtonOptions{Size: nui.SM, Leading: lucide.Play(), Disabled: busy, Loading: d.Resolving}).Shrink(0).OnClick(func() { queue.Resolve(breakpointservice.Execute) })
		skip := nui.Button(c.Key("skip"), theme, locales.BreakpointsExecuteSkip(), nui.ButtonOptions{Size: nui.SM, Disabled: busy, Color: nui.Neutral, Variant: nui.Outline}).Shrink(0).OnClick(func() { queue.Resolve(breakpointservice.ExecuteSkipRemaining) })
		nui.Tooltip(c, theme, skip, locales.BreakpointsExecuteSkipHint(), nui.TooltipOptions{})
		abort := nui.Button(c.Key("abort"), theme, locales.BreakpointsAbort(), nui.ButtonOptions{Size: nui.SM, Leading: lucide.Ban(), Disabled: busy, Color: nui.Error, Variant: nui.Outline}).Shrink(0).OnClick(func() { queue.Resolve(breakpointservice.Abort) })
		nui.Tooltip(c, theme, abort, locales.BreakpointsAbort(), nui.TooltipOptions{})
	})
	if v.editable != d.BodyEditable() || v.bodyRevision != d.BodyRevision {
		v.code, v.hex, v.loaded = nil, nil, false
		v.editable, v.bodyRevision = d.BodyEditable(), d.BodyRevision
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
	headerTitle, bodyTitle := locales.RewriteRulesRequestHeaders(), locales.BreakpointsRequestBody()
	if d.Original.Phase == breakpointservice.Response {
		headerTitle, bodyTitle = locales.RewriteRulesResponseHeaders(), locales.BreakpointsResponseBody()
	}
	if !d.Bodyless() && (len(d.BodyText) > 0 || len(d.BodyData) > 0 || (!d.BodyLoaded && d.Original.Body.Size > 0)) {
		bodyTitle += " •"
	}
	tabs := []nui.TabItem{{ID: "headers", Label: fmt.Sprintf("%s (%d)", headerTitle, len(d.HeaderRows))}, {ID: "body", Label: bodyTitle}}
	if d.Original.Phase == breakpointservice.Request {
		tabs = append([]nui.TabItem{{ID: "query", Label: fmt.Sprintf("%s (%d)", locales.RewriteRulesQuery(), len(d.QueryRows))}}, tabs...)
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
			v.body(c, theme, d)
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
			for i, row := range [][2]string{
				{locales.DetailMethod(), d.Original.Method},
				{locales.BreakpointsOriginalURL(), d.Original.OriginalURL},
				{locales.BreakpointsFinalURL(), d.Original.URL},
				{locales.DetailProtocol(), d.Original.Protocol},
				{locales.BreakpointsRule(), fmt.Sprintf("%s (%d/%d)", d.Original.RuleName, d.Original.RuleIndex, d.Original.RuleCount)},
			} {
				ui.Column(c.Key(i)).FillWidth().Gap(3).Children(func() {
					ui.Text(c, row[0]).FontSize(apptheme.TextSize(c, 12)).TextColor(theme.Muted)
					ui.Text(c, row[1]).FillWidth().Selectable().FontSize(apptheme.TextSize(c, 14)).TextColor(theme.Text)
				})
			}
		})
	})
}

func statusOptions(original int) []nui.Option[int] {
	var options []nui.Option[int]
	for code := 200; code <= 599; code++ {
		options = append(options, nui.Option[int]{Value: code, Label: strconv.Itoa(code)})
	}
	if !slices.ContainsFunc(options, func(o nui.Option[int]) bool { return o.Value == original }) {
		options = append(options, nui.Option[int]{Value: original, Label: strconv.Itoa(original)})
	}
	return options
}

func (v *View) query(c *ui.Context, theme nui.Theme, d *store.BreakpointMessageDraft) {
	widgets.PaneTitle(c, theme, locales.RewriteRulesQuery(), func() {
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

func (v *View) body(c *ui.Context, theme nui.Theme, d *store.BreakpointMessageDraft) {
	if d.Bodyless() {
		ui.Column(c.Key("bodyless")).Fill().Center().Children(func() {
			widgets.EmptyState(c, theme, nui.EmptyOptions{Icon: lucide.File(), Title: locales.BreakpointsBodyless()})
		})
		return
	}
	if d.BodyLoading {
		ui.Column(c.Key("loading")).Fill().Center().Children(func() {
			ui.Text(c, locales.RewriteRulesLoading()).FontSize(apptheme.TextSize(c, 14)).TextColor(theme.Muted)
		})
		return
	}
	editable := d.BodyEditable()
	if !d.BodyLoaded && !editable {
		message := locales.BreakpointsReadOnlyBody(d.Original.Body.Reason)
		if d.Original.Body.Availability == "streaming" {
			message = locales.BreakpointsStreamingBody()
		}
		ui.Column(c.Key("unavailable")).Fill().Center().Children(func() {
			widgets.EmptyState(c, theme, nui.EmptyOptions{Icon: lucide.Lock(), Title: message})
		})
		return
	}
	if !editable {
		ui.Column(c.Key("read-only")).FillWidth().Shrink(0).Padding(8).Children(func() {
			nui.Alert(c, theme, nui.AlertOptions{Description: locales.BreakpointsReadOnlyBody(d.Original.Body.Reason), Color: nui.Warning, Variant: nui.Subtle})
		})
	}
	if !d.BodyLoaded {
		return
	}
	widgets.TabStrip(c.Key("body-tabs"), theme, &v.bodyTab, []nui.TabItem{{ID: "text", Label: locales.FilterText()}, {ID: "hex", Label: locales.DetailHex()}}, widgets.TabStripOptions{})
	if v.code == nil || !v.loaded {
		v.code = widgets.NewCodeView("plaintext", !editable)
		text := d.BodyText
		if !editable {
			text = string(d.BodyData)
		}
		v.code.SetText(text)
		v.code.SetWordWrap(!widgets.RequiresPlainText(text))
		v.configureCode(text, d.Original.Body.ContentType)
		v.loaded = true
		v.code.OnChange = func(text string) {
			d.BodyText, d.BodyEdited = text, true
			v.configureCode(text, d.Original.Body.ContentType)
		}
		deps := v.Inspect
		deps.Runtime, deps.Settings, deps.Notifier = v.Data.Runtime, v.Data.Settings, &v.Notifier
		v.hex = inspect.NewHexView(deps)
	}
	if v.bodyTab == "hex" {
		text := d.BodyText
		if !editable {
			text = string(d.BodyData)
		}
		v.hex.Build(c, theme, v.selected, text, !editable)
		return
	}
	v.code.Build(c, theme, v.Data.Settings.CodeFont()).Grow(1).Basis(0).MinHeight(0)
}

func (v *View) configureCode(text, contentType string) {
	large := widgets.RequiresPlainText(text)
	language := "plaintext"
	if !large {
		language = logic.EditorLanguage(logic.ClassifyBody(contentType, false))
	}
	v.code.SetLanguage(language)
	if large {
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
			if v.quit == nil {
				nui.Button(c.Key("hide"), palette, locales.BreakpointsHide(), nui.ButtonOptions{Variant: nui.Outline, Disabled: queue.BulkBusy}).OnClick(func() {
					v.prompt = false
					if v.Hide != nil {
						v.Hide()
					}
				})
			}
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
