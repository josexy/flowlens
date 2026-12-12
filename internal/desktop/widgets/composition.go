package widgets

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// MyGo beta.11 can drop the original selection when a composition is
// canceled. An empty mark may also precede a commit. Wait for the edit
// to land and only repair an exact deletion, leaving a later candidate
// free to replace the restored selection.
func observeComposition(el ui.Element, begin func() func()) func() {
	c := ui.Current()
	var composing bool
	var restore func()
	finish := func() {
		if !composing && restore != nil {
			fn := restore
			restore = nil
			fn()
		}
	}
	el.ObserveInput(func(ev ui.InputEvent) {
		switch ev.Kind {
		case ui.InputCompose:
			if ev.Text != "" {
				if !composing {
					restore = begin()
				}
				composing = true
				return
			}
			composing = false
			if restore != nil {
				// Native clients can deliver the end of the mark and the
				// candidate as two events in the same input transaction.
				c.Post(func() {
					if el.Valid() {
						finish()
					}
				})
			}
		case ui.InputText:
			composing, restore = false, nil
		}
	})
	return finish
}

func deletedSelection(before, after string, start, end int) bool {
	return start < end && end <= len(before) && len(after) == len(before)-(end-start) &&
		strings.HasPrefix(after, before[:start]) && strings.HasSuffix(after, before[end:])
}

func (v *CodeView) protectComposition(el ui.Element) func() {
	return observeComposition(el, func() func() {
		if v.state.ReadOnly || !v.state.Focused() {
			return nil
		}
		sel := v.state.Selection()
		if sel.Anchor == sel.Head {
			return nil
		}
		start, end := min(sel.Anchor, sel.Head), max(sel.Anchor, sel.Head)
		buffer, before := v.state.Buffer, v.Text()
		return func() {
			if v.state.Buffer == buffer && !v.state.ReadOnly && deletedSelection(before, v.Text(), start, end) {
				v.state.Run(editor.Undo)
			}
		}
	})
}

// ProtectInputSelection preserves the selected runes in a request URL.
func ProtectInputSelection(input *ui.TextInputElement, value *ui.Signal[string]) {
	protectTextSelection(input.Element, value, input.TextSelection, func(a, b int) { input.SetTextSelection(a, b) })
}

func protectTextSelection(el ui.Element, value *ui.Signal[string], selection func() (int, int), selectRange func(int, int)) {
	var a, b int
	observeComposition(el, func() func() {
		start, end := selection()
		if start == end {
			return nil
		}
		before := value.Peek()
		return func() {
			runes := []rune(before)
			if end <= len(runes) && deletedSelection(before, value.Peek(), len(string(runes[:start])), len(string(runes[:end]))) {
				a, b = start, end
				value.Set(before)
			}
		}
	})
	// The control must accept the restored text before it can select it.
	ui.Watch(value.Get, func(_, _ string) {
		if a != b {
			selectRange(a, b)
			a, b = 0, 0
		}
	})
}
