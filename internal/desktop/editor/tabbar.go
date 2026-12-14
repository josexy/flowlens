package editor

import (
	"slices"
	"time"

	s "github.com/egoist/mygo/style"

	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/logic"
	"github.com/josexy/flowlens/internal/desktop/shortcuts"
	apptheme "github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	"github.com/josexy/flowlens/locales"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

const (
	tabBarHeight  float32 = 30
	tabMinWidth   float32 = 108
	tabMaxWidth   float32 = 220
	tabScrollStep float32 = 220
)

// tabDrag is a workspace tab being dragged along the strip.
type tabDrag struct {
	key string
	// from is where the tab was among the workspace's tabs, target where it
	// would drop now.
	from, target int
	// width is the dragged tab's width, which its neighbors slide by.
	width float32
	// scrolled is how far the strip was scrolled when the drag began.
	scrolled float32
	offset   float32
}

// tabStrip holds only mounted geometry. Drag cancellation cannot reorder
// a tab after the strip or one of its targets has been replaced.
type tabStrip struct {
	*Editor
	strip  ui.Element
	widths map[string]float32
	drag   *ui.Signal[tabDrag]
	reveal uint64
}

// TabBar builds the strip of workspace tabs.
func (e *Editor) TabBar(theme nui.Theme) {
	e.declareShortcuts()
	c := ui.Current()
	ws := e.Data.Workspace
	bar := &tabStrip{Editor: e, widths: map[string]float32{}, drag: ui.NewSignal(tabDrag{})}
	scroll := e.tabScroll
	ui.Row().Key("workspace-tabs").Style(s.Width(s.Fill), s.Height(func() float32 { return max(tabBarHeight, apptheme.TextSize(c, 14)*1.5+8) }),
		s.NoShrink(true), s.Align(s.Stretch), s.PaddingBottom(1), s.Background(func() s.Color { return theme.Get().Background })).Children(func() {
		ui.Show(func() bool { return scroll.X() > 0 }, func() { bar.scrollButton(theme, "tabs-left", lucide.ChevronLeft(), -tabScrollStep) })
		// Extend the scroller over the toolbar divider. Moving only the active
		// line would clip its top edge at the scroll viewport.
		bar.strip = widgets.HorizontalWheel(ui.ScrollView().Key("tab-scroll").Style(s.Direction(s.Horizontal), s.Overflow(s.ScrollX), s.Shrink(1), s.MinWidth(0), s.MarginTop(-1)).Scrollbars(false), scroll, func() { bar.reveal++ })
		bar.strip.Children(func() {
			ui.Row().Style(s.Height(s.Fill)).Children(func() {
				tabs := ui.NewMemoFunc(func() []*logic.WorkspaceTab { ws.Observe(); return ws.Tabs }, slices.Equal)
				ui.WatchFunc(tabs.Get, func(_, _ []*logic.WorkspaceTab) { bar.drag.Set(tabDrag{}) }, nil)
				ui.For(tabs, func(tab *logic.WorkspaceTab) string { return tab.Key }, func(tab *logic.WorkspaceTab) { bar.tab(theme, tab) })
			})
		})
		ui.Show(func() bool { return scroll.X() < scroll.MaxX() }, func() { bar.scrollButton(theme, "tabs-right", lucide.ChevronRight(), tabScrollStep) })
		e.newButton(theme)
		// Paint one continuous divider above all tab backgrounds. At fractional
		// scales the border and the scroll viewport can round to different pixels.
		ui.Box().IgnoreInput(true).Style(s.Position(s.Absolute), s.Bottom(0), s.Left(0), s.Right(0), s.Height(1), s.ZIndex(2), s.Background(func() s.Color { return theme.Get().Border }))
	})
	if e.Host.Dialogs != nil {
		e.Host.Dialogs(theme)
	}
}

func tabStripButton(theme nui.Theme, key string, label func() string, icon *ui.SVG, width float32) ui.Element {
	button := ui.ButtonBase().Key(key).Style(s.Width(width), s.Height(s.Fill), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center),
		theme.Style(func(t nui.Tokens) s.Attr {
			highlight := s.Of(s.Background(t.Elevated), s.TextColor(t.Text))
			return s.Of(s.TextColor(t.Muted), s.Hover(highlight), s.Pressed(highlight), s.FocusVisible(highlight))
		})).Label(label)
	button.Children(func() { ui.Icon(icon).Style(s.Width(14), s.Height(14)) })
	return button
}

