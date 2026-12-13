package widgets

import "github.com/egoist/mygo/ui"

// EditValue lends a control a stable signal for a field of a larger draft.
// read follows the draft's owner. Both a native edit and undo/redo update the
// owner, while initial values and model replacements are silent. Actions
// such as Send, Save and toggling the proxy belong in explicit handlers.
func EditValue[T comparable](read func() T, commit func(T)) *ui.Signal[T] {
	current := ui.NewMemo(read)
	last := current.Peek()
	value := ui.NewSignal(last)
	ui.Watch(current.Get, func(next, _ T) {
		last = next
		value.Set(next)
	})
	ui.Watch(value.Get, func(next, _ T) {
		if next != last {
			last = next
			commit(next)
		}
	})
	return value
}
