package widgets

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

func TestTargetTextRangesMatchFullURLColors(t *testing.T) {
	theme := nui.Theme{}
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
