package widgets

import (
	"slices"
	"testing"
	"time"

	"github.com/josexy/flowlens/internal/desktop/internal/rendertest"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

type reorderFixture struct {
	state    *ui.Signal[ReorderRows]
	tester   *ui.Tester
	ids      []string
	revision string
	enabled  bool
	writes   int
	clicks   int
}

func newReorderFixture(t *testing.T) *reorderFixture {
	f := &reorderFixture{ids: []string{"a", "b", "c"}, revision: "1", enabled: true}
	f.state = ui.NewSignalFunc(ReorderRows{}, nil)
	f.publish()
	f.tester = rendertest.New(t, func() {
		nui.App(nui.DefaultApp())
		ReorderList(f.state.Get, func(id string, item ui.ListRow) {
			height := float32(44)
			if id == "b" {
				height = 80
			}
			ui.ButtonBase().Role(ui.RoleGroup).Label(id).Style(s.Width(s.Fill), s.Height(height), s.Gap(8)).
				OnClick(func() { f.clicks++ }).Children(func() { ui.Text(id) })
		}, func(ids []string) { f.ids = ids; f.writes++; f.publish() }, s.Width(280), s.Height(180))
	}, 400, 300)
	return f
}

func (f *reorderFixture) publish() {
	n := 0
	if f.enabled {
		n = len(f.ids)
	}
	f.state.Set(ReorderRows{Keys: f.ids, Revision: f.revision, Movable: n})
}

func (f *reorderFixture) start(t *testing.T) (float32, float32) {
	t.Helper()
	row, ok := f.tester.Find("a")
	if !ok {
		t.Fatal("missing row")
	}
	x, y := row.X+row.W/2, row.Y+row.H/2
	f.tester.Press(ui.Point{X: x, Y: y}, 0)
	f.tester.MoveTo(ui.Point{X: x, Y: y + 8})
	f.tester.Frame()
	return x, y
}

func TestNativeReorderUsesMeasuredRowsAndCommitsOnce(t *testing.T) {
	f := newReorderFixture(t)
	x, _ := f.start(t)
	b, _ := f.tester.Find("b")
	y := b.Y + b.H - 4
	f.tester.MoveTo(ui.Point{X: x, Y: y})
	f.tester.Frame()
	if f.writes != 0 || !slices.Equal(f.ids, []string{"a", "b", "c"}) {
		t.Fatal("drag changed data before drop")
	}
	f.tester.Release(ui.Point{X: x, Y: y})
	for range 3 {
		f.tester.Frame()
	}
	if !slices.Equal(f.ids, []string{"b", "a", "c"}) || f.writes != 1 || f.clicks != 0 {
		t.Fatalf("order %v, writes %d, clicks %d", f.ids, f.writes, f.clicks)
	}
}

func TestNativeReorderRejectsCanceledAndStaleDrags(t *testing.T) {
	for _, reason := range []string{"escape", "cancel", "outside", "revision", "order", "removed", "disabled"} {
		t.Run(reason, func(t *testing.T) {
			f := newReorderFixture(t)
			x, _ := f.start(t)
			f.tester.MoveTo(ui.Point{X: x, Y: 160})
			f.tester.Frame()
			switch reason {
			case "escape":
				f.tester.Key(0, ui.KeyEscape)
			case "cancel":
				f.tester.CancelPress()
			case "outside":
				x = 350
			case "revision":
				f.revision = "2"
			case "order":
				f.ids = []string{"c", "b", "a"}
			case "removed":
				f.ids = []string{"b", "c"}
			case "disabled":
				f.enabled = false
				f.publish()
				f.tester.Frame()
				f.enabled = true
			}
			f.publish()
			f.tester.Frame()
			before := slices.Clone(f.ids)
			f.tester.Release(ui.Point{X: x, Y: 160})
			for range 3 {
				f.tester.Frame()
			}
			if f.writes != 0 || !slices.Equal(f.ids, before) {
				t.Fatalf("%s drag saved %v", reason, f.ids)
			}
		})
	}
}

func TestNativeReorderScrollsAtTheListEdge(t *testing.T) {
	f := newReorderFixture(t)
	f.ids = []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j"}
	f.publish()
	f.tester.Frame()
	x, _ := f.start(t)
	f.tester.MoveTo(ui.Point{X: x, Y: 176})
	for range 40 {
		f.tester.Advance(time.Second / 60)
	}
	f.tester.Release(ui.Point{X: x, Y: 176})
	f.tester.Frame()
	if slices.Index(f.ids, "a") < 4 || f.writes != 1 {
		t.Fatalf("edge drag did not reach hidden rows: %v, writes %d", f.ids, f.writes)
	}
}