func (b *tabStrip) scrollButton(theme nui.Theme, key string, icon *ui.SVG, delta float32) {
	button := tabStripButton(theme, key, func() string { return key }, icon, 26)
	var left float32
	if delta > 0 {
		left = 1
	}
	button.Style(s.BorderWidth(0, 1, 0, left), s.BorderColor(func() s.Color { return theme.Get().Border })).OnClick(func() {
		b.reveal++
		b.tabScroll.ScrollTo(max(0, b.tabScroll.X()+delta), b.tabScroll.Y(), ui.Smooth)
	})
}

func (e *Editor) newButton(theme nui.Theme) {
	ws := e.Data.Workspace
	anchor := tabStripButton(theme, "tabs-new", locales.WorkspaceTabBarNew, lucide.Plus(), 30)
	widgets.DropdownMenu(theme, anchor, e.newMenu, func() []nui.MenuItem {
		return []nui.MenuItem{
			{ID: "http", Label: locales.WorkspaceTabBarNewHttp(), Shortcut: e.menuShortcut(shortcuts.WorkspaceNewHTTPRequest), OnSelect: func() { ws.CreateHTTPRequestTab(logic.DraftNew, nil) }},
			{ID: "ws", Label: locales.WorkspaceTabBarNewWs(), Shortcut: e.menuShortcut(shortcuts.WorkspaceNewWebSocket), OnSelect: func() { ws.CreateWebSocketClientTab(logic.DraftNew, nil) }},
			{ID: "grpc", Label: locales.GrpcNew(), Shortcut: e.menuShortcut(shortcuts.WorkspaceNewGRPC), OnSelect: func() { e.OpenGRPC(nil) }},
		}
	}, func() nui.MenuOptions {
		return nui.MenuOptions{Label: locales.WorkspaceTabBarNew(), Placement: nui.Set(nui.BottomEnd)}
	})
}

