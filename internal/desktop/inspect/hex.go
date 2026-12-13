package inspect

import (
	"context"
	"fmt"
	"math"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/logic"
	"github.com/josexy/flowlens/internal/desktop/runtime"
	apptheme "github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	proxyservice "github.com/josexy/flowlens/internal/services/proxy_service"
	"github.com/josexy/flowlens/locales"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

const (
	hexRowHeight = 22
	hexFontSize  = 13
	hexGutter    = 14
)

// HexView shows bytes in offset, hexadecimal, and text columns.
type HexView struct {
	deps Dependencies
	// SelectionFilename is the name Export suggests for the bytes selected,
	// hex-selection.bin when empty.
	SelectionFilename string
	// Exporting, when set, is the busy flag of the owner's Save, which Export
	// shares, as 1.0.5's WebSocket message dialog did: neither saves while
	// the other does.
	Exporting *ui.Signal[bool]

	identity uint64
	body     string
	binary   bool
	source   logic.HexSource

	selecting     bool
	column        logic.HexColumn
	anchor, focus int64
	hasChoice     bool
	exporting     *ui.Signal[bool]
	clipboard     *ui.Signal[*string]
	width         float32
	first         int64
	changed       *ui.Signal[uint64]
	selection     *ui.Signal[uint64]
	menu          *ui.Signal[bool]
	// RowBuilds counts built rows, to verify that a frame's work follows the
	// rows in view.
	RowBuilds int
}

// NewHexView returns an empty view.
func NewHexView(deps Dependencies) *HexView {
	return &HexView{deps: deps, anchor: -1, focus: -1, exporting: ui.NewSignal(false), clipboard: ui.NewSignal((*string)(nil)), changed: ui.NewSignal(uint64(0)), selection: ui.NewSignal(uint64(0)), menu: ui.NewSignal(false)}
}

func (h *HexView) clearChoice() {
	if h.menu.Peek() {
		h.menu.Set(false)
	}
	if h.deps.Runtime.Jobs != nil {
		h.deps.Runtime.Jobs.Cancel(h.copyJob())
	}
	h.hasChoice, h.anchor, h.focus, h.selecting = false, -1, -1, false
	h.selection.Set(h.selection.Peek() + 1)
}

// SelectionRange returns the chosen bytes, end exclusive.
func (h *HexView) SelectionRange() (int64, int64, bool) {
	if !h.hasChoice {
		return 0, 0, false
	}
	return min(h.anchor, h.focus), max(h.anchor, h.focus) + 1, true
}

// load reads the bytes of body in place. binary marks a body whose bytes are
// not text, which Copy as text renders byte by byte. A body that only grew
// keeps the reading position and the selection.
func (h *HexView) load(identity uint64, body string, binary bool) {
	if h.source != nil && identity == h.identity && body == h.body && binary == h.binary {
		return
	}
	grew := identity == h.identity && binary == h.binary && len(body) >= len(h.body) && strings.HasPrefix(body, h.body)
	if !grew {
		h.clearChoice()
		h.first = 0
	}
	h.identity, h.body, h.binary = identity, body, binary
	h.setSource(logic.HexString(body))
}

// setSource invalidates visible cells even for equal-length replacements.
func (h *HexView) setSource(source logic.HexSource) {
	h.source = source
	h.changed.Set(h.changed.Peek() + 1)
}

type hexViewport struct {
	logic.HexLayout
	height, char, line, size  float32
	count                     int
	rows, first, last, length int64
	version                   uint64
}

// Element.Size reports the previous frame. Place the row layer with the
// current content box so the very first paint uses the final column count.
type hexPlacement struct {
	layer ui.Element
	size  *ui.Signal[ui.Size]
}

func (*hexPlacement) ContentSize() (float32, float32) { return 0, 0 }

func (p *hexPlacement) Place(w, h float32) {
	size := ui.Size{Width: w, Height: h}
	if size != p.size.Peek() {
		p.size.Set(size)
		// Place runs inside a batched layout handler. Materialize the
		// visible row slots before arranging their parent.
		ui.Flush()
	}
	if p.layer.Valid() {
		p.layer.Place(0, 0, w, h)
	}
}

func charWidth(font ui.Font) float32 {
	if glyphs := ui.Shape("0", font); len(glyphs) > 0 && glyphs[0].Advance > 0 {
		return glyphs[0].Advance
	}
	return font.Size * .6
}

// Build shows a fixed source for a message or a multipart file.
func (h *HexView) Build(theme nui.Theme, identity uint64, body string, binary bool) {
	content := ui.NewSignal(BodyContent{Identity: identity, Body: body, Binary: binary})
	h.bind(theme, content.Get)
}

func (h *HexView) bind(theme nui.Theme, read func() BodyContent) {
	c := ui.Current()
	ui.Watch(read, func(content, _ BodyContent) { h.load(content.Identity, content.Body, content.Binary) })
	ui.Watch(h.clipboard.Get, func(text, _ *string) {
		if text != nil {
			c.WriteClipboard(*text)
			h.clipboard.Set(nil)
		}
	})
	ui.OnCleanup(func() {
		h.selecting = false
		if h.deps.Runtime.Jobs != nil {
			h.deps.Runtime.Jobs.Cancel(h.copyJob())
		}
	})
	area := ui.Box().Key("hex-list").Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0), s.Overflow(s.Clip)).Focusable().Label(locales.DetailHex)
	placement := &hexPlacement{size: ui.NewSignal(ui.Size{})}
	viewport := ui.NewSignal(hexViewport{})
	// Keep the logical offset as a row number. Only positions relative to
	// the viewport become float32, even when the source is hundreds of MiB.
	ui.Watch(func() hexViewport {
		sz := placement.size.Get()
		if sz.Width <= 0 || sz.Height <= 0 {
			return hexViewport{}
		}
		size := apptheme.TextSize(c, hexFontSize)
		char := charWidth(ui.Font{Family: theme.Get().MonoFont, Size: size})
		line := max(float32(hexRowHeight), size+8)
		length := h.source.Len()
		layout := logic.NewHexLayout(sz.Width, char, length, hexGutter)
		rows := logic.HexRowCount(length, layout.BytesPerRow)
		visible := max(1, int(sz.Height/line))
		return hexViewport{HexLayout: layout, height: sz.Height, char: char, line: line, size: size, count: min(int(rows), visible+1), rows: rows, last: max(0, rows-int64(visible)), length: length, version: h.changed.Get()}
	}, func(v, prev hexViewport) {
		if v.BytesPerRow == 0 {
			return
		}
		h.width = placement.size.Peek().Width
		if prev.BytesPerRow != 0 && v.BytesPerRow != prev.BytesPerRow {
			h.first = h.first * int64(prev.BytesPerRow) / int64(v.BytesPerRow)
		}
		h.first = min(h.first, v.last)
		v.first = h.first
		viewport.Set(v)
	})
	setFirst := func(first int64) bool {
		v := viewport.Peek()
		first = max(0, min(first, v.last))
		if v.first == first {
			return false
		}
		h.first, v.first = first, first
		viewport.Set(v)
		return true
	}
	var distance float32
	area.OnScroll(func(ev ui.ScrollEvent) bool {
		if ev.Mods&ui.Ctrl != 0 || ev.DY == 0 {
			return false
		}
		v := viewport.Peek()
		if (ev.DY > 0 && v.first == v.last) || (ev.DY < 0 && v.first == 0) {
			distance = 0
			return false
		}
		distance += ev.DY
		steps := int64(distance / v.line)
		if steps != 0 {
			distance -= float32(steps) * v.line
			setFirst(v.first + steps)
		}
		return true
	}).OnKey(func(e ui.KeyEvent) bool {
		v := viewport.Peek()
		switch e.Key {
		case ui.KeyHome:
			return setFirst(0)
		case ui.KeyEnd:
			return setFirst(v.last)
		case ui.KeyPageDown:
			return setFirst(v.first + int64(max(1, v.count-1)))
		case ui.KeyPageUp:
			return setFirst(v.first - int64(max(1, v.count-1)))
		case ui.KeyDown:
			return setFirst(v.first + 1)
		case ui.KeyUp:
			return setFirst(v.first - 1)
		}
		return false
	}).OnPointer(func(ev ui.PointerEvent) { h.pointer(ev, viewport.Peek()) })
	area.Placer(placement).Children(func() {
		placement.layer = ui.Box()
	})
	placement.layer.Children(func() {
		ui.DynamicOn(func() int { return viewport.Get().count }, func(count int) {
			for i := range count {
				h.buildRow(theme, viewport, i)
			}
		})
		ui.Show(func() bool { return viewport.Get().last > 0 }, func() { hexScrollbar(theme, viewport, setFirst) })
	})
	widgets.ContextMenu(theme, area, h.menu, h.menuItems, func() nui.MenuOptions { return nui.MenuOptions{Label: locales.DetailHex()} })
}

