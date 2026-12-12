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

	s "github.com/egoist/mygo/style"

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
	now            *ui.Signal[time.Time]
	tickGeneration uint64
	tab            *ui.Signal[string]
	document       bodyDocument
	code           *widgets.CodeView
	codePlain      bool
	queueWidth     *ui.Signal[float32]
	active         bool
	prompt         *ui.Signal[bool]
	quit           func(bool)
}

// The editor belongs to a particular draft until a revert or a change
// in body eligibility. A new view of the same document keeps its buffer.
type bodyDocument struct {
	draft    *store.BreakpointMessageDraft
	revision uint64
	locked   bool
}

func New(data *store.Store) *View {
	return &View{Data: data, now: ui.NewSignal(time.Now()), tab: ui.NewSignal("headers"), queueWidth: ui.NewSignal[float32](290), prompt: ui.NewSignal(false)}
}

// SetActive runs the elapsed-time ticker only while visible with waiting work.
func (v *View) SetActive(active bool) {
	if active == v.active {
		return
	}
	v.active = active
	v.tickGeneration++
	jobs, dispatcher := v.Data.Runtime.Jobs, v.Data.Runtime.Dispatcher
	if !active {
		jobs.Cancel("breakpoint-window:ticker")
		return
	}
	generation := v.tickGeneration
	tick := func() {
		if v.active && generation == v.tickGeneration {
			v.now.Set(time.Now())
		}
	}
	tick()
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
	v.code = nil
	v.Data.Runtime.Jobs.Cancel("breakpoint-window:file")
}

// Cleanup runs on native window close. A view remount keeps the pending
// decision, file choice and elapsed-time ticker alive.
func (v *View) Cleanup() {
	v.SetActive(false)
	v.ResetBody()
	v.document = bodyDocument{}
	v.quit = nil
	v.prompt.Set(false)
}

func (v *View) AskClose() {
	if !v.PromptPending() {
		v.quit = nil
		v.prompt.Set(true)
	}
}
func (v *View) AskQuit(done func(bool)) { v.quit = done; v.prompt.Set(true); v.prompt.Notify() }
func (v *View) PromptPending() bool     { return v.prompt.Peek() }

func (v *View) Build() {
	theme := apptheme.Begin(func() nui.AppConfig { return v.Data.Settings.Theme().Config })
	queue := v.Data.BreakpointQueue
	ui.Watch(func() bodyDocument {
		d := queue.Selected()
		if d == nil {
			return bodyDocument{}
		}
		d.Observe()
		return bodyDocument{d, d.BodyRevision, d.BodyLocked()}
	}, func(next, _ bodyDocument) {
		if next == v.document {
			return
		}
		if next.draft != v.document.draft {
			v.tab.Set("headers")
		}
		v.document = next
		v.ResetBody()
	})
	ui.Watch(func() bool { queue.Observe(); return len(queue.Items) == 0 }, func(empty, _ bool) {
		if empty {
			v.SetActive(false)
		}
	})
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(func() s.Color { return theme.Get().Background })).Children(func() {
		v.Frame.Build(theme)
		nui.Splitter(theme, v.queueWidth, nui.SplitterOptions{Min: nui.Set[float32](220), Max: nui.Set[float32](420)}, func() {
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0)).Children(func() {
				v.waiting(theme)
				v.queueStatus(theme)
			})
		}, func() {
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0)).Children(func() {
				ui.DynamicOn(queue.Selected, func(d *store.BreakpointMessageDraft) {
					if d == nil {
						widgets.EmptyState(theme, func() nui.EmptyOptions { return nui.EmptyOptions{Title: locales.BreakpointsEmptyQueue()} })
						return
					}
					v.editor(theme, d)
				})
			})
		}).Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0))
	})
	v.dialog(theme)
	v.Notifier.Show(theme)
}

