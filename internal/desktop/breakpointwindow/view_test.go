package breakpointwindow

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
	codeeditor "github.com/egoist/mygo/ui/editor"
	"github.com/josexy/flowlens/internal/desktop/internal/rendertest"
	"github.com/josexy/flowlens/internal/desktop/logic"
	"github.com/josexy/flowlens/internal/desktop/runtime/runtimetest"
	"github.com/josexy/flowlens/internal/desktop/store"
	"github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/flowlens/internal/pkg/database"
	breakpointservice "github.com/josexy/flowlens/internal/services/breakpoint_service"
	settingservice "github.com/josexy/flowlens/internal/services/setting_service"
	"github.com/josexy/flowlens/locales"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

type queueBackend struct {
	mu        sync.Mutex
	items     []breakpointservice.Pending
	revision  uint64
	err       error
	decisions []breakpointservice.Decision
}

func (b *queueBackend) List() (uint64, []breakpointservice.Pending) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.revision, slices.Clone(b.items)
}
func (b *queueBackend) ReadBody(ctx context.Context, id uint64) ([]byte, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, item := range b.items {
		if item.PauseID == id && (item.StatusCode == 204 || item.StatusCode == 304) {
			return nil, ctx.Err()
		}
	}
	return []byte(`{"message":"paused"}`), ctx.Err()
}
func (b *queueBackend) Resolve(id uint64, d breakpointservice.Decision) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.decisions = append(b.decisions, d)
	if b.err != nil {
		return b.err
	}
	b.items = slices.DeleteFunc(b.items, func(p breakpointservice.Pending) bool { return p.PauseID == id })
	b.revision++
	return nil
}
func (b *queueBackend) ResolveAll(action breakpointservice.Action) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.decisions = append(b.decisions, breakpointservice.Decision{Action: action})
	b.items = nil
	b.revision++
	return nil
}

type fixture struct {
	data    *store.Store
	view    *View
	tester  *ui.Tester
	window  *runtimetest.Window
	backend *queueBackend
}