func (v hexViewport) thumb() (float32, float32) {
	height := min(v.height, max(float32(24), v.height*v.height/(float32(max(1, v.rows))*v.line)))
	return float32(float64(v.first)/float64(max(1, v.last))) * (v.height - height), height
}

func hexScrollbar(theme nui.Theme, view *ui.Signal[hexViewport], move func(int64) bool) {
	var grab float32
	var held bool
	track := ui.Box().Style(s.Position(s.Absolute), s.Width(hexGutter), s.Top(0), s.Bottom(0), s.Right(0))
	track.OnPointer(func(e ui.PointerEvent) {
		v := view.Peek()
		top, extent := v.thumb()
		switch e.Kind {
		case ui.PointerCancel:
			held = false
			return
		case ui.PointerPress:
			if e.Button != 0 {
				return
			}
			held = true
			grab = e.Y - top
			if grab < 0 || grab > extent {
				grab = extent / 2
			}
		}
		if held && v.height > extent {
			fraction := float64((e.Y - grab) / (v.height - extent))
			move(int64(math.Round(min(1, max(0, fraction)) * float64(v.last))))
		}
		if e.Kind == ui.PointerRelease {
			held = false
		}
	})
	track.Children(func() {
		ui.Box().Style(s.Position(s.Absolute), s.Right(3), s.Width(7), s.Radius(4), s.Background(func() s.Color { return theme.Get().Muted.Alpha(.55) }), s.Dynamic(func() s.Attr {
			top, height := view.Get().thumb()
			return s.Of(s.Top(top), s.Height(height))
		})).IgnoreInput(true)
	})
}

