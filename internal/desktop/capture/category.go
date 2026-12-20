package capture

import (
	"context"
	"maps"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"

	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/logic"
	"github.com/josexy/flowlens/internal/desktop/runtime"
	"github.com/josexy/flowlens/internal/desktop/store"
	apptheme "github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	"github.com/josexy/flowlens/locales"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

// categoryRefreshInterval limits tree rebuilds from live traffic updates.
const categoryRefreshInterval = 250 * time.Millisecond

const (
	sectionHost      = "host"
	sectionProcess   = "process"
	sectionStructure = "structure"
)

// categoryView retains navigation, with derived data only while visible.
type categoryView struct {
	search                                            *ui.Signal[string]
	sections                                          *ui.Signal[[]string]
	expanded, hostSelection, processSelection         *ui.Set[string]
	hostActive, processActive, activeNode, activeLeaf *ui.Signal[string]
	scroll                                            *ui.ScrollState
	hostView, processView, structureView              categoryViewport
	hostList                                          *ui.ListElement[logic.HostSummaryItem, string]
	processList                                       *ui.ListElement[logic.ProcessSummaryItem, string]
	tree                                              *ui.TreeElement[*logic.StructureNode, string]
	timer                                             func()
	wake, versionUI, treeVersion, facetVersion        *ui.Signal[uint64]
	menu                                              *ui.Signal[bool]
	target                                            *logic.StructureNode

	context                             string
	version                             uint64
	computed                            time.Time
	selectedHosts                       []string
	selectedProcessKeys                 []string
	entryCount                          int
	roots                               []*logic.StructureNode
	structureOpen                       bool
	pathHosts                           map[string]bool
	cancelTree                          func()
	baseVersion                         uint64
	ready                               bool
	fallback                            string
	query, sourceSearch, sourceTab      string
	sourceInterval                      logic.TimelineSpan
	hosts                               []logic.HostSummaryItem
	processes                           []logic.ProcessSummaryItem
	filteredHosts                       []logic.HostSummaryItem
	filteredProcesses                   []logic.ProcessSummaryItem
	filteredRoots                       []*logic.StructureNode
	facetBuilds, rootBuilds, itemBuilds int
}

func newCategoryView() categoryView {
	return categoryView{search: ui.NewSignal(""), sections: ui.NewSignalFunc([]string{sectionHost, sectionProcess, sectionStructure}, slices.Equal[[]string]),
		expanded: ui.NewSet[string](), hostSelection: ui.NewSet[string](), processSelection: ui.NewSet[string](),
		hostActive: ui.NewSignal(""), processActive: ui.NewSignal(""), activeNode: ui.NewSignal(""), activeLeaf: ui.NewSignal(""),
		scroll: ui.NewScrollState(), menu: ui.NewSignal(false), wake: ui.NewSignal(uint64(0)),
		versionUI: ui.NewSignal(uint64(0)), treeVersion: ui.NewSignal(uint64(0)), facetVersion: ui.NewSignal(uint64(0))}
}

// CategorySource is the traffic a category view summarizes.
type categorySource struct {
	key      string
	label    string
	fallback string
	filter   *store.FilterStore
	focus    func(id uint64)
}

func (w *Workspace) categoryDataset() *categorySource {
	fallback := locales.CategoryProcessUnidentified()
	if key, open := w.selectedHistory(); open {
		history := w.Data.History
		if history.Traffic.Key != key {
			return nil
		}
		label := key
		if metadata := history.MetadataFor(key); metadata != nil {
			label = historyLabel(metadata)
		}
		return &categorySource{
			key: "history:" + key, label: locales.CategorySourceHistory(label), filter: history.Filter,
			fallback: fallback, focus: history.Traffic.FocusEntry,
		}
	}
	traffic := w.Data.Traffic
	return &categorySource{key: "capture", label: locales.CategorySourceCapture(), fallback: fallback, filter: w.Data.Filter, focus: traffic.FocusEntry}
}

func (v *categoryView) refresh(c *ui.Context, source *categorySource, jobs *runtime.Jobs) {
	filter := source.filter
	version, baseVersion := filter.Version(), filter.BaseVersion()
	query := strings.ToLower(strings.TrimSpace(v.search.Peek()))
	changedContext := source.key != v.context
	changedSelection := !slices.Equal(v.selectedHosts, filter.SelectedHosts) ||
		!slices.Equal(v.selectedProcessKeys, filter.SelectedProcessKeys)
	changedLocale := source.fallback != v.fallback
	changedQuery := query != v.query
	open := slices.Contains(v.sections.Peek(), sectionStructure)
	changedStructure := open != v.structureOpen
	interval := filter.TimeSelection()
	changedFilter := filter.SearchText != v.sourceSearch || filter.ActiveTab != v.sourceTab || interval != v.sourceInterval
	changePaths := open && v.pathHosts != nil && !maps.Equal(v.pathHosts, v.structureHosts())
	if v.ready && !changedContext && !changedSelection && !changedLocale && !changedQuery && !changedStructure && !changePaths && version == v.version && baseVersion == v.baseVersion {
		return
	}
	now := c.Now()
	if v.ready && !changedContext && !changedSelection && !changedLocale && !changedQuery && !changedFilter && !changedStructure && source.key == "capture" {
		if remaining := categoryRefreshInterval - now.Sub(v.computed); remaining > 0 {
			if v.timer == nil {
				v.timer = c.After(remaining, func() { v.timer = nil; v.wake.Set(v.wake.Peek() + 1) })
			}
			return
		}
	}
	if changedContext {
		v.reset()
	}
	if v.timer != nil {
		v.timer()
		v.timer = nil
	}
	reopened := !v.ready
	facetsChanged := reopened || changedContext || changedSelection || changedLocale || baseVersion != v.baseVersion
	rootsChanged := changedStructure || open && (reopened || version != v.version || changePaths)

	// Base is borrowed until the filter's next refresh; keep only its size.
	base := filter.Base()
	v.entryCount = len(base)
	if facetsChanged {
		v.hosts, v.processes = logic.BuildCategoryFacets(base, toSet(filter.SelectedHosts), toSet(filter.SelectedProcessKeys), source.fallback)
		v.facetBuilds++
		v.selectedHosts, v.selectedProcessKeys = slices.Clone(filter.SelectedHosts), slices.Clone(filter.SelectedProcessKeys)
		v.hostSelection.Replace(filter.SelectedHosts...)
		v.processSelection.Replace(filter.SelectedProcessKeys...)
	}
	if rootsChanged {
		v.stopTree()
		if !changePaths || version != v.version || !open {
			v.roots = nil
		}
		if open {
			v.buildTree(jobs, source, version, reopened)
		}
	}
	v.structureOpen = open
	if facetsChanged || changedQuery {
		v.filteredHosts = logic.FilterHostSummary(v.hosts, query)
		v.filteredProcesses = logic.FilterProcessSummary(v.processes, query)
		v.itemBuilds += 2
		v.facetVersion.Set(v.facetVersion.Peek() + 1)
	}
	if rootsChanged || changedQuery {
		v.filteredRoots = logic.FilterStructureByHost(v.roots, query)
		v.closeMenu()
		v.treeVersion.Set(v.treeVersion.Peek() + 1)
	}
	v.context, v.version, v.baseVersion, v.computed = source.key, version, baseVersion, now
	v.fallback, v.query = source.fallback, query
	v.sourceInterval = interval
	v.sourceSearch, v.sourceTab, v.ready = filter.SearchText, filter.ActiveTab, true
	v.versionUI.Set(v.versionUI.Peek() + 1)
}

// Remember the host of a collapsed descendant too, so temporarily filtering
// its parent out doesn't discard the user's expansion or active leaf.
func (v *categoryView) structureHosts() map[string]bool {
	hosts := make(map[string]bool)
	for _, key := range append(v.expanded.PeekKeys(), v.activeLeaf.Peek()) {
		if key != "" {
			host, _, _ := strings.Cut(key, "/")
			hosts[host] = true
		}
	}
	return hosts
}

func (v *categoryView) stopTree() {
	if v.cancelTree != nil {
		v.cancelTree()
		v.cancelTree = nil
	}
	v.pathHosts = nil
}

func (v *categoryView) buildTree(jobs *runtime.Jobs, source *categorySource, version uint64, reopened bool) {
	rows := source.filter.Filtered()
	v.rootBuilds++
	if source.filter.ProcessingPolicy() != logic.TrafficSnapshot || len(rows) <= store.TrafficEntryCap {
		v.roots = logic.BuildStructureTree(rows)
		if reopened {
			v.pruneIntent()
		}
		return
	}
	const job = "capture/category/structure"
	paths := v.structureHosts()
	v.pathHosts = paths
	v.cancelTree = func() { jobs.Cancel(job) }
	// Snapshot only immutable pointers. The filter owns and reuses the slice.
	rows = slices.Clone(rows)
	runtime.Run(jobs, job, func(ctx context.Context) ([]*logic.StructureNode, error) {
		return logic.BuildStructureBranches(ctx, rows, paths)
	}, func(roots []*logic.StructureNode, err error) {
		v.cancelTree = nil
		if err != nil || !v.ready || !v.structureOpen || v.context != source.key || source.filter.Version() != version {
			return
		}
		v.roots = roots
		if reopened {
			v.pruneIntent()
		}
		v.filteredRoots = logic.FilterStructureByHost(roots, v.query)
		v.closeMenu()
		v.treeVersion.Set(v.treeVersion.Peek() + 1)
		v.versionUI.Set(v.versionUI.Peek() + 1)
	})
}

// releaseDerived preserves same-source navigation, but retains no derived
// records, tree nodes, prepared item data, list callbacks or anchor handles.
func (v *categoryView) releaseDerived() {
	v.stopTree()
	v.structureOpen = false
	v.ready = false
	v.entryCount, v.roots, v.filteredRoots = 0, nil, nil
	v.hosts, v.filteredHosts, v.processes, v.filteredProcesses = nil, nil, nil, nil
	v.selectedHosts, v.selectedProcessKeys = nil, nil
	v.hostSelection.Replace()
	v.processSelection.Replace()
	if v.timer != nil {
		v.timer()
		v.timer = nil
	}
	v.closeMenu()
}

func (v *categoryView) closeMenu() {
	v.menu.Set(false)
	v.target = nil
}

// reset also discards navigation in the previous source.
func (v *categoryView) reset() {
	v.releaseDerived()
	v.context, v.version, v.computed = "", 0, time.Time{}
	v.expanded.Replace()
	v.hostActive.Set("")
	v.processActive.Set("")
	v.activeNode.Set("")
	v.activeLeaf.Set("")
	v.scroll.ScrollTo(0, 0)
}

func (v *categoryView) pruneIntent() {
	missing := make(map[string]bool, v.expanded.PeekLen()+2)
	for _, key := range v.expanded.PeekKeys() {
		missing[key] = true
	}
	missing[v.activeLeaf.Peek()], missing[v.activeNode.Peek()] = true, true
	var visit func([]*logic.StructureNode)
	visit = func(nodes []*logic.StructureNode) {
		for _, node := range nodes {
			delete(missing, node.Key)
			visit(node.Children)
		}
	}
	visit(v.roots)
	for key := range missing {
		v.expanded.Delete(key)
	}
	if missing[v.activeLeaf.Peek()] {
		v.activeLeaf.Set("")
	}
	if missing[v.activeNode.Peek()] {
		v.activeNode.Set("")
	}
}

// CategorySidebarHidden is called on the main thread when the sidebar leaves
// view. Applied filters and same-source navigation remain available on return.
func (w *Workspace) CategorySidebarHidden() {
	w.category.releaseDerived()
}

func toSet(values []string) map[string]bool {
	set := make(map[string]bool, len(values))
	for _, value := range values {
		set[value] = true
	}
	return set
}

func (v *categoryView) facets(_ *store.FilterStore) ([]logic.HostSummaryItem, []logic.ProcessSummaryItem) {
	return v.filteredHosts, v.filteredProcesses
}

// CategorySidebar builds the Categories section's sidebar.
func (w *Workspace) CategorySidebar(theme nui.Theme) {
	v := &w.category
	c := ui.Current()
	ui.OnCleanup(w.CategorySidebarHidden)
	dataset := ui.NewMemoFunc(func() *categorySource {
		w.Data.Workbench.Observe()
		if history := w.Data.History; history != nil {
			history.Observe()
			history.Traffic.ObserveEntries()
		}
		return w.categoryDataset()
	}, nil)
	ui.WatchFunc(func() *categorySource {
		v.wake.Get()
		v.search.Get()
		v.sections.Get()
		if w.Data.ShuttingDown() {
			return nil
		}
		source := dataset.Get()
		if source != nil {
			source.filter.Observe()
			if source.key == "capture" {
				w.Data.Traffic.ObserveEntries()
			} else {
				v.expanded.Len()
			}
		}
		return source
	}, func(source, _ *categorySource) {
		if source == nil {
			v.releaseDerived()
			v.versionUI.Set(v.versionUI.Peek() + 1)
			return
		}
		v.refresh(c, source, w.Data.Runtime.Jobs)
	}, nil)
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0)).Children(func() {
		bg := s.Background(func() s.Color { return theme.Get().Elevated })
		border := s.BorderColor(func() s.Color { return theme.Get().Border })
		ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.MinHeight(32), s.Align(s.Center), s.Padding(0, 8), bg, s.BorderWidth(0, 0, 1, 0), border).Children(func() {
			ui.Text(func() string {
				if source := dataset.Get(); source != nil {
					return source.label
				}
				return ""
			}).Style(s.SingleLine(true), s.Shrink(1), s.MinWidth(0), apptheme.FontSize(14), s.FontWeight(600), s.TextColor(func() s.Color { return theme.Get().Muted }))
		})
		ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
			ui.DynamicOn(func() string {
				v.versionUI.Get()
				if !v.ready {
					return "unsupported"
				}
				if v.entryCount == 0 {
					return "empty"
				}
				if v.query != "" && len(v.filteredHosts)+len(v.filteredProcesses)+len(v.filteredRoots) == 0 {
					return "no-matches"
				}
				return v.context
			}, func(key string) {
				switch key {
				case "unsupported", "empty", "no-matches":
					text := locales.CategoryUnsupported
					switch key {
					case "empty":
						text = locales.CategoryEmpty
					case "no-matches":
						text = locales.CategoryEmptyFiltered
					}
					ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Padding(16)).Children(func() {
						ui.Text(text).Style(apptheme.FontSize(14), s.TextAlign(s.Center), s.TextColor(func() s.Color { return theme.Get().Muted }))
					})
				default:
					w.categoryBody(theme, dataset.Peek())
				}
			})
		})
		ui.Box().Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(6, 8), bg, s.BorderWidth(1, 0, 0, 0), border).Children(func() {
			nui.Input(theme, v.search, func() nui.InputOptions {
				return nui.InputOptions{Label: locales.CategorySearchPlaceholder(), Placeholder: locales.CategorySearchPlaceholder(), Leading: lucide.Search(), Clearable: true, ClearLabel: locales.ToolbarClear()}
			})
		})
	})
}

