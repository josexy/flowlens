package widgets

import (
	"image/color"
	"strings"
	"testing"

	"github.com/josexy/flowlens/internal/desktop/internal/rendertest"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

func TestRequiresPlainText(t *testing.T) {
	for _, test := range []struct {
		name string
		text string
		want bool
	}{
		{"short", "short\ntext", false},
		{"below long line", strings.Repeat("a", 20_000), false},
		{"line just under", strings.Repeat("a", LongLineThreshold-1) + "\nshort", false},
		{"line at threshold", strings.Repeat("a", LongLineThreshold), true},
		{"crlf not counted", strings.Repeat("a", LongLineThreshold-1) + "\r\nshort", false},
		{"document just under", strings.Repeat("a\n", LargeTextThreshold/2-1), false},
		{"document at threshold", strings.Repeat("a\n", LargeTextThreshold/2), true},
	} {
		if got := RequiresPlainText(test.text); got != test.want {
			t.Errorf("%s: got %v", test.name, got)
		}
	}
}

func TestChineseTextCountsCharacters(t *testing.T) {
	text := strings.Repeat("中", LongLineThreshold-1)
	if RequiresPlainText(text) {
		t.Fatal("characters, not bytes, set the limit")
	}
	if !RequiresPlainText(text + "中") {
		t.Fatal("at the limit")
	}
}

func codeViewTester(t testing.TB, view *CodeView) *ui.Tester {
	return rendertest.New(t, func() {
		palette := nui.App(nui.DefaultApp())
		view.Build(palette, func() ui.Font { return ui.Font{Size: 13} }).AutoFocus()
	}, 400, 300)
}

func TestCodeViewCompositionReplacesOnlyTheOriginalSelection(t *testing.T) {
	for _, end := range []string{"cancel", "commit", "clear then commit", "delayed commit"} {
		t.Run(end, func(t *testing.T) {
			const original = "a原值🙂z"
			view := NewCodeView("plaintext", false)
			view.SetText(original)
			tt := codeViewTester(t, view)
			tt.Frame()
			view.State().Select(1, len(original)-1)
			client := tt.TextInputState().Client
			client.SetMarkedText(nil, "n", ui.TextInputRange{Start: 1, End: 1})
			client.SetMarkedText(nil, "ni", ui.TextInputRange{Start: 2, End: 2})
			tt.Frame()
			if end != "commit" {
				client.SetMarkedText(nil, "", ui.TextInputRange{})
				client.UnmarkText()
			}
			if end == "delayed commit" {
				tt.Frame()
			}
			if end != "cancel" {
				client.ReplaceText(nil, "你")
				tt.Frame()
				if got := view.Text(); got != "a你z" {
					t.Fatalf("committed %q", got)
				}
				tt.Key(ui.Cmd, ui.KeyZ)
			}
			tt.Frame()
			if got := view.Text(); got != original {
				t.Fatalf("restored %q", got)
			}
		})
	}
}

func TestCodeViewFrameSurroundsTheNativeEditor(t *testing.T) {
	for _, theme := range []nui.Tokens{nui.Light(), nui.Dark()} {
		for _, readOnly := range []bool{false, true} {
			view := NewCodeView("json", readOnly)
			view.SetText(`{"sample":true}`)
			tester := rendertest.New(t, func() {
				palette := nui.App(nui.AppConfig{Light: theme, Dark: theme})
				ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(10)).Children(func() {
					view.Build(palette, func() ui.Font { return ui.Font{Size: 13} })
				})
			}, 400, 300)
			frame := tester.Image()
			border := theme.Border
			want := color.RGBA{R: border.R, G: border.G, B: border.B, A: border.A}
			for _, point := range [][2]int{
				{10, 150}, {389, 150}, {200, 10}, {200, 289},
				{10, 10}, {389, 10}, {10, 289}, {389, 289},
			} {
				if got := frame.RGBAAt(point[0], point[1]); got != want {
					t.Errorf("dark=%v readOnly=%v: border at %v is %v, want %v", theme.Dark, readOnly, point, got, want)
				}
			}
		}
	}
}

func TestLargeReadOnlyTextIsPlain(t *testing.T) {
	view := NewCodeView("json", true)
	view.SetText(`{"a":1}`)
	codeViewTester(t, view).Frame()
	if view.PlainText() || view.State().Buffer.Language() == nil {
		t.Fatal("small text should be highlighted")
	}
	view.SetText(strings.Repeat("a", LongLineThreshold))
	if !view.PlainText() || view.State().Buffer.Language() != nil || !view.State().NoFolding {
		t.Fatal("large text should be plain")
	}
	view.SetText(`{"a":1}`)
	if view.PlainText() || view.State().Buffer.Language() == nil || view.State().NoFolding {
		t.Fatal("smaller text should be highlighted again")
	}
}

