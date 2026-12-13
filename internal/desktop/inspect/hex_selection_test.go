package inspect

import (
	"bytes"
	"fmt"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/josexy/flowlens/locales"

	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/internal/rendertest"
	"github.com/josexy/flowlens/internal/desktop/logic"
	desktoptheme "github.com/josexy/flowlens/internal/desktop/theme"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

func TestHexFirstPaintUsesMeasuredViewport(t *testing.T) {
	for _, width := range []float32{410, 960} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			h := NewHexView(Dependencies{})
			show := ui.NewSignal(false)
			tt := rendertest.New(t, func() {
				palette := nui.App(nui.DefaultApp())
				ui.Show(show, func() { h.Build(palette, 1, strings.Repeat("A", 4096), true) })
			}, width, 300)
			tt.Frame()
			show.Set(true)
			tt.Frame()
			first, built := tt.Image(), h.RowBuilds
			row, ok := tt.Find("00000")
			if !ok || row.Empty() {
				t.Fatalf("first painted row missing or unplaced: %v", row)
			}
			perRow := logic.NewHexLayout(width, row.W/5, h.source.Len(), hexGutter).BytesPerRow
			if row, ok := tt.Find(fmt.Sprintf("%05X", 12*perRow)); !ok || row.Empty() || row.Y >= 300 {
				t.Fatalf("last fully visible row missing or unplaced: %v", row)
			}
			tt.Frame()
			if h.width != width || built < 12 || h.RowBuilds != built || !bytes.Equal(first.Pix, tt.Image().Pix) {
				t.Fatalf("viewport width %v, rows built %d then %d, first paint differs", h.width, built, h.RowBuilds)
			}
		})
	}
}

func TestHexDragAcrossRows(t *testing.T) {
	if err := desktoptheme.RegisterFonts(); err != nil {
		t.Fatal(err)
	}
	for _, column := range []logic.HexColumn{logic.HexColumnHex, logic.HexColumnText} {
		for _, reverse := range []bool{false, true} {
			t.Run(fmt.Sprintf("column=%d/reverse=%v", column, reverse), func(t *testing.T) {
				h := NewHexView(Dependencies{})
				var char float32
				tester := rendertest.New(t, func() {
					palette := nui.App(desktoptheme.Resolve(desktoptheme.Appearance{}).Config)
					char = charWidth(ui.Font{Family: palette.Peek().MonoFont, Size: hexFontSize})
					h.Build(palette, 1, strings.Repeat("A", 512), false)
				}, 525, 300)
				for range 4 {
					tester.Frame()
				}
				layout := logic.NewHexLayout(h.width, char, h.source.Len(), hexGutter)
				x := 8 + layout.HexStart + 3.5*char
				if column == logic.HexColumnText {
					x = 8 + layout.TextStart + 1.5*char
				}
				startRow, targets := 0, []int{1, 3, 7, 5}
				if reverse {
					startRow, targets = 7, []int{6, 4, 0, 2}
				}
				anchor := int64(startRow*layout.BytesPerRow + 1)
				tester.Press(ui.Point{X: x, Y: float32(startRow)*hexRowHeight + 10}, 0)
				tester.Frame()
				check := func(row int) {
					t.Helper()
					focus := int64(row*layout.BytesPerRow + 1)
					start, end, ok := h.SelectionRange()
					if !ok || start != min(anchor, focus) || end != max(anchor, focus)+1 {
						t.Fatalf("row %d: selection [%d,%d), want [%d,%d)", row, start, end, min(anchor, focus), max(anchor, focus)+1)
					}
				}
				for _, row := range targets {
					tester.MoveTo(ui.Point{X: x, Y: float32(row)*hexRowHeight + 10})
					tester.Frame()
					check(row)
				}
				// The final move can arrive with release, without an intervening frame.
				tester.Release(ui.Point{X: x, Y: 3*hexRowHeight + 10})
				tester.Frame()
				check(3)
				tester.MoveTo(ui.Point{X: x, Y: 10*hexRowHeight + 10})
				tester.Frame()
				check(3)
				// Shift extends the byte anchor after a completed drag.
				point := ui.Point{X: x, Y: 8*hexRowHeight + 10}
				tester.Press(point, ui.Shift)
				tester.Release(point)
				check(8)
				rendertest.Shoot(t, tester, fmt.Sprintf("hex-selection-column-%d-reverse-%v", column, reverse))
				// Leaving the view must clamp to the body, and cancellation
				// must end the capture so a later press can start again.
				tester.Press(ui.Point{X: x, Y: 2*hexRowHeight + 10}, 0)
				tester.MoveTo(ui.Point{X: x, Y: -hexRowHeight})
				if start, _, ok := h.SelectionRange(); !ok || start != 0 {
					t.Fatalf("drag above body starts at %d", start)
				}
				tester.CancelPress()
				tester.Frame()
				tester.Press(ui.Point{X: x, Y: 4*hexRowHeight + 10}, 0)
				tester.Release(ui.Point{X: x, Y: 6*hexRowHeight + 10})
				anchor = int64(4*layout.BytesPerRow + 1)
				check(6)
			})
		}
	}
}

