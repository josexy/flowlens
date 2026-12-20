package capture

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/editor"
	"github.com/josexy/flowlens/internal/desktop/internal/rendertest"
	"github.com/josexy/flowlens/internal/desktop/logic"
	"github.com/josexy/flowlens/internal/desktop/shell"
	"github.com/josexy/flowlens/internal/desktop/store"
	proxy "github.com/josexy/flowlens/internal/services/proxy_service"
	settings "github.com/josexy/flowlens/internal/services/setting_service"
	"github.com/josexy/flowlens/locales"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

func overviewBounds(t testing.TB, f *fixture, title string) ui.Rect {
	t.Helper()
	node, ok := f.tester.AccessByRole(ui.RoleGroup, title)
	if !ok {
		t.Fatal("missing overview", title, f.tester.Texts())
	}
	return node.Bounds
}

func TestOverviewLayout(t *testing.T) {
	f := newFixtureSized(t, rangeOfEntries(1), 1550, 840)
	s := f.data.Settings
	mounts := 0
	f.workspace.Detail = func(_ nui.Theme) { mounts++; ui.Text("overview detail") }
	table := f.workspace.Table
	list := table.list
	f.openDetails("h0.test")
	for _, horizontal := range []bool{false, true} {
		if horizontal {
			s.ToggleTrafficDetailLayout(nil)
			f.settle()
		}
		before, _ := f.tester.AccessByRole(ui.RoleTable, locales.TrafficColumns())
		y := table.scroll.Y()
		active := table.active.Peek()
		s.ToggleOverview(store.DistributionPanel)
		f.settle()
		first := overviewBounds(t, f, locales.OverviewDistribution())
		s.ToggleOverview(store.TimelinePanel)
		f.settle()
		left, right := overviewBounds(t, f, locales.OverviewDistribution()), overviewBounds(t, f, locales.OverviewTimeline())
		if first.W < 1200 || math.Abs(float64(first.W-left.W-right.W-1)) > 1 || math.Abs(float64(left.W-right.W)) > 1 || left.H != 200 || left.Y != before.Bounds.Y {
			t.Fatal(first, left, right, before.Bounds)
		}
		for _, drag := range []struct {
			label  string
			dx, dy float32
		}{
			{locales.OverviewHeight(), 0, 40}, {locales.OverviewShare(), 100, 0},
		} {
			grip, ok := f.tester.AccessByRole(ui.RoleSplitter, drag.label)
			if !ok {
				t.Fatal("missing grip", drag.label)
			}
			point := grip.Bounds.Center()
			f.tester.Press(point, 0)
			point.X += drag.dx
			point.Y += drag.dy
			f.tester.MoveTo(point)
			f.tester.Release(point)
			f.settle()
		}
		dragged := overviewBounds(t, f, locales.OverviewDistribution())
		if dragged.H != 240 || math.Abs(float64(dragged.W-left.W-100)) > 1 {
			t.Fatal("drag", dragged, left)
		}
		f.tester.Resize(830, 450)
		f.settle()
		shrunk := overviewBounds(t, f, locales.OverviewDistribution())
		if shrunk.H > 190 || shrunk.W > 311 || s.TrafficOverview().Height != 240 {
			t.Fatal("clamping", shrunk, s.TrafficOverview())
		}
		f.tester.Resize(1550, 840)
		f.settle()
		f.click(locales.OverviewCloseDistribution())
		if only := overviewBounds(t, f, locales.OverviewTimeline()); only.W != first.W {
			t.Fatal(only)
		}
		s.ToggleOverview(store.DistributionPanel)
		f.settle()
		if restored := overviewBounds(t, f, locales.OverviewDistribution()); restored != dragged {
			t.Fatal("restore", restored, dragged)
		}
		s.SetOverviewHeight(200)
		s.SetTrafficDetailSplit(settings.TrafficOverviewSplit, 50)
		s.ToggleOverview(store.TimelinePanel)
		f.settle()
		s.ToggleOverview(store.DistributionPanel)
		f.settle()
		after, _ := f.tester.AccessByRole(ui.RoleTable, locales.TrafficColumns())
		if list != table.list || mounts != 1 || table.active.Peek() != active || table.scroll.Y() != y || before.Bounds != after.Bounds {
			t.Fatal("layout lost state", mounts, before.Bounds, after.Bounds, table.scroll.Y(), y)
		}
	}
}

func mountOverviewShell(t *testing.T, f *fixture) {
	t.Helper()
	app := shell.New(f.data, shell.Host{})
	ed := editor.New(f.data, editor.Host{}, app.Dispatcher, &app.Notifier, &app.Confirm)
	f.workspace.TabBar, f.workspace.RequestTab = ed.TabBar, ed.Build
	app.Counts = func() (int, int) { return len(f.backend.entries), 0 }
	app.Surfaces[store.WorkspaceCapture] = shell.Surface{Sidebar: f.workspace.Sidebar, Content: f.workspace.Content}
	f.workspace.Dispatcher = app.Dispatcher
	f.workspace.Host.FocusOverviewToggle = app.FocusOverviewToggle
	f.tester.Close()
	f.tester = rendertest.New(t, app.View, 1400, 800)
	f.tester.SetLocale("en")
	f.settle()
}

