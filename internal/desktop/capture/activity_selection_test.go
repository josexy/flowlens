package capture

import (
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/internal/rendertest"
	"github.com/josexy/flowlens/internal/desktop/logic"
	"github.com/josexy/flowlens/internal/desktop/store"
	"github.com/josexy/flowlens/locales"
)

func brushPoint(t *testing.T, table *Table, fraction float32) ui.Point {
	t.Helper()
	chart := table.overviews[store.TimelinePanel]
	if chart == nil || chart.brush == nil || !chart.brush.layer.Valid() {
		t.Fatal("missing chart")
	}
	plot := chart.brush.layer.Bounds()
	if plot.W < 50 || plot.H < 10 {
		t.Fatalf("plot bounds=%v", plot)
	}
	return ui.Point{X: plot.X + fraction*plot.W, Y: plot.Center().Y}
}

func dragActivity(t *testing.T, f *fixture, table *Table, from, to float32) {
	t.Helper()
	a, b := brushPoint(t, table, from), brushPoint(t, table, to)
	f.tester.Press(a, 0)
	f.tester.MoveTo(b)
	f.tester.Frame()
	f.tester.Release(b)
	f.settle()
}

func intervalRows() []*logic.TrafficEntry {
	var rows []*logic.TrafficEntry
	for i := range 10 {
		rows = append(rows, overviewEntry(uint64(i+1), "FlowLens", fmt.Sprintf("api%d.test", i), int64(i)*10000, int64(i+1)*10000))
	}
	return rows
}

func TestTimelineSelection(t *testing.T) {
	f := newFixtureSized(t, intervalRows(), 1480, 800)
	enableOverview(f)
	table := f.workspace.Table
	timeline := table.overviews[store.TimelinePanel]
	full := timeline.result.Peek()
	f.tester.MoveTo(brushPoint(t, table, .69))
	f.tester.Frame()
	if timeline.brush.chart.Selected.Peek() < 0 {
		t.Fatal("lost chart hover")
	}
	f.tester.Press(brushPoint(t, table, .69), 0)
	f.tester.MoveTo(brushPoint(t, table, .31))
	f.settle()
	if timeline.brush.preview.Peek() == (logic.TimelineSpan{}) || len(table.rows) != 10 {
		t.Fatal("drag did not preview independently")
	}
	f.tester.Release(brushPoint(t, table, .31))
	f.settle()
	check := func(start, end int64, first uint64, n int) {
		t.Helper()
		got := f.data.Filter.TimeSelection()
		if math.Abs(float64(got.Start-start)) > 1 || math.Abs(float64(got.End-end)) > 1 || len(table.rows) != n || table.rows[0].ID != first {
			t.Fatalf("selection=%+v rows=%v, want [%d,%d) first %d count %d", got, table.items.Peek(), start, end, first, n)
		}
		if table.overviews[store.DistributionPanel].result.Peek().count != n || timeline.result.Peek() != full {
			t.Fatal("timeline should stay fixed, distribution should follow")
		}
	}
	check(31000, 69000, 4, 4)
	f.tester.Press(brushPoint(t, table, .5), 0)
	f.tester.MoveTo(brushPoint(t, table, .7))
	f.tester.CancelPress()
	f.settle()
	check(31000, 69000, 4, 4)
	dragActivity(t, f, table, .5, .7)
	check(51000, 89000, 6, 4)
	dragActivity(t, f, table, .51, .41)
	check(41000, 89000, 5, 5)
	dragActivity(t, f, table, .89, .79)
	check(41000, 79000, 5, 4)
	dragActivity(t, f, table, .55, 1.2)
	check(62000, 100000, 7, 4)
	f.tester.Resize(1230, 760)
	f.settle()
	if f.data.Filter.TimeSelection().Start != 62000 || len(table.rows) != 4 {
		t.Fatal("resize changed timestamps")
	}
	f.click(locales.OverviewClearSelection())
	if len(table.rows) != 10 || f.data.Filter.TimeSelection() != (logic.TimelineSpan{}) {
		t.Fatal("could not clear")
	}
	dragActivity(t, f, table, .11, .39)
	table.activityRange.Set(10 * time.Second)
	f.settle()
	if len(table.rows) != 10 || f.data.Filter.TimeSelection() != (logic.TimelineSpan{}) {
		t.Fatal("preset kept selection")
	}
	table.activityRange.Set(0)
	f.settle()
	dragActivity(t, f, table, .11, .39)
	f.click(locales.OverviewCloseTimeline())
	if len(table.rows) != 10 || f.data.Filter.TimeSelection() != (logic.TimelineSpan{}) {
		t.Fatal("closed chart kept invisible filter")
	}
}

