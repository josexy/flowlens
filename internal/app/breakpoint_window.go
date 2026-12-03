package app

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/breakpointwindow"
	"github.com/josexy/flowlens/internal/desktop/logic"
	"github.com/josexy/flowlens/internal/desktop/store"
	"github.com/josexy/flowlens/locales"
)

const breakpointWindowName = "breakpointExecutor"

type breakpointWindowController struct {
	all               *services
	data              *store.Store
	window            *mygo.Window
	view              *breakpointwindow.View
	blocked, canClose func() bool
	asking            bool
}

func bringBreakpointWindowToFront(w *mygo.Window) {
	if w == nil {
		return
	}
	if w.IsMinimized() {
		w.Restore()
	}
	w.Show()
	// Windows blocks background processes from raising windows via
	// SetForegroundWindow alone. Briefly toggling AlwaysOnTop lifts the
	// executor above other apps without keeping it permanently pinned.
	if !w.IsAlwaysOnTop() {
		w.SetAlwaysOnTop(true)
		w.SetAlwaysOnTop(false)
	}
	w.Focus()
}

func (s *breakpointWindowController) open(id uint64) {
	if s.blocked != nil && s.blocked() {
		return
	}
	if id != 0 {
		s.data.BreakpointQueue.Select(id)
	}
	if s.window != nil {
		bringBreakpointWindowToFront(s.window)
		s.updateTicker()
		return
	}
	options := mygo.WindowOptions{Title: locales.BreakpointsExecutor(), Width: 1180, Height: 780, MinWidth: 960, MinHeight: 600}
	s.view = breakpointwindow.New(s.data)
	s.view.Frame = secondaryFrame(&options, s.data.Settings.UsesCustomFrame(), locales.BreakpointsExecutor(), func() *mygo.Window { return s.window })
	s.view.Close = func() {
		if s.window != nil {
			s.window.Destroy()
		}
	}
	s.view.PickFile = func() (string, error) {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: s.window})
		if err != nil || len(paths) == 0 {
			return "", err
		}
		return paths[0], nil
	}
	s.view.ResolveFile = func(path string) (*logic.RequestFileValue, error) {
		file, err := s.all.proxy.ResolveRequestDraftFile(path)
		if err != nil || file == nil {
			return nil, err
		}
		return &logic.RequestFileValue{Path: file.Path, Name: file.Name, Size: file.Size}, nil
	}
	options.Content = ui.View(s.view.Build)
	window := mygo.NewWindow(options)
	s.window = window
	s.data.Runtime.Dispatcher.Register(breakpointWindowName, window)
	window.OnClose(func(event *mygo.CloseEvent) {
		if s.canClose != nil && s.canClose() {
			return
		}
		if len(s.data.BreakpointQueue.Items) > 0 {
			event.PreventDefault()
			if !s.asking {
				s.view.AskClose()
			}
		}
	})
	window.OnClosed(func() {
		s.view.Cleanup()
		s.data.Runtime.Dispatcher.Unregister(breakpointWindowName)
		s.window = nil
		s.view = nil
		s.asking = false
	})
	window.OnShow(s.updateTicker)
	window.OnHide(s.updateTicker)
	bringBreakpointWindowToFront(window)
	s.updateTicker()
}
func (s *breakpointWindowController) updateTicker() {
	if s.view != nil {
		s.view.SetActive(s.window != nil && s.window.IsVisible() && len(s.data.BreakpointQueue.Items) > 0)
	}
}
func (s *breakpointWindowController) countChanged(previous, current int) {
	if current == 0 && s.view != nil {
		s.view.ResetBody()
	}
	if previous == 0 && current > 0 {
		s.open(0)
	}
	s.updateTicker()
}
func (s *breakpointWindowController) openTraffic(entry *logic.TrafficEntry) {
	if s.data.BreakpointQueue.SelectTraffic(entry.CaptureGeneration(), entry.ID) {
		s.open(s.data.BreakpointQueue.SelectedID)
	}
}
func (s *breakpointWindowController) quitGuard(_ string, proceed func()) bool {
	if len(s.data.BreakpointQueue.Items) == 0 {
		return false
	}
	if s.asking {
		s.open(0)
		return true
	}
	s.open(0)
	if s.view == nil {
		return false
	}
	s.asking = true
	s.view.AskQuit(func(ok bool) {
		s.asking = false
		if ok {
			proceed()
		}
	})
	return true
}
