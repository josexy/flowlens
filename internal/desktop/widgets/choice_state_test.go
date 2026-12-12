package widgets

import (
	"fmt"
	"testing"
	"time"

	"github.com/josexy/flowlens/internal/desktop/internal/rendertest"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/internal/menutest"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

func TestSelectSubmissionSurvivesFramesAndLocaleChanges(t *testing.T) {
	open := ui.NewSignal(false)
	value, builds := ui.NewSignal("a"), 0
	tester := rendertest.New(t, func() {
		theme := nui.App(nui.DefaultApp())
		c := ui.Current()
		options := func() []nui.Option[string] {
			locale := c.Locale()
			builds++
			return []nui.Option[string]{{Value: "a", Label: "Alpha " + locale}, {Value: "b", Label: "Beta " + locale}}
		}
		nui.Select(theme, value, options, nui.SelectOptions{Label: "Choice", Open: open}).Style(s.Width(220))
	}, 400, 300)
	tester.SetLocale("en")
	before := builds
	if err := tester.Click("Choice"); err != nil {
		t.Fatal(err)
	}
	for range 6 {
		tester.Frame()
	}
	if builds != before || !open.Peek() {
		t.Fatal("opening or idle frames resubmitted options")
	}
	tester.SetLocale("zh-Hans")
	tester.Advance(time.Second)
	if builds != before+1 || !open.Peek() || value.Peek() != "a" {
		t.Fatal("locale update lost popup/selection or resubmitted repeatedly")
	}
	if err := tester.Click("Beta zh-Hans"); err != nil {
		t.Fatal(err)
	}
	if value.Peek() != "b" {
		t.Fatal("refreshed options did not update the bound value")
	}
}

func TestContextMenuSubmissionTracksActionsAndTargetChanges(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprint(dark), func(t *testing.T) {
			open := ui.NewSignal(false)
			target, chosen, builds, checked := ui.NewSignal(1), 0, 0, ui.NewSignal(false)
			tester := rendertest.New(t, func() {
				theme := nui.App(nui.DefaultApp())
				anchor := ui.ButtonBase().Label("Actions").Style(s.Width(140), s.Height(36))
				ContextMenu(theme, anchor, open, func() []nui.MenuItem {
					builds++
					current := target.Get()
					return []nui.MenuItem{
						{ID: "check", Label: "Check", Checked: nui.Set(checked.Get()), Close: nui.Set(false), OnCheckedChange: func(on bool) { checked.Set(on) }},
						{ID: "apply", Label: "Apply", OnSelect: func() { chosen = current }},
					}
				}, nil)
			}, 400, 300)
			tester.SetDark(dark)
			settle := func() { tester.Advance(time.Second) }
			if builds != 0 {
				t.Fatal("closed context menu built its items")
			}
			if err := menutest.Open(tester, settle, "Actions"); err != nil {
				t.Fatal(err)
			}
			before := builds
			for range 6 {
				tester.Frame()
			}
			if builds != before {
				t.Fatal("idle open menu resubmitted items")
			}
			if err := menutest.Choose(tester, settle, "Check"); err != nil {
				t.Fatal(err)
			}
			if item, ok := menutest.Item(tester, "Check"); !ok || !item.Checked || !checked.Peek() || !open.Peek() {
				t.Fatal("keep-open checkbox did not refresh")
			}
			target.Set(2) // Same item labels, different callback target.
			settle()
			if err := menutest.Choose(tester, settle, "Apply"); err != nil {
				t.Fatal(err)
			}
			if chosen != 2 || open.Peek() {
				t.Fatal("action retained an obsolete target or failed to close")
			}
		})
	}
}

func TestDropdownFirstArrowUpOpensAtLastItem(t *testing.T) {
	open := ui.NewSignal(false)
	chosen, builds := "", 0
	tester := rendertest.New(t, func() {
		theme := nui.App(nui.DefaultApp())
		anchor := nui.Button(theme, "Actions", nui.ButtonOptions{})
		DropdownMenu(theme, anchor, open, func() []nui.MenuItem {
			builds++
			return []nui.MenuItem{
				{ID: "first", Label: "First", OnSelect: func() { chosen = "first" }},
				{ID: "last", Label: "Last", OnSelect: func() { chosen = "last" }},
			}
		}, nil)
	}, 400, 300)
	tester.Key(0, ui.KeyTab)
	tester.Key(0, ui.KeyUp)
	tester.Advance(time.Second)
	if builds != 1 {
		t.Fatalf("opening resubmitted unchanged items %d times", builds)
	}
	tester.Key(0, ui.KeyEnter)
	tester.Advance(time.Second)
	if chosen != "last" {
		t.Fatalf("first ArrowUp chose %q", chosen)
	}
}