func rowText(source logic.HexSource, row int64, perRow int) (hexText, text string, first int64, count int) {
	first = row * int64(perRow)
	var hexOut, textOut strings.Builder
	for offset := range perRow {
		value, ok := source.Get(first + int64(offset))
		if !ok {
			break
		}
		if offset > 0 {
			hexOut.WriteByte(' ')
		}
		fmt.Fprintf(&hexOut, "%02X", value)
		if value >= 0x20 && value < 0x7f {
			textOut.WriteByte(value)
		} else {
			textOut.WriteByte('.')
		}
		count++
	}
	return hexOut.String(), textOut.String(), first, count
}

type hexLine struct {
	offset, bytes, text string
	first               int64
	count               int
}

func (h *HexView) buildRow(theme nui.Theme, view *ui.Signal[hexViewport], slot int) {
	h.RowBuilds++
	line := ui.NewMemo(func() hexLine {
		v := view.Get()
		row := v.first + int64(slot)
		if row >= v.rows {
			return hexLine{}
		}
		b, t, first, count := rowText(h.source, row, v.BytesPerRow)
		return hexLine{fmt.Sprintf("%0*X", v.OffsetDigits, first), b, t, first, count}
	})
	box := ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Width(s.Fill), s.Dynamic(func() s.Attr {
		v := view.Get()
		return s.Of(s.Top(float32(slot)*v.line), s.Height(v.line), s.FontSize(v.size), s.Font(theme.Get().MonoFont))
	})).IgnoreInput(true)
	// A closing dialog can still paint after the row's memo is disposed.
	// Snapshot only the selected cells and their geometry while mounted.
	var start, end int64
	var hexStart, textStart, char float32
	var color s.Color
	ui.Effect(func() {
		v, row := view.Get(), line.Get()
		h.selection.Get()
		from, to, _ := h.SelectionRange()
		start, end = max(0, from-row.first), min(int64(row.count), to-row.first)
		hexStart, textStart, char = v.HexStart, v.TextStart, v.char
		color = theme.Get().Primary.Alpha(.3)
		box.Repaint()
	})
	box.Draw(func(p *ui.Painter, r ui.Rect) {
		for cell := start; cell < end; cell++ {
			x := r.X + 8 + hexStart + float32(cell)*3*char
			p.Fill(ui.Rect{X: x, Y: r.Y + 2, W: char*2 + 2, H: r.H - 4}, color, 2)
			x = r.X + 8 + textStart + float32(cell)*char
			p.Fill(ui.Rect{X: x, Y: r.Y + 2, W: char, H: r.H - 4}, color, 2)
		}
	})
	box.Children(func() {
		mono := s.Of(s.SingleLine(true), s.Position(s.Absolute), s.Top(2))
		ui.Text(func() string { return line.Get().offset }).Style(mono, s.Left(8), s.TextColor(func() s.Color { return theme.Get().Muted }))
		ui.Text(func() string { return line.Get().bytes }).Style(mono, s.Left(func() float32 { return 8 + view.Get().HexStart }), s.TextColor(func() s.Color { return theme.Get().Text }))
		ui.Text(func() string { return line.Get().text }).Style(mono, s.Left(func() float32 { return 8 + view.Get().TextStart }), s.TextColor(func() s.Color { return theme.Get().Toned }))
	})
}