func TestOverviewDismissalFocus(t *testing.T) {
	f := newFixture(t, entry(1, "one.test"))
	mountOverviewShell(t, f)
	f.click(locales.OverviewShowTimeline())
	if err := f.tester.Focus(locales.OverviewCloseTimeline()); err != nil {
		t.Fatal(err)
	}
	f.tester.Key(0, ui.KeyEnter)
	f.settle()
	if !f.tester.Focused(locales.OverviewShowTimeline()) {
		t.Fatal("focus did not return to status bar")
	}
}

func TestRenderTrafficOverview(t *testing.T) {
	rows := overviewSample()
	for i, app := range []string{"Web Client", "Microsoft Edge", "FlowLens", "Web Client"} {
		rows = append(rows, overviewEntry(uint64(i+13), app, []string{"auth.test", "cdn.test", "img.test", "api.test"}[i], 1_730_000_000_030_000+int64(i)*30_000, 1_730_000_000_500_000))
	}
	f := newFixture(t, rows...)
	mountOverviewShell(t, f)
	enableOverview(f)
	list := f.workspace.Table.list
	for _, lang := range []string{"en", "zh-Hans"} {
		i18n.SetLocaleFunc(func() string { return lang })
		f.tester.SetLocale(lang)
		for _, width := range []float32{1700, 1024} {
			f.tester.Resize(width, 768)
			scale := float32(1)
			if width == 1024 {
				scale = 1.2
			}
			f.tester.SetPreferences(ui.Preferences{TextScale: scale})
			for _, dark := range []bool{false, true} {
				f.setDark(dark)
				rendertest.SettleTheme(f.tester)
				flow := overviewBounds(t, f, locales.OverviewDistribution())
				chart := overviewBounds(t, f, locales.OverviewTimeline())
				closeButton, ok := f.tester.Find(locales.OverviewCloseTimeline())
				if !ok || closeButton.X+closeButton.W > width || flow.X+flow.W > chart.X || list != f.workspace.Table.list {
					t.Fatal(flow, chart, closeButton)
				}
				rendertest.Shoot(t, f.tester, fmt.Sprintf("overview-%s-%g-dark-%t", lang, width, dark))
			}
		}
	}
}

func TestOverviewTimeRange(t *testing.T) {
	f := newHistoryFixture(t, overviewSample()...)
	f.history.entries["k1"] = overviewSample()
	enableOverview(f.fixture)
	table := f.workspace.Table
	distribution := table.overviews[0].result.Peek()
	for _, option := range activityRanges()[1:] {
		f.click(locales.OverviewRange())
		f.click(option.Label)
		if table.activityRange.Peek() != option.Value || len(table.rows) != 12 || distribution != table.overviews[0].result.Peek() {
			t.Fatal("range filtered the table", option)
		}
	}
	f.click("session one")
	table = f.workspace.HistoryTable
	chart := table.overviews[1]
	if table.activityRange.Peek() != 0 {
		t.Fatal("inherited live range")
	}
	table.activityRange.Set(30 * time.Second)
	f.settle()
	buckets := chart.buckets()
	if buckets[0].Start != 1_730_000_000_682_000-30_000_000 || chart.timer != nil {
		t.Fatal("wrong history clock", buckets[0])
	}
	table.activityRange.Set(0)
	f.settle()
	f.tester.MoveTo(ui.Point{})
	if err := f.tester.Focus(locales.OverviewChart()); err != nil {
		t.Fatal(err)
	}
	f.tester.Key(0, ui.KeyRight)
	f.settle()
	f.requireText(bucketText(chart.buckets()[0]))
	if len(table.rows) != 12 || table.active.Peek() != 0 {
		t.Fatal("chart changed table selection")
	}
}

func overviewEntry(id uint64, app, host string, start, end int64) *logic.TrafficEntry {
	r := entry(id, host)
	r.StatusCode = 200
	if app != "" {
		r.Metadata = &proxy.Metadata{Process: &proxy.ProcessInfo{DisplayName: app, AppID: app, Status: proxy.ProcessStatusResolved}}
	}
	r.Request = &proxy.HTTPMessage{Metrics: &proxy.HTTPMessageMetrics{StartedAtMicros: start, EndedAtMicros: start, State: proxy.HTTPMessageStateCompleted}}
	r.Response = &proxy.HTTPMessage{Metrics: &proxy.HTTPMessageMetrics{StartedAtMicros: end, EndedAtMicros: end, State: proxy.HTTPMessageStateCompleted}}
	if end < 0 {
		r.Response.Metrics.State = proxy.HTTPMessageStatePending
	}
	return r
}

func enableOverview(f *fixture) {
	f.data.Settings.ToggleOverview(store.DistributionPanel)
	f.data.Settings.ToggleOverview(store.TimelinePanel)
	f.settle()
}

