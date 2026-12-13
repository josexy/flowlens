package collection

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/internal/rendertest"
	"github.com/josexy/flowlens/internal/desktop/store"
	"github.com/josexy/flowlens/internal/desktop/theme"
	apicollectionservice "github.com/josexy/flowlens/internal/services/api_collection_service"
)

func TestFolderShowsChildCountPill(t *testing.T) {
	f := newFixture(t)
	folder := f.folder("", "Three")
	for _, name := range []string{"one", "two", "three"} {
		f.request(folder, name, "http://a/")
	}
	f.reload()
	if !f.has("child-count") || !f.has("3") {
		t.Fatalf("%v", f.tester.Texts())
	}
	row, _ := f.tester.Find("Three")
	pill, _ := f.tester.Find("child-count")
	if math.Abs(float64(pill.H-20)) > 0.01 || pill.X < row.X || pill.X+pill.W > row.X+row.W {
		t.Fatalf("pill %v in row %v", pill, row)
	}
	if row.H < pill.H || row.H > 44 {
		t.Fatalf("row %v", row)
	}
}

func TestRenderCollectionTreeRowSpacing(t *testing.T) {
	f := newFixture(t)
	f.tester.SetScale(1.5)
	f.tester.Resize(320, 340)
	root := f.folder("", "Examples")
	folder := f.folder(root, "Requests")
	for _, name := range []string{"Sign in", "Create project", "Add member", "Send invite", "Sign out"} {
		f.request(folder, name, "https://example.test/")
	}
	f.reload()
	f.data.Collection.SelectNode(folder)
	f.data.Collection.Expanded.Add(folder)
	f.settle()

	f.data.Settings.BeginEdit()
	for _, tc := range []struct {
		font            int
		folder, request float32
	}{
		{16, 29.6, 29.6},
		{14, 29.6, 27.1}, // Only the folder needs room for a 20-DIP count pill.
		{24, 39.6, 39.6},
	} {
		f.data.Settings.Draft.CommonConfig.AppFontSize = tc.font
		f.data.Settings.PreviewDraftAppearance()
		f.settle()
		_, rootY := f.center("Examples")
		_, folderY := f.center("Requests")
		_, firstY := f.center("Sign in")
		_, secondY := f.center("Create project")
		if math.Abs(float64(folderY-rootY-tc.folder)) > 0.01 || math.Abs(float64(secondY-firstY-tc.request)) > 0.01 {
			t.Errorf("font %d: folder spacing %.2f, request spacing %.2f, want %.2f and %.2f", tc.font, folderY-rootY, secondY-firstY, tc.folder, tc.request)
		}
		if tc.font == 14 {
			rendertest.ShootThemes(t, f.tester, "collection-tree-compact", f.setDark)
		}
	}
}

func TestTruncatedNameHasTooltip(t *testing.T) {
	f := newFixture(t)
	name := strings.TrimSpace("A very long folder name " + strings.Repeat("that keeps going ", 6))
	f.folder("", name)
	f.reload()
	rendertest.RequireTooltip(t, f.tester, name, name)
}

func TestRowDragDoesNotOpenRequest(t *testing.T) {
	f := newFixture(t)
	folder := f.folder("", "Folder")
	request := f.request(folder, "Open Me", "http://a/")
	f.reload()
	f.data.Collection.Expanded.Add(folder)
	f.settle()
	x, y := f.center("POST")
	// A missed drop from the request content must not open it.
	f.tester.Press(ui.Point{X: x, Y: y}, 0)
	f.tester.Frame()
	f.tester.MoveTo(ui.Point{X: x, Y: y + 40})
	f.tester.Frame()
	if !f.view.drag.Peek().active {
		t.Fatal("dragging the request content did not start a drag")
	}
	f.tester.Release(ui.Point{X: x, Y: y + 40})
	f.settle()
	if f.data.Collection.ParentOf(request) != folder {
		t.Fatal("moved")
	}
	if f.view.drag.Peek().active || f.data.Workspace.FindTabByAPIID(request) != nil {
		t.Fatal("a missed drop left a drag active or opened the request")
	}
	f.click("Open Me")
	if tab := f.data.Workspace.FindTabByAPIID(request); tab == nil {
		t.Fatal("clicking the name did not open the request")
	}
}

