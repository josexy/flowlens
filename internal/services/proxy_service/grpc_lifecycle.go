package proxyservice

import (
	"context"
	"sync"
)

// Registration and shutdown are serialized so no Add can race a final Wait.
type grpcOperations struct {
	mu     sync.Mutex
	closed bool
	active map[context.Context]context.CancelFunc
	calls  map[*GRPCCall]struct{}
	wg     sync.WaitGroup
}

func (g *grpcOperations) register(ctx context.Context, cancel context.CancelFunc) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed {
		return context.Canceled
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if g.active == nil {
		g.active = make(map[context.Context]context.CancelFunc)
	}
	g.active[ctx] = cancel
	g.wg.Add(1)
	return nil
}

func (g *grpcOperations) finish(ctx context.Context) {
	g.mu.Lock()
	delete(g.active, ctx)
	g.mu.Unlock()
	g.wg.Done()
}

func (g *grpcOperations) shutdown() {
	g.mu.Lock()
	g.closed = true
	for _, cancel := range g.active {
		cancel()
	}
	g.mu.Unlock()
	g.wg.Wait()
	g.mu.Lock()
	calls := g.calls
	g.calls = nil
	g.mu.Unlock()
	for c := range calls {
		c.Close()
		if c.log != nil {
			c.log.close()
		}
	}
}
