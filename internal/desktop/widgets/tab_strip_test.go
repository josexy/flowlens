package widgets

import (
	"image/color"
	"strconv"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/internal/rendertest"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

func sameColor(got color.RGBA, want s.Color) bool {
	d := func(a, b uint8) int {
		if a > b {
			return int(a - b)
		}
		return int(b - a)
	}
	return d(got.R, want.R) <= 3 && d(got.G, want.G) <= 3 && d(got.B, want.B) <= 3
}

func TestTabStripBorderSpansWidth(t *testing.T) {
	config := nui.DefaultApp()
	value := ui.NewSignal("a")
	var theme nui.Theme
	tester := rendertest.New(t, func() {
		theme = nui.App(config)
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			TabStrip(theme, value, []nui.TabItem{{ID: "a", Label: "Alpha"}, {ID: "b", Label: "Beta"}}, TabStripOptions{Label: func() string { return "tabs" }, PaddingX: 10, Trailing: func() { ui.Text("chip") }})
		})
	}, 600, 200)
	tester.Frame()
	tester.Frame()
	strip, ok := tester.Find("tab-strip")
	if !ok || strip.W != 600 {
		t.Fatalf("strip %v", strip)
	}
	beta, _ := tester.Find("Beta")
	chip, _ := tester.Find("chip")
	if chip.X+chip.W < 580 || chip.X < beta.X+beta.W {
		t.Fatalf("chip at %v is not at the end", chip)
	}
	y := int(strip.Y + strip.H - 1)
	image := tester.Image()
	for _, x := range []int{2, int(beta.X+beta.W) + 40, 300, 597} {
		if got := image.RGBAAt(x, y); !sameColor(got, theme.Peek().Border) {
			t.Fatalf("pixel at x=%d on the strip's bottom is %v, want the border %v", x, got, theme.Peek().Border)
		}
	}
	alpha, _ := tester.Find("Alpha")
	if got := image.RGBAAt(int(alpha.X+alpha.W/2), y); !sameColor(got, theme.Peek().Primary) {
		t.Fatalf("active tab underline pixel %v, want primary %v", got, theme.Peek().Primary)
	}
}

type wheelProbe struct {
	items int
	strip *ui.ScrollState
	page  *ui.ScrollState
}

func wheelView(p *wheelProbe) func() {
	p.strip, p.page = ui.NewScrollState(), ui.NewScrollState()
	return func() {
		ui.ScrollView().Key("page").TrackScroll(p.page).Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			ui.Column().Style(s.Width(s.Fill)).Children(func() {
				strip := ui.ScrollView().Style(s.Direction(s.Horizontal), s.Overflow(s.ScrollX), s.Width(s.Fill), s.Height(40)).Key("strip").Scrollbars(false)
				HorizontalWheel(strip, p.strip).Children(func() {
					ui.Row().Style(s.Height(s.Fill)).Children(func() {
						for index := range p.items {
							ui.Box().Key(index).Style(s.Width(100), s.Height(s.Fill), s.NoShrink(true)).Children(func() { ui.Text("tab " + strconv.Itoa(index)) })
						}
					})
				})

				ui.Box().Style(s.Width(s.Fill), s.Height(2000))
			})
		})
	}
}

func TestVerticalWheelScrollsOverflowingStrip(t *testing.T) {
	p := &wheelProbe{items: 20}
	tester := rendertest.New(t, wheelView(p), 400, 300)
	tester.Frame()
	tester.Frame()
	if p.strip.MaxX() <= 0 {
		t.Fatalf("strip does not overflow: %+v", p.strip)
	}
	tester.Wheel(ui.Point{X: 200, Y: 20}, 0, 120, false, 0)
	tester.Frame()
	if p.strip.X() != 120 || p.page.Y() != 0 {
		t.Fatalf("strip x = %v, page y = %v", p.strip.X(), p.page.Y())
	}
	tester.Wheel(ui.Point{X: 200, Y: 20}, 0, -60, false, 0)
	tester.Frame()
	if p.strip.X() != 60 {
		t.Fatalf("strip x = %v after scrolling back", p.strip.X())
	}
}

func TestCtrlWheelDoesNotScrollStrip(t *testing.T) {
	p := &wheelProbe{items: 20}
	tester := rendertest.New(t, wheelView(p), 400, 300)
	tester.Frame()
	tester.Frame()
	tester.Wheel(ui.Point{X: 200, Y: 20}, 0, 120, false, ui.Ctrl)
	tester.Frame()
	if p.strip.X() != 0 {
		t.Fatalf("strip x = %v with Ctrl", p.strip.X())
	}
}

func TestWheelPassesOnWhenStripDoesNotOverflow(t *testing.T) {
	p := &wheelProbe{items: 2}
	tester := rendertest.New(t, wheelView(p), 400, 300)
	tester.Frame()
	tester.Frame()
	tester.Scroll(ui.Point{X: 200, Y: 20}, 0, 120)
	tester.Frame()
	if p.strip.X() != 0 || p.page.Y() == 0 {
		t.Fatalf("strip x = %v, page y = %v; want the page to scroll", p.strip.X(), p.page.Y())
	}
}

func TestWheelPassesOnAtStripEnd(t *testing.T) {
	p := &wheelProbe{items: 20}
	tester := rendertest.New(t, wheelView(p), 400, 300)
	tester.Frame()
	tester.Frame()
	p.strip.ScrollTo(p.strip.MaxX(), 0)
	tester.Frame()
	tester.Scroll(ui.Point{X: 200, Y: 20}, 0, 120)
	tester.Frame()
	if p.page.Y() == 0 {
		t.Fatal("wheel at the strip's end did not reach the page")
	}
}

func TestPillTabsKeepIdentityAndCorrectMissingChoices(t *testing.T) {
	value := ui.NewSignal("b")
	items := ui.NewSignalFunc([]nui.TabItem{{ID: "a", Label: "Alpha"}, {ID: "b", Label: "Beta"}}, nil)
	tt := rendertest.New(t, func() {
		PillTabs(nui.App(nui.DefaultApp()), value, items, func() string { return "Mode" })
	}, 400, 200)
	items.Set([]nui.TabItem{{ID: "b", Label: "B"}, {ID: "a", Label: "A"}})
	tt.Frame()
	if value.Peek() != "b" {
		t.Fatal("reorder changed selection")
	}
	if err := tt.Click("A"); err != nil {
		t.Fatal(err)
	}
	if value.Peek() != "a" {
		t.Fatal(value.Peek())
	}
	items.Set([]nui.TabItem{{ID: "b", Label: "B"}})
	tt.Frame()
	if value.Peek() != "b" {
		t.Fatal("missing choice not reconciled")
	}
}