func (b *tabStrip) tab(theme nui.Theme, tab *logic.WorkspaceTab) {
	ws := b.Data.Workspace
	key := tab.Key
	active := ui.NewMemo(func() bool { ws.Observe(); return ws.ActiveKey == key })
	index := func() int { return slices.Index(ws.Tabs, tab) }
	title := func() string { ws.Observe(); ws.ObserveDraft(key); return DisplayTitle(tab) }
	box := ui.Row().Key(key).Group().Role(ui.RoleTab).Label(title).AccessSelected(active).Style(
		s.MinWidth(tabMinWidth), s.MaxWidth(tabMaxWidth), s.Height(s.Fill), s.NoShrink(true), s.Align(s.Center), s.BorderWidth(0, 1, 0, 0),
		theme.Style(func(t nui.Tokens) s.Attr {
			bg := s.Hover(s.Background(t.Elevated.Alpha(.82)))
			if active.Get() {
				bg = s.Background(t.Background)
			}
			drag := b.drag.Get()
			if drag.key == key {
				return s.Of(s.BorderColor(t.Border), s.Background(t.Background), s.ZIndex(1), s.Opacity(.92), s.Translate(drag.offset, 0))
			}
			if drag.key != "" {
				return s.Of(s.BorderColor(t.Border), bg, s.Translate(drag.slide(index()), 0))
			}
			return s.Of(s.BorderColor(t.Border), bg)
		}))
	ui.Watch(box.Size().Get, func(size, _ ui.Size) {
		if size.Width > 0 {
			b.widths[key] = size.Width
		}
	})
	ui.OnCleanup(func() { delete(b.widths, key) })
	c := ui.Current()
	ui.Watch(active.Get, func(on, _ bool) {
		if !on {
			return
		}
		b.reveal++
		epoch := b.reveal
		options := ui.ScrollIntoViewOptions{NearestContainer: true}
		box.ScrollIntoView(options)
		// The first scroll can introduce a scroll button and shrink the strip.
		ui.OnCleanup(c.After(32*time.Millisecond, func() {
			if epoch == b.reveal && box.Valid() && active.Peek() {
				box.ScrollIntoView(options)
			}
		}))
	})
	if tab.Closable {
		b.dragTab(box, tab)
	} else {
		box.OnClick(func() { ws.Activate(key) })
	}
	box.Children(func() {
		// The strip overlaps the toolbar divider. Keep it above the hover
		// background and replace it with the active tab's indicator.
		ui.Box().IgnoreInput(true).Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(-1),
			theme.Style(func(t nui.Tokens) s.Attr {
				if active.Get() {
					return s.Of(s.Height(2), s.Background(t.Primary))
				}
				return s.Of(s.Height(1), s.Background(t.Border))
			}))
		ui.Row().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Height(s.Fill), s.Align(s.Center), s.Gap(6), s.Padding(0, 8)).Children(func() {
			ui.Icon(tabIcon(tab.Type)).Style(s.Width(14), s.Height(14), s.NoShrink(true), s.TextColor(func() s.Color {
				t := theme.Get()
				if active.Get() {
					return t.Toned
				}
				return t.Muted.Alpha(.72)
			}))
			ui.Text(title).Style(s.SingleLine(true), s.Shrink(1), s.MinWidth(0), apptheme.FontSize(14), s.FontWeight(500), s.TextColor(func() s.Color { return theme.Get().Toned }))
		})
		if tab.Closable {
			ui.Show(func() bool { ws.ObserveDraft(key); return ws.IsDirty(key) }, func() {
				dot := ui.Box().Style(s.Width(6), s.Height(6), s.NoShrink(true), s.Radius(3), s.Margin(0, 4, 0, 0), s.Background(func() s.Color { return theme.Get().Primary })).Label(locales.WorkspaceTabBarUnsavedChanges)
				nui.Tooltip(theme, dot, locales.WorkspaceTabBarUnsavedChanges, nui.TooltipOptions{})
			})
			closeButton := ui.ButtonBase().Style(s.Width(18), s.Height(18), s.NoShrink(true), s.Radius(9), s.Margin(0, 6, 0, 0), s.Align(s.Center), s.Justify(s.Center),
				theme.Style(func(t nui.Tokens) s.Attr {
					var opacity float32
					if active.Get() {
						opacity = .72
					}
					hover := s.Of(s.Background(t.Accented), s.TextColor(t.Text), s.Opacity(1))
					return s.Of(s.TextColor(t.Muted), s.Opacity(opacity), s.GroupHover(s.Opacity(.72)), s.FocusVisible(s.Opacity(.72)), s.Hover(hover), s.Pressed(hover))
				})).Label(func() string { return locales.CommonClose() + " " + title() }).OnClick(func() { b.closeWithPrompt(key) })
			closeButton.Children(func() { ui.Icon(lucide.X()).Style(s.Width(12), s.Height(12)) })
			nui.Tooltip(theme, closeButton, locales.CommonClose, nui.TooltipOptions{})
		}
	})
	widgets.ContextMenu(theme, box, nil, func() []nui.MenuItem {
		ws.Observe()
		i := index()
		if i < 0 {
			return nil
		}
		return b.tabMenuItems(i, tab)
	}, func() nui.MenuOptions { return nui.MenuOptions{Label: title()} })
}

const (
	tabEdgeScroll float32 = 8
	tabEdge       float32 = 32
)