func TestLargeEditableTextStaysHighlighted(t *testing.T) {
	view := NewCodeView("json", false)
	view.SetText(strings.Repeat("a", LongLineThreshold))
	if view.PlainText() || view.State().Buffer.Language() == nil {
		t.Fatal("editable text keeps its language")
	}
}

func TestAppendingCanCrossTheLimit(t *testing.T) {
	view := NewCodeView("json", true)
	view.SetText("a")
	view.AppendText(strings.Repeat("b", LongLineThreshold))
	if !view.PlainText() || !strings.HasPrefix(view.Text(), "ab") {
		t.Fatal("appended text should switch to plain")
	}
}

func TestStreamingTextKeepsItsGutter(t *testing.T) {
	for _, language := range []string{"plaintext", "http"} {
		t.Run(language, func(t *testing.T) {
			view := NewCodeView(language, true)
			view.SetText(strings.Repeat("data: first\n\n", 499))
			tt := codeViewTester(t, view)
			tt.Frame()
			left := view.State().TextX()
			for _, chunk := range []string{"data: next\n\n", strings.Repeat("x", LongLineThreshold), strings.Repeat("\n", 10000)} {
				view.AppendText(chunk)
				tt.Frame()
				if x := view.State().TextX(); left <= 0 || x != left {
					t.Fatalf("text moved from %v to %v", left, x)
				}
			}
		})
	}
}

func TestWordWrapToggles(t *testing.T) {
	view := NewCodeView("", true)
	view.SetWordWrap(true)
	if !view.WordWrap() || !view.State().SoftWrap {
		t.Fatal("wrap on")
	}
	view.SetWordWrap(false)
	if view.WordWrap() {
		t.Fatal("wrap off")
	}
}

func TestEditingReportsChanges(t *testing.T) {
	view := NewCodeView("", false)
	var got string
	calls := 0
	view.OnChange = func(text string) { got = text; calls++ }
	view.SetText("seed")
	tester := codeViewTester(t, view)
	tester.Frame()
	if calls != 0 {
		t.Fatalf("SetText reported %d changes", calls)
	}
	tester.Type("x")
	tester.Frame()
	if calls == 0 || !strings.Contains(got, "x") {
		t.Fatalf("calls %d, got %q", calls, got)
	}
}

func TestReadOnlyTextCannotBeEdited(t *testing.T) {
	view := NewCodeView("", true)
	view.SetText("seed")
	calls := 0
	view.OnChange = func(string) { calls++ }
	tester := codeViewTester(t, view)
	tester.Frame()
	tester.Type("x")
	tester.Frame()
	if view.Text() != "seed" || calls != 0 {
		t.Fatalf("text %q, calls %d", view.Text(), calls)
	}
}

func TestLanguageByID(t *testing.T) {
	for _, id := range []string{"json", "xml", "html", "javascript", "css", "python"} {
		if languageByID(id) == nil {
			t.Errorf("no language for %q", id)
		}
	}
	if languageByID("plaintext") != nil {
		t.Error("plain text has no language")
	}
}

func TestScrollingStopsAtTheLastLine(t *testing.T) {
	for _, readOnly := range []bool{true, false} {
		view := NewCodeView("text", readOnly)
		lines := make([]string, 100)
		for index := range lines {
			lines[index] = "line"
		}
		view.SetText(strings.Join(lines, "\n"))
		tester := codeViewTester(t, view)
		tester.Frame()
		for range 40 {
			tester.Scroll(ui.Point{X: 200, Y: 150}, 0, 400)
			tester.Frame()
		}
		state := view.State()
		// The last line's bottom, where it shows in the editor.
		bottom := state.LineTop(len(lines)) - state.ScrollY()
		if viewport := state.ViewportHeight(); bottom < viewport-1 || bottom > viewport+1 {
			t.Fatalf("read-only=%v: last line ends at %v in a %v-high view", readOnly, bottom, viewport)
		}
	}
}

func TestReadOnlyViewsDrawNoWhitespace(t *testing.T) {
	if got := NewCodeView("json", true).State().Whitespace; got != editor.WhitespaceNone {
		t.Fatalf("read-only whitespace %v", got)
	}
	view := NewCodeView("json", false)
	if view.State().Whitespace != editor.WhitespaceSelection {
		t.Fatal("editable views show whitespace in selections")
	}
	view.SetReadOnly(true)
	if view.State().Whitespace != editor.WhitespaceNone {
		t.Fatal("a view made read-only keeps whitespace markers")
	}
}