func TestDraftInputsFollowUndoAndSilentReplacement(t *testing.T) {
	model := ui.NewSignal("seed")
	number := ui.NewSignal(nui.Set(float64(2)))
	changes := 0
	tt := rendertest.New(t, func() {
		theme := nui.App(nui.DefaultApp())
		ui.Column().Children(func() {
			value := EditValue(model.Get, func(v string) { changes++; model.Set(v) })
			nui.Input(theme, value, nui.InputOptions{Label: "Field"}).AutoFocus()
			nui.InputNumber(theme, number, nui.InputNumberOptions{InputOptions: nui.InputOptions{Label: "Count"}, Min: nui.Set(float64(1)), Max: nui.Set(float64(50)), Step: 1})
		})
	}, 360, 260)
	model.Set("saved")
	tt.Frame()
	if changes != 0 {
		t.Fatal("initialization or external replacement counted as editing")
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("new")
	tt.Key(ui.Cmd, ui.KeyZ)
	if model.Peek() != "saved" || changes != 2 {
		t.Fatalf("undo: %q changes %d", model.Peek(), changes)
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyZ)
	if model.Peek() != "new" || changes != 3 {
		t.Fatalf("redo: %q changes %d", model.Peek(), changes)
	}
	if err := tt.Focus("Count"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("7")
	if number.Peek() != nui.Set(float64(7)) {
		t.Fatal(number.Peek())
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	if number.Peek() != nui.Set(float64(2)) {
		t.Fatal("numeric undo did not restore the value")
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(0, ui.KeyBackspace)
	if number.Peek().Set {
		t.Fatal("clearing optional number kept a value")
	}
}

func TestEmptyAndDisabledChoicesFollowReplacement(t *testing.T) {
	selected := ui.NewSignal("none")
	options := ui.NewSignalFunc([]nui.Option[string](nil), nil)
	list := ui.NewSignalFunc([]nui.ListboxItem(nil), nil)
	choice := ui.NewSignal("")
	changes := 0
	changed := func() { changes++ }
	tt := rendertest.New(t, func() {
		theme := nui.App(nui.DefaultApp())
		ui.Column().Children(func() {
			nui.Select(theme, selected, options, nui.SelectOptions{Label: "Choice", OnChange: changed})
			nui.Listbox(theme, choice, list, nui.ListboxOptions{Label: "Items", OnChange: changed})
		})
	}, 440, 480)
	options.Set([]nui.Option[string]{{Value: "none", Label: "None"}, {Value: "one", Label: "First"}})
	list.Set([]nui.ListboxItem{{ID: "blocked", Label: "Blocked", Disabled: true}, {ID: "a", Label: "A"}})
	selected.Set("one")
	tt.Frame()
	if !tt.HasText("First") || changes != 0 {
		t.Fatalf("silent initialization %v %d", tt.Texts(), changes)
	}
	_ = tt.Click("Blocked")
	if choice.Peek() != "" || changes != 0 {
		t.Fatal("disabled choice selected")
	}
	if err := tt.Click("A"); err != nil {
		t.Fatal(err)
	}
	if choice.Peek() != "a" || changes != 1 {
		t.Fatalf("selected %q changes %d", choice.Peek(), changes)
	}
	selected.Set("missing")
	options.Set([]nui.Option[string]{{Value: "none", Label: "None"}})
	choice.Set("")
	tt.Frame()
	if selected.Peek() != "missing" || choice.Peek() != "" || changes != 1 {
		t.Fatal("option replacement submitted a choice")
	}
}

func TestContextMenuAnchorRemovalAndKeyboard(t *testing.T) {
	open, visible := ui.NewSignal(false), ui.NewSignal(true)
	tt := rendertest.New(t, func() {
		theme := nui.App(nui.DefaultApp())
		ui.Show(visible, func() {
			anchor := ui.Button("Anchor").AutoFocus()
			ContextMenu(theme, anchor, open, func() []nui.MenuItem {
				return []nui.MenuItem{{ID: "locked", Label: "Locked", Disabled: true, OnSelect: func() { t.Fatal("disabled action ran") }}}
			}, nil)
		})
	}, 480, 320)
	tt.Key(ui.Shift, ui.KeyF10)
	tt.Advance(time.Second)
	if _, ok := menutest.Item(tt, "Locked"); !ok {
		t.Fatal("Shift+F10 failed to open menu")
	}
	visible.Set(false)
	tt.Advance(time.Second)
	if open.Peek() || menutest.Shown(tt) {
		t.Fatal("retired anchor retained its menu")
	}
}