func newFixture(t *testing.T, configure ...func(*queueBackend)) *fixture {
	t.Helper()
	i18n.SetLocaleFunc(func() string { return "en" })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	db, err := database.OpenAt(filepath.Join(t.TempDir(), "ui.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	settings := settingservice.New(db)
	if err := settings.Load(); err != nil {
		t.Fatal(err)
	}
	rt := store.NewRuntime()
	window := &runtimetest.Window{}
	rt.Dispatcher.SetMain(window)
	t.Cleanup(rt.Close)
	b := &queueBackend{revision: 1, items: []breakpointservice.Pending{
		{PauseID: 1, Phase: breakpointservice.Request, RuleName: "Inspect API request", RuleIndex: 1, RuleCount: 2, Method: "POST", Protocol: "HTTP/1.1", URL: "https://api.example.com/users?name=Alice", OriginalURL: "https://api.example.com/users?name=Alice", StartedAtMicros: time.Now().Add(-5 * time.Second).UnixMicro(), Body: breakpointservice.BodyInfo{Editable: true, Availability: "available", ContentType: "application/json"}, Headers: []breakpointservice.HeaderField{{Name: "Content-Type", Value: "application/json"}}, Query: []breakpointservice.QueryParam{{RowID: 1, Key: "name", Value: "Alice", RawSegment: "name=Alice", HasEquals: true}}},
		{PauseID: 2, Phase: breakpointservice.Response, RuleName: "Inspect API response", RuleIndex: 1, RuleCount: 1, Method: "GET", Protocol: "HTTP/2.0", URL: "https://api.example.com/data", OriginalURL: "https://original.example.com/data", StatusCode: 600, StartedAtMicros: time.Now().Add(-2 * time.Second).UnixMicro(), Body: breakpointservice.BodyInfo{Editable: true, Availability: "available", ContentType: "application/json"}},
	}}
	for _, configure := range configure {
		configure(b)
	}
	data := store.New(rt, store.Dependencies{Settings: store.SettingsDependencies{Backend: settings}, BreakpointQueue: b})
	if err := data.Settings.Load(); err != nil {
		t.Fatal(err)
	}
	f := &fixture{data: data, view: New(data), window: window, backend: b}
	f.tester = ui.NewTester(f.view.Build, 1180, 780)
	f.tester.SetLocale("en")
	data.BreakpointQueue.Initialize()
	t.Cleanup(data.BreakpointQueue.Cleanup)
	t.Cleanup(f.view.Cleanup)
	f.await(t, func() bool { d := data.BreakpointQueue.Selected(); return d != nil && d.BodyLoaded })
	return f
}
func (f *fixture) await(t *testing.T, ready func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !ready() {
		f.window.Drain()
		f.tester.Frame()
		if time.Now().After(deadline) {
			t.Fatal("executor timed out")
		}
		time.Sleep(time.Millisecond)
	}
	f.window.Drain()
	f.tester.Frame()
}

func TestExecutorValidationRetryAndBodyIdentity(t *testing.T) {
	f := newFixture(t)
	q := f.data.BreakpointQueue
	f.view.tab = "body"
	f.tester.Frame()
	old := f.view.code
	if old == nil {
		t.Fatal("body editor missing")
	}
	f.backend.mu.Lock()
	f.backend.err = errors.New("invalid header")
	f.backend.mu.Unlock()
	if err := f.tester.Click(locales.BreakpointsExecute()); err != nil {
		t.Fatal(err)
	}
	f.await(t, func() bool { return !q.Selected().Resolving && q.Selected().Error != "" })
	if len(q.Items) != 2 || q.SelectedID != 1 {
		t.Fatal("validation released item")
	}
	q.Select(2)
	f.await(t, func() bool { return q.Selected().BodyLoaded })
	f.view.tab = "body"
	f.tester.Frame()
	if f.view.code == old {
		t.Fatal("item switch retained undo buffer")
	}
	if !slices.ContainsFunc(statusOptions(600), func(o nui.Option[int]) bool { return o.Value == 600 }) {
		t.Fatal("original status not preserved")
	}
	q.Selected().StatusCode = 204
	f.tester.Frame()
	if _, ok := f.tester.Find(locales.BreakpointsBodyless()); !ok {
		t.Fatal("bodyless status explanation missing")
	}
	q.Selected().StatusCode = 200
	f.tester.Frame()
	if f.view.code == nil {
		t.Fatal("body editor not restored")
	}
}

func TestExecutorCloseAndQuitChoicesAndActiveTicker(t *testing.T) {
	f := newFixture(t)
	v := f.view
	v.SetActive(true)
	if !f.data.Runtime.Jobs.Active("breakpoint-window:ticker") {
		t.Fatal("timer not active")
	}
	v.SetActive(false)
	if f.data.Runtime.Jobs.Active("breakpoint-window:ticker") {
		t.Fatal("hidden timer active")
	}
	closed := false
	v.Close = func() { closed = true }
	v.AskClose()
	f.tester.Frame()
	f.tester.Advance(time.Second)
	if err := f.tester.Click(locales.CommonCancel()); err != nil {
		t.Fatal(err)
	}
	f.tester.Frame()
	if closed || v.PromptPending() || len(f.data.BreakpointQueue.Items) != 2 {
		t.Fatal("cancel closed window or resolved queue")
	}
	proceeded := false
	v.AskQuit(func(ok bool) { proceeded = ok })
	f.tester.Frame()
	f.tester.Advance(time.Second)
	if err := f.tester.Click(locales.BreakpointsAbortAll()); err != nil {
		t.Fatal(err)
	}
	f.await(t, func() bool { return proceeded })
	if len(f.data.BreakpointQueue.Items) != 0 {
		t.Fatal("quit continued before queue reconciliation")
	}
}

func TestRenderBreakpointExecutor(t *testing.T) {
	for _, lang := range []string{"en", "zh-Hans"} {
		t.Run(lang, func(t *testing.T) {
			f := newFixture(t)
			i18n.SetLocaleFunc(func() string { return lang })
			f.tester.SetLocale(lang)
			setTheme := func(dark bool) {
				mode := theme.ModeLight
				if dark {
					mode = theme.ModeDark
				}
				if err := f.data.Settings.SetThemeMode(mode); err != nil {
					t.Fatal(err)
				}
				f.tester.Frame()
				f.tester.Frame()
			}
			for _, id := range []uint64{1, 2} {
				f.data.BreakpointQueue.Select(id)
				f.await(t, func() bool { return f.data.BreakpointQueue.Selected().BodyLoaded })
				phase, tabs := "request", []string{"query", "headers", "body"}
				if id == 2 {
					phase, tabs = "response", []string{"headers", "body", "original"}
				}
				for _, tab := range tabs {
					f.view.tab = tab
					rendertest.ShootThemes(t, f.tester, "breakpoint-executor-"+lang+"-"+phase+"-"+tab, setTheme)
				}
			}
			draft := f.data.BreakpointQueue.Selected()
			original := *draft
			for _, state := range []string{"streaming", "too-large", "bodyless", "loading", "binary"} {
				*draft = original
				draft.StatusCode = 200
				draft.BodyLoaded = false
				draft.BodyText, draft.BodyData = "", nil
				draft.Original.Body.Editable = false
				switch state {
				case "streaming":
					draft.Original.Body.Availability = "streaming"
					draft.Original.Body.Reason = "streaming response body"
				case "too-large":
					draft.Original.Body.Truncated = true
					draft.Original.Body.Reason = "body exceeds 8 MiB"
				case "bodyless":
					draft.StatusCode = 204
				case "loading":
					draft.BodyLoading = true
				case "binary":
					draft.BodyLoaded = true
					draft.BodyData = []byte{0, 1, 2, 3, 4}
					draft.Original.Body.Reason = "body is binary or not valid UTF-8"
				}
				f.view.tab, f.view.bodyTab = "body", "hex"
				f.view.code, f.view.hex, f.view.loaded = nil, nil, false
				rendertest.ShootThemes(t, f.tester, "breakpoint-executor-"+lang+"-"+state, setTheme)
			}
			*draft = original
			f.view.tab = "headers"
			f.tester.Frame()
			if err := f.tester.Click(locales.DetailStatusCode()); err != nil {
				t.Fatal(err)
			}
			f.tester.Frame()
			f.tester.Key(0, ui.KeyHome)
			rendertest.ShootThemes(t, f.tester, "breakpoint-executor-"+lang+"-status-selector", setTheme)
			f.tester.Key(0, ui.KeyEscape)
			f.view.AskClose()
			f.tester.Advance(time.Second)
			rendertest.ShootThemes(t, f.tester, "breakpoint-executor-"+lang+"-close-prompt", setTheme)
			f.view.AskQuit(func(bool) {})
			rendertest.ShootThemes(t, f.tester, "breakpoint-executor-"+lang+"-quit-prompt", setTheme)
			f.view.finishPrompt(false)
			f.data.BreakpointQueue.ResolveAll(breakpointservice.Execute, nil)
			f.await(t, func() bool { return !f.data.BreakpointQueue.BulkBusy && len(f.data.BreakpointQueue.Items) == 0 })
			f.tester.Advance(time.Second)
			rendertest.ShootThemes(t, f.tester, "breakpoint-executor-"+lang+"-empty", setTheme)
		})
	}
}

func TestLargeEditableBodyUsesPlainEditor(t *testing.T) {
	f := newFixture(t)
	f.data.BreakpointQueue.Selected().BodyText = strings.Repeat("a", 512*1024)
	f.view.tab = "body"
	f.tester.Frame()
	if f.view.code.WordWrap() {
		t.Fatal("large body wraps")
	}
}

func TestExecutorStatusTransitionsRebuildBodyEditor(t *testing.T) {
	for _, status := range []int{204, 304} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			f := newFixture(t, func(b *queueBackend) {
				b.items = b.items[1:]
				b.items[0].StatusCode = status
				b.items[0].Body = breakpointservice.BodyInfo{Availability: "empty", ContentType: "image/png", Editable: false}
			})
			d := f.data.BreakpointQueue.Selected()
			f.view.tab = "body"
			f.tester.Frame()
			if f.view.code != nil || d.BodyEditable() {
				t.Fatal("original bodyless editor editable")
			}
			// Drive the real select binding, then verify the following frame's editor.
			if err := f.tester.Click(locales.DetailStatusCode()); err != nil {
				t.Fatal(err)
			}
			f.tester.Frame()
			f.tester.Key(0, ui.KeyHome)
			f.tester.Frame()
			if err := f.tester.Click("200"); err != nil {
				t.Fatal(err)
			}
			f.tester.Frame()
			if d.StatusCode != 200 || f.view.code == nil || f.view.code.State().ReadOnly {
				t.Fatal("new body editor is not writable")
			}
			first := f.view.code
			first.State().Buffer.Edit(codeeditor.Edit{Start: 0, End: 0, Text: "new body"})
			f.tester.Frame()
			if d.BodyText != "new body" || !d.BodyEdited || d.Decision(breakpointservice.Execute).BodyText == nil {
				t.Fatal("new body edit did not reach decision")
			}
			d.StatusCode = status
			f.tester.Frame()
			if f.view.code != nil {
				t.Fatal("bodyless status retained writable editor")
			}
			d.StatusCode = 200
			f.tester.Frame()
			if f.view.code == first || f.view.code.Text() != "new body" {
				t.Fatal("status transition did not rebuild editor or preserve draft")
			}
			if err := f.tester.Click(locales.BreakpointsRestore()); err != nil {
				t.Fatal(err)
			}
			f.tester.Frame()
			if d.StatusCode != status || d.BodyEdited || d.BodyText != "" || f.view.code != nil || d.HasChanges() {
				t.Fatal("restore did not restore bodyless snapshot")
			}
		})
	}
}