func TestOverviewRefreshAndCleanup(t *testing.T) {
	f := newFixture(t, overviewEntry(1, "", "one.test", 10, 30))
	enableOverview(f)
	table := f.workspace.Table
	flow, timeline := table.overviews[0], table.overviews[1]
	first := flow.result.Peek()
	if first.distribution.Processes[0].Key != logic.ProcessCategoryUnavailableKey {
		t.Fatal(first)
	}
	table.replaceSelection(0)
	table.sort.Set(ui.SortOrder{Column: string(logic.ColumnHost)})
	f.tester.Frame()
	if flow.result.Peek() != first {
		t.Fatal("recomputed after selection or sort")
	}
	updated := overviewEntry(1, "Browser", "one.test", 10, 30)
	updated.StatusCode = 501
	updated.Revision = 2
	f.deliver(updated)
	if flow.result.Peek() != first || flow.timer == nil {
		t.Fatal("missed throttle")
	}
	f.tester.Advance(categoryRefreshInterval)
	if flow.result.Peek().distribution.Processes[0].Label != "Browser" || timeline.result.Peek().activity.Buckets[0].Abnormal != 1 {
		t.Fatal("patch missing")
	}
	f.deliver(overviewEntry(2, "Browser", "two.test", 20, -1))
	f.tester.Advance(categoryRefreshInterval)
	next, open := flow.result.Peek(), timeline.result.Peek()
	f.tester.Advance(categoryRefreshInterval)
	if next != flow.result.Peek() || !open.activity.Open || open == timeline.result.Peek() {
		t.Fatal("clock refreshed wrong panel")
	}
	f.data.Filter.SetSearch("one.test")
	f.settle()
	if flow.result.Peek().count != 1 || timeline.timer != nil {
		t.Fatal("filter did not refresh immediately")
	}
	f.data.Filter.SetSearch("")
	f.settle()
	f.data.Settings.ToggleOverview(store.TimelinePanel)
	f.settle()
	if table.overviews[1] != nil || timeline.timer != nil || table.overviews[0] != flow {
		t.Fatal("panel not released independently")
	}
	f.data.Traffic.ResetState()
	f.settle()
	if got := flow.result.Peek(); got == nil || !got.emptySource {
		t.Fatal("reset kept old distribution")
	}
	f.data.Settings.ToggleOverview(store.DistributionPanel)
	f.settle()
	if table.overviews[0] != nil || flow.timer != nil {
		t.Fatal("hidden panel retained work")
	}
}

func TestOverviewPatchKeepsUnchangedDrawing(t *testing.T) {
	f := newFixture(t, overviewEntry(1, "Browser", "one.test", 10, 200))
	enableOverview(f)
	table := f.workspace.Table
	flow, activity := table.overviews[0], table.overviews[1]
	drawing := flow.result.Peek().distribution
	f.tester.MoveTo(brushPoint(t, table, .5))
	f.tester.Frame()
	for i, code := range []int{204, 502, 200} {
		entry := overviewEntry(1, "Browser", "one.test", 10, 200)
		entry.Revision, entry.StatusCode = uint64(i+2), code
		f.deliver(entry)
		f.tester.Advance(categoryRefreshInterval)
		if flow.result.Peek().distribution != drawing || flow.result.Peek().input != flow.read() {
			t.Fatal("status patch replaced the drawing or left a stale revision")
		}
		if (activity.buckets()[0].Abnormal == 1) != (code == 502) {
			t.Fatal("status patch lost", code)
		}
		chart, ok := f.tester.AccessByRole(ui.RoleGroup, locales.OverviewChart())
		want := fmt.Sprintf("%s: %d", locales.OverviewAbnormal(), activity.buckets()[0].Abnormal)
		if !ok || !strings.Contains(chart.Value, want) {
			t.Fatalf("chart series stayed stale after %d: %q", code, chart.Value)
		}
	}
	updated := overviewEntry(1, "Browser", "one.test", 10, 300)
	updated.Revision = 5
	updated.Metadata.Process.IconKey = "late"
	f.deliver(updated)
	f.tester.Advance(categoryRefreshInterval)
	if flow.result.Peek().distribution == drawing || activity.brush.axis().End != 300 {
		t.Fatal("ignored a late icon or updated timing")
	}
}

