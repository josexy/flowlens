package widgets

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	apptheme "github.com/josexy/flowlens/internal/desktop/theme"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

// EditableGrid measurements keep rows compact while leaving room for controls.
const (
	EditableGridRowHeight     float32 = 32
	EditableGridSideColumn    float32 = 34
	EditableGridKeyMinWidth   float32 = 140
	EditableGridValueMinWidth float32 = 160
	editableGridCellPadding   float32 = 4
)

// EditableGridOptions describes the rows of an EditableGrid. The grid reads
// and writes rows through the pointers these functions return, so it works
// for any row type.
type EditableGridOptions struct {
	// Label names the grid for assistive technology.
	Label string
	// Rows is how many rows there are.
	Rows int
	// RowKey identifies row i across changes; nil uses its key field pointer.
	// Callers replacing or removing rows must change that pointer or RowKey.
	RowKey func(i int) any
	// Enabled, Key, and Value return row i's fields. Value returning nil
	// leaves the value cell to ValueCell.
	Enabled    func(i int) *bool
	Key, Value func(i int) *string
	// KeyLabel and ValueLabel name row i's cells; EnabledLabel its box.
	KeyLabel, ValueLabel, EnabledLabel func(i int) string
	// KeyPlaceholder and ValuePlaceholder show, muted, in empty cells.
	KeyPlaceholder, ValuePlaceholder string
	// Resizable lets the user drag the key column's edge.
	Resizable bool
	// KeyTrailing builds marks after a key while it is not being edited,
	// such as an invalid-name icon.
	KeyTrailing func(i int)
	// ValueCell builds row i's value cell itself when Value returns nil,
	// such as a form-data file chip.
	ValueCell func(i int)
	// Actions builds the last column of row i, such as a remove button.
	Actions func(i int)
	// Row, when set, receives each row's element, for row-wide input such
	// as dropped files.
	Row func(i int, row ui.Element)
	// Changed publishes an edit, including undo and Escape restoration.
	Changed func(i int)
}

type editableItem struct {
	id         any
	index      int
	enabled    *bool
	key, value *string
}

// EditableGrid keeps drafts with their document. Only structural changes
// submit new row identities to the native virtual list.
func EditableGrid(theme nui.Theme, options func() EditableGridOptions) ui.Element {
	area := gridArea()
	scroll := ui.NewScrollState()
	keyWidth := ui.NewSignal(float32(0))
	model := ui.NewMemoFunc(options, nil)
	rows := ui.NewMemoFunc(func() []editableItem {
		o := model.Get()
		rows := make([]editableItem, o.Rows)
		for i := range rows {
			key := o.Key(i)
			var id any = key
			if o.RowKey != nil {
				id = o.RowKey(i)
			}
			rows[i] = editableItem{id, i, o.Enabled(i), key, o.Value(i)}
		}
		return rows
	}, slices.Equal)
	area.Children(func() {
		list := ui.List(rows, func(r editableItem) any { return r.id }, func(r editableItem, _ ui.ListRow) {
			// A removed row's bindings may run once before the virtual list
			// lays out its replacement. Never index that replacement.
			current := func() bool {
				items := rows.Get()
				return r.index < len(items) && items[r.index] == r
			}
			read := model.Get
			changed := func() {
				if fn := model.Peek().Changed; fn != nil {
					fn(r.index)
				}
			}
			editableGridRow(theme, area, scroll, keyWidth, r, read, current, changed)
		})
		list.Style(s.Width(s.Fill), s.Height(s.Fill)).Label(func() string { return model.Get().Label }).TrackScroll(scroll)
	})
	return area
}

func clampEditableGridKey(key, width float32) float32 {
	limit := max(EditableGridKeyMinWidth, width-2-2*EditableGridSideColumn-EditableGridValueMinWidth)
	return min(max(key, EditableGridKeyMinWidth), limit)
}

