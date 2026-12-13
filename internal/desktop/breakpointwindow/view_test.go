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
		{PauseID: 1, Phase: breakpointservice.Request, RuleName: "Inspect API request", RuleIndex: 1, RuleCount: 2, Method: "POST", OriginalMethod: "POST", Path: "/users", Protocol: "HTTP/1.1", URL: "https://api.example.com/users?name=Alice", OriginalURL: "https://api.example.com/users?name=Alice", StartedAtMicros: time.Now().Add(-5 * time.Second).UnixMicro(), Body: breakpointservice.BodyInfo{Editable: true, Availability: "available", ContentType: "application/json", Size: 20}, Headers: []breakpointservice.HeaderField{{Name: "Content-Type", Value: "application/json"}}, Query: []breakpointservice.QueryParam{{RowID: 1, Key: "name", Value: "Alice", RawSegment: "name=Alice", HasEquals: true}}},
		{PauseID: 2, Phase: breakpointservice.Response, RuleName: "Inspect API response", RuleIndex: 1, RuleCount: 1, Method: "PUT", OriginalMethod: "GET", Path: "/data", Protocol: "HTTP/2.0", URL: "https://api.example.com/data", OriginalURL: "https://original.example.com/data", StatusCode: 600, StartedAtMicros: time.Now().Add(-2 * time.Second).UnixMicro(), Body: breakpointservice.BodyInfo{Editable: true, Availability: "available", ContentType: "application/json", Size: 20}},
	}}
	for _, configure := range configure {
		configure(b)
	}
	data := store.New(rt, store.Dependencies{Settings: store.SettingsDependencies{Backend: settings}, BreakpointQueue: b})
	if err := data.Settings.Load(); err != nil {
		t.Fatal(err)
	}
	f := &fixture{data: data, view: New(data), window: window, backend: b}
	f.tester = rendertest.New(t, f.view.Build, 1180, 780)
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

// MyGo can replace the mounted tree without a native window close.
func (f *fixture) remount(t *testing.T) {
	t.Helper()
	f.tester.Close()
	f.tester = rendertest.New(t, f.view.Build, 1180, 780)
	f.tester.SetLocale("zh-Hans")
	f.tester.Advance(time.Second)
}

func TestExecutorValidationRetryAndBodyIdentity(t *testing.T) {
	f := newFixture(t)
	q := f.data.BreakpointQueue
	f.view.tab.Set("body")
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
	f.backend.mu.Lock()
	f.backend.err = nil
	f.backend.mu.Unlock()
	if err := f.tester.Click(locales.BreakpointsExecute()); err != nil {
		t.Fatal(err)
	}
	f.await(t, func() bool { return q.SelectedID == 2 && q.Selected().BodyLoaded })
	f.view.tab.Set("body")
	f.tester.Frame()
	if f.view.code == old {
		t.Fatal("item switch retained undo buffer")
	}
	if !slices.ContainsFunc(statusOptions(600), func(o nui.Option[int]) bool { return o.Value == 600 }) {
		t.Fatal("original status not preserved")
	}
	q.Selected().StatusCode = 204
	q.Selected().Edited()
	f.tester.Frame()
	if _, ok := f.tester.Find(locales.BreakpointsBodyless()); !ok {
		t.Fatal("bodyless status explanation missing")
	}
	q.Selected().StatusCode = 200
	q.Selected().Edited()
	f.tester.Frame()
	if f.view.code == nil {
		t.Fatal("body editor not restored")
	}
}