func TestExecutorRestoreRebuildsEditorAndTabActions(t *testing.T) {
	f := newFixture(t)
	d := f.data.BreakpointQueue.Selected()
	f.view.tab = "body"
	f.tester.Frame()
	original, editor := d.BodyText, f.view.code
	editor.State().Buffer.Edit(codeeditor.Edit{Start: 0, End: 0, Text: "edited"})
	f.tester.Frame()
	d.QueryRows[0].Value = "changed"
	d.HeaderRows[0].Value = "text/plain"
	d.Error = "invalid headers"
	f.tester.Frame()
	if err := f.tester.Click(locales.BreakpointsRestore()); err != nil {
		t.Fatal(err)
	}
	f.tester.Frame()
	if f.view.code == editor || f.view.code.Text() != original || d.HasChanges() {
		t.Fatal("restore kept edited state or undo buffer")
	}
	restore, ok := f.tester.Access(locales.BreakpointsRestore())
	if !ok || !restore.Disabled {
		t.Fatal("clean draft restore should be disabled")
	}
	for _, tab := range []string{"query", "headers"} {
		f.view.tab = tab
		f.tester.Frame()
		if err := f.tester.Click(locales.CommonClear()); err != nil {
			t.Fatal(err)
		}
		f.tester.Frame()
		if err := f.tester.Click(locales.BreakpointsRestoreTab()); err != nil {
			t.Fatal(err)
		}
		f.tester.Frame()
		if d.QueryChanged() || d.HeadersChanged() {
			t.Fatal("tab restore lost original rows")
		}
	}
}