func editableGridRow(theme nui.Theme, area ui.Element, scroll *ui.ScrollState, keyWidth *ui.Signal[float32], r editableItem, read func() EditableGridOptions, current func() bool, changed func()) {
	i := r.index
	o := ui.Untrack(read)
	row := gridRowBox(theme, i, EditableGridRowHeight)
	if o.Row != nil {
		o.Row(i, row)
	}
	enabled := EditValue(func() bool { read(); return *r.enabled }, func(v bool) {
		if current() {
			*r.enabled = v
			changed()
		}
	})
	cellText := func(target *string) *ui.Signal[string] {
		return EditValue(func() string { read(); return *target }, func(v string) {
			if current() {
				*target = v
				changed()
			}
		})
	}
	border := s.Of(s.BorderWidth(0, 1, 0, 0), s.BorderColor(func() s.Color { return theme.Get().Border }))
	side := s.Of(s.Width(EditableGridSideColumn), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center))
	row.Children(func() {
		ui.Row().Style(side, border).Children(func() {
			box := nui.Checkbox(theme, enabled, nui.CheckboxOptions{})
			if o.EnabledLabel != nil {
				box.Label(func() string {
					if !current() {
						return ""
					}
					return read().EnabledLabel(i)
				})
			}
		})
		key := ui.ButtonBase().FocusRing(true).Style(s.Justify(s.Start), s.MinWidth(0), s.Gap(6), s.Padding(editableGridCellPadding), s.Cursor(s.CursorText), border)
		width := area.Size()
		key.Style(s.Dynamic(func() s.Attr {
			if w := keyWidth.Get(); w > 0 {
				return s.Of(s.Width(clampEditableGridKey(w, width.Get().Width)), s.NoShrink(true))
			}
			return s.Of(s.Grow(1), s.Basis(0))
		}))
		if o.KeyLabel != nil {
			key.Label(func() string {
				if !current() {
					return ""
				}
				return read().KeyLabel(i)
			})
		}
		name := cellText(r.key)
		open := gridEditor(theme, key, area, scroll, gridCellEditorOptions{text: name, padX: editableGridCellPadding, extraW: 1})
		key.Children(func() {
			ui.Show(func() bool { return !open.Get() }, func() {
				editableGridText(theme, name, func() string { return read().KeyPlaceholder })
				if o.KeyTrailing != nil {
					ui.Dynamic(func() {
						name.Get()
						enabled.Get()
						if current() {
							if fn := read().KeyTrailing; fn != nil {
								fn(i)
							}
						}
					})
				}
			})
			if o.Resizable {
				gridResizer("resize-key-column", key, func(w float32) { keyWidth.Set(clampEditableGridKey(w, area.Bounds().W)) })
			}
		})
		var value ui.Element
		if r.value != nil {
			value = ui.ButtonBase().FocusRing(true).Style(s.Justify(s.Start), s.Cursor(s.CursorText))
			if o.ValueLabel != nil {
				value.Label(func() string {
					if !current() {
						return ""
					}
					return read().ValueLabel(i)
				})
			}
			text := cellText(r.value)
			editing := gridEditor(theme, value, area, scroll, gridCellEditorOptions{text: text, padX: editableGridCellPadding, extraW: 1})
			value.Children(func() {
				ui.Show(func() bool { return !editing.Get() }, func() { editableGridText(theme, text, func() string { return read().ValuePlaceholder }) })
			})
		} else {
			value = ui.Row()
			if o.ValueCell != nil {
				value.Children(func() { o.ValueCell(i) })
			}
		}
		value.Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Align(s.Center), s.Padding(editableGridCellPadding), border)
		ui.Row().Style(side).Children(func() {
			if o.Actions != nil {
				o.Actions(i)
			}
		})
	})
}

func editableGridText(theme nui.Theme, text *ui.Signal[string], placeholder func() string) {
	ui.Text(func() string {
		if v := text.Get(); v != "" {
			return v
		}
		return placeholder()
	}).Style(s.SingleLine(true), s.Grow(1), s.Basis(0), s.MinWidth(0), apptheme.FontSize(14), s.LineHeight(1.45), s.TextColor(func() s.Color {
		if text.Get() == "" {
			return theme.Get().Muted
		}
		return theme.Get().Text
	}))
}
