package collection

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	s "github.com/egoist/mygo/style"
	apptheme "github.com/josexy/flowlens/internal/desktop/theme"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/internal/menutest"
	"github.com/josexy/flowlens/internal/desktop/internal/rendertest"
	"github.com/josexy/flowlens/internal/desktop/logic"
	"github.com/josexy/flowlens/internal/desktop/runtime/runtimetest"
	"github.com/josexy/flowlens/internal/desktop/store"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	"github.com/josexy/flowlens/internal/pkg/database"
	"github.com/josexy/flowlens/internal/pkg/fs"
	apicollectionservice "github.com/josexy/flowlens/internal/services/api_collection_service"
	proxyservice "github.com/josexy/flowlens/internal/services/proxy_service"
	settingservice "github.com/josexy/flowlens/internal/services/setting_service"
	"github.com/josexy/flowlens/locales"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

type requestStub struct{}

func (requestStub) SendHTTPRequest(context.Context, proxyservice.SendRequestConfig, string, string, []logic.HeaderField, proxyservice.SendRequestBody, proxyservice.HTTPStreamSink) (proxyservice.SendRequestResponse, error) {
	return proxyservice.SendRequestResponse{}, nil
}
func (requestStub) DisconnectHTTPRequestStream(string) error { return nil }
func (requestStub) ConnectWebSocket(context.Context, proxyservice.WebSocketConnectRequest, proxyservice.WebSocketSink) (proxyservice.WebSocketConnectResponse, error) {
	return proxyservice.WebSocketConnectResponse{}, nil
}
func (requestStub) SendWebSocketMessage(proxyservice.WebSocketSendRequest) error { return nil }
func (requestStub) DisconnectWebSocket(string) error                             { return nil }
func (requestStub) RecoverRequestBodyForEditing(string, []logic.HeaderField, proxyservice.TrafficBodyView) (proxyservice.RequestBodyRecoveryResult, error) {
	return proxyservice.RequestBodyRecoveryResult{}, nil
}

type failingList struct {
	*apicollectionservice.APICollectionService
	err         error
	moveErr     error
	moveCalls   int
	createErr   error
	createCalls int
	list        func() (*store.CollectionTree, error)
}

func (f *failingList) CreateFolder(parent, name string) (*store.CollectionFolder, error) {
	f.createCalls++
	if f.createErr != nil {
		return nil, f.createErr
	}
	return f.APICollectionService.CreateFolder(parent, name)
}

func (f *failingList) MoveNode(id, parent string) error {
	f.moveCalls++
	if f.moveErr != nil {
		return f.moveErr
	}
	return f.APICollectionService.MoveNode(id, parent)
}

func (f *failingList) ListCollection() (*store.CollectionTree, error) {
	if f.list != nil {
		return f.list()
	}
	if f.err != nil {
		return nil, f.err
	}
	return f.APICollectionService.ListCollection()
}

