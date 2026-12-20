package inspect

import (
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/logic"
	apptheme "github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	"github.com/josexy/flowlens/locales"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

type windowLayout struct {
	stacked        *ui.Signal[bool]
	share          *ui.Signal[float32]
	responseChosen bool
}

// Window displays one fixed source. Only the window frame offers Close.
type Window struct {
	Frame        widgets.WindowFrame
	panel        *Panel
	expired      *ui.Signal[bool]
	history      bool
	number, host string
}

// NewWindow copies the active tabs once. Editors, signals, selections and
// stream positions always belong to the new panel.
func NewWindow(data DetailSource, deps Dependencies, main *Panel, entry *logic.TrafficEntry, history bool) *Window {
	p := NewPanel(data, deps)
	p.window = &windowLayout{stacked: ui.NewSignal(false), share: ui.NewSignal(float32(defaultSplit))}
	if main != nil && main.entryID == entry.ID && main.retained == nil {
		if selected := main.data.SelectedEntry(); selected != nil && selected.ID == entry.ID {
			p.requestTab, p.responseTab = main.requestTab, main.responseTab
			p.window.responseChosen = true
			p.requestBody.active, p.requestBody.tabs = main.requestBody.active, main.requestBody.tabs
			p.responseBody.active, p.responseBody.tabs = main.responseBody.active, main.responseBody.tabs
			for side := range p.rpcTab {
				p.rpcTab[side].Set(main.rpcTab[side].Peek())
			}
		}
	}
	return &Window{panel: p, expired: ui.NewSignal(false), history: history, number: strconv.FormatUint(entry.ID, 10), host: logic.TrafficCellPreview(logic.TrafficTarget(entry))}
}

func (w *Window) Title() string {
	if w.expired.Get() {
		return locales.DetailWindowExpired() + " - FlowLens"
	}
	source := locales.MenuCapture()
	if w.history {
		source = locales.HistoryTitle()
	}
	return source + " #" + w.number + " · " + w.host + " - FlowLens"
}

// Release stops all preview work, including when the window is minimized.
func (w *Window) Release() {
	if w.expired.Peek() {
		return
	}
	w.host = ""
	w.expired.Set(true)
	w.panel.Release()
}

func (w *Window) Build() {
	p := w.panel
	theme := apptheme.Begin(func() nui.AppConfig { return p.deps.Settings.Theme().Config })
	w.Frame.BuildPage(theme, func(controls nui.Theme) {
		ui.Show(w.expired, func() {
			ui.Dynamic(func() { emptyState(theme, lucide.Clock3(), locales.DetailWindowExpired()) })
		}, func() {
			entry := ui.NewMemo(func() *logic.TrafficEntry {
				p.data.ObserveDetail()
				return p.data.SelectedEntry()
			})
			ui.Show(func() bool { return entry.Get() != nil }, func() { w.summary(controls, entry.Get) })
			ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
				ui.Show(func() bool {
					p.data.ObserveDetail()
					return p.data.SelectedEntry() != nil || p.data.PendingEntry() != nil
				}, func() {
					p.buildContent(controls)
				}, func() {
					ui.Dynamic(func() { emptyState(theme, lucide.CircleAlert(), locales.DetailWindowLoadFailed()) })
				})
			})
		})
	}).Key("traffic-detail-window")
	p.deps.Notifier.Show(theme)
}

func windowAddress(e *logic.TrafficEntry) string {
	if logic.IsRawTCP(e) || e.URL == "" {
		return logic.TrafficTarget(e)
	}
	return e.URL
}

func (w *Window) summary(theme nui.Theme, read func() *logic.TrafficEntry) {
	layout := w.panel.window
	ui.Row().Key("detail-summary").Style(s.Width(s.Fill), s.NoShrink(true), s.Align(s.Center), s.Gap(10), s.Padding(8, 10, 6, 10)).Children(func() {
		ui.Row().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.MinHeight(30), s.Align(s.Center), s.Gap(8), s.Padding(0, 2, 0, 6),
			s.BorderWidth(1), theme.Style(func(t nui.Tokens) s.Attr {
				return s.Of(s.Background(t.Background), s.BorderColor(t.Border), s.Radius(t.Radius))
			})).Children(func() {
			method := ui.NewMemo(func() string {
				e := read()
				if logic.IsRawTCP(e) {
					return logic.TrafficTypeLabel(e)
				}
				return logic.TrafficMethodLabel(e)
			})
			ui.Dynamic(func() {
				label, tk := method.Get(), theme.Get()
				base := apptheme.MethodColor(label)
				text := base
				if tk.Dark {
					text = base.Mix(tk.Text, .37)
				}
				summaryChip(logic.TrafficCellPreview(label), text, base.Alpha(.13))
			})
			ui.Text(func() string { return logic.TrafficCellPreview(windowAddress(read())) }).Key("detail-address").Selectable().Style(s.SingleLine(true), s.Grow(1), s.Basis(0), s.MinWidth(0), apptheme.FontSize(14), s.TextColor(func() s.Color { return theme.Get().Text }))
			ui.Dynamic(func() {
				iconButton(theme, "copy-address", lucide.Copy(), locales.ToolbarCopyAddress(), false, func() {
					if e := w.panel.data.SelectedEntry(); e != nil {
						w.panel.copyText(windowAddress(e), locales.ToolbarCopied())
					}
				})
			})
		})
		ui.Show(func() bool { return !logic.IsRawTCP(read()) }, func() {
			metric := s.Of(s.SingleLine(true), s.NoShrink(true), apptheme.FontSize(13), s.TextColor(func() s.Color { return theme.Get().Muted }))
			el := ui.Text(func() string { return logic.TrafficDurationLabel(read()) }).Style(metric)
			nui.Tooltip(theme, el, locales.TrafficDuration, nui.TooltipOptions{})
			el = ui.Text(func() string { return logic.TrafficSizeLabel(read()) }).Style(metric)
			nui.Tooltip(theme, el, locales.TrafficSize, nui.TooltipOptions{})
			label := func() string {
				if layout.stacked.Get() {
					return locales.DetailWindowSideBySide()
				}
				return locales.DetailWindowStack()
			}
			button := nui.Button(theme, "", func() nui.ButtonOptions {
				icon := lucide.Rows2()
				if layout.stacked.Get() {
					icon = lucide.Columns2()
				}
				return nui.ButtonOptions{Variant: nui.Ghost, Color: nui.Neutral, Size: nui.SM, Square: true, Leading: icon, AccessibleLabel: label()}
			}).Key("detail-window-layout").OnClick(func() { layout.stacked.Set(!layout.stacked.Peek()) })
			nui.Tooltip(theme, button, label, nui.TooltipOptions{})
		})
	})
}