func TestExecutorRemountKeepsSelectedBodyTickerAndQuitPrompt(t *testing.T) {
	f := newFixture(t)
	v := f.view
	v.SetActive(true)
	v.tab.Set("body")
	f.tester.Frame()
	code := v.code
	if !code.WordWrap() || !code.State().SoftWrap {
		t.Fatal("short body did not start with wrapping enabled")
	}
	code.SetWordWrap(false)
	code.State().Buffer.Edit(codeeditor.Edit{Text: "edited"})
	code.State().Refresh()
	f.tester.Frame()
	canceled := false
	v.AskQuit(func(ok bool) { canceled = !ok })
	f.tester.Advance(time.Second)
	f.remount(t)
	if !v.PromptPending() || !f.tester.HasText(locales.BreakpointsQuitPrompt()) || !f.data.Runtime.Jobs.Active("breakpoint-window:ticker") {
		t.Fatal("remount dismissed the quit prompt or stopped the timer")
	}
	if err := f.tester.Click(locales.CommonCancel()); err != nil {
		t.Fatal(err)
	}
	f.tester.Advance(time.Second)
	if !canceled || v.tab.Peek() != "body" || v.code != code || v.code.WordWrap() || !strings.HasPrefix(v.code.Text(), "edited") {
		t.Fatal("remount lost the quit response, tab or edited buffer")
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
	v.SetActive(true)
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
	if f.data.Runtime.Jobs.Active("breakpoint-window:ticker") {
		t.Fatal("empty queue kept timer active")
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
					f.view.tab.Set(tab)
					rendertest.ShootThemes(t, f.tester, "breakpoint-executor-"+lang+"-"+phase+"-"+tab, setTheme)
				}
			}
			// The request line with an edited method and target.
			f.data.BreakpointQueue.Select(1)
			f.await(t, func() bool { return f.data.BreakpointQueue.Selected().BodyLoaded })
			request := f.data.BreakpointQueue.Selected()
			request.Method, request.Target = "PATCH", "/users/42?name=Alice&page=2"
			request.SyncTarget()
			request.Edited()
			f.view.tab.Set("query")
			rendertest.ShootThemes(t, f.tester, "breakpoint-executor-"+lang+"-request-line-edited", setTheme)
			request.Restore()
			f.data.BreakpointQueue.Select(2)
			f.await(t, func() bool { return f.data.BreakpointQueue.Selected().BodyLoaded })
			draft := f.data.BreakpointQueue.Selected()
			original := *draft
			for _, state := range []string{"streaming", "too-large", "bodyless", "loading", "binary", "none", "text", "file-chosen"} {
				*draft = original
				draft.Original.Body = breakpointservice.BodyInfo{Availability: "available", Size: 2048, ContentType: "image/png", Reason: breakpointservice.BodyReasonBinaryContentType}
				draft.Edited()
				switch state {
				case "streaming":
					draft.Original.Body = breakpointservice.BodyInfo{Availability: "streaming", Reason: breakpointservice.BodyReasonStreaming, ContentType: "text/event-stream"}
					draft.Edited()
				case "too-large":
					draft.Original.Body = breakpointservice.BodyInfo{Availability: "too_large", Truncated: true, Size: 9 << 20, Reason: breakpointservice.BodyReasonTooLarge}
					draft.Edited()
				case "bodyless":
					draft.Original.StatusCode = 204
					draft.Edited()
				case "loading":
					draft.Original.Body = original.Original.Body
					draft.Edited()
					draft.BodyLoading = true
					draft.Edited()
				case "none":
					draft.Original.Body.Size = 0
					draft.Edited()
				case "text":
					draft.Original.Body = original.Original.Body
					draft.Edited()
				}
				draft.StatusCode = draft.Original.StatusCode
				draft.Edited()
				draft.Restore()
				if state == "file-chosen" {
					draft.BodyFile = &logic.RequestFileValue{Path: "/tmp/replacement/body.json", Name: "body.json", Size: 1536}
					draft.Edited()
				}
				f.view.tab.Set("body")
				rendertest.ShootThemes(t, f.tester, "breakpoint-executor-"+lang+"-"+state, setTheme)
			}
			*draft = original
			draft.Edited()
			f.view.tab.Set("headers")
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
	f.data.BreakpointQueue.Selected().Edited()
	f.view.tab.Set("body")
	f.tester.Frame()
	if f.view.code.WordWrap() {
		t.Fatal("large body wraps")
	}
	f.remount(t)
	state := f.view.code.State()
	state.Buffer.Edit(codeeditor.Edit{End: state.Buffer.Len(), Text: "short"})
	state.Refresh()
	f.tester.Frame()
	if f.view.codePlain || !f.view.code.WordWrap() {
		t.Fatal("shortening the body after a remount did not restore wrapping")
	}
}

