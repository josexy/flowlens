package shortcuts

import (
	"strings"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/internal/rendertest"
	settingservice "github.com/josexy/flowlens/internal/services/setting_service"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

func TestDefaultBindings(t *testing.T) {
	for _, test := range []struct{ id, want string }{
		{AppSave, "ctrl+s"}, {AppOpenSettings, "ctrl+,"}, {WorkbenchCapture, "ctrl+1"}, {WorkbenchMemStats, "ctrl+6"},
		{WorkbenchBreakpoints, "ctrl+7"}, {WorkbenchPythonPlugins, "ctrl+5"}, {WorkbenchRewriteRules, "ctrl+4"},
		{WorkspaceNewHTTPRequest, "ctrl+n"}, {WorkspaceNewWebSocket, "ctrl+shift+n"}, {WorkspaceCloseTab, "ctrl+w"},
		{WorkspaceNextTab, "ctrl+tab"}, {WorkspacePreviousTab, "ctrl+shift+tab"}, {RequestEditorSend, "ctrl+enter"}, {CaptureFocusFilter, "ctrl+f"},
	} {
		command, ok := CommandByID(test.id)
		if !ok {
			t.Fatalf("no command %q", test.id)
		}
		if got := strings.Join(KbdKeys(command.DefaultBinding, false), "+"); got != test.want {
			t.Errorf("%s: got %q, want %q", test.id, got, test.want)
		}
	}
	if len(Catalog) != 22 {
		t.Fatalf("catalog has %d commands", len(Catalog))
	}
	for _, id := range []string{CaptureToggleRecording, WorkspaceNewGRPC} {
		command, ok := CommandByID(id)
		if !ok || command.DefaultBinding != nil || command.GlobalCapable || command.DefaultScope != settingservice.ShortcutScopeApplication {
			t.Fatalf("%s must be independently configurable and unbound: %+v", id, command)
		}
	}
}

func TestPrimaryFollowsThePlatform(t *testing.T) {
	binding := bind("s", modifierPrimary)
	mac, _ := Resolve(binding, true)
	other, _ := Resolve(binding, false)
	if !mac.Super || mac.Control || !other.Control || other.Super {
		t.Fatalf("mac %+v, other %+v", mac, other)
	}
	if got := KbdKeys(bind(" ", modifierPrimary, modifierShift), true); len(got) != 3 || got[0] != "shift" || got[1] != "meta" || got[2] != "space" {
		t.Fatalf("kbd %v", got)
	}
}

func TestNormalization(t *testing.T) {
	normalized := NormalizeBinding(&Binding{Key: "S", Modifiers: []settingservice.ShortcutModifier{modifierShift, modifierPrimary, modifierShift}})
	if normalized.Key != "s" || len(normalized.Modifiers) != 2 || normalized.Modifiers[0] != modifierPrimary {
		t.Fatalf("got %+v", normalized)
	}
	if NormalizeBinding(&Binding{Key: "  "}) != nil || NormalizeBinding(nil) != nil {
		t.Fatal("empty bindings")
	}
	if NormalizeKey("Esc") != "Escape" || NormalizeKey(" ") != " " || NormalizeKey("Spacebar") != " " {
		t.Fatal("aliases")
	}
}

func TestConflictsComparePressedKeys(t *testing.T) {
	if !BindingsConflict(bind("s", modifierPrimary), bind("S", modifierControl), false) {
		t.Fatal("Primary and Control are the same key on this platform")
	}
	if BindingsConflict(bind("s", modifierPrimary), bind("s", modifierControl), true) {
		t.Fatal("Command and Control differ on macOS")
	}
	if BindingsConflict(nil, nil, false) {
		t.Fatal("no binding never conflicts")
	}
}

func TestResolveCommandApplyOverrides(t *testing.T) {
	save, _ := CommandByID(AppSave)
	cleared := ResolveCommand(save, &settingservice.ShortcutConfig{Overrides: map[string]settingservice.ShortcutOverride{AppSave: {Scope: settingservice.ShortcutScopeApplication}}})
	if cleared.Binding != nil {
		t.Fatal("cleared binding should disable the command")
	}
	globalAttempt := ResolveCommand(save, &settingservice.ShortcutConfig{Overrides: map[string]settingservice.ShortcutOverride{AppSave: {Binding: bind("k", modifierPrimary), Scope: settingservice.ShortcutScopeGlobal}}})
	if globalAttempt.Scope != settingservice.ShortcutScopeApplication {
		t.Fatal("only global-capable commands can be global")
	}
	toggle, _ := CommandByID(CaptureToggleProxy)
	global := ResolveCommand(toggle, &settingservice.ShortcutConfig{Overrides: map[string]settingservice.ShortcutOverride{CaptureToggleProxy: {Binding: bind("k", modifierPrimary), Scope: settingservice.ShortcutScopeGlobal}}})
	if global.Scope != settingservice.ShortcutScopeGlobal {
		t.Fatal("global override")
	}
	if got := ResolveCommand(save, nil); got.Binding != save.DefaultBinding {
		t.Fatal("default")
	}
}

func TestEveryDefaultKeyMapsToAUIKey(t *testing.T) {
	for _, command := range Catalog {
		if command.DefaultBinding == nil {
			continue
		}
		if _, ok := uiKey(NormalizeKey(command.DefaultBinding.Key)); !ok {
			t.Errorf("%s: no key for %q", command.ID, command.DefaultBinding.Key)
		}
	}
	if key, ok := uiKey("!"); !ok || key != ui.Key1 {
		t.Fatal("shifted punctuation")
	}
}

type page struct {
	config     *settingservice.ShortcutConfig
	dispatcher *Dispatcher
	modalOpen  bool
	when       bool
	field      string
	saved      int
	created    int
	sent       int
	focusField bool
}

func newPage() *page {
	p := &page{when: true}
	p.dispatcher = NewDispatcher(func() *settingservice.ShortcutConfig { return p.config })
	return p
}

func (p *page) view() {
	theme := nui.App(nui.DefaultApp())
	p.dispatcher.Handle(Handler{CommandID: AppSave, When: func() bool { return p.when }, Run: func() { p.saved++ }})
	p.dispatcher.Handle(Handler{CommandID: WorkspaceNewHTTPRequest, Run: func() { p.created++ }})
	p.dispatcher.Handle(Handler{CommandID: RequestEditorSend, Run: func() { p.sent++ }})
	root := ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		input := ui.TextInput(ui.NewSignal(p.field)).Label("field")
		if p.focusField {
			input.AutoFocus()
		}
		nui.Modal(theme, ui.NewSignal(p.modalOpen), nui.ModalOptions{Title: "Dialog"}, func(nui.Theme) { p.dispatcher.NoteModal() })
	})
	p.dispatcher.Install(root)
}

