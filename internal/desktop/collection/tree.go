package collection

import (
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/josexy/nuxt-ui-go/icons/lucide"

	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/store"
	apptheme "github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	"github.com/josexy/flowlens/locales"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

// A fresh immutable hierarchy is published only for a new collection
// version. Selection and opening a branch never replace its rows.
type node struct {
	row      store.CollectionRow
	children []*node
	path     string
}

func nodeID(n *node) string        { return n.row.ID }
func nodeLabel(n *node) string     { return n.row.Name }
func nodeChildren(n *node) []*node { return n.children }

type hierarchy struct {
	roots []*node
	index map[string]*node
}

func treeData(collection *store.CollectionStore, foldersOnly bool) *ui.Memo[*hierarchy] {
	version := ui.NewMemo(func() uint64 { collection.Observe(); return collection.Version })
	return ui.NewMemo(func() *hierarchy {
		version.Get()
		rows := ui.Untrack(collection.AllRows)
		h := &hierarchy{index: make(map[string]*node, len(rows))}
		for _, row := range rows {
			if foldersOnly && !row.Folder {
				continue
			}
			n := &node{row: row}
			h.index[row.ID] = n
			if row.Folder {
				n.children = []*node{}
			}
			if parent := h.index[row.ParentID]; parent != nil {
				parent.children = append(parent.children, n)
				if foldersOnly {
					n.path = parent.path + "/" + row.Name
				}
			} else {
				h.roots = append(h.roots, n)
				if foldersOnly {
					n.path = "/" + row.Name
				}
			}
		}
		return h
	})
}

func (h *hierarchy) position(id string, expanded *ui.Set[string]) int {
	if h.index[id] == nil {
		return -1
	}
	at := 0
	var walk func([]*node) bool
	walk = func(nodes []*node) bool {
		for _, n := range nodes {
			if n.row.ID == id {
				return true
			}
			at++
			if expanded.PeekHas(n.row.ID) && walk(n.children) {
				return true
			}
		}
		return false
	}
	if walk(h.roots) {
		return at
	}
	return -1
}

func (v *View) choose(id string, mods ui.Modifiers) {
	collection := v.Data.Collection
	if !collection.Exists(id) {
		return
	}
	v.cursor.Set(id)
	if !v.multi.Peek() {
		if collection.IsFolder(id) {
			collection.SelectNode(id)
		} else {
			v.open(id)
		}
		return
	}
	if mods&ui.Shift != 0 && v.anchor != "" {
		rows := collection.Rows()
		start, end := -1, -1
		for i, row := range rows {
			if row.ID == v.anchor {
				start = i
			}
			if row.ID == id {
				end = i
			}
		}
		if start >= 0 && end >= 0 {
			for _, row := range rows[min(start, end) : max(start, end)+1] {
				v.checked.Add(row.ID)
			}
			return
		}
	}
	v.anchor = id
	v.checked.Toggle(id)
}

func (v *View) tree(theme nui.Theme) {
	c := ui.Current()
	collection := v.Data.Collection
	data := treeData(collection, false)
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0)).Children(func() {
		// This slot is outside the scroller so a root drop cannot obscure
		// the first folder, even during edge scrolling.
		ui.Show(func() bool { d := v.drag.Get(); return d.active && collection.CanMoveToRoot(d.source.id) }, func() { v.rootZone(theme) })
		tree := ui.TreeBase(func() []*node { return data.Get().roots }, nodeID, nodeChildren, func(n *node, r ui.TreeRow) {
			v.row(theme, n.row, r)
		}).Expanded(collection.Expanded).Select(v.cursor).RowLabel(nodeLabel).Label(locales.MenuApiCollection).
			Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0), s.Overflow(s.Scroll))
		tree.SelectionColor(s.Transparent)
		tree.Multiselectable(v.multi.Get)
		tree.OnActivate(func(n *node) { v.choose(n.row.ID, 0) })
		tree.OnShortcut(0, ui.KeySpace, func() { v.choose(v.cursor.Peek(), 0) })
		v.list = tree
		ui.OnCleanup(func() {
			if v.list == tree {
				v.list = nil
				v.menuID = ""
				v.drag.Set(treeDrag{})
			}
		})
		ui.Watch(func() float32 { return max(32, apptheme.TextSize(c, 20)+12) }, func(h, _ float32) { tree.RowHeight(h) })
		type selection struct{ id, parent string }
		ui.Watch(func() selection {
			collection.Observe()
			id := collection.SelectedNodeID
			return selection{id, collection.ParentOf(id)}
		}, func(next, _ selection) {
			if at := data.Peek().position(next.id, collection.Expanded); at >= 0 {
				v.cursor.Set(next.id)
				tree.ScrollTo(at, 0)
			}
		})
		// Follow only the cursor's ancestors. A collapsed parent takes
		// keyboard focus without overwriting the selected request.
		ui.Watch(func() string {
			h := data.Get()
			id := v.cursor.Get()
			if h.index[id] == nil {
				if len(h.roots) > 0 {
					return nodeID(h.roots[0])
				}
				return ""
			}
			for parent := collection.ParentOf(id); parent != ""; parent = collection.ParentOf(parent) {
				if !collection.Expanded.Has(parent) {
					id = parent
				}
			}
			return id
		}, func(id, _ string) { v.cursor.Set(id) })
		ui.Watch(func() bool {
			d := v.drag.Get()
			return d.source.id != "" && (v.dragDisabled() || d.source.version != collection.Version)
		}, func(invalid, _ bool) {
			if invalid {
				v.drag.Set(treeDrag{})
			}
		})
		ui.Watch(v.menu.Get, func(open, _ bool) {
			if !open {
				v.menuID = ""
				return
			}
			if v.menuID == "" {
				v.menuID = v.cursor.Peek()
			}
			if collection.Exists(v.menuID) {
				collection.SelectNode(v.menuID)
				v.cursor.Set(v.menuID)
			}
		})
		widgets.ContextMenu(theme, tree.Element, v.menu, func() []nui.MenuItem {
			collection.Observe()
			if n := data.Get().index[v.menuID]; n != nil {
				return v.menuItems(n.row)
			}
			return nil
		}, func() nui.MenuOptions { return nui.MenuOptions{Label: collection.NodeName(v.menuID)} })
	})
}