func TestExecutorStatusTransitionsRebuildBodyEditor(t *testing.T) {
	for _, status := range []int{204, 304} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			f := newFixture(t, func(b *queueBackend) {
				b.items = b.items[1:]
				b.items[0].StatusCode = status
				b.items[0].Body = breakpointservice.BodyInfo{Availability: "available", ContentType: "image/png"}
			})
			d := f.data.BreakpointQueue.Selected()
			f.view.tab.Set("body")
			f.tester.Frame()
			if f.view.code != nil || !d.BodyLocked() || !f.tester.HasText(locales.BreakpointsBodyless()) {
				t.Fatal("original bodyless body is replaceable")
			}
			if access, ok := control(f, locales.WorkspaceHttpRequestBodyType()); !ok || !access.Disabled {
				t.Fatal("body type selector not locked", access)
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
			if d.StatusCode != 200 || d.BodyLocked() || d.BodyType != breakpointservice.BodyNone || !f.tester.HasText(locales.BreakpointsNoBody()) {
				t.Fatal("new body did not start as None")
			}
			chooseBodyType(t, f, breakpointservice.BodyText)
			if d.BodyType != breakpointservice.BodyText || f.view.code == nil || f.view.code.State().ReadOnly {
				t.Fatal("new body editor is not writable")
			}
			first := f.view.code
			first.State().Buffer.Edit(codeeditor.Edit{Start: 0, End: 0, Text: "new body"})
			first.State().Refresh()
			f.tester.Frame()
			if body := d.Decision(breakpointservice.Execute).Body; d.BodyText != "new body" || !d.BodyEdited || body == nil || body.Text != "new body" {
				t.Fatal("new body edit did not reach decision")
			}
			d.StatusCode = status
			d.Edited()
			f.tester.Frame()
			if f.view.code != nil {
				t.Fatal("bodyless status retained writable editor")
			}
			d.StatusCode = 200
			d.Edited()
			f.tester.Frame()
			if f.view.code == first || f.view.code.Text() != "new body" {
				t.Fatal("status transition did not rebuild editor or preserve draft")
			}
			if err := f.tester.Click(locales.BreakpointsRestore()); err != nil {
				t.Fatal(err)
			}
			f.tester.Frame()
			if d.StatusCode != status || d.BodyEdited || d.BodyText != "" || d.BodyType != breakpointservice.BodyNone || f.view.code != nil || d.HasChanges() {
				t.Fatal("restore did not restore bodyless snapshot")
			}
		})
	}
}

// bodyTypeLabels are the body type selector's option labels.
func bodyTypeLabels() map[breakpointservice.BodyKind]string {
	return map[breakpointservice.BodyKind]string{
		breakpointservice.BodyNone: locales.WorkspaceHttpRequestBodyTypeNone(),
		breakpointservice.BodyText: locales.WorkspaceHttpRequestBodyTypeText(),
		breakpointservice.BodyFile: locales.WorkspaceHttpRequestBodyTypeFile(),
	}
}

// chooseBodyType opens the body type selector through its shown value and
// picks another type.
func chooseBodyType(t *testing.T, f *fixture, kind breakpointservice.BodyKind) {
	t.Helper()
	labels := bodyTypeLabels()
	if err := f.tester.Click(labels[f.data.BreakpointQueue.Selected().BodyType]); err != nil {
		t.Fatal(err)
	}
	f.tester.Frame()
	f.tester.Advance(time.Second)
	if err := f.tester.Click(labels[kind]); err != nil {
		t.Fatal(err, f.tester.Texts())
	}
	f.tester.Frame()
	f.tester.Frame()
}

// control finds the accessible control, not a text, with the given name.
func control(f *fixture, name string) (ui.AccessInfo, bool) {
	for _, access := range f.tester.AccessAll() {
		if access.Name == name && access.Role != ui.RoleText {
			return access, true
		}
	}
	return ui.AccessInfo{}, false
}