func TestShortcutRunsTheCurrentHandler(t *testing.T) {
	p := newPage()
	tester := rendertest.New(t, p.view, 400, 300)
	tester.Key(ui.Cmd, ui.KeyS)
	tester.Frame()
	if p.saved != 1 {
		t.Fatalf("saved %d", p.saved)
	}
}

func TestWhenGuardBlocksTheCommand(t *testing.T) {
	p := newPage()
	p.when = false
	tester := rendertest.New(t, p.view, 400, 300)
	tester.Key(ui.Cmd, ui.KeyS)
	tester.Frame()
	if p.saved != 0 {
		t.Fatalf("saved %d", p.saved)
	}
}

func TestModalBlocksCommands(t *testing.T) {
	p := newPage()
	p.modalOpen = true
	tester := rendertest.New(t, p.view, 400, 300)
	tester.Frame()
	tester.Key(ui.Cmd, ui.KeyS)
	tester.Frame()
	if p.saved != 0 {
		t.Fatalf("saved %d", p.saved)
	}
	if p.dispatcher.Invoke(AppSave) {
		t.Fatal("modal should block an invoked command")
	}
}

func TestEditableFocusBlocksCommandsThatDoNotAllowIt(t *testing.T) {
	p := newPage()
	p.focusField = true
	tester := rendertest.New(t, p.view, 400, 300)
	tester.Frame()
	tester.Frame()
	tester.Key(ui.Cmd, ui.KeyN)
	tester.Frame()
	if p.created != 0 {
		t.Fatalf("created %d", p.created)
	}
}

func TestEditableFocusAllowsCommandsThatPermitIt(t *testing.T) {
	p := newPage()
	p.focusField = true
	tester := rendertest.New(t, p.view, 400, 300)
	tester.Frame()
	tester.Frame()
	tester.Key(ui.Cmd, ui.KeyEnter)
	tester.Frame()
	if p.sent != 1 {
		t.Fatalf("sent %d", p.sent)
	}
	tester.Key(ui.Cmd, ui.KeyS)
	tester.Frame()
	if p.saved != 1 {
		t.Fatalf("saved %d", p.saved)
	}
}

