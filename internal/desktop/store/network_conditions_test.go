package store

import (
	"context"
	"testing"

	"github.com/josexy/flowlens/internal/desktop/runtime/runtimetest"
	"github.com/josexy/flowlens/internal/pkg/ruleset"
	"github.com/josexy/flowlens/internal/serviceruntime"
	conditions "github.com/josexy/flowlens/internal/services/network_condition_service"
)

type conditionBackend struct {
	state conditions.State
	stale bool
}

func (b *conditionBackend) GetState(context.Context) (conditions.State, error) {
	return b.state.Clone(), nil
}
func (b *conditionBackend) Apply(c conditions.State) (conditions.State, error) {
	if b.stale {
		return b.state, nil
	}
	c.Revision++
	b.state = c
	return c, nil
}
func TestConditionStore(t *testing.T) {
	rt := NewRuntime()
	defer rt.Close()
	window := &runtimetest.Window{}
	rt.Dispatcher.SetMain(window)
	settle := func() {
		for range 3 {
			rt.Jobs.Wait()
			window.Drain()
		}
	}
	backend := &conditionBackend{state: conditions.State{Global: conditions.Preset("3g"), Mode: conditions.Global, Rules: []conditions.Rule{{Method: "POST"}}}}
	topic := &serviceruntime.Topic[ruleset.Changed]{}
	c := NewConditionStore(rt, backend, topic)
	c.Initialize()
	if c.Ready() {
		t.Fatal("ready while loading")
	}
	settle()
	// Quick actions are idempotent even when an editor holds this revision.
	for _, choice := range []string{"off", "3g", "on", conditions.ByRules, "off"} {
		c.Quick(choice, nil)
		settle()
		revision := c.Applied.Revision
		c.Quick(choice, nil)
		if c.Saving || c.Applied.Revision != revision {
			t.Fatalf("repeated %q started a write", choice)
		}
	}
	draft := c.Applied.Clone()
	draft.Rules[0].Method = "ALL"
	c.Quick("4g", nil)
	c.Quick("off", nil)
	done := 0
	c.AfterWrite(func(ok bool) {
		if ok {
			done++
		}
	})
	if !c.Saving || c.Applied.Enabled || done != 0 {
		t.Fatal("optimistic publication")
	}
	settle()
	if done != 1 || !c.Applied.Enabled || c.Applied.Rules[0].Method != "POST" {
		t.Fatal(c.Applied)
	}
	c.Write(draft, func(ok bool) {
		if ok {
			t.Fatal("stale draft")
		}
	})
	backend.stale = true
	c.Quick("off", nil)
	settle()
	if !c.Applied.Enabled || c.Error == "" {
		t.Fatal("stale result")
	}
	backend.state.Revision = c.Applied.Revision + 1
	topic.Publish(ruleset.Changed{Revision: backend.state.Revision})
	settle()
	if c.Applied.Revision != backend.state.Revision {
		t.Fatal("missed service change")
	}
	c.Cleanup()
	n := window.Updated()
	topic.Publish(ruleset.Changed{Revision: backend.state.Revision + 1})
	settle()
	if window.Updated() != n {
		t.Fatal("leaked subscription")
	}
}