func TestOverviewWindowVisibility(t *testing.T) {
	f := newFixture(t, overviewEntry(1, "Browser", "one.test", 10, -1))
	enableOverview(f)
	table := f.workspace.Table
	flow, timeline := table.overviews[store.DistributionPanel], table.overviews[store.TimelinePanel]
	f.tester.SetWindowActive(false)
	f.deliver(overviewEntry(2, "Browser", "two.test", 20, 30))
	f.tester.Advance(categoryRefreshInterval)
	if flow.result.Peek().count != 2 || timeline.result.Peek().count != 2 {
		t.Fatal("loss of focus paused a visible window")
	}

	// Hide with both a batched arrival and a clock tick outstanding.
	f.deliver(overviewEntry(3, "Browser", "three.test", 40, 50))
	if flow.timer == nil || timeline.timer == nil {
		t.Fatal("expected pending refreshes")
	}
	beforeFlow, beforeTime := flow.result.Peek(), timeline.result.Peek()
	f.tester.SetWindowHidden(true)
	if flow.timer != nil || timeline.timer != nil {
		t.Fatal("hidden window kept a refresh timer")
	}
	f.deliver(overviewEntry(4, "Browser", "four.test", 60, 70))
	f.tester.Advance(2 * time.Second)
	if len(table.rows) != 4 || flow.result.Peek() != beforeFlow || timeline.result.Peek() != beforeTime {
		t.Fatal("hiding the window should pause only the overview")
	}
	f.tester.SetWindowHidden(false)
	if flow.result.Peek().count != 4 || timeline.result.Peek().count != 4 || timeline.timer == nil {
		t.Fatal("restore missed arrivals or the open request clock")
	}

	// Even a hide shorter than the live interval must refresh immediately.
	beforeFlow, beforeTime = flow.result.Peek(), timeline.result.Peek()
	f.tester.SetWindowHidden(true)
	finished := overviewEntry(1, "Browser", "one.test", 10, 80)
	finished.Revision = 2
	f.deliver(finished)
	f.tester.SetWindowHidden(false)
	afterFlow, afterTime := flow.result.Peek(), timeline.result.Peek()
	if afterFlow == beforeFlow || afterTime == beforeTime || afterTime.activity.Open || timeline.timer != nil || flow.timer != nil {
		t.Fatal("quick restore did not apply the final timing immediately")
	}
	f.tester.SetWindowActive(true)
	f.tester.Advance(time.Second)
	if flow.result.Peek() != afterFlow || timeline.result.Peek() != afterTime {
		t.Fatal("restore replayed a deferred refresh")
	}
}

func TestOverviewHiddenHistory(t *testing.T) {
	f := newHistoryFixture(t)
	f.history.entries["k1"] = intervalRows()
	enableOverview(f.fixture)
	f.click("session one")
	table := f.workspace.HistoryTable
	dragActivity(t, f.fixture, table, .12, .28)
	filter := table.source.Filter()
	selection := filter.TimeSelection()
	flow, timeline := table.overviews[store.DistributionPanel], table.overviews[store.TimelinePanel]
	beforeFlow, beforeTime := flow.result.Peek(), timeline.result.Peek()
	jobs := f.data.Runtime.Jobs
	filter.SetSearch("api1.test")
	f.tester.Frame()
	jobs.Wait()
	if !jobs.Active(flow.job) || !jobs.Active(timeline.job) {
		t.Fatal("expected history results awaiting delivery")
	}
	f.tester.SetWindowHidden(true)
	filter.SetSearch("api2.test")
	f.tester.Frame()
	if jobs.Active(flow.job) || jobs.Active(timeline.job) {
		t.Fatal("hidden window retained or restarted a history job")
	}
	f.settle()
	if flow.result.Peek() != beforeFlow || timeline.result.Peek() != beforeTime {
		t.Fatal("a pending result reached a hidden panel")
	}
	f.tester.SetWindowHidden(false)
	f.settle()
	if filter.TimeSelection() != selection || flow.result.Peek().distribution.Hosts[0].Key != "api2.test" || timeline.brush.axis().Start != 20000 {
		t.Fatal("restore lost the interval or used a stale filter")
	}
}

func TestOverviewWorkspaceTabReturn(t *testing.T) {
	f := newHistoryFixture(t, overviewSample()...)
	f.history.entries["k1"] = overviewSample()
	mountOverviewShell(t, f.fixture)
	enableOverview(f.fixture)
	f.tester.Resize(1810, 790)
	f.data.Settings.SetOverviewHeight(300)
	f.data.Settings.SetTrafficDetailSplit(settings.TrafficOverviewSplit, 58)
	f.settle()
	f.click("session one")
	// The saved split can replace the initial width while the first history
	// job is running. Finish the throttled resize before dragging on the chart.
	f.tester.Advance(categoryRefreshInterval)
	f.settle()
	ws := f.data.Workspace
	for _, key := range []string{logic.HistoryTabKey, logic.CaptureTabKey} {
		table := f.workspace.HistoryTable
		if key == logic.CaptureTabKey {
			ws.ActivateCapture()
			f.settle()
			table = f.workspace.Table
		}
		dragActivity(t, f.fixture, table, .2, .7)
		f.tester.MoveTo(ui.Point{X: 1, Y: 1})
		f.settle()
		before := f.tester.Image()
		bounds := overviewBounds(t, f.fixture, locales.OverviewTimeline())
		plot := table.overviews[store.TimelinePanel].brush.layer.Bounds()
		ws.CreateHTTPRequestTab(logic.DraftNew, nil)
		f.settle()
		if table.overviews != [2]*overviewView{} {
			t.Fatal("the editor kept overview subscriptions")
		}
		ws.Activate(key)
		// Capture the first paint before any history job can deliver, and
		// the next two frames as MyGo publishes measured element sizes.
		for frame := 1; frame <= 3; frame++ {
			f.tester.Frame()
			timeline := table.overviews[store.TimelinePanel]
			if timeline == nil || timeline.brush == nil || timeline.brush.layer.Bounds() != plot {
				t.Fatalf("%s frame %d lost the plot or changed its bounds", key, frame)
			}
			if timeline.job != "" && f.data.Runtime.Jobs.Active(timeline.job) {
				t.Fatal("unmodified history rebuilt its timeline")
			}
			rendertest.RequireSamePixels(t, before, f.tester.Image(), bounds, fmt.Sprintf("%s timeline frame %d", key, frame))
			f.data.Runtime.Jobs.Wait()
			f.window.Drain()
		}
	}
}