func TestExecutorRestoreRebuildsEditorAndTabActions(t *testing.T) {
	f := newFixture(t)
	d := f.data.BreakpointQueue.Selected()
	f.view.tab.Set("body")
	f.tester.Frame()
	original, editor := d.BodyText, f.view.code
	editor.State().Buffer.Edit(codeeditor.Edit{Start: 0, End: 0, Text: "edited"})
	editor.State().Refresh()
	f.tester.Frame()
	d.QueryRows[0].Value = "changed"
	d.SyncTarget()
	d.Edited()
	d.HeaderRows[0].Value = "text/plain"
	d.Edited()
	d.Method, d.Error = "PUT", "invalid headers"
	d.Edited()
	f.tester.Frame()
	d.Target = "/members?name=changed"
	d.SyncTarget()
	d.Edited()
	f.tester.Frame()
	d.BodyType = breakpointservice.BodyFile
	d.Edited()
	d.BodyFile = &logic.RequestFileValue{Path: "/tmp/body.bin", Name: "body.bin", Size: 3}
	d.Edited()
	f.tester.Frame()
	if err := f.tester.Click(locales.BreakpointsRestore()); err != nil {
		t.Fatal(err)
	}
	f.tester.Frame()
	if d.Method != "POST" || d.Path != "/users" || d.Target != "/users?name=Alice" || d.BodyType != breakpointservice.BodyText || d.BodyFile != nil {
		t.Fatal("restore kept request line or body type", d.Method, d.Target, d.BodyType)
	}
	if f.view.code == editor || f.view.code.Text() != original || d.HasChanges() {
		t.Fatal("restore kept edited state or undo buffer")
	}
	restore, ok := f.tester.AccessNamed(locales.BreakpointsRestore())
	if !ok || !restore.Disabled {
		t.Fatal("clean draft restore should be disabled")
	}
	for _, tab := range []string{"query", "headers"} {
		f.view.tab.Set(tab)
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
	for _, name := range []string{"Connection", "keep-alive", "Proxy-Connection", "UPGRADE"} {
		if validHeaderName(name, "HTTP/2.0") || !validHeaderName(name, "HTTP/1.1") {
			t.Fatal("protocol name validation mismatch", name)
		}
	}
	if !validHeaderName("TE", "HTTP/2.0") || !validHeaderName("Transfer-Encoding", "HTTP/2.0") || !validHeaderName("tRaNsFeR-EnCoDiNg", "HTTP/2.0") || validHeaderName(":path", "HTTP/2.0") || validHeaderName("Bad Name", "HTTP/1.1") {
		t.Fatal("ordinary header validation mismatch")
	}
	f := newFixture(t)
	f.data.BreakpointQueue.Select(2)
	f.await(t, func() bool { return f.data.BreakpointQueue.Selected().BodyLoaded })
	f.data.BreakpointQueue.Selected().HeaderRows = []logic.EditableRow{{Enabled: true, Key: "Connection", Value: "close"}}
	f.data.BreakpointQueue.Selected().Edited()
	f.tester.Frame()
	if _, ok := f.tester.Find(locales.WorkspaceHttpRequestHeaderInvalidName("Connection")); !ok {
		t.Fatal("HTTP/2 inline error missing")
	}
	f.data.BreakpointQueue.Selected().HeaderRows[0].Key = "Transfer-Encoding"
	f.data.BreakpointQueue.Selected().Edited()
	f.tester.Frame()
	if f.tester.HasText(locales.WorkspaceHttpRequestHeaderInvalidName("Transfer-Encoding")) {
		t.Fatal("managed draft still shows a protocol error")
	}
}

func TestExecutorCompactLayoutAndResizableQueue(t *testing.T) {
	f := newFixture(t)
	execute, ok := f.tester.AccessNamed(locales.BreakpointsExecute())
	bulk, found := f.tester.AccessNamed(locales.BreakpointsExecuteAll())
	if !ok || !found || execute.Bounds.Y > 50 || bulk.Bounds.Y < 700 || bulk.Bounds.X+bulk.Bounds.W > f.view.queueWidth.Peek() {
		t.Fatal("actions are not in their respective bars", execute, bulk)
	}
	divider, ok := f.tester.AccessByRole(ui.RoleSplitter, "")
	if !ok {
		t.Fatal("queue divider missing")
	}
	x, y := divider.Bounds.X+divider.Bounds.W/2, divider.Bounds.Y+divider.Bounds.H/2
	f.tester.Press(ui.Point{X: x, Y: y}, 0)
	f.tester.MoveTo(ui.Point{X: x + 50, Y: y})
	f.tester.Frame()
	f.tester.CancelPress()
	if f.view.queueWidth.Peek() <= 290 {
		t.Fatal("queue cannot resize", f.view.queueWidth.Peek())
	}
	f.view.queueWidth.Set(220)
	f.tester.Resize(960, 600)
	f.tester.Frame()
	f.tester.Frame()
	abort, ok := f.tester.AccessNamed(locales.BreakpointsAbort())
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
			// None has no dot; a chosen file or a kept original File body has one.
			d := f.data.BreakpointQueue.Selected()
			d.BodyType = breakpointservice.BodyNone
			d.Edited()
			f.tester.Frame()
			plain := strings.TrimSuffix(tc.request[2], " •")
			if _, ok := f.tester.AccessByRole(ui.RoleTab, plain); !ok {
				t.Errorf("None body tab %q not found", plain)
			}
			d.BodyType = breakpointservice.BodyFile
			d.Edited()
			f.tester.Frame()
			if _, ok := f.tester.AccessByRole(ui.RoleTab, plain); !ok {
				t.Errorf("File without a choice over text marked")
			}
			d.BodyFile = &logic.RequestFileValue{Path: "/tmp/a", Name: "a", Size: 1}
			d.Edited()
			f.tester.Frame()
			if _, ok := f.tester.AccessByRole(ui.RoleTab, tc.request[2]); !ok {
				t.Errorf("chosen file not marked")
			}
			f.data.BreakpointQueue.Select(2)
			f.await(t, func() bool { return f.data.BreakpointQueue.Selected().BodyLoaded })
			for _, label := range tc.response {
				if _, ok := f.tester.AccessByRole(ui.RoleTab, label); !ok {
					t.Errorf("response tab %q not found", label)
				}
			}
			// The original request shows both methods when a breakpoint changed it.
			f.view.tab.Set("original")
			f.tester.Frame()
			if !f.tester.HasText(locales.BreakpointsOriginalMethod()) || !f.tester.HasText(locales.BreakpointsFinalMethod()) || !f.tester.HasText("GET") || !f.tester.HasText("PUT") || f.tester.HasText(locales.DetailMethod()) {
				t.Error("method change missing from the original request", f.tester.Texts())
			}
			f.data.BreakpointQueue.Selected().Original.OriginalMethod = "PUT"
			f.data.BreakpointQueue.Selected().Edited()
			f.tester.Frame()
			if !f.tester.HasText(locales.DetailMethod()) || f.tester.HasText(locales.BreakpointsOriginalMethod()) {
				t.Error("unchanged method shown twice")
			}
		})
	}
}

