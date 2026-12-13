package widgets

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

// ActionTable is for SSE and console rows. Arrow keys move the cursor.
// Enter or a completed click opens the current row, even a second time.
func ActionTable[T any, I ui.ListValue[T]](theme nui.Theme, items I, key func(T) string, columns []nui.TableColumn[T], options func() nui.TableOptions, activate func(string)) *ui.TableElement[T, string] {
	selected := ui.NewSet[string]()
	active := ui.NewSignal("")
	var pressing bool
	table := Table(theme, items, key, columns, func() nui.TableOptions {
		o := options()
		o.Selected, o.Active = selected, active
		o.OnActivate = func(id string) {
			if !pressing {
				activate(id)
			}
		}
		return o
	})
	rows := table.Rows
	// SelectionColor rebuilds the row styles from MyGo's defaults, so set hover last.
	rows.SelectionColor(s.Transparent).RowStyle(s.Hover(s.Background(s.Palette.SurfaceHover)))
	rows.ObserveInput(func(ev ui.InputEvent) {
		switch ev.Kind {
		case ui.InputKeyDown:
			pressing = false
		case ui.InputPointerDown:
			pressing = ev.Button == 0
			if pressing {
				selected.Clear()
			}
		case ui.InputPointerUp:
			clicked := pressing && ev.Button == 0 && !ev.Canceled
			pressing = false
			id := active.Peek()
			chosen := selected.PeekHas(id)
			selected.Clear()
			if clicked && chosen {
				activate(id)
			}
		}
	})
	return table
}
