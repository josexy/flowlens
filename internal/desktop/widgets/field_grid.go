package widgets

import (
	"strconv"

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

type fieldGridCell struct {
	row   int
	value bool
	// key identifies the row's data, so the editor closes when the row
	// changes under it.
	key string
}

// fieldGridState is a grid's view state. Like 1.0.5's, it is not saved: the
// name column's width lasts while the grid is shown.
type fieldGridState struct {
	list ui.ListState
	// nameShare is the name column's share of a row's width, 0 for half.
	// A share rather than a width, so the columns keep their proportion as
	// the grid is resized, laid out in the same frame.
	nameShare float32
	// width is a row's width inside its borders in the last frame, which
	// turns a drag of the column's edge into a share.
	width float32

	open       *fieldGridCell
	text       string
	selectNext bool
	focused    bool
}

func fieldGridKey(row int, field KeyValue) string {
	return strconv.Itoa(row) + "\x00" + field.Key + "\x00" + field.Value
}

// FieldGrid shows read-only fields as 1.0.5 did: a bordered grid of one-line
// rows 40 px tall, with row hover and a name column the user resizes by
// dragging its edge. Clicking a cell opens a read-only editor over it that
// grows within the grid, scrolling longer text for selecting and copying,
// and closes on blur or when its row leaves view. Rows keep their order,
// duplicates, casing, and empty values; only the rows in view are built.
func FieldGrid(c *ui.Context, theme nui.Theme, rows []KeyValue, o FieldGridOptions) ui.Element {
	area := ui.Column(c).FillWidth().Grow(1).Basis(0).MinHeight(0).Clip()
	state := ui.Local(area, "flowlens-field-grid", func() fieldGridState { return fieldGridState{} })
	if state == nil {
		return area
	}
	if open := state.open; open != nil && (open.row >= len(rows) || fieldGridKey(open.row, rows[open.row]) != open.key) {
		state.open = nil
	}
	if open := state.open; open != nil {
		if first, last := state.list.Visible(); open.row < first || open.row > last {
			state.open = nil
		}
	}
	area.Children(func() {
		list := ui.List(c.Key("rows"), &state.list, len(rows), func(index int) {
			fieldGridRow(c, theme, state, rows, index, o, area)
		}).Fill().Label(o.Label)
		if bounds := list.Bounds(); bounds.W > 0 {
			state.width = bounds.W - 2
		}
	})
	return area
}

// fieldGridNameShare returns the name column's share of a row.
func fieldGridNameShare(state *fieldGridState) float32 {
	if state.nameShare <= 0 {
		return 0.5
	}
	return state.nameShare
}

// clampFieldGridName keeps a name column width within 1.0.5's limits in a row
// width wide: at least FieldGridNameMinWidth, and leaving the value at least
// FieldGridValueMinWidth where the row has room for both.
func clampFieldGridName(name, width float32) float32 {
	return min(max(name, FieldGridNameMinWidth), max(FieldGridNameMinWidth, width-FieldGridValueMinWidth))
}

func fieldGridRow(c *ui.Context, theme nui.Theme, state *fieldGridState, rows []KeyValue, index int, o FieldGridOptions, area ui.Element) {
	field := rows[index]
	top := float32(0)
	if index == 0 {
		top = 1
	}
	row := ui.Row(c.Key(index)).FillWidth().Height(max(FieldGridRowHeight, apptheme.TextSize(c, 14)*1.45+11)).AlignItems(ui.Stretch).Background(theme.Background)
	row.BorderWidth(top, 1, 1, 1).BorderColor(theme.Border)
	if row.Hovered() {
		row.Background(theme.Elevated)
	}
	// The columns are sized by the layout of this frame: the name takes its
	// share of the row, giving way down to its minimum where the value would
	// be narrower than its own, and the value takes the rest. Only a row
	// narrower than both minimums clips the value.
	row.Clip()
	row.Children(func() {
		name := ui.Row(c.Key("name")).BasisPercent(fieldGridNameShare(state) * 100).Grow(0).Shrink(1).MinWidth(FieldGridNameMinWidth).AlignItems(ui.Center).PaddingX(fieldGridCellPaddingX).Cursor(ui.CursorText)
		name.BorderWidth(0, 1, 0, 0).BorderColor(theme.Border).Label(field.Key)
		fieldGridCellClick(name, state, index, false, field)
		if state.editing(index, false) {
			area.Children(func() { fieldGridEditor(c, theme, state, name, area) })
		}
		name.Children(func() {
			ui.Text(c, logic.PreviewPrefix(field.Key, fieldGridLabelBytes)).SingleLine().Grow(1).Basis(0).MinWidth(0).FontSize(apptheme.TextSize(c, 14)).LineHeight(1.45).FontWeight(500).TextColor(theme.Text).Hidden(state.editing(index, false))
			fieldGridResizer(c, state, name)
		})
		var open *FieldGridOpen
		if o.ValueOpen != nil {
			open = o.ValueOpen(index)
		}
		value := ui.Row(c.Key("value")).Grow(1).Basis(0).Shrink(0).MinWidth(FieldGridValueMinWidth).AlignItems(ui.Center).PaddingX(fieldGridCellPaddingX).Cursor(ui.CursorText)
		if open != nil {
			value.Cursor(ui.CursorPointer).Role(ui.RoleButton).Label(open.Label)
			if open.Run != nil {
				value.OnClick(open.Run)
			}
		} else {
			fieldGridCellClick(value, state, index, true, field)
		}
		if open == nil && state.editing(index, true) {
			area.Children(func() { fieldGridEditor(c, theme, state, value, area) })
		}
		value.Children(func() {
			if open != nil && open.Icon != nil {
				ui.Icon(c.Key("open-icon"), open.Icon).Size(14, 14).Shrink(0).MarginEnd(6).TextColor(theme.Muted).IgnoreInput(true)
			}
			ui.Text(c, logic.PreviewPrefix(field.Value, fieldGridLabelBytes)).SingleLine().Grow(1).Basis(0).MinWidth(0).FontSize(apptheme.TextSize(c, 14)).LineHeight(1.45).TextColor(theme.Text).Hidden(open == nil && state.editing(index, true))
			if o.ValueTrailing != nil {
				ui.Row(c.Key("trailing")).Shrink(0).MarginStart(4).AlignItems(ui.Center).Children(func() { o.ValueTrailing(index) })
			}
		})
	})
}

func fieldGridCellClick(cell ui.Element, state *fieldGridState, index int, value bool, field KeyValue) {
	cell.OnClick(func() {
		text := field.Key
		if value {
			text = field.Value
		}
		state.open = &fieldGridCell{row: index, value: value, key: fieldGridKey(index, field)}
		state.text, state.selectNext, state.focused = text, true, false
	})
}

func (s *fieldGridState) editing(index int, value bool) bool {
	return s.open != nil && s.open.row == index && s.open.value == value
}

// fieldGridResizer is the name column's edge: dragging it resizes the
// column within its limits, as a share of the row.
func fieldGridResizer(c *ui.Context, state *fieldGridState, name ui.Element) {
	handle := ui.Box(c.Key("resize")).Absolute().Top(0).Bottom(0).Right(-fieldGridResizeHandle / 2).Width(fieldGridResizeHandle).ZIndex(2).Cursor(ui.CursorResizeEW).Label("resize-name-column")
	if dx, _, held := handle.Dragged(); held && dx != 0 {
		if width, current := state.width, name.Bounds().W; width > 0 && current > 0 {
			state.nameShare = clampFieldGridName(current+dx, width) / width
		}
	}
}

type gridCellEditorOptions struct {
	key        any
	text       *string
	readOnly   bool
	padX       float32
	extraW     float32
	fontWeight int
	minHeight  float32
}

// buildGridCellEditor overlays a plain MyGo TextAreaBase flush with cell's 1px
// grid borders (sharp corners, primary border, cell background, matching text
// padding and typography) so single-line text stays in place and longer values
// grow downward within area without moving rows.
func buildGridCellEditor(c *ui.Context, theme nui.Theme, cell, area ui.Element, o gridCellEditorOptions) (box, editor ui.Element) {
	cellBounds := cell.Bounds()
	areaBounds := area.Bounds()
	fontSize := apptheme.TextSize(c, 14)
	const lineHeight float32 = 1.45
	linePx := fontSize * lineHeight
	padY := max((cellBounds.H-linePx)/2, 3)
	minH := max(cellBounds.H+2, o.minHeight)
	room := areaBounds.Y + areaBounds.H - (cellBounds.Y - 1)
	if areaBounds.H > 0 && room > 0 {
		minH = min(minH, room)
	}
	maxRows := gridEditorMaxRows(linePx, padY, areaBounds, cellBounds)

	box = ui.Box(c.Key(o.key)).AttachTo(cell, ui.AnchorTopStart, ui.AnchorTopStart).Left(-1).Top(-1).Width(max(cellBounds.W+o.extraW, 80)).ZIndex(1)
	box.Children(func() {
		editor = ui.TextAreaBase(c.Key("input"), o.text).
			FillWidth().
			MinHeight(minH).
			Lines(1, maxRows).
			PaddingX(o.padX).
			PaddingY(padY).
			Background(theme.Background).
			Border(1, theme.Primary).
			Radius(0).
			Font(theme.Font).
			FontSize(fontSize).
			LineHeight(lineHeight).
			TextColor(theme.Text).
			Cursor(ui.CursorText).
			ReadOnly(o.readOnly).
			FocusRing(false).
			Label("cell-editor").
			AutoFocus()
		if o.fontWeight > 0 {
			editor.FontWeight(o.fontWeight)
		}
		if areaBounds.H > 0 && room > 0 {
			editor.MaxHeight(room)
		}
	})
	return box, editor
}

// fieldGridEditor shows the open cell's text in a read-only editor flush with
// the cell's border. Its grid parent clips it while AttachTo follows the
// current layout.
func fieldGridEditor(c *ui.Context, theme nui.Theme, state *fieldGridState, cell, area ui.Element) {
	if state.open == nil {
		return
	}
	// Name cells include their own right divider inside their bounds, while
	// value cells sit inside the row's right border.
	extraW := float32(1)
	fontWeight := 500
	if state.open.value {
		extraW = 2
		fontWeight = 0
	}
	// Keyed by the cell, so a newly opened cell gets a new editor, which
	// takes the focus.
	box, editor := buildGridCellEditor(c, theme, cell, area, gridCellEditorOptions{
		key:        "flowlens-field-grid-editor:" + state.open.key + ":" + strconv.FormatBool(state.open.value),
		text:       &state.text,
		readOnly:   true,
		padX:       fieldGridCellPaddingX,
		extraW:     extraW,
		fontWeight: fontWeight,
		minHeight:  FieldGridRowHeight,
	})
	focused := editor.Focused()
	if focused && state.selectNext {
		editor.SetTextSelection(0, len([]rune(state.text)))
		state.selectNext = false
	}
	if state.focused && !focused {
		state.open = nil
	}
	state.focused = focused
	box.Hidden(state.open == nil)
}

// Bound the cell editor to the room below its cell's top border so long values
// scroll inside the input instead of growing past the grid viewport.
func gridEditorMaxRows(linePx, padY float32, viewport, cell ui.Rect) int {
	if viewport.H <= 0 {
		return 1
	}
	room := viewport.Y + viewport.H - (cell.Y - 1)
	chrome := 2*padY + 2
	return max(1, int((room-chrome)/max(linePx, 1)))
}
