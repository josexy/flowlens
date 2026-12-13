package plugins

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/internal/rendertest"
	"github.com/josexy/flowlens/internal/desktop/store"
	"github.com/josexy/flowlens/internal/desktop/theme"
	pythonpluginservice "github.com/josexy/flowlens/internal/services/python_plugin_service"
	"github.com/josexy/flowlens/locales"
)

func setRenderTheme(t *testing.T, data *store.Store, dark bool) {
	t.Helper()
	mode := theme.ModeLight
	if dark {
		mode = theme.ModeDark
	}
	if err := data.Settings.SetThemeMode(mode); err != nil {
		t.Fatal(err)
	}
}

func TestRenderPluginDrag(t *testing.T) {
	if !rendertest.Enabled() {
		return
	}
	f := newFixture(t)
	f.create("Header signer", "Signs requests")
	f.create("Response formatter", "Formats responses")
	f.create("Request logger", "")
	f.click(locales.PythonPluginsAddRule())
	f.click(locales.PythonPluginsAddRule())
	rendertest.ShootThemes(t, f.tester, "plugins", func(dark bool) {
		setRenderTheme(t, f.data, dark)
		f.settle()
	})
	rendertest.ShootThemes(t, f.tester, "plugins-drag", func(dark bool) {
		f.tester.CancelPress()
		setRenderTheme(t, f.data, dark)
		f.settle()
		x, y := f.center("Header signer")
		f.tester.Press(ui.Point{X: x, Y: y}, 0)
		f.tester.MoveTo(ui.Point{X: x + 32, Y: y + pluginRowHeight*1.3})
		f.tester.Frame()
	})
	f.tester.Key(0, ui.KeyEscape)
	f.tester.CancelPress()
}

func TestRenderPluginSwitchKeepsEditorVisible(t *testing.T) {
	f := newFixture(t)
	first := f.create("First", "")
	second := f.create("Second", "")
	code := f.view.python
	for _, dark := range []bool{false, true} {
		setRenderTheme(t, f.data, dark)
		f.settle()
		f.tester.Advance(time.Second)
		// Both plugins start with the same template. The text should not
		// blink, but each main.py must still have an independent buffer.
		old := code.State().Buffer
		var bounds ui.Rect
		for _, node := range f.tester.AccessAll() {
			if node.Role == ui.RoleTextField && node.Value == code.Text() {
				bounds = node.Bounds
			}
		}
		if bounds.W == 0 {
			t.Fatal("no editor")
		}
		before := f.tester.Image()
		pane := ui.Rect{X: 320, W: float32(before.Bounds().Dx()) - 320, H: float32(before.Bounds().Dy())}
		target := first
		if dark {
			target = second
		}
		if err := f.tester.Click(target.Name); err != nil {
			t.Fatal(err)
		}
		for range 3 {
			f.tester.Advance(50 * time.Millisecond)
			if f.view.python != code || !f.has("main.py") || f.has(locales.PythonPluginsNoFileSelected()) {
				t.Fatal("the editor or files disappeared before the window delivered the reads")
			}
			rendertest.RequireSamePixels(t, before, f.tester.Image(), pane, "pending plugin")
		}
		f.settle()
		if f.data.Plugins.SelectedPluginID != target.ID || f.view.python != code || code.State().Buffer == old {
			t.Fatal("expected the same editor with the other plugin's document")
		}
		rendertest.RequireSamePixels(t, before, f.tester.Image(), bounds, "switched editor")
		rendertest.Shoot(t, f.tester, "plugin-switch-"+f.data.Settings.Theme().Mode)
	}
}

