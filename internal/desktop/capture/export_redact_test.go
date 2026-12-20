package capture

import (
	"context"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/egoist/mygo/ui"
	nui "github.com/josexy/nuxt-ui-go/ui"

	"github.com/josexy/flowlens/internal/desktop/logic"
	proxyservice "github.com/josexy/flowlens/internal/services/proxy_service"
	"github.com/josexy/flowlens/locales"
)

// saveRedactHAR stands in for a saved settings change.
func (f *fixture) saveRedactHAR(on bool) { f.data.Settings.Current.ExportConfig.RedactHAR = on }

func TestHARExportReadsTheSavedSettingWhenItStarts(t *testing.T) {
	f := newFixture(t, entry(1, "a.test"))
	exporter := f.workspace.exporter

	// The setting is saved on while the save dialog of an export that
	// started with it off is open.
	gate := make(chan struct{})
	pick := exporter.Host.PickSavePath
	exporter.Host.PickSavePath = func(filename, filter, extension string) (string, error) {
		<-gate
		return pick(filename, filter, extension)
	}
	if !exporter.Export(logic.ExportHAR, ExportOptions{IDs: []uint64{1}}) {
		t.Fatal("export refused")
	}
	f.saveRedactHAR(true)
	close(gate)
	f.settle()
	if !slices.Equal(f.harRedact, []bool{false}) {
		t.Fatalf("redact = %v, want the value when the export started", f.harRedact)
	}
	f.requireText(locales.HarExportSuccess("1", "0", "0"))

	// The next export follows the saved value.
	exporter.Export(logic.ExportHAR, ExportOptions{IDs: []uint64{1}})
	f.settle()
	if !slices.Equal(f.harRedact, []bool{false, true}) {
		t.Fatalf("redact = %v", f.harRedact)
	}
	f.requireText(locales.HarExportSuccessRedacted("1", "0", "0"))
}

func TestUnsavedRedactionDoesNotAffectHARExport(t *testing.T) {
	f := newFixture(t, entry(1, "a.test"))
	f.data.Settings.BeginEdit()
	f.data.Settings.Draft.ExportConfig.RedactHAR = true
	f.data.Settings.SyncDirty()
	f.workspace.exporter.Export(logic.ExportHAR, ExportOptions{})
	f.settle()
	if !slices.Equal(f.harRedact, []bool{false}) || !f.data.Settings.Dirty() {
		t.Fatalf("redact = %v, dirty = %t", f.harRedact, f.data.Settings.Dirty())
	}
}

func TestHARRedactionReachesCaptureAndHistoryExports(t *testing.T) {
	f := newHistoryFixture(t)
	f.saveRedactHAR(true)
	f.workspace.exporter.Export(logic.ExportHAR, ExportOptions{})
	f.settle()
	f.workspace.exporter.Export(logic.ExportHAR, ExportOptions{HistoryKey: "k1", IDs: []uint64{11}})
	f.settle()
	if !slices.Equal(f.exported, []string{"har:/tmp/x.har:[]", "history-har:k1:/tmp/x.har"}) || !slices.Equal(f.harRedact, []bool{true, true}) {
		t.Fatalf("exported = %v, redact = %v", f.exported, f.harRedact)
	}
}

func TestOtherExportsNeverReadHARRedaction(t *testing.T) {
	f := newFixture(t, entry(1, "a.test"), entry(2, "b.test"))
	f.saveRedactHAR(true)
	reads := 0
	exporter := f.workspace.exporter
	redact := exporter.RedactHAR
	exporter.RedactHAR = func() bool {
		reads++
		return redact()
	}
	for _, format := range []logic.TrafficExportFormat{logic.ExportCSV, logic.ExportRequest, logic.ExportRequestHeaders, logic.ExportResponseBody, logic.ExportRequestResponse} {
		exporter.Export(format, ExportOptions{IDs: []uint64{1, 2}})
		f.settle()
	}
	if reads != 0 || len(f.harRedact) != 0 || len(f.exported) != 5 {
		t.Fatalf("reads = %d, redact = %v, exported = %v", reads, f.harRedact, f.exported)
	}
	exporter.Export(logic.ExportHAR, ExportOptions{IDs: []uint64{1, 2}})
	f.settle()
	if reads != 1 || !slices.Equal(f.harRedact, []bool{true}) {
		t.Fatalf("reads = %d, redact = %v", reads, f.harRedact)
	}
}

func TestRedactedHARNoticeKeepsTheWarningRule(t *testing.T) {
	for _, result := range []proxyservice.HARWriteResult{
		{Exported: 3},
		{Exported: 0},
		{Exported: 2, Skipped: 1},
		{Exported: 2, MissingBodies: 1},
	} {
		plain, plainWarn := harExportNotice(result)
		result.Redacted = true
		redacted, warn := harExportNotice(result)
		if warn != plainWarn {
			t.Fatalf("%+v: warning %t, unredacted %t", result, warn, plainWarn)
		}
		if plain == redacted || !strings.HasPrefix(redacted, strings.TrimSuffix(plain, ".")) || !strings.Contains(redacted, "redacted") {
			t.Fatalf("%+v: %q / %q", result, plain, redacted)
		}
	}
	if _, warn := harExportNotice(proxyservice.HARWriteResult{Exported: 1, Redacted: true}); warn {
		t.Fatal("a complete redacted export is a warning")
	}
}

func menuCommand(t *testing.T, items []nui.MenuItem, path ...string) func() {
	t.Helper()
	for _, item := range items {
		if item.ID != path[0] {
			continue
		}
		if len(path) > 1 {
			return menuCommand(t, item.Children, path[1:]...)
		}
		if item.Disabled || item.OnSelect == nil {
			t.Fatalf("command %q disabled", path)
		}
		return item.OnSelect
	}
	t.Fatalf("missing command %q", path)
	return nil
}

