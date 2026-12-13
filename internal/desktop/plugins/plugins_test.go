package plugins

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/josexy/flowlens/internal/desktop/internal/rendertest"
	apptheme "github.com/josexy/flowlens/internal/desktop/theme"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/josexy/flowlens/internal/desktop/internal/keytest"
	"github.com/josexy/flowlens/internal/desktop/pythonapi"
	"github.com/josexy/flowlens/internal/desktop/runtime/runtimetest"
	"github.com/josexy/flowlens/internal/desktop/shortcuts"
	"github.com/josexy/flowlens/internal/desktop/store"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	"github.com/josexy/flowlens/internal/pkg/database"
	pythonpluginservice "github.com/josexy/flowlens/internal/services/python_plugin_service"
	settingservice "github.com/josexy/flowlens/internal/services/setting_service"
	"github.com/josexy/flowlens/locales"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

// serviceBackend uses the real plugin service, except what needs Python.
type serviceBackend struct {
	*pythonpluginservice.PythonPluginService
	validate   func(string) (*store.Plugin, error)
	reload     func(string) (*store.Plugin, error)
	reorder    func([]string) error
	createFile func(string, string) (*store.Plugin, error)
	deleteFile func(string, string) (*store.Plugin, error)
	enable     func(string, bool) (*store.Plugin, error)
	updateRule func(string, string, pythonpluginservice.UpdateRuleInput) (*store.PluginRule, error)
	opened     []string
}

func (b *serviceBackend) SetPluginEnabled(id string, enabled bool) (*store.Plugin, error) {
	if b.enable != nil {
		return b.enable(id, enabled)
	}
	return b.PythonPluginService.SetPluginEnabled(id, enabled)
}

func (b *serviceBackend) UpdateRule(id, ruleID string, input pythonpluginservice.UpdateRuleInput) (*store.PluginRule, error) {
	if b.updateRule != nil {
		return b.updateRule(id, ruleID, input)
	}
	return b.PythonPluginService.UpdateRule(id, ruleID, input)
}

func (b *serviceBackend) CreatePluginFile(id, path string) (*store.Plugin, error) {
	if b.createFile != nil {
		return b.createFile(id, path)
	}
	return b.PythonPluginService.CreatePluginFile(id, path)
}

func (b *serviceBackend) DeletePluginFile(id, path string) (*store.Plugin, error) {
	if b.deleteFile != nil {
		return b.deleteFile(id, path)
	}
	return b.PythonPluginService.DeletePluginFile(id, path)
}

func (b *serviceBackend) ReorderPlugins(ids []string) error {
	if b.reorder != nil {
		return b.reorder(ids)
	}
	return b.PythonPluginService.ReorderPlugins(ids)
}

func (b *serviceBackend) ValidatePlugin(id string) (*store.Plugin, error) {
	if b.validate != nil {
		return b.validate(id)
	}
	return b.GetPlugin(id)
}

func (b *serviceBackend) ReloadPlugin(id string) (*store.Plugin, error) {
	if b.reload != nil {
		return b.reload(id)
	}
	return b.GetPlugin(id)
}

func (b *serviceBackend) GetRuntimeStatus() (*store.PluginRuntimeStatus, error) {
	return &store.PluginRuntimeStatus{Enabled: true, Ready: true}, nil
}

func (b *serviceBackend) OpenPluginsDirectory() error {
	b.opened = append(b.opened, "root")
	return nil
}

func (b *serviceBackend) OpenPluginDirectory(id string) error {
	b.opened = append(b.opened, id)
	return nil
}

