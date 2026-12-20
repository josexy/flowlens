package capture

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/inspect"
	"github.com/josexy/flowlens/internal/desktop/internal/rendertest"
	"github.com/josexy/flowlens/internal/desktop/logic"
	"github.com/josexy/flowlens/internal/desktop/store"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	proxyservice "github.com/josexy/flowlens/internal/services/proxy_service"
	"github.com/josexy/flowlens/locales"
)

func (f *fixture) attachDetailPanel(history bool) *Table {
	table := f.workspace.Table
	var data inspect.DetailSource = inspect.LiveData{Traffic: f.data.Traffic}
	if history {
		table = f.workspace.HistoryTable
		data = store.HistoryDetailData{History: f.data.History}
	}
	panel := inspect.NewPanel(data, inspect.Dependencies{Runtime: f.data.Runtime, Settings: f.data.Settings, Notifier: f.notifier})
	panel.OnClose = table.CloseDetails
	if history {
		f.workspace.HistoryDetail, f.workspace.ReleaseHistoryDetail = panel.Build, panel.Release
	} else {
		f.workspace.Detail, f.workspace.ReleaseDetail = panel.Build, panel.Release
	}
	return table
}

func (f *fixture) trackBodyReads() <-chan uint64 {
	reads := make(chan uint64, 12)
	f.backend.readBody = func(id uint64) (*proxyservice.TrafficBodyView, error) {
		reads <- id
		return &proxyservice.TrafficBodyView{ResponseBody: fmt.Sprint(id)}, nil
	}
	return reads
}

func TestDetailWindowsFollowOnlyTheirOwnSource(t *testing.T) {
	a, b := entry(11, "a.test"), entry(12, "b.test")
	f := newHistoryFixture(t, a, b)
	mount := func(pin *store.PinnedDetail, e *logic.TrafficEntry) *ui.Tester {
		var src inspect.DetailSource = inspect.LiveData{Traffic: pin.Live}
		if pin.History != nil {
			src = store.HistoryDetailData{History: pin.History}
		}
		view := inspect.NewWindow(src, inspect.Dependencies{
			Runtime: f.data.Runtime, Settings: f.data.Settings, Notifier: &widgets.Notifier{},
		}, nil, e, pin.History != nil)
		pin.OnExpire = view.Release
		w := rendertest.New(t, view.Build, 1120, 760)
		w.SetLocale("en")
		t.Cleanup(func() { pin.Close(); view.Release() })
		return w
	}
	first := mount(f.data.Traffic.PinDetail(a), a)
	second := mount(f.data.Traffic.PinDetail(b), b)
	f.click("session one")
	history := f.data.History.Traffic
	saved := mount(history.PinDetail(history.Entries[0]), history.Entries[0])
	f.settle()
	update := func(id uint64, status int) {
		f.data.Events.Dispatch(proxyservice.LiveBatch{Events: []proxyservice.LiveEvent{
			proxyservice.TrafficPatchEvent{Patch: logic.TrafficPatch{TrafficID: id, Revision: 2,
				ResponseHeaders: &proxyservice.TrafficResponseHeadersPatch{StatusCode: status, Proto: "HTTP/2.0"}}},
		}})
		for _, w := range []*ui.Tester{first, second, saved} {
			w.Frame()
		}
	}
	update(a.ID, 201)
	if !first.HasText("201") || second.HasText("201") || saved.HasText("201") || !saved.HasText(history.Entries[0].URL) {
		t.Fatal("live patch reached the wrong viewer")
	}
	if err := first.Click(locales.DetailWindowStack()); err != nil {
		t.Fatal(err)
	}
	update(b.ID, 204)
	if !second.HasText("204") || first.HasText("204") || !second.HasText(locales.DetailWindowStack()) || !first.HasText(locales.DetailWindowSideBySide()) {
		t.Fatal("windows shared layout or status")
	}
	f.data.Workspace.CloseTab(logic.HistoryTabKey)
	f.settle()
	saved.Frame()
	if !saved.HasText(locales.DetailWindowExpired()) || !first.HasText("201") {
		t.Fatal("closing history affected live windows")
	}
}

