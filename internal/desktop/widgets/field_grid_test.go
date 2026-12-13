package widgets

import (
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/internal/rendertest"
	"github.com/josexy/flowlens/internal/desktop/logic"
	apptheme "github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

type gridProbe struct {
	rows    []KeyValue
	trailed *ui.Signal[bool]
	changed *ui.Signal[int]
	tester  *ui.Tester
}

func newGridProbe(t *testing.T, rows []KeyValue, width int) *gridProbe {
	t.Helper()
	p := &gridProbe{rows: rows, trailed: ui.NewSignal(false), changed: ui.NewSignal(0)}
	config := nui.DefaultApp()
	p.tester = rendertest.New(t, func() {
		theme := nui.App(config)
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(10)).Children(func() {
			FieldGrid(theme, func() []KeyValue { p.changed.Get(); return p.rows }, FieldGridOptions{Label: "fields", ValueTrailing: func(row int) {
				ui.Show(p.trailed, func() {
					nui.Button(theme, "more", nui.ButtonOptions{Size: nui.XS})
				})
			}})
			ui.Text("outside")
		})
	}, float32(width), 500)
	p.tester.Frame()
	p.tester.Frame()
	return p
}

func (p *gridProbe) rect(t *testing.T, text string) ui.Rect {
	t.Helper()
	rect, ok := p.tester.Find(text)
	if !ok {
		t.Fatalf("no %q in %v", text, p.tester.Texts())
	}
	return rect
}

func (p *gridProbe) click(t *testing.T, text string) {
	t.Helper()
	rect := p.rect(t, text)
	p.tester.ClickAt(ui.Point{X: rect.X + 4, Y: rect.Y + rect.H/2})
	p.tester.Frame()
	p.tester.Frame()
}

func TestFieldGridKeepsOrderDuplicatesCaseAndEmpty(t *testing.T) {
	rows := []KeyValue{{"Set-Cookie", "a=1"}, {"set-cookie", "b=2"}, {"X-Empty", ""}, {"Set-Cookie", "a=1"}}
	p := newGridProbe(t, rows, 800)
	var keys []string
	for _, text := range p.tester.Texts() {
		switch text {
		case "Set-Cookie", "set-cookie", "X-Empty":
			keys = append(keys, text)
		}
	}
	// Tester.Texts reports matching labels and their visible text once.
	want := []string{"Set-Cookie", "set-cookie", "X-Empty", "Set-Cookie"}
	for _, name := range want {
		if _, ok := p.tester.AccessNamed(name); !ok {
			t.Fatalf("missing accessible name %q", name)
		}
	}
	if strings.Join(keys, ",") != strings.Join(want, ",") {
		t.Fatalf("names %v, want %v", keys, want)
	}
	first, second := p.rect(t, "a=1"), p.rect(t, "b=2")
	if second.Y <= first.Y {
		t.Fatal("rows out of order")
	}
}

func TestFieldGridRowsStayOneLine(t *testing.T) {
	long := strings.Repeat("Mozilla/5.0 (Windows NT 10.0; Win64; x64) ", 8)
	p := newGridProbe(t, []KeyValue{{"accept", "*/*"}, {"user-agent", long}, {"host", "a.test"}}, 700)
	// The first row also carries the grid's top border.
	accept, agent, host := p.rect(t, "accept"), p.rect(t, "user-agent"), p.rect(t, "host")
	if host.Y-agent.Y != FieldGridRowHeight || agent.Y-accept.Y > FieldGridRowHeight || agent.H != host.H {
		t.Fatalf("rows %v, %v, %v; want one-line rows %v apart", accept, agent, host, FieldGridRowHeight)
	}
}