type fixture struct {
	t            *testing.T
	service      *apicollectionservice.APICollectionService
	backend      *failingList
	data         *store.Store
	window       *runtimetest.Window
	tester       *ui.Tester
	notifier     *widgets.Notifier
	confirm      *widgets.ConfirmDialog
	view         *View
	sidebarWidth *ui.Signal[float32]
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	i18n.SetLocaleFunc(func() string { return "en" })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	t.Setenv("APPDATA", t.TempDir())
	db, err := database.OpenAt(filepath.Join(t.TempDir(), "flowlens.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	settings := settingservice.New(db)
	if err := settings.Load(); err != nil {
		t.Fatal(err)
	}
	if err := settings.SetLanguage("en"); err != nil {
		t.Fatal(err)
	}
	service := apicollectionservice.New(db)
	if err := service.Load(); err != nil {
		t.Fatal(err)
	}
	backend := &failingList{APICollectionService: service}
	rt := store.NewRuntime()
	window := &runtimetest.Window{}
	rt.Dispatcher.SetMain(window)
	t.Cleanup(rt.Close)
	data := store.New(rt, store.Dependencies{Settings: store.SettingsDependencies{Backend: settings}, Requests: requestStub{}, Saved: service, Collection: backend})
	if err := data.Settings.Load(); err != nil {
		t.Fatal(err)
	}
	f := &fixture{t: t, service: service, backend: backend, data: data, window: window, notifier: &widgets.Notifier{}, confirm: &widgets.ConfirmDialog{}}
	f.view = New(data, f.notifier, f.confirm)
	f.sidebarWidth = ui.NewSignal(float32(320))
	f.tester = rendertest.New(t, func() {
		theme := apptheme.Begin(func() nui.AppConfig { return data.Settings.Theme().Config })
		ui.Box().Style(s.Width(f.sidebarWidth.Get), s.Height(700)).Children(func() { f.view.Sidebar(theme) })
		f.view.Dialogs(theme)
		f.notifier.Show(theme)
		f.confirm.Build(theme)
	}, 1000, 760)
	f.tester.SetLocale("en")
	f.settle()
	return f
}

func (f *fixture) settle() {
	for range 5 {
		f.data.Runtime.Jobs.Wait()
		f.window.Drain()
		f.tester.Frame()
	}
}

func (f *fixture) click(label string) {
	f.t.Helper()
	if err := f.tester.Click(label); err != nil {
		f.t.Fatalf("click %q: %v\n%v", label, err, f.tester.Texts())
	}
	f.settle()
}

func (f *fixture) has(text string) bool { return f.tester.HasText(text) }

func (f *fixture) center(label string) (float32, float32) {
	f.t.Helper()
	rect, ok := f.tester.Find(label)
	if !ok {
		f.t.Fatalf("no %q in %v", label, f.tester.Texts())
	}
	return rect.X + rect.W/2, rect.Y + rect.H/2
}

func (f *fixture) menu(row string, path ...string) {
	f.t.Helper()
	if err := menutest.Open(f.tester, f.settle, row); err != nil {
		f.t.Fatal(err)
	}
	if err := menutest.Choose(f.tester, f.settle, path...); err != nil {
		f.t.Fatalf("%v: %v", err, f.tester.Texts())
	}
	f.settle()
}

func (f *fixture) drag(from string, x, y float32) {
	f.t.Helper()
	startX, startY := f.center(from)
	f.tester.Press(ui.Point{X: startX, Y: startY}, 0)
	f.tester.Frame()
	const steps = 8
	for step := 1; step <= steps; step++ {
		fraction := float32(step) / steps
		f.tester.MoveTo(ui.Point{X: startX + (x-startX)*fraction, Y: startY + (y-startY)*fraction})
		f.tester.Frame()
	}
	f.tester.Release(ui.Point{X: x, Y: y})
	f.settle()
}

func (f *fixture) folder(parent, name string) string {
	f.t.Helper()
	folder, err := f.service.CreateFolder(parent, name)
	if err != nil {
		f.t.Fatal(err)
	}
	return folder.ID
}

func (f *fixture) request(parent, name, url string) string {
	f.t.Helper()
	request, err := f.service.SaveHTTPRequest(parent, name, &apicollectionservice.SavedHTTPRequest{Method: "POST", URL: url, ProxyMode: "none"})
	if err != nil {
		f.t.Fatal(err)
	}
	return request.ID
}

func (f *fixture) reload() {
	f.data.Collection.Load(nil)
	f.settle()
}

func TestFixturePreservesUserCollectionFiles(t *testing.T) {
	userConfig := t.TempDir()
	t.Setenv("APPDATA", userConfig)
	t.Setenv("XDG_CONFIG_HOME", userConfig)
	t.Setenv("HOME", userConfig)
	userStorage, err := fs.GetBaseStorageDir()
	if err != nil {
		t.Fatal(err)
	}
	filesDir := filepath.Join(userStorage, "api_collections", "files")
	if err := os.MkdirAll(filesDir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(filesDir, "saved-request-body")
	const body = "user request body"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}

	newFixture(t)

	got, err := os.ReadFile(path)
	if err != nil || string(got) != body {
		t.Fatalf("fixture changed user collection file: body=%q err=%v", got, err)
	}
}

func TestEmptyAndLoadFailure(t *testing.T) {
	f := newFixture(t)
	if !f.has(locales.ApiCollectionEmpty()) {
		t.Fatalf("%v", f.tester.Texts())
	}
	id := f.folder("", "Partial")
	f.backend.err = errors.New("storage broke")
	f.click(locales.CommonRefresh())
	if !f.has("storage broke") {
		t.Fatalf("%v", f.tester.Texts())
	}
	if f.has("Partial") {
		t.Fatal("no partial tree while loading failed")
	}
	_ = id
	f.backend.err = nil
	f.click(locales.CommonRefresh())
	if !f.has("Partial") {
		t.Fatalf("%v", f.tester.Texts())
	}
}

func TestCreateRenameCopyDelete(t *testing.T) {
	f := newFixture(t)
	f.click(locales.ApiCollectionNewFolder())
	if button, ok := f.tester.AccessNamed(locales.ApiCollectionCreate()); !ok || !button.Disabled {
		t.Fatal("empty name must disable creation")
	}
	f.click(locales.ApiCollectionFolderNamePlaceholder())
	f.tester.Type("Parent")
	f.settle()
	f.click(locales.ApiCollectionCreate())
	if !f.has("Parent") {
		t.Fatalf("%v", f.tester.Texts())
	}
	f.menu("Parent", locales.ApiCollectionNewChildFolder())
	f.click(locales.ApiCollectionFolderNamePlaceholder())
	f.tester.Type("Child")
	f.settle()
	f.click(locales.ApiCollectionCreate())
	if !f.has("Child") {
		t.Fatalf("%v", f.tester.Texts())
	}
	child := f.data.Collection.SelectedNodeID
	if f.data.Collection.ParentOf(child) == "" {
		t.Fatal("child folder sits in its parent")
	}
	f.request(child, "Req", "http://example.com/")
	f.reload()
	f.data.Collection.SelectNode(f.data.Collection.Rows()[1].ID)
	f.data.Collection.Expanded.Add(child)
	f.settle()
	if !f.has("Req") {
		t.Fatalf("%v", f.tester.Texts())
	}
	f.menu("Req", locales.ApiCollectionRename())
	f.click(locales.ApiCollectionRenameNamePlaceholder())
	f.tester.Key(ui.Cmd, ui.KeyA)
	f.tester.Type("Renamed")
	f.settle()
	f.tester.Key(0, ui.KeyEnter)
	f.settle()
	if !f.has("Renamed") || f.has("Req") {
		t.Fatalf("%v", f.tester.Texts())
	}
	f.menu("Renamed", locales.CommonCopy())
	folders := f.data.Collection.Rows()
	copies := 0
	for _, row := range folders {
		if row.Name == "Renamed" || strings.HasPrefix(row.Name, "Renamed") {
			copies++
		}
	}
	if copies != 2 {
		t.Fatalf("%+v", folders)
	}
	f.menu("Parent", locales.CommonDelete())
	if !f.confirm.Open() {
		t.Fatal("deleting asks")
	}
	f.confirm.Accept()
	f.settle()
	if !f.data.Collection.Empty() || !f.has(locales.ApiCollectionEmpty()) {
		t.Fatalf("%v", f.tester.Texts())
	}
}

func TestExpandCollapseAll(t *testing.T) {
	f := newFixture(t)
	parent := f.folder("", "Parent")
	f.request(parent, "Inner", "http://x/")
	f.reload()
	if f.has("Inner") {
		t.Fatal("collapsed")
	}
	f.click(locales.ApiCollectionExpandAll())
	if !f.has("Inner") {
		t.Fatalf("%v", f.tester.Texts())
	}
	f.click(locales.ApiCollectionCollapseAll())
	if f.has("Inner") {
		t.Fatalf("%v", f.tester.Texts())
	}
}

func TestMultiSelectDelete(t *testing.T) {
	f := newFixture(t)
	one := f.folder("", "One")
	f.request(one, "First", "http://a/")
	f.folder("", "Two")
	f.folder("", "Three")
	f.reload()
	f.data.Collection.Expanded.Add(one)
	f.settle()
	f.click(locales.ApiCollectionMultiSelect())
	f.click("One")
	f.click("First")
	f.click("Two")
	if got := f.view.deleteRoots(f.data.Collection.Rows()); len(got) != 2 {
		t.Fatalf("a checked folder absorbs its children: %v", got)
	}
	f.click(locales.CommonDelete())
	if !f.has(locales.ApiCollectionDeleteMultiConfirm("2")) {
		t.Fatalf("%v", f.tester.Texts())
	}
	f.confirm.Accept()
	f.settle()
	if f.has("One") || f.has("Two") || !f.has("Three") {
		t.Fatalf("%v", f.tester.Texts())
	}
	if f.view.checked.PeekLen() != 0 {
		t.Fatal(f.view.checked)
	}
}

func TestDragMovesRequestIntoFolder(t *testing.T) {
	f := newFixture(t)
	source := f.folder("", "A-Source")
	target := f.folder("", "B-Target")
	request := f.request(source, "Moved", "http://a/")
	f.reload()
	f.data.Collection.Expanded.Add(source)
	f.settle()
	x, y := f.center("B-Target")
	f.drag("Moved", x, y)
	if got := f.data.Collection.ParentOf(request); got != target {
		t.Fatalf("parent %q", got)
	}
}

func TestDragRejectsMoveIntoDescendant(t *testing.T) {
	f := newFixture(t)
	parent := f.folder("", "Parent")
	child := f.folder(parent, "Child")
	f.reload()
	f.data.Collection.Expanded.Add(parent)
	f.settle()
	x, y := f.center("Child")
	before := f.data.Collection.Version
	f.drag("Parent", x, y)
	if f.data.Collection.ParentOf(parent) != "" || f.data.Collection.ParentOf(child) != parent {
		t.Fatal("tree changed")
	}
	if f.data.Collection.Version != before {
		t.Fatal("no move attempted")
	}
	if f.data.Collection.CanMove(parent, child) || f.data.Collection.CanMove(parent, parent) {
		t.Fatal("rejected")
	}
}

func TestDragFolderToRoot(t *testing.T) {
	f := newFixture(t)
	parent := f.folder("", "Parent")
	child := f.folder(parent, "Child")
	f.folder("", "Sibling")
	f.reload()
	f.data.Collection.Expanded.Add(parent)
	f.settle()
	x, y := f.center("Parent")
	f.drag("Child", x, y-14)
	if got := f.data.Collection.ParentOf(child); got != "" {
		t.Fatalf("parent %q", got)
	}
}

func TestMoveToRootFromMenu(t *testing.T) {
	f := newFixture(t)
	parent := f.folder("", "Parent")
	child := f.folder(parent, "Child")
	f.reload()
	f.data.Collection.Expanded.Add(parent)
	f.settle()
	f.menu("Child", locales.ApiCollectionMoveToRoot())
	if f.data.Collection.ParentOf(child) != "" {
		t.Fatal("moved")
	}
}

func TestHoveringFolderOpensIt(t *testing.T) {
	f := newFixture(t)
	source := f.folder("", "A-Source")
	target := f.folder("", "B-Target")
	f.request(target, "Inside", "http://b/")
	request := f.request(source, "Moved", "http://a/")
	f.reload()
	f.data.Collection.Expanded.Add(source)
	f.settle()
	startX, startY := f.center("Moved")
	x, y := f.center("B-Target")
	f.tester.Press(ui.Point{X: startX, Y: startY}, 0)
	f.tester.Frame()
	f.tester.MoveTo(ui.Point{X: startX, Y: startY + 8})
	f.tester.Frame()
	f.tester.MoveTo(ui.Point{X: x, Y: y})
	f.tester.Frame()
	f.tester.Advance(dragExpandDelay + 1)
	f.tester.Frame()
	f.tester.Frame()
	if !f.has("Inside") {
		t.Fatalf("%v", f.tester.Texts())
	}
	f.tester.Release(ui.Point{X: x, Y: y})
	f.settle()
	if f.data.Collection.ParentOf(request) != target {
		t.Fatal(f.data.Collection.ParentOf(request))
	}
}

func TestSavingNeedsAFolder(t *testing.T) {
	f := newFixture(t)
	key := f.data.Workspace.CreateHTTPRequestTab(logic.DraftNew, nil)
	f.view.SaveTab(key)
	f.settle()
	if !f.has(locales.ApiCollectionCreateFolderFirst()) || f.view.save.open.Peek() {
		t.Fatalf("%v", f.tester.Texts())
	}
}

func TestSavingANewTabLinksIt(t *testing.T) {
	f := newFixture(t)
	folder := f.folder("", "Folder")
	f.reload()
	f.data.Collection.SelectNode(folder)
	workspace := f.data.Workspace
	key := workspace.CreateHTTPRequestTab(logic.DraftNew, nil)
	tab := workspace.FindTab(key)
	tab.HTTP.URL, tab.Title = "http://example.com/users", "example.com/users"
	f.view.SaveTab(key)
	f.settle()
	if !f.view.save.open.Peek() || f.view.save.name.Peek() != "example.com/users" || f.view.save.parent.Peek() != folder {
		t.Fatalf("%+v", f.view.save)
	}
	f.click(locales.CommonSave())
	if tab.APIID == "" || workspace.IsDirty(key) || f.view.save.open.Peek() {
		t.Fatalf("%+v", tab)
	}
	if !f.has("example.com/users") {
		t.Fatalf("%v", f.tester.Texts())
	}
	if f.data.Collection.ParentOf(tab.APIID) != folder {
		t.Fatal(f.data.Collection.ParentOf(tab.APIID))
	}
	if f.data.Collection.SelectedNodeID != tab.APIID {
		t.Fatal("selected", f.data.Collection.SelectedNodeID)
	}
}

func TestSavingInactiveTabKeepsActiveRequestSelected(t *testing.T) {
	f := newFixture(t)
	folder := f.folder("", "Folder")
	id := f.request(folder, "Linked", "https://example.test/linked")
	f.reload()
	ws := f.data.Workspace
	key := ws.CreateHTTPRequestTab(logic.DraftNew, nil)
	ws.FindTab(key).HTTP.URL = "https://example.test/new"
	f.click("Folder")
	f.click("Linked")

	f.view.SaveTab(key)
	f.settle()
	f.click(locales.CommonSave())
	if ws.FindTab(key).APIID == "" || ws.ActiveTab().APIID != id || f.data.Collection.SelectedNodeID != id {
		t.Fatal("saving a background tab lost the active request selection")
	}
}

func TestSaveDialogPicksFolderFromTree(t *testing.T) {
	f := newFixture(t)
	parent := f.folder("", "Parent")
	child := f.folder(parent, "Child")
	grandchild := f.folder(child, "Grandchild")
	sibling := f.folder(child, "Sibling")
	f.folder("", "Other")
	f.reload()
	// The sidebar stays collapsed, so nested names appear only in the dialog.
	f.data.Collection.LastSelectedFolderID = grandchild
	workspace := f.data.Workspace
	key := workspace.CreateHTTPRequestTab(logic.DraftNew, nil)
	workspace.FindTab(key).HTTP.URL = "http://example.com/"
	f.view.SaveTab(key)
	f.settle()
	if f.view.save.parent.Peek() != grandchild {
		t.Fatalf("default folder not selected: %+v", f.view.save.parent.Peek())
	}
	if !f.has("Grandchild") || !f.has("Sibling") || !f.has("/Parent/Child/Grandchild") {
		t.Fatalf("default folder not revealed: %v", f.tester.Texts())
	}
	rendertest.ShootThemes(t, f.tester, "collection-save-folder-tree", f.setDark)
	f.click("Sibling")
	if f.view.save.parent.Peek() != sibling || !f.has("/Parent/Child/Sibling") {
		t.Fatalf("parent = %q, %v", f.view.save.parent.Peek(), f.tester.Texts())
	}
	x, y := f.center("Sibling")
	f.tester.Press(ui.Point{X: x, Y: y}, ui.Ctrl)
	f.tester.Release(ui.Point{X: x, Y: y})
	f.settle()
	if f.view.save.parent.Peek() != sibling {
		t.Fatalf("Ctrl-click cleared the destination: %q", f.view.save.parent.Peek())
	}
	f.click(locales.CommonSave())
	tab := workspace.FindTab(key)
	if f.view.save.open.Peek() || tab.APIID == "" || f.data.Collection.ParentOf(tab.APIID) != sibling {
		t.Fatalf("saved into %q", f.data.Collection.ParentOf(tab.APIID))
	}
}

func TestSaveDialogDropsDeletedDestination(t *testing.T) {
	f := newFixture(t)
	// Nested folders keep their names out of the collapsed sidebar.
	root := f.folder("", "Root")
	keep := f.folder(root, "Keep")
	gone := f.folder(root, "Gone")
	f.reload()
	f.data.Collection.LastSelectedFolderID = gone
	key := f.data.Workspace.CreateHTTPRequestTab(logic.DraftNew, nil)
	f.view.SaveTab(key)
	f.settle()
	if f.view.save.parent.Peek() != gone {
		t.Fatal(f.view.save.parent.Peek())
	}
	if err := f.service.DeleteNodes([]string{gone}); err != nil {
		t.Fatal(err)
	}
	f.reload()
	if f.view.save.parent.Peek() != "" || f.has("/Root/Gone") {
		t.Fatalf("deleted destination kept: %q", f.view.save.parent.Peek())
	}
	if save, ok := f.tester.AccessByRole(ui.RoleButton, locales.CommonSave()); !ok || !save.Disabled {
		t.Fatal("save stays available without a destination")
	}
	f.click("Keep")
	if f.view.save.parent.Peek() != keep {
		t.Fatal(f.view.save.parent.Peek())
	}
}

func TestSavingALinkedTabUpdatesWithoutDialog(t *testing.T) {
	f := newFixture(t)
	folder := f.folder("", "Folder")
	id := f.request(folder, "Linked", "http://example.com/")
	f.reload()
	f.data.Collection.Expanded.Add(folder)
	f.settle()
	f.click("Linked")
	workspace := f.data.Workspace
	tab := workspace.ActiveTab()
	if tab.APIID != id || tab.Title != "Linked" {
		t.Fatalf("%+v", tab)
	}
	tab.HTTP.URL = "http://example.com/changed"
	if !workspace.IsDirty(tab.Key) {
		t.Fatal("dirty")
	}
	f.view.SaveTab(tab.Key)
	f.settle()
	if f.view.save.open.Peek() || workspace.IsDirty(tab.Key) {
		t.Fatal("linked save needs no dialog")
	}
	stored, err := f.service.GetRequest(id)
	if err != nil || stored.HTTP.URL != "http://example.com/changed" {
		t.Fatal(err, stored)
	}
	f.click("Linked")
	if len(workspace.Tabs) != 2 || workspace.ActiveKey != tab.Key {
		t.Fatalf("existing tab reused: %d", len(workspace.Tabs))
	}
}

func TestCopyOpensSelectedRequestWithoutReplacingOriginalDraft(t *testing.T) {
	f := newFixture(t)
	folder := f.folder("", "Folder")
	const savedURL = "https://example.test/saved"
	id := f.request(folder, "Original", savedURL)
	f.reload()
	f.click("Folder")
	f.click("Original")
	workspace := f.data.Workspace
	original := workspace.ActiveTab()
	original.HTTP.URL = "https://example.test/edited"
	workspace.DraftChanged(original.Key)

	f.menu("Original", locales.CommonCopy())
	selected := f.data.Collection.SelectedNodeID
	tab := workspace.ActiveTab()
	if selected == id || tab.APIID != selected || tab.Title != "Original (1)" || tab.Title != f.data.Collection.NodeName(selected) {
		t.Fatalf("selected %q, active tab %q linked to %q", selected, tab.Title, tab.APIID)
	}
	if tab.HTTP == nil || tab.HTTP.URL != savedURL || workspace.IsDirty(tab.Key) {
		t.Fatal("copy did not open with the saved request")
	}
	if workspace.FindTabByAPIID(id) != original || original.HTTP.URL != "https://example.test/edited" || !workspace.IsDirty(original.Key) {
		t.Fatal("copy replaced the original tab or changed its unsaved draft")
	}
	f.click("Original (1)")
	if workspace.ActiveTab() != tab || len(workspace.Tabs) != 3 {
		t.Fatal("opening the copy again did not reuse its tab")
	}
}

func TestCopyDoesNotOverrideNewerSelection(t *testing.T) {
	f := newFixture(t)
	folder := f.folder("", "Folder")
	id := f.request(folder, "Original", "https://example.test/")
	other := f.request(folder, "Other", "https://other.test/")
	f.reload()
	f.click("Folder")
	f.click("Original")

	f.view.duplicate(id)
	// Choose another row before the main thread receives the copy result.
	f.click("Other")
	if !f.has("Original (1)") || f.data.Collection.SelectedNodeID != other || f.data.Workspace.ActiveTab().APIID != other {
		t.Fatal("copy did not preserve the newer selection and active tab")
	}

	f.view.duplicate(other)
	f.data.Workspace.ActivateCapture()
	f.settle()
	if !f.has("Other (1)") || f.data.Collection.SelectedNodeID != other || f.data.Workspace.ActiveKey != logic.CaptureTabKey {
		t.Fatal("copy took focus back after switching tabs")
	}
}

func TestCopySupersedesPendingOpen(t *testing.T) {
	f := newFixture(t)
	folder := f.folder("", "Folder")
	socket, err := f.service.SaveWebSocketRequest(folder, "Socket", &apicollectionservice.SavedWebSocketRequest{URL: "wss://example.test/socket"})
	if err != nil {
		t.Fatal(err)
	}
	f.reload()
	f.view.open(socket.ID)
	f.data.Runtime.Jobs.Wait() // The original's result is queued for the main thread.
	f.view.duplicate(socket.ID)
	f.settle()
	tab := f.data.Workspace.ActiveTab()
	if tab.APIID != f.data.Collection.SelectedNodeID || tab.APIID == socket.ID || tab.WebSocket == nil || tab.WebSocket.URL != socket.WebSocket.URL {
		t.Fatalf("expected the WebSocket copy to open, got %q", tab.Title)
	}
}

func TestRenamingRequestUpdatesOpenTabWithoutReplacingDraft(t *testing.T) {
	f := newFixture(t)
	folder := f.folder("", "Folder")
	id := f.request(folder, "Original", "https://example.test/")
	f.request(folder, "Other", "https://other.test/")
	f.reload()
	f.click("Folder")
	f.click("Original")
	workspace := f.data.Workspace
	tab := workspace.ActiveTab()
	if tab.APIID != id || tab.HTTP == nil {
		t.Fatal("the saved request did not open")
	}
	tab.HTTP.URL = "https://example.test/edited"
	workspace.DraftChanged(tab.Key)
	f.click("Other")
	other := workspace.ActiveTab()
	revision := workspace.Observe()
	f.menu("Original", locales.ApiCollectionRename())
	f.tester.Key(ui.Cmd, ui.KeyA)
	f.tester.Type("  Renamed  ")
	f.tester.Key(0, ui.KeyEnter)
	f.settle()
	saved := f.data.Collection.Request(id)
	if saved == nil || saved.Name != "Renamed" {
		t.Fatal("the collection did not accept the rename")
	}
	if tab.Title != saved.Name || tab.HTTP.Name != saved.Name || tab.APIUpdatedAt != saved.UpdatedAt {
		t.Fatalf("tab title %q, draft name %q, updated at %d", tab.Title, tab.HTTP.Name, tab.APIUpdatedAt)
	}
	if workspace.Observe() == revision {
		t.Fatal("the tab strip was not notified of the rename")
	}
	if workspace.ActiveTab() != other || other.Title != "Other" || workspace.FindTabByAPIID(id) != tab {
		t.Fatal("rename replaced a tab or changed the active tab")
	}
	if tab.HTTP.URL != "https://example.test/edited" || !workspace.IsDirty(tab.Key) {
		t.Fatal("rename changed the draft or its saved baseline")
	}
}

func TestDeletingRequestClosesItsTab(t *testing.T) {
	f := newFixture(t)
	folder := f.folder("", "Folder")
	id := f.request(folder, "Open Me", "http://example.com/")
	f.reload()
	f.data.Collection.Expanded.Add(folder)
	f.settle()
	f.click("Open Me")
	if f.data.Workspace.FindTabByAPIID(id) == nil {
		t.Fatal("opened")
	}
	f.menu("Folder", locales.CommonDelete())
	f.confirm.Accept()
	f.settle()
	if f.data.Workspace.FindTabByAPIID(id) != nil {
		t.Fatal("tab of a deleted request stays open")
	}
}

func TestRoundTripKeepsEverySavedField(t *testing.T) {
	f := newFixture(t)
	folder := f.folder("", "Folder")
	f.reload()
	workspace := f.data.Workspace
	state := logic.BuildEmptyHTTPEditorState(logic.DraftNew)
	state.Method, state.URL = "PUT", "https://example.com/a?x=1"
	state.Params = []logic.EditableRow{{Key: "x", Value: "1", Enabled: true}, {Key: "off", Value: "2"}}
	state.Headers = []logic.EditableRow{{Key: "X-B", Value: "1", Enabled: true}, {Key: "X-A", Value: "2", Enabled: true}, {Key: "X-Off", Value: "3"}}
	state.RequestBodyType, state.RequestBodyText = logic.BodyTypeJSON, `{"k":"v"}`
	state.RequestBodyURLEncoded = []logic.EditableRow{{Key: "u", Value: "e", Enabled: true}}
	state.RequestBodyFormData = []logic.FormDataItem{{ID: "f1", Enabled: true, Name: "field", ItemType: logic.FormDataItemText, Value: "val"}}
	state.InlineScriptEnabled, state.PluginsEnabled, state.InlineScriptSource = true, true, "print('saved')"
	state.Settings = logic.HTTPSendSettings{ProxyMode: logic.ProxyModeCustom, Protocol: string(logic.ProtocolHTTP2), CustomProxy: "http://127.0.0.1:9", TimeoutMs: 2500, SkipVerifyTLS: true, TLSClientHelloID: "chrome_auto", HTTP2Fingerprint: "1:1|2|3|m,a,s,p", MaxRedirects: 7}
	key := workspace.CreateHTTPRequestTab(logic.DraftNew, state)
	var saved *store.CollectionRequest
	workspace.SaveTabAsAPI(key, folder, "Everything", func(request *store.CollectionRequest, err error) {
		if err != nil {
			t.Error(err)
		}
		saved = request
	})
	f.settle()
	workspace.CloseTab(key)
	stored, err := f.service.GetRequest(saved.ID)
	if err != nil {
		t.Fatal(err)
	}
	reopened := logic.BuildHTTPEditorStateFromSaved(stored.HTTP, stored.Name)
	if reopened.Method != "PUT" || reopened.URL != state.URL || reopened.RequestBodyType != logic.BodyTypeJSON || reopened.RequestBodyText != `{"k":"v"}` {
		t.Fatalf("%+v", reopened)
	}
	if reopened.Settings != state.Settings {
		t.Fatalf("%+v vs %+v", reopened.Settings, state.Settings)
	}
	if reopened.InlineScriptSource != "print('saved')" || reopened.InlineScriptEnabled || reopened.PluginsEnabled {
		t.Fatalf("%+v", reopened)
	}
	if len(reopened.Headers) != 3 || reopened.Headers[0].Key != "X-B" || reopened.Headers[1].Key != "X-A" || reopened.Headers[2].Enabled {
		t.Fatalf("%+v", reopened.Headers)
	}
	if len(reopened.Params) != 2 || reopened.Params[1].Key != "off" || reopened.Params[1].Enabled {
		t.Fatalf("%+v", reopened.Params)
	}
	if len(reopened.RequestBodyURLEncoded) == 0 || reopened.RequestBodyURLEncoded[0].Key != "u" || reopened.RequestBodyFormData[0].Name != "field" {
		t.Fatalf("%+v %+v", reopened.RequestBodyURLEncoded, reopened.RequestBodyFormData)
	}
	socket := logic.BuildEmptyWebSocketClientState(logic.DraftNew)
	socket.URL, socket.DraftType, socket.DraftText = "wss://example.com/s", "json", `{"m":1}`
	socket.Headers = []logic.EditableRow{{Key: "X-W", Value: "1", Enabled: true}}
	socket.Settings = logic.WebSocketSettings{ProxyMode: logic.ProxyModeSystem, TimeoutMs: 900, SkipVerifyTLS: true, TLSClientHelloID: "firefox_auto"}
	socketKey := workspace.CreateWebSocketClientTab(logic.DraftNew, socket)
	workspace.SaveTabAsAPI(socketKey, folder, "Socket", func(request *store.CollectionRequest, err error) {
		if err != nil {
			t.Error(err)
		}
		saved = request
	})
	f.settle()
	storedSocket, err := f.service.GetRequest(saved.ID)
	if err != nil {
		t.Fatal(err)
	}
	reopenedSocket := logic.BuildWebSocketClientStateFromSaved(storedSocket.WebSocket, storedSocket.Name)
	if reopenedSocket.URL != socket.URL || reopenedSocket.DraftText != socket.DraftText || reopenedSocket.DraftType != "json" || reopenedSocket.Settings != socket.Settings || reopenedSocket.Headers[0].Key != "X-W" {
		t.Fatalf("%+v", reopenedSocket)
	}
}

func TestOlderSavedRequestUsesDefaults(t *testing.T) {
	state := logic.BuildHTTPEditorStateFromSaved(&apicollectionservice.SavedHTTPRequest{Method: "GET", URL: "http://x/"}, "old")
	if state.Settings.Protocol != string(logic.ProtocolAuto) || state.Settings.MaxRedirects != 0 || state.Settings.SkipVerifyTLS || state.Settings.TLSClientHelloID != "golang" || state.Settings.ProxyMode != logic.ProxyModeNone {
		t.Fatalf("%+v", state.Settings)
	}
	if state.InlineScriptSource != logic.DefaultHTTPRequestPythonScript {
		t.Fatalf("%q", state.InlineScriptSource)
	}
}

// Opening a row's menu selects the row, and a folder's menu lists the
// folder's actions.
func TestRowMenuSelectsItsRow(t *testing.T) {
	f := newFixture(t)
	parent := f.folder("", "Parent")
	child := f.folder(parent, "Child")
	f.reload()
	f.data.Collection.Expanded.Add(parent)
	f.settle()
	if err := menutest.Open(f.tester, f.settle, "Child"); err != nil {
		t.Fatal(err)
	}
	if f.data.Collection.SelectedNodeID != child {
		t.Fatalf("selected %q, want %q", f.data.Collection.SelectedNodeID, child)
	}
	for _, label := range []string{locales.ApiCollectionNewChildFolder(), locales.ApiCollectionRename(), locales.ApiCollectionMoveToRoot(), locales.CommonDelete()} {
		if _, ok := menutest.Item(f.tester, label); !ok {
			t.Fatalf("no %q in %v", label, f.tester.Texts())
		}
	}
	if _, ok := menutest.Item(f.tester, locales.CommonCopy()); ok {
		t.Fatal("a folder offers Copy")
	}
	menutest.Close(f.tester, f.settle)
	if menutest.Shown(f.tester) {
		t.Fatal("Escape leaves the menu open")
	}
}