func TestLiveDetailReadsOnlyForVisibleBodyTabs(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprintf("dark=%t", dark), func(t *testing.T) {
			f := newHistoryFixture(t, manyEntries(1)...)
			f.setDark(dark)
			f.attachDetailPanel(false)
			reads := f.trackBodyReads()
			f.openDetails("host1.test")
			if len(reads) != 0 {
				t.Fatal("default tabs loaded the body")
			}
			f.click(locales.DetailRequestBody())
			if len(reads) != 1 || f.data.Traffic.BodyView == nil {
				t.Fatal("visible body was not loaded")
			}
			f.click("session one")
			f.requireText("saved.test")
			if f.data.Traffic.BodyView != nil {
				t.Fatal("hidden capture retained the live body")
			}
			f.click("Capture")
			if len(reads) != 2 || f.data.Traffic.BodyView == nil {
				t.Fatalf("body did not reload once on return, calls = %d", len(reads))
			}
			f.click(locales.DetailOverview())
			if f.data.Traffic.BodyView != nil || len(reads) != 2 {
				t.Fatal("leaving the body tab retained or reloaded the body")
			}
		})
	}
}

func TestLivePayloadSwitchKeepsCompletePaneUntilDelivery(t *testing.T) {
	for _, mode := range []string{"raw", "request", "response", "websocket", "keyboard"} {
		t.Run(mode, func(t *testing.T) {
			rows := manyEntries(3)
			for _, row := range rows {
				if mode == "websocket" {
					row.Type = "wss"
				}
			}
			f := newHistoryFixture(t, rows...)
			table := f.attachDetailPanel(false)
			for i := range rows {
				value := fmt.Sprintf("payload-%d", i+1)
				f.backend.bodies[rows[i].ID] = &proxyservice.TrafficBodyView{
					RequestBody: value, ResponseBody: value,
					WebSocketMessages: []*proxyservice.WebSocketMessage{{Direction: "receive", MsgType: "text", Data: value, DataSize: len(value)}},
				}
			}
			f.openDetails(rows[0].Host)
			switch mode {
			case "request", "keyboard":
				f.click(locales.DetailRequestBody())
			case "raw":
				f.click(locales.DetailRaw())
			case "response":
				f.click(locales.DetailResponseBody())
			}
			table.focusList()
			f.settle()
			traffic := f.data.Traffic
			check := func(value string, disabled bool) {
				t.Helper()
				if mode == "websocket" {
					f.requireText(value)
					return
				}
				editor, ok := f.tester.AccessByRole(ui.RoleTextField, "Code editor")
				if !ok || editor.Disabled != disabled || !strings.Contains(editor.Value, value) {
					t.Fatalf("want %s, disabled=%t, got %+v", value, disabled, editor)
				}
			}
			check("payload-1", false)
			// Keep completed reads queued until after the selection frames.
			for i := 1; i <= 2; i++ {
				if mode == "keyboard" {
					f.tester.Key(0, ui.KeyDown)
					f.tester.Advance(keyboardDetailDelay)
				} else if err := f.tester.Click(rows[i].Host); err != nil {
					t.Fatal(err)
				}
				f.data.Runtime.Jobs.Wait()
				if traffic.Selected.ID != rows[i].ID || traffic.BodyView != nil || !traffic.BodyViewLoading || traffic.RetainedDetail() == nil {
					t.Fatal("displayed payload leaked into the selection or disappeared before delivery")
				}
				check("payload-1", true)
			}
			f.window.Drain()
			f.tester.Frame()
			check("payload-3", false)
			if traffic.RetainedDetail() != nil || traffic.BodyView.ResponseBody != "payload-3" {
				t.Fatal("latest delivery did not replace the retained view")
			}
		})
	}
}

