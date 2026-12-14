package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/josexy/flowlens/internal/desktop/logic"
	"github.com/josexy/flowlens/internal/desktop/runtime"
	proxyservice "github.com/josexy/flowlens/internal/services/proxy_service"
)

type grpcBackend interface {
	NewGRPCCall(string, proxyservice.GRPCDraft, func(string)) *proxyservice.GRPCCall
	DiscoverGRPC(context.Context, proxyservice.GRPCDraft) ([]byte, error)
}

func (s *WorkspaceStore) CreateGRPCTab(draft proxyservice.GRPCDraft) string {
	key := s.nextKey("grpc:")
	tab := &logic.WorkspaceTab{Key: key, Type: logic.TabTypeGRPC, Closable: true, GRPC: logic.NewGRPCEditor(draft)}
	if draft.Method != "" {
		tab.Title = draft.Method
	}
	s.Tabs = append(s.Tabs, tab)
	s.ActiveKey = key
	s.publish()
	return key
}
func rpcKey(key string) string { return "workspace:" + key + ":" }

func (s *WorkspaceStore) releaseGRPC(tab *logic.WorkspaceTab) {
	g := tab.GRPC
	if g == nil {
		return
	}
	s.rt.Jobs.CancelPrefix(rpcKey(tab.Key))
	if g.Call != nil {
		g.Call.CloseAsync()
		g.Call = nil
	}
	g.Discovering = false
}

func (s *WorkspaceStore) refreshGRPC(tab *logic.WorkspaceTab, id string) {
	if s.FindTab(tab.Key) != tab || tab.GRPC == nil {
		return
	}
	g := tab.GRPC
	if g.Call == nil || g.Call.ID != id {
		return
	}
	wasTerminal := g.State.Terminal
	g.State = g.Call.State()
	if g.State.Terminal {
		g.Starting = false
		g.Submitting = false
		// Select the error once, so revisiting a partial reply or its
		// metadata survives later notifications and tab switches.
		if !wasTerminal && g.State.Code.Value != 0 {
			g.ResultPane = logic.ResponseTabError
		}
	}
	s.TabChanged(tab.Key)
}

func (s *WorkspaceStore) RecoverGRPC() {
	for _, tab := range s.Tabs {
		if g := tab.GRPC; g != nil && g.Call != nil && !g.State.Terminal {
			s.refreshGRPC(tab, g.Call.ID)
		}
	}
}

func (s *WorkspaceStore) InvokeGRPC(key string) {
	tab := s.FindTab(key)
	backend, ok := s.backend.(grpcBackend)
	if !ok || tab == nil || tab.GRPC == nil {
		return
	}
	g := tab.GRPC
	if g.Running() {
		return
	}
	if g.Call != nil {
		g.Call.CloseAsync()
	}
	cfg := g.Snapshot()
	s.seed++
	id := fmt.Sprintf("%s-%d", key, s.seed)
	// Only the original target and method are needed for the active call and
	// its result. Old JSON and credentials can outlive many draft edits.
	g.Current = proxyservice.GRPCDraft{Endpoint: cfg.Endpoint, Schema: cfg.Schema, Method: cfg.Method}
	g.State = proxyservice.GRPCState{}
	if g.InputPane == "sent" {
		g.InputPane = "input"
	}
	g.Problem = ""
	g.Starting = true
	call := backend.NewGRPCCall(id, cfg, func(id string) { s.refreshGRPC(tab, id) })
	g.Call = call
	s.TabChanged(key)
	runtime.Run(s.rt.Jobs, rpcKey(key)+"start", func(ctx context.Context) (struct{}, error) {
		return struct{}{}, call.Start(ctx)
	}, func(_ struct{}, err error) {
		if s.FindTab(key) != tab || g.Call != call {
			return
		}
		g.Starting = false
		if err != nil {
			g.Problem = err.Error()
			g.ResultPane = logic.ResponseTabError
		}
		s.refreshGRPC(tab, id)
	})
}
func (s *WorkspaceStore) SendGRPC(key string, end bool) {
	tab := s.FindTab(key)
	if tab == nil || tab.GRPC == nil {
		return
	}
	g := tab.GRPC
	if g.Call == nil || !g.State.CanSend() || g.Submitting {
		return
	}
	call, input := g.Call, g.Draft.JSON
	g.Submitting = true
	g.Problem = ""
	s.TabChanged(key)
	runtime.Run(s.rt.Jobs, rpcKey(key)+"input", func(ctx context.Context) (struct{}, error) {
		if end {
			return struct{}{}, call.EndSending(ctx)
		}
		return struct{}{}, call.Send(ctx, input)
	}, func(_ struct{}, err error) {
		if s.FindTab(key) != tab || g.Call != call {
			return
		}
		g.Submitting = false
		if err != nil && !errors.Is(err, context.Canceled) {
			g.Problem = err.Error()
			g.ResultPane = logic.ResponseTabError
		}
		s.refreshGRPC(tab, call.ID)
	})
}

func (s *WorkspaceStore) CancelGRPC(key string) {
	if tab := s.FindTab(key); tab != nil && tab.GRPC != nil {
		g := tab.GRPC
		if g.Call != nil && !g.State.Terminal {
			g.Call.Cancel()
		}
	}
}

// Discovery follows the editable draft. An invocation owns a separate snapshot.
func (s *WorkspaceStore) CancelGRPCDiscovery(key string) {
	if tab := s.FindTab(key); tab != nil && tab.GRPC != nil && tab.GRPC.Discovering {
		s.rt.Jobs.Cancel(rpcKey(key) + "discovery")
		tab.GRPC.Discovering = false
		s.TabChanged(key)
	}
}

func (s *WorkspaceStore) DiscoverGRPC(key string, done func(string, []byte, error)) {
	tab := s.FindTab(key)
	backend, ok := s.backend.(grpcBackend)
	if !ok || tab == nil || tab.GRPC == nil || tab.GRPC.Discovering {
		return
	}
	g := tab.GRPC
	cfg := g.Snapshot()
	g.Discovering = true
	s.TabChanged(key)
	rev := s.ObserveDraft(key)
	runtime.Run(s.rt.Jobs, rpcKey(key)+"discovery", func(ctx context.Context) ([]byte, error) {
		return backend.DiscoverGRPC(ctx, cfg)
	}, func(data []byte, err error) {
		if s.FindTab(key) != tab {
			return
		}
		g.Discovering = false
		defer s.TabChanged(key)
		if s.ActiveKey != key || rev != s.ObserveDraft(key) || cfg.Endpoint != g.Draft.Endpoint {
			return
		}
		done(cfg.Endpoint, data, err)
	})
}
