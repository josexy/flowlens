package store

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/internal/rendertest"
	"github.com/josexy/flowlens/internal/desktop/runtime/runtimetest"
	appservice "github.com/josexy/flowlens/internal/services/app_service"
	breakpointservice "github.com/josexy/flowlens/internal/services/breakpoint_service"
	proxyservice "github.com/josexy/flowlens/internal/services/proxy_service"
	settingservice "github.com/josexy/flowlens/internal/services/setting_service"
	shortcutservice "github.com/josexy/flowlens/internal/services/shortcut_service"
)

func TestMountedStoreBindingsSeeReconciledState(t *testing.T) {
	rt := NewRuntime()
	window := &runtimetest.Window{}
	rt.Dispatcher.SetMain(window)
	t.Cleanup(rt.Close)
	data := New(rt, Dependencies{Proxy: fakeProxyStatus{}, Updater: &fakeUpdater{}, BreakpointQueue: &breakpointQueueFake{}})
	var events proxyservice.Events
	data.Proxy.Initialize(&events)
	t.Cleanup(data.Proxy.Cleanup)
	t.Cleanup(data.BreakpointQueue.Cleanup)
	mounts, reads := 0, 0
	tester := rendertest.New(t, func() {
		mounts++
		ui.Column().Children(func() {
			ui.Text(func() string {
				reads++
				data.Workbench.Observe()
				data.Proxy.Observe()
				data.Updater.Observe()
				data.BreakpointQueue.Observe()
				return fmt.Sprintf("%s %t %d %d/%d %t", data.Workbench.ActiveSection, data.Proxy.Status.Running, data.Updater.Snapshot.Revision, data.BreakpointQueue.SelectedID, len(data.BreakpointQueue.Items), data.ShuttingDown())
			})
		})
	}, 620, 180)
	require := func(text string) {
		t.Helper()
		tester.Frame()
		if !tester.HasText(text) || mounts != 1 {
			t.Fatalf("wanted %q, got %v across %d mounts", text, tester.Texts(), mounts)
		}
	}
	require("capture false 0 0/0 false")
	data.Workbench.ShowSection(WorkspaceBreakpoints)
	events.Status.Publish(proxyservice.ProxyStatus{Revision: 2, Running: true})
	window.Drain()
	data.Updater.ApplySnapshot(updaterSnapshot(3, appservice.UpdatePhaseAvailable))
	before := reads
	data.BreakpointQueue.apply(9, []breakpointservice.Pending{{PauseID: 42}})
	require("breakpoints true 3 42/1 false")
	if reads != before+1 {
		t.Fatalf("queue published %d times", reads-before)
	}
	before = reads
	data.Workbench.ShowSection(WorkspaceBreakpoints)
	events.Status.Publish(proxyservice.ProxyStatus{Revision: 1})
	data.Updater.ApplySnapshot(updaterSnapshot(2, appservice.UpdatePhaseIdle))
	data.BreakpointQueue.apply(8, nil)
	window.Drain()
	require("breakpoints true 3 42/1 false")
	if reads != before {
		t.Fatal("obsolete result woke a mounted binding")
	}
	data.BeginShutdown()
	require("breakpoints true 3 42/1 true")
}

func TestSettingsPublishPreviewRollbackAndShortcutsToIdleWindow(t *testing.T) {
	h := newHarness(t, nil, nil)
	t.Cleanup(h.rt.Close)
	s := h.store
	s.BeginEdit()
	tester := rendertest.New(t, func() {
		ui.Text(func() string {
			_, bound := s.Shortcuts().Overrides["app.save"]
			return fmt.Sprintf("%s %t", s.Theme().PrimaryColor, bound)
		})
	}, 300, 80)
	s.Draft.CommonConfig.ThemePrimaryColor = "rose"
	s.PreviewDraftAppearance()
	tester.Frame()
	if !tester.HasText("rose false") {
		t.Fatal(tester.Texts())
	}
	s.EndEdit()
	s.ShortcutsChanged(shortcutservice.ShortcutApplyResult{Applied: true, Config: &settingservice.ShortcutConfig{Overrides: map[string]settingservice.ShortcutOverride{"app.save": {}}}})
	tester.Frame()
	if !tester.HasText("blue true") {
		t.Fatal(tester.Texts())
	}
}

func TestReinitializedSubscriptionsRejectQueuedResults(t *testing.T) {
	f := newUpdaterFixture(t, updaterSnapshot(1, appservice.UpdatePhaseIdle))
	f.initialize()
	f.updates.Publish(updaterSnapshot(10, appservice.UpdatePhaseAvailable))
	f.store.Cleanup()
	f.initialize()
	if f.store.Snapshot.Revision != 1 || f.updates.count() != 1 {
		t.Fatalf("stale update %+v", f.store.Snapshot)
	}
	f.store.Cleanup()
	proxy := NewProxyStore(f.rt, fakeProxyStatus{})
	var events proxyservice.Events
	proxy.Initialize(&events)
	events.Status.Publish(proxyservice.ProxyStatus{Revision: 7, Running: true})
	events.DNSCache.Publish(proxyservice.DNSCacheStatus{EntryCount: 17})
	proxy.Initialize(&events)
	defer proxy.Cleanup()
	f.window.Drain()
	if proxy.Status.Running || proxy.DNSCache.EntryCount != 0 {
		t.Fatal("stale proxy subscription was still active")
	}
}