func TestExecutorHTTP2HeaderValidation(t *testing.T) {
	for _, name := range []string{"Connection", "keep-alive", "Proxy-Connection", "Transfer-Encoding", "UPGRADE"} {
		if validHeaderName(name, "HTTP/2.0") || !validHeaderName(name, "HTTP/1.1") {
			t.Fatal("protocol name validation mismatch", name)
		}
	}
	if !validHeaderName("TE", "HTTP/2.0") || validHeaderName(":path", "HTTP/2.0") || validHeaderName("Bad Name", "HTTP/1.1") {
		t.Fatal("ordinary header validation mismatch")
	}
	f := newFixture(t)
	f.data.BreakpointQueue.Select(2)
	f.await(t, func() bool { return f.data.BreakpointQueue.Selected().BodyLoaded })
	f.data.BreakpointQueue.Selected().HeaderRows = []logic.EditableRow{{Enabled: true, Key: "Connection", Value: "close"}}
	f.tester.Frame()
	if _, ok := f.tester.Find(locales.WorkspaceHttpRequestHeaderInvalidName("Connection")); !ok {
		t.Fatal("HTTP/2 inline error missing")
	}
}

func TestExecutorCompactLayoutAndResizableQueue(t *testing.T) {
	f := newFixture(t)
	execute, ok := f.tester.Access(locales.BreakpointsExecute())
	bulk, found := f.tester.Access(locales.BreakpointsExecuteAll())
	if !ok || !found || execute.Bounds.Y > 50 || bulk.Bounds.Y < 700 || bulk.Bounds.X+bulk.Bounds.W > f.view.queueWidth {
		t.Fatal("actions are not in their respective bars", execute, bulk)
	}
	divider, ok := f.tester.AccessByRole(ui.RoleSplitter, "")
	if !ok {
		t.Fatal("queue divider missing")
	}
	x, y := divider.Bounds.X+divider.Bounds.W/2, divider.Bounds.Y+divider.Bounds.H/2
	f.tester.Press(x, y)
	f.tester.Move(x+50, y)
	f.tester.Frame()
	f.tester.CancelPress()
	if f.view.queueWidth <= 290 {
		t.Fatal("queue cannot resize", f.view.queueWidth)
	}
	f.view.queueWidth = 220
	f.tester.SetSize(960, 600)
	f.tester.Frame()
	f.tester.Frame()
	abort, ok := f.tester.Access(locales.BreakpointsAbort())
	if !ok || abort.Bounds.X+abort.Bounds.W > 960 {
		t.Fatal("main actions overflow the minimum window")
	}
	// The warning is available on demand and does not consume editor space.
	rendertest.RequireTooltip(t, f.tester, locales.BreakpointsHTTP1Note(), locales.BreakpointsHTTP1Note())
}

func TestExecutorTabLabelsMatchDetailStyle(t *testing.T) {
	cases := []struct {
		lang     string
		request  []string
		response []string
	}{
		{
			lang:     "en",
			request:  []string{"Query(1)", "Headers(1)", "Body •"},
			response: []string{"Headers(0)", "Body •", "Original Request"},
		},
		{
			lang:     "zh-Hans",
			request:  []string{"Query(1)", "请求头(1)", "请求体 •"},
			response: []string{"响应头(0)", "响应体 •", "原始请求"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.lang, func(t *testing.T) {
			f := newFixture(t)
			i18n.SetLocaleFunc(func() string { return tc.lang })
			f.tester.SetLocale(tc.lang)
			f.tester.Frame()
			for _, label := range tc.request {
				if _, ok := f.tester.AccessByRole(ui.RoleTab, label); !ok {
					t.Errorf("request tab %q not found", label)
				}
			}
			f.data.BreakpointQueue.Select(2)
			f.await(t, func() bool { return f.data.BreakpointQueue.Selected().BodyLoaded })
			for _, label := range tc.response {
				if _, ok := f.tester.AccessByRole(ui.RoleTab, label); !ok {
					t.Errorf("response tab %q not found", label)
				}
			}
		})
	}
}
