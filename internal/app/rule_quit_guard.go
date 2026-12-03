package app

import "github.com/josexy/flowlens/internal/desktop/ruleview"

// ruleQuitView is a rule view (rewrite or breakpoint rules) as its quit guard
// uses it. Every method runs on the main thread.
type ruleQuitView interface {
	Dirty() bool
	QuitPending() bool
	AskQuit(prompt ruleview.QuitPrompt)
}

// ruleQuitGuard asks what to do with unsaved rules before quitting or
// updating. It runs on the main thread, like the view it asks.
type ruleQuitGuard struct {
	view ruleQuitView
	// show brings the main window forward before asking.
	show func()
	// asking is the prompt whose decision is awaited. A decision of any other
	// prompt is stale and authorizes nothing.
	asking *ruleview.QuitPrompt
}

func (g *ruleQuitGuard) guard(reason string, proceed func()) (blocked bool) {
	if g.asking != nil || g.view.QuitPending() {
		return true
	}
	if !g.view.Dirty() {
		return false
	}
	prompt := &ruleview.QuitPrompt{Reason: reason}
	prompt.Respond = func(decision ruleview.QuitDecision) {
		if g.asking != prompt {
			return
		}
		g.asking = nil
		if decision != ruleview.DecisionCancel {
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
