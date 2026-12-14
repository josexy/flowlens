// Package collection builds the API Collections section and the dialog that
// saves request tabs into it.
package collection

import (
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"

	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/store"
	apptheme "github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	apicollectionservice "github.com/josexy/flowlens/internal/services/api_collection_service"
	"github.com/josexy/flowlens/locales"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

const (
	rootZoneHeight  float32 = 32
	dragExpandDelay         = 600 * time.Millisecond
)

var methodColors = map[string]s.Color{
	"gRPC": s.Hex("#0d9488"),
	"GET":  s.Hex("#16a34a"), "POST": s.Hex("#2563eb"), "PUT": s.Hex("#d97706"), "DELETE": s.Hex("#dc2626"),
	"PATCH": s.Hex("#7c3aed"), "HEAD": s.Hex("#0891b2"), "OPTIONS": s.Hex("#4f46e5"), "WS": s.Hex("#0891b2"),
}

// View is the API Collections sidebar.
type View struct {
	OpenProtoLibrary func()
	Data             *store.Store
	Notifier         *widgets.Notifier
	Confirm          *widgets.ConfirmDialog

	started      bool
	create       nameDialog
	folderParent string
	multi        *ui.Signal[bool]
	checked      *ui.Set[string]
	cursor       *ui.Signal[string]
	anchor       string
	list         *ui.TreeElement[*node, string]
	menu         *ui.Signal[bool]
	menuID       string
	drag         *ui.Signal[treeDrag]
	renaming     renameDialog
	save         saveDialog
	openSequence int
	copying      bool
}

type treeDrag struct {
	source collectionDrag
	active bool
	target string
	root   bool
}

// collectionDrag identifies a node in the tree snapshot at pointer-down.
type collectionDrag struct {
	owner   *View
	id      string
	version uint64
}

// New returns the view of a window.
func New(data *store.Store, notifier *widgets.Notifier, confirm *widgets.ConfirmDialog) *View {
	return &View{Data: data, Notifier: notifier, Confirm: confirm, checked: ui.NewSet[string](), multi: ui.NewSignal(false), drag: ui.NewSignal(treeDrag{}), cursor: ui.NewSignal(""), menu: ui.NewSignal(false),
		create: newNameDialog(), renaming: renameDialog{nameDialog: newNameDialog()}, save: saveDialog{nameDialog: newNameDialog(), parent: ui.NewSignal("")}}
}

func (v *View) refresh() {
	v.Data.Collection.Load(func(err error) {
		if err != nil {
			v.Notifier.Error(locales.ApiCollectionLoadFailed(err.Error()))
		}
	})
}

func (v *View) beginCreate(parent string) {
	if v.create.busy.Peek() || v.Data.Collection.Mutating {
		return
	}
	if v.multi.Peek() {
		v.exitMulti()
	}
	collection := v.Data.Collection
	v.folderParent = parent
	v.create.show("")
	if parent != "" && !collection.Expanded.PeekHas(parent) {
		collection.ToggleExpanded(parent)
	}
	collection.SelectNode(parent)
}

func (v *View) cancelCreate() {
	if !v.create.busy.Peek() {
		v.create.open.Set(false)
		v.create.name.Set("")
		v.folderParent = ""
	}
}

func (v *View) submitCreate() {
	if !v.create.open.Peek() || v.create.busy.Peek() || v.Data.Collection.Mutating {
		return
	}
	name := strings.TrimSpace(v.create.name.Peek())
	if name == "" {
		v.Notifier.Warning(locales.ApiCollectionFolderNameRequired())
		return
	}
	v.create.busy.Set(true)
	v.Data.Collection.CreateFolder(v.folderParent, name, func(_ *store.CollectionFolder, err error) {
		v.create.busy.Set(false)
		if err != nil {
			v.Notifier.Error(locales.ApiCollectionCreateFolderFailed(err.Error()))
			return
		}
		v.cancelCreate()
	})
}

func (v *View) exitMulti() {
	v.multi.Set(false)
	v.anchor = ""
	v.checked.Clear()
}

func (v *View) toggleMulti() {
	if v.multi.Peek() {
		v.exitMulti()
		return
	}
	v.cancelCreate()
	v.multi.Set(true)
}

func (v *View) pruneChecked() {
	for _, id := range v.checked.PeekKeys() {
		if !v.Data.Collection.Exists(id) {
			v.checked.Delete(id)
		}
	}
}

// deleteRoots drops checked nodes whose folder is also checked.
func (v *View) deleteRoots(rows []store.CollectionRow) []string {
	collection := v.Data.Collection
	var roots []string
	add := func(id string) {
		seen := map[string]bool{}
		for parent := collection.ParentOf(id); parent != "" && !seen[parent]; parent = collection.ParentOf(parent) {
			if v.checked.PeekHas(parent) {
				return
			}
			seen[parent] = true
		}
		roots = append(roots, id)
	}
	listed := map[string]bool{}
	for _, row := range rows {
		if v.checked.PeekHas(row.ID) {
			add(row.ID)
			listed[row.ID] = true
		}
	}
	for _, id := range v.checked.PeekKeys() {
		if !listed[id] && collection.Exists(id) {
			add(id)
		}
	}
	return roots
}

func (v *View) askDelete(ids []string, multi bool) {
	if len(ids) == 0 {
		return
	}
	collection := v.Data.Collection
	message := locales.ApiCollectionDeleteMultiConfirm(strconv.Itoa(len(ids)))
	if len(ids) == 1 {
		if collection.IsFolder(ids[0]) {
			message = locales.ApiCollectionDeleteFolderConfirm(collection.NodeName(ids[0]))
		} else {
			message = locales.ApiCollectionDeleteApiConfirm(collection.NodeName(ids[0]))
		}
	}
	v.Confirm.Ask(widgets.ConfirmRequest{
		Title: locales.CommonDelete(), Message: message, CancelLabel: locales.CommonCancel(),
		Confirm: widgets.ConfirmAction{Label: locales.CommonDelete(), Color: nui.Error, Run: func() {
			collection.DeleteNodes(ids, func(err error) {
				if err != nil {
					v.Notifier.Error(err.Error())
					return
				}
				if multi {
					v.checked.Clear()
				}
				v.Notifier.Success(locales.CommonDeleted())
			})
		}},
	})
}

func (v *View) duplicate(id string) {
	if v.copying {
		return
	}
	v.copying = true
	v.Data.Collection.Duplicate(id, func(err error) {
		v.copying = false
		if err != nil {
			v.Notifier.Error(locales.ApiCollectionCopyFailed(err.Error()))
			return
		}
		v.Notifier.Success(locales.ApiCollectionCopied())
	})
}

func (v *View) open(id string) {
	collection, workspace := v.Data.Collection, v.Data.Workspace
	v.openSequence++
	sequence := v.openSequence
	collection.SelectNode(id)
	if tab := workspace.FindTabByAPIID(id); tab != nil {
		workspace.Activate(tab.Key)
		return
	}
	collection.GetRequest(id, func(request *store.CollectionRequest, err error) {
		if sequence != v.openSequence || !collection.Exists(id) || collection.SelectedNodeID != id {
			return
		}
		if err == nil {
			_, err = workspace.OpenSavedAPI(request)
		}
		if err != nil {
			v.Notifier.Error(locales.ApiCollectionOpenFailed(err.Error()))
		}
	})
}

// Sidebar builds the tree.
func (v *View) Sidebar(theme nui.Theme) {
	collection := v.Data.Collection
	ui.Watch(collection.Observe, func(_, _ uint64) {
		if !v.started {
			v.started = true
			if !collection.Loaded && !collection.Loading {
				v.refresh()
			}
		}
		v.pruneChecked()
		if !collection.Exists(v.menuID) {
			v.menu.Set(false)
			v.menuID = ""
		}
	})
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0)).Children(func() {
		v.toolbar(theme)
		ui.Show(func() bool { collection.Observe(); return collection.Loaded && collection.Error != "" }, func() {
			nui.Alert(theme, func() nui.AlertOptions {
				collection.Observe()
				return nui.AlertOptions{Description: collection.Error, Color: nui.Error, Variant: nui.Soft}
			}).Style(s.Width(s.Fill), s.NoShrink(true))
		})
		ui.Box().Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).
			Disabled(func() bool { collection.Observe(); return collection.Loading }).DimDisabled(false).Children(func() {
			ui.DynamicOn(func() string {
				collection.Observe()
				switch {
				case collection.Loading && !collection.Loaded:
					return "load"
				case collection.Error != "" && !collection.Loaded:
					return "error"
				case collection.Empty():
					return "empty"
				default:
					return "tree"
				}
			}, func(kind string) {
				if kind == "tree" {
					v.tree(theme)
					return
				}
				ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Padding(16)).Children(func() {
					if kind == "load" {
						widgets.Spinner(theme)
						return
					}
					ui.Text(func() string {
						if kind == "error" {
							collection.Observe()
							return collection.Error
						}
						return locales.ApiCollectionEmpty()
					}).Style(apptheme.FontSize(14), s.TextColor(func() s.Color { return theme.Get().Muted }))
				})
			})
		})
	})
	v.createDialog(theme)
	v.renaming.build(theme, v)
}

