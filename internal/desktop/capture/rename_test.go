package capture

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/internal/menutest"
	"github.com/josexy/flowlens/internal/desktop/internal/rendertest"
	"github.com/josexy/flowlens/internal/desktop/logic"
	historyservice "github.com/josexy/flowlens/internal/services/history_service"
	proxyservice "github.com/josexy/flowlens/internal/services/proxy_service"
	"github.com/josexy/flowlens/locales"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

func (f *historyFixture) openRename(label string) {
	f.t.Helper()
	if err := menutest.Open(f.tester, f.settle, label); err != nil {
		f.t.Fatal(err)
	}
	f.choose(locales.HistoryRename())
	if !f.tester.Focused(locales.HistoryRename()) {
		f.t.Fatal("rename input did not autofocus")
	}
}

func (f *fixture) typeRename(name string) {
	f.t.Helper()
	f.tester.Key(ui.Cmd, ui.KeyA)
	f.tester.Type(name)
	f.tester.Frame()
}

func TestSavedHistoryRenameWorkflow(t *testing.T) {
	f := newHistoryFixture(t)
	f.history.entries["k1"] = manyEntries(200)
	f.click("session one")
	table, traffic := f.workspace.HistoryTable, f.data.History.Traffic
	table.replaceSelection(105)
	traffic.Select(table.rows[105])
	traffic.SetShowDetailPanel(true)
	f.workspace.HistoryDetail = func(_ nui.Theme) { ui.Text("kept detail") }
	f.settle()
	table.list.ScrollTo(100, s.Start)
	f.settle()
	first, _ := table.list.Visible()
	entries, version, selected, detail := traffic.Entries, traffic.EntriesVersion, traffic.Selected, traffic.DetailEntry
	staleMeta := f.data.History.MetadataFor("k1")

	// Open via keyboard context menu, prefill, save with Enter, and verify consumers.
	f.tester.Key(ui.Shift, ui.KeyF10)
	f.settle()
	f.choose(locales.HistoryRename())
	if !f.tester.Focused(locales.HistoryRename()) || f.workspace.alias.draft.Peek() != "session one" || f.workspace.alias.historyKey != "k1" {
		t.Fatal("rename dialog did not autofocus or bind to k1")
	}
	f.typeRename("  checkout-debug  ")
	f.tester.Key(0, ui.KeyEnter)
	f.settle()
	if f.workspace.alias.open.Peek() || f.workspace.alias.saving.Peek() {
		t.Fatal("successful rename stayed open")
	}
	f.requireText("checkout-debug")
	if got := f.data.Workspace.FindTab(logic.HistoryTabKey).Title; got != "checkout-debug" {
		t.Fatalf("tab title = %q", got)
	}
	if got := f.workspace.categoryDataset().label; got != locales.CategorySourceHistory("checkout-debug") {
		t.Fatalf("category label = %q", got)
	}
	if traffic.Selected != selected || traffic.DetailEntry != detail || traffic.EntriesVersion != version || &traffic.Entries[0] != &entries[0] {
		t.Fatal("rename replaced open history state")
	}
	if after, _ := table.list.Visible(); after != first {
		t.Fatalf("scroll moved: %d -> %d", first, after)
	}
	f.workspace.historyMenuItems(staleMeta)[0].Children[1].OnSelect()
	f.settle()
	if f.pickedName != "checkout-debug.har" {
		t.Fatalf("full export hint = %q", f.pickedName)
	}
	table.exportSelection(logic.ExportHAR, entries[:2])
	f.settle()
	if f.pickedName != "checkout-debug-selection.har" {
		t.Fatalf("selection export hint = %q", f.pickedName)
	}

	// Clearing name falls back to date and survives list refresh.
	f.openRename("checkout-debug")
	f.typeRename(" \t ")
	f.tester.Key(0, ui.KeyEnter)
	f.settle()
	cleared := f.data.History.MetadataFor("k1")
	if cleared.Alias != "" || f.data.Workspace.FindTab(logic.HistoryTabKey).Title != historyTabTitle(cleared) {
		t.Fatalf("cleared state = %+v", cleared)
	}
	f.workspace.historyMenuItems(cleared)[0].Children[1].OnSelect()
	f.settle()
	if f.pickedName != "k1.har" {
		t.Fatalf("cleared export hint = %q", f.pickedName)
	}

	// List refresh reorders items while modal stays bound to k1, and updates inactive tab titles.
	f.openRename(historyLabel(cleared))
	f.typeRename("bound-to-k1")
	f.history.list = append([]*proxyservice.HistoryMetadata{{Key: "new", Alias: "newest", CreatedAt: 1800000000000}}, f.history.list...)
	f.data.History.LoadList()
	f.settle()
	f.click(locales.CommonSave())
	if f.data.History.MetadataFor("k1").Alias != "bound-to-k1" || f.data.History.Metadata[0].Alias != "newest" {
		t.Fatal("rename followed old index instead of session identity")
	}

	f.data.Workspace.ActivateCapture()
	updated := *f.history.list[1]
	updated.Alias = "from-refresh"
	f.history.list[1] = &updated
	f.data.History.LoadList()
	f.settle()
	if f.data.Workspace.FindTab(logic.HistoryTabKey).Title != "from-refresh" || f.data.Workspace.ActiveKey != logic.CaptureTabKey {
		t.Fatal("refresh failed to sync inactive history tab title")
	}
}