func TestExecutorRequestLineMethodTargetAndStatusChoices(t *testing.T) {
	if got := methodOptions("POST"); !slices.Equal(got, breakpointservice.EditableMethods) || slices.Contains(got, "HEAD") {
		t.Fatal("standard methods", got)
	}
	if got := methodOptions("PROPFIND"); len(got) != len(breakpointservice.EditableMethods)+1 || got[len(got)-1] != "PROPFIND" {
		t.Fatal("non-standard original not offered", got)
	}
	if got := methodOptions("HEAD"); got[len(got)-1] != "HEAD" || slices.Contains(breakpointservice.EditableMethods, "HEAD") {
		t.Fatal("HEAD not kept", got)
	}
	codes := func(options []nui.Option[int]) []int {
		var values []int
		for _, o := range options {
			values = append(values, o.Value)
		}
		return values
	}
	if got := codes(statusOptions(200)); len(got) != 58 || slices.Contains(got, 209) || slices.Contains(got, 306) || slices.Contains(got, 103) || !slices.Contains(got, 418) {
		t.Fatal("registered status codes", got)
	}
	if got := codes(statusOptions(209)); len(got) != 59 || got[58] != 209 {
		t.Fatal("non-standard original status not kept", got)
	}

	f := newFixture(t, func(b *queueBackend) {
		b.items = append(b.items, breakpointservice.Pending{PauseID: 3, Phase: breakpointservice.Request, RuleName: "head", RuleIndex: 1, RuleCount: 1, Method: "HEAD", Path: "/", Protocol: "HTTP/1.1", StartedAtMicros: time.Now().UnixMicro(), URL: "https://api.example.com/", OriginalURL: "https://api.example.com/", Body: breakpointservice.BodyInfo{Availability: "available"}})
	})
	q := f.data.BreakpointQueue
	d := q.Selected()
	f.view.tab.Set("query")
	f.tester.Frame()
	if !f.tester.HasText("https://api.example.com") {
		t.Fatal("fixed origin missing", f.tester.Texts())
	}
	// Choose PUT through the method selector.
	if err := f.tester.Click("Method"); err != nil {
		t.Fatal(err)
	}
	f.tester.Frame()
	f.tester.Advance(time.Second)
	if slices.Contains(f.tester.Texts(), "HEAD") || !slices.Contains(f.tester.Texts(), "TRACE") {
		t.Fatal("method choices", f.tester.Texts())
	}
	if err := f.tester.Click("PUT"); err != nil {
		t.Fatal(err)
	}
	f.tester.Frame()
	if d.Method != "PUT" {
		t.Fatal("method not chosen", d.Method)
	}
	// Typing in the path-and-query field updates the Query tab, and Enter does not execute.
	if err := f.tester.Click(locales.BreakpointsTarget()); err != nil {
		t.Fatal(err)
	}
	f.tester.Frame()
	f.tester.Key(0, ui.KeyEnd)
	f.tester.Type("&page=2")
	f.tester.Frame()
	f.tester.Key(0, ui.KeyEnter)
	f.tester.Frame()
	f.tester.Frame()
	if d.Target != "/users?name=Alice&page=2" || len(d.QueryRows) != 2 || d.QueryRows[1].Key != "page" {
		t.Fatal("typed target did not reach the rows", d.Target, d.QueryRows)
	}
	if _, ok := f.tester.AccessByRole(ui.RoleTab, "Query(2)"); !ok {
		t.Fatal("query tab count not updated")
	}
	f.backend.mu.Lock()
	executed := len(f.backend.decisions)
	f.backend.mu.Unlock()
	if executed != 0 || q.Selected().Resolving {
		t.Fatal("Enter in the target field executed the item")
	}
	decision := d.Decision(breakpointservice.Execute)
	if decision.Method == nil || *decision.Method != "PUT" || decision.Path != nil || decision.Query == nil || len(*decision.Query) != 2 || (*decision.Query)[0].RowID != 1 {
		t.Fatal("decision", decision)
	}
	// A HEAD request keeps its method fixed.
	q.Select(3)
	f.await(t, func() bool { return q.Selected().BodyLoaded })
	if access, ok := control(f, "Method"); !ok || !access.Disabled {
		t.Fatal("HEAD method selector is editable", access)
	}
}

