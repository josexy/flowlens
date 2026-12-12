// Package memstats builds the Memory Statistics section.
package memstats

import (
	"fmt"
	"math"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/logic"
	"github.com/josexy/flowlens/internal/desktop/store"
	apptheme "github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	memstatsservice "github.com/josexy/flowlens/internal/services/mem_stats_service"
	"github.com/josexy/flowlens/locales"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

const unknown = "-"

var intervals = []nui.Option[int64]{
	{Value: 500, Label: "500ms"}, {Value: 1000, Label: "1s"}, {Value: 2000, Label: "2s"}, {Value: 5000, Label: "5s"}, {Value: 10000, Label: "10s"},
}

// View is the content of the Memory Statistics section.
type View struct {
	Data *store.MemStatsStore
	// Select shows the section.
	Select func()

	chart        *nui.ChartState
	chartTimes   []time.Time
	chartProcess []float64
	chartHeap    []float64
	charted      uint64
	chartLocale  string
	drawn        bool
	// viewed is set by the first Content call, which takes one sample if none
	// exists. Showing the section again never samples.
	viewed      bool
	detailsOpen *ui.Signal[bool]
}

// New returns the section's content.
func New(data *store.MemStatsStore) *View {
	return &View{Data: data, chart: nui.NewChartState(), detailsOpen: ui.NewSignal(false)}
}

func formatBytes(bytes int64) string {
	return logic.FormatFileSizeWith(bytes, logic.FileSizeOptions{Precision: 1, UnknownValue: unknown})
}

func formatPause(ns int64) string {
	return logic.FormatDurationMicros(0, ns/int64(time.Microsecond))
}

func formatLastGC(memory memstatsservice.RuntimeMemory) string {
	if memory.LastGC == 0 {
		return locales.MemstatsNoGc()
	}
	return locales.MemstatsLastGcValue(formatPause(memory.LastPauseNs), logic.FormatTimeLocal(time.UnixMilli(memory.LastGC)))
}

// metric is a row of a details table. A total row is emphasized, and its
// parts are indented under it.
type metric struct {
	label       func() string
	value       func(*memstatsservice.MemSnapshot) string
	total, part bool
}

// value reads a sample, or shows the unknown mark before the first one.
func value(sample *memstatsservice.MemSnapshot, read func(*memstatsservice.MemSnapshot) string) string {
	if sample == nil {
		return unknown
	}
	return read(sample)
}

func bytesOf(sample *memstatsservice.MemSnapshot, read func(*memstatsservice.RuntimeMemory) uint64) string {
	return value(sample, func(s *memstatsservice.MemSnapshot) string { return formatBytes(int64(read(&s.Runtime))) })
}

func countOf(sample *memstatsservice.MemSnapshot, read func(*memstatsservice.RuntimeMemory) uint64) string {
	return value(sample, func(s *memstatsservice.MemSnapshot) string { return fmt.Sprint(read(&s.Runtime)) })
}

func (v *View) toolbar(theme nui.Theme) {
	data := v.Data
	ui.Row().Key("toolbar").Style(s.Width(s.Fill), s.NoShrink(true), s.Wrap(true), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(6), s.Padding(6, 10), s.Background(func() s.Color { return theme.Get().Background }), s.BorderColor(func() s.Color { return theme.Get().Border }), s.BorderWidth(0, 0, 1, 0)).Children(func() {
		ui.Text(locales.MemstatsTitle).Key("title").Style(s.SingleLine(true), s.MinWidth(0), apptheme.FontSize(15.2), s.FontWeight(600), s.TextColor(func() s.Color { return theme.Get().Text }))
		ui.Row().Key("actions").Style(s.Wrap(true), s.Gap(8), s.Align(s.Center), s.MinWidth(0)).Children(func() {
			monitoring := ui.NewMemo(func() bool { data.Observe(); return data.Monitoring })
			nui.Button(theme, func() string {
				if monitoring.Get() {
					return locales.MemstatsStop()
				}
				return locales.MemstatsStart()
			}, func() nui.ButtonOptions {
				if monitoring.Get() {
					return nui.ButtonOptions{Color: nui.Warning, Size: nui.MD, Leading: lucide.Pause()}
				}
				return nui.ButtonOptions{Color: nui.Primary, Size: nui.MD, Leading: lucide.Play()}
			}).OnClick(func() {
				if data.Monitoring {
					data.Stop()
				} else {
					data.Start()
				}
			})
			ui.Box().Style(s.Width(110)).Children(func() {
				selected := widgets.EditValue(func() int64 { data.Observe(); return data.IntervalMs }, data.SetInterval)
				nui.Select(theme, selected, intervals, func() nui.SelectOptions { return nui.SelectOptions{Label: locales.MemstatsInterval(), Size: nui.MD} })
			})
			nui.Button(theme, locales.CommonRefresh, nui.ButtonOptions{Variant: nui.Ghost, Color: nui.Neutral, Size: nui.MD, Leading: lucide.RefreshCw()}).OnClick(data.FetchOnce)
			nui.Button(theme, locales.CommonClear, nui.ButtonOptions{Variant: nui.Ghost, Color: nui.Neutral, Size: nui.MD, Leading: lucide.Trash()}).OnClick(data.Clear)
		})
	})
}

func (v *View) latest() *memstatsservice.MemSnapshot {
	v.Data.Observe()
	return v.Data.Latest
}

func (v *View) summary(theme nui.Theme) {
	ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(12), s.Align(s.Stretch)).Children(func() {
		card := func(label func() string, read func(*memstatsservice.MemSnapshot) string, process bool) {
			panelCard(theme, 4, func() {
				ui.Text(label).Style(s.SingleLine(true), s.AlignSelf(s.Center), apptheme.FontSize(14), s.LineHeight(1.5), s.TextColor(func() s.Color { return theme.Get().Muted }))
				ui.Text(func() string { return value(v.latest(), read) }).Style(s.SingleLine(true), s.AlignSelf(s.Center), apptheme.FontSize(17.6), s.LineHeight(1.5), s.FontWeight(600), s.TextColor(func() s.Color {
					if process {
						return theme.Get().Primary
					}
					return theme.Get().Text
				}))
				if process {
					ui.Show(func() bool { sample := v.latest(); return sample != nil && !sample.Process.Available() }, func() {
						ui.Text(locales.MemstatsMemoryUnavailable).Style(s.Width(s.Fill), s.TextAlign(s.Center), apptheme.FontSize(12), s.LineHeight(1.4), s.TextColor(func() s.Color { return theme.Get().Muted }))
					})
				}
			}).Style(s.Grow(1), s.Basis(240))
		}
		card(locales.MemstatsMemory, func(sample *memstatsservice.MemSnapshot) string { return formatBytes(sample.Process.Bytes) }, true)
		card(locales.MemstatsHeapInuse, func(sample *memstatsservice.MemSnapshot) string { return formatBytes(int64(sample.Runtime.HeapInUse)) }, false)
	})
}

