package capture

import (
	"slices"
	"sort"
	"strconv"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/logic"
	apptheme "github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/flowlens/locales"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

func activityTimeLayout(span int64) string {
	switch {
	case span >= 24*time.Hour.Microseconds():
		return "01-02 15:04"
	case span >= 10*time.Second.Microseconds():
		return "15:04:05"
	case span >= 10_000:
		return "15:04:05.000"
	default:
		return "15:04:05.000000"
	}
}

func bucketText(b logic.ActivityBucket) string {
	layout := activityTimeLayout(b.End - b.Start)
	if b.Start%1000 != 0 || b.End%1000 != 0 {
		layout = "15:04:05.000000"
	} else if b.Start%1_000_000 != 0 || b.End%1_000_000 != 0 {
		layout = "15:04:05.000"
	}
	from, to := time.UnixMicro(b.Start), time.UnixMicro(b.End)
	if from.YearDay() != to.YearDay() || from.Year() != to.Year() {
		layout = "01-02 15:04:05.000000"
	}
	return from.Format(layout) + " – " + to.Format(layout) + " · " + locales.OverviewActivity(strconv.Itoa(b.Total), strconv.Itoa(b.Abnormal))
}

func (v *overviewView) buckets() []logic.ActivityBucket {
	if d := v.result.Get(); d != nil && d.activity != nil {
		return d.activity.Buckets
	}
	return nil
}

func activityBucketAt(buckets []logic.ActivityBucket, at int64) int {
	i := sort.Search(len(buckets), func(i int) bool { return buckets[i].End > at })
	if i == len(buckets) || at < buckets[i].Start {
		return -1
	}
	return i
}

// Keep keyboard inspection anchored in time. A stationary mouse instead
// follows the bars moving under the pointer as the live clock advances.
func (v *overviewView) bindActivity() *nui.ChartState {
	state := nui.NewChartState()
	anchorIndex := -1
	var anchorTime int64
	type revision struct {
		data   *overviewResult
		locale string
	}
	ui.Watch(func() revision { return revision{v.result.Get(), v.c.Locale()} }, func(next, prev revision) {
		var buckets []logic.ActivityBucket
		if next.data != nil && next.data.activity != nil {
			buckets = next.data.activity.Buckets
		}
		// Attribution and status patches can leave every bar unchanged.
		// Coverage, gestures and the readout still observe the new result.
		if prev.locale == next.locale && prev.data != nil && prev.data.activity != nil &&
			next.data != nil && next.data.input.sameSource(prev.data.input) &&
			slices.Equal(prev.data.activity.Buckets, buckets) {
			return
		}
		times := make([]time.Time, len(buckets))
		other, errors := make([]float64, len(buckets)), make([]float64, len(buckets))
		for i, b := range buckets {
			span := b.End - b.Start
			times[i] = time.UnixMicro(b.Start + span/2).Add(time.Duration(span%2) * 500 * time.Nanosecond)
			other[i], errors[i] = float64(b.Total-b.Abnormal), float64(b.Abnormal)
		}
		index := state.Selected.Peek()
		l := locales.In(next.locale)
		series := []nui.ChartSeries{
			{ID: "active", Label: l.OverviewActive(), Values: other},
			{ID: "abnormal", Label: l.OverviewAbnormal(), Values: errors},
		}
		if len(buckets) == 1 {
			// The time chart pads a lone point by half a second on either
			// side. A single band can show its actual timestamp instead.
			_ = state.SetCategories([]string{times[0].Format(activityTimeLayout(buckets[0].End - buckets[0].Start))}, series)
		} else if err := state.SetTimeData(times, series); err != nil {
			// Very distant timestamps from an import can exceed the chart's
			// time.Duration axis. Keep the buckets and label them by index.
			x := make([]float64, len(times))
			for i := range x {
				x[i] = float64(i)
			}
			_ = state.SetData(x, series)
		}
		if index < 0 || prev.data == nil || prev.data.activity == nil || index >= len(prev.data.activity.Buckets) || next.data == nil || !prev.data.input.sameSource(next.data.input) {
			anchorIndex = -1
			return
		}
		if b := v.brush; b != nil && b.hovering {
			anchorIndex = -1
			if b.hoverIndex == index && b.layer.Valid() {
				b.inspect(b.hoverX, buckets)
				return
			}
			b.hovering = false
		}
		// Recentring on every refresh would accumulate a rounding error
		// when the live refresh period isn't a multiple of the bar width.
		if anchorIndex != index {
			old := prev.data.activity.Buckets[index]
			anchorTime = old.Start + (old.End-old.Start)/2
		}
		anchorIndex = activityBucketAt(buckets, anchorTime)
		state.Selected.Set(anchorIndex)
	})
	return state
}

func (v *overviewView) activityLegend(theme nui.Theme, chart *nui.ChartState) {
	readout := func() string {
		buckets := v.buckets()
		if i := chart.Selected.Get(); i >= 0 && i < len(buckets) {
			return bucketText(buckets[i])
		}
		return ""
	}
	line := ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Align(s.Center), s.Gap(9), s.Overflow(s.Clip))
	line.Children(func() {
		ui.Show(func() bool { return readout() != "" }, func() {
			ui.Text(readout).Style(s.Shrink(1), s.MinWidth(0), s.SingleLine(true), apptheme.FontSize(11), s.FontFeatures("tnum"), s.TextColor(func() s.Color { return theme.Get().Text }))
		}, func() {
			key := func(label func() string, color func() s.Color) {
				ui.Row().Style(s.Gap(4), s.Align(s.Center), s.MinWidth(0), s.Shrink(1)).Children(func() {
					ui.Box().Style(s.Width(8), s.Height(8), s.Radius(2), s.NoShrink(true), s.Background(color))
					ui.Text(label).Style(s.Shrink(1), s.SingleLine(true), apptheme.FontSize(11), s.TextColor(func() s.Color { return theme.Get().Toned }))
				})
			}
			key(locales.OverviewActive, func() s.Color { return theme.Get().Info })
			key(locales.OverviewAbnormal, func() s.Color { return theme.Get().Error })
		})
	})
	nui.Tooltip(theme, line, readout, func() nui.TooltipOptions { return nui.TooltipOptions{Disabled: readout() == ""} })
}

