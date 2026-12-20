package app

import (
	"context"
	"fmt"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/inspect"
	"github.com/josexy/flowlens/internal/desktop/logic"
	"github.com/josexy/flowlens/internal/desktop/store"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	proxyservice "github.com/josexy/flowlens/internal/services/proxy_service"
)

// The pin is unique to a source lifetime and record. An expired window can
// stay up with its notice while a new session reuses the same numeric ID.
type trafficDetailWindows struct {
	data          *store.Store
	all           *services
	base          inspect.Dependencies
	live, history *inspect.Panel
	blocked       func() bool
	owner         *mygo.Window
	nextPosition  int
	windows       map[*store.PinnedDetail]*mygo.Window
}

func (c *trafficDetailWindows) dependencies(live *store.TrafficStore, history *store.HistoryStore) inspect.Dependencies {
	deps := c.base
	deps.OpenGRPC = func(id uint64) inspect.GRPCSource {
		if history != nil {
			key := history.Traffic.Key
			return inspect.GRPCSource{Load: func(ctx context.Context) (*proxyservice.GRPCSnapshot, error) {
				return c.all.history.InspectGRPC(ctx, key, id)
			}}
		}
		var generation uint64
		if entry := live.Selected; entry != nil && entry.ID == id {
			generation = entry.CaptureGeneration()
		} else {
			// A table Edit action may inspect an unselected record.
			generation = c.all.proxy.GetTrafficExportGeneration()
		}
		return inspect.GRPCSource{
			Load: func(ctx context.Context) (*proxyservice.GRPCSnapshot, error) {
				return c.all.proxy.InspectGRPC(ctx, id, generation)
			},
			Subscribe: func(refresh func()) func() { return live.WatchGRPC(id, generation, refresh) },
		}
	}
	return deps
}

func (c *trafficDetailWindows) open(entry *logic.TrafficEntry, historyKey string) {
	if entry == nil || c.blocked != nil && c.blocked() {
		return
	}
	var pin *store.PinnedDetail
	var source inspect.DetailSource
	main := c.live
	if historyKey != "" {
		if c.data.History == nil || c.data.History.Traffic.Key != historyKey {
			return
		}
		pin = c.data.History.Traffic.PinDetail(entry)
		source = store.HistoryDetailData{History: pin.History}
		main = c.history
	} else {
		pin = c.data.Traffic.PinDetail(entry)
		source = inspect.LiveData{Traffic: pin.Live}
	}
	if current := c.windows[pin]; current != nil {
		showWindow(current)
		return
	}
	var window *mygo.Window
	deps := c.dependencies(pin.Live, pin.History)
	deps.Notifier = &widgets.Notifier{}
	deps.PickSavePath = func(filename string) (string, error) {
		return mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: window, DefaultPath: filename})
	}
	view := inspect.NewWindow(source, deps, main, entry, historyKey != "")
	var bounds mygo.Rectangle
	if c.owner != nil {
		bounds.X, bounds.Y = c.owner.Position()
		bounds.Width, bounds.Height = c.owner.Size()
	}
	if len(c.windows) == 0 {
		c.nextPosition = 0
	}
	options := detailWindowOptions(mygo.Screen.DisplayMatching(bounds).WorkArea, c.nextPosition)
	c.nextPosition++
	view.Frame = secondaryFrame(&options, c.data.Settings.UsesCustomFrame(), view.Title, func() *mygo.Window { return window })
	options.Content = ui.View(view.Build)
	window = mygo.NewWindow(options)
	if c.windows == nil {
		c.windows = make(map[*store.PinnedDetail]*mygo.Window)
	}
	c.windows[pin] = window
	registerSecondary(c.data, fmt.Sprintf("traffic-detail:%p", pin), window, view.Frame)
	pin.OnExpire = func() {
		view.Release()
		window.SetTitle(view.Title())
		window.Invalidate()
	}
	window.OnClosed(func() {
		delete(c.windows, pin)
		pin.Close()
		view.Release()
	})
	showWindow(window)
}

// Stagger new windows around the center so the previous title remains
// reachable. Small displays trade some initial size for space to move.
func detailWindowOptions(area mygo.Rectangle, index int) mygo.WindowOptions {
	o := mygo.WindowOptions{Width: 1120, Height: 760, MinWidth: 760, MinHeight: 520}
	if area.Width <= 0 || area.Height <= 0 {
		return o
	}
	o.MinWidth, o.MinHeight = min(o.MinWidth, area.Width), min(o.MinHeight, area.Height)
	o.Width = max(o.MinWidth, min(o.Width, area.Width-64))
	o.Height = max(o.MinHeight, min(o.Height, area.Height-64))
	slot := (index+2)%5 - 2
	dx, dy := area.Width-o.Width, area.Height-o.Height
	o.Position = &mygo.Point{
		X: area.X + dx/2 + slot*min(32, dx/4),
		Y: area.Y + dy/2 + slot*min(32, dy/4),
	}
	return o
}

func (c *trafficDetailWindows) closeAll() {
	for pin, window := range c.windows {
		pin.Close()
		window.Close()
	}
}