func (w *Workspace) categoryBody(theme nui.Theme, source *categorySource) {
	v := &w.category
	outer := ui.ScrollView().TrackScroll(v.scroll).Style(s.Width(s.Fill), s.Height(s.Fill)).Label(locales.CategoryTitle)
	outer.Children(func() {
		hosts := func() []logic.HostSummaryItem { v.facetVersion.Get(); return v.filteredHosts }
		processes := func() []logic.ProcessSummaryItem { v.facetVersion.Get(); return v.filteredProcesses }
		section := func(id, label string, empty func() bool, build func(nui.Theme)) nui.AccordionItem {
			item := nui.AccordionItem{ID: id, Label: label, Content: func(theme nui.Theme) {
				ui.Show(empty, func() {
					ui.Text(locales.CategoryEmptyFiltered).Style(s.Width(s.Fill), s.TextAlign(s.Center), apptheme.FontSize(14),
						theme.Style(func(t nui.Tokens) s.Attr { return s.Of(s.Padding(24*t.Density, 8), s.TextColor(t.Muted)) }))
				}, func() { build(theme) })
			}}
			if id != sectionStructure {
				item.Slots = nui.Slots{nui.Body: s.Padding(func() float32 { return 4 * theme.Get().Density })}
			}
			return item
		}
		nui.Accordion(theme, v.sections, func() []nui.AccordionItem {
			return []nui.AccordionItem{
				section(sectionHost, locales.CategoryHost(), func() bool { return len(hosts()) == 0 }, func(theme nui.Theme) {
					v.hostList = categoryList(theme, outer, v.scroll, &v.hostView, locales.CategoryHost, hosts, v.hostActive, v.hostSelection,
						func(host logic.HostSummaryItem) string { return host.Host }, func(host logic.HostSummaryItem) string { return host.Host }, source.filter.ToggleHost,
						func(logic.HostSummaryItem) { categoryIcon(theme, lucide.Globe()) })
					ui.OnCleanup(func() { v.hostList = nil })
				}),
				section(sectionProcess, locales.CategoryProcess(), func() bool { return len(processes()) == 0 }, func(theme nui.Theme) {
					v.processList = categoryList(theme, outer, v.scroll, &v.processView, locales.CategoryProcess, processes, v.processActive, v.processSelection,
						func(p logic.ProcessSummaryItem) string { return p.ProcessKey }, func(p logic.ProcessSummaryItem) string { return p.Label }, source.filter.ToggleProcess,
						func(p logic.ProcessSummaryItem) {
							if p.Kind == logic.ProcessResolved && w.Table.deps.Icons != nil {
								widgets.ProcessIcon(w.Table.deps.Icons, func() string { return p.IconKey }, 20, theme).Style(appthemeSize(20))
							} else {
								categoryIcon(theme, lucide.AppWindow())
							}
						})
					ui.OnCleanup(func() { v.processList = nil })
				}),
				section(sectionStructure, locales.CategoryStructure(), func() bool {
					v.treeVersion.Get()
					return len(v.filteredRoots) == 0
				}, func(theme nui.Theme) { w.categoryStructure(theme, source, outer) }),
			}
		}, nui.AccordionOptions{Multiple: true, Decoration: nui.Decoration{Slots: nui.Slots{
			nui.Trigger: s.Padding(6, 12),
			// A virtual list can occupy thousands of rows in the shared scroll
			// range. Do not animate a snapshot of it after its controls unmount.
			nui.Body: s.Of(s.Padding(0), ui.Animate(nil)),
		}}}).Style(s.Width(s.Fill), s.NoShrink(true))
	})
}