func TestFieldGridClickOpensReadOnlyEditor(t *testing.T) {
	long := strings.Repeat("abcdefghij ", 40)
	p := newGridProbe(t, []KeyValue{{"accept", "*/*"}, {"user-agent", long}, {"host", "a.test"}}, 700)
	before := p.rect(t, "host")
	p.click(t, "user-agent")
	p.click(t, long)
	editor, ok := p.tester.AccessNamed("cell-editor")
	if !ok {
		t.Fatal("no cell editor")
	}
	if editor.Bounds.H <= FieldGridRowHeight {
		t.Fatalf("editor %v does not grow past the row", editor.Bounds)
	}
	if !p.tester.Focused("cell-editor") {
		t.Fatal("editor has no focus")
	}
	if after := p.rect(t, "host"); after.Y != before.Y {
		t.Fatalf("rows moved from %v to %v", before.Y, after.Y)
	}
	// The whole value is selected: copying gives it back.
	p.tester.Key(ui.Cmd, ui.KeyC)
	p.tester.Frame()
	if p.tester.Clipboard() != long {
		t.Fatalf("copied %q", p.tester.Clipboard())
	}
	// Typing changes nothing.
	p.tester.Type("x")
	p.tester.Frame()
	if p.rows[1].Value != long {
		t.Fatal("read-only value changed")
	}
	// Clicking elsewhere closes it.
	p.click(t, "outside")
	if _, ok := p.tester.AccessNamed("cell-editor"); ok {
		t.Fatal("editor stays open after losing the focus")
	}
}

func TestFieldGridEditorAlignsWithCellBorder(t *testing.T) {
	p := newGridProbe(t, []KeyValue{{":method", "GET"}, {":authority", "www.example.com"}}, 700)
	list, ok := p.tester.AccessNamed("fields")
	if !ok {
		t.Fatal("missing grid list")
	}
	for _, tc := range []struct {
		name      string
		rowName   string
		clickText string
		value     bool
	}{
		{name: "row0-name", rowName: ":method", clickText: ":method", value: false},
		{name: "row0-value", rowName: ":method", clickText: "GET", value: true},
		{name: "row1-name", rowName: ":authority", clickText: ":authority", value: false},
		{name: "row1-value", rowName: ":authority", clickText: "www.example.com", value: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			nameCell, ok := p.tester.AccessNamed(tc.rowName)
			if !ok {
				t.Fatalf("missing name cell %q", tc.rowName)
			}
			p.click(t, tc.clickText)
			editor, ok := p.tester.AccessNamed("cell-editor")
			if !ok {
				t.Fatal("no cell editor")
			}
			wantX := nameCell.Bounds.X - 1
			wantW := nameCell.Bounds.W + 1
			if tc.value {
				wantX = nameCell.Bounds.X + nameCell.Bounds.W - 1
				wantW = list.Bounds.X + list.Bounds.W - wantX
			}
			want := ui.Rect{X: wantX, Y: nameCell.Bounds.Y - 1, W: wantW, H: nameCell.Bounds.H + 2}
			if editor.Bounds != want {
				t.Fatalf("editor bounds = %v, want flush cell border %v", editor.Bounds, want)
			}
		})
	}
}

func TestFieldGridEditorClosesWhenRowChanges(t *testing.T) {
	p := newGridProbe(t, []KeyValue{{"accept", "*/*"}}, 700)
	p.click(t, "*/*")
	if _, ok := p.tester.AccessNamed("cell-editor"); !ok {
		t.Fatal("no editor")
	}
	p.rows = []KeyValue{{"accept", "text/html"}}
	p.changed.Notify()
	p.tester.Frame()
	p.tester.Frame()
	if _, ok := p.tester.AccessNamed("cell-editor"); ok {
		t.Fatal("editor outlived its row's data")
	}
}

