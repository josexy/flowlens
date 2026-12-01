package app

import (
	"slices"
	"sync"
	"testing"

	"github.com/josexy/flowlens/internal/desktop/breakpoint"
	"github.com/josexy/flowlens/internal/desktop/store"
	breakpointservice "github.com/josexy/flowlens/internal/services/breakpoint_service"
)

func TestBreakpointWindowQuitGuardWhenOpeningIsBlocked(t *testing.T) {
	controller := &breakpointWindowController{
		data:    &store.Store{BreakpointQueue: &store.BreakpointQueueStore{Items: []breakpointservice.Pending{{PauseID: 1}}}},
		blocked: func() bool { return true },
	}
	if controller.quitGuard("quit", func() { t.Fatal("unexpected proceed") }) || controller.asking {
		t.Fatal("blocked window left a pending quit prompt")
	}
}

// fakeBreakpointView holds one quit prompt, as the breakpoint view does: a reply
// clears the prompt before the decision is delivered.
// Its lock lets tests poll it while a restart continues on a goroutine.
type fakeBreakpointView struct {
	mu     sync.Mutex
	dirty  bool
	prompt *breakpoint.QuitPrompt
	asked  []string
}

func (v *fakeBreakpointView) Dirty() bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.dirty
}

func (v *fakeBreakpointView) QuitPending() bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.prompt != nil
}

func (v *fakeBreakpointView) AskQuit(prompt breakpoint.QuitPrompt) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.prompt = &prompt
	v.asked = append(v.asked, prompt.Reason)
}

func (v *fakeBreakpointView) askedReasons() []string {
	v.mu.Lock()
	defer v.mu.Unlock()
	return slices.Clone(v.asked)
}

func (v *fakeBreakpointView) currentPrompt() *breakpoint.QuitPrompt {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.prompt
}

func (v *fakeBreakpointView) reply(decision breakpoint.QuitDecision) {
	v.mu.Lock()
	prompt := v.prompt
	v.prompt = nil
	if decision != breakpoint.DecisionCancel {
		v.dirty = false
	}
	v.mu.Unlock()
	prompt.Respond(decision)
}

func TestBreakpointQuitGuardPassesWithoutUnsavedRules(t *testing.T) {
	view := &fakeBreakpointView{}
	guard := &breakpointQuitGuard{view: view}
	if guard.guard(quitReasonQuit, func() { t.Fatal("proceeded") }) || len(view.askedReasons()) != 0 {
		t.Fatal("clean rules blocked the quit")
	}
}

func TestBreakpointQuitGuardProceedsOnlyAfterSaveOrDiscard(t *testing.T) {
	for _, decision := range []breakpoint.QuitDecision{breakpoint.DecisionSave, breakpoint.DecisionDiscard} {
		view := &fakeBreakpointView{dirty: true}
		shown := 0
		guard := &breakpointQuitGuard{view: view, show: func() { shown++ }}
		proceeded := 0
		if !guard.guard(quitReasonUpdate, func() { proceeded++ }) {
			t.Fatal("unsaved rules did not block")
		}
		if shown != 1 || len(view.askedReasons()) != 1 || view.askedReasons()[0] != quitReasonUpdate || proceeded != 0 {
			t.Fatalf("shown %d, asked %v, proceeded %d", shown, view.askedReasons(), proceeded)
		}
		view.reply(decision)
		if proceeded != 1 {
			t.Fatalf("decision %d proceeded %d times", decision, proceeded)
		}
		if guard.guard(quitReasonQuit, func() {}) {
			t.Fatal("resolved rules still block")
		}
	}
}

func TestBreakpointQuitGuardIgnoresStaleDecisionsAfterACancel(t *testing.T) {
	view := &fakeBreakpointView{dirty: true}
	guard := &breakpointQuitGuard{view: view}
	var quits, updates int
	guard.guard(quitReasonQuit, func() { quits++ })
	cancelled := view.currentPrompt()
	view.reply(breakpoint.DecisionCancel)
	if quits != 0 || !view.Dirty() {
		t.Fatal("cancel proceeded or lost the unsaved rules")
	}
	if !guard.guard(quitReasonUpdate, func() { updates++ }) {
		t.Fatal("cancel cleared the guard")
	}
	// A decision for the cancelled prompt authorizes nothing.
	cancelled.Respond(breakpoint.DecisionDiscard)
	if quits != 0 || updates != 0 || !view.QuitPending() {
		t.Fatalf("stale decision: quits %d, updates %d", quits, updates)
	}
	view.reply(breakpoint.DecisionSave)
	if quits != 0 || updates != 1 {
		t.Fatalf("quits %d, updates %d", quits, updates)
	}
}

func TestBreakpointQuitGuardBlocksASecondQuitWhileAsking(t *testing.T) {
	view := &fakeBreakpointView{dirty: true}
	guard := &breakpointQuitGuard{view: view}
	var first, second int
	guard.guard(quitReasonQuit, func() { first++ })
	if !guard.guard(quitReasonUpdate, func() { second++ }) || len(view.askedReasons()) != 1 {
		t.Fatalf("a second request replaced the open prompt: asked %v", view.askedReasons())
	}
	view.reply(breakpoint.DecisionDiscard)
	if first != 1 || second != 0 {
		t.Fatalf("first %d, second %d", first, second)
	}
}
