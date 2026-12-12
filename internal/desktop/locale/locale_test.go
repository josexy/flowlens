package locale

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/internal/rendertest"
	"github.com/josexy/flowlens/locales"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

func TestTagMapping(t *testing.T) {
	for _, test := range []struct{ language, want string }{
		{"", ChineseTag}, {"zh", ChineseTag}, {"fr", ChineseTag}, {"en", EnglishTag},
	} {
		if got := Tag(test.language); got != test.want {
			t.Errorf("Tag(%q) = %q, want %q", test.language, got, test.want)
		}
	}
	if Normalize("") != Chinese || Normalize("en") != English {
		t.Fatal("Normalize")
	}
}

func TestMessagesAndComponentsSwitchAtRuntime(t *testing.T) {
	value := ui.NewSignal("text")
	var field *ui.TextInputElement
	mounts := 0
	tester := rendertest.New(t, func() {
		mounts++
		theme := nui.App(nui.DefaultApp())
		ui.Column().Children(func() {
			ui.Text(locales.CommonClose())
			ui.Text(func() string { return locales.CommonClose() + " (2)" })
			field = nui.Input(theme, value, nui.InputOptions{Clearable: true})
		})
	}, 400, 200)
	tester.SetLocale(Tag(""))
	tester.Key(0, ui.KeyTab)
	tester.Key(ui.Cmd, ui.KeyA)
	tester.Type("draft")
	tester.Key(ui.Shift, ui.KeyLeft)
	original := field
	for _, tc := range []struct{ lang, close, clear string }{
		{Chinese, "关闭", "清空"}, {English, "Close", "Clear"}, {Chinese, "关闭", "清空"},
	} {
		tester.SetLocale(Tag(tc.lang))
		if !tester.HasText(tc.close) || !tester.HasText(tc.close+" (2)") {
			t.Fatalf("messages in %s: %q", tc.lang, tester.Texts())
		}
		if _, found := tester.Find(tc.clear); !found {
			t.Fatalf("component text in %s: %q", tc.lang, tester.Texts())
		}
		if start, end := field.TextSelection(); field != original || mounts != 1 || value.Peek() != "draft" || start != 4 || end != 5 {
			t.Fatalf("lost selection or draft after %s: %d mounts, %q [%d,%d]", tc.lang, mounts, value.Peek(), start, end)
		}
	}
	tester.Key(ui.Cmd, ui.KeyZ)
	if value.Peek() != "text" {
		t.Fatalf("undo after switching language: %q", value.Peek())
	}
}