func (v *overviewView) timeline(theme nui.Theme, chart *nui.ChartState, size ui.Reader[ui.Size]) {
	brush := newTimeBrush(v, chart)
	nui.Chart(theme, chart, func() nui.ChartOptions {
		t := theme.Get()
		buckets := v.buckets()
		layout := "15:04:05"
		if len(buckets) > 0 {
			layout = activityTimeLayout(buckets[len(buckets)-1].End - buckets[0].Start)
		}
		box := size.Get()
		return nui.ChartOptions{
			Label: locales.OverviewChart(), Description: v.scope(), Kind: nui.ChartBar, Stack: nui.ChartStackStandard,
			Center: brush.drawLayer,
			Colors: []s.Color{t.Info.Alpha(.68), t.Error}, Width: box.Width, Height: max(1, box.Height-1),
			Animate: nui.Set(false), Grid: nui.Set(true), YAxis: nui.Set(false), Legend: nui.Set(false), Tooltip: nui.Set(false),
			FormatTime: func(at time.Time) string { return at.Local().Format(layout) },
			FormatX: func(x float64) string {
				if i := int(x); i >= 0 && i < len(buckets) {
					return time.UnixMicro(buckets[i].Start).Format(layout)
				}
				return ""
			},
			Decoration: nui.Decoration{Slots: nui.Slots{
				nui.Root: s.Gap(0), nui.Description: s.Of(s.Height(0), s.Invisible(true)), nui.XAxisSlot: apptheme.FontSize(10),
			}},
		}
	}).Style(s.Width(s.Fill))
	brush.inputLayer(theme)
}