func (h *HexView) pointer(ev ui.PointerEvent, v hexViewport) {
	if ev.Kind == ui.PointerCancel {
		h.selecting = false
		return
	}
	if ev.Button != 0 || v.length == 0 {
		return
	}
	x := ev.X - 8
	row := v.first + int64(math.Floor(float64(ev.Y/v.line)))
	if ev.Kind == ui.PointerPress {
		h.selecting = true
		h.column = logic.HexColumnHex
		if x >= v.TextStart {
			h.column = logic.HexColumnText
		}
	}
	if !h.selecting {
		return
	}
	h.focus = max(0, logic.HexByteAt(x, row, h.column, v.HexLayout, v.char, v.length))
	if ev.Kind == ui.PointerPress && (ev.Mods&ui.Shift == 0 || !h.hasChoice) {
		h.anchor, h.hasChoice = h.focus, true
	}
	if ev.Kind == ui.PointerRelease {
		h.selecting = false
	}
	h.selection.Set(h.selection.Peek() + 1)
}

func (h *HexView) copyJob() string { return fmt.Sprintf("inspect:hex-copy:%p", h) }

// menuItems are the actions on the bytes selected.
func (h *HexView) menuItems() []nui.MenuItem {
	h.selection.Get()
	_, _, selected := h.SelectionRange()
	return []nui.MenuItem{
		{ID: "copy-text", Label: locales.DetailHexCopyText(), Disabled: !selected, OnSelect: func() { h.copySelection(logic.HexCopyText) }},
		{ID: "copy-hex", Label: locales.DetailHexCopyHex(), Disabled: !selected, OnSelect: func() { h.copySelection(logic.HexCopyHex) }},
		{ID: "copy-base64", Label: locales.DetailHexCopyBase64(), Disabled: !selected, OnSelect: func() { h.copySelection(logic.HexCopyBase64) }},
		widgets.MenuSeparator("export-separator"),
		{ID: "export", Label: locales.DetailHexExport(), Disabled: !selected || h.exportBusy().Get(), OnSelect: h.exportSelection},
	}
}

func (h *HexView) copySelection(format logic.HexCopyFormat) {
	start, end, ok := h.SelectionRange()
	if !ok {
		return
	}
	source, utf8Text := h.source, !h.binary
	runtime.Run(h.deps.Runtime.Jobs, h.copyJob(), func(ctx context.Context) (string, error) {
		text, err := logic.SerializeHexSelection(ctx, source, start, end, format, utf8Text)
		if err != nil || format != logic.HexCopyText {
			return text, err
		}
		return logic.EscapeHexClipboardNull(ctx, text)
	}, func(text string, err error) {
		if err != nil {
			h.deps.Notifier.Error(locales.DetailBodyCopyFailed(err.Error()))
			return
		}
		h.clipboard.Set(&text)
		h.deps.Notifier.Success(locales.DetailHexSelectionCopied())
	})
}

func (h *HexView) exportSelection() {
	start, end, ok := h.SelectionRange()
	if !ok || h.exportBusy().Get() {
		return
	}
	source := h.source
	name := h.SelectionFilename
	if name == "" {
		name = "hex-selection.bin"
	}
	savePreparedBody(h.deps, h.exportBusy(), name, func() proxyservice.SaveBodyToFileRequest {
		request := proxyservice.SaveBodyToFileRequest{ContentType: "application/octet-stream"}
		// Every captured body and message is backed by an immutable string.
		// The writer can use this slice directly without a selection buffer.
		if value, ok := source.(logic.HexString); ok {
			request.Body = string(value)[start:end]
		} else {
			var data strings.Builder
			data.Grow(int(end - start))
			for piece := range source.Range(start, end) {
				data.Write(piece)
			}
			request.Body = data.String()
		}
		return request
	})
}

// exportBusy returns the flag set while Export saves.
func (h *HexView) exportBusy() *ui.Signal[bool] {
	if h.Exporting != nil {
		return h.Exporting
	}
	return h.exporting
}