func TestExecutorBodyTypesAndNoHexView(t *testing.T) {
	f := newFixture(t, func(b *queueBackend) {
		b.items[1].Body = breakpointservice.BodyInfo{Availability: "available", Size: 2048, ContentType: "image/png", Reason: breakpointservice.BodyReasonBinaryContentType}
	})
	q := f.data.BreakpointQueue
	f.view.tab.Set("body")
	f.tester.Frame()
	for _, label := range []string{locales.DetailHex(), locales.FilterText()} {
		if _, ok := f.tester.AccessByRole(ui.RoleTab, label); ok {
			t.Fatal("body sub-tab remains", label)
		}
	}
	// A binary original starts as File with its size and Content-Type and is never read.
	q.Select(2)
	f.await(t, func() bool { return q.Selected().BodyLoaded })
	f.view.tab.Set("body")
	f.tester.Frame()
	d := q.Selected()
	if d.BodyType != breakpointservice.BodyFile || d.BodyText != "" || !f.tester.HasText(locales.BreakpointsOriginalBody()) || !f.tester.HasText(locales.DetailMessageSize()+": 2 KB") || !f.tester.HasText("Content-Type: image/png") || f.tester.HasText(locales.BreakpointsBodyReasonBinary()) {
		t.Fatal("original File summary mismatch", f.tester.Texts())
	}
	for _, label := range []string{locales.DetailHex(), locales.FilterText()} {
		if _, ok := f.tester.AccessByRole(ui.RoleTab, label); ok {
			t.Fatal("body sub-tab remains", label)
		}
	}
	// Switching to Text opens an empty editor; switching back keeps it.
	chooseBodyType(t, f, breakpointservice.BodyText)
	if d.BodyType != breakpointservice.BodyText || f.view.code == nil || f.view.code.Text() != "" {
		t.Fatal("Text over a binary body is not an empty editor")
	}
	// Syntax highlighting follows the draft's edited Content-Type header.
	d.HeaderRows = []logic.EditableRow{{Enabled: true, Key: "Content-Type", Value: "application/json"}}
	d.Edited()
	f.tester.Frame()
	if got := codeLanguage(f.view.codePlain, draftContentType(d)); f.view.codePlain || got != "json" {
		t.Fatal("draft Content-Type did not update language", got)
	}
	d.HeaderRows = nil
	d.Edited()
	if got := codeLanguage(f.view.codePlain, draftContentType(d)); got != "plaintext" {
		t.Fatal("removed Content-Type kept old language", got)
	}
	// Large text stays plain whatever the Content-Type, without a per-frame rescan.
	if got := codeLanguage(true, "application/json"); got != "plaintext" {
		t.Fatal("large text was highlighted", got)
	}
	code := f.view.code
	code.State().Buffer.Edit(codeeditor.Edit{Start: 0, End: 0, Text: "replacement"})
	code.State().Refresh()
	f.tester.Frame()
	chooseBodyType(t, f, breakpointservice.BodyNone)
	if d.BodyType != breakpointservice.BodyNone || !f.tester.HasText(locales.BreakpointsNoBody()) {
		t.Fatal("None state missing")
	}
	chooseBodyType(t, f, breakpointservice.BodyText)
	if f.view.code != code || d.BodyText != "replacement" {
		t.Fatal("type switch dropped the text editor")
	}
	// Dropping several files uses the first, and drops are ignored while busy.
	chooseBodyType(t, f, breakpointservice.BodyFile)
	var resolved []string
	f.view.ResolveFile = func(path string) (*logic.RequestFileValue, error) {
		resolved = append(resolved, path)
		return &logic.RequestFileValue{Path: path, Name: filepath.Base(path), Size: 5}, nil
	}
	area, ok := f.tester.Find(locales.BreakpointsOriginalBody())
	if !ok {
		t.Fatal("drop area missing")
	}
	d.Resolving = true
	d.Edited()
	f.tester.Frame()
	f.tester.DropFiles(area.Center(), "/tmp/ignored.json")
	f.tester.Frame()
	if d.BodyFile != nil || len(resolved) != 0 {
		t.Fatal("drop accepted while busy", d.BodyFile, resolved)
	}
	d.Resolving = false
	d.Edited()
	f.tester.Frame()
	f.tester.DropFiles(area.Center(), "/tmp/first.json", "/tmp/second.json")
	f.await(t, func() bool { return d.BodyFile != nil })
	if d.BodyFile.Path != "/tmp/first.json" || !slices.Equal(resolved, []string{"/tmp/first.json"}) || !f.tester.HasText("first.json") {
		t.Fatal("dropped file", d.BodyFile, resolved)
	}
	if body := d.Decision(breakpointservice.Execute).Body; body == nil || body.Kind != breakpointservice.BodyFile || body.FilePath != "/tmp/first.json" {
		t.Fatal("dropped file not sent", body)
	}
	if err := f.tester.Click(locales.WorkspaceHttpRequestFileClear()); err != nil {
		t.Fatal(err)
	}
	f.tester.Frame()
	if d.BodyFile != nil || !f.tester.HasText(locales.BreakpointsOriginalBody()) {
		t.Fatal("clear did not return to the original summary")
	}
}