// dragTab keeps the pointer over the same tab as the strip scrolls.
// A release without movement activates the tab. Cancellation never does.
func (b *tabStrip) dragTab(box ui.Element, tab *logic.WorkspaceTab) {
	c := ui.Current()
	var origin, left, delta float32
	var held, moved bool
	var stop func()
	cancel := func() {
		held = false
		if stop != nil {
			stop()
			stop = nil
		}
	}
	ui.OnCleanup(cancel)
	var track func()
	track = func() {
		if stop != nil {
			stop()
			stop = nil
		}
		drag := b.drag.Peek()
		if !held || drag.key != tab.Key || !box.Valid() || !b.strip.Valid() {
			return
		}
		drag.offset = delta + b.tabScroll.X() - drag.scrolled
		drag.target = b.dropTarget(drag, drag.offset)
		b.drag.Set(drag)
		strip := b.strip.Bounds()
		var step float32
		switch {
		case left+delta+drag.width > strip.X+strip.W-tabEdge:
			step = tabEdgeScroll
		case left+delta < strip.X+tabEdge:
			step = -tabEdgeScroll
		}
		if step != 0 && widgets.ScrollStripBy(b.tabScroll, step) {
			stop = c.After(16*time.Millisecond, track)
		}
	}
	box.OnPointer(func(ev ui.PointerEvent) {
		if ev.Button != 0 && ev.Kind != ui.PointerCancel {
			return
		}
		switch ev.Kind {
		case ui.PointerPress:
			b.reveal++
			origin, left, held, moved = ev.Window.X, box.Bounds().X, true, false
		case ui.PointerMove:
			if !held {
				return
			}
			delta = ev.Window.X - origin
			if !moved && (delta > 3 || delta < -3) {
				moved = true
				i := slices.Index(b.Data.Workspace.Tabs, tab)
				if i <= 0 {
					return
				}
				b.drag.Set(tabDrag{key: tab.Key, from: i, target: i, width: box.Bounds().W, scrolled: b.tabScroll.X()})
			}
			if moved {
				track()
			}
		case ui.PointerCancel, ui.PointerRelease:
			drag := b.drag.Peek()
			cancel()
			if drag.key == tab.Key {
				b.drag.Set(tabDrag{})
				if ev.Kind == ui.PointerRelease {
					b.drop(drag)
				}
			}
		}
	}).OnClick(func() {
		if !moved {
			b.Data.Workspace.Activate(tab.Key)
		}
	})
}

// dropTarget returns where the dragged tab drops, moved by offset from its
// place: past every neighbor whose middle it passed, never before Capture.
func (e *tabStrip) dropTarget(drag tabDrag, offset float32) int {
	tabs := e.Data.Workspace.Tabs
	target := drag.from
	if offset > 0 {
		for moved := offset; target+1 < len(tabs) && moved >= e.widths[tabs[target+1].Key]/2; target++ {
			moved -= e.widths[tabs[target+1].Key]
		}
		return target
	}
	for moved := -offset; target-1 >= 1 && moved >= e.widths[tabs[target-1].Key]/2; target-- {
		moved -= e.widths[tabs[target-1].Key]
	}
	return target
}

// slide is how far the tab at index moves aside for the dragged tab.
func (drag tabDrag) slide(index int) float32 {
	switch {
	case drag.key == "":
		return 0
	case drag.from < drag.target && index > drag.from && index <= drag.target:
		return -drag.width
	case drag.target < drag.from && index >= drag.target && index < drag.from:
		return drag.width
	default:
		return 0
	}
}

// drop moves the tab in the original list only.
func (e *tabStrip) drop(drag tabDrag) {
	tabs := e.Data.Workspace.Tabs
	if drag.target == drag.from || drag.from >= len(tabs) || tabs[drag.from].Key != drag.key {
		return
	}
	keys := make([]string, 0, len(tabs))
	for _, tab := range tabs {
		if tab.Key != logic.CaptureTabKey && tab.Key != drag.key {
			keys = append(keys, tab.Key)
		}
	}
	// Among the request tabs, Capture being first.
	at := min(max(drag.target-1, 0), len(keys))
	keys = slices.Insert(keys, at, drag.key)
	e.Data.Workspace.Reorder(keys)
}

func (e *Editor) closeWithPrompt(key string) {
	workspace := e.Data.Workspace
	if !workspace.IsDirty(key) {
		workspace.CloseTab(key)
		return
	}
	e.Confirm.Ask(widgets.ConfirmRequest{
		Title: locales.WorkspaceTabContextCloseConfirmTitle(), Message: locales.WorkspaceTabContextCloseConfirmContent(),
		Confirm:     widgets.ConfirmAction{Label: locales.CommonClose(), Color: nui.Error, Run: func() { workspace.CloseTab(key) }},
		CancelLabel: locales.CommonCancel(),
	})
}