func TestRenderGridEditorTypography(t *testing.T) {
	const text = "Mozilla/5.0 (Windows NT 10.0)"
	for _, mode := range []string{"editable", "read-only"} {
		t.Run(mode, func(t *testing.T) {
			var tester *ui.Tester
			if mode == "editable" {
				tester = newEditProbe(t, []gridRow{{true, "user-agent", text}, {true, "other", text}}).tester
			} else {
				tester = newGridProbe(t, []KeyValue{{"user-agent", text}, {"other", text}}, 650).tester
			}
			for _, scale := range []float32{1, 1.25, 1.5, 2} {
				tester.SetScale(scale)
				tester.MoveTo(ui.Point{X: 1, Y: 1})
				tester.Frame()
				label, ok := tester.Find(text)
				if !ok {
					t.Fatal("missing value")
				}
				before := tester.Image()
				tester.ClickAt(label.Center())
				tester.Key(0, ui.KeyEnd)
				tester.MoveTo(ui.Point{X: 1, Y: 1})
				tester.Frame()
				if !tester.Focused("cell-editor") {
					t.Fatal("missing active editor")
				}
				// Compare the same glyphs, excluding the caret at the end.
				bounds := ui.Rect{X: label.X * scale, Y: label.Y * scale, W: 120 * scale, H: label.H * scale}
				rendertest.RequireSamePixels(t, before, tester.Image(), bounds, "grid text")
				if scale == 1.5 {
					rendertest.Shoot(t, tester, "grid-typography-"+mode)
				}
				tester.Key(0, ui.KeyEscape)
			}
		})
	}
}

func TestFieldGridResizeStaysWithinLimits(t *testing.T) {
	p := newGridProbe(t, []KeyValue{{"accept", "*/*"}, {"host", "a.test"}}, 700)
	handle := p.rect(t, "resize-name-column")
	value := p.rect(t, "*/*")
	drag := func(dx float32) {
		x, y := handle.X+handle.W/2, handle.Y+handle.H/2
		p.tester.Press(ui.Point{X: x, Y: y}, 0)
		p.tester.Frame()
		for step := float32(1); step <= 5; step++ {
			p.tester.MoveTo(ui.Point{X: x + dx*step/5, Y: y})
			p.tester.Frame()
		}
		p.tester.Release(ui.Point{X: x + dx, Y: y})
		p.tester.Frame()
		p.tester.Frame()
		handle = p.rect(t, "resize-name-column")
	}
	drag(-100)
	moved := p.rect(t, "*/*")
	if moved.X >= value.X || value.X-moved.X < 90 {
		t.Fatalf("value moved from %v to %v", value.X, moved.X)
	}
	// Both rows follow.
	if a, b := p.rect(t, "*/*"), p.rect(t, "a.test"); a.X != b.X {
		t.Fatalf("rows split at %v and %v", a.X, b.X)
	}
	drag(-1000)
	accept := p.rect(t, "accept")
	if got := p.rect(t, "*/*").X - accept.X; got < FieldGridNameMinWidth-1 {
		t.Fatalf("name column %v narrower than %v", got, FieldGridNameMinWidth)
	}
	drag(2000)
	if right := p.rect(t, "*/*").X; right > 700-10-FieldGridValueMinWidth+fieldGridCellPaddingX+1 {
		t.Fatalf("value column starts at %v, leaving less than %v", right, FieldGridValueMinWidth)
	}
}

func TestFieldGridTrailingDoesNotOpenEditor(t *testing.T) {
	p := newGridProbe(t, []KeyValue{{"set-cookie", "a=1"}}, 700)
	p.trailed.Set(true)
	p.tester.Frame()
	p.click(t, "more")
	if _, ok := p.tester.AccessNamed("cell-editor"); ok {
		t.Fatal("trailing control opened the editor")
	}
}

func TestFieldGridBuildsOnlyVisibleRows(t *testing.T) {
	rows := make([]KeyValue, 2000)
	for index := range rows {
		rows[index] = KeyValue{"name", "value"}
	}
	p := newGridProbe(t, rows, 700)
	count := 0
	for _, text := range p.tester.Texts() {
		if text == "value" {
			count++
		}
	}
	if count == 0 || count > 40 {
		t.Fatalf("built %d rows of 2000", count)
	}
}