func TestExecutorFileChoiceDiscardsStaleAndOversizedResults(t *testing.T) {
	f := newFixture(t)
	q := f.data.BreakpointQueue
	d := q.Selected()
	d.BodyType = breakpointservice.BodyFile
	d.Edited()
	f.view.tab.Set("body")
	f.tester.Frame()
	release := make(chan string)
	f.view.PickFile = func() (string, error) { return <-release, nil }
	f.view.ResolveFile = func(path string) (*logic.RequestFileValue, error) {
		size := int64(10)
		if strings.Contains(path, "large") {
			size = breakpointservice.MaxBodyBytes + 1
		}
		return &logic.RequestFileValue{Path: path, Name: filepath.Base(path), Size: size}, nil
	}
	pick := func(path string, beforeReturn func()) {
		t.Helper()
		if err := f.tester.Click(locales.WorkspaceHttpRequestFileChoose()); err != nil {
			t.Fatal(err)
		}
		f.tester.Frame()
		if beforeReturn != nil {
			beforeReturn()
		}
		release <- path
		f.await(t, func() bool { return !f.data.Runtime.Jobs.Active("breakpoint-window:file") })
	}
	// Revert, clearing, and selecting another item each discard a pending pick.
	pick("/tmp/reverted.json", func() { d.Restore(); d.BodyType = breakpointservice.BodyFile; d.Edited(); f.tester.Frame() })
	if d.BodyFile != nil {
		t.Fatal("pick applied after revert")
	}
	pick("/tmp/cleared.json", d.ClearFile)
	if d.BodyFile != nil {
		t.Fatal("pick applied after clear")
	}
	pick("/tmp/other-item.json", func() { q.Select(2); q.Select(1); f.tester.Frame() })
	if d.BodyFile != nil {
		t.Fatal("pick applied after selecting another item")
	}
	f.await(t, func() bool { return q.Selected() == d && d.BodyLoaded })
	f.view.tab.Set("body")
	f.tester.Frame()
	// A file over 8 MiB is refused when resolved.
	pick("/tmp/large.bin", nil)
	if d.BodyFile != nil || !f.tester.HasText(locales.BreakpointsFileTooLarge("large.bin")) {
		t.Fatal("oversized file accepted")
	}
	pick("/tmp/ok.json", func() { f.remount(t) })
	if d.BodyFile == nil || d.BodyFile.Path != "/tmp/ok.json" {
		t.Fatal("fresh pick not applied", d.BodyFile)
	}
}

func TestSelectionAndRebuildNeverSubmitOrShareEdits(t *testing.T) {
	f := newFixture(t)
	queue := f.data.BreakpointQueue
	request := queue.Selected()
	request.Target = "/changed?first=one"
	request.SyncTarget()
	request.Edited()
	queue.Select(2)
	f.await(t, func() bool { return queue.Selected().BodyLoaded })
	response := queue.Selected()
	response.StatusCode = 403
	response.Edited()
	queue.Select(1)
	f.await(t, func() bool { return queue.Selected().BodyLoaded })
	f.tester.Resize(1010, 700)
	f.tester.Key(ui.Cmd, ui.KeyS)
	f.tester.Key(ui.Cmd, ui.KeyEnter)
	f.tester.Frame()
	if queue.Selected() != request || request.Target != "/changed?first=one" || response.StatusCode != 403 || request.Resolving || response.Resolving {
		t.Fatal("draft or decision crossed pause identities")
	}
	f.backend.mu.Lock()
	defer f.backend.mu.Unlock()
	if len(f.backend.decisions) != 0 {
		t.Fatal("executor accepted a workbench shortcut")
	}
}