func (e *Editor) closeSeveral(keys []string, title, message string) {
	workspace := e.Data.Workspace
	if !workspace.HasDirtyTabs(keys) {
		workspace.CloseTabs(keys, true)
		return
	}
	e.Confirm.Ask(widgets.ConfirmRequest{
		Title: title, Message: message,
		Confirm:     widgets.ConfirmAction{Label: title, Color: nui.Error, Run: func() { workspace.CloseTabs(keys, true) }},
		CancelLabel: locales.CommonCancel(),
	})
}

func (e *Editor) canSaveCapture() bool {
	return e.Host.SaveCapture != nil && e.Host.CanSaveCapture != nil && e.Host.CanSaveCapture()
}

// tabMenuItems are the actions on a workspace tab.
func (e *Editor) tabMenuItems(index int, tab *logic.WorkspaceTab) []nui.MenuItem {
	workspace := e.Data.Workspace
	var items []nui.MenuItem
	if tab.Type == logic.TabTypeCapture {
		items = append(items, nui.MenuItem{
			ID: "save-capture", Label: locales.CommonSave(), Disabled: !e.canSaveCapture(),
			OnSelect: e.Host.SaveCapture,
		}, widgets.MenuSeparator("save-separator"))
	} else if tab.HTTP != nil || tab.WebSocket != nil || tab.GRPC != nil {
		items = append(items, nui.MenuItem{
			ID: "save-api", Label: locales.ApiCollectionSaveModalTitle(), Shortcut: e.menuShortcut(shortcuts.AppSave), Disabled: e.Host.SaveTab == nil,
			OnSelect: func() { e.Host.SaveTab(tab.Key) },
		}, widgets.MenuSeparator("save-separator"))
	}
	others := workspace.ClosableKeys(func(_ int, other *logic.WorkspaceTab) bool { return other.Key != tab.Key })
	right := workspace.ClosableKeys(func(position int, _ *logic.WorkspaceTab) bool { return position > index })
	all := workspace.ClosableKeys(func(int, *logic.WorkspaceTab) bool { return true })
	return append(items,
		nui.MenuItem{
			ID: "close", Label: locales.CommonClose(), Shortcut: e.menuShortcut(shortcuts.WorkspaceCloseTab), Disabled: !tab.Closable,
			OnSelect: func() { e.closeWithPrompt(tab.Key) },
		},
		nui.MenuItem{ID: "force-close", Label: locales.WorkspaceTabContextForceCloseCurrent(), Disabled: !tab.Closable, OnSelect: func() { workspace.CloseTab(tab.Key) }},
		widgets.MenuSeparator("close-separator"),
		nui.MenuItem{ID: "close-others", Label: locales.WorkspaceTabContextCloseOther(), Disabled: len(others) == 0, OnSelect: func() {
			e.closeSeveral(others, locales.WorkspaceTabContextCloseOtherConfirmTitle(), locales.WorkspaceTabContextCloseOtherConfirmContent())
		}},
		nui.MenuItem{ID: "force-close-others", Label: locales.WorkspaceTabContextForceCloseOther(), Disabled: len(others) == 0, OnSelect: func() { workspace.CloseTabs(others, true) }},
		nui.MenuItem{ID: "close-right", Label: locales.WorkspaceTabContextCloseRight(), Disabled: len(right) == 0, OnSelect: func() {
			e.closeSeveral(right, locales.WorkspaceTabContextCloseRightConfirmTitle(), locales.WorkspaceTabContextCloseRightConfirmContent())
		}},
		nui.MenuItem{ID: "force-close-right", Label: locales.WorkspaceTabContextForceCloseRight(), Disabled: len(right) == 0, OnSelect: func() { workspace.CloseTabs(right, true) }},
		nui.MenuItem{ID: "close-all", Label: locales.WorkspaceTabContextCloseAll(), Disabled: len(all) == 0, OnSelect: func() {
			e.closeSeveral(all, locales.WorkspaceTabContextCloseAllConfirmTitle(), locales.WorkspaceTabContextCloseAllConfirmContent())
		}},
		nui.MenuItem{ID: "force-close-all", Label: locales.WorkspaceTabContextForceCloseAll(), Disabled: len(all) == 0, OnSelect: func() { workspace.CloseTabs(all, true) }},
	)
}
