package widgets

import (
	"unicode/utf8"

	s "github.com/egoist/mygo/style"

	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/logic"
	apptheme "github.com/josexy/flowlens/internal/desktop/theme"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

// FieldGrid measurements preserve one-line values and a generous resize handle.
const (
	FieldGridRowHeight     float32 = 32
	FieldGridNameMinWidth  float32 = 140
	FieldGridValueMinWidth float32 = 160
	fieldGridCellPaddingX  float32 = 8
	fieldGridResizeHandle  float32 = 6
	// fieldGridLabelBytes bounds the text a cell shapes each frame. It is
	// wider than any pane; the cell editor still shows the whole value.
	fieldGridLabelBytes = 1024
)

// FieldGridOptions configures a FieldGrid.
type FieldGridOptions struct {
	// Label names the grid for assistive technology.
	Label string
	// ValueTrailing, when set, builds a control after row's value, such as
	// a cookie's attributes button. Clicking it does not open the editor.
	ValueTrailing func(row int)
	// ValueOpen, when set and returning an action for row, makes the row's
	// value open something else, such as a multipart file's detail: a
	// click runs it instead of opening the editor. The name cell still
	// opens the editor.
	ValueOpen func(row int) *FieldGridOpen
}

// FieldGridOpen is what clicking a value opens.
type FieldGridOpen struct {
	// Icon, when set, is shown muted before the value.
	Icon *ui.SVG
	// Label names the action for assistive technology.
	Label string
	Run   func()
}

type fieldItem struct {
	index int
	field KeyValue
}

// FieldGrid virtualizes ordered fields. Position distinguishes equal names
// and values. Replacing an item retires the editor owned by that exact row.
func FieldGrid(theme nui.Theme, rows func() []KeyValue, o FieldGridOptions) ui.Element {
	area := gridArea()
	share := ui.NewSignal(float32(.5))
	scroll := ui.NewScrollState()
	items := func() []fieldItem {
		fields := rows()
		items := make([]fieldItem, len(fields))
		for i, field := range fields {
			items[i] = fieldItem{i, field}
		}
		return items
	}
	area.Children(func() {
		list := ui.List(items, func(item fieldItem) int { return item.index }, func(item fieldItem, _ ui.ListRow) {
			fieldGridRow(theme, share, item, o, area, scroll)
		})
		list.Style(s.Width(s.Fill), s.Height(s.Fill)).Label(o.Label).TrackScroll(scroll)
	})
	return area
}

func gridArea() ui.Element {
	return ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0), s.Overflow(s.Clip))
}

func gridRowBox(theme nui.Theme, index int, minHeight float32) ui.Element {
	c := ui.Current()
	var top float32
	if index == 0 {
		top = 1
	}
	return ui.Row().Style(s.Width(s.Fill), s.Height(func() float32 { return max(minHeight, apptheme.TextSize(c, 14)*1.45+11) }),
		s.Align(s.Stretch), s.BorderWidth(top, 1, 1, 1), theme.Style(func(t nui.Tokens) s.Attr {
			return s.Of(s.Background(t.Background), s.BorderColor(t.Border), s.Hover(s.Background(t.Elevated)))
		}))
}

func clampFieldGridName(name, width float32) float32 {
	return min(max(name, FieldGridNameMinWidth), max(FieldGridNameMinWidth, width-FieldGridValueMinWidth))
}

func fieldGridRow(theme nui.Theme, share *ui.Signal[float32], item fieldItem, o FieldGridOptions, area ui.Element, scroll *ui.ScrollState) {
	index, field := item.index, item.field
	row := gridRowBox(theme, index, FieldGridRowHeight).Style(s.Overflow(s.Clip))
	body := s.Of(s.SingleLine(true), s.Grow(1), s.Basis(0), s.MinWidth(0), apptheme.FontSize(14), s.LineHeight(1.45), s.TextColor(func() s.Color { return theme.Get().Text }))
	row.Children(func() {
		name := ui.Row().Label(field.Key).Style(s.Basis(func() s.Length { return s.Percent(share.Get() * 100) }), s.Grow(0), s.Shrink(1), s.MinWidth(FieldGridNameMinWidth),
			s.Align(s.Center), s.Padding(0, fieldGridCellPaddingX), s.Cursor(s.CursorText), s.BorderWidth(0, 1, 0, 0), s.BorderColor(func() s.Color { return theme.Get().Border }))
		editing := gridEditor(theme, name, area, scroll, gridCellEditorOptions{text: ui.NewSignal(field.Key), readOnly: true, padX: fieldGridCellPaddingX, extraW: 1, fontWeight: 500})
		name.Children(func() {
			ui.Text(logic.PreviewPrefix(field.Key, fieldGridLabelBytes)).Style(body, s.FontWeight(500)).Hidden(editing)
			gridResizer("resize-name-column", name, func(width float32) {
				total := area.Bounds().W - 2
				if total > 0 {
					share.Set(clampFieldGridName(width, total) / total)
				}
			})
		})
		var open *FieldGridOpen
		if o.ValueOpen != nil {
			open = o.ValueOpen(index)
		}
		value := ui.Row().Style(s.Grow(1), s.Basis(0), s.NoShrink(true), s.MinWidth(FieldGridValueMinWidth), s.Align(s.Center), s.Padding(0, fieldGridCellPaddingX))
		var valueEditing *ui.Signal[bool]
		if open != nil {
			value.Style(s.Cursor(s.CursorPointer)).Role(ui.RoleButton).Label(open.Label).Focusable()
			if open.Run != nil {
				value.OnClick(open.Run)
			}
		} else {
			value.Style(s.Cursor(s.CursorText))
			valueEditing = gridEditor(theme, value, area, scroll, gridCellEditorOptions{text: ui.NewSignal(field.Value), readOnly: true, padX: fieldGridCellPaddingX, extraW: 2})
		}
		value.Children(func() {
			if open != nil && open.Icon != nil {
				ui.Icon(open.Icon).Style(s.Width(14), s.Height(14), s.NoShrink(true), s.Margin(0, 6, 0, 0), s.TextColor(func() s.Color { return theme.Get().Muted })).IgnoreInput(true)
			}
			text := ui.Text(logic.PreviewPrefix(field.Value, fieldGridLabelBytes)).Style(body)
			if valueEditing != nil {
				text.Hidden(valueEditing)
			}
			if o.ValueTrailing != nil {
				ui.Row().Style(s.NoShrink(true), s.Margin(0, 0, 0, 4), s.Align(s.Center)).Children(func() { o.ValueTrailing(index) })
			}
		})
	})
}