func (v *View) toolbar(theme nui.Theme) {
	collection := v.Data.Collection
	type action struct {
		icon                               *ui.SVG
		label                              string
		unavailable, busy, active, loading bool
	}
	button := func(read func() action, run func()) {
		state := ui.NewMemo(func() action { collection.Observe(); return read() })
		b := nui.Button(theme, "", func() nui.ButtonOptions {
			a := state.Get()
			o := nui.ButtonOptions{Variant: nui.Ghost, Color: nui.Neutral, Size: nui.SM, Square: true, Leading: a.icon, AccessibleLabel: a.label, Disabled: a.unavailable || a.busy, Loading: a.loading}
			if a.active {
				o.Variant, o.Color = nui.Soft, nui.Primary
			}
			return o
		}).DimDisabled(false).Style(s.Opacity(func() float32 {
			if state.Get().unavailable {
				return .5
			}
			return 1
		})).OnClick(run)
		nui.Tooltip(theme, b, func() string { return state.Get().label }, nui.TooltipOptions{})
	}
	ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.MinHeight(40), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(8), s.Padding(0, 10, 0, 12), s.Background(func() s.Color { return theme.Get().Elevated }), s.BorderWidth(0, 0, 1, 0), s.BorderColor(func() s.Color { return theme.Get().Border })).Children(func() {
		ui.Text(locales.MenuApiCollection).Style(apptheme.FontSize(14), s.FontWeight(600), s.TextColor(func() s.Color { return theme.Get().Muted }), s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
		ui.Row().Style(s.Gap(6), s.NoShrink(true)).Children(func() {
			if v.OpenProtoLibrary != nil {
				button(func() action { return action{icon: lucide.Library(), label: locales.GrpcLibrary()} }, v.OpenProtoLibrary)
			}
			button(func() action {
				return action{icon: lucide.RefreshCw(), label: locales.CommonRefresh(), busy: collection.Loading || collection.Mutating, loading: collection.Loading}
			}, v.refresh)
			button(func() action {
				return action{icon: lucide.Plus(), label: locales.ApiCollectionNewFolder(), busy: collection.Mutating}
			}, func() { v.beginCreate("") })
			button(func() action {
				a := action{icon: lucide.ListChevronsUpDown(), label: locales.ApiCollectionExpandAll(), unavailable: !collection.HasExpandableFolders(), busy: collection.Loading}
				if collection.AllExpanded() {
					a.icon, a.label = lucide.ListChevronsDownUp(), locales.ApiCollectionCollapseAll()
				}
				return a
			}, collection.ToggleAllExpanded)
			button(func() action {
				if v.multi.Get() {
					return action{icon: lucide.ListChecks(), label: locales.ApiCollectionExitMultiSelect(), active: true}
				}
				return action{icon: lucide.ListChecks(), label: locales.ApiCollectionMultiSelect(), unavailable: collection.Empty()}
			}, v.toggleMulti)
			button(func() action {
				disabled := collection.SelectedNodeID == ""
				if v.multi.Get() {
					disabled = v.checked.Len() == 0
				}
				return action{icon: lucide.Trash(), label: locales.CommonDelete(), unavailable: disabled, busy: collection.Mutating}
			}, func() {
				if v.multi.Peek() {
					v.askDelete(v.deleteRoots(collection.Rows()), true)
				} else if id := collection.SelectedNodeID; collection.Exists(id) {
					v.askDelete([]string{id}, false)
				}
			})
		})
	})
}

