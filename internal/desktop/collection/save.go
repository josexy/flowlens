package collection

import (
	"net/url"
	"strings"

	s "github.com/egoist/mygo/style"

	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/logic"
	"github.com/josexy/flowlens/internal/desktop/store"
	"github.com/josexy/flowlens/locales"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

// folderTreeHeight is the height of the destination folder tree, in DIPs.
const folderTreeHeight float32 = 220

type saveDialog struct {
	nameDialog
	key    string
	parent *ui.Signal[string]
	direct map[string]bool
}

// destinationTree owns its expansion while the dialog is open. Only the
// ancestor path to the last selection starts expanded.
func (d *saveDialog) destinationTree(theme nui.Theme, collection *store.CollectionStore) {
	var initial []string
	for id := collection.ParentOf(d.parent.Peek()); id != ""; id = collection.ParentOf(id) {
		initial = append(initial, id)
	}
	expanded := ui.NewSet(initial...)
	data := treeData(collection, true)
	ui.Watch(data.Get, func(h, _ *hierarchy) {
		if h.index[d.parent.Peek()] == nil {
			d.parent.Set("")
		}
		for _, id := range expanded.PeekKeys() {
			if h.index[id] == nil {
				expanded.Delete(id)
			}
		}
	})
	nui.FormField(theme, func() nui.FormFieldOptions {
		help := ""
		if item := data.Get().index[d.parent.Get()]; item != nil {
			help = item.path
		}
		return nui.FormFieldOptions{Label: locales.ApiCollectionDestinationFolder(), Help: help}
	}, func(field nui.Theme) {
		ui.Box().Style(s.Width(s.Fill), s.Height(folderTreeHeight+10), s.Padding(4), s.Radius(func() float32 { return field.Get().Radius }), s.BorderWidth(1), s.BorderColor(func() s.Color { return field.Get().Border }), s.Overflow(s.Clip)).Children(func() {
			var tree *ui.TreeElement[*node, string]
			tree = ui.Tree(func() []*node { return data.Get().roots }, nodeID, nodeChildren, func(n *node, r ui.TreeRow) {
				ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Height(s.Fill), s.Align(s.Center), s.Gap(6)).OnClick(func() {
					tree.Focus()
					d.parent.Set(n.row.ID)
					if r.HasChildren() {
						r.Toggle()
					}
				}).Children(func() {
					folderIcon(n.row, r)
					ui.Text(n.row.Name).Style(s.SingleLine(true), s.MinWidth(0))
				})
			}).Expanded(expanded).Select(d.parent).RowLabel(nodeLabel).Label(locales.ApiCollectionDestinationFolder).RowHeight(34).Style(s.Width(s.Fill), s.Height(s.Fill))
			tree.Disabled(d.busy.Get).DimDisabled(false)
			ui.Watch(data.Get, func(h, _ *hierarchy) {
				if row := h.position(d.parent.Peek(), expanded); row >= 0 {
					tree.ScrollTo(row, 0)
				}
			})
		})
	})
}

// defaultName suggests a name for a tab.
func defaultName(tab *logic.WorkspaceTab) string {
	if title := strings.TrimSpace(tab.Title); title != "" {
		return title
	}
	raw := ""
	if tab.HTTP != nil {
		raw = tab.HTTP.URL
	} else if tab.WebSocket != nil {
		raw = tab.WebSocket.URL
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Hostname() == "" {
		return locales.WorkspaceTabBarUntitled()
	}
	if parsed.Path != "" && parsed.Path != "/" {
		return parsed.Hostname() + parsed.Path
	}
	return parsed.Hostname()
}

// SaveTab saves a request tab: linked tabs update their entry, and others ask
// where to go.
func (v *View) SaveTab(key string) {
	workspace, collection := v.Data.Workspace, v.Data.Collection
	tab := workspace.FindTab(key)
	if tab == nil || (tab.HTTP == nil && tab.WebSocket == nil) {
		return
	}
	if tab.APIID != "" {
		if v.save.direct == nil {
			v.save.direct = map[string]bool{}
		}
		if v.save.direct[key] {
			return
		}
		v.save.direct[key] = true
		workspace.SaveExistingTab(key, func(_ *store.CollectionRequest, err error) {
			delete(v.save.direct, key)
			if err != nil {
				v.Notifier.Error(locales.ApiCollectionSaveFailed(err.Error()))
				return
			}
			collection.Load(nil)
			v.Notifier.Success(locales.ApiCollectionSaved())
		})
		return
	}
	collection.EnsureLoaded(func(err error) {
		if err != nil {
			v.Notifier.Error(locales.ApiCollectionLoadFailed(err.Error()))
			return
		}
		if len(collection.FolderOptions()) == 0 {
			v.Notifier.Warning(locales.ApiCollectionCreateFolderFirst())
			return
		}
		if workspace.FindTab(key) != tab || v.save.busy.Peek() {
			return
		}
		v.save.key = key
		v.save.parent.Set(collection.LastSelectedFolderID)
		v.save.show(defaultName(tab))
	})
}

func (v *View) submitSave() {
	d := &v.save
	name := strings.TrimSpace(d.name.Peek())
	if name == "" || !v.Data.Collection.IsFolder(d.parent.Peek()) || d.busy.Peek() {
		return
	}
	workspace, collection := v.Data.Workspace, v.Data.Collection
	d.busy.Set(true)
	parent := d.parent.Peek()
	workspace.SaveTabAsAPI(d.key, parent, name, func(request *store.CollectionRequest, err error) {
		d.busy.Set(false)
		if err != nil {
			v.Notifier.Error(locales.ApiCollectionSaveFailed(err.Error()))
			return
		}
		d.open.Set(false)
		id := request.ID
		collection.Load(func(error) { collection.SelectNode(id) })
		v.Notifier.Success(locales.ApiCollectionSaved())
	})
}

// Dialogs builds the save dialog.
func (v *View) Dialogs(theme nui.Theme) {
	d := &v.save
	nui.Modal(theme, d.open, func() nui.ModalOptions {
		return d.options(locales.ApiCollectionSaveModalTitle(), 460, locales.CommonSave, lucide.Save(), func() bool { return d.parent.Get() == "" }, func() { d.open.Set(false) }, v.submitSave)
	}, func(palette nui.Theme) {
		ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
			nui.FormField(palette, func() nui.FormFieldOptions { return nui.FormFieldOptions{Label: locales.ApiCollectionRequestName()} }, func(field nui.Theme) {
				d.input(field, locales.ApiCollectionRequestName, locales.ApiCollectionRequestNamePlaceholder, v.submitSave)
			})
			d.destinationTree(palette, v.Data.Collection)
		})
	})
}
