package capture

import (
	"math"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/logic"
	"github.com/josexy/flowlens/locales"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

type brushMode uint8

const (
	brushNew brushMode = iota
	brushMove
	brushStart
	brushEnd
)

type timeDrag struct {
	input          overviewInput
	axis, original logic.TimelineSpan
	mode           brushMode
	anchor         float32
	left, width    float32
}

// Always calculate from the press, so rounding never accumulates while moving
// the band and a release beyond the plot simply stops at the boundary.
func (d *timeDrag) interval(x float32) logic.TimelineSpan {
	lo, hi := d.axis.Start, d.axis.End
	at := func(px float32) int64 {
		if px <= 0 {
			return lo
		}
		if px >= d.width {
			return hi
		}
		return lo + int64(math.Round(float64(px)/float64(d.width)*float64(hi-lo)))
	}
	from, to := at(d.anchor), at(x)
	prev := d.original
	// A recent preset can scroll part of the old band out of view. Bring
	// the full duration back when moving it, as far as the plot permits.
	if d.mode == brushMove {
		duration := min(prev.End-prev.Start, hi-lo)
		start := max(lo, min(hi-duration, prev.Start+(to-from)))
		return logic.TimelineSpan{Start: start, End: start + duration}
	}
	// Leave enough room to grab both edges when resizing.
	prev.Start, prev.End = max(lo, prev.Start), min(hi, prev.End)
	gap := min(max(1, at(12)-lo), max(1, prev.End-prev.Start))
	switch d.mode {
	case brushStart:
		prev.Start += max(lo-prev.Start, min(prev.End-gap-prev.Start, to-from))
		return prev
	case brushEnd:
		prev.End += min(hi-prev.End, max(prev.Start+gap-prev.End, to-from))
		return prev
	default:
		a, b := min(from, to), max(from, to)
		if a == b {
			a = min(a, hi-1)
			b = a + 1
		}
		return logic.TimelineSpan{Start: a, End: b}
	}
}

type band struct{ left, right float32 }

func visibleBand(axis, selection logic.TimelineSpan, width float32) band {
	lo, hi := max(axis.Start, selection.Start), min(axis.End, selection.End)
	if lo >= hi || width <= 0 {
		return band{}
	}
	scale := float64(width) / float64(axis.End-axis.Start)
	return band{float32(float64(lo-axis.Start) * scale), float32(float64(hi-axis.Start) * scale)}
}

func (r band) mode(x float32) brushMode {
	if r.right <= r.left {
		return brushNew
	}
	if x <= r.left || x >= r.right {
		if x >= r.left-6 && x <= r.left {
			return brushStart
		}
		if x <= r.right+6 && x >= r.right {
			return brushEnd
		}
		return brushNew
	}
	handle := min(6, (r.right-r.left)/3)
	if x-r.left < handle {
		return brushStart
	}
	if r.right-x < handle {
		return brushEnd
	}
	return brushMove
}

type timeBrush struct {
	view       *overviewView
	chart      *nui.ChartState
	layer      ui.Element
	cursor     *ui.Signal[s.CursorShape]
	preview    *ui.Signal[logic.TimelineSpan]
	drag       *timeDrag
	deferred   bool
	hovering   bool
	hoverX     float32
	hoverIndex int
}

func newTimeBrush(v *overviewView, chart *nui.ChartState) *timeBrush {
	b := &timeBrush{view: v, chart: chart, cursor: ui.NewSignal(s.CursorCrosshair), preview: ui.NewSignal(logic.TimelineSpan{})}
	v.brush = b
	ui.OnCleanup(func() {
		if v.brush == b {
			v.brush = nil
		}
	})
	return b
}

func (b *timeBrush) axis() logic.TimelineSpan {
	buckets := b.view.buckets()
	if len(buckets) == 0 {
		return logic.TimelineSpan{}
	}
	return logic.TimelineSpan{Start: buckets[0].Start, End: buckets[len(buckets)-1].End}
}

func (b *timeBrush) selection() logic.TimelineSpan {
	if span := b.preview.Get(); span.End > span.Start {
		return span
	}
	return b.view.table.source.Filter().TimeSelection()
}

func (b *timeBrush) cancel() {
	b.drag = nil
	b.deferred = false
	b.preview.Set(logic.TimelineSpan{})
	b.cursor.Set(s.CursorCrosshair)
}

func (b *timeBrush) pointer(event ui.PointerEvent) {
	if event.Kind == ui.PointerCancel {
		b.finish(false)
		return
	}
	if event.Button != 0 || !b.layer.Valid() {
		return
	}
	if event.Kind == ui.PointerPress {
		box := b.layer.Bounds()
		data := b.view.result.Peek()
		axis := b.axis()
		if box.W <= 0 || data == nil || axis.End <= axis.Start || !b.view.acceptsGesture(data.input, b.view.read()) {
			return
		}
		x := event.Window.X - box.X
		original := b.selection()
		mode := visibleBand(axis, original, box.W).mode(x)
		b.drag = &timeDrag{input: data.input, axis: axis, original: original, mode: mode, anchor: x, left: box.X, width: box.W}
		if mode == brushMove {
			b.cursor.Set(s.CursorGrabbing)
		}
		return
	}
	if d := b.drag; d != nil {
		// Resizing a split can move both the origin and width of the plot.
		x := event.Window.X - d.left
		if math.Abs(float64(x-d.anchor)) >= 3 || b.preview.Peek() != (logic.TimelineSpan{}) {
			b.hovering = false
			b.chart.Selected.Set(-1)
			b.preview.Set(d.interval(x))
		}
		if event.Kind == ui.PointerRelease {
			b.finish(true)
		}
	}
}

func (b *timeBrush) finish(commit bool) {
	d := b.drag
	if d == nil {
		return
	}
	in := b.view.read()
	selection, refresh := b.preview.Peek(), b.deferred
	b.cancel()
	if !b.view.acceptsGesture(d.input, in) {
		return
	}
	if commit && selection.End > selection.Start {
		b.view.table.source.Filter().SetTimeSelection(selection)
	}
	if refresh {
		b.view.refresh(in)
	}
}

func (b *timeBrush) inspect(windowX float32, buckets []logic.ActivityBucket) {
	r := b.layer.Bounds()
	if len(buckets) == 0 || r.W <= 0 {
		return
	}
	// The leading buckets can be a microsecond wider than later ones.
	// Locate the pointer using the actual half-open time boundaries.
	lo, hi := buckets[0].Start, buckets[len(buckets)-1].End
	fraction := max(0, min(1, float64(windowX-r.X)/float64(r.W)))
	at := lo + min(hi-lo-1, int64(fraction*float64(hi-lo)))
	b.hovering, b.hoverX, b.hoverIndex = true, windowX, activityBucketAt(buckets, at)
	b.chart.Selected.Set(b.hoverIndex)
}

// The chart's center slot has the exact plot bounds, excluding its axes.
// It ignores input, so an independent layer captures the drag across the
// plot and the time labels. The chart retains its native keyboard control.
func (b *timeBrush) inputLayer(theme nui.Theme) {
	input := ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(0), s.Bottom(0), s.Cursor(b.cursor)).TabStop(false).KeepFocus().AccessHidden(true)
	input.OnPointer(b.pointer).OnPointerMove(func(x, _ float32) {
		if b.drag != nil || !b.layer.Valid() {
			return
		}
		r := b.layer.Bounds()
		if r.W <= 0 {
			return
		}
		x += input.Bounds().X - r.X
		switch visibleBand(b.axis(), b.selection(), r.W).mode(x) {
		case brushMove:
			b.cursor.Set(s.CursorGrab)
		case brushStart, brushEnd:
			b.cursor.Set(s.CursorResizeEW)
		default:
			b.cursor.Set(s.CursorCrosshair)
		}
		b.inspect(x+r.X, b.view.buckets())
	}).OnHover(func(in bool) {
		if !in {
			if b.hovering && b.chart.Selected.Peek() == b.hoverIndex {
				b.chart.Selected.Set(-1)
			}
			b.hovering = false
		}
	})
	readout := func() string {
		buckets := b.view.buckets()
		if i := b.chart.Selected.Get(); i >= 0 && i < len(buckets) {
			return bucketText(buckets[i]) + "\n" + locales.OverviewDragHint()
		}
		return ""
	}
	nui.Tooltip(theme, input, readout, func() nui.TooltipOptions { return nui.TooltipOptions{Disabled: readout() == ""} })
}