// The columns are laid out in the frame that builds the grid, without
// waiting for a frame to measure it, and keep their proportion as the grid
// is resized.
func TestFieldGridColumnsFollowTheWidthAtOnce(t *testing.T) {
	config := nui.DefaultApp()
	rows := []KeyValue{{"content-type", "text/html"}, {"accept", "*/*"}}
	tester := rendertest.New(t, func() {
		theme := nui.App(config)
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(10)).Children(func() {
			FieldGrid(theme, func() []KeyValue { return rows }, FieldGridOptions{Label: "fields"})
		})
	}, 700, 400)
	tester.Frame()
	nameColumn := func() (name, value ui.Rect) {
		t.Helper()
		n, ok := tester.AccessNamed("content-type")
		v, found := tester.Find("text/html")
		if !ok || !found {
			t.Fatalf("no row in %v", tester.Texts())
		}
		return n.Bounds, v
	}
	// One frame: the name takes half of the 678 px inside the borders.
	name, value := nameColumn()
	if name.W < 330 || name.W > 348 || value.X < name.X+name.W {
		t.Fatalf("first frame: name %v, value %v", name, value)
	}
	tester.Resize(1100, 400)
	tester.Frame()
	if name, _ = nameColumn(); name.W < 530 || name.W > 548 {
		t.Fatalf("after widening: name %v", name)
	}
	// Narrow: the name keeps its minimum and the value its own.
	tester.Resize(340, 400)
	tester.Frame()
	if name, value = nameColumn(); name.W < FieldGridNameMinWidth-1 || name.W > 340-20-2-FieldGridValueMinWidth+1 || value.X < name.X+name.W {
		t.Fatalf("narrow: name %v, value %v", name, value)
	}
}

func TestFieldGridsLeaveRoomForLargeText(t *testing.T) {
	for _, editable := range []bool{false, true} {
		rows := []KeyValue{{"Accept", "first value"}, {"Host", "second value"}}
		enabled := []bool{true, true}
		tester := rendertest.New(t, func() {
			palette := apptheme.Begin(func() nui.AppConfig { return apptheme.Resolve(apptheme.Appearance{AppFontSize: 24}).Config })
			if editable {
				EditableGrid(palette, func() EditableGridOptions {
					return EditableGridOptions{
						Rows:    len(rows),
						Enabled: func(i int) *bool { return &enabled[i] },
						Key:     func(i int) *string { return &rows[i].Key },
						Value:   func(i int) *string { return &rows[i].Value },
					}
				})
			} else {
				FieldGrid(palette, func() []KeyValue { return rows }, FieldGridOptions{})
			}
		}, 900, 500)
		for range 3 {
			tester.Frame()
		}
		first, ok := tester.Find("first value")
		second, found := tester.Find("second value")
		if !ok || !found || first.H < 30 || second.Y-first.Y < first.H+10 {
			t.Fatalf("editable %v: clipped or crowded text: %+v, %+v", editable, first, second)
		}
	}
}