func TestTimelineInspectAndResizeDuringDrag(t *testing.T) {
	f := newFixtureSized(t, intervalRows(), 1480, 800)
	enableOverview(f)
	table := f.workspace.Table
	brush := table.overviews[store.TimelinePanel].brush
	a, b := brushPoint(t, table, .15), brushPoint(t, table, .45)
	f.tester.ClickAt(a)
	f.settle()
	if brush.chart.Selected.Peek() < 0 || f.data.Filter.TimeSelection() != (logic.TimelineSpan{}) {
		t.Fatal("single click should only inspect the bucket")
	}
	f.tester.Press(a, 0)
	f.tester.MoveTo(b)
	f.settle()
	before := brush.preview.Peek()
	f.tester.Resize(1240, 760)
	f.settle()
	f.tester.Release(b)
	f.settle()
	if got := f.data.Filter.TimeSelection(); got != before || len(table.rows) != 4 {
		t.Fatalf("resize changed the drag from %+v to %+v", before, got)
	}
}

func TestTimelineRollingHoverAndKeyboard(t *testing.T) {
	f := newFixture(t, overviewEntry(1, "App", "api.test", 999995000000, -1))
	enableOverview(f)
	table := f.workspace.Table
	table.activityRange.Set(10 * time.Second)
	f.settle()
	v := table.overviews[store.TimelinePanel]
	f.tester.MoveTo(brushPoint(t, table, .65))
	f.tester.Frame()
	i := v.brush.chart.Selected.Peek()
	if i < 0 {
		t.Fatal("no hover")
	}
	for range 6 {
		f.tester.Advance(categoryRefreshInterval)
		if j := v.brush.chart.Selected.Peek(); j != i {
			t.Fatalf("stationary mouse drifted from %d to %d", i, j)
		}
	}
	if err := f.tester.Focus(locales.OverviewChart()); err != nil {
		t.Fatal(err)
	}
	f.tester.Key(0, ui.KeyRight)
	i = v.brush.chart.Selected.Peek()
	b := v.buckets()[i]
	at := b.Start + (b.End-b.Start)/2
	for range 15 {
		f.tester.Advance(categoryRefreshInterval)
		if j := v.brush.chart.Selected.Peek(); j != activityBucketAt(v.buckets(), at) || j == i {
			t.Fatalf("lost keyboard time anchor: %d to %d", i, j)
		}
	}
}

func TestTimelineUnevenBucketsAndSinglePoint(t *testing.T) {
	f := newFixture(t, overviewEntry(1, "App", "api.test", 0, 200))
	enableOverview(f)
	table := f.workspace.Table
	v := table.overviews[store.TimelinePanel]
	n := v.result.Peek().input.limit
	span := int64(n + n/2)
	r := overviewEntry(1, "App", "api.test", 0, span)
	r.Revision++
	f.deliver(r, overviewEntry(2, "App", "point.test", span/2, span/2))
	f.tester.Advance(categoryRefreshInterval)
	f.tester.MoveTo(brushPoint(t, table, .506))
	f.tester.Frame()
	i := v.brush.chart.Selected.Peek()
	if i < 0 || v.buckets()[i].Total != 2 || v.buckets()[i].Start > span/2 || v.buckets()[i].End <= span/2 {
		t.Fatalf("missed the peak at %d: bucket %d", span/2, i)
	}
	f.data.Filter.SetSearch("point.test")
	f.settle()
	buckets := v.buckets()
	if len(buckets) != 1 || buckets[0].End-buckets[0].Start != 1 {
		t.Fatal(buckets)
	}
	at := time.UnixMicro(span / 2)
	if !f.tester.HasExactText(at.Format("15:04:05.000000")) || f.tester.HasExactText(at.Add(time.Second/5).Format("15:04:05.000000")) {
		t.Fatal("padded single point axis", f.tester.Texts())
	}
}