type fixture struct {
	t        *testing.T
	backend  *serviceBackend
	data     *store.Store
	window   *runtimetest.Window
	tester   *ui.Tester
	notifier *widgets.Notifier
	dispatch *shortcuts.Dispatcher
	view     *View
	help     *Help
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	i18n.SetLocaleFunc(func() string { return "en" })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	t.Setenv("AppData", t.TempDir())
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
	service, err := pythonpluginservice.New(db, settings)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = service.Shutdown() })
	candidates, err := service.DiscoverInterpreters("")
	if err != nil {
		t.Fatalf("discover Python interpreters: %v", err)
	}
	if len(candidates) == 0 {
		t.Skip("saving plugin files requires an available CPython 3 interpreter")
	}
	python := candidates[0].InterpreterPath
	if _, err := service.ConfigureRuntime(settingservice.PythonPluginConfig{Enabled: true, InterpreterPath: python, HookTimeoutMs: 5000}); err != nil {
		t.Fatal(err)
	}
	backend := &serviceBackend{PythonPluginService: service}
	rt := store.NewRuntime()
	window := &runtimetest.Window{}
	rt.Dispatcher.SetMain(window)
	t.Cleanup(rt.Close)
	data := store.New(rt, store.Dependencies{Settings: store.SettingsDependencies{Backend: settings}, Plugins: backend,
		PluginEvents: store.PluginEvents{Registry: &service.Events.Registry, Status: &service.Events.Status},
	})
	t.Cleanup(data.Plugins.Cleanup)
	if err := data.Settings.Load(); err != nil {
		t.Fatal(err)
	}
	f := &fixture{t: t, backend: backend, data: data, window: window, notifier: &widgets.Notifier{}}
	f.dispatch = shortcuts.NewDispatcher(func() *settingservice.ShortcutConfig { return nil })
	f.view = New(data, f.dispatch, f.notifier)
	f.help = NewHelp(data.Workbench, f.notifier, func() string { return "en" })
	f.view.OpenHelp = data.Workbench.OpenPythonHelp
	f.tester = rendertest.New(t, func() {
		theme := apptheme.Begin(func() nui.AppConfig { return data.Settings.Theme().Config })
		root := ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill))
		root.Children(func() {
			ui.Box().Style(s.Width(320), s.Height(s.Fill), s.NoShrink(true)).Children(func() { f.view.Sidebar(theme) })
			ui.Box().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Height(s.Fill)).Children(func() { f.view.Content(theme) })
		})
		ui.Show(f.help.Visible, f.dispatch.NoteModal)
		f.help.Build(theme)
		f.notifier.Show(theme)
		f.dispatch.Install(root)
	}, 1500, 900)
	f.tester.SetLocale("en")
	f.settle()
	return f
}

