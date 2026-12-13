package widgets

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/josexy/flowlens/internal/desktop/internal/rendertest"

	"github.com/egoist/mygo/ui"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

func TestKeyValueTableKeepsOrderDuplicatesAndCase(t *testing.T) {
	rows := []KeyValue{{"Set-Cookie", "a=1"}, {"set-cookie", "b=2"}, {"X-Empty", ""}, {"Set-Cookie", "c=3"}}
	config := nui.DefaultApp()
	tester := rendertest.New(t, func() {
		theme := nui.App(config)
		KeyValueTable(theme, rows)
	}, 600, 300)
	var got []string
	for _, text := range tester.Texts() {
		if text != "" {
			got = append(got, text)
		}
	}
	want := []string{"Set-Cookie", "a=1", "set-cookie", "b=2", "X-Empty", "Set-Cookie", "c=3"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

type fakeLoads struct {
	calls    []string
	finishes map[string]func(int, bool)
}

func newFakeLoads() *fakeLoads { return &fakeLoads{finishes: map[string]func(int, bool){}} }

func (f *fakeLoads) load(key string, finish func(int, bool)) {
	f.calls = append(f.calls, key)
	f.finishes[key] = finish
}

func TestMissingIconIsRetriedAfterADelayAndThenAvailable(t *testing.T) {
	loads := newFakeLoads()
	cache := NewIconCache(256, loads.load)
	now := time.Unix(1000, 0)
	cache.now = func() time.Time { return now }

	if _, ok := cache.Get("a"); ok {
		t.Fatal("unexpected hit")
	}
	loads.finishes["a"](0, false)
	cache.Get("a")
	if len(loads.calls) != 1 {
		t.Fatalf("retried immediately: %v", loads.calls)
	}
	now = now.Add(iconRetryDelay)
	cache.Get("a")
	if len(loads.calls) != 2 {
		t.Fatalf("not retried: %v", loads.calls)
	}
	loads.finishes["a"](7, true)
	if got, ok := cache.Get("a"); !ok || got != 7 {
		t.Fatalf("got %d, %v", got, ok)
	}
}

func TestConcurrentGetsMergeIntoOneLoad(t *testing.T) {
	loads := newFakeLoads()
	cache := NewIconCache(256, loads.load)
	cache.Get("a")
	cache.Get("a")
	cache.Get("a")
	if len(loads.calls) != 1 {
		t.Fatalf("loads: %v", loads.calls)
	}
}

func TestLeastRecentlyUsedIconIsEvicted(t *testing.T) {
	loads := newFakeLoads()
	cache := NewIconCache(2, loads.load)
	for _, key := range []string{"a", "b"} {
		cache.Get(key)
		loads.finishes[key](1, true)
	}
	cache.Get("a") // b is now the oldest
	cache.Get("c")
	loads.finishes["c"](1, true)
	if cache.Len() != 2 {
		t.Fatalf("len %d", cache.Len())
	}
	if _, ok := cache.Get("a"); !ok {
		t.Fatal("recently used icon evicted")
	}
	if cache.index("b") >= 0 {
		t.Fatal("oldest icon kept")
	}
}

func TestCacheNeverExceedsItsSize(t *testing.T) {
	loads := newFakeLoads()
	cache := NewIconCache(processIconCacheSize, loads.load)
	for i := range processIconCacheSize + 10 {
		key := fmt.Sprint(i)
		cache.Get(key)
		loads.finishes[key](i, true)
	}
	if cache.Len() != processIconCacheSize {
		t.Fatalf("len %d", cache.Len())
	}
}

func TestClearDiscardsRunningLoads(t *testing.T) {
	loads := newFakeLoads()
	cache := NewIconCache(256, loads.load)
	cache.Get("a")
	finish := loads.finishes["a"]
	cache.Clear()
	finish(1, true)
	if cache.Len() != 0 {
		t.Fatal("stale load stored after Clear")
	}
	cache.Get("a")
	if len(loads.calls) != 2 {
		t.Fatalf("loads: %v", loads.calls)
	}
}

func TestDeleteForcesReload(t *testing.T) {
	loads := newFakeLoads()
	cache := NewIconCache(256, loads.load)
	cache.Get("a")
	loads.finishes["a"](1, true)
	cache.Delete("a")
	if _, ok := cache.Get("a"); ok {
		t.Fatal("deleted icon returned")
	}
	if len(loads.calls) != 2 {
		t.Fatalf("loads: %v", loads.calls)
	}
}

func TestInvalidProcessIconKeysAreNotLoaded(t *testing.T) {
	icons := &ProcessIcons{cache: NewIconCache(1, func(string, func(*ui.Bitmap, bool)) { t.Fatal("loaded an invalid key") })}
	if icons.Bitmap("not-a-key") != nil {
		t.Fatal("unexpected bitmap")
	}
}

func TestTableDividerFollowsNativeHeaderAtDifferentTextSizes(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, fontSize := range []float32{14, 21} {
			t.Run(fmt.Sprintf("dark=%v/font=%v", dark, fontSize), func(t *testing.T) {
				config := nui.DefaultApp()
				palette := config.Resolve(dark, ui.Preferences{})
				palette.FontSize, palette.Density = fontSize, 0.8
				tester := rendertest.New(t, func() {
					nui.App(config)
					Table(nui.Fixed(palette), []string{"first row", "second row"}, func(row string) string { return row }, []nui.TableColumn[string]{{ID: "value", Title: "Value", Value: func(row string) string { return row }}}, func() nui.TableOptions { return nui.TableOptions{Label: "Records"} })
				}, 400, 200)
				for _, scale := range []float32{1, 1.25, 1.5, 2} {
					tester.SetScale(scale)
					for _, zoom := range []float32{1, 1.19} {
						tester.SetZoom(zoom)
						header, ok := tester.AccessByRole(ui.RoleColumnHeader, "Value")
						if !ok {
							t.Fatal("missing header")
						}
						first, firstOK := tester.Find("first row")
						second, secondOK := tester.Find("second row")
						if !firstOK || !secondOK || first.H < (fontSize*1.5+4)*zoom || second.Y < first.Y+first.H-0.01 {
							t.Fatalf("scale=%v zoom=%v: clipped or crowded rows: %v, %v", scale, zoom, first, second)
						}
						x := int((header.Bounds.X + header.Bounds.W/2) * scale)
						y := int(math.Round(float64((header.Bounds.Y + header.Bounds.H) * scale)))
						frame := tester.Image()
						border := palette.Border
						line := color.RGBA{R: border.R, G: border.G, B: border.B, A: border.A}
						if frame.RGBAAt(x, y) != line || frame.RGBAAt(x, y-1) == line || frame.RGBAAt(x, y+1) == line {
							t.Fatalf("scale=%v zoom=%v: divider is not exactly one physical pixel at y=%d", scale, zoom, y)
						}
					}
				}
			})
		}
	}
}

func TestTableBindsKeysAndVisibleCellDataIndependently(t *testing.T) {
	const high = uint64(1<<63) + 19
	items, content := ui.NewSignalFunc([]uint64{high, 2}, nil), ui.NewSignal("initial")
	selected, active := ui.NewSet[uint64](), ui.NewSignal(uint64(0))
	sort := ui.NewSignal(ui.SortOrder{})
	layout := ui.NewSignalFunc(ui.TableLayout{}, ui.TableLayout.Equal)
	created, scanned := 0, 0
	tt := rendertest.New(t, func() {
		Table(nui.App(nui.DefaultApp()), items, func(id uint64) uint64 { scanned++; return id }, []nui.TableColumn[uint64]{
			{ID: "name", Title: "Name", Sortable: nui.Set(true), Cell: func(id uint64) {
				created++
				if id == high {
					ui.Text(content)
				} else {
					ui.Text("second")
				}
			}},
		}, func() nui.KeyedTableOptions[uint64] {
			return nui.KeyedTableOptions[uint64]{
				Label: "Records", Selected: selected, Active: active, Sort: sort, Columns: layout, ManualSorting: true, EmptyText: "No records",
			}
		})
	}, 450, 260)
	if err := tt.Click("initial"); err != nil {
		t.Fatal(err)
	}
	if !selected.PeekHas(high) || active.Peek() != high {
		t.Fatal("numeric key was narrowed or lost")
	}
	tt.Frame()
	before, keys := created, scanned
	content.Set("changed")
	tt.Frame()
	if !tt.HasText("changed") || tt.HasText("initial") || created != before || scanned-keys >= len(items.Peek()) {
		t.Fatalf("stale cell or resubmitted order: %d builds, %d scans, %v", created-before, scanned-keys, tt.Texts())
	}
	if err := tt.Click("Name"); err != nil {
		t.Fatal(err)
	}
	if sort.Peek().Column != "name" {
		t.Fatal(sort.Peek())
	}
	items.Set(nil)
	selected.Clear()
	active.Set(0)
	tt.Frame()
	if !tt.HasText("No records") || tt.HasText("changed") {
		t.Fatal(tt.Texts())
	}
}

func TestRenderActionTableFrameAndHover(t *testing.T) {
	var theme nui.Theme
	tt := rendertest.New(t, func() {
		theme = nui.App(nui.DefaultApp())
		ActionTable(theme, []string{"alpha", "beta"}, func(row string) string { return row },
			[]nui.TableColumn[string]{
				{ID: "name", Title: "Name", Width: 120, Value: func(row string) string { return row }},
				{ID: "detail", Title: "Detail", Value: func(row string) string { return "Details for " + row }},
			}, func() nui.TableOptions { return nui.TableOptions{Label: "Rows"} }, func(string) {})
	}, 400, 160)
	for _, dark := range []bool{false, true} {
		tt.SetDark(dark)
		rendertest.SettleTheme(tt)
		tk := theme.Peek()
		for _, scale := range []float32{1, 1.25, 1.5, 2} {
			tt.SetScale(scale)
			first, ok := tt.Find("alpha")
			if !ok {
				t.Fatal("missing first row")
			}
			// The surrounding pane owns the border. Hover in the first column
			// and sample the second to check that the whole row responds.
			tt.MoveTo(ui.Point{X: 20, Y: first.Center().Y})
			frame := tt.Image()
			x, y := frame.Bounds().Dx()*3/4, int(first.Center().Y*scale)
			if got := frame.RGBAAt(x, 0); !sameColor(got, tk.Background) {
				t.Errorf("dark=%v scale=%v: extra table frame %v, want %v", dark, scale, got, tk.Background)
			}
			if got := frame.RGBAAt(x, y); !sameColor(got, tk.Elevated) {
				t.Errorf("dark=%v scale=%v: hovered row %v, want %v", dark, scale, got, tk.Elevated)
			}
			if scale == 1.5 {
				rendertest.Shoot(t, tt, fmt.Sprintf("action-table-hover-dark-%v", dark))
			}
			tt.MoveTo(ui.Point{})
			if got := tt.Image().RGBAAt(x, y); !sameColor(got, tk.Background) {
				t.Errorf("dark=%v scale=%v: row after pointer left %v, want %v", dark, scale, got, tk.Background)
			}
		}
	}
}

func TestActionTableRepeatedActivationAndKeyboard(t *testing.T) {
	var opened []string
	tt := rendertest.New(t, func() {
		ActionTable(nui.App(nui.DefaultApp()), []string{"alpha", "beta"}, func(s string) string { return s },
			[]nui.TableColumn[string]{{ID: "name", Title: "Name", Value: func(s string) string { return s }}},
			func() nui.TableOptions { return nui.TableOptions{Label: "Rows"} }, func(id string) { opened = append(opened, id) })
	}, 480, 260)
	for range 2 {
		if err := tt.Click("alpha"); err != nil {
			t.Fatal(err)
		}
	}
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	if !slices.Equal(opened, []string{"alpha", "alpha", "beta"}) {
		t.Fatal(opened)
	}
}

func TestProcessIconDropsRetiredLoadsAndUpdatesMountedCells(t *testing.T) {
	var loads []func(*ui.Bitmap, bool)
	now := time.Unix(0, 0)
	icons := &ProcessIcons{}
	icons.cache = NewIconCache(2, func(key string, done func(*ui.Bitmap, bool)) {
		loads = append(loads, func(b *ui.Bitmap, ok bool) { done(b, ok); icons.notify(key) })
	})
	icons.cache.now = func() time.Time { return now }
	key := strings.Repeat("a", 64)
	visible := ui.NewSignal(true)
	tt := rendertest.New(t, func() {
		palette := nui.App(nui.DefaultApp())
		ui.Box().Style(s.Width(32), s.Height(32)).Children(func() {
			ui.Show(visible, func() { ProcessIcon(icons, func() string { return key }, 32, palette) })
		})
	}, 100, 100)
	img := image.NewRGBA(image.Rect(0, 0, 32, 32))
	for y := range 32 {
		for x := range 32 {
			img.SetRGBA(x, y, color.RGBA{R: 255, A: 255})
		}
	}
	red := ui.NewBitmap(img)
	check := func(want bool) {
		t.Helper()
		tt.Frame()
		if got := tt.Image().RGBAAt(16, 16); (got.R == 255 && got.G == 0) != want {
			t.Fatalf("pixel %v want red %v", got, want)
		}
	}
	icons.Delete(key)
	loads[0](red, true)
	check(false)
	loads[1](red, true)
	check(true)
	icons.Clear()
	check(false)
	loads[2](nil, false)
	now = now.Add(iconRetryDelay)
	tt.Advance(iconRetryDelay)
	if len(loads) != 4 {
		t.Fatalf("retries %d", len(loads))
	}
	loads[3](red, true)
	check(true)
	visible.Set(false)
	tt.Frame()
	if len(icons.viewers) != 0 {
		t.Fatal("unmounted row retained its subscription")
	}
}

func TestTableHiddenColumnsPreserveLayoutAndIdentity(t *testing.T) {
	visible := ui.NewSignal(true)
	layout := ui.NewSignalFunc(ui.TableLayout{Order: []string{"extra", "value"}, Widths: map[string]float32{"extra": 113}}, ui.TableLayout.Equal)
	selected := ui.NewSet("record")
	active := ui.NewSignal("record")
	tt := rendertest.New(t, func() {
		palette := nui.App(nui.DefaultApp())
		ui.DynamicOn(visible.Get, func(show bool) {
			var columns []nui.TableColumn[string]
			if show {
				columns = []nui.TableColumn[string]{
					{ID: "value", Title: "Value", Value: func(k string) string { return k }},
					{ID: "extra", Title: "Extra", Width: 90, Value: func(string) string { return "details" }},
				}
			}
			Table(palette, []string{"record"}, func(k string) string { return k }, columns, func() nui.TableOptions {
				return nui.TableOptions{Label: "List", Columns: layout, Selected: selected, Active: active}
			})
		})
	}, 500, 300)
	for _, show := range []bool{true, false, true} {
		visible.Set(show)
		tt.Frame()
		header, found := tt.AccessByRole(ui.RoleColumnHeader, "Extra")
		if found != show || show && header.Bounds.W != 113 || active.Peek() != "record" || !selected.PeekHas("record") {
			t.Fatalf("show %v, header %v found %v layout %v", show, header.Bounds, found, layout.Peek())
		}
	}
}