func TestReadOnlyReplacementKeepsOptionsAndCanRenderAgain(t *testing.T) {
	v := NewCodeView("json", true)
	v.SetWordWrap(true)
	v.SetText(`{"before":true}`)
	tester := codeViewTester(t, v)
	tester.Frame()
	v.State().Select(0, 5)
	old := v.State().Buffer
	v.SetText(`{"after":true}`)
	if v.State().Buffer == old || !v.WordWrap() || !v.State().ReadOnly || v.State().Buffer.CanUndo() {
		t.Fatal("replacement kept versions or lost options")
	}
	if v.State().SelectedText() != "" {
		t.Fatal("replacement retained the old selection")
	}
	tester.Frame()
	v.State().Select(0, 7)
	if got := v.State().SelectedText(); got != `{"after` {
		t.Fatalf("new selection %q", got)
	}
	if v.State().Buffer.Language() == nil {
		t.Fatal("replacement lost syntax language")
	}
	editable := NewCodeView("json", false)
	buffer := editable.State().Buffer
	editable.SetText(`{"editable":true}`)
	if editable.State().Buffer != buffer {
		t.Fatal("editable buffer identity changed")
	}
}

func TestCodeViewFollowsUndoRedoAndAppearanceWithoutReloadingText(t *testing.T) {
	view := NewCodeView("python", false)
	view.SetText("seed")
	var edits []string
	view.OnChange = func(value string) { edits = append(edits, value) }
	font := ui.NewSignal(ui.Font{Size: 13})
	mounts := 0
	tt := rendertest.New(t, func() {
		mounts++
		view.Build(nui.App(nui.DefaultApp()), font.Get).AutoFocus()
	}, 420, 260)
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("draft")
	view.SetText("draft")
	view.State().Select(1, 4)
	tt.SetLocale("zh-Hans")
	font.Set(ui.Font{Size: 22})
	tt.SetDark(true)
	tt.Frame()
	if mounts != 1 || view.State().Font.Size != 22 || view.State().SelectedText() != "raf" || len(edits) != 1 {
		t.Fatalf("mounts %d font %+v selection %q edits %v", mounts, view.State().Font, view.State().SelectedText(), edits)
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyZ)
	if got := strings.Join(edits, ","); got != "draft,seed,draft" {
		t.Fatalf("edit sequence %s", got)
	}
	view.SetText("external")
	view.SetWordWrap(true)
	view.SetLanguage("json")
	tt.Frame()
	if len(edits) != 3 || view.Text() != "external" || !view.WordWrap() {
		t.Fatalf("programmatic changes reported edits %v", edits)
	}
}

func TestReplaceDocumentSeparatesIdenticalEditableBuffers(t *testing.T) {
	view := NewCodeView("python", false)
	tt := codeViewTester(t, view)
	tt.Type("draft")
	view.State().Select(0, 3)
	if !view.State().Buffer.CanUndo() {
		t.Fatal("the first document has no edit to undo")
	}
	var edits []string
	view.OnChange = func(text string) { edits = append(edits, text) }
	view.ReplaceDocument("draft")
	tt.Frame()
	if view.State().Buffer.CanUndo() || view.State().SelectedText() != "" || view.State().Buffer.Language() == nil {
		t.Fatal("the new document inherited editor history or lost its language")
	}
	tt.Type("x")
	tt.Key(ui.Cmd, ui.KeyZ)
	if strings.Join(edits, ",") != "xdraft,draft" {
		t.Fatalf("unexpected edits on the new document: %q", edits)
	}
}

func TestCodeViewCompletionAndStream(t *testing.T) {
	v := NewCodeView("python", false)
	tt := codeViewTester(t, v)
	v.State().OnCompletion = func(r editor.CompletionRequest) {
		v.State().ShowCompletions(r.Offset-len(r.Prefix), []editor.Completion{{Label: "alpha"}, {Label: "alpine"}})
	}
	v.State().Refresh()
	tt.Type("al")
	if err := tt.Click("alpha"); err != nil {
		t.Fatal(err)
	}
	if v.Text() != "alpha" {
		t.Fatal(v.Text())
	}
	v.SetReadOnly(true)
	v.SetText("part")
	v.State().Select(1, 3)
	v.AppendText(" two")
	tt.Frame()
	if v.Text() != "part two" || v.State().SelectedText() != "ar" || v.State().Buffer.CanUndo() {
		t.Fatal("stream replaced selection or created undo history")
	}
}
