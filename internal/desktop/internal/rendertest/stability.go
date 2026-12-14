package rendertest

import (
	"image"
	"math"
	"testing"

	"github.com/egoist/mygo/ui"
)

// RequireTextInk checks that a label on a neutral surface still paints
// contrasting text when a focused list would normally supply accent text.
func RequireTextInk(t testing.TB, tester *ui.Tester, label string, dark bool) {
	t.Helper()
	text, ok := tester.AccessByRole(ui.RoleText, label)
	if !ok {
		t.Fatalf("missing text %q", label)
	}
	frame, bounds := tester.Image(), text.Bounds
	for y := int(bounds.Y); y < int(bounds.Y+bounds.H); y++ {
		for x := int(bounds.X); x < int(bounds.X+bounds.W); x++ {
			pixel := frame.RGBAAt(x, y)
			light := int(pixel.R)+int(pixel.G)+int(pixel.B) > 3*128
			if light == dark {
				return
			}
		}
	}
	t.Errorf("text %q blends into the selected row", label)
}

// RequireSamePixels checks that a region remains visually unchanged across
// frames, for example while an unrelated operation is saving.
func RequireSamePixels(t testing.TB, before, after *image.RGBA, bounds ui.Rect, label string) {
	t.Helper()
	region := image.Rect(int(math.Floor(float64(bounds.X))), int(math.Floor(float64(bounds.Y))), int(math.Ceil(float64(bounds.X+bounds.W))), int(math.Ceil(float64(bounds.Y+bounds.H))))
	if region.Empty() || !region.In(before.Bounds()) || !region.In(after.Bounds()) {
		t.Fatalf("%s has invalid render bounds: %v", label, region)
	}
	for y := region.Min.Y; y < region.Max.Y; y++ {
		for x := region.Min.X; x < region.Max.X; x++ {
			if before.RGBAAt(x, y) != after.RGBAAt(x, y) {
				t.Errorf("%s changed appearance during an unrelated write at (%d, %d)", label, x, y)
				return
			}
		}
	}
}