func TestTimelineDragDuringCapture(t *testing.T) {
	f := newFixture(t, intervalRows()...)
	enableOverview(f)
	table := f.workspace.Table
	a, b := brushPoint(t, table, .11), brushPoint(t, table, .39)
	f.tester.Press(a, 0)
	f.tester.MoveTo(b)
	f.deliver(overviewEntry(11, "Other", "new.test", 200000, 300000))
	f.tester.Advance(time.Second)
	if table.overviews[1].brush.axis().End != 100000 {
		t.Fatal("live axis changed in mid-drag")
	}
	f.tester.Release(b)
	f.settle()
	if len(table.rows) != 3 || table.overviews[1].brush.axis().End != 300000 {
		t.Fatal(f.data.Filter.TimeSelection(), table.items.Peek())
	}
	f.tester.Press(brushPoint(t, table, .3), 0)
	f.tester.MoveTo(brushPoint(t, table, .8))
	f.data.Traffic.ResetState()
	f.deliver(overviewEntry(1, "New", "first.test", 12, 15))
	f.tester.Release(b)
	f.settle()
	if len(table.rows) != 1 || f.data.Filter.TimeSelection() != (logic.TimelineSpan{}) {
		t.Fatal("old gesture escaped reset")
	}
}

func TestTimelineHistorySelection(t *testing.T) {
	f := newHistoryFixture(t, intervalRows()...)
	f.history.entries["k1"] = intervalRows()
	f.history.entries["k2"] = []*logic.TrafficEntry{overviewEntry(1, "New", "new.test", 10, 20)}
	enableOverview(f.fixture)
	f.click("session one")
	table := f.workspace.HistoryTable
	full := table.overviews[1].result.Peek()
	dragActivity(t, f.fixture, table, .12, .28)
	if len(table.rows) != 2 || table.overviews[1].result.Peek() != full || table.overviews[0].result.Peek().count != 2 {
		t.Fatal("history linkage")
	}
	f.click("Capture")
	if len(f.workspace.Table.rows) != 10 {
		t.Fatal("selection leaked into capture")
	}
	f.click("session one")
	if len(table.rows) != 2 {
		t.Fatal("selection lost on tab switch")
	}
	beginHistoryLoad(f, "k2")
	f.settle()
	if len(table.rows) != 1 || table.source.Filter().TimeSelection() != (logic.TimelineSpan{}) {
		t.Fatal("old interval on replacement")
	}
}

func TestTimelineSelectionReindexesMountedRows(t *testing.T) {
	rows := intervalRows()
	for i, id := range []uint64{50, 2, 80, 3, 60, 70, 9, 5, 100, 1} {
		rows[i].ID = id
	}
	f := newHistoryFixture(t)
	f.history.entries["k1"] = rows
	enableOverview(f.fixture)
	f.click("session one")
	table := f.workspace.HistoryTable
	table.sort.Set(ui.SortOrder{Column: string(logic.ColumnHost), Descending: true})
	f.settle()
	table.replaceSelection(5)
	dragActivity(t, f.fixture, table, .11, .79)
	if len(table.rows) != 7 || table.active.Peek() != 60 || !table.selection.PeekHas(60) {
		t.Fatal("selection lost after narrowing sorted history", table.items.Peek())
	}
	for i, row := range table.rows {
		mounted := table.mounted[row.ID]
		if mounted == nil || mounted.index.Peek() != i || mounted.value.Peek() != row {
			t.Fatalf("wrong mounted row for %d at %d", row.ID, i)
		}
	}
}