func TestClearedBindingDoesNothing(t *testing.T) {
	p := newPage()
	p.config = &settingservice.ShortcutConfig{Overrides: map[string]settingservice.ShortcutOverride{AppSave: {Scope: settingservice.ShortcutScopeApplication}}}
	tester := rendertest.New(t, p.view, 400, 300)
	tester.Key(ui.Cmd, ui.KeyS)
	tester.Frame()
	if p.saved != 0 {
		t.Fatalf("saved %d", p.saved)
	}
}

func TestReboundCommandUsesTheNewKey(t *testing.T) {
	p := newPage()
	p.config = &settingservice.ShortcutConfig{Overrides: map[string]settingservice.ShortcutOverride{AppSave: {Binding: bind("k", modifierPrimary), Scope: settingservice.ShortcutScopeApplication}}}
	tester := rendertest.New(t, p.view, 400, 300)
	tester.Key(ui.Cmd, ui.KeyS)
	tester.Frame()
	tester.Key(ui.Cmd, ui.KeyK)
	tester.Frame()
	if p.saved != 1 {
		t.Fatalf("saved %d", p.saved)
	}
}

func TestGlobalScopeIsNotBoundToTheWindow(t *testing.T) {
	p := newPage()
	toggled := 0
	p.config = &settingservice.ShortcutConfig{Overrides: map[string]settingservice.ShortcutOverride{CaptureToggleProxy: {Binding: bind("j", modifierPrimary), Scope: settingservice.ShortcutScopeGlobal}}}
	view := func() {
		p.dispatcher.Handle(Handler{CommandID: CaptureToggleProxy, Run: func() { toggled++ }})
		p.dispatcher.Install(ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill)))
	}
	tester := rendertest.New(t, view, 400, 300)
	tester.Key(ui.Cmd, ui.KeyJ)
	tester.Frame()
	if toggled != 0 {
		t.Fatalf("toggled %d", toggled)
	}
	if !p.dispatcher.Invoke(CaptureToggleProxy) || toggled != 1 {
		t.Fatalf("invoke: toggled %d", toggled)
	}
}

func TestInnermostHandlerWins(t *testing.T) {
	dispatcher := NewDispatcher(func() *settingservice.ShortcutConfig { return nil })
	var got []string
	dispatcher.Handle(Handler{CommandID: AppSave, Run: func() { got = append(got, "outer") }})
	dispatcher.Handle(Handler{CommandID: AppSave, Run: func() { got = append(got, "inner") }})
	dispatcher.Handle(Handler{CommandID: AppSave, Priority: -1, Run: func() { got = append(got, "low") }})
	dispatcher.Invoke(AppSave)
	if len(got) != 1 || got[0] != "inner" {
		t.Fatalf("got %v", got)
	}
}

func TestSavedBindingsAndScopesFollowTheMountedWindow(t *testing.T) {
	config := ui.NewSignal((*settingservice.ShortcutConfig)(nil))
	page, eligible := ui.NewSignal(0), ui.NewSignal(true)
	d := NewDispatcher(config.Get)
	var saved []int
	view := func() {
		root := ui.Column().Children(func() {
			ui.Text(func() string { return "save " + strings.Join(d.Hint(AppSave), "+") })
			ui.DynamicOn(page.Get, func(id int) {
				d.Handle(Handler{CommandID: AppSave, When: eligible.Get, Run: func() { saved = append(saved, id) }})
			})
		})
		d.Install(root)
	}
	override := func(binding *Binding) {
		config.Set(&settingservice.ShortcutConfig{Overrides: map[string]settingservice.ShortcutOverride{AppSave: {Binding: binding}}})
	}
	t.Run("open", func(t *testing.T) {
		tt := rendertest.New(t, view, 480, 240)
		for i := range 6 {
			page.Set(i)
			tt.Key(ui.Cmd, ui.KeyS)
			if len(saved) != i+1 || saved[i] != i || len(d.handlers) != 1 {
				t.Fatalf("active commands %d saved %v", len(d.handlers), saved)
			}
		}
		override(bind("k", modifierPrimary))
		tt.Key(ui.Cmd, ui.KeyS)
		tt.Key(ui.Cmd, ui.KeyK)
		if len(saved) != 7 || !tt.HasText("save "+strings.Join(KbdKeys(bind("k", modifierPrimary), IsMacOS()), "+")) {
			t.Fatalf("saved %v hints %v", saved, tt.Texts())
		}
		eligible.Set(false)
		tt.Key(ui.Cmd, ui.KeyK)
		eligible.Set(true)
		override(nil)
		tt.Key(ui.Cmd, ui.KeyK)
		if len(saved) != 7 {
			t.Fatal(saved)
		}
	})
	if d.Invoke(AppSave) || len(d.handlers) != 0 {
		t.Fatal("closed handler still registered")
	}
	t.Run("reopen", func(t *testing.T) {
		tt := rendertest.New(t, view, 480, 240)
		tt.Key(ui.Cmd, ui.KeyK)
		tt.Key(ui.Cmd, ui.KeyS)
		if len(saved) != 7 {
			t.Fatal("cleared shortcut came back")
		}
		config.Set(nil)
		tt.Key(ui.Cmd, ui.KeyS)
		if len(saved) != 8 {
			t.Fatal(saved)
		}
	})
}

