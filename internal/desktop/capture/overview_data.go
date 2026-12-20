package capture

import (
	"context"
	"slices"
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/logic"
	"github.com/josexy/flowlens/internal/desktop/runtime"
	"github.com/josexy/flowlens/internal/desktop/store"
	apptheme "github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/flowlens/locales"
)

// The revision includes replacements of the same row, even when the table's
// ID sequence remains unchanged. Only dimensions that affect grouping matter.
type overviewInput struct {
	generation, filter, version, epoch uint64
	key                                string
	limit                              int
	duration                           time.Duration
	loading, hidden                    bool
}

func (in overviewInput) sameSource(other overviewInput) bool {
	return in.generation == other.generation && in.epoch == other.epoch && in.key == other.key
}

func (in overviewInput) ready() bool { return !in.loading && !in.hidden }

type overviewResult struct {
	input               overviewInput
	count               int
	emptySource, failed bool
	distribution        *logic.TrafficDistribution
	activity            *logic.TrafficActivity
}

// A workspace tab can reuse a bounded summary of an immutable history.
// Live capture only reuses dimensions and always reads its current rows.
type overviewSnapshot struct {
	panel, body ui.Size
	history     *overviewResult
}

type overviewView struct {
	c       *ui.Context
	table   *Table
	kind    store.OverviewPanel
	read    func() overviewInput
	result  *ui.Signal[*overviewResult]
	timer   func()
	last    time.Time
	started overviewInput
	job     string
	brush   *timeBrush
}

func (w *Workspace) observeOverview(table *Table, kind store.OverviewPanel, size ui.Reader[ui.Size]) *overviewView {
	source := table.source
	c := ui.Current()
	hidden := c.WindowHidden()
	v := &overviewView{c: c, table: table, kind: kind, result: ui.NewSignal[*overviewResult](nil)}
	history := source.Live() == nil
	if history {
		v.job = "capture/overview/" + strconv.Itoa(int(kind))
	}
	v.read = func() overviewInput {
		// While minimized or in the tray, observe only visibility. Restore
		// reads the latest source, filters and dimensions in one pass.
		if hidden.Get() {
			return overviewInput{hidden: true}
		}
		source.ObserveEntries()
		f := source.Filter()
		in := overviewInput{generation: source.Generation(), epoch: table.epoch.Get(), loading: w.Data.ShuttingDown()}
		if history {
			h := w.Data.History
			h.Observe()
			in.key = h.Traffic.Key
			in.loading = in.loading || h.LoadingHistory || h.SelectedKey != in.key
		}
		box := size.Get()
		if kind == store.TimelinePanel {
			in.filter = f.ObserveTimeline()
			_, in.version = f.TimelineRows()
			in.duration = table.activityRange.Get()
			in.limit = max(1, min(logic.MaxActivityBuckets, int((box.Width-28)/7)))
		} else {
			in.filter = f.Observe()
			in.version = f.Version()
			in.limit = max(2, min(logic.MaxDistributionNodes, int((box.Height-44)/max(22, apptheme.TextSize(c, 26)))))
		}
		in.loading = in.loading || box.Height <= 0 || box.Width <= 0
		return in
	}
	if old := table.overviews[kind]; old != nil {
		old.stop()
	}
	table.overviews[kind] = v
	ui.Watch(v.read, func(in, _ overviewInput) {
		if cached := table.overviewSnapshots[kind].history; cached != nil {
			table.overviewSnapshots[kind].history = nil
			if cached.input == in {
				v.result.Set(cached)
				return
			}
		}
		v.refresh(in)
	})
	ui.OnCleanup(func() {
		if table.overviews[kind] != v {
			return
		}
		v.stop()
		if data := v.result.Peek(); history && data != nil && !data.failed {
			o := w.Data.Settings.TrafficOverview()
			if kind == store.TimelinePanel && o.Timeline || kind == store.DistributionPanel && o.Distribution {
				table.overviewSnapshots[kind].history = data
			}
		}
		table.overviews[kind] = nil
	})
	return v
}

func (v *overviewView) stop() {
	if v.timer != nil {
		v.timer()
		v.timer = nil
	}
	if v.job != "" {
		v.table.deps.Runtime.Jobs.Cancel(v.job)
	}
}

func (v *overviewView) current(in overviewInput) bool {
	return v.table.overviews[v.kind] == v && in.ready() && v.read() == in
}

// Resize and batched live arrivals can occur during a gesture. A different
// source, preset, filter or history revision invalidates its target.
func (v *overviewView) acceptsGesture(old, in overviewInput) bool {
	return in.ready() && old.sameSource(in) && old.filter == in.filter && old.duration == in.duration &&
		(v.job == "" || old.version == in.version)
}

func (v *overviewView) schedule(delay time.Duration) {
	v.timer = v.c.After(delay, func() {
		v.timer = nil
		v.refresh(v.read())
	})
}