// chartValues returns the chart's times and values. Samples that cannot follow
// the previous one in time are skipped, and a sample without process memory
// leaves a gap (NaN) in Memory.
func chartValues(samples []memstatsservice.MemSnapshot) (times []time.Time, process, heap []float64) {
	return fillChartValues(nil, nil, nil, samples)
}

func fillChartValues(times []time.Time, process, heap []float64, samples []memstatsservice.MemSnapshot) ([]time.Time, []float64, []float64) {
	times = times[:0]
	process = process[:0]
	heap = heap[:0]
	if cap(times) < len(samples) {
		times = make([]time.Time, 0, len(samples))
	}
	if cap(process) < len(samples) {
		process = make([]float64, 0, len(samples))
	}
	if cap(heap) < len(samples) {
		heap = make([]float64, 0, len(samples))
	}
	for index := range samples {
		sample := &samples[index]
		at := time.UnixMilli(sample.Timestamp)
		if len(times) > 0 && !at.After(times[len(times)-1]) {
			continue
		}
		times = append(times, at)
		memory := math.NaN()
		if sample.Process.Available() {
			memory = float64(sample.Process.Bytes)
		}
		process = append(process, memory)
		heap = append(heap, float64(sample.Runtime.HeapInUse))
	}
	return times, process, heap
}

// syncChart gives the chart the samples, once per change of samples or
// language. Samples taken within one millisecond, or by Refresh during
// monitoring, cannot share a position.
func (v *View) syncChart(locale string) {
	if v.drawn && v.charted == v.Data.Version && v.chartLocale == locale {
		return
	}
	v.drawn, v.charted, v.chartLocale = true, v.Data.Version, locale
	if len(v.Data.Samples) == 0 {
		v.chartTimes, v.chartProcess, v.chartHeap = nil, nil, nil
	}
	v.chartTimes, v.chartProcess, v.chartHeap = fillChartValues(v.chartTimes, v.chartProcess, v.chartHeap, v.Data.Samples)
	// The process series is listed even when every value is a gap, so the
	// legend does not change between samples.
	messages := locales.In(locale)
	_ = v.chart.SetTimeData(v.chartTimes, []nui.ChartSeries{
		{ID: "process", Label: messages.MemstatsMemory(), Values: v.chartProcess, Color: nui.Primary},
		// Neutral stays distinct from every primary color a user can choose.
		{ID: "heap", Label: messages.MemstatsHeapInuse(), Values: v.chartHeap, Color: nui.Neutral},
	})
}