func TestPluginSwitchKeepsRequestedValueUntilSaveCompletes(t *testing.T) {
	for _, fail := range []bool{false, true} {
		f := newFixture(t)
		plugin := f.create("Toggle", "")
		release := make(chan struct{})
		finish := sync.OnceFunc(func() { close(release) })
		t.Cleanup(finish)
		f.backend.enable = func(id string, enabled bool) (*store.Plugin, error) {
			<-release
			if fail {
				return nil, errors.New("write failed")
			}
			return f.backend.PythonPluginService.SetPluginEnabled(id, enabled)
		}
		label := locales.CommonEnabled() + " Toggle"
		if err := f.tester.Click(label); err != nil {
			t.Fatal(err)
		}
		for range 3 {
			f.tester.Frame()
			f.tester.Advance(100 * time.Millisecond)
			info, ok := f.tester.AccessByRole(ui.RoleSwitch, label)
			if !ok || !info.Checked || !info.Disabled || plugin.Enabled {
				t.Fatalf("pending switch reverted or modified the saved snapshot: %+v", info)
			}
		}
		finish()
		f.settle()
		info, _ := f.tester.AccessByRole(ui.RoleSwitch, label)
		if info.Disabled || info.Checked == fail {
			t.Fatalf("switch did not settle to the persisted value: %+v", info)
		}
		if fail && !f.has(locales.PythonPluginsEnableFailed("write failed")) {
			t.Fatal("save error was hidden")
		}
	}
}

func TestFileDialogKeepsFieldsAndCancelStable(t *testing.T) {
	f := newFixture(t)
	f.create("Files", "")
	f.view.fileModal.show(false, "helper.py")
	f.tester.Frame()
	f.tester.SetFocused(false)
	f.tester.Advance(time.Second)
	before := f.tester.Image()
	field, ok := f.tester.AccessByRole(ui.RoleTextField, locales.PythonPluginsFilePath())
	if !ok {
		t.Fatal("missing file path input")
	}
	cancel, ok := f.tester.AccessByRole(ui.RoleButton, locales.CommonCancel())
	if !ok {
		t.Fatal("missing cancel button")
	}
	f.view.fileModal.busy.Set(true)
	for range 3 {
		f.tester.Frame()
		f.tester.Advance(100 * time.Millisecond)
		for _, prior := range []ui.AccessInfo{field, cancel} {
			info, ok := f.tester.AccessByRole(prior.Role, prior.Name)
			if !ok || !info.Disabled || info.Bounds != prior.Bounds {
				t.Errorf("file dialog moved %s or lost its write guard", prior.Name)
			}
			rendertest.RequireSamePixels(t, before, f.tester.Image(), prior.Bounds, prior.Name)
		}
	}
}

func TestRuleToggleKeepsEditorFieldsStable(t *testing.T) {
	for _, dark := range []bool{false, true} {
		f := newFixture(t)
		plugin := f.create("Rules", "")
		setRenderTheme(t, f.data, dark)
		f.data.Plugins.CreateRule(plugin.ID, func(*store.PluginRule, error) {})
		f.settle()
		f.tester.Advance(time.Second)
		before := f.tester.Image()
		bounds := make(map[string]ui.Rect)
		for _, label := range []string{"Method 1", "URL pattern 1"} {
			info, ok := f.tester.AccessByRole(ui.RoleTextField, label)
			if !ok {
				t.Fatal("missing rule input", label)
			}
			bounds[label] = info.Bounds
		}
		release := make(chan struct{})
		finish := sync.OnceFunc(func() { close(release) })
		t.Cleanup(finish)
		f.backend.updateRule = func(id, ruleID string, input pythonpluginservice.UpdateRuleInput) (*store.PluginRule, error) {
			<-release
			return f.backend.PythonPluginService.UpdateRule(id, ruleID, input)
		}
		if err := f.tester.Click(locales.CommonEnabled() + " rule 1"); err != nil {
			t.Fatal(err)
		}
		for range 3 {
			f.tester.Frame()
			f.tester.Advance(100 * time.Millisecond)
			for label, rect := range bounds {
				info, ok := f.tester.AccessByRole(ui.RoleTextField, label)
				if !ok || !info.Disabled || info.Bounds != rect {
					t.Errorf("rule input moved or lost its write guard: %+v", info)
				}
				rendertest.RequireSamePixels(t, before, f.tester.Image(), rect, label)
			}
		}
		finish()
		f.settle()
		if f.data.Plugins.SelectedPlugin().Rules[0].Enabled {
			t.Fatal("rule was not disabled")
		}
	}
}
