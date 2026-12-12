package widgets

import (
	"slices"
	"testing"

	"github.com/josexy/flowlens/internal/desktop/internal/rendertest"

	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/logic"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

func TestTargetTextRangesMatchFullURLColors(t *testing.T) {
	theme := nui.Light()
	origin, target := "https://example.com", "/a%2Fb?key=value&flag"
	full := URLTextRanges(origin+target, theme)
	shifted := TargetTextRanges(origin, target, theme)
	if len(shifted) == 0 || shifted[0].Start != 0 {
		t.Fatal("target ranges must start at the target", shifted)
	}
	// Every target range keeps the color of the same text in the full URL.
	for _, r := range shifted {
		i := slices.IndexFunc(full, func(f ui.TextRange) bool { return f.Start == r.Start+19 && f.End == r.End+19 })
		if i < 0 || full[i].Color != r.Color {
			t.Fatal("target range differs from the full URL", r, full)
		}
	}
	if got := TargetTextRanges(origin, "", theme); len(got) != 0 {
		t.Fatal("empty target colored", got)
	}
}

func TestFileDropRejectsMultipleFilesWithoutReplacingSelection(t *testing.T) {
	file := ui.NewSignal((*logic.RequestFileValue)(nil))
	drops := 0
	tt := rendertest.New(t, func() {
		palette := nui.App(nui.DefaultApp())
		FileDropArea(palette, func() FileDropOptions {
			return FileDropOptions{File: file.Get(), OnDrop: func(paths []string) {
				drops++
				if len(paths) == 1 {
					file.Set(&logic.RequestFileValue{Name: paths[0], Path: paths[0]})
				}
			}}
		})
	}, 600, 360)
	p := ui.Point{X: 20, Y: 30}
	tt.DragFiles(p)
	tt.DropFiles(p, "sample.txt")
	tt.Frame()
	if !tt.HasText("sample.txt") {
		t.Fatal(tt.Texts())
	}
	tt.DragFiles(p)
	tt.DropFiles(p, "wrong.txt", "other.txt")
	tt.Frame()
	if drops != 2 || file.Peek().Name != "sample.txt" || !tt.HasText("sample.txt") {
		t.Fatal("rejected drop replaced the file")
	}
}