func (v *View) dragDisabled() bool {
	collection := v.Data.Collection
	collection.Observe()
	return collection.Loading || collection.Mutating || v.create.open.Get() || v.multi.Get()
}

func rowIcon(row store.CollectionRow) *ui.SVG {
	switch {
	case row.Folder && row.Expanded:
		return lucide.FolderOpen()
	case row.Folder:
		return lucide.Folder()
	case row.Request != nil && row.Request.Type == apicollectionservice.APICollectionNodeTypeWebSocket:
		return lucide.MessagesSquare()
	case row.Request != nil && row.Request.Type == apicollectionservice.APICollectionNodeTypeGRPC:
		return lucide.Network()
	default:
		return lucide.Braces()
	}
}

// requestMethod is a request's method, or WS, in 14 px semibold in its color.
func requestMethod(row store.CollectionRow) {
	method := "GET"
	if row.Request != nil {
		if row.Request.Type == apicollectionservice.APICollectionNodeTypeWebSocket {
			method = "WS"
		} else if row.Request.Type == apicollectionservice.APICollectionNodeTypeGRPC {
			method = "gRPC"
		} else if row.Request.HTTP != nil && strings.TrimSpace(row.Request.HTTP.Method) != "" {
			method = strings.ToUpper(strings.TrimSpace(row.Request.HTTP.Method))
		}
	}
	color, ok := methodColors[method]
	if !ok {
		color = s.Hex("#64748b")
	}
	ui.Text(method).Style(s.NoShrink(true), s.SingleLine(true), apptheme.FontSize(14), s.FontWeight(600), s.LineHeight(1), s.TextColor(color))
}

