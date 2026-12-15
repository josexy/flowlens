package collection

import (
	"errors"
	"fmt"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/internal/rendertest"
	"github.com/josexy/flowlens/internal/desktop/store"
	"github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/flowlens/internal/pkg/protoschema"
	proxyservice "github.com/josexy/flowlens/internal/services/proxy_service"
	"github.com/josexy/flowlens/locales"
)

func TestLinkedSaveKeepsCollectionTreeDuringRefresh(t *testing.T) {
	for _, fail := range []bool{false, true} {
		f := newFixture(t)
		// Keep the top-center success toast and its shadow outside the
		// entire 320-DIP sidebar being compared.
		f.tester.Resize(1200, 760)
		folder := f.folder("", "Folder")
		id := f.request(folder, "Linked", "http://example.com/")
		f.reload()
		f.data.Collection.Expanded.Add(folder)
		f.settle()
		f.click("Linked")
		f.tester.MoveTo(ui.Point{X: 999, Y: 759})
		f.tester.Advance(time.Second)
		before := f.tester.Image()
		rendertest.Shoot(t, f.tester, "collection-before")
		release := make(chan struct{})
		finish := sync.OnceFunc(func() { close(release) })
		t.Cleanup(finish)
		f.backend.list = func() (*store.CollectionTree, error) {
			<-release
			if fail {
				return nil, errors.New("refresh failed")
			}
			return f.service.ListCollection()
		}
		tab := f.data.Workspace.ActiveTab()
		tab.HTTP.URL = "http://example.com/changed"
		f.view.SaveTab(tab.Key)
		f.data.Runtime.Jobs.Wait()
		f.window.Drain()
		if !f.data.Collection.Loading {
			t.Fatal("save did not start its tree refresh")
		}
		for range 3 {
			f.tester.Frame()
			f.tester.Advance(100 * time.Millisecond)
			if !f.has("Linked") || f.data.Collection.SelectedNodeID != id {
				t.Fatal("refresh hid the saved request or changed selection")
			}
			if row, ok := f.tester.AccessByRole(ui.RoleTreeItem, "Linked"); !ok || !row.Disabled {
				t.Error("refresh left stale tree actions available")
			}
			rendertest.RequireSamePixels(t, before, f.tester.Image(), ui.Rect{X: 0, Y: 40, W: 320, H: 660}, "collection tree")
		}
		rendertest.Shoot(t, f.tester, "collection-refresh")
		finish()
		f.settle()
		if !f.has("Linked") || (fail && !f.has("refresh failed")) {
			t.Fatal("refresh lost the tree or its error")
		}
	}
}

func TestCollectionDialogsKeepFieldsAndCancelStable(t *testing.T) {
	for _, kind := range []string{"create", "rename", "save"} {
		for _, dark := range []bool{false, true} {
			f := newFixture(t)
			folder := f.folder("", "Folder")
			f.reload()
			f.setDark(dark)
			var input string
			var pending func()
			switch kind {
			case "create":
				f.view.beginCreate("")
				f.view.create.name.Set("New folder")
				input = locales.ApiCollectionFolderNamePlaceholder()
				pending = func() { f.view.create.busy.Set(true) }
			case "rename":
				f.view.renaming.show(folder, "Renamed folder")
				input = locales.ApiCollectionRenameNamePlaceholder()
				pending = func() { f.view.renaming.busy.Set(true) }
			case "save":
				f.view.save.parent.Set(folder)
				f.view.save.show("Request")
				input = locales.ApiCollectionRequestName()
				pending = func() { f.view.save.busy.Set(true) }
			}
			f.tester.Frame()
			f.tester.SetFocused(false)
			f.tester.Advance(time.Second)
			before := f.tester.Image()
			field, ok := f.tester.AccessByRole(ui.RoleTextField, input)
			if !ok {
				t.Fatal("missing dialog input", input)
			}
			cancel, ok := f.tester.AccessByRole(ui.RoleButton, locales.CommonCancel())
			if !ok {
				t.Fatal("missing cancel button")
			}
			pending()
			for range 3 {
				f.tester.Frame()
				f.tester.Advance(100 * time.Millisecond)
				for _, prior := range []ui.AccessInfo{field, cancel} {
					info, ok := f.tester.AccessByRole(prior.Role, prior.Name)
					if !ok || !info.Disabled || info.Bounds != prior.Bounds {
						t.Errorf("%s dialog moved %s or lost its write guard", kind, prior.Name)
					}
					rendertest.RequireSamePixels(t, before, f.tester.Image(), prior.Bounds, kind+" "+prior.Name)
				}
			}
		}
	}
}