func TestRecordingCapturesOnePressAndRestoresDispatch(t *testing.T) {
	d := NewDispatcher(func() *settingservice.ShortcutConfig { return nil })
	recording := ui.NewSignal(false)
	var results []RecordOutcome
	var recorded *Binding
	saves := 0
	tt := rendertest.New(t, func() {
		d.Handle(Handler{CommandID: AppSave, Run: func() { saves++ }})
		root := ui.Column().Children(func() {
			ui.Show(recording, func() {
				d.RecordOn(ui.Button("record"), func(result RecordOutcome, b *Binding) {
					results = append(results, result)
					recorded = b
					recording.Set(false)
				})
			})
		})
		d.Install(root)
	}, 480, 240)
	for _, tc := range []struct {
		key  ui.Key
		mods ui.Modifiers
		want RecordOutcome
	}{
		{ui.KeyS, ui.Cmd, RecordBinding}, {ui.KeyEscape, 0, RecordCancel}, {ui.KeyBackspace, 0, RecordClear},
	} {
		recording.Set(true)
		tt.Frame()
		if d.Invoke(AppSave) {
			t.Fatal("external action during recording")
		}
		tt.Key(tc.mods, tc.key)
		if len(results) != 1 || results[0] != tc.want || saves != 0 {
			t.Fatalf("outcomes %v saves %d", results, saves)
		}
		if tc.want == RecordBinding && !BindingsConflict(recorded, bind("s", modifierPrimary), IsMacOS()) {
			t.Fatal(recorded)
		}
		results = nil
	}
	tt.Key(ui.Cmd, ui.KeyS)
	if saves != 1 {
		t.Fatalf("dispatch resumed %d times", saves)
	}
	if outcome, _ := Record(ui.KeyUnknown, 0, IsMacOS()); outcome != RecordContinue {
		t.Fatal("unsupported key completed recording")
	}
}

func TestEditableKeepsUnclaimedNavigationAndTyping(t *testing.T) {
	config := &settingservice.ShortcutConfig{Overrides: map[string]settingservice.ShortcutOverride{
		AppSave: {Binding: bind("a")}, RequestEditorSend: {Binding: bind("Tab")},
	}}
	d := NewDispatcher(func() *settingservice.ShortcutConfig { return config })
	value := ui.NewSignal("")
	tt := rendertest.New(t, func() {
		d.Handle(Handler{CommandID: AppSave, Run: func() { t.Fatal("typed letter invoked Save") }})
		d.Handle(Handler{CommandID: RequestEditorSend, When: func() bool { return false }, Run: func() { t.Fatal("ineligible command") }})
		root := ui.Column().Children(func() {
			ui.TextInput(value).Label("first").AutoFocus()
			ui.TextInput(ui.NewSignal("")).Label("next")
		})
		d.Install(root)
	}, 400, 200)
	tt.Key(0, ui.KeyA)
	tt.Type("a")
	tt.Key(0, ui.KeyTab)
	if value.Peek() != "a" || !tt.Focused("next") {
		t.Fatalf("field %q focus %v", value.Peek(), tt.Focused("next"))
	}
}