func (v *View) waiting(theme nui.Theme) {
	queue := v.Data.BreakpointQueue
	type summary struct {
		id              uint64
		name, url, rule string
		response        bool
		start           int64
	}
	items := ui.NewMemoFunc(func() []summary {
		queue.Observe()
		out := make([]summary, len(queue.Items))
		for i, item := range queue.Items {
			out[i] = summary{item.PauseID, item.Method + " " + item.URL, item.URL, fmt.Sprintf("%s · %d/%d", item.RuleName, item.RuleIndex, item.RuleCount), item.Phase == breakpointservice.Response, item.StartedAtMicros}
		}
		return out
	}, slices.Equal[[]summary])
	ui.List(items, func(item summary) uint64 { return item.id }, func(item summary, _ ui.ListRow) {
		selected := func() bool { queue.Observe(); return queue.SelectedID == item.id }
		ui.ButtonBase().Style(s.Direction(s.Vertical), s.Align(s.Stretch), s.Justify(s.Start), s.Width(s.Fill), s.Padding(10, 10, 10, 8), s.Gap(7), s.BorderWidth(0, 0, 0, 3), s.Dynamic(func() s.Attr {
			t := theme.Get()
			if selected() {
				return s.Of(s.Background(t.Primary.Alpha(.12).Over(t.Background)), s.BorderColor(t.Primary))
			}
			return s.Of(s.Background(t.Background), s.BorderColor(s.Transparent), s.Hover(s.Background(t.MutedBackground)))
		})).AccessSelected(selected).Label(item.name).OnClick(func() { queue.Select(item.id) }).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
				icon := lucide.ArrowUp()
				if item.response {
					icon = lucide.ArrowDown()
				}
				ui.Icon(icon).Style(s.Width(14), s.Height(14), s.NoShrink(true), s.TextColor(func() s.Color {
					if item.response {
						return theme.Get().Info
					}
					return theme.Get().Success
				}))
				ui.Text(item.url).Style(s.SingleLine(true), s.Grow(1), s.Basis(0), s.MinWidth(0), apptheme.FontSize(12), s.TextColor(func() s.Color { return theme.Get().Text }))
			})
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
				muted := s.TextColor(func() s.Color { return theme.Get().Muted })
				ui.Text(item.rule).Style(s.SingleLine(true), s.Grow(1), s.Basis(0), s.MinWidth(0), apptheme.FontSize(11), muted)
				ui.Text(func() string { return logic.FormatElapsedMicros(v.now.Get().UnixMicro() - item.start) }).Style(s.NoShrink(true), apptheme.FontSize(11), muted)
			})
		})
	}).Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0))
}

func (v *View) queueStatus(theme nui.Theme) {
	queue := v.Data.BreakpointQueue
	full := func() bool {
		queue.Observe()
		return queue.CapacityWarning || len(queue.Items) >= breakpointservice.MaxPausedExchanges
	}
	ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(4, 6), s.Gap(4), s.Align(s.Center), s.BorderWidth(1, 0, 0, 0), s.BorderColor(func() s.Color { return theme.Get().Border })).Children(func() {
		count := ui.Text(func() string { queue.Observe(); return locales.BreakpointsWaiting(strconv.Itoa(len(queue.Items))) }).Style(s.SingleLine(true), s.Grow(1), s.Basis(0), s.MinWidth(0), apptheme.FontSize(11), s.TextColor(func() s.Color {
			if full() {
				return theme.Get().Warning
			}
			return theme.Get().Muted
		}))
		nui.Tooltip(theme, count, locales.BreakpointsQueueFull, func() nui.TooltipOptions { return nui.TooltipOptions{Disabled: !full()} })
		bulk := func(label func() string, color nui.Color, action breakpointservice.Action) {
			nui.Button(theme, label, func() nui.ButtonOptions {
				queue.Observe()
				return nui.ButtonOptions{Size: nui.XS, Variant: nui.Ghost, Color: color, Disabled: len(queue.Items) == 0 || queue.BulkBusy}
			}).Style(s.NoShrink(true)).OnClick(func() { queue.ResolveAll(action, nil) })
		}
		bulk(locales.BreakpointsExecuteAll, nui.Primary, breakpointservice.Execute)
		bulk(locales.BreakpointsAbortAll, nui.Error, breakpointservice.Abort)
	})
}

