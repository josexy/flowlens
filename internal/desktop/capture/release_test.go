package capture

import (
	"fmt"
	"runtime"
	"strings"
	"testing"
	"time"
	"weak"

	"github.com/josexy/flowlens/internal/desktop/inspect"
	"github.com/josexy/flowlens/internal/desktop/logic"
	"github.com/josexy/flowlens/internal/desktop/store"
	historyservice "github.com/josexy/flowlens/internal/services/history_service"
	proxyservice "github.com/josexy/flowlens/internal/services/proxy_service"
	"github.com/josexy/flowlens/locales"
)

func TestCaptureResetReleasesHiddenViewsBeforeAnotherFrame(t *testing.T) {
	f := newFixture(t, entry(1, "old.test"), entry(2, "other.test"))
	f.showCategories.Set(true)
	f.settle()
	if f.workspace.category.entryCount == 0 || len(f.workspace.Table.rows) == 0 {
		t.Fatal("views were not populated")
	}
	f.showCategories.Set(false)
	f.settle()
	f.workspace.category.expanded.Add("old.test/old/path")
	f.data.Traffic.Select(f.data.Traffic.Entries[0])
	f.data.Traffic.SetShowDetailPanel(true)
	f.settle()
	var released int
	f.workspace.ReleaseDetail = func() { released++ }
	f.data.Traffic.ResetState()
	if released != 1 || len(f.workspace.Table.rows) != 0 || len(f.workspace.Table.items.Peek()) != 0 {
		t.Fatal("reset retained a table or failed to release its hidden detail")
	}
	view := &f.workspace.category
	if view.entryCount != 0 || view.roots != nil || view.tree != nil || view.filteredRoots != nil || view.expanded.PeekLen() != 0 {
		t.Fatal("hidden categories kept the discarded capture")
	}
	if len(f.data.Filter.Filtered()) != 0 {
		t.Fatal("reset filter returned old entries")
	}
	f.settle()
	if released != 1 {
		t.Fatal("empty frames repeatedly reset the detail")
	}
	f.data.Traffic.AddOrUpdate(entry(1, "new.test"))
	f.data.Traffic.FlushPending()
	f.settle()
	if rows := f.workspace.Table.rows; len(rows) != 1 || rows[0].Host != "new.test" {
		t.Fatal("next session could not reuse an entry ID")
	}
}

func TestDeletingSelectedCaptureReleasesDetailBeforeAnotherFrame(t *testing.T) {
	f := newFixture(t, entry(1, "old.test"), entry(2, "kept.test"))
	f.data.Traffic.Select(f.data.Traffic.Entries[0])
	f.data.Traffic.SetShowDetailPanel(true)
	f.settle()
	var released int
	f.workspace.ReleaseDetail = func() { released++ }
	f.data.Traffic.Delete([]uint64{1})
	if released != 1 {
		t.Fatal("deleting selected capture retained details")
	}
	f.settle()
	if rows := f.workspace.Table.rows; len(rows) != 1 || rows[0].Host != "kept.test" {
		t.Fatal("delete affected other traffic")
	}
}

func TestHistoryResetReleasesHiddenViewsBeforeAnotherFrame(t *testing.T) {
	f := newHistoryFixture(t, entry(1, "live.test"))
	f.click("session one")
	f.showCategories.Set(true)
	f.settle()
	if f.workspace.category.entryCount == 0 || len(f.workspace.HistoryTable.rows) == 0 {
		t.Fatal("history views were not populated")
	}
	var released int
	f.workspace.ReleaseHistoryDetail = func() { released++ }
	f.data.History.CloseOpened()
	if released != 1 || len(f.workspace.HistoryTable.rows) != 0 || f.workspace.category.entryCount != 0 {
		t.Fatal("closing history retained hidden view state")
	}
	if len(f.data.Traffic.Entries) != 1 {
		t.Fatal("history reset affected live capture")
	}
	f.data.Workspace.CloseTab(logic.HistoryTabKey)
	f.settle()
}