func (v *View) chartCard(theme nui.Theme) {
	panelCard(theme, 12, func() {
		heading(theme, locales.MemstatsChartTitle)
		c := ui.Current()
		type chartRevision struct {
			version uint64
			locale  string
		}
		singlePoint := ui.NewSignal(false)
		ui.Watch(func() chartRevision {
			v.Data.Observe()
			return chartRevision{v.Data.Version, c.Locale()}
		}, func(next, _ chartRevision) {
			v.syncChart(next.locale)
			// A single time position has no line segment to paint.
			singlePoint.Set(len(v.chartTimes) == 1)
		})
		ui.Show(func() bool { v.Data.Observe(); return len(v.Data.Samples) == 0 }, func() {
			widgets.EmptyState(theme, func() nui.EmptyOptions {
				return nui.EmptyOptions{Icon: lucide.ChartLine(), Title: locales.MemstatsNoData()}
			}).Style(s.MinHeight(120))
		}, func() {
			nui.Chart(theme, v.chart, func() nui.ChartOptions {
				return nui.ChartOptions{
					Label: locales.MemstatsChartTitle(), Kind: nui.ChartLine, Height: 220, Points: singlePoint.Get(), Legend: nui.Set(true), Grid: nui.Set(true), Tooltip: nui.Set(false),
					Animate: nui.Set(false), FormatY: func(value float64) string {
						if math.IsNaN(value) || value < 0 {
							return unknown
						}
						return formatBytes(int64(value))
					},
					FormatTime: func(at time.Time) string { return at.Local().Format("15:04:05") },
				}
			}).Style(s.Width(s.Fill))
		})
	}).Style(s.Width(s.Fill))
}

// panelCard uses the shared Card with the monitoring panel's compact spacing.
func panelCard(theme nui.Theme, gap float32, body func()) ui.Element {
	return nui.Card(theme, nui.CardOptions{
		Decoration: nui.Decoration{Slots: nui.Slots{
			nui.Body: s.Of(s.Padding(12), s.Gap(gap)),
		}},
	}, body).Style(s.Shadow(s.BoxShadow{Y: 14, Blur: 30, Spread: -26, Color: s.RGBA(15, 23, 42, 0.35)}))
}

func (v *View) metrics(theme nui.Theme, key string, items []metric) {
	ui.Column().Key(key).Style(s.Width(s.Fill), s.BorderWidth(1), s.BorderColor(func() s.Color { return theme.Get().Border }), s.Radius(6), s.Overflow(s.Clip)).Children(func() {
		for index, item := range items {
			line := ui.Row().Key(index).Style(s.Width(s.Fill), s.Align(s.Stretch))
			if index > 0 {
				line.Style(s.BorderWidth(1, 0, 0, 0), s.BorderColor(func() s.Color { return theme.Get().Border }))
			}
			line.Children(func() {
				label := ui.Text(item.label).Style(s.Width(s.Percent(38)), s.MinWidth(120), s.NoShrink(true), apptheme.FontSize(12), s.LineHeight(1.35), s.Padding(7, 9), s.TextColor(func() s.Color { return theme.Get().Muted }), s.Background(func() s.Color { return theme.Get().Elevated }))
				value := ui.Text(func() string { return item.value(v.latest()) }).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), apptheme.FontSize(12), s.LineHeight(1.35), s.Padding(7, 9), s.TextColor(func() s.Color { return theme.Get().Text })).Selectable()
				switch {
				case item.total:
					label.Style(s.FontWeight(600), s.TextColor(func() s.Color { return theme.Get().Text }))
					value.Style(s.FontWeight(600))
				case item.part:
					label.Style(s.Padding(7, 9, 7, 21))
				}
			})
		}
	})
}

func heading(theme nui.Theme, title func() string) {
	ui.Text(title).Style(apptheme.FontSize(14), s.FontWeight(600), s.TextColor(func() s.Color { return theme.Get().Text }))
}