func TestTimelineHistoryIDWindows(t *testing.T) {
	const count = 12000
	f := newHistoryFixture(t)
	rows := make([]*logic.TrafficEntry, count)
	for i := range rows {
		rows[i] = overviewEntry(uint64(2*(count-i)), "", "test", int64(i), int64(i+1))
	}
	rows[2].Response = nil
	f.history.entries["k1"] = rows
	f.workspace.openHistory("k1")
	f.data.Settings.ToggleOverview(store.TimelinePanel)
	f.settle()
	table := f.workspace.HistoryTable
	filter := f.data.History.Filter
	full := table.items.Peek()
	check := func(span logic.TimelineSpan, count int) []uint64 {
		t.Helper()
		filter.SetTimeSelection(span)
		f.settle()
		ids := table.items.Peek()
		if len(ids) != count || len(table.rows) != count {
			t.Fatalf("%v: got %d IDs and %d rows, want %d", span, len(ids), len(table.rows), count)
		}
		for i, id := range ids {
			if id != table.rows[i].ID {
				t.Fatalf("%v: stale ID %d at %d", span, id, i)
			}
		}
		return ids
	}
	for _, start := range []int64{1000, 1005, 2000} {
		ids := check(logic.TimelineSpan{Start: start, End: start + 10000}, 10000)
		if &ids[0] != &full[start] || cap(ids) != len(ids) {
			t.Fatal("wide selection did not share a capacity-limited ID window")
		}
	}
	table.sort.Set(ui.SortOrder{Column: string(logic.ColumnID)})
	sorted := check(filter.TimeSelection(), 10000)
	if table.timelineIDs != nil || sorted[0] != full[count-1] {
		t.Fatal("sort reused unsorted IDs")
	}
	table.sort.Set(ui.SortOrder{})
	check(logic.TimelineSpan{}, count)
	check(logic.TimelineSpan{Start: 0, End: 10000}, 9999)
	if table.timelineIDs != nil || table.items.Peek()[2] != rows[3].ID {
		t.Fatal("untimed gap was treated as a contiguous selection")
	}
	check(logic.TimelineSpan{}, count)
	check(logic.TimelineSpan{Start: 1000, End: 6500}, 5500)
	if table.timelineIDs != nil {
		t.Fatal("narrow selection held the full list")
	}
	check(logic.TimelineSpan{}, count)
	f.data.History.CloseOpened()
	if table.timelineIDs != nil || table.items.Peek() != nil {
		t.Fatal("closed history retained table IDs")
	}
}

func TestTimelineEmptySelectionAndReset(t *testing.T) {
	f := newFixture(t, overviewEntry(1, "App", "first.test", 0, 10), overviewEntry(2, "App", "second.test", 90, 100), entry(3, "unknown.test"))
	enableOverview(f)
	f.data.Filter.SetSearch(".test")
	table := f.workspace.Table
	f.settle()
	dragActivity(t, f, table, .3, .7)
	if len(table.rows) != 0 || table.overviews[0].message() != locales.OverviewNoMatches() || table.overviews[1].message() != "" {
		t.Fatal("empty interval lost the full chart")
	}
	f.requireText(locales.OverviewClearSelection())
	f.tester.Press(brushPoint(t, table, .5), 0)
	f.tester.MoveTo(brushPoint(t, table, .25))
	f.tester.SetFocused(false)
	f.tester.SetFocused(true)
	f.settle()
	if len(table.rows) != 0 || table.overviews[1].brush.drag != nil {
		t.Fatal("a focus loss committed the preview")
	}
	if err := f.tester.Focus(locales.OverviewClearSelection()); err != nil {
		t.Fatal(err)
	}
	f.tester.Key(0, ui.KeyEnter)
	f.settle()
	if len(table.rows) != 3 || f.data.Filter.SearchText != ".test" {
		t.Fatal("clear lost the search or missing timing")
	}
}

func TestRenderTrafficOverviewSelection(t *testing.T) {
	f := newFixtureSized(t, overviewSample(), 1520, 560)
	mountOverviewShell(t, f)
	enableOverview(f)
	table := f.workspace.Table
	dragActivity(t, f, table, .71, .94)
	f.tester.MoveTo(ui.Point{X: 1, Y: 1})
	for _, lang := range []string{"zh-Hans", "en"} {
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
				if len(table.rows) != 5 || table.overviews[store.DistributionPanel].count() != "5" || table.overviews[store.TimelinePanel].count() != "12" {
					t.Fatal("appearance or layout change broke time filtering")
				}
				f.requireText(locales.OverviewClearSelection())
				rendertest.Shoot(t, f.tester, fmt.Sprintf("overview-drag-%s-%g-dark-%t", lang, width, dark))
			}
		}
	}
}