func TestOverviewHistoryTabInvalidation(t *testing.T) {
	f := newHistoryFixture(t)
	f.history.entries["k1"] = overviewSample()
	enableOverview(f.fixture)
	f.click("session one")
	table := f.workspace.HistoryTable
	f.data.Workspace.ActivateCapture()
	f.settle()
	table.source.Filter().SetSearch("cdn.test")
	f.data.Workspace.Activate(logic.HistoryTabKey)
	f.tester.Frame()
	for _, view := range table.overviews {
		if data := view.result.Peek(); data != nil && data.count != 6 {
			t.Fatal("restored an obsolete filter result")
		}
	}
	f.settle()
	for _, view := range table.overviews {
		if view.result.Peek().count != 6 {
			t.Fatal("missing updated history results")
		}
	}
	f.data.Workspace.ActivateCapture()
	f.settle()
	f.data.Settings.ToggleOverview(store.TimelinePanel)
	f.settle()
	if table.overviewSnapshots[store.TimelinePanel].history != nil || table.overviewSnapshots[store.DistributionPanel].history == nil {
		t.Fatal("closing one panel did not release just its summary")
	}
	f.data.Workspace.CloseTab(logic.HistoryTabKey)
	f.settle()
	if table.overviewSnapshots[store.DistributionPanel].history != nil {
		t.Fatal("closed history retained a distribution")
	}
}

func TestOverviewFilterTabFrames(t *testing.T) {
	rows := overviewSample()
	for i, row := range rows {
		if i >= 9 {
			row.Type = "wss"
		} else if i >= 5 {
			row.Type = "https"
		}
	}
	f := newHistoryFixture(t, rows...)
	f.history.entries["k1"] = rows
	enableOverview(f.fixture)
	checkOverviewTabFrames(t, f.fixture, f.workspace.Table)
	f.click("session one")
	checkOverviewTabFrames(t, f.fixture, f.workspace.HistoryTable)
}

func checkOverviewTabFrames(t *testing.T, f *fixture, table *Table) {
	t.Helper()
	flow, timeline := table.overviews[store.DistributionPanel], table.overviews[store.TimelinePanel]
	plot := timeline.brush.layer.Bounds()
	if plot.H <= 0 {
		t.Fatal("initial plot has no height")
	}
	for _, tc := range []struct {
		tab   string
		count int
	}{
		{logic.TabHTTP, 5}, {logic.TabHTTPS, 4}, {logic.TabWebSocket, 3},
		{logic.TabSSE, 0}, {logic.TabAll, 12},
	} {
		previous := timeline.brush
		if err := f.tester.Click(filterTabLabel(tc.tab)); err != nil {
			t.Fatal(err)
		}
		if previous != nil && tc.count > 0 && (flow.message() != "" || timeline.message() != "" || timeline.brush != previous) {
			t.Errorf("%s pending frame: distribution %q, timeline %q, remounted %t", tc.tab, flow.message(), timeline.message(), timeline.brush != previous)
		}
		if table.source.Live() == nil {
			// Inspect the very first frame after delivery, before another
			// layout can correct a chart created with an unmeasured height.
			f.data.Runtime.Jobs.Wait()
			f.window.Drain()
			f.tester.Frame()
		}
		if tc.count == 0 {
			if flow.message() != locales.OverviewNoMatches() || timeline.message() != locales.OverviewNoMatches() {
				t.Fatal("empty tab kept stale charts")
			}
		} else if timeline.brush == nil || flow.result.Peek() == nil || flow.result.Peek().count != tc.count || timeline.result.Peek().count != tc.count || len(table.rows) != tc.count {
			t.Fatalf("%s missing filtered result", tc.tab)
		} else if got := timeline.brush.layer.Bounds(); got != plot {
			t.Errorf("%s first result frame: plot %v, want %v", tc.tab, got, plot)
		}
		f.settle()
	}
}