// Keep the handles distinct from both series, including with the default
// blue primary and the red accent available in Settings.
func intervalColor(t nui.Tokens) s.Color {
	if t.Primary != t.Info && t.Primary != t.Error {
		return t.Primary
	}
	if t.Dark {
		return nui.TealPalette().Shade(400)
	}
	return nui.TealPalette().Shade(500)
}

func (b *timeBrush) drawLayer(theme nui.Theme) {
	layer := ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill))
	b.layer = layer
	axis, selected := ui.NewMemo(b.axis), ui.NewMemo(b.selection)
	ui.Effect(func() {
		axis.Get()
		selected.Get()
		theme.Get()
		if layer.Valid() {
			layer.Repaint()
		}
	})
	layer.Draw(func(p *ui.Painter, r ui.Rect) {
		v := visibleBand(axis.Peek(), selected.Peek(), r.W)
		if v.right <= v.left {
			return
		}
		t := theme.Peek()
		color := intervalColor(t)
		left, right := r.X+v.left, r.X+v.right
		mid := (left + right) / 2
		p.Fill(ui.Rect{X: left, Y: r.Y, W: right - left, H: r.H}, color.Alpha(.13), 0)
		for y := r.Y; y < r.Y+r.H; y += 6 {
			p.Fill(ui.Rect{X: mid - .5, Y: y, W: 1, H: min(3, r.Y+r.H-y)}, color, 0)
		}
		p.Fill(ui.Rect{X: mid - 4, Y: r.Y + r.H - 8, W: 8, H: 8}, t.Background, 4)
		p.Fill(ui.Rect{X: mid - 3, Y: r.Y + r.H - 7, W: 6, H: 6}, color, 3)
		for _, x := range []float32{left, right} {
			x = max(r.X+1, min(r.X+r.W-1, x))
			p.Fill(ui.Rect{X: x - 1, Y: r.Y, W: 2, H: r.H}, color, 0)
			x = max(r.X+4, min(r.X+r.W-4, x))
			grip := ui.Rect{X: x - 4, Y: r.Y + r.H/2 - 10, W: 8, H: 20}
			p.Fill(grip, t.Background, 2)
			p.Border(grip, color, 2, 2)
		}
	})
}

func (v *overviewView) clearIntervalButton(theme nui.Theme) {
	filter := v.table.source.Filter()
	ui.Show(func() bool { return filter.TimeSelection() != (logic.TimelineSpan{}) }, func() {
		btn := nui.Button(theme, "", func() nui.ButtonOptions {
			return nui.ButtonOptions{AccessibleLabel: locales.OverviewClearSelection(), Leading: lucide.CircleX(), Color: nui.Primary, Variant: nui.Soft, Square: true, Size: nui.XS}
		}).OnClick(func() { filter.SetTimeSelection(logic.TimelineSpan{}) })
		nui.Tooltip(theme, btn, func() string {
			s := filter.TimeSelection()
			const format = "15:04:05.000000"
			return locales.OverviewClearSelection() + " · " + time.UnixMicro(s.Start).Format(format) + " – " + time.UnixMicro(s.End).Format(format)
		}, nui.TooltipOptions{})
	})
}