func (v *overviewView) refresh(in overviewInput) {
	if b := v.brush; b != nil && b.drag != nil {
		// Keep the original axis under the pointer until the capture ends.
		if v.acceptsGesture(b.drag.input, in) {
			v.stop()
			b.deferred = true
			return
		}
		b.cancel()
	}
	if !in.ready() {
		v.stop()
		v.last = time.Time{}
		if !in.hidden {
			v.result.Set(nil)
		}
		return
	}
	live := v.job == ""
	now := v.c.Now()
	prev := v.result.Peek()
	// A resize may arrive before the first history result. Throttle against
	// the last launch so cancellations don't keep cloning the same input.
	last := v.started
	if !v.last.IsZero() && in.sameSource(last) && in.filter == last.filter && in.duration == last.duration {
		var interval time.Duration
		if live {
			interval = categoryRefreshInterval
		} else if in.version == last.version && (prev == nil || !prev.failed) {
			if prev != nil && prev.input == in {
				v.stop()
				return
			}
			interval = 100 * time.Millisecond
		}
		if wait := interval - now.Sub(v.last); wait > 0 {
			if v.timer == nil {
				v.stop()
				v.schedule(wait)
			}
			return
		}
	}
	v.stop()
	v.last, v.started = now, in
	source := v.table.source
	filter := source.Filter()
	var rows []*logic.TrafficEntry
	if v.kind == store.TimelinePanel {
		rows, _ = filter.TimelineRows()
	} else {
		rows = filter.Filtered()
	}
	empty := len(filter.Base()) == 0 && filter.SearchText == "" && filter.ActiveTab == logic.TabAll
	kind := v.kind
	window := logic.ActivityWindow{Live: live, Now: now.UnixMicro(), Range: in.duration, Buckets: in.limit}
	if len(rows) == 0 {
		v.result.Set(&overviewResult{input: in, emptySource: empty})
		return
	}
	if !live {
		// Filtered is borrowed until the next Refresh. The history summaries
		// themselves are immutable for their lifetime.
		rows = slices.Clone(rows)
	}
	work := func(ctx context.Context) (*overviewResult, error) {
		data := &overviewResult{input: in, count: len(rows)}
		var err error
		if kind == store.DistributionPanel {
			data.distribution, err = logic.BuildTrafficDistribution(ctx, rows, in.limit)
		} else {
			data.activity, err = logic.BuildTrafficActivity(ctx, rows, window)
		}
		return data, err
	}
	if live {
		data, _ := work(context.Background())
		// Keep the geometry cache when a timing/status patch leaves all
		// process and host counts, labels and icons unchanged.
		if d := data.distribution; d != nil && prev != nil && prev.distribution != nil && prev.input.sameSource(in) {
			old := prev.distribution
			if old.Links == d.Links && slices.Equal(old.Processes, d.Processes) && slices.Equal(old.Hosts, d.Hosts) {
				data.distribution = old
			}
		}
		v.result.Set(data)
		if a := data.activity; a != nil && (a.Open || (in.duration > 0 && a.InRange > 0)) {
			v.schedule(categoryRefreshInterval)
		}
		return
	}
	// Keep the current drawing mounted while re-filtering the same history.
	// A different recording must never inherit it, even for a single frame.
	if prev != nil && !in.sameSource(prev.input) {
		v.result.Set(nil)
	}
	runtime.Run(v.table.deps.Runtime.Jobs, v.job, work, func(data *overviewResult, err error) {
		if !v.current(in) {
			return
		}
		if err != nil {
			data = &overviewResult{input: in, failed: true}
		}
		v.result.Set(data)
	})
}

func (v *overviewView) count() string {
	if data := v.result.Get(); data != nil && !data.failed {
		return strconv.Itoa(data.count)
	}
	return "…"
}

func (v *overviewView) scope() string {
	label := locales.OverviewLive
	if v.job != "" {
		label = locales.OverviewHistory
	}
	text := label(v.count())
	if d := v.result.Get(); d != nil && d.activity != nil {
		a := d.activity
		text += " · " + locales.OverviewCoverage(strconv.Itoa(a.InRange), strconv.Itoa(a.Unavailable), strconv.Itoa(a.UnavailableAbnormal))
	}
	return text
}

func (v *overviewView) message() string {
	d := v.result.Get()
	switch {
	case d == nil:
		return locales.AppLoading()
	case d.failed:
		return locales.OverviewFailed()
	case d.emptySource:
		return locales.OverviewEmpty()
	case d.count == 0:
		return locales.OverviewNoMatches()
	case d.activity != nil && d.activity.Unavailable == d.count:
		return locales.OverviewNoTiming()
	case d.activity != nil && d.activity.InRange == 0:
		return locales.OverviewQuiet()
	default:
		return ""
	}
}