func TestRowDragDimsSourceAndMoves(t *testing.T) {
	f := newFixture(t)
	source := f.folder("", "A-Source")
	target := f.folder("", "B-Target")
	request := f.request(source, "Moved", "http://a/")
	f.reload()
	f.data.Collection.Expanded.Add(source)
	f.settle()
	startX, startY := f.center("Moved")
	x, y := f.center("B-Target")
	f.tester.Press(ui.Point{X: startX, Y: startY}, 0)
	f.tester.Frame()
	for step := float32(1); step <= 6; step++ {
		f.tester.MoveTo(ui.Point{X: startX, Y: startY + (y-startY)*step/6})
		f.tester.Frame()
	}
	if !f.view.drag.Peek().active || f.view.drag.Peek().target != target {
		t.Fatalf("drag %+v", f.view.drag.Peek())
	}
	if access, ok := f.tester.AccessNamed("Moved"); !ok || access.Bounds.W == 0 {
		t.Fatal("source row missing while dragged")
	}
	f.tester.Release(ui.Point{X: x, Y: y})
	f.settle()
	if f.data.Collection.ParentOf(request) != target {
		t.Fatal(f.data.Collection.ParentOf(request))
	}
}

func (f *fixture) setDark(dark bool) {
	mode := theme.ModeLight
	if dark {
		mode = theme.ModeDark
	}
	if err := f.data.Settings.SetThemeMode(mode); err != nil {
		f.t.Fatal(err)
	}
	f.settle()
	f.tester.Advance(300 * time.Millisecond)
}

func TestRenderNarrowCollectionTree(t *testing.T) {
	f := newFixture(t)
	f.sidebarWidth.Set(240)
	parent := f.folder("", "A long collection folder name")
	nested := f.folder(parent, "Nested folder")
	id := f.request(nested, "A long request name in a narrow sidebar", "https://example.test")
	socket, err := f.service.SaveWebSocketRequest(nested, "WebSocket echo", &apicollectionservice.SavedWebSocketRequest{URL: "wss://example.test", ProxyMode: "none"})
	if err != nil {
		t.Fatal(err)
	}
	f.reload()
	f.data.Collection.SelectNode(id)
	f.settle()
	// Tree summaries omit WebSocket details until the request is opened.
	if f.data.Collection.Request(socket.ID).WebSocket != nil {
		t.Fatal("expected an unloaded WebSocket summary")
	}
	if !f.has("POST") || !f.has("WS") || f.has("GET") {
		t.Fatalf("request type labels: %v", f.tester.Texts())
	}
	if rowIcon(store.CollectionRow{Request: f.data.Collection.Request(id)}) == rowIcon(store.CollectionRow{Request: f.data.Collection.Request(socket.ID)}) {
		t.Fatal("HTTP and WebSocket requests have the same icon")
	}
	for _, label := range []string{"A long collection folder name", "Nested folder", "A long request name in a narrow sidebar", "WebSocket echo"} {
		row, ok := f.tester.Find(label)
		if !ok || row.W <= 0 || row.X+row.W > f.sidebarWidth.Peek() {
			t.Fatalf("row %q overflows narrow sidebar: %+v", label, row)
		}
	}
	// Both ancestor guides must continue alongside the inset selection.
	// At the default compact density they fall at 16 and 37 DIPs.
	for _, dark := range []bool{false, true} {
		f.setDark(dark)
		config := f.data.Settings.Theme().Config
		palette := config.Light
		if dark {
			palette = config.Dark
		}
		method, _ := f.tester.Find("POST")
		frame := f.tester.Image()
		y := int(method.Center().Y)
		for _, x := range []int{16, 37} {
			pixel := frame.RGBAAt(x, y)
			if pixel.R != palette.Border.R || pixel.G != palette.Border.G || pixel.B != palette.Border.B {
				t.Fatalf("dark=%v: missing ancestor guide at %d, got %v", dark, x, pixel)
			}
		}
		if frame.RGBAAt(10, y) == frame.RGBAAt(47, y) || method.X > 80 {
			t.Fatalf("dark=%v: expected an inset selection and compact method label, got %v", dark, method)
		}
	}
	rendertest.ShootThemes(t, f.tester, "collection-tree-narrow", f.setDark)
	f.view.toggleMulti()
	f.settle()
	f.click("Nested folder")
	rendertest.ShootThemes(t, f.tester, "collection-tree-multi-narrow", f.setDark)
}