func TestHexReflowAndSameLengthReplacement(t *testing.T) {
	body := ui.NewSignal(BodyContent{Identity: 7, Body: strings.Repeat("A", 720)})
	size := ui.NewSignal(14)
	h := NewHexView(Dependencies{})
	tester := rendertest.New(t, func() {
		palette := desktoptheme.Begin(func() nui.AppConfig {
			return desktoptheme.Resolve(desktoptheme.Appearance{AppFontSize: size.Get()}).Config
		})
		h.bind(palette, body.Get)
	}, 600, 280)
	tester.Frame()
	first := ui.Point{X: 88, Y: 10}
	last := ui.Point{X: 160, Y: 64}
	tester.Press(first, 0)
	tester.MoveTo(last)
	tester.Release(last)
	start, end, ok := h.SelectionRange()
	if !ok || end-start < 16 {
		t.Fatalf("no multi-row selection: %d..%d", start, end)
	}
	width := func() int {
		for _, s := range tester.Texts() {
			if s != "" && strings.Trim(s, "A") == "" {
				return len(s)
			}
		}
		return 0
	}
	previous := width()
	for _, change := range []func(){func() { tester.Resize(410, 280) }, func() { size.Set(22) }} {
		change()
		tester.Advance(time.Second)
		if n := width(); n == 0 || n == previous {
			t.Fatalf("no reflow: %d → %d", previous, n)
		} else {
			previous = n
		}
		if a, b, selected := h.SelectionRange(); !selected || a != start || b != end {
			t.Fatalf("selection after reflow: %d..%d", a, b)
		}
	}
	tester.RightClickAt(first)
	tester.Advance(time.Second)
	if !h.menu.Peek() || !tester.HasText(locales.DetailHexCopyHex()) {
		t.Fatal("missing active selection menu")
	}
	built := h.RowBuilds
	body.Set(BodyContent{Identity: 7, Body: strings.Repeat("B", 720)})
	tester.Advance(time.Second)
	if _, _, selected := h.SelectionRange(); selected || h.menu.Peek() || h.first != 0 || tester.HasText("41 41 41") || !tester.HasText("42 42 42") || h.RowBuilds != built {
		t.Fatalf("same-length replacement: selection=%v, rebuilt=%d, texts=%v", selected, h.RowBuilds-built, tester.Texts())
	}
}

func TestHexLastPartialRowAndBoundedHeap(t *testing.T) {
	h := NewHexView(Dependencies{})
	tester := rendertest.New(t, func() { h.Build(nui.App(nui.DefaultApp()), 1, "initial", false) }, 525, 300)
	tester.Frame()
	heap := func() int64 {
		runtime.GC()
		var stats runtime.MemStats
		runtime.ReadMemStats(&stats)
		return int64(stats.HeapAlloc)
	}
	baseline := heap()
	const length = 500*1024*1024 + 1
	h.setSource(hugeSource{length})
	tester.Frame()
	if !tester.HasText("00000000") {
		t.Fatal("first row missing")
	}
	perRow := 0
	for _, line := range tester.Texts() {
		if strings.HasPrefix(line, "00 01 02 03") {
			perRow = len(strings.Fields(line))
			break
		}
	}
	if perRow == 0 || length%perRow == 0 {
		t.Fatalf("expected partial row with %d bytes per row", perRow)
	}
	last := (length - 1) / perRow
	thumb := ui.Point{X: 519, Y: 12}
	tester.Press(thumb, 0)
	tester.MoveTo(ui.Point{X: 519, Y: 300})
	tester.Release(ui.Point{X: 519, Y: 300})
	label := fmt.Sprintf("%08X", last*perRow)
	if h.first == 0 || !tester.HasText(label) {
		t.Fatalf("last offset %s missing at row %d: %v", label, h.first, tester.Texts())
	}
	tester.Press(ui.Point{X: 126, Y: 15}, 0)
	tester.Release(ui.Point{X: 500, Y: 350})
	if _, end, ok := h.SelectionRange(); !ok || end != length {
		t.Fatalf("partial row ended at %d", end)
	}
	tester.Scroll(ui.Point{X: 150, Y: 55}, 0, -44)
	if tester.HasText(label) {
		t.Fatal("wheel did not move away from bottom")
	}
	if err := tester.Focus(locales.DetailHex()); err != nil {
		t.Fatal(err)
	}
	tester.Key(0, ui.KeyHome)
	if h.first != 0 || !tester.HasText("00000000") {
		t.Fatal("Home did not restore the first byte")
	}
	tester.Key(0, ui.KeyEnd)
	if !tester.HasText(label) {
		t.Fatal("End did not reach the partial row")
	}
	delta := heap() - baseline
	t.Logf("500 MiB + 1 byte source: heap delta %d B, mounted %d rows, last offset %s", delta, h.RowBuilds, label)
	if delta > 8<<20 || h.RowBuilds > 40 {
		t.Fatal("viewport storage grew beyond the visible working set")
	}
	runtime.KeepAlive(h)
}

func BenchmarkHexViewport500MB(b *testing.B) {
	for _, mode := range []string{"Mount", "Scroll", "Resize"} {
		b.Run(mode, func(b *testing.B) {
			mount := func() *ui.Tester {
				h := NewHexView(Dependencies{})
				tester := ui.NewTester(func() { h.Build(nui.App(nui.DefaultApp()), 1, "initial", false) }, 720, 440)
				h.setSource(hugeSource{500 * 1024 * 1024})
				tester.Frame()
				return tester
			}
			if mode == "Mount" {
				for b.Loop() {
					mount().Close()
				}
				return
			}
			tester := mount()
			defer tester.Close()
			wide := false
			for b.Loop() {
				if mode == "Scroll" {
					tester.Scroll(ui.Point{X: 100, Y: 100}, 0, 66)
					continue
				}
				if wide {
					tester.Resize(720, 440)
				} else {
					tester.Resize(430, 440)
				}
				wide = !wide
				tester.Frame()
			}
		})
	}
}