func TestKeyboardDetailBurst(t *testing.T) {
	for _, history := range []bool{false, true} {
		for _, dark := range []bool{false, true} {
			t.Run(fmt.Sprintf("history=%t/dark=%t", history, dark), func(t *testing.T) {
				rows := manyEntries(8)
				for _, r := range rows {
					r.Response = &proxyservice.HTTPMessage{HeaderFields: []proxyservice.HTTPHeaderField{{Name: "X-Row", Value: "detail-" + r.Host}}}
				}
				f := newHistoryFixture(t, rows...)
				f.setDark(dark)
				table := f.attachDetailPanel(history)
				if history {
					f.history.entries["k1"] = rows
					f.click("session one")
				}
				f.openDetails(rows[0].Host)
				f.requireText("detail-host1.test")
				reads := f.trackBodyReads()
				// Each key advances a frame. The burst spans more than one delay.
				for _, id := range []uint64{2, 3, 4, 5, 6, 5, 4, 3} {
					key := ui.KeyDown
					if table.active.Peek() > id {
						key = ui.KeyUp
					}
					f.tester.Key(0, key)
					if table.inspected.Peek() != id || table.source.SelectedEntry().ID != id || !slices.Equal(table.selectedIDs(), []uint64{id}) {
						t.Fatalf("row %d did not become the immediate selection and action target", id)
					}
					f.requireText("detail-host1.test")
					f.requireNoText("detail-host3.test")
					if history && f.data.History.Traffic.DetailLoading {
						t.Fatal("started an intermediate history read")
					}
				}
				if copy, ok := f.tester.AccessNamed(locales.DetailCopyResponseHeadersText()); !ok || !copy.Disabled {
					t.Fatal("previous detail remained actionable")
				}
				if closeButton, ok := f.tester.AccessNamed(locales.DetailClosePanel()); !ok || closeButton.Disabled {
					t.Fatal("close unavailable during navigation")
				}
				f.tester.Advance(60 * time.Millisecond)
				f.data.Runtime.Jobs.Wait()
				if !table.source.Details().DetailDeferred() || len(reads) != 0 {
					t.Fatal("inspection started before the last movement settled")
				}
				f.tester.Advance(60 * time.Millisecond)
				f.settle()
				f.requireNoText("detail-host1.test")
				f.requireText("detail-host3.test")
				if table.source.Details().DetailDeferred() || !f.tester.Focused(locales.TrafficColumns()) {
					t.Fatal("inspection never resumed or stole keyboard focus")
				}
				if history {
					if f.data.History.Traffic.BodyView != nil || f.data.History.Traffic.DetailEntry.ID != 3 {
						t.Fatal("expected only the last history row's metadata")
					}
				} else {
					if len(reads) != 0 || f.data.Traffic.BodyView != nil {
						t.Fatal("live headers loaded a body")
					}
					f.click(locales.DetailRequestBody())
					if body := f.data.Traffic.BodyView; len(reads) != 1 || <-reads != 3 || body == nil || body.ResponseBody != "3" {
						t.Fatal("expected only the last live body on demand")
					}
				}
			})
		}
	}
}

func TestKeyboardDetailRangeAndPatch(t *testing.T) {
	f := newFixture(t, manyEntries(6)...)
	f.attachDetailPanel(false)
	f.openDetails("host1.test")
	f.click(locales.DetailRequestBody())
	f.workspace.Table.focusList()
	reads := f.trackBodyReads()
	for _, key := range []ui.Key{ui.KeyDown, ui.KeyDown, ui.KeyDown, ui.KeyDown, ui.KeyUp, ui.KeyUp} {
		f.tester.Key(ui.Shift, key)
	}
	f.requireSelection([]uint64{1, 2, 3}, 3, true)
	// Incoming traffic must neither start a read nor postpone the deadline.
	f.tester.Advance(40 * time.Millisecond)
	latest := entry(3, "updated.test")
	latest.Revision = 2
	f.data.Traffic.AddOrUpdate(latest)
	f.data.Traffic.FlushPending()
	f.tester.Frame()
	f.data.Runtime.Jobs.Wait()
	if len(reads) != 0 || f.data.Traffic.Selected != latest || !f.data.Traffic.DetailDeferred() {
		t.Fatalf("a range change or patch bypassed the wait: %d reads, selected %v, deferred %t", len(reads), f.data.Traffic.Selected, f.data.Traffic.DetailDeferred())
	}
	f.tester.Advance(50 * time.Millisecond)
	f.data.Runtime.Jobs.Wait()
	if len(reads) != 1 || <-reads != 3 || f.data.Traffic.DetailDeferred() {
		t.Fatal("expected a single read for the updated row at the original deadline")
	}
	f.settle()
}