func TestExportRejectsEmptyAndInvalidatedGroups(t *testing.T) {
	f := newFixture(t, entry(1, "one.test"), entry(2, "two.test"))
	e := f.workspace.exporter
	if e.Export(logic.ExportHAR, ExportOptions{IDs: []uint64{}}) {
		t.Fatal("an empty selection opened a chooser")
	}
	f.clickRow(0, "one.test")
	f.clickRow(ui.Shift, "two.test")
	openRowMenu(t, f, "one.test")
	stale := menuCommand(t, f.workspace.Table.menuItems(), "export", "export-har")
	f.data.Filter.SetSearch("one.test")
	f.settle()
	stale()
	f.requireSelection([]uint64{1}, 1, false)
	f.data.Filter.SetSearch("absent")
	f.settle()
	stale()
	f.requireSelection(nil, 0, false)
	if f.pickedName != "" || len(f.exported) > 0 || e.Busy() || f.data.Traffic.SelectedCount != 0 {
		t.Fatal("invalidated selection reached the chooser")
	}
	var whole bool
	e.Host.ExportLiveHAR = func(req proxyservice.HARExportRequest) (proxyservice.HARWriteResult, error) {
		whole = req.TrafficIDs == nil
		return proxyservice.HARWriteResult{Exported: 2}, nil
	}
	if !e.Export(logic.ExportHAR, ExportOptions{}) {
		t.Fatal("whole capture was rejected")
	}
	f.settle()
	if !whole {
		t.Fatal("explicit whole capture lost nil scope")
	}
}

func TestExportChooserDoesNotCrossGeneration(t *testing.T) {
	for _, format := range []logic.TrafficExportFormat{logic.ExportHAR, logic.ExportCSV} {
		t.Run(string(format), func(t *testing.T) {
			f := newFixture(t, entry(1, "one.test"))
			e := f.workspace.exporter
			var generation atomic.Uint64
			started, release := make(chan struct{}), make(chan struct{})
			e.Host.Generation = generation.Load
			e.Host.PickSavePath = func(string, string, string) (string, error) { close(started); <-release; return "/existing", nil }
			if !e.Export(format, ExportOptions{IDs: []uint64{1}}) {
				t.Fatal("export rejected")
			}
			<-started
			generation.Add(1)
			f.data.Traffic.ResetState()
			close(release)
			f.settle()
			if len(f.exported) != 0 || e.Busy() {
				t.Fatal("replaced capture reached a writer")
			}
		})
	}
}

func TestHistoryReplacementRejectsOldMenuActions(t *testing.T) {
	h := newHistoryFixture(t)
	h.history.entries["k1"] = []*logic.TrafficEntry{entry(1, "old.test")}
	h.history.entries["k2"] = []*logic.TrafficEntry{entry(1, "new.test")}
	f := h.fixture
	f.workspace.openHistory("k1")
	f.settle()
	f.workspace.HistoryTable.deps.OpenDetailWindow = func(*logic.TrafficEntry, string) { t.Fatal("opened obsolete history row") }
	openRowMenu(t, f, "old.test")
	table := f.workspace.HistoryTable
	items := table.menuItems()
	remove := menuCommand(t, items, "delete")
	inspect := menuCommand(t, items, "show-details")
	openWindow := menuCommand(t, items, "view-in-window")
	export := menuCommand(t, items, "export", "export-har")
	f.workspace.openHistory("k2")
	f.settle()
	f.clickRow(0, "new.test")
	remove()
	inspect()
	openWindow()
	export()
	f.settle()
	if table.menu.Peek() || len(table.rows) != 1 || table.rows[0].Host != "new.test" || f.pickedName != "" || table.source.ShowDetail() {
		t.Fatal("old actions escaped their history")
	}
}

func TestIdlePatchUpdatesVisibleValueAndSortedOrder(t *testing.T) {
	f := newFixture(t, entry(1, "z.test"), entry(2, "b.test"))
	table := f.workspace.Table
	f.clickRow(0, "z.test")
	before := table.items.Peek()
	updated := entry(1, "c.test")
	updated.Revision = 2
	updated.StatusCode = 418
	f.deliver(updated)
	f.requireText("418")
	f.requireText("c.test")
	f.requireNoText("z.test")
	f.requireSelection([]uint64{1}, 1, false)
	if &before[0] != &table.items.Peek()[0] || table.source.SelectedEntry() != updated {
		t.Fatal("patch replaced order or left stale detail")
	}
	table.sort.Set(ui.SortOrder{Column: string(logic.ColumnHost)})
	f.settle()
	if &before[0] == &table.items.Peek()[0] || !slices.Equal(rowIDs(table), []uint64{2, 1}) {
		t.Fatal("reorder did not replace membership")
	}
	f.requireSelection([]uint64{1}, 1, false)
	var ids []uint64
	f.workspace.exporter.Host.ExportLive = func(_ context.Context, r proxyservice.TrafficExportRequest) (proxyservice.TrafficExportResult, error) {
		ids = r.TrafficIDs
		return proxyservice.TrafficExportResult{Exported: len(ids)}, nil
	}
	f.clickRow(ui.Shift, "b.test")
	f.workspace.Table.exportSelection(logic.ExportCSV, table.selectedEntries())
	f.settle()
	if !slices.Equal(ids, []uint64{2, 1}) {
		t.Fatalf("display order became %v", ids)
	}
}
