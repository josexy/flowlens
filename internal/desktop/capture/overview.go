package capture

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/logic"
	"github.com/josexy/flowlens/internal/desktop/store"
	apptheme "github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	settings "github.com/josexy/flowlens/internal/services/setting_service"
	"github.com/josexy/flowlens/locales"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

// Only the leading pane changes lifetime. The table, its drop target and
// the open detail readers survive every overview layout change.
func (w *Workspace) overviewAndTable(theme nui.Theme, table *Table, build func()) {
	prefs := w.Data.Settings
	visible := ui.NewMemo(func() bool { o := prefs.TrafficOverview(); return o.Distribution || o.Timeline })
	area := ui.Box().Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0))
	size := overviewSize(area, &table.overviewArea)
	area.Children(func() {
		height := ui.NewSignal(float32(settings.DefaultOverviewHeight))
		// Splitter normalizes its signal to the current limits. Reapply the
		// saved preference when space returns, without saving the clamped size.
		ui.Watch(func() [2]float32 { return [2]float32{prefs.TrafficOverview().Height, size.Get().Height} }, func(h, _ [2]float32) { height.Set(h[0]) })
		nui.Splitter(theme, height, func() nui.SplitterOptions {
			hidden := !visible.Get()
			maxHeight := float32(settings.MaxOverviewHeight)
			if h := size.Get().Height; h > 0 {
				maxHeight = min(maxHeight, h/2)
			}
			leading := s.When(hidden, s.Height(0), s.MarginBottom(-1))
			return nui.SplitterOptions{Label: locales.OverviewHeight(), Vertical: true, Disabled: hidden, Min: nui.Set(min(float32(settings.MinOverviewHeight), maxHeight)), Max: nui.Set(maxHeight),
				OnChange: prefs.SetOverviewHeight, Decoration: nui.Decoration{Slots: nui.Slots{
					nui.Leading: leading, nui.SeparatorSlot: s.Invisible(hidden), nui.Indicator: s.Invisible(hidden),
				}}}
		}, func() {
			ui.Show(visible, func() {
				share := ui.NewSignal(float32(50))
				ui.Watch(func() [2]float32 {
					return [2]float32{prefs.TrafficDetailSplit(settings.TrafficOverviewSplit, 50), size.Get().Width}
				}, func(x, _ [2]float32) { share.Set(x[0]) })
				widgets.PercentSplitter(theme, share, widgets.SplitOptions{
					Label: locales.OverviewShare,
					Limits: func() (float32, float32) {
						width := max(1, size.Get().Width-1)
						low := max(float32(settings.MinDistributionShare), min(50, 28000/width))
						return low, 100 - low
					},
					HideFirst:  func() bool { return !prefs.TrafficOverview().Distribution },
					HideSecond: func() bool { return !prefs.TrafficOverview().Timeline },
					OnChange:   func(p float32) { prefs.SetTrafficDetailSplit(settings.TrafficOverviewSplit, p) },
				}, func() { w.buildOverview(theme, table, store.DistributionPanel) },
					func() { w.buildOverview(theme, table, store.TimelinePanel) }).Style(s.Width(s.Fill), s.Height(s.Fill))
			})
		}, func() {
			target := ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0)).Children(build)
			w.dropTarget(theme, target)
		}).Style(s.Width(s.Fill), s.Height(s.Fill))
	})
}

// Element.Size starts at zero on every mount. Use the previous measurement
// for the first layout only, before the new panel and its legend are sized.
func overviewSize(el ui.Element, last *ui.Size) ui.Reader[ui.Size] {
	size := el.Size()
	initial := *last
	ui.OnCleanup(func() {
		if measured := size.Peek(); measured.Width > 0 && measured.Height > 0 {
			*last = measured
		}
	})
	if initial == (ui.Size{}) {
		return size
	}
	return ui.NewMemo(func() ui.Size {
		if measured := size.Get(); measured != (ui.Size{}) {
			return measured
		}
		return initial
	})
}

