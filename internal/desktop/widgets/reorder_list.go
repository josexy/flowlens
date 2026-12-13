package widgets

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// ReorderRows describes one immutable order. Keys include drafts at the
// end, while only the first Movable rows can be reordered.
type ReorderRows struct {
	Keys     []string
	Revision string
	Movable  int
}

// ReorderList keeps native previews, insertion feedback and edge scrolling.
// A drop is valid only while the same order and revision remain eligible.
func ReorderList(read func() ReorderRows, row func(string, ui.ListRow), reorder func([]string), attrs ...s.Attr) {
	data := ui.NewMemoFunc(read, func(a, b ReorderRows) bool {
		return a.Revision == b.Revision && a.Movable == b.Movable && slices.Equal(a.Keys, b.Keys)
	})
	scroll := ui.NewScrollState()
	ui.DynamicOn(func() bool { return data.Get().Movable > 0 }, func(enabled bool) {
		list := ui.List(func() []string { return data.Get().Keys }, func(id string) string { return id }, row).KeepOffset(true).Style(attrs...)
		list.TrackScroll(scroll)
		if !enabled {
			return
		}
		armed := false
		ui.WatchFunc(data.Get, func(_, _ ReorderRows) { armed = false }, nil)
		list.ObserveInput(func(ev ui.InputEvent) {
			if ev.Kind == ui.InputPointerDown {
				armed = ev.Button == 0
			}
			if ev.Kind == ui.InputPointerUp && ev.Canceled || ev.Kind == ui.InputKeyDown && ev.Key == ui.KeyEscape {
				armed = false
			}
		})
		list.Reorder(func(rows []int, to int) {
			current := data.Peek()
			if !armed || len(rows) != 1 || rows[0] < 0 || rows[0] >= current.Movable {
				return
			}
			armed = false
			ids := current.Keys[:current.Movable]
			next := ui.MoveItems(ids, rows, min(max(to, 0), len(ids)))
			if !slices.Equal(next, ids) {
				reorder(next)
			}
		})
	})
}