func TestSavedHistoryRenameCommitsComposition(t *testing.T) {
	for _, action := range []string{"mouse", "touch"} {
		t.Run(action, func(t *testing.T) {
			f := newHistoryFixture(t)
			f.openRename("session one")
			f.typeRename("case-")
			f.tester.Compose("调试", 2)
			if draft := f.workspace.alias.draft.Peek(); draft != "case-" {
				t.Fatalf("expected pending composition, draft = %q", draft)
			}
			if action == "mouse" {
				f.click(locales.CommonSave())
			} else {
				save, ok := f.tester.AccessByRole(ui.RoleButton, locales.CommonSave())
				if !ok {
					t.Fatal("save button missing")
				}
				at := save.Bounds.Center()
				f.tester.FingerDown(at)
				f.tester.FingerUp(at)
				f.settle()
			}
			if got := f.data.History.MetadataFor("k1").Alias; got != "case-调试" {
				t.Fatalf("saved alias = %q, want the full composition", got)
			}
		})
	}
}

func TestSavedHistoryRenameGuardsAndErrors(t *testing.T) {
	f := newHistoryFixture(t)
	gate := make(chan struct{})
	defer func() {
		if gate != nil {
			close(gate)
		}
	}()
	var calls atomic.Int32
	f.history.rename = func(ctx context.Context, key, alias string) (*proxyservice.HistoryMetadata, error) {
		calls.Add(1)
		select {
		case <-gate:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		return nil, errors.New("disk unavailable")
	}

	// Clear All disables Rename in the context menu.
	if err := menutest.Open(f.tester, f.settle, "session one"); err != nil {
		t.Fatal(err)
	}
	f.workspace.clearingHistory.Set(true)
	f.settle()
	if item, ok := menutest.Item(f.tester, locales.HistoryRename()); !ok || !item.Disabled {
		t.Fatal("Rename remained enabled during Clear All")
	}
	f.workspace.clearingHistory.Set(false)
	f.settle()
	f.choose(locales.HistoryRename())

	// Input enforces 120-rune limit; pending save disables controls and blocks re-entry/dismissal.
	f.typeRename(strings.Repeat("界", 121))
	if utf8.RuneCountInString(f.workspace.alias.draft.Peek()) != maxAliasLength {
		t.Fatal("input did not enforce 120 characters")
	}
	f.typeRename("retry me")
	f.tester.Key(0, ui.KeyEnter)
	for range 3 {
		f.tester.Frame()
	}
	if !f.workspace.alias.saving.Peek() {
		t.Fatal("save did not start")
	}
	for _, label := range []string{locales.HistoryRename(), locales.CommonSave(), locales.CommonCancel()} {
		role := ui.RoleButton
		if label == locales.HistoryRename() {
			role = ui.RoleTextField
		}
		if info, ok := f.tester.AccessByRole(role, label); !ok || !info.Disabled {
			t.Fatalf("pending control remained enabled: %s", label)
		}
	}
	f.tester.Key(0, ui.KeyEscape)
	f.workspace.showHistoryAliasDialog("k2")
	f.workspace.alias.save(f.workspace)
	if !f.workspace.alias.open.Peek() || f.workspace.alias.historyKey != "k1" {
		t.Fatal("saving dialog dismissed or switched target")
	}

	// Failure keeps dialog open with draft intact; retry succeeds.
	close(gate)
	f.settle()
	gate = nil
	if calls.Load() != 1 || !f.workspace.alias.open.Peek() || f.workspace.alias.draft.Peek() != "retry me" {
		t.Fatal("failure lost draft or allowed duplicate saves")
	}
	f.requireText(locales.HistoryRenameFailed("disk unavailable"))
	f.history.rename = nil
	f.click(locales.CommonSave())
	if f.workspace.alias.open.Peek() || f.data.History.MetadataFor("k1").Alias != "retry me" {
		t.Fatal("retry failed")
	}

	// Missing history keeps dialog open until cancelled.
	f.openRename("retry me")
	f.history.list = slices.DeleteFunc(slices.Clone(f.history.list), func(md *proxyservice.HistoryMetadata) bool { return md.Key == "k1" })
	f.data.History.LoadList()
	f.settle()
	f.click(locales.CommonSave())
	if !f.workspace.alias.open.Peek() {
		t.Fatal("missing-history failure closed dialog")
	}
	f.tester.Key(0, ui.KeyEscape)
	f.settle()
	if f.workspace.alias.open.Peek() {
		t.Fatal("Escape did not dismiss idle dialog")
	}
}

func TestSavedHistoryRenameDuringExport(t *testing.T) {
	f := newHistoryFixture(t)
	gate, started := make(chan struct{}), make(chan historyservice.TrafficExportRequest, 1)
	defer func() {
		if gate != nil {
			close(gate)
		}
	}()
	exporter := f.workspace.exporter
	exporter.Host.ExportHistory = func(ctx context.Context, request historyservice.TrafficExportRequest) (proxyservice.TrafficExportResult, error) {
		started <- request
		select {
		case <-gate:
			return proxyservice.TrafficExportResult{Exported: 2}, nil
		case <-ctx.Done():
			return proxyservice.TrafficExportResult{}, ctx.Err()
		}
	}
	exporter.Export(logic.ExportCSV, ExportOptions{HistoryKey: "k1", FilenameHint: "session one"})
	request := <-started
	pump := func() {
		for range 3 {
			f.window.Drain()
			f.tester.Frame()
		}
	}
	if err := menutest.Open(f.tester, pump, "session one"); err != nil {
		t.Fatal(err)
	}
	if err := menutest.Choose(f.tester, pump, locales.HistoryRename()); err != nil {
		t.Fatal(err)
	}
	f.typeRename("during-export")
	f.tester.Key(0, ui.KeyEnter)
	for deadline := time.Now().Add(5 * time.Second); f.workspace.alias.open.Peek() && time.Now().Before(deadline); {
		pump()
		time.Sleep(time.Millisecond)
	}
	if f.workspace.alias.open.Peek() || f.data.History.MetadataFor("k1").Alias != "during-export" || !exporter.Busy() || request.Key != "k1" {
		t.Fatal("rename failed or disturbed active export")
	}
	close(gate)
	f.settle()
	gate = nil
	if exporter.Busy() || f.data.History.MetadataFor("k1").Alias != "during-export" {
		t.Fatal("export completion disturbed renamed metadata")
	}
}

func TestRenderHistoryRename(t *testing.T) {
	for _, language := range []string{"en", "zh-Hans"} {
		for _, dark := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s-dark=%t", language, dark), func(t *testing.T) {
				f := newHistoryFixture(t)
				i18n.SetLocaleFunc(func() string { return language })
				f.tester.SetLocale(language)
				f.setDark(dark)
				rendertest.SettleTheme(f.tester)
				f.click("session one")
				f.openRename("session one")
				f.tester.Advance(time.Second)
				f.settle()
				rendertest.Shoot(t, f.tester, "rename-dialog-"+t.Name())
			})
		}
	}
}