func TestClosedTesterReleasesHistoryBetweenRounds(t *testing.T) {
	// A repeated benchmark can keep the first testing.B and its completed
	// cleanup callbacks reachable while running the remaining rounds.
	var round *testing.T
	var row weak.Pointer[logic.TrafficEntry]
	var chart weak.Pointer[overviewResult]
	t.Run("selection", func(t *testing.T) {
		round = t
		f := newHistoryFixture(t)
		f.history.entries["k1"] = intervalRows()
		f.workspace.openHistory("k1")
		f.data.Settings.ToggleOverview(store.TimelinePanel)
		f.settle()
		f.data.History.Filter.SetTimeSelection(logic.TimelineSpan{Start: 0, End: 100})
		f.settle()
		table := f.workspace.HistoryTable
		result := table.overviews[store.TimelinePanel].result.Peek()
		if len(table.rows) != 1 || result == nil {
			t.Fatal("expected one selected row and a populated timeline")
		}
		row = weak.Make(table.rows[0])
		chart = weak.Make(result)
	})
	runtime.GC()
	runtime.GC()
	if row.Value() != nil || chart.Value() != nil {
		t.Errorf("finished round retained row=%t chart=%t", row.Value() != nil, chart.Value() != nil)
	}
	runtime.KeepAlive(round)
}

func TestRepeatedHistoryCloseReleasesRowsAndDrawing(t *testing.T) {
	f := newHistoryFixture(t, entry(1, "live.test"))
	enableOverview(f.fixture)
	panel := inspect.NewPanel(store.HistoryDetailData{History: f.data.History}, inspect.Dependencies{
		Runtime: f.data.Runtime, Settings: f.data.Settings, Notifier: f.notifier,
	})
	f.workspace.HistoryDetail, f.workspace.ReleaseHistoryDetail = panel.Build, panel.Release
	for cycle := range 10 {
		oldRow, oldBody, oldChart := func() (weak.Pointer[logic.TrafficEntry], weak.Pointer[proxyservice.TrafficBodyView], weak.Pointer[overviewResult]) {
			record := overviewEntry(11, "Browser", fmt.Sprintf("cycle%d.test", cycle), 10, 30)
			record.Response.HeaderFields = []proxyservice.HTTPHeaderField{{Name: "Content-Type", Value: "text/plain"}}
			body := &proxyservice.TrafficBodyView{ResponseBody: strings.Repeat("saved body line\n", 65536)}
			f.history.entries["k1"] = []*logic.TrafficEntry{record}
			f.history.details = map[uint64]historyservice.HistoryDetail{11: {Entry: record, Body: body}}
			f.click("session one")
			dragActivity(t, f.fixture, f.workspace.HistoryTable, .25, .75)
			chartRef := weak.Make(f.workspace.HistoryTable.overviews[store.TimelinePanel].result.Peek())
			f.workspace.HistoryTable.source.SetHighlight(11, "#ef4444")
			// The diagram also shows this host. Target the table's ID cell.
			f.openDetails("11")
			f.click(locales.DetailResponseBody())
			if f.data.History.Traffic.BodyView == nil || f.data.History.Traffic.BodyView.ResponseBody != body.ResponseBody {
				t.Fatal("history body was not viewed")
			}
			rowRef, bodyRef := weak.Make(record), weak.Make(body)
			f.data.Workspace.CloseTab(logic.HistoryTabKey)
			f.settle()
			// The fake disk source must not itself own the discarded objects.
			f.history.entries["k1"], f.history.details = nil, nil
			return rowRef, bodyRef, chartRef
		}()
		f.tester.Advance(time.Second) // Let removed detail/Router transitions finish.
		for range 3 {
			f.settle()
		}
		runtime.GC()
		runtime.GC()
		if oldRow.Value() != nil || oldBody.Value() != nil || oldChart.Value() != nil {
			t.Fatalf("cycle %d: closed history retained row=%t body=%t chart=%t through UI callbacks", cycle+1, oldRow.Value() != nil, oldBody.Value() != nil, oldChart.Value() != nil)
		}
		if len(f.workspace.HistoryTable.rows) != 0 || len(f.workspace.HistoryTable.items.Peek()) != 0 {
			t.Fatalf("cycle %d: closed table still owns rows", cycle+1)
		}
	}
	runtime.KeepAlive(f)
}
