package shortcuts

import (
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	settingservice "github.com/josexy/flowlens/internal/services/setting_service"
)

// Handler runs a command on the current page.
type Handler struct {
	CommandID string
	// When reports whether the page can take the command now. Nil means yes.
	When func() bool
	Run  func()
	// Priority picks among handlers of one command. Among equals, the last
	// declared wins, which is the innermost page.
	Priority int
}

// Dispatcher belongs to one window. Each declaration lasts only as long as
// the mounted component that owns it, including branches and modal content.
type Dispatcher struct {
	config            func() *settingservice.ShortcutConfig
	macOS             bool
	handlers          []*Handler
	modals, recorders int
	scopes            *ui.Signal[struct{}]
	key               func(ui.KeyEvent) bool
}

// NewDispatcher reads the effective saved bindings inside a tracked scope.
func NewDispatcher(config func() *settingservice.ShortcutConfig) *Dispatcher {
	// Only the graph's own mount and disposal paths mutate this dependency.
	return &Dispatcher{config: config, macOS: IsMacOS(), scopes: ui.NewSignal(struct{}{}).OwnedWrite()}
}

// Handle declares a command in the current component.
func (d *Dispatcher) Handle(handler Handler) {
	d.handlers = append(d.handlers, &handler)
	d.scopes.Notify()
	ui.OnCleanup(func() {
		d.handlers = slices.DeleteFunc(d.handlers, func(h *Handler) bool { return h == &handler })
		d.scopes.Notify()
	})
}

// NoteModal blocks commands while this dialog's content is mounted.
func (d *Dispatcher) NoteModal() {
	d.modals++
	d.scopes.Notify()
	ui.OnCleanup(func() { d.modals--; d.scopes.Notify() })
}

// RecordOn gives a mounted recording control the next key. The trigger key
// has already been handled. Repeats and modifiers cannot complete a recording.
func (d *Dispatcher) RecordOn(control ui.Element, done func(RecordOutcome, *Binding)) {
	d.recorders++
	d.scopes.Notify()
	ui.OnCleanup(func() { d.recorders--; d.scopes.Notify() })
	control.AutoFocus().OnKey(func(event ui.KeyEvent) bool {
		if !event.Repeat {
			if outcome, binding := Record(event.Key, event.Mods, d.macOS); outcome != RecordContinue {
				done(outcome, binding)
			}
		}
		return true
	})
}

type keyPress struct {
	modifiers ui.Modifiers
	key       ui.Key
}

// Hint follows changes to a command's effective binding, including clearing it.
func (d *Dispatcher) Hint(id string) []string {
	command, ok := CommandByID(id)
	if !ok {
		return nil
	}
	return KbdKeys(ResolveCommand(command, d.config()).Binding, d.macOS)
}

func (d *Dispatcher) bindings() map[keyPress][]string {
	groups := make(map[keyPress][]string)
	config := d.config()
	for _, command := range Catalog {
		resolved := ResolveCommand(command, config)
		if resolved.Scope == settingservice.ShortcutScopeGlobal || resolved.Binding == nil {
			continue
		}
		binding, ok := Resolve(resolved.Binding, d.macOS)
		if !ok {
			continue
		}
		key, ok := uiKey(binding.Key)
		if !ok {
			continue
		}
		press := keyPress{uiModifiers(binding), key}
		groups[press] = append(groups[press], command.ID)
	}
	return groups
}

// Install attaches routing to the window's content root once. A bubbling
// handler can decline a key, leaving native editing, activation and navigation
// intact. When no control has focus, mount only eligible window shortcuts.
func (d *Dispatcher) Install(root ui.Element) {
	c := ui.Current()
	active := c.WindowActive()
	groups := ui.NewMemoFunc(d.bindings, nil)
	d.key = func(event ui.KeyEvent) bool {
		if !active.Get() || d.recorders != 0 {
			return false
		}
		ids := groups.Get()[keyPress{event.Mods, event.Key}]
		if len(ids) == 0 {
			return false
		}
		editable := c.FocusTakesText()
		if editable && d.types(event) {
			return false
		}
		return d.run(ids, editable)
	}
	root.OnKey(d.key)
	ui.OnCleanup(func() { d.key = nil })
	ui.Dynamic(func() {
		if !active.Get() || root.FocusWithin() {
			return
		}
		d.scopes.Get()
		if d.recorders != 0 {
			return
		}
		for press, ids := range groups.Get() {
			if d.selectHandler(ids, false) != nil {
				ui.Shortcut(press.modifiers, press.key, func() {
					if active.Get() {
						d.run(ids, c.FocusTakesText())
					}
				})
			}
		}
	})
}

// EditorInput gives commands allowed in editable fields first refusal before
// the code editor consumes a binding such as Ctrl+Enter for NewlineBelow.
func (d *Dispatcher) EditorInput(event editor.InputEvent) bool {
	return event.Kind == editor.InputKeyDown && d.key != nil &&
		d.key(ui.KeyEvent{Key: event.Key, Mods: event.Mods, Repeat: event.Repeat})
}

// Printable input belongs to the focused editor, including Option on macOS.
func (d *Dispatcher) types(k ui.KeyEvent) bool {
	mods := k.Mods &^ ui.Shift
	if mods != 0 && (!d.macOS || mods != ui.Alt) {
		return false
	}
	return k.Key == ui.KeySpace || k.Key >= ui.KeyMinus && k.Key <= ui.KeyBackquote ||
		k.Key >= ui.Key0 && k.Key <= ui.Key9 || k.Key >= ui.KeyA && k.Key <= ui.KeyZ
}

func (d *Dispatcher) selectHandler(ids []string, editable bool) *Handler {
	var selected *Handler
	for _, handler := range d.handlers {
		if !slices.Contains(ids, handler.CommandID) {
			continue
		}
		cmd, known := CommandByID(handler.CommandID)
		if !known || (d.modals > 0 && !cmd.AllowInModal) || (editable && !cmd.AllowInEditable) {
			continue
		}
		if handler.When != nil && !handler.When() {
			continue
		}
		if selected == nil || handler.Priority >= selected.Priority {
			selected = handler
		}
	}
	return selected
}

func (d *Dispatcher) run(ids []string, editable bool) bool {
	if d.recorders != 0 {
		return false
	}
	if handler := d.selectHandler(ids, editable); handler != nil {
		handler.Run()
		return true
	}
	return false
}

// Invoke runs a command requested outside the window, such as a registered
// system-wide shortcut. Modal and recording guards still apply.
func (d *Dispatcher) Invoke(id string) bool { return d.run([]string{id}, false) }