func (w *Workspace) buildOverview(theme nui.Theme, table *Table, kind store.OverviewPanel) {
	timeline := kind == store.TimelinePanel
	title, closeLabel, icon := locales.OverviewDistribution, locales.OverviewCloseDistribution, lucide.Waypoints()
	if timeline {
		title, closeLabel, icon = locales.OverviewTimeline, locales.OverviewCloseTimeline, lucide.ChartNoAxesColumn()
	}
	panel := ui.Column().Key(kind).Role(ui.RoleGroup).Label(title).Style(s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0), s.Padding(4, 10, 6, 10), s.Overflow(s.Clip), s.Background(func() s.Color { return theme.Get().Background }))
	snapshot := &table.overviewSnapshots[kind]
	size := overviewSize(panel, &snapshot.panel)
	v := w.observeOverview(table, kind, size)
	var chart *nui.ChartState
	if timeline {
		chart = v.bindActivity()
		last := table.activityRange.Peek()
		ui.Watch(table.activityRange.Get, func(now, _ time.Duration) {
			if last != now {
				table.source.Filter().SetTimeSelection(logic.TimelineSpan{})
			}
			last = now
		})
	}
	inlineLegend := func() bool { return size.Get().Width >= apptheme.TextSize(v.c, 550) }
	panel.Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.MinHeight(30), s.NoShrink(true), s.Align(s.Center), s.Gap(5)).Children(func() {
			ui.Icon(icon).Style(s.Width(16), s.Height(16), s.NoShrink(true), s.TextColor(func() s.Color { return theme.Get().Primary }))
			titleEl := ui.Text(title).Style(s.MinWidth(0), s.Shrink(1), s.SingleLine(true), apptheme.FontSize(13), s.FontWeight(600), s.TextColor(func() s.Color { return theme.Get().Text }))
			if timeline {
				nui.Tooltip(theme, titleEl, title, nui.TooltipOptions{})
				badge := ui.Box().Focusable().Label(v.scope).FocusRing(true).Style(s.NoShrink(true), s.Padding(1, 5), s.Radius(4), s.Background(func() s.Color { return theme.Get().Elevated }))
				badge.Children(func() {
					ui.Text(v.count).Style(s.SingleLine(true), apptheme.FontSize(11), s.TextColor(func() s.Color { return theme.Get().Muted }))
				})
				nui.Tooltip(theme, badge, v.scope, nui.TooltipOptions{})
				ui.Show(inlineLegend, func() { v.activityLegend(theme, chart) }, func() { ui.Box().Style(s.Grow(1)) })
				v.clearIntervalButton(theme)
				ui.Box().Style(s.Width(func() float32 {
					if size.Get().Width < 440 {
						return 88
					}
					return 110
				}), s.NoShrink(true)).Children(func() {
					nui.Select(theme, table.activityRange, activityRanges, func() nui.SelectOptions { return nui.SelectOptions{Label: locales.OverviewRange(), Size: nui.XS} })
				})
			} else {
				nui.Tooltip(theme, titleEl.Focusable().FocusRing(true), func() string { return title() + "\n" + v.scope() }, nui.TooltipOptions{})
				ui.Box().Style(s.Grow(1))
			}
			closeButton := nui.Button(theme, "", func() nui.ButtonOptions {
				return nui.ButtonOptions{Variant: nui.Ghost, Color: nui.Neutral, Size: nui.XS, Square: true, Leading: lucide.ChevronUp(), AccessibleLabel: closeLabel()}
			}).OnClick(func() {
				if w.Host.FocusOverviewToggle != nil {
					w.Host.FocusOverviewToggle(kind)
				}
				w.Data.Settings.ToggleOverview(kind)
			})
			nui.Tooltip(theme, closeButton, closeLabel, nui.TooltipOptions{})
		})
		if timeline {
			ui.Show(func() bool { return !inlineLegend() }, func() {
				ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.MinHeight(20)).Children(func() { v.activityLegend(theme, chart) })
			})
		}
		// Measure the body even while it shows a message. The chart needs
		// its full height on the first frame after an empty filter result.
		body := ui.Box().Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0), s.Overflow(s.Clip))
		bodySize := overviewSize(body, &snapshot.body)
		body.Children(func() {
			ui.Show(func() bool { return v.message() != "" }, func() { v.showMessage(theme) }, func() {
				if timeline {
					v.timeline(theme, chart, bodySize)
				} else {
					v.distribution(theme)
				}
			})
		})
	})
}

func (v *overviewView) showMessage(theme nui.Theme) {
	ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Align(s.Center), s.Justify(s.Center), s.Gap(4)).Children(func() {
		ui.Text(v.message).Style(apptheme.FontSize(12), s.TextColor(func() s.Color { return theme.Get().Muted }))
		ui.Show(func() bool { d := v.result.Get(); return d != nil && d.activity != nil }, func() {
			ui.Text(v.scope).Style(s.Width(s.Fill), s.SingleLine(true), s.TextAlign(s.Center), apptheme.FontSize(11), s.TextColor(func() s.Color { return theme.Get().Muted }))
		})
		ui.Show(func() bool { d := v.result.Get(); return d != nil && d.failed }, func() {
			nui.Button(theme, locales.OverviewRetry, nui.ButtonOptions{Size: nui.XS, Variant: nui.Ghost}).OnClick(func() { v.refresh(v.read()) })
		})
	})
}

func activityRanges() []nui.Option[time.Duration] {
	return []nui.Option[time.Duration]{
		{Value: 0, Label: locales.OverviewAllTime()},
		{Value: 10 * time.Second, Label: locales.OverviewSeconds("10")},
		{Value: 30 * time.Second, Label: locales.OverviewSeconds("30")},
		{Value: time.Minute, Label: locales.OverviewMinutes("1")},
		{Value: 5 * time.Minute, Label: locales.OverviewMinutes("5")},
	}
}