// Measure from the original pointer position so moving the grip under the
// pointer never feeds the previous frame's displacement into the next one.
func gridResizer(label string, cell ui.Element, resize func(float32)) {
	var start, width float32
	ui.Box().Style(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Right(-fieldGridResizeHandle/2), s.Width(fieldGridResizeHandle), s.ZIndex(2), s.Cursor(s.CursorResizeColumn)).Label(label).OnPointer(func(ev ui.PointerEvent) {
		if ev.Button != 0 {
			return
		}
		switch ev.Kind {
		case ui.PointerPress:
			start, width = ev.Window.X, cell.Bounds().W
		case ui.PointerMove:
			resize(width + ev.Window.X - start)
		}
	})
}

type gridCellEditorOptions struct {
	text         *ui.Signal[string]
	readOnly     bool
	padX, extraW float32
	fontWeight   s.Weight
}

// gridEditor attaches one native multiline editor to the actual cell so
// Tab continues next to its anchor and the list retains its row heights.
func gridEditor(theme nui.Theme, cell, area ui.Element, scroll *ui.ScrollState, o gridCellEditorOptions) *ui.Signal[bool] {
	// Size starts at zero and publishes after layout. Observe the anchor and
	// viewport while the cell is mounted, before the editor's first paint.
	cellSize, viewport := cell.Size(), area.Size()
	editing := ui.NewSignal(false)
	cell.OnClick(func() { editing.Set(true) })
	ui.Show(editing, func() {
		original := o.text.Peek()
		geometry := cell.Bounds()
		if !o.readOnly {
			cell.TabStop(false)
			ui.OnCleanup(func() {
				if cell.Valid() {
					cell.TabStop(true)
				}
			})
		}
		visible := cell.InView(ui.InViewOptions{})
		ui.Watch(visible.Get, func(on, was bool) {
			if was && !on {
				editing.Set(false)
			}
		})
		ui.AttachTo(cell, ui.Placement{Side: ui.SideBottom, Align: s.Start, Offset: -geometry.H - 1, EdgeMargin: -1}, func(panel ui.Element) {
			// Lay out the one-DIP border overlap. Translating the painted layer
			// resamples its text at fractional display scales.
			panel.Style(s.Width(func() float32 { return max(cellSize.Get().Width+o.extraW, 80) - 1 }))
			editor := ui.TextAreaBase(o.text).Lines(1, 1000).ReadOnly(o.readOnly)
			if !o.readOnly {
				protectTextSelection(editor.Element, o.text, editor.TextSelection, func(a, b int) { editor.SetTextSelection(a, b) })
			}
			editor.Style(s.MarginLeft(-1), s.BorderWidth(1), s.Radius(0), s.LineHeight(1.45), s.Cursor(s.CursorText),
				theme.Style(func(t nui.Tokens) s.Attr {
					bounds := cell.Bounds()
					height := cellSize.Get().Height
					scroll.Y()
					room := max(float32(1), viewport.Get().Height+area.Bounds().Y-bounds.Y+1)
					padY := max((height-t.FontSize*1.45)/2, 3)
					return s.Of(s.MinHeight(min(max(height+2, FieldGridRowHeight), room)), s.MaxHeight(room),
						s.MarginTop(geometry.H-height),
						s.Padding(padY, o.padX), s.Background(t.Background), s.BorderColor(t.Primary), s.Font(t.Font), s.FontSize(t.FontSize), s.TextColor(t.Text))
				}))
			if o.fontWeight > 0 {
				editor.Style(s.FontWeight(o.fontWeight))
			}
			editor.FocusRing(false).Label("cell-editor").AutoFocus(ui.FocusOptions{PreventScroll: true})
			editor.OnFocus(func(on bool) {
				if on {
					editor.SetTextSelection(0, utf8.RuneCountInString(o.text.Peek()))
				} else {
					editing.Set(false)
				}
			})
			editor.OnTextKey(func(k ui.TextKey) bool {
				if k.Mods&^ui.Shift != 0 || k.Key != ui.KeyEnter && k.Key != ui.KeyEscape {
					return false
				}
				if editor.Composing() {
					return true
				}
				if k.Key == ui.KeyEscape && !o.readOnly {
					o.text.Set(original)
				}
				editing.Set(false)
				if cell.Valid() {
					cell.Focus(ui.FocusOptions{PreventScroll: true})
				}
				return true
			})
		})
	})
	return editing
}