func leafIcon(node *logic.StructureNode) *ui.SVG {
	if node.TrafficKind == "raw-tcp" {
		return lucide.PlugZap()
	}
	media, _, _ := strings.Cut(strings.ToLower(node.ContentType), ";")
	media = strings.TrimSpace(media)
	switch {
	case strings.HasPrefix(media, "image/"):
		return lucide.Image()
	case strings.HasPrefix(media, "text/") || strings.Contains(media, "javascript") || strings.Contains(media, "json") || strings.Contains(media, "xml") || strings.Contains(media, "css") || strings.Contains(media, "yaml") || strings.Contains(media, "toml"):
		return lucide.Code()
	default:
		return lucide.File()
	}
}

func structureIcon(node *logic.StructureNode, expanded bool) *ui.SVG {
	switch node.Type {
	case logic.StructureHost:
		return lucide.Globe()
	case logic.StructureSegment:
		switch {
		case node.TrafficKind == "raw-tcp":
			return lucide.Network()
		case expanded:
			return lucide.FolderOpen()
		default:
			return lucide.Folder()
		}
	default:
		return leafIcon(node)
	}
}

func (w *Workspace) categoryStructure(theme nui.Theme, source *categorySource, outer ui.Element) {
	c := ui.Current()
	v := &w.category
	nodes := func() []*logic.StructureNode { v.treeVersion.Get(); return v.filteredRoots }
	// Count visible nodes only. Keep the actual hierarchy in logic and
	// let the keyed tree virtualize the same expanded branches.
	var count func([]*logic.StructureNode) int
	count = func(items []*logic.StructureNode) int {
		n := len(items)
		for _, node := range items {
			if len(node.Children) > 0 && v.expanded.Has(node.Key) {
				n += count(node.Children)
			}
		}
		return n
	}
	n := ui.NewMemo(func() int { return count(nodes()) })
	activate := func(node *logic.StructureNode) {
		if node.Type != logic.StructureLeaf {
			v.expanded.Toggle(node.Key)
			return
		}
		v.activeLeaf.Set(node.Key)
		if len(node.EntryIDs) > 0 {
			source.focus(node.EntryIDs[0])
		}
	}
	v.structureView.build(theme, outer, v.scroll, n.Get, func() (ui.Element, func(int, s.Alignment, ...ui.Animation)) {
		tree := ui.TreeBase(nodes, func(node *logic.StructureNode) string { return node.Key }, func(node *logic.StructureNode) []*logic.StructureNode {
			return node.Children
		}, func(node *logic.StructureNode, r ui.TreeRow) {
			active := func() bool { return v.activeLeaf.Get() == node.Key }
			row := widgets.TreeRow(theme, v.tree.Element, r, active)
			row.OnClick(func() {
				v.tree.Focus(ui.FocusOptions{PreventScroll: true})
				v.activeNode.Set(node.Key)
				activate(node)
			})
			row.Children(func() {
				ui.DynamicOn(r.Expanded, func(open bool) { categoryIcon(theme, structureIcon(node, open)) })
				categoryLabel(node.Label)
				if r.HasChildren() {
					widgets.TreeChevron(r)
				}
			})
			if node.Type == logic.StructureLeaf {
				row.OnMenuPress(func(ui.Point) { v.target = node })
				ui.OnCleanup(func() {
					if v.target == node {
						v.closeMenu()
					}
				})
			}
		}).Expanded(v.expanded).Select(v.activeNode).RowLabel(func(node *logic.StructureNode) string { return node.Label }).
			Label(func() string { return locales.CategoryTitle() + ": " + locales.CategoryStructure() })
		v.tree = tree
		tree.KeepOffset(true).SelectionColor(s.Transparent)
		tree.OnActivate(activate)
		tree.OnShortcut(0, ui.KeySpace, func() {
			if node := structureByKey(v.filteredRoots, v.activeNode.Peek()); node != nil {
				activate(node)
			}
		})
		ui.Watch(func() float32 { return apptheme.TextSize(c, 20) + 12*theme.Get().Density }, func(h, _ float32) { tree.RowHeight(h) })
		ui.WatchFunc(nodes, func(items, _ []*logic.StructureNode) {
			// Search can hide the keyboard cursor while the selected request
			// and its expansion path still belong to the same source.
			id := v.activeNode.Peek()
			if len(items) > 0 && (id == "" || structureByKey(items, id) == nil) {
				v.activeNode.Set(items[0].Key)
			}
		}, nil)
		ui.Watch(v.menu.Get, func(open, _ bool) {
			if !open {
				v.target = nil
				return
			}
			if v.target == nil {
				v.target = structureByKey(v.filteredRoots, v.activeNode.Peek())
				if v.target != nil && v.target.Type != logic.StructureLeaf {
					v.target = nil
				}
			}
		})
		widgets.ContextMenu(theme, tree.Element, v.menu, func() []nui.MenuItem {
			w.activeTable().revision.Get()
			if v.target == nil {
				return nil
			}
			return w.categoryLeafMenuItems(v.target)
		}, func() nui.MenuOptions {
			if v.target != nil {
				return nui.MenuOptions{Label: v.target.Label}
			}
			return nui.MenuOptions{}
		})
		ui.OnCleanup(func() {
			v.closeMenu()
			if v.tree == tree {
				v.tree = nil
			}
		})
		return tree.Element, tree.ScrollTo
	})
}

func structureByKey(items []*logic.StructureNode, key string) *logic.StructureNode {
	for _, node := range items {
		if node.Key == key {
			return node
		}
		if found := structureByKey(node.Children, key); found != nil {
			return found
		}
	}
	return nil
}

// categoryLeafMenuItems are the actions on a leaf's entries, as the
// traffic menu's.
func (w *Workspace) categoryLeafMenuItems(node *logic.StructureNode) []nui.MenuItem {
	table := w.activeTable()
	wanted := make(map[uint64]bool, len(node.EntryIDs))
	for _, id := range node.EntryIDs {
		wanted[id] = true
	}
	entries := make([]*logic.TrafficEntry, 0, len(node.EntryIDs))
	for _, entry := range table.rows {
		if wanted[entry.ID] {
			entries = append(entries, entry)
		}
	}
	return table.guardActions(table.entryMenuItems(entries), entries, false)
}

func (w *Workspace) activeTable() *Table {
	if _, open := w.selectedHistory(); open {
		return w.HistoryTable
	}
	return w.Table
}