func folderIcon(row store.CollectionRow, r ui.TreeRow) {
	ui.DynamicOn(r.Expanded, func(expanded bool) {
		row.Expanded = expanded
		ui.Icon(rowIcon(row)).Style(s.Width(20), s.Height(20), s.NoShrink(true))
	})
}

func (v *View) row(theme nui.Theme, row store.CollectionRow, r ui.TreeRow) {
	id := row.ID
	selected := func() bool {
		if v.multi.Get() {
			return v.checked.Has(id)
		}
		v.Data.Collection.Observe()
		return v.Data.Collection.SelectedNodeID == id
	}
	item := r.Element().AccessSelected(selected)
	// Use the nested Nuxt Tree spacing. Guides span the whole virtual row,
	// while only the inset surface shows hover, selection and drop feedback.
	const indent, guideInset = 26, 6
	depth := r.Depth()
	if depth > 0 {
		ui.Effect(func() { theme.Get(); item.Repaint() })
		item.Draw(func(p *ui.Painter, bounds ui.Rect) {
			t := theme.Peek()
			for level := range depth {
				offset := float32((level+1)*indent-guideInset) * t.Density
				if offset >= bounds.W {
					break
				}
				p.Fill(ui.Rect{X: bounds.X + offset, Y: bounds.Y, W: 1, H: bounds.H}, t.Border, 0)
			}
		})
	}
	hovered := ui.NewSignal(false)
	line := ui.Row().Style(s.Grow(1), s.Basis(0), s.AlignSelf(s.Stretch), s.MinWidth(0), s.Align(s.Center),
		s.MarginY(1), s.MarginStart(func() float32 { return float32(depth*indent) * theme.Get().Density }),
		s.Gap(6), s.Padding(0, 7), s.Radius(6), s.Dynamic(func() s.Attr {
			t, d := theme.Get(), v.drag.Get()
			fg, bg, ring, opacity := t.Text, s.Transparent, s.Transparent, float32(1)
			if hovered.Get() {
				fg, bg = t.Highlighted, t.Elevated.Alpha(.5)
			}
			if selected() {
				fg, bg = t.Primary, t.Elevated
			}
			if r.Selected() && v.list != nil && v.list.FocusVisible() {
				ring = t.Primary
			}
			if d.active && d.source.id == id {
				opacity = .5
			}
			if d.active && d.target == id {
				bg, ring = t.Primary.Alpha(.1).Over(t.Background), t.Primary
			}
			return s.Of(s.TextColor(fg), s.Background(bg), s.BorderWidth(1), s.BorderColor(ring), s.Opacity(opacity))
		})).OnHover(hovered.Set).OnMenuPress(func(ui.Point) { v.menuID = id })
	v.bindRowDrag(line, id, func(mods ui.Modifiers) {
		v.list.Focus()
		v.choose(id, mods)
		if row.Folder && !v.multi.Peek() {
			r.Toggle()
		}
	})
	if row.Folder {
		v.target(line, id, row.HasChildren)
	}
	line.Children(func() {
		ui.Show(v.multi, func() {
			check := ui.NewSignal(v.checked.PeekHas(id))
			ui.Watch(func() bool { return v.checked.Has(id) }, func(on, _ bool) { check.Set(on) })
			nui.Checkbox(theme, check, nui.CheckboxOptions{}).Label(func() string { return locales.ApiCollectionSelectItem(row.Name) }).IgnoreInput(true).TabStop(false).AccessHidden(true)
		})
		ui.Row().Style(s.NoShrink(true), s.TextColor(func() s.Color { return theme.Get().Muted })).Children(func() { folderIcon(row, r) })
		if !row.Folder {
			requestMethod(row)
		}
		ui.Text(row.Name).Style(s.SingleLine(true), s.Shrink(1), s.MinWidth(0), apptheme.FontSize(14))
		if row.Folder {
			ui.Row().Style(s.NoShrink(true), s.MinHeight(20), s.MinWidth(20), s.Padding(0, 6), s.Radius(10), s.Align(s.Center), s.Justify(s.Center), s.Background(func() s.Color { return theme.Get().Elevated })).Label("child-count").Children(func() {
				ui.Text(strconv.Itoa(row.Children)).Style(apptheme.FontSize(14), s.TextColor(func() s.Color { return theme.Get().Muted }))
			})
			if row.HasChildren {
				ui.Box().Style(s.Grow(1))
				ui.Icon(lucide.ChevronDown()).Style(s.Width(20), s.Height(20), s.NoShrink(true), s.Rotate(func() float32 {
					if r.Expanded() {
						return 180
					}
					return 0
				})).OnClick(func() {
					v.list.Focus()
					v.cursor.Set(id)
					r.Toggle()
				})
			}
		}
	})
	nui.Tooltip(theme, line, row.Name, func() nui.TooltipOptions {
		return nui.TooltipOptions{Disabled: v.drag.Get().active || v.menu.Get() || v.create.open.Get() || v.renaming.open.Get()}
	})
}