func TestOverviewRapidHistoryFilters(t *testing.T) {
	f := newHistoryFixture(t)
	f.history.entries["k1"] = overviewSample()
	enableOverview(f.fixture)
	f.click("session one")
	table := f.workspace.HistoryTable
	flow, timeline := table.overviews[store.DistributionPanel], table.overviews[store.TimelinePanel]
	previous, brush := flow.result.Peek(), timeline.brush
	// Supersede results already queued for the main thread.
	for _, tab := range []string{logic.Tab5xx, logic.Tab2xx} {
		if err := f.tester.Click(filterTabLabel(tab)); err != nil {
			t.Fatal(err)
		}
		f.data.Runtime.Jobs.Wait()
	}
	if flow.result.Peek() != previous || timeline.brush != brush {
		t.Fatal("drawing disappeared while replacing results")
	}
	flow.toggleNode(previous.distribution.Hosts[0], true)
	p := brushPoint(t, table, .3)
	f.tester.Press(p, 0)
	if len(table.source.Filter().SelectedHosts) != 0 || brush.drag != nil {
		t.Fatal("the previous drawing accepted input for a new filter")
	}
	f.tester.Release(p)
	f.settle()
	if flow.result.Peek().count != 10 || timeline.result.Peek().count != 10 || len(table.rows) != 10 {
		t.Fatal("latest tab did not win")
	}
}

func TestOverviewHistoryOwnership(t *testing.T) {
	f := newHistoryFixture(t)
	enableOverview(f.fixture)
	f.click("session one")
	table := f.workspace.HistoryTable
	flow := table.overviews[0]
	a := flow.result.Peek()
	if a == nil || a.count != 2 || a.input.key != "k1" {
		t.Fatal(a)
	}
	f.history.entries["k2"] = []*logic.TrafficEntry{entry(1, "a"), entry(1, "b")}
	beginHistoryLoad(f, "k2")
	if flow.result.Peek() != nil || flow.current(a.input) {
		t.Fatal("previous targets still enabled")
	}
	f.settle()
	if flow.result.Peek().input.key != "k1" {
		t.Fatal("lost previous history")
	}
	f.history.entries["k2"] = []*logic.TrafficEntry{overviewEntry(11, "Browser", "new.test", 0, 10)}
	f.workspace.openHistory("k2")
	f.settle()
	if flow.current(a.input) {
		t.Fatal("stale source")
	}
	flow = table.overviews[0]
	if d := flow.result.Peek(); d == nil || d.distribution.Hosts[0].Key != "new.test" {
		t.Fatal("reused IDs")
	}
	f.data.History.Filter.SetSearch("new")
	table.activityRange.Set(time.Minute)
	f.tester.Frame()
	f.data.Runtime.Jobs.Wait()
	f.data.History.Filter.SetSearch("missing")
	f.settle()
	if flow.result.Peek().count != 0 || table.overviews[1].result.Peek().activity != nil {
		t.Fatal("outdated result applied")
	}
	f.data.History.Filter.SetSearch("")
	f.tester.Frame()
	f.data.BeginShutdown()
	f.settle()
	if flow.result.Peek() != nil {
		t.Fatal("shutdown retained results")
	}
}

func overviewSample() []*logic.TrafficEntry {
	var rows []*logic.TrafficEntry
	for i := range 12 {
		app, host := "Browser", "api.test"
		if i >= 6 {
			host = "cdn.test"
		}
		if i >= 8 {
			app = "FlowLens"
		}
		r := overviewEntry(uint64(i+1), app, host, 1_730_000_000_000_000+int64(i)*16000, 1_730_000_000_220_000+int64(i)*42000)
		if i == 4 || i == 7 {
			r.StatusCode = 503
		}
		rows = append(rows, r)
	}
	return rows
}

func TestOverviewNodeDuringLiveBatch(t *testing.T) {
	f := newFixture(t, overviewEntry(1, "", "one.test", 10, 30))
	enableOverview(f)
	flow := f.workspace.Table.overviews[store.DistributionPanel]
	previous := flow.result.Peek().distribution
	resolved := overviewEntry(1, "Browser", "one.test", 10, 30)
	resolved.Revision++
	f.deliver(resolved, overviewEntry(2, "Browser", "two.test", 40, 50))
	if flow.timer == nil {
		t.Fatal("expected a pending batch")
	}
	flow.toggleNode(previous.Processes[0], false)
	if len(f.data.Filter.SelectedProcessKeys) != 0 {
		t.Fatal("stale attribution applied")
	}
	flow.toggleNode(previous.Hosts[0], true)
	f.settle()
	if len(f.workspace.Table.rows) != 1 || len(f.data.Filter.SelectedHosts) != 1 {
		t.Fatal("an unrelated arrival blocked a valid host click")
	}
}