// details holds the Go runtime values, collapsed until the user expands them.
func (v *View) details(theme nui.Theme) {
	type memory = memstatsservice.RuntimeMemory
	panelCard(theme, 0, func() {
		nui.Collapsible(theme, v.detailsOpen, func() nui.CollapsibleOptions { return nui.CollapsibleOptions{Label: locales.MemstatsDetails()} }, func(theme nui.Theme) {
			ui.Column().Key("body").Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
				ui.Row().Key("tables").Style(s.Width(s.Fill), s.Wrap(true), s.Gap(12), s.Align(s.Start)).Children(func() {
					ui.Column().Key("memory").Style(s.Grow(1), s.Basis(300), s.MinWidth(0), s.Gap(8)).Children(func() {
						heading(theme, locales.MemstatsSectionMemory)
						v.metrics(theme, "memory", []metric{
							{label: locales.MemstatsHeld, value: func(s *memstatsservice.MemSnapshot) string {
								return bytesOf(s, func(m *memory) uint64 { return m.Held })
							}, total: true},
							{label: locales.MemstatsHeapInuse, value: func(s *memstatsservice.MemSnapshot) string {
								return bytesOf(s, func(m *memory) uint64 { return m.HeapInUse })
							}, part: true},
							{label: locales.MemstatsKeptForReuse, value: func(s *memstatsservice.MemSnapshot) string {
								return bytesOf(s, func(m *memory) uint64 { return m.KeptForReuse })
							}, part: true},
							{label: locales.MemstatsStacks, value: func(s *memstatsservice.MemSnapshot) string {
								return bytesOf(s, func(m *memory) uint64 { return m.Stacks })
							}, part: true},
							{label: locales.MemstatsOverhead, value: func(s *memstatsservice.MemSnapshot) string {
								return bytesOf(s, func(m *memory) uint64 { return m.Overhead })
							}, part: true},
							{label: locales.MemstatsHeapReleased, value: func(s *memstatsservice.MemSnapshot) string {
								return bytesOf(s, func(m *memory) uint64 { return m.Released })
							}},
						})
					})
					ui.Column().Key("gc").Style(s.Grow(1), s.Basis(300), s.MinWidth(0), s.Gap(8)).Children(func() {
						heading(theme, locales.MemstatsSectionGc)
						v.metrics(theme, "gc", []metric{
							{label: locales.MemstatsNextGc, value: func(s *memstatsservice.MemSnapshot) string {
								return bytesOf(s, func(m *memory) uint64 { return m.NextGC })
							}},
							{label: locales.MemstatsGcCount, value: func(s *memstatsservice.MemSnapshot) string {
								return countOf(s, func(m *memory) uint64 { return m.GCCycles })
							}},
							{label: locales.MemstatsLastGc, value: func(s *memstatsservice.MemSnapshot) string {
								return value(s, func(s *memstatsservice.MemSnapshot) string { return formatLastGC(s.Runtime) })
							}},
							{label: locales.MemstatsNumGoroutine, value: func(s *memstatsservice.MemSnapshot) string {
								return countOf(s, func(m *memory) uint64 { return m.Goroutines })
							}},
						})
					})
				})
			})
		})
	}).Style(s.Width(s.Fill))
}

// Sidebar shows the section's single entry.
func (v *View) Sidebar(theme nui.Theme) {
	ui.Column().Key("memstats-sidebar").Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		entry := ui.ButtonBase().Key("entry").Style(s.Width(s.Fill), s.MinHeight(40), s.Justify(s.Start), s.Gap(8), s.Padding(8, 10, 8, 7), s.Background(func() s.Color { return theme.Get().Primary.Alpha(0.08) })).FocusRing(true).Label(locales.MenuMemstats)
		entry.Style(s.BorderWidth(0, 0, 0, 3), s.BorderColor(func() s.Color { return theme.Get().Primary }))
		if v.Select != nil {
			entry.OnClick(v.Select)
		}
		entry.Children(func() {
			ui.Icon(lucide.Activity()).Style(s.Width(16), s.Height(16), s.NoShrink(true), s.TextColor(func() s.Color { return theme.Get().Primary }))
			ui.Text(locales.MenuMemstats).Style(s.SingleLine(true), apptheme.FontSize(14), s.FontWeight(s.Bold), s.TextColor(func() s.Color { return theme.Get().Text }))
		})
	})
}

// Content shows the section.
func (v *View) Content(theme nui.Theme) {
	if !v.viewed {
		v.viewed = true
		if len(v.Data.Samples) == 0 && !v.Data.Monitoring {
			v.Data.FetchOnce()
		}
	}
	ui.Column().Key("memstats").Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		v.toolbar(theme)
		ui.ScrollView().Key("body").Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
			ui.Column().Key("content").Style(s.Width(s.Fill), s.Gap(8), s.Padding(8)).Children(func() {
				v.summary(theme)
				v.chartCard(theme)
				v.details(theme)
			})
		})
	})
}