// MyGo cancels the row's click when a drag starts. Capture the identity at
// press so a refresh before the drag threshold cannot move a replacement.
func (v *View) bindRowDrag(line ui.Element, id string, click func(ui.Modifiers)) {
	var source collectionDrag
	var mods ui.Modifiers
	line.OnClick(func() { click(mods) }).OnPointer(func(e ui.PointerEvent) {
		if e.Kind != ui.PointerPress || e.Button != 0 {
			return
		}
		mods = e.Mods
		source = collectionDrag{}
		if !v.dragDisabled() {
			source = collectionDrag{owner: v, id: id, version: v.Data.Collection.Version}
			v.drag.Set(treeDrag{source: source})
		}
	}).DragFrom(func() any {
		if source.id == "" || source != v.drag.Peek().source || v.dragDisabled() || source.version != v.Data.Collection.Version {
			return nil
		}
		return source
	}).OnDragging(func(active bool) {
		if source != v.drag.Peek().source {
			return
		}
		// MyGo clears feedback before delivering OnDrop. Keep the
		// validated payload through that callback.
		v.drag.Set(treeDrag{source: source, active: active})
		if !active && v.list != nil {
			v.list.Focus()
		}
	})
}

func (v *View) target(el ui.Element, parent string, hasChildren bool) {
	c := ui.Current()
	var timer func()
	cancel := func() {
		if timer != nil {
			timer()
			timer = nil
		}
	}
	ui.OnCleanup(cancel)
	el.OnDragOver(func(source collectionDrag, over bool) {
		cancel()
		d := v.drag.Peek()
		if !d.active || source != d.source {
			return
		}
		d.target, d.root = "", false
		if over && v.canDrop(source, parent) {
			d.target, d.root = parent, parent == ""
			if hasChildren && !v.Data.Collection.Expanded.PeekHas(parent) {
				timer = c.After(dragExpandDelay, func() {
					timer = nil
					d := v.drag.Peek()
					if d.active && d.target == parent && v.canDrop(source, parent) {
						v.Data.Collection.Expanded.Add(parent)
					}
				})
			}
		}
		v.drag.Set(d)
	}).OnDrop(func(source collectionDrag, _ ui.Point) {
		if v.canDrop(source, parent) {
			v.drag.Set(treeDrag{})
			v.move(source.id, parent)
		}
	})
}

func (v *View) rootZone(theme nui.Theme) {
	zone := ui.Row().Label(locales.ApiCollectionMoveToRoot).Style(s.Height(rootZoneHeight), s.NoShrink(true), s.Margin(0, 6, 4, 6), s.Padding(0, 10), s.Align(s.Center), s.Gap(6), s.BorderStyle(s.Dashed), s.BorderWidth(1), s.Dynamic(func() s.Attr {
		t := theme.Get()
		bg, ring := t.Elevated, t.BorderAccented
		if v.drag.Get().root {
			bg, ring = t.Accented, t.Primary
		}
		return s.Of(s.Background(bg), s.BorderColor(ring), s.Radius(t.Radius))
	}))
	v.target(zone, "", false)
	zone.Children(func() {
		ui.Icon(lucide.FolderOpen()).Style(s.Width(14), s.Height(14), s.TextColor(func() s.Color { return theme.Get().Muted }))
		ui.Text(locales.ApiCollectionMoveToRoot).Style(apptheme.FontSize(14), s.TextColor(func() s.Color { return theme.Get().Text }))
	})
}