func TestOverviewRibbonsAndFilter(t *testing.T) {
	f := newFixtureSized(t, overviewSample(), 1550, 820)
	enableOverview(f)
	if f.tester.HasExactText(locales.OverviewLive("12")) {
		t.Fatal("distribution scope should only appear in the title tooltip")
	}
	title, ok := f.tester.AccessByRole(ui.RoleText, locales.OverviewDistribution())
	if !ok {
		t.Fatal("missing distribution title")
	}
	f.tester.MoveTo(title.Bounds.Center())
	f.tester.Advance(1500 * time.Millisecond)
	f.requireText(locales.OverviewDistribution() + "\n" + locales.OverviewLive("12"))
	f.tester.MoveTo(ui.Point{})
	flow := f.workspace.Table.overviews[0]
	data := flow.result.Peek()
	d := data.distribution
	var g flowDrawing
	g.layout(d, ui.Rect{X: 60, Y: 20, W: 200, H: 120})
	if len(g.links) != 3 || g.left[0].H != 2*g.left[1].H || !g.hit(6, 24).matches(d.Processes[0], d.Hosts[0]) || !g.hit(6, 24).host {
		t.Fatal("incorrect ribbons")
	}
	g.layout(d, ui.Rect{W: 350, H: 180})
	if g.hit(6, 35).right.key != "api.test" || g.hit(10, 2) != (flowTarget{}) {
		t.Fatal("stale hit geometry")
	}
	if got := flowColor(nui.Light(), d.Hosts[1]); got != flowColor(nui.Light(), logic.DistributionNode{Key: "cdn.test"}) {
		t.Fatal("color changed with count")
	}
	browser := "Browser · 8 · 66.7%"
	host := "cdn.test · 6 · 50.0%"
	rendertest.RequireTooltip(t, f.tester, browser, browser)
	if err := f.tester.Focus(host); err != nil {
		t.Fatal(err)
	}
	f.tester.Key(0, ui.KeySpace)
	f.settle()
	if len(f.workspace.Table.rows) != 6 || f.workspace.Table.overviews[1].result.Peek().activity.InRange != 6 || f.showCategories.Peek() {
		t.Fatal("host filter")
	}
	f.click("Browser · 2 · 33.3%")
	if len(f.workspace.Table.rows) != 2 || flow.result.Peek().count != 2 || len(f.data.Filter.SelectedProcessKeys) != 1 {
		t.Fatal("process filter")
	}
	f.click("Browser · 2 · 100.0%")
	if len(f.workspace.Table.rows) != 6 {
		t.Fatal("toggle process")
	}
	flow.toggleNode(logic.DistributionNode{Other: true}, true)
	flow.toggleNode(logic.DistributionNode{}, true)
	if len(f.data.Filter.SelectedHosts) != 1 || f.data.Filter.SelectedHosts[0] != "cdn.test" {
		t.Fatal("synthetic host applied")
	}
	f.click("cdn.test · 6 · 100.0%")
	if len(f.workspace.Table.rows) != 12 {
		t.Fatal("toggle host")
	}
}

func TestOverviewOtherFitsAndDoesNotStealHits(t *testing.T) {
	rows := make([]*logic.TrafficEntry, 100)
	for i := range rows {
		rows[i] = overviewEntry(uint64(i+1), fmt.Sprintf("app%03d", i), fmt.Sprintf("h%03d.test", i), 0, 10)
	}
	d, err := logic.BuildTrafficDistribution(t.Context(), rows, 6)
	if err != nil {
		t.Fatal(err)
	}
	g := flowDrawing{pixel: 1}
	g.layout(d, ui.Rect{W: 300, H: 150})
	for _, side := range [][]ui.Rect{g.left, g.right} {
		var bottom float32
		for _, r := range side {
			if r.Y < bottom || r.Y+r.H > 150 {
				t.Fatalf("overlapping or clipped strip: %+v after %v", r, bottom)
			}
			bottom = r.Y + r.H
		}
	}
	if hit := g.hit(295, 12.8); !hit.host || !hit.matches(d.Processes[0], d.Hosts[0]) {
		t.Fatal("wrong first ribbon", hit)
	}
}

func TestOverviewLongLabelPreservesKey(t *testing.T) {
	name := strings.Repeat("中", 22000)
	host := name + ".test"
	f := newFixture(t, overviewEntry(1, "App", host, 10, 15))
	f.data.Settings.ToggleOverview(store.DistributionPanel)
	f.settle()
	label := logic.TrafficCellPreview(host)
	if len(label) > logic.TrafficCellPreviewBytes || f.tester.HasExactText(host) {
		t.Fatal("full host shaped in a label")
	}
	f.click(label + " · 1 · 100.0%")
	if keys := f.data.Filter.SelectedHosts; len(keys) != 1 || keys[0] != host {
		t.Fatal("preview replaced the filter key")
	}
}

func TestOverviewResizeMergesPendingWork(t *testing.T) {
	for _, history := range []bool{false, true} {
		f := newHistoryFixture(t, intervalRows()...)
		enableOverview(f.fixture)
		table := f.workspace.Table
		limit := 2
		if history {
			f.history.entries["k1"] = intervalRows()
			f.click("session one")
			table = f.workspace.HistoryTable
			table.source.Filter().SetSearch("api")
			f.tester.Frame()
			// Leave the result queued during resize.
			f.data.Runtime.Jobs.Wait()
			limit = 4
		}
		v := table.overviews[store.TimelinePanel]
		previous := v.last
		starts := 0
		for i := range 10 {
			f.tester.Resize(1190+float32(i)*20, 780)
			f.tester.Frame()
			if previous != v.last {
				starts++
				previous = v.last
			}
		}
		if starts > limit {
			t.Fatalf("history=%t: %d launches during resize", history, starts)
		}
		f.tester.Advance(categoryRefreshInterval)
		f.settle()
		if got := v.result.Peek(); got == nil || got.input != v.read() || v.timer != nil {
			t.Fatal("final dimensions not applied")
		}
	}
}