func TestKeyboardDetailHistoryReplacement(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(fmt.Sprintf("fail=%t", fail), func(t *testing.T) {
			f := newHistoryFixture(t)
			f.attachDetailPanel(true)
			f.history.entries["k2"] = []*logic.TrafficEntry{entry(12, "reused.test")}
			if fail {
				f.history.entries["k2"] = append(f.history.entries["k2"], entry(12, "duplicate.test"))
			}
			f.click("session one")
			f.openDetails("saved.test")
			f.tester.Key(0, ui.KeyDown)
			traffic := f.data.History.Traffic
			if !traffic.DetailDeferred() || traffic.Selected.ID != 12 {
				t.Fatal("missing deferred history selection")
			}
			beginHistoryLoad(f, "k2")
			f.data.History.Filter.SetSearch(".test")
			f.tester.Advance(time.Second)
			if traffic.DetailLoading || traffic.DetailEntry != nil {
				t.Fatal("previous session started a read while being replaced")
			}
			f.settle()
			if fail {
				if traffic.Key != "k1" || traffic.DetailEntry == nil || traffic.DetailEntry.Host != "other.test" {
					t.Fatal("failed replacement did not restore the selected history detail")
				}
			} else if traffic.Key != "k2" || traffic.Selected != nil || traffic.DetailEntry != nil || traffic.ShowDetailPanel {
				t.Fatal("replacement session inherited deferred details")
			}
		})
	}
}

func TestKeyboardDetailInterruption(t *testing.T) {
	for _, action := range []string{"enter", "click-current", "click-other", "double-click", "close", "filter", "delete", "reset", "unmount"} {
		t.Run(action, func(t *testing.T) {
			f := newHistoryFixture(t, manyEntries(4)...)
			f.attachDetailPanel(false)
			f.openDetails("host1.test")
			f.click(locales.DetailRequestBody())
			f.workspace.Table.focusList()
			reads := f.trackBodyReads()
			f.tester.Key(ui.Shift, ui.KeyDown)
			f.requireSelection([]uint64{1, 2}, 2, true)
			if !f.data.Traffic.DetailDeferred() {
				t.Fatal("range selection started a read")
			}
			f.tester.Key(0, ui.KeyDown)
			f.requireSelection([]uint64{3}, 3, true)
			if !f.data.Traffic.DetailDeferred() {
				t.Fatal("no pending keyboard choice")
			}
			var expect uint64
			switch action {
			case "enter":
				f.tester.Key(0, ui.KeyEnter)
				expect = 3
			case "click-current":
				f.clickRow(0, "host3.test")
				expect = 3
			case "click-other":
				f.clickRow(0, "host4.test")
				expect = 4
			case "double-click":
				// MyGo counts clicks on the same native row.
				f.clickRow(0, "host3.test")
				f.doubleClickRow("host3.test")
				f.requireSelection([]uint64{3}, 3, false)
				expect = 3
			case "close":
				f.click(locales.DetailClosePanel())
				f.requireSelection([]uint64{3}, 3, false)
			case "filter":
				f.data.Filter.SetSearch("host1.test")
			case "delete":
				f.data.Traffic.Delete([]uint64{3})
			case "reset":
				f.data.Traffic.ResetState()
				f.deliver(entry(3, "reused.test"))
			case "unmount":
				f.click("session one")
			}
			f.data.Runtime.Jobs.Wait()
			if expect != 0 && (len(reads) != 1 || <-reads != expect) {
				t.Fatal("explicit selection did not start the expected read immediately")
			}
			f.tester.Advance(time.Second)
			f.settle()
			if len(reads) != 0 || f.data.Traffic.RetainedDetail() != nil || f.workspace.Table.stopDetailDelay != nil {
				t.Fatal("obsolete navigation loaded or retained a detail")
			}
			if action == "unmount" {
				f.click("Capture")
				f.requireSelection([]uint64{3}, 3, true)
				if len(reads) != 1 || <-reads != 3 {
					t.Fatal("returning did not inspect the last selected row")
				}
			}
		})
	}
}
