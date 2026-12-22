package app

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/networkconditions"
	"github.com/josexy/flowlens/internal/desktop/store"
	"github.com/josexy/flowlens/locales"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

type conditionWindowController struct {
	data              *store.Store
	window            *mygo.Window
	view              *networkconditions.View
	blocked, canClose func() bool
	waiting           bool
}

func (c *conditionWindowController) open() {
	if c.blocked() {
		return
	}
	if c.window != nil {
		showWindow(c.window)
		return
	}
	opts := mygo.WindowOptions{Width: 800, Height: 560, MinWidth: 720, MinHeight: 460}
	frame := secondaryFrame(&opts, c.data.Settings.UsesCustomFrame(), locales.NetworkTitle, func() *mygo.Window { return c.window })
	view := networkconditions.New(c.data.Conditions)
	opts.Content = ui.View(func() { view.Build(frame, func() nui.AppConfig { return c.data.Settings.Theme().Config }) })
	window := mygo.NewWindow(opts)
	c.view, c.window = view, window
	registerSecondary(c.data, "networkConditions", window, frame)
	window.OnClose(func(event *mygo.CloseEvent) {
		if !c.canClose() && c.guard("", func() {
			if c.window == window {
				window.Close()
			}
		}) {
			event.PreventDefault()
		}
	})
	window.OnClosed(func() {
		view.End()
		if c.window == window {
			c.view = nil
			c.window = nil
		}
	})
	showWindow(window)
}

// Toolbar writes can be pending even with no configuration window.
func (c *conditionWindowController) guard(reason string, proceed func()) bool {
	if c.waiting || c.view != nil && c.view.Guarding() {
		return true
	}
	state := c.data.Conditions
	if state.Saving {
		c.waiting = true
		state.AfterWrite(func(ok bool) {
			c.waiting = false
			if ok {
				proceed()
			} else if c.window != nil {
				showWindow(c.window)
			}
		})
		return true
	}
	if c.view == nil || !c.view.Dirty() {
		return false
	}
	if c.window != nil {
		showWindow(c.window)
	}
	return c.view.Guard(reason == quitReasonUpdate, proceed)
}