type failOverviewSave struct{ store.SettingsBackend }

func (failOverviewSave) SaveTrafficDetailConfig(*settings.TrafficDetailConfig) error {
	return errors.New("test layout failure")
}

func TestOverviewFailedCloseRestoresSelection(t *testing.T) {
	f := newFixture(t, intervalRows()...)
	enableOverview(f)
	s := store.NewSettingsStore(f.data.Runtime, store.SettingsDependencies{Backend: failOverviewSave{f.service}})
	if err := s.Load(); err != nil {
		t.Fatal(err)
	}
	f.data.Settings = s
	mountOverviewShell(t, f)
	dragActivity(t, f, f.workspace.Table, .11, .39)
	before := f.data.Filter.TimeSelection()
	s.ToggleOverview(store.TimelinePanel)
	f.tester.Frame()
	if len(f.workspace.Table.rows) != 10 || f.data.Filter.TimeSelection() != (logic.TimelineSpan{}) {
		t.Fatal("hidden filter during preview")
	}
	f.settle()
	if !s.TrafficOverview().Timeline || f.data.Filter.TimeSelection() != before || len(f.workspace.Table.rows) != 3 {
		t.Fatal("failed close discarded selection")
	}
}

func BenchmarkTrafficOverview(b *testing.B) {
	for _, count := range []int{5000, 100000} {
		for _, mode := range []string{"Hidden", "Distribution", "Timeline", "Both"} {
			b.Run(fmt.Sprintf("Rows%d/%s", count, mode), func(b *testing.B) {
				rows := make([]*logic.TrafficEntry, count)
				for i := range rows {
					rows[i] = overviewEntry(uint64(i+1), fmt.Sprintf("app-%d", i%30), fmt.Sprintf("h-%d", i), int64(i), int64(i+10))
				}
				live := count == store.TrafficEntryCap
				var f *fixture
				if live {
					f = newFixtureSized(b, rows, 1400, 800)
				} else {
					backend := &fakeHistoryBackend{list: []*proxy.HistoryMetadata{{Key: "overview", Alias: "Overview", Total: count, FormatVersion: 3}}, entries: map[string][]*logic.TrafficEntry{"overview": rows}}
					f = newFixtureSized(b, nil, 1400, 800, backend)
					f.workspace.openHistory("overview")
					f.settle()
				}
				if mode == "Distribution" || mode == "Both" {
					f.data.Settings.ToggleOverview(store.DistributionPanel)
				}
				if mode == "Timeline" || mode == "Both" {
					f.data.Settings.ToggleOverview(store.TimelinePanel)
				}
				f.settle()
				b.ReportAllocs()
				var seq uint64 = 2
				for b.Loop() {
					if live {
						patchVisibleRow(f, seq)
						f.tester.Advance(categoryRefreshInterval)
					} else {
						filter := f.data.History.Filter
						if seq%2 == 0 {
							filter.SetSearch("h-")
						} else {
							filter.SetSearch("")
						}
						f.settle()
					}
					seq++
				}
			})
		}
	}
}

// BenchmarkTimelineSelection measures the release frame separately from the
// whole update, including any jobs that finish after the table changes.
func BenchmarkTimelineSelection(b *testing.B) {
	for _, mode := range []string{"Table", "Collapsed", "Structure"} {
		b.Run("Rows100000/"+mode, func(b *testing.B) {
			f := newHistoryFixture(b)
			rows := make([]*logic.TrafficEntry, 100000)
			for i := range rows {
				rows[i] = overviewEntry(uint64(i+1), fmt.Sprintf("app%d", i%30), fmt.Sprintf("host%d.test", i%100), int64(i)*100, int64(i+1)*100)
			}
			f.history.entries["k1"] = rows
			f.workspace.openHistory("k1")
			f.data.Settings.ToggleOverview(store.TimelinePanel)
			if mode == "Collapsed" {
				f.workspace.category.sections.Set([]string{sectionHost, sectionProcess})
			}
			f.showCategories.Set(mode != "Table")
			f.settle()
			filter := f.data.History.Filter
			var uiTime time.Duration
			start := int64(1_500_000)
			b.ReportAllocs()
			for b.Loop() {
				start = 2_500_000 - start
				before := time.Now()
				filter.SetTimeSelection(logic.TimelineSpan{Start: start, End: start + 8_000_000})
				f.tester.Frame()
				uiTime += time.Since(before)
				f.settle()
			}
			if len(f.workspace.HistoryTable.rows) != 80000 {
				b.Fatal("unexpected selection")
			}
			b.ReportMetric(float64(uiTime.Microseconds())/float64(b.N), "ui-us/op")
		})
	}
}