func field[T comparable](d *store.BreakpointMessageDraft, value *T) *ui.Signal[T] {
	return widgets.EditValue(func() T { d.Observe(); return *value }, func(next T) { *value = next; d.Edited() })
}

func (v *View) editor(theme nui.Theme, d *store.BreakpointMessageDraft) {
	c := ui.Current()
	queue := v.Data.BreakpointQueue
	busy := func() bool { d.Observe(); queue.Observe(); return d.Resolving || queue.BulkBusy }
	request := d.Original.Phase == breakpointservice.Request
	ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Align(s.Center), s.Gap(6), s.Padding(4, 8), s.Background(func() s.Color { return theme.Get().MutedBackground }), s.BorderWidth(0, 0, 1, 0), s.BorderColor(func() s.Color { return theme.Get().Border })).Children(func() {
		widgets.RequestLineBox(theme).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Height(func() float32 { return max(32, apptheme.TextSize(c, 14)*1.5+8) })).Children(func() {
			if request {
				widgets.MethodSelect(theme, field(d, &d.Method), methodOptions(d.Original.Method), func() bool { return busy() || d.Original.Method == "HEAD" })
				v.target(theme, d, busy)
			} else {
				ui.Box().Style(s.Width(80), s.NoShrink(true), s.Height(s.Fill), s.Background(func() s.Color { return theme.Get().MutedBackground }), s.BorderWidth(0, 1, 0, 0), s.BorderColor(func() s.Color { return theme.Get().Border })).Children(func() {
					nui.Select(theme, field(d, &d.StatusCode), statusOptions(d.Original.StatusCode), func() nui.SelectOptions {
						return nui.SelectOptions{Label: locales.DetailStatusCode(), Size: nui.SM, Variant: nui.Ghost, Color: nui.Neutral, Disabled: busy(),
							Decoration: nui.Decoration{Slots: nui.Slots{nui.Root: s.Of(s.Radius(0), s.FontSize(apptheme.TextSize(c, 13)), s.FontWeight(600), s.TextColor(theme.Get().Text))}}}
					}).Style(s.Width(s.Fill), s.Height(s.Fill))
				})
				ui.Box().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Padding(0, 8)).Children(func() { highlightedURL(theme, d.Original.URL) })
			}
			if d.Original.OriginalURL != d.Original.URL {
				nui.Badge(theme, locales.BreakpointsRewritten, nui.BadgeOptions{Color: nui.Info, Variant: nui.Soft, Size: nui.XS}).Style(s.NoShrink(true))
			}
		})
		decide := func(label func() string, action breakpointservice.Action, icon *ui.SVG, color nui.Color, variant nui.Variant) ui.Element {
			return nui.Button(theme, label, func() nui.ButtonOptions {
				return nui.ButtonOptions{Size: nui.SM, Leading: icon, Color: color, Variant: variant, Disabled: busy(), Loading: action == breakpointservice.Execute && d.Resolving}
			}).Style(s.NoShrink(true)).OnClick(func() {
				if queue.Selected() == d {
					queue.Resolve(action)
				}
			})
		}
		decide(locales.BreakpointsExecute, breakpointservice.Execute, lucide.Play(), nui.Primary, nui.Solid)
		skip := decide(locales.BreakpointsExecuteSkip, breakpointservice.ExecuteSkipRemaining, nil, nui.Neutral, nui.Outline)
		nui.Tooltip(theme, skip, locales.BreakpointsExecuteSkipHint, nui.TooltipOptions{})
		decide(locales.BreakpointsAbort, breakpointservice.Abort, lucide.Ban(), nui.Error, nui.Outline)
	})
	for _, message := range []func() string{func() string { d.Observe(); return d.Error }, func() string { queue.Observe(); return queue.Error }} {
		ui.Show(func() bool { return message() != "" }, func() {
			nui.Alert(theme, func() nui.AlertOptions { return nui.AlertOptions{Description: message(), Color: nui.Error} }).Style(s.Width(s.Fill), s.NoShrink(true))
		})
	}
	headerTitle, headerTab, bodyTitle := locales.RewriteRulesRequestHeaders, locales.DetailRequestHeaders, locales.DetailRequestBody
	if !request {
		headerTitle, headerTab, bodyTitle = locales.RewriteRulesResponseHeaders, locales.DetailResponseHeaders, locales.DetailResponseBody
	}
	widgets.TabStrip(theme, v.tab, func() []nui.TabItem {
		d.Observe()
		body := bodyTitle()
		if bodyMarked(d) {
			body += " •"
		}
		tabs := []nui.TabItem{{ID: "headers", Label: fmt.Sprintf("%s(%d)", headerTab(), len(d.HeaderRows))}, {ID: "body", Label: body}}
		if request {
			return append([]nui.TabItem{{ID: "query", Label: fmt.Sprintf("%s(%d)", locales.DetailQuery(), len(d.QueryRows))}}, tabs...)
		}
		return append(tabs, nui.TabItem{ID: "original", Label: locales.BreakpointsOriginalRequest()})
	}, widgets.TabStripOptions{})
	ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Disabled(busy).Children(func() {
		ui.DynamicOn(v.tab.Get, func(tab string) {
			switch tab {
			case "query":
				v.query(theme, d)
			case "headers":
				v.headers(theme, d, headerTitle)
			case "body":
				v.body(theme, d, busy)
			case "original":
				v.originalRequest(theme, d)
			}
		})
	})
	ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(4, 8), s.Gap(6), s.Align(s.Center), s.BorderWidth(1, 0, 0, 0), s.BorderColor(func() s.Color { return theme.Get().Border })).Children(func() {
		ui.Box().Style(s.Width(6), s.Height(6), s.NoShrink(true), s.Radius(3), s.Background(func() s.Color { return theme.Get().Success }))
		ui.Text(func() string {
			return fmt.Sprintf("%s · %s (%d/%d) · %s", locales.BreakpointsPaused(), d.Original.RuleName, d.Original.RuleIndex, d.Original.RuleCount, d.Original.Protocol)
		}).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.SingleLine(true), apptheme.FontSize(12), s.TextColor(func() s.Color { return theme.Get().Muted }))
		if strings.HasPrefix(d.Original.Protocol, "HTTP/1") {
			iconAction(theme, lucide.Info(), locales.BreakpointsHTTP1Note, nil, nil)
		}
		iconAction(theme, lucide.RotateCcw(), locales.BreakpointsRestore, func() bool { return busy() || !d.HasChanges() }, func() { v.ResetBody(); d.Restore() })
	})
}