func (f *fixture) settle() {
	for range 6 {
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

func (f *fixture) create(name, description string) *store.Plugin {
	f.t.Helper()
	var created *store.Plugin
	f.data.Plugins.CreatePlugin(name, description, func(plugin *store.Plugin, err error) {
		if err != nil {
			f.t.Error(err)
		}
		created = plugin
	})
	f.settle()
	if created == nil {
		f.t.Fatal("not created")
	}
	return created
}

func (f *fixture) center(label string) (float32, float32) {
	f.t.Helper()
	rect, ok := f.tester.Find(label)
	if !ok {
		f.t.Fatalf("no %q in %v", label, f.tester.Texts())
	}
	return rect.X + rect.W/2, rect.Y + rect.H/2
}

func (f *fixture) drag(label string, dy float32) {
	f.t.Helper()
	x, y := f.center(label)
	f.dragFrom(x, y, dy)
}

func (f *fixture) dragFrom(x, y, dy float32) {
	f.t.Helper()
	f.tester.Press(ui.Point{X: x, Y: y}, 0)
	f.tester.Frame()
	const steps = 10
	for step := 1; step <= steps; step++ {
		f.tester.MoveTo(ui.Point{X: x, Y: y + dy*float32(step)/steps})
		f.tester.Frame()
	}
	f.tester.Release(ui.Point{X: x, Y: y + dy})
	f.settle()
}

func TestCreateSearchEnableAndDirectory(t *testing.T) {
	f := newFixture(t)
	if !f.has(locales.PythonPluginsEmpty()) {
		t.Fatalf("%v", f.tester.Texts())
	}
	f.click(locales.PythonPluginsCreate())
	f.click(locales.PythonPluginsCreate() + " " + locales.PythonPluginsCreateTitle())
	if !f.has(locales.PythonPluginsNameRequired()) {
		t.Fatalf("%v", f.tester.Texts())
	}
	f.view.create.name.Set("Alpha")
	f.settle()
	f.click(locales.PythonPluginsCreate() + " " + locales.PythonPluginsCreateTitle())
	if !f.has("Alpha") || f.data.Plugins.SelectedPlugin() == nil || f.data.Plugins.SelectedPlugin().Name != "Alpha" {
		t.Fatalf("%v", f.tester.Texts())
	}
	f.create("Beta", "second one")
	f.view.search.Set("second")
	f.settle()
	if f.has("Alpha") || !f.has("Beta") {
		t.Fatalf("%v", f.tester.Texts())
	}
	f.view.search.Set("nothing")
	f.settle()
	if !f.has(locales.PythonPluginsNoSearchResults()) {
		t.Fatalf("%v", f.tester.Texts())
	}
	f.view.search.Set("")
	f.settle()
	f.click(locales.CommonEnabled() + " Alpha")
	plugin, err := f.backend.GetPlugin(f.data.Plugins.Plugins[0].ID)
	if err != nil || !plugin.Enabled {
		t.Fatal(err, plugin)
	}
	f.click(locales.PythonPluginsOpenRootDirectory())
	if !slices.Contains(f.backend.opened, "root") {
		t.Fatal(f.backend.opened)
	}
	if !f.has(locales.PythonRuntimeReady()) {
		t.Fatalf("%v", f.tester.Texts())
	}
}

func TestDragSavesPluginOrder(t *testing.T) {
	f := newFixture(t)
	first := f.create("First", "")
	second := f.create("Second", "")
	f.drag("First", pluginRowHeight*1.2)
	listed, err := f.backend.ListPlugins()
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, plugin := range listed {
		ids = append(ids, plugin.ID)
	}
	if !slices.Equal(ids, []string{second.ID, first.ID}) {
		t.Fatalf("%v", ids)
	}
	if f.data.Plugins.Plugins[0].ID != second.ID {
		t.Fatal("the list follows")
	}
}

func TestPluginDragKeepsOrderUntilDropAndRestoresOnFailure(t *testing.T) {
	f := newFixture(t)
	first := f.create("First", "")
	second := f.create("Second", "")
	writes := 0
	f.backend.reorder = func(ids []string) error {
		writes++
		if !slices.Equal(ids, []string{second.ID, first.ID}) {
			t.Errorf("unexpected order %v", ids)
		}
		return errors.New("disk full")
	}
	x, y := f.center("First")
	f.tester.Press(ui.Point{X: x, Y: y}, 0)
	f.tester.MoveTo(ui.Point{X: x, Y: y + pluginRowHeight*1.2})
	f.tester.Frame()
	if f.data.Plugins.Plugins[0].ID != first.ID || writes != 0 {
		t.Fatal("drag changed the store before drop")
	}
	f.tester.Key(0, ui.KeyEscape)
	f.tester.Release(ui.Point{X: x, Y: y + pluginRowHeight*1.2})
	f.settle()
	if writes != 0 || f.data.Plugins.SelectedPluginID != second.ID {
		t.Fatal("canceling a drag saved or selected the dragged plugin")
	}
	f.drag("First", pluginRowHeight*1.2)
	if writes != 1 || f.data.Plugins.Plugins[0].ID != first.ID || !f.has(locales.PythonPluginsReorderFailed("disk full")) {
		t.Fatal("failed reorder did not restore the saved order", writes)
	}
	f.view.search.Set("First")
	f.settle()
	f.drag("First", pluginRowHeight*1.2)
	if writes != 1 {
		t.Fatal("filtered list reordered")
	}
}

func TestFilesCreateSaveRenameDeleteAndEscape(t *testing.T) {
	f := newFixture(t)
	plugin := f.create("Files", "")
	plugins := f.data.Plugins
	if plugins.SelectedFilePath != "main.py" {
		t.Fatalf("%q %v", plugins.SelectedFilePath, plugins.Files)
	}
	f.click(locales.PythonPluginsNewFile())
	f.view.fileModal.path.Set("../outside.py")
	f.settle()
	f.click(locales.PythonPluginsConfirm())
	if !f.view.fileModal.open.Peek() || f.view.fileModal.err.Peek() == "" || !f.has(f.view.fileModal.err.Peek()) {
		t.Fatalf("escape rejected: %+v", f.view.fileModal)
	}
	f.view.fileModal.open.Set(false)
	f.settle()
	if slices.Contains(plugins.Files, "../outside.py") {
		t.Fatal(plugins.Files)
	}
	f.view.fileModal.show(false, "lib/util.py")
	f.settle()
	f.click(locales.PythonPluginsConfirm())
	if f.view.fileModal.open.Peek() || f.view.fileModal.busy.Peek() {
		t.Fatal("create file dialog did not close")
	}
	if plugins.SelectedFilePath != "lib/util.py" || !slices.Contains(plugins.Files, "lib/util.py") {
		t.Fatalf("%q %v", plugins.SelectedFilePath, plugins.Files)
	}
	if rows := fileTreeRows(plugins.Files); rows[0].key != "dir:lib" || !rows[0].directory {
		t.Fatalf("%+v", rows)
	}
	plugins.EditFile(plugins.SelectedPluginID, plugins.SelectedFilePath, "x = 1\n")
	f.settle()
	if !plugins.EditorDirty() || !f.dispatch.Invoke(shortcuts.AppSave) {
		t.Fatal("dirty")
	}
	f.settle()
	if plugins.EditorDirty() {
		t.Fatal("saved")
	}
	saved, err := f.backend.ReadPluginFile(plugin.ID, "lib/util.py")
	if err != nil || saved.Content != "x = 1\n" {
		t.Fatal(err, saved)
	}
	plugins.EditFile(plugins.SelectedPluginID, plugins.SelectedFilePath, "unsaved")
	f.settle()
	f.click(locales.PythonPluginsRenameFile())
	f.view.fileModal.path.Set("lib/renamed.py")
	f.settle()
	f.click(locales.PythonPluginsConfirm())
	if f.view.fileModal.open.Peek() || f.view.fileModal.busy.Peek() {
		t.Fatal("rename file dialog did not close")
	}
	if plugins.SelectedFilePath != "lib/renamed.py" || plugins.EditorContent != "unsaved" {
		t.Fatalf("draft follows the rename: %q %q", plugins.SelectedFilePath, plugins.EditorContent)
	}
	f.click(locales.PythonPluginsDeleteFile())
	if !f.has(locales.PythonPluginsDeleteFileConfirm("lib/renamed.py")) {
		t.Fatalf("%v", f.tester.Texts())
	}
	if !strings.Contains(strings.ToLower(locales.PythonPluginsDeleteFileConfirm("x")), "unsaved") {
		t.Fatal("the confirmation mentions unsaved content")
	}
	f.click(locales.CommonDelete())
	if f.view.deleting.file.open.Peek() || f.view.deleting.file.busy.Peek() {
		t.Fatal("delete file dialog did not close")
	}
	if slices.Contains(plugins.Files, "lib/renamed.py") || plugins.SelectedFilePath != "main.py" {
		t.Fatalf("%q %v", plugins.SelectedFilePath, plugins.Files)
	}
}

func TestDraftsSurviveSwitchingPlugins(t *testing.T) {
	f := newFixture(t)
	first := f.create("First", "")
	plugins := f.data.Plugins
	plugins.EditFile(first.ID, "main.py", "first draft")
	f.settle()
	second := f.create("Second", "")
	if plugins.SelectedPluginID != second.ID || plugins.EditorContent == "first draft" {
		t.Fatal("second shown")
	}
	plugins.EditFile(second.ID, "main.py", "second draft")
	f.settle()
	code := f.view.python
	oldChange := code.OnChange
	f.click("First")
	oldChange("late edit")
	if plugins.SelectedPluginID != first.ID || plugins.EditorContent != "first draft" || !plugins.EditorDirty() || f.view.python != code || code.Text() != "first draft" {
		t.Fatal("the target document was lost or overwritten by the previous plugin")
	}
	f.click("Second")
	if f.view.python.Text() != "second draft" {
		t.Fatal("the previous plugin lost its draft")
	}
}

func TestValidateSavesFirstAndFailureKeepsRevision(t *testing.T) {
	f := newFixture(t)
	plugin := f.create("Check", "")
	plugins := f.data.Plugins
	plugins.SelectFile("helpers.py", func(err error) {
		if err != nil {
			t.Error(err)
		}
	})
	f.settle()
	plugins.EditFile(plugins.SelectedPluginID, plugins.SelectedFilePath, "changed = True\n")
	f.settle()
	f.backend.validate = func(id string) (*store.Plugin, error) {
		saved, err := f.backend.ReadPluginFile(id, "helpers.py")
		if err != nil {
			return nil, err
		}
		if saved.Content != "changed = True\n" {
			return nil, errors.New("validation ran before the draft was saved")
		}
		// Saving already validates the fixture's files. Return that persisted
		// revision so registry refreshes and the mutation agree on its value.
		return f.backend.GetPlugin(id)
	}
	f.click(locales.PythonPluginsValidate())
	validated, err := f.backend.GetPlugin(plugin.ID)
	if err != nil || validated == nil || len(validated.ActiveRevision) < 12 || validated.ActiveRevision == plugin.ActiveRevision {
		t.Fatal("validation did not use the newly saved revision", err)
	}
	if plugins.EditorDirty() || !f.has(locales.PythonPluginsValidationSuccess()) || !f.has(locales.PythonPluginsValidationValid()) || !f.has(locales.PythonPluginsRevision(validated.ActiveRevision[:12])) {
		t.Fatalf("%v", f.tester.Texts())
	}
	saved, _ := f.backend.ReadPluginFile(plugin.ID, "helpers.py")
	if saved.Content != "changed = True\n" {
		t.Fatal(saved.Content)
	}
	f.backend.validate = func(string) (*store.Plugin, error) { return nil, errors.New("syntax error on line 1") }
	f.click(locales.PythonPluginsValidate())
	if !f.has(locales.PythonPluginsValidationFailed("syntax error on line 1")) || plugins.SelectedPlugin().ActiveRevision != validated.ActiveRevision {
		t.Fatalf("%v", f.tester.Texts())
	}
	f.backend.reload = func(string) (*store.Plugin, error) { return nil, errors.New("reload boom") }
	f.click(locales.PythonPluginsReload())
	if !f.has(locales.PythonPluginsReloadFailed("reload boom")) || plugins.SelectedPlugin().ActiveRevision != validated.ActiveRevision {
		t.Fatalf("%v", f.tester.Texts())
	}
}

func TestMetadataAndDeletePlugin(t *testing.T) {
	f := newFixture(t)
	plugin := f.create("Old name", "old")
	f.click(locales.PythonPluginsRenamePlugin())
	f.view.metadata.name.Set("New name")
	f.view.metadata.description.Set("new text")
	f.settle()
	f.click(locales.CommonSave() + " " + locales.PythonPluginsEditPlugin())
	stored, err := f.backend.GetPlugin(plugin.ID)
	if err != nil || stored.Name != "New name" || stored.Description != "new text" || f.view.metadata.open.Peek() {
		t.Fatal(err, stored)
	}
	f.click(locales.PythonPluginsDeletePlugin())
	if !f.has(locales.PythonPluginsDeletePluginConfirm("New name")) {
		t.Fatalf("%v", f.tester.Texts())
	}
	f.click(locales.CommonDelete())
	if listed, _ := f.backend.ListPlugins(); len(listed) != 0 || !f.has(locales.PythonPluginsEmpty()) {
		t.Fatalf("%v", f.tester.Texts())
	}
}

func TestParamUndoSurvivesVisitingRules(t *testing.T) {
	f := newFixture(t)
	f.create("Parameters", "")
	plugins := f.data.Plugins
	before := plugins.ParamsDraft
	focus := func() {
		t.Helper()
		f.click(locales.PythonPluginsParams())
		_, top := f.center(locales.PythonPluginsSaveParams())
		for _, field := range f.tester.AccessAll() {
			if field.Name == "Code editor" && field.Bounds.Y > top {
				r := field.Bounds
				f.tester.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
				return
			}
		}
		t.Fatal("missing parameters editor")
	}
	focus()
	f.tester.Key(ui.Cmd, ui.KeyA)
	f.tester.Type(`{"key":1}`)
	f.settle()
	if !plugins.ParamsDirty() {
		t.Fatal("parameters were not edited")
	}
	f.click(locales.PythonPluginsRules())
	focus()
	f.tester.Key(ui.Cmd, ui.KeyZ)
	f.settle()
	if plugins.ParamsDraft != before || plugins.ParamsDirty() {
		t.Fatalf("undo left %q", plugins.ParamsDraft)
	}
}

func TestParamsRejectNonObjects(t *testing.T) {
	f := newFixture(t)
	plugin := f.create("Settings holder", "")
	plugins := f.data.Plugins
	f.click(locales.PythonPluginsParams())
	for _, value := range []string{"[1, 2]", "3", "not json"} {
		plugins.EditParams(plugins.SelectedPluginID, value, "")
		f.settle()
		f.click(locales.PythonPluginsSaveParams())
		stored, _ := f.backend.GetPlugin(plugin.ID)
		if plugins.ParamsError == "" || !f.has(plugins.ParamsError) || stored.ParamsJSON != "{}" {
			t.Fatalf("%q: %q %q", value, plugins.ParamsError, stored.ParamsJSON)
		}
	}
	plugins.EditParams(plugins.SelectedPluginID, `{"b":1,"a":[2]}`, "")
	f.settle()
	f.click(locales.PythonPluginsFormat())
	if plugins.ParamsDraft != "{\n  \"b\": 1,\n  \"a\": [\n    2\n  ]\n}" || plugins.ParamsError != "" {
		t.Fatalf("%q", plugins.ParamsDraft)
	}
	f.click(locales.PythonPluginsSaveParams())
	stored, _ := f.backend.GetPlugin(plugin.ID)
	if plugins.ParamsDirty() || !strings.Contains(stored.ParamsJSON, `"b"`) || !f.has(locales.PythonPluginsParamsSaved()) {
		t.Fatalf("%q", stored.ParamsJSON)
	}
	plugins.EditParams(plugins.SelectedPluginID, "[]", "")
	f.settle()
	f.click(locales.PythonPluginsFormat())
	if plugins.ParamsError != locales.PythonPluginsParamsObjectRequired() {
		t.Fatal(plugins.ParamsError)
	}
}

func TestRulesAddEditReorderDelete(t *testing.T) {
	f := newFixture(t)
	plugin := f.create("Rules", "")
	f.click(locales.PythonPluginsAddRule())
	f.click(locales.PythonPluginsAddRule())
	rules := func() []*store.PluginRule {
		stored, err := f.backend.GetPlugin(plugin.ID)
		if err != nil {
			t.Fatal(err)
		}
		return stored.Rules
	}
	if len(rules()) != 2 || rules()[0].Method != "*" {
		t.Fatalf("%+v", rules())
	}
	f.click("Method 1")
	f.tester.Key(ui.Cmd, ui.KeyA)
	f.tester.Type("post")
	f.settle()
	f.tester.Key(0, ui.KeyEnter)
	f.settle()
	if rules()[0].Method != "POST" {
		t.Fatalf("%+v", rules()[0])
	}
	f.click("URL pattern 2")
	f.tester.Key(ui.Cmd, ui.KeyA)
	f.tester.Type("https://api.example.com/*")
	f.settle()
	f.click("Method 1")
	if rules()[1].URLPattern != "https://api.example.com/*" {
		t.Fatalf("saved on leaving the field: %+v", rules()[1])
	}
	first := rules()[0].ID
	// Text selection must not turn into a row drag when crossing another row.
	f.drag("URL pattern 1", ruleRowHeight*1.2)
	if rules()[0].ID != first {
		t.Fatal("dragging inside a text input reordered its rule")
	}
	method, ok := f.tester.Find("Method 1")
	if !ok {
		t.Fatal("missing rule method field")
	}
	// Start in the row padding, outside the text input's selection area.
	f.dragFrom(method.X-5, method.Y+method.H/2, ruleRowHeight*1.2)
	if got := rules(); got[1].ID != first {
		t.Fatalf("%+v", got)
	}
	f.click(locales.PythonPluginsDeleteRule() + " 1")
	if len(rules()) != 1 {
		t.Fatalf("%+v", rules())
	}
}

func TestHelpSearchesAndCopiesPrompt(t *testing.T) {
	f := newFixture(t)
	f.click(locales.PythonPluginHelpTitle())
	// The help slides in over the window.
	f.tester.Advance(time.Second)
	f.settle()
	messages := pythonapi.MessagesFor("en")
	if !f.help.Visible() || !f.has(messages.Global) {
		t.Fatalf("%v", f.tester.Texts())
	}
	f.click(messages.CopyContext)
	if f.tester.Clipboard() != pythonapi.SystemPrompt(pythonapi.ScopeGlobal, "en") {
		t.Fatal("prompt")
	}
	f.click(messages.Reference)
	if f.help.tab.Peek() != "reference" {
		t.Fatal(f.help.tab.Peek())
	}
	f.help.query.Set("write_file")
	f.settle()
	if !f.has("Body.write_file(path: str) -> FileDescriptor") && !strings.Contains(strings.Join(f.tester.Texts(), "\n"), "write_file") {
		t.Fatalf("%v", f.tester.Texts())
	}
	f.help.query.Set("no such api at all")
	f.settle()
	if !f.has(messages.NoResults) {
		t.Fatalf("%v", f.tester.Texts())
	}
	f.click(messages.Close)
	if f.help.Visible() {
		t.Fatal("closed")
	}
}

func TestHelpClosesWhenItsContextChanges(t *testing.T) {
	f := newFixture(t)
	context := ui.NewSignal("a")
	f.help.Context = context.Get
	f.data.Workbench.OpenPythonHelp(pythonapi.ScopeInline)
	f.tester.Advance(time.Second)
	f.settle()
	if !f.help.Visible() || !f.has(pythonapi.MessagesFor("en").Inline) {
		t.Fatalf("%v", f.tester.Texts())
	}
	context.Set("b")
	f.settle()
	if f.help.Visible() {
		t.Fatal("closes with its context")
	}
}

func TestPythonEditorOffersTheAPI(t *testing.T) {
	f := newFixture(t)
	f.create("Assist", "")
	state := f.view.python.State()
	if state.OnCompletion == nil || state.OnHover == nil {
		t.Fatal("assistance attached")
	}
	f.data.Plugins.EditFile(f.data.Plugins.SelectedPluginID, f.data.Plugins.SelectedFilePath, "request.he")
	f.settle()
	f.view.python.State().SetSelections(selectionAt(len("request.he")))
	state.OnCompletion(editorRequest(len("request.he")))
	f.settle()
	if !f.has("headers") {
		t.Fatalf("%v", f.tester.Texts())
	}
}

// The help is a Slideover: a dialog at the window's right edge, closed by
// Escape as by its close button.
func TestHelpSlidesOverTheWindow(t *testing.T) {
	f := newFixture(t)
	f.click(locales.PythonPluginHelpTitle())
	f.tester.Advance(time.Second)
	f.settle()
	messages := pythonapi.MessagesFor("en")
	dialog, ok := f.tester.AccessByRole(ui.RoleDialog, messages.Title)
	if !ok {
		t.Fatalf("no help dialog in %v", f.tester.Texts())
	}
	if right := dialog.Bounds.X + dialog.Bounds.W; right < 1499 || dialog.Bounds.W > 421 {
		t.Fatalf("help at %v, want 420 wide at the right edge", dialog.Bounds)
	}
	f.tester.Key(0, ui.KeyEscape)
	f.tester.Advance(time.Second)
	f.settle()
	if f.help.Visible() {
		t.Fatal("Escape leaves the help open")
	}
	if _, ok := f.tester.AccessByRole(ui.RoleDialog, messages.Title); ok {
		t.Fatal("the help stays on show after closing")
	}
}

func selectionAt(offset int) editor.Selection { return editor.Selection{Anchor: offset, Head: offset} }

func editorRequest(offset int) editor.CompletionRequest {
	return editor.CompletionRequest{Offset: offset}
}

func TestKeyboardPluginAndFileNavigationPreservesDrafts(t *testing.T) {
	f := newFixture(t)
	first := f.create("First", "")
	f.data.Plugins.EditFile(f.data.Plugins.SelectedPluginID, f.data.Plugins.SelectedFilePath, "first draft")
	f.settle()
	second := f.create("Second", "")
	keytest.TabTo(t, f.tester, locales.CommonEnabled()+" First")
	f.tester.Key(0, ui.KeySpace)
	f.settle()
	plugin, err := f.backend.GetPlugin(first.ID)
	if err != nil || !plugin.Enabled || f.data.Plugins.SelectedPluginID != second.ID {
		t.Fatal("switch did not toggle once independently of navigation", err)
	}
	keytest.TabTo(t, f.tester, "First", ui.Shift)
	f.tester.Key(0, ui.KeyEnter)
	f.settle()
	if f.data.Plugins.SelectedPluginID != first.ID || f.data.Plugins.EditorContent != "first draft" {
		t.Fatal("plugin keyboard navigation lost the draft")
	}
	f.data.Plugins.CreateFile("extra.py", func(_ *store.Plugin, err error) {
		if err != nil {
			t.Error(err)
		}
	})
	f.settle()
	f.data.Plugins.EditFile(f.data.Plugins.SelectedPluginID, f.data.Plugins.SelectedFilePath, "extra draft")
	f.settle()
	keytest.TabTo(t, f.tester, "main.py")
	f.tester.Key(0, ui.KeySpace)
	f.settle()
	if f.data.Plugins.SelectedFilePath != "main.py" || f.data.Plugins.EditorContent != "first draft" {
		t.Fatal("file keyboard navigation lost the draft")
	}
	keytest.TabTo(t, f.tester, "extra.py", ui.Shift)
	f.tester.Key(0, ui.KeyEnter)
	f.settle()
	if f.data.Plugins.EditorContent != "extra draft" {
		t.Fatal("second file draft lost")
	}
}

func TestCreateDialogTakesTypingWithoutClick(t *testing.T) {
	f := newFixture(t)
	f.click(locales.PythonPluginsCreate())
	f.tester.Type("Typed")
	f.settle()
	if f.view.create.name.Peek() != "Typed" {
		t.Fatalf("name = %q", f.view.create.name.Peek())
	}
}

func TestRenameDialogTakesTypingWithoutClick(t *testing.T) {
	f := newFixture(t)
	f.create("Old", "")
	f.click(locales.PythonPluginsRenamePlugin())
	f.tester.Key(ui.Cmd, ui.KeyA)
	f.tester.Type("New")
	f.settle()
	if f.view.metadata.name.Peek() != "New" {
		t.Fatalf("name = %q", f.view.metadata.name.Peek())
	}
}

func TestFileDialogTakesTypingWithoutClick(t *testing.T) {
	f := newFixture(t)
	f.create("Files", "")
	f.click(locales.PythonPluginsNewFile())
	f.tester.Type("util.py")
	f.settle()
	if f.view.fileModal.path.Peek() != "util.py" {
		t.Fatalf("path = %q", f.view.fileModal.path.Peek())
	}
	f.view.fileModal.open.Set(false)
	f.settle()
	f.click("helpers.py")
	f.click(locales.PythonPluginsRenameFile())
	f.tester.Key(ui.Cmd, ui.KeyA)
	f.tester.Type("renamed.py")
	f.settle()
	if f.view.fileModal.path.Peek() != "renamed.py" {
		t.Fatalf("path = %q", f.view.fileModal.path.Peek())
	}
}

func TestRetiredEditorCannotWriteToAnotherFileOrPlugin(t *testing.T) {
	f := newFixture(t)
	p := f.create("Source", "")
	plugins := f.data.Plugins
	first := f.view.python
	first.OnChange("source draft")
	f.click("helpers.py")
	text := plugins.EditorContent
	first.OnChange("obsolete completion")
	if plugins.EditorContent != text || f.view.python == first {
		t.Fatal("late file edit reached a sibling")
	}
	next := f.create("Other", "")
	text = plugins.EditorContent
	first.OnChange("obsolete completion")
	plugins.EditParams(p.ID, "[]", "")
	if plugins.SelectedPluginID != next.ID || plugins.EditorContent != text || plugins.ParamsDirty() {
		t.Fatal("late edits crossed plugins")
	}
	f.view.selectPlugin(p.ID)
	f.settle()
	f.click("main.py")
	if plugins.EditorContent != "source draft" || !plugins.EditorDirty() {
		t.Fatal("lost source draft")
	}
}
