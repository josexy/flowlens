package app

import "github.com/josexy/flowlens/internal/desktop/breakpoint"

// breakpointQuitView is the breakpoint rules view as its quit guard uses it. Every
// method runs on the main thread.
type breakpointQuitView interface {
	Dirty() bool
	QuitPending() bool
	AskQuit(prompt breakpoint.QuitPrompt)
}

// breakpointQuitGuard asks what to do with unsaved breakpoint rules before quitting
// or updating. It runs on the main thread, like the view it asks.
type breakpointQuitGuard struct {
	view breakpointQuitView
	// show brings the main window forward before asking.
	show func()
	// asking is the prompt whose decision is awaited. A decision of any other
	// prompt is stale and authorizes nothing.
	asking *breakpoint.QuitPrompt
}

func (g *breakpointQuitGuard) guard(reason string, proceed func()) (blocked bool) {
	if g.asking != nil || g.view.QuitPending() {
		return true
	}
	if !g.view.Dirty() {
		return false
	}
	prompt := &breakpoint.QuitPrompt{Reason: reason}
	prompt.Respond = func(decision breakpoint.QuitDecision) {
		if g.asking != prompt {
			return
		}
		g.asking = nil
		if decision != breakpoint.DecisionCancel {
			proceed()
		}
	}
	g.asking = prompt
	if g.show != nil {
		g.show()
	}
	g.view.AskQuit(*prompt)
	return true
}