func TestFieldGridValueOpenRunsInsteadOfEditor(t *testing.T) {
	rows := []KeyValue{{"avatar", "me.png · image/png · 24 KB"}, {"title", "Hello"}}
	opened := 0
	config := nui.DefaultApp()
	tester := rendertest.New(t, func() {
		theme := nui.App(config)
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(10)).Children(func() {
			FieldGrid(theme, func() []KeyValue { return rows }, FieldGridOptions{Label: "fields", ValueOpen: func(row int) *FieldGridOpen {
				if row != 0 {
					return nil
				}
				return &FieldGridOpen{Icon: lucide.Image(), Label: "Open avatar", Run: func() { opened++ }}
			}})
		})
	}, 700, 400)
	tester.Frame()
	tester.Frame()
	cell, ok := tester.AccessNamed("Open avatar")
	if !ok {
		t.Fatal("the openable value has no accessible label")
	}
	x, y := cell.Bounds.X+cell.Bounds.W/2, cell.Bounds.Y+cell.Bounds.H/2
	tester.MoveTo(ui.Point{X: x, Y: y})
	tester.Frame()
	if tester.Cursor() != s.CursorPointer {
		t.Fatalf("cursor %v over an openable value", tester.Cursor())
	}
	tester.ClickAt(ui.Point{X: x, Y: y})
	tester.Frame()
	tester.Frame()
	if opened != 1 {
		t.Fatalf("opened %d times", opened)
	}
	if _, ok := tester.AccessNamed("cell-editor"); ok {
		t.Fatal("an openable value opened the editor")
	}
	// The name of the same row still opens the editor.
	name, _ := tester.Find("avatar")
	tester.ClickAt(ui.Point{X: name.X + 4, Y: name.Y + name.H/2})
	tester.Frame()
	tester.Frame()
	if _, ok := tester.AccessNamed("cell-editor"); !ok {
		t.Fatal("the name of an openable row did not open the editor")
	}
	// A row without an action keeps its editor and text cursor.
	hello, _ := tester.Find("Hello")
	tester.MoveTo(ui.Point{X: hello.X + 4, Y: hello.Y + hello.H/2})
	tester.Frame()
	if tester.Cursor() != s.CursorText {
		t.Fatalf("cursor %v over a plain value", tester.Cursor())
	}
	tester.ClickAt(ui.Point{X: hello.X + 4, Y: hello.Y + hello.H/2})
	tester.Frame()
	tester.Frame()
	if _, ok := tester.AccessNamed("cell-editor"); !ok || opened != 1 {
		t.Fatal("a plain value did not open the editor")
	}
}

func TestFieldGridBoundsLabelsButNotTheEditor(t *testing.T) {
	long := strings.Repeat("界", 2000)
	p := newGridProbe(t, []KeyValue{{"comment", long}}, 700)
	shaped := ""
	for _, text := range p.tester.Texts() {
		if strings.HasPrefix(text, "界") {
			shaped = text
		}
	}
	if shaped == "" || len(shaped) > 1024 || !strings.HasSuffix(shaped, "…") {
		t.Fatalf("cell label of %d bytes", len(shaped))
	}
	rect := p.rect(t, shaped)
	p.tester.ClickAt(ui.Point{X: rect.X + 4, Y: rect.Y + rect.H/2})
	p.tester.Frame()
	p.tester.Frame()
	p.tester.Key(ui.Cmd, ui.KeyC)
	p.tester.Frame()
	if p.tester.Clipboard() != long {
		t.Fatalf("the editor holds %d bytes, want the whole %d", len(p.tester.Clipboard()), len(long))
	}
}

// TestFieldGridEditorOpensLongSingleLine measures opening the read-only
// editor on an unbroken 8 KiB value, the Form view's inline limit. Line
// breaking such a token grows quadratically with its length (64 KiB took
// about 10 s), which is why the limit is 8 KiB.
func TestFieldGridEditorOpensLongSingleLine(t *testing.T) {
	long := strings.Repeat("abcdefghijklmnop", 8*1024/16)
	p := newGridProbe(t, []KeyValue{{"token", long}, {"next", "x"}}, 900)
	rect := p.rect(t, logic.PreviewPrefix(long, fieldGridLabelBytes))
	start := time.Now()
	p.tester.ClickAt(ui.Point{X: rect.X + 4, Y: rect.Y + rect.H/2})
	p.tester.Frame()
	p.tester.Frame()
	opened := time.Since(start)
	if _, ok := p.tester.AccessNamed("cell-editor"); !ok {
		t.Fatal("no editor")
	}
	start = time.Now()
	const frames = 10
	for range frames {
		p.tester.Frame()
	}
	perFrame := time.Since(start) / frames
	t.Logf("8 KiB one-line value: editor opened in %v (2 frames), then %v per frame", opened, perFrame)
	// Generous bounds for slow machines; the regression this guards against
	// takes seconds.
	if opened > 3*time.Second || perFrame > 500*time.Millisecond {
		t.Fatalf("editor is not responsive: opened in %v, %v per frame", opened, perFrame)
	}
	p.tester.Key(ui.Cmd, ui.KeyC)
	p.tester.Frame()
	if p.tester.Clipboard() != long {
		t.Fatal("the editor does not hold the whole value")
	}
}