func highlightedURL(theme nui.Theme, raw string) {
	parsed := logic.ParseHighlightedURL(raw)
	ui.Spans(func() []ui.Span {
		t := theme.Get()
		colors := apptheme.URLPalette(t.Dark)
		span := func(text string, color s.Color) ui.Span {
			return ui.Span{Text: text, Style: s.TextColor(color)}
		}
		spans := []ui.Span{span(parsed.Scheme, t.Muted), span(parsed.Host, colors.Host), span(parsed.Path, colors.Path)}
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
		return spans
	}).Selectable().Style(apptheme.FontSize(13), s.SingleLine(true), s.Width(s.Fill), s.MinWidth(0))
}

func iconAction(theme nui.Theme, icon *ui.SVG, label func() string, disabled func() bool, run func()) {
	b := nui.Button(theme, "", func() nui.ButtonOptions {
		return nui.ButtonOptions{Variant: nui.Ghost, Color: nui.Neutral, Size: nui.XS, Square: true, Leading: icon, AccessibleLabel: label(), Disabled: disabled != nil && disabled()}
	})
	if run != nil {
		b.OnClick(run)
	}
	nui.Tooltip(theme, b, label, nui.TooltipOptions{})
}

func (v *View) originalRequest(theme nui.Theme, d *store.BreakpointMessageDraft) {
	widgets.PaneTitle(theme, locales.BreakpointsOriginalRequest, nil)
	ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(12), s.Gap(12)).Children(func() {
			line := func(label func() string, value string) {
				ui.Column().Style(s.Width(s.Fill), s.Gap(3)).Children(func() {
					ui.Text(label).Style(apptheme.FontSize(12), s.TextColor(func() s.Color { return theme.Get().Muted }))
					ui.Text(value).Selectable().Style(s.Width(s.Fill), apptheme.FontSize(14), s.TextColor(func() s.Color { return theme.Get().Text }))
				})
			}
			o := d.Original
			ui.DynamicOn(func() [2]string {
				d.Observe()
				return [2]string{d.Original.OriginalMethod, d.Original.Method}
			}, func(methods [2]string) {
				if methods[0] != "" && methods[0] != methods[1] {
					line(locales.BreakpointsOriginalMethod, methods[0])
					line(locales.BreakpointsFinalMethod, methods[1])
				} else {
					line(locales.DetailMethod, methods[1])
				}
			})
			line(locales.BreakpointsOriginalURL, o.OriginalURL)
			line(locales.BreakpointsFinalURL, o.URL)
			line(locales.DetailProtocol, o.Protocol)
			line(locales.BreakpointsRule, fmt.Sprintf("%s (%d/%d)", o.RuleName, o.RuleIndex, o.RuleCount))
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
func (v *View) target(theme nui.Theme, d *store.BreakpointMessageDraft, busy func() bool) {
	origin := requestOrigin(d.Original.URL)
	target := widgets.EditValue(func() string { d.Observe(); return d.Target }, func(next string) { d.Target = next; d.SyncTarget(); d.Edited() })
	ui.Row().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Height(s.Fill), s.Align(s.Center), s.Padding(0, 8)).Children(func() {
		ui.Text(origin).Selectable().Style(s.SingleLine(true), s.Shrink(1), s.MinWidth(0), apptheme.FontSize(13), s.TextColor(func() s.Color { return theme.Get().Muted }))
		ui.Box().Style(s.Grow(1), s.Basis(0), s.MinWidth(80)).Children(func() {
			font := apptheme.FontSize(13)
			nui.Input(theme, target, func() nui.InputOptions {
				return nui.InputOptions{Label: locales.BreakpointsTarget(), Placeholder: locales.BreakpointsTargetPlaceholder(), Variant: nui.None, Size: nui.SM, Disabled: busy(),
					Decoration: nui.Decoration{Slots: nui.Slots{nui.Root: s.Padding(0), nui.Editor: font}}}
			}).TextRanges(func() []ui.TextRange { return widgets.TargetTextRanges(origin, target.Get(), theme.Get()) }).Style(s.Width(s.Fill))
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

func (v *View) query(theme nui.Theme, d *store.BreakpointMessageDraft) {
	changed := func() { d.SyncTarget(); d.Edited() }
	widgets.PaneTitle(theme, locales.DetailQueryList, func() {
		iconAction(theme, lucide.Plus(), locales.CommonAdd, nil, func() { d.AddQuery(); changed() })
		iconAction(theme, lucide.Trash(), locales.CommonClear, func() bool { d.Observe(); return len(d.QueryRows) == 0 }, func() { d.QueryRows = nil; changed() })
		iconAction(theme, lucide.RotateCcw(), locales.BreakpointsRestoreTab, func() bool { d.Observe(); return !d.QueryChanged() }, func() { d.RestoreQuery(); changed() })
	})
	widgets.EditableRows(theme, func() widgets.EditableRowsOptions {
		d.Observe()
		return widgets.EditableRowsOptions{Rows: len(d.QueryRows), RowKey: func(i int) any { return d.QueryRows[i].RowID },
			Enabled: func(i int) *bool { return &d.QueryRows[i].Enabled }, Key: func(i int) *string { return &d.QueryRows[i].Key }, Value: func(i int) *string { return &d.QueryRows[i].Value },
			Changed: func(int) { changed() }, Remove: func(i int) { d.QueryRows = slices.Delete(slices.Clone(d.QueryRows), i, i+1); changed() },
			KeyPlaceholder: locales.WorkspaceHttpRequestQueryKeyPlaceholder(), ValuePlaceholder: locales.WorkspaceHttpRequestQueryValuePlaceholder()}
	})
}

func (v *View) headers(theme nui.Theme, d *store.BreakpointMessageDraft, title func() string) {
	widgets.PaneTitle(theme, title, func() {
		iconAction(theme, lucide.Plus(), locales.CommonAdd, nil, func() { d.HeaderRows = append(d.HeaderRows, logic.EditableRow{Enabled: true}); d.Edited() })
		iconAction(theme, lucide.Trash(), locales.CommonClear, func() bool { d.Observe(); return len(d.HeaderRows) == 0 }, func() { d.HeaderRows = nil; d.Edited() })
		iconAction(theme, lucide.RotateCcw(), locales.BreakpointsRestoreTab, func() bool { d.Observe(); return !d.HeadersChanged() }, func() { d.RestoreHeaders(); d.Edited() })
	})
	widgets.EditableRows(theme, func() widgets.EditableRowsOptions {
		d.Observe()
		return widgets.EditableRowsOptions{Rows: len(d.HeaderRows), Enabled: func(i int) *bool { return &d.HeaderRows[i].Enabled }, Key: func(i int) *string { return &d.HeaderRows[i].Key }, Value: func(i int) *string { return &d.HeaderRows[i].Value },
			Changed: func(int) { d.Edited() }, Remove: func(i int) { d.HeaderRows = slices.Delete(slices.Clone(d.HeaderRows), i, i+1); d.Edited() },
			ValidateName: func(name string) bool { return validHeaderName(name, d.Original.Protocol) }}
	})
}

func validHeaderName(name, protocol string) bool {
	if !httpguts.ValidHeaderFieldName(name) {
		return false
	}
	if strings.HasPrefix(protocol, "HTTP/2") {
		switch strings.ToLower(name) {
		case "connection", "keep-alive", "proxy-connection", "upgrade":
			return false
		}
	}
	return true
}

// The text buffer belongs to this pause and survives changes of type.
// A revert or a newly locked status discards its undo history.
func (v *View) body(theme nui.Theme, d *store.BreakpointMessageDraft, busy func() bool) {
	type bodyState struct {
		revision                  uint64
		kind                      breakpointservice.BodyKind
		locked, bodyless, loading bool
	}
	state := ui.NewMemo(func() bodyState {
		d.Observe()
		return bodyState{d.BodyRevision, d.BodyType, d.BodyLocked(), d.Bodyless(), d.BodyLoading}
	})
	widgets.PaneToolbar(func() {
		ui.Text(locales.WorkspaceHttpRequestBodyType).Style(s.Shrink(1), s.MinWidth(0), s.SingleLine(true), apptheme.FontSize(14), s.TextColor(func() s.Color { return theme.Get().Muted }))
		nui.Select(theme, field(d, &d.BodyType), func() []nui.Option[breakpointservice.BodyKind] {
			return []nui.Option[breakpointservice.BodyKind]{
				{Value: breakpointservice.BodyNone, Label: locales.WorkspaceHttpRequestBodyTypeNone()},
				{Value: breakpointservice.BodyText, Label: locales.WorkspaceHttpRequestBodyTypeText()},
				{Value: breakpointservice.BodyFile, Label: locales.WorkspaceHttpRequestBodyTypeFile()},
			}
		}, func() nui.SelectOptions {
			return nui.SelectOptions{Label: locales.WorkspaceHttpRequestBodyType(), Size: nui.XS, Disabled: busy() || state.Get().locked || state.Get().loading}
		}).Style(s.Width(150), s.Shrink(1), s.MinWidth(0))
	}, func() {
		ui.DynamicOn(state.Get, func(b bodyState) {
			if b.kind == breakpointservice.BodyText && !b.locked && !b.loading {
				widgets.WordWrapButton(theme, v.bodyEditor(d))
			}
		})
	})
	ui.DynamicOn(state.Get, func(b bodyState) {
		centered := func(icon *ui.SVG, title func() string) {
			ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				widgets.EmptyState(theme, func() nui.EmptyOptions { return nui.EmptyOptions{Icon: icon, Title: title()} })
			})
		}
		switch {
		case b.bodyless:
			centered(lucide.File(), locales.BreakpointsBodyless)
		case b.locked:
			centered(lucide.Lock(), func() string {
				if d.Original.Body.Availability == "streaming" {
					return locales.BreakpointsStreamingBody()
				}
				return locales.BreakpointsReadOnlyBody(logic.BreakpointBodyReason(d.Original.Body.Reason))
			})
		case b.loading:
			centered(nil, locales.RewriteRulesLoading)
		case b.kind == breakpointservice.BodyNone:
			centered(lucide.CircleSlash(), locales.BreakpointsNoBody)
		case b.kind == breakpointservice.BodyText:
			code := v.bodyEditor(d)
			ui.Watch(func() string { d.Observe(); return draftContentType(d) }, func(contentType, _ string) { code.SetLanguage(codeLanguage(v.codePlain, contentType)) })
			widgets.PaneContent(func() { code.Build(theme, v.Data.Settings.CodeFont) })
		default:
			widgets.PaneContent(func() { v.fileBody(theme, d, busy) })
		}
	})
}

func (v *View) bodyEditor(d *store.BreakpointMessageDraft) *widgets.CodeView {
	if v.code != nil {
		return v.code
	}
	v.codePlain = widgets.RequiresPlainText(d.BodyText)
	code := widgets.NewCodeViewWithWrap(codeLanguage(v.codePlain, draftContentType(d)), false, !v.codePlain)
	v.code = code
	code.SetText(d.BodyText)
	code.OnChange = func(text string) {
		if v.code == code && v.Data.BreakpointQueue.Selected() == d {
			d.BodyText, d.BodyEdited = text, true
			v.configureCode(text, draftContentType(d))
			d.Edited()
		}
	}
	return code
}

func (v *View) fileBody(theme nui.Theme, d *store.BreakpointMessageDraft, busy func() bool) {
	var summary func()
	if d.InitialBodyType() == breakpointservice.BodyFile {
		body := d.Original.Body
		summary = func() {
			muted := s.TextColor(func() s.Color { return theme.Get().Muted })
			ui.Icon(lucide.FileBox()).Style(s.Width(28), s.Height(28), muted)
			ui.Text(locales.BreakpointsOriginalBody).Style(apptheme.FontSize(14), s.FontWeight(700), s.TextColor(func() s.Color { return theme.Get().Text }))
			ui.Text(func() string { return locales.DetailMessageSize() + ": " + logic.FormatFileSize(body.Size) }).Selectable().Style(apptheme.FontSize(12), muted)
			if body.ContentType != "" {
				ui.Text("Content-Type: "+body.ContentType).Selectable().Style(apptheme.FontSize(12), muted)
			}
		}
	}
	widgets.FileDropArea(theme, func() widgets.FileDropOptions {
		d.Observe()
		options := widgets.FileDropOptions{File: d.BodyFile, Summary: summary}
		if !busy() {
			options.OnChoose = func() { v.chooseFile(d, "") }
			options.OnDrop = func(paths []string) {
				if len(paths) > 0 && strings.TrimSpace(paths[0]) != "" {
					v.chooseFile(d, strings.TrimSpace(paths[0]))
				} else {
					v.Notifier.Error(locales.WorkspaceHttpRequestFilePathUnresolved())
				}
			}
			options.OnClear = func() { v.Data.Runtime.Jobs.Cancel("breakpoint-window:file"); d.ClearFile() }
		}
		return options
	})
}

// chooseFile picks a file when path is empty, then resolves it in the
// background. The result applies only to the same selected draft with no
// later choice, clear, or revert.
func (v *View) chooseFile(d *store.BreakpointMessageDraft, path string) {
	if v.Data.BreakpointQueue.Selected() != d || d.Resolving || v.Data.BreakpointQueue.BulkBusy || v.ResolveFile == nil || path == "" && v.PickFile == nil {
		return
	}
	fresh, queue := d.BeginFileChoice(), v.Data.BreakpointQueue
	pick, resolve := v.PickFile, v.ResolveFile
	runtime.Run(v.Data.Runtime.Jobs, "breakpoint-window:file", func(ctx context.Context) (*logic.RequestFileValue, error) {
		if path == "" {
			picked, err := pick()
			if err != nil || strings.TrimSpace(picked) == "" {
				return nil, err
			}
			path = picked
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return resolve(path)
	}, func(file *logic.RequestFileValue, err error) {
		if queue.Selected() != d || !fresh() || d.BodyLocked() || d.BodyType != breakpointservice.BodyFile || d.Resolving || queue.BulkBusy {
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
		d.Edited()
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
	wasPlain := v.codePlain
	v.codePlain = widgets.RequiresPlainText(text)
	v.code.SetLanguage(codeLanguage(v.codePlain, contentType))
	if v.codePlain || wasPlain {
		v.code.SetWordWrap(!v.codePlain)
	}
}

func (v *View) dialog(theme nui.Theme) {
	q := v.Data.BreakpointQueue
	busy := func() bool { q.Observe(); return q.BulkBusy }
	nui.Modal(theme, v.prompt, func() nui.ModalOptions {
		return nui.ModalOptions{Title: locales.BreakpointsExecutor(), Width: nui.Set[float32](560), Dismissible: nui.Set(false), CloseButton: nui.Set(false), Footer: func(palette nui.Theme) {
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
				nui.Button(palette, locales.CommonCancel, func() nui.ButtonOptions { return nui.ButtonOptions{Variant: nui.Ghost, Disabled: busy()} }).OnClick(func() { v.finishPrompt(false) })
				for _, action := range []breakpointservice.Action{breakpointservice.Execute, breakpointservice.Abort} {
					label, color := locales.BreakpointsExecuteAll, nui.Primary
					if action == breakpointservice.Abort {
						label, color = locales.BreakpointsAbortAll, nui.Error
					}
					nui.Button(palette, label, func() nui.ButtonOptions { return nui.ButtonOptions{Color: color, Disabled: busy()} }).OnClick(func() {
						q.ResolveAll(action, func(ok bool) {
							if ok && v.PromptPending() {
								v.finishPrompt(true)
							}
						})
					})
				}
			})
		}}
	}, func(palette nui.Theme) {
		ui.Text(func() string {
			v.prompt.Get()
			if v.quit != nil {
				return locales.BreakpointsQuitPrompt()
			}
			return locales.BreakpointsClosePrompt()
		}).Style(s.Width(s.Fill), s.TextColor(func() s.Color { return palette.Get().Text }), apptheme.FontSize(14))
		ui.Show(func() bool { q.Observe(); return q.Error != "" }, func() {
			nui.Alert(palette, func() nui.AlertOptions { q.Observe(); return nui.AlertOptions{Description: q.Error, Color: nui.Error} })
		})
	})
}

func (v *View) finishPrompt(proceed bool) {
	if !v.prompt.Peek() {
		return
	}
	v.prompt.Set(false)
	done := v.quit
	v.quit = nil
	if done != nil {
		done(proceed)
	} else if proceed && v.Close != nil {
		v.Close()
	}
}