func TestToolbarActionsShowTooltips(t *testing.T) {
	f := newFixture(t)
	folder := f.folder("", "Folder")
	f.request(folder, "Req", "http://example.com/")
	f.reload()
	for _, label := range []string{locales.CommonRefresh(), locales.ApiCollectionNewFolder(), locales.ApiCollectionExpandAll(), locales.ApiCollectionMultiSelect()} {
		rendertest.RequireTooltip(t, f.tester, label, label)
	}
}

func TestRenderGRPCCollection(t *testing.T) {
	f := newFixture(t)
	parent := f.folder("", "Services")
	next := f.folder("", "Staging")
	f.request(parent, "List", "https://demo.test")
	f.reload()
	coll, ws := f.data.Collection, f.data.Workspace
	coll.SelectNode(parent)
	draft := proxyservice.NewGRPCDraft()
	draft.Schema = protoschema.Ref{SetID: "missing-set"}
	draft.Endpoint = "https://demo.test"
	draft.Method = "/demo.Chat/Talk"
	draft.JSON = `{"message":"hello"}`
	draft.Metadata = []proxyservice.GRPCMetadata{{Enabled: true, Name: "tags", Value: "one"}, {Enabled: true, Name: "tags", Value: "two"}, {Name: "authorization", Value: "disabled"}}
	key := ws.CreateGRPCTab(draft)
	tab := ws.FindTab(key)
	tab.Title = "Chat"
	f.view.SaveTab(key)
	f.settle()
	f.click(locales.CommonSave())
	id := tab.APIID
	if id == "" || ws.IsDirty(key) || !f.has("gRPC") {
		t.Fatal(f.tester.Texts())
	}
	check := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	coll.Duplicate(id, check)
	f.settle()
	copy := coll.SelectedNodeID
	if copy == id || coll.Request(copy) == nil || ws.ActiveTab().APIID != copy || ws.ActiveTab().GRPC == nil {
		t.Fatal(copy)
	}
	f.sidebarWidth.Set(270)
	for _, lang := range []string{"en", "zh-Hans"} {
		f.tester.SetLocale(lang)
		for _, mode := range []string{theme.ModeLight, theme.ModeDark} {
			if err := f.data.Settings.SetThemeMode(mode); err != nil {
				t.Fatal(err)
			}
			f.settle()
			rendertest.SettleTheme(f.tester)
			rendertest.Shoot(t, f.tester, fmt.Sprintf("grpc-collection-%s-%s", lang, mode))
		}
	}
	coll.Move(copy, next, check)
	f.settle()
	if coll.ParentOf(copy) != next {
		t.Fatal("move")
	}
	ws.CloseTab(key)
	f.click("Chat")
	reopened := ws.ActiveTab()
	if reopened.GRPC == nil || reopened.GRPC.Call != nil || !reflect.DeepEqual(reopened.GRPC.Snapshot(), draft) || ws.IsDirty(reopened.Key) {
		t.Fatal(reopened)
	}
	reopened.GRPC.Draft.Schema.SetID = "relinked"
	ws.DraftChanged(reopened.Key)
	if !ws.IsDirty(reopened.Key) {
		t.Fatal("relink not dirty")
	}
	original, err := f.service.GetRequest(id)
	if err != nil || original.GRPC.Schema != draft.Schema {
		t.Fatal(original, err)
	}
	f.view.SaveTab(reopened.Key)
	f.settle()
	updated, err := f.service.GetRequest(id)
	if err != nil || updated.GRPC.Schema.SetID != "relinked" || ws.IsDirty(reopened.Key) {
		t.Fatal(updated, err)
	}
	coll.DeleteNodes([]string{copy}, check)
	f.settle()
	if coll.Request(copy) != nil {
		t.Fatal("copy not deleted")
	}
}