// menuItems are the actions on a row.
func (v *View) menuItems(row store.CollectionRow) []nui.MenuItem {
	var items []nui.MenuItem
	if row.Folder {
		items = append(items,
			nui.MenuItem{ID: "new-child-folder", Label: locales.ApiCollectionNewChildFolder(), OnSelect: func() { v.beginCreate(row.ID) }},
			widgets.MenuSeparator("folder-separator"))
	}
	items = append(items, nui.MenuItem{ID: "rename", Label: locales.ApiCollectionRename(), OnSelect: func() { v.renaming.show(row.ID, row.Name) }})
	if !row.Folder {
		items = append(items, nui.MenuItem{ID: "copy", Label: locales.CommonCopy(), Disabled: v.copying, OnSelect: func() { v.duplicate(row.ID) }})
	}
	if row.Folder && v.Data.Collection.CanMoveToRoot(row.ID) {
		items = append(items, nui.MenuItem{ID: "move-to-root", Label: locales.ApiCollectionMoveToRoot(), OnSelect: func() { v.move(row.ID, "") }})
	}
	return append(items, widgets.MenuSeparator("delete-separator"),
		nui.MenuItem{ID: "delete", Label: locales.CommonDelete(), Color: nui.Error, OnSelect: func() { v.askDelete([]string{row.ID}, false) }})
}

func (v *View) move(id, parent string) {
	collection := v.Data.Collection
	if collection.Mutating {
		return
	}
	collection.Move(id, parent, func(err error) {
		if err != nil {
			v.Notifier.Error(locales.ApiCollectionMoveFailed(err.Error()))
		}
	})
}

func (v *View) canDrop(source collectionDrag, parent string) bool {
	if source.owner != v || source != v.drag.Peek().source || v.dragDisabled() || source.version != v.Data.Collection.Version {
		return false
	}
	if parent == "" {
		return v.Data.Collection.CanMoveToRoot(source.id)
	}
	return v.Data.Collection.CanMove(source.id, parent)
}

type renameDialog struct {
	nameDialog
	id string
}

func (d *renameDialog) show(id, name string) { d.id = id; d.nameDialog.show(name) }

func (d *renameDialog) submit(v *View) {
	name := strings.TrimSpace(d.name.Peek())
	if d.busy.Peek() || d.id == "" || v.Data.Collection.Mutating {
		return
	}
	if name == "" {
		v.Notifier.Warning(locales.ApiCollectionRenameNameRequired())
		return
	}
	d.busy.Set(true)
	v.Data.Collection.Rename(d.id, name, func(err error) {
		d.busy.Set(false)
		if err != nil {
			v.Notifier.Error(locales.ApiCollectionRenameFailed(err.Error()))
			return
		}
		d.open.Set(false)
		d.id = ""
		d.name.Set("")
		v.Notifier.Success(locales.ApiCollectionRenamed())
	})
}

func (d *renameDialog) build(theme nui.Theme, v *View) {
	d.nameDialog.build(theme, locales.ApiCollectionRename, locales.ApiCollectionRenameNamePlaceholder, locales.ApiCollectionRename, lucide.Pencil(), func() { d.open.Set(false) }, func() { d.submit(v) })
}
