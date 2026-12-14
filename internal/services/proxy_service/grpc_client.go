package proxyservice

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/josexy/flowlens/internal/pkg/grpcwire"
	"github.com/josexy/flowlens/internal/pkg/protoschema"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/encoding/gzip"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/stats"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// Each invocation holds one linked schema and one target. Metadata is
// application metadata, never an assertion about HTTP wire ordering.
type GRPCState struct {
	Sequence                                                             uint64
	Active, ClientStreaming, ServerStreaming, Busy, HalfClosed, Terminal bool
	Header, Trailer                                                      []GRPCMetadata
	Code                                                                 grpcwire.Code
	Message                                                              string
}

func (s GRPCState) CanSend() bool {
	return s.Active && s.ClientStreaming && !s.HalfClosed && !s.Busy && !s.Terminal
}

type GRPCClientEvent struct {
	ID       string
	Sequence uint64
	Terminal bool
	call     *GRPCCall
}

func (e GRPCClientEvent) liveKind() LiveEventKind { return LiveGRPC }
func (e GRPCClientEvent) liveSize() int           { return liveEventOverhead + len(e.ID) }
func (e GRPCClientEvent) Deliver() {
	if e.call == nil {
		return
	}
	if !e.Terminal {
		e.call.queued.Store(false)
	}
	e.call.mu.Lock()
	sink := e.call.sink
	e.call.mu.Unlock()
	if sink != nil {
		sink(e.ID)
	}
}

type grpcInput struct {
	msg *grpcMessage
	end bool
}

type GRPCCall struct {
	ID                string
	service           *ProxyService
	cfg               GRPCDraft
	mu                sync.Mutex
	state             GRPCState
	ctx               context.Context
	cancel            context.CancelFunc
	done              chan struct{}
	started, disposed bool
	log               *grpcClientLog
	failure           error
	input             chan grpcInput
	schema            *protoschema.Schema
	method            protoreflect.MethodDescriptor
	sink              func(string)
	queued            atomic.Bool
}

// NewGRPCCall establishes the operation identity before its first event.
// Start performs validation and opens the connection off the interface thread.
func (s *ProxyService) NewGRPCCall(id string, cfg GRPCDraft, sink func(string)) *GRPCCall {
	parent := s.baseCtx
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithCancel(parent)
	return &GRPCCall{ID: id, service: s, cfg: cfg.Clone(), sink: sink, ctx: ctx, cancel: cancel, done: make(chan struct{}), input: make(chan grpcInput, 1)}
}

func (c *GRPCCall) State() GRPCState {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state
}
func (c *GRPCCall) Done() <-chan struct{} { return c.done }
func (c *GRPCCall) Cancel()               { c.cancel() }
func (c *GRPCCall) Close()                { c.dispose(false) }

// CloseAsync invalidates the call immediately. The service owns any pending
// disk cleanup so closing a tab or repeating a call cannot block the UI.
func (c *GRPCCall) CloseAsync() { c.dispose(true) }

func (c *GRPCCall) dispose(async bool) {
	c.cancel()
	c.mu.Lock()
	if c.disposed {
		c.mu.Unlock()
		return
	}
	c.disposed = true
	c.sink = nil
	release, unstarted := c.state.Terminal, !c.started
	if release {
		c.schema, c.method = nil, nil
	}
	if c.log != nil {
		c.log.disposed.Store(true)
	}
	c.mu.Unlock()
	if unstarted {
		c.finish(context.Canceled)
	} else if release {
		c.release(async)
	}
}

func (c *GRPCCall) release(async bool) {
	g := &c.service.grpcClients
	g.mu.Lock()
	if g.closed {
		// Shutdown owns all remaining results after the last worker exits.
		g.mu.Unlock()
		return
	}
	delete(g.calls, c)
	if c.log == nil {
		g.mu.Unlock()
		return
	}
	g.wg.Add(1)
	g.mu.Unlock()
	cleanup := func() {
		defer g.wg.Done()
		c.log.close()
	}
	if async {
		go cleanup()
	} else {
		cleanup()
	}
}
func (c *GRPCCall) Snapshot(ctx context.Context) (*GRPCSnapshot, error) {
	c.mu.Lock()
	log, schema, disposed := c.log, c.schema, c.disposed
	c.mu.Unlock()
	if disposed || log == nil {
		return nil, errors.New("gRPC conversation unavailable")
	}
	snap, err := log.snapshot(ctx)
	if err == nil {
		snap.ClientSchema = schema
	}
	return snap, err
}
func (c *GRPCCall) notify(terminal bool) {
	c.mu.Lock()
	send := c.sink != nil
	seq := c.state.Sequence
	c.mu.Unlock()
	if !send {
		return
	}
	e := GRPCClientEvent{ID: c.ID, Terminal: terminal, Sequence: seq, call: c}
	if terminal {
		c.service.publishLiveUnbounded(e)
		return
	}
	if c.queued.Swap(true) {
		return
	}
	if b := c.service.liveBatcher; b != nil {
		if err := b.Publish(e); err != nil {
			c.queued.Store(false)
		}
	} else {
		c.service.publishLive(e)
	}
}

type schemaProvider interface {
	SchemaForCall(context.Context, protoschema.Ref) (*protoschema.Schema, error)
}

func (c *GRPCCall) Start(ctx context.Context) (err error) {
	c.mu.Lock()
	if c.started || c.disposed {
		c.mu.Unlock()
		return errors.New("gRPC operation already started or closed")
	}
	c.started = true
	c.mu.Unlock()
	g := &c.service.grpcClients
	if err = g.register(c.ctx, c.cancel); err != nil {
		c.finish(err)
		return err
	}
	var conn *grpc.ClientConn
	handedOff := false
	defer func() {
		if !handedOff {
			defer g.finish(c.ctx)
			if conn != nil {
				conn.Close()
			}
			// A panic during preparation is recovered by runtime.Run. Always
			// settle the operation while unwinding, even without a return error.
			if err == nil {
				err = errors.New("gRPC startup interrupted")
			}
			c.finish(err)
		}
	}()
	g.mu.Lock()
	if g.calls == nil {
		g.calls = make(map[*GRPCCall]struct{})
	}
	g.calls[c] = struct{}{}
	g.mu.Unlock()
	stop := context.AfterFunc(ctx, c.cancel)
	defer stop()
	if err = c.cfg.ValidateOptions(); err != nil {
		return err
	}
	md, err := grpcMetadata(c.cfg.Metadata)
	if err != nil {
		return err
	}
	lib, ok := c.service.protoCatalog.(schemaProvider)
	if !ok {
		return errors.New("gRPC schema service unavailable")
	}
	schema, err := lib.SchemaForCall(c.ctx, c.cfg.Schema)
	if err != nil {
		return err
	}
	m, err := schema.Method(c.cfg.Method)
	if err != nil {
		return err
	}
	c.mu.Lock()
	c.schema, c.method = schema, m
	c.mu.Unlock()
	var initial *grpcMessage
	if !m.IsStreamingClient() {
		initial, err = c.prepare(ctx, c.cfg.JSON)
		if err != nil {
			return err
		}
	}
	log, err := newGRPCClientLog(c.service.getCacheThreshold(), c.cfg.Schema)
	if err != nil {
		return err
	}
	c.mu.Lock()
	c.state.ClientStreaming = m.IsStreamingClient()
	c.state.ServerStreaming = m.IsStreamingServer()
	c.log = log
	c.mu.Unlock()
	conn, err = c.service.grpcConnection(c.cfg, nil, grpc.WithStatsHandler(&grpcStats{call: c}))
	if err != nil {
		return err
	}
	if !stop() || ctx.Err() != nil || c.ctx.Err() != nil {
		return context.Canceled
	}
	c.cfg.JSON, c.cfg.Metadata, c.cfg.CustomProxy = "", nil, ""
	handedOff = true
	go func() {
		defer g.finish(c.ctx)
		err := c.invoke(conn, md, initial)
		conn.Close()
		c.finish(err)
	}()
	return nil
}

func (c *GRPCCall) Send(ctx context.Context, body string) error { return c.enqueue(ctx, body, false) }
func (c *GRPCCall) EndSending(ctx context.Context) error        { return c.enqueue(ctx, "", true) }
func (c *GRPCCall) enqueue(ctx context.Context, body string, end bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	c.mu.Lock()
	if !c.state.CanSend() || c.ctx.Err() != nil {
		c.mu.Unlock()
		return errors.New("gRPC input is closed or busy")
	}
	c.state.Busy = true
	c.mu.Unlock()
	input := grpcInput{end: end}
	var err error
	if !end {
		input.msg, err = c.prepare(ctx, body)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if err == nil {
		err = ctx.Err()
	}
	if err == nil {
		err = c.ctx.Err()
	}
	if err != nil {
		c.state.Busy = false
		return err
	}
	select {
	case c.input <- input:
		return nil
	default:
		c.state.Busy = false
		return errors.New("gRPC input already queued")
	}
}

func (c *GRPCCall) invoke(conn *grpc.ClientConn, md metadata.MD, initial *grpcMessage) error {
	ctx := metadata.NewOutgoingContext(c.ctx, md)
	if c.cfg.TimeoutMS > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, time.Duration(c.cfg.TimeoutMS)*time.Millisecond)
		defer cancel()
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	options := []grpc.CallOption{grpc.ForceCodecV2(grpcProtoCodec{output: c.method.Output()})}
	if c.cfg.Compression == "gzip" {
		options = append(options, grpc.UseCompressor(gzip.Name))
	}
	desc := &grpc.StreamDesc{ClientStreams: c.method.IsStreamingClient(), ServerStreams: c.method.IsStreamingServer()}
	if !desc.ClientStreams && !desc.ServerStreams {
		return conn.Invoke(ctx, c.cfg.Method, initial, new(grpcMessage), options...)
	}
	stream, err := conn.NewStream(ctx, desc, c.cfg.Method, options...)
	if err != nil {
		return err
	}
	c.mu.Lock()
	c.state.Active = true
	c.mu.Unlock()
	c.notify(false)
	sent := make(chan error, 1)
	go func() {
		err := c.sendLoop(ctx, stream, initial)
		if err != nil && !errors.Is(err, io.EOF) && ctx.Err() == nil {
			cancel()
		}
		sent <- err
	}()
	for {
		err = stream.RecvMsg(new(grpcMessage))
		if err != nil || !desc.ServerStreams {
			break
		}
	}
	cancel()
	sendErr := <-sent
	if sendErr != nil && !errors.Is(sendErr, io.EOF) && !errors.Is(sendErr, context.Canceled) && status.Code(err) == codes.Canceled {
		return sendErr
	}
	if errors.Is(err, io.EOF) {
		return nil
	}
	return err
}

func (c *GRPCCall) sendLoop(ctx context.Context, stream grpc.ClientStream, initial *grpcMessage) error {
	if initial != nil {
		if err := stream.SendMsg(initial); err != nil {
			return err
		}
		return stream.CloseSend()
	}
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case input := <-c.input:
			var err error
			if input.end {
				err = stream.CloseSend()
			} else {
				err = stream.SendMsg(input.msg)
			}
			c.mu.Lock()
			c.state.Busy = false
			c.state.HalfClosed = input.end || err != nil
			c.mu.Unlock()
			c.notify(false)
			if input.end || err != nil {
				return err
			}
		}
	}
}
func (c *GRPCCall) finish(err error) {
	c.cancel()
	if c.log != nil {
		if writeErr := c.log.finish(); writeErr != nil && err == nil {
			err = writeErr
		}
	}
	c.mu.Lock()
	// The sender has exited. A concurrent preparation rechecks c.ctx
	// under this lock before publishing its input.
	c.input = nil
	if c.log == nil || c.disposed {
		c.schema, c.method = nil, nil
	}
	c.cfg.JSON, c.cfg.Metadata, c.cfg.CustomProxy = "", nil, ""
	if c.failure != nil {
		err = c.failure
	}
	code := status.Code(err)
	if errors.Is(err, context.Canceled) {
		code = codes.Canceled
	}
	if errors.Is(err, context.DeadlineExceeded) {
		code = codes.DeadlineExceeded
	}
	c.state.Code = grpcwire.Code{Present: true, Value: uint32(code)}
	if err != nil {
		c.state.Message = status.Convert(err).Message()
	}
	c.state.Terminal = true
	c.state.Active = false
	c.state.Busy = false
	disposed := c.disposed
	c.mu.Unlock()
	if disposed {
		c.release(false)
	} else {
		c.notify(true)
	}
	close(c.done)
}

func grpcMetadataRows(md metadata.MD) []GRPCMetadata {
	var result []GRPCMetadata
	for _, key := range slices.Sorted(maps.Keys(md)) {
		for _, v := range md[key] {
			if strings.HasSuffix(key, "-bin") {
				v = base64.StdEncoding.EncodeToString([]byte(v))
			}
			result = append(result, GRPCMetadata{Enabled: true, Name: key, Value: v})
		}
	}
	return result
}

// grpc-go's payload observations also cover Invoke, including a failed unary
// call that already sent its input. Copy synchronously while Payload is valid.
type grpcStats struct{ call *GRPCCall }

func (*grpcStats) TagRPC(ctx context.Context, _ *stats.RPCTagInfo) context.Context   { return ctx }
func (*grpcStats) TagConn(ctx context.Context, _ *stats.ConnTagInfo) context.Context { return ctx }
func (*grpcStats) HandleConn(context.Context, stats.ConnStats)                       {}
func (h *grpcStats) HandleRPC(_ context.Context, ev stats.RPCStats) {
	c := h.call
	var err error
	switch e := ev.(type) {
	case *stats.OutPayload:
		err = c.log.record(grpcwire.Request, e.Payload)
	case *stats.InPayload:
		err = c.log.record(grpcwire.Response, e.Payload)
	case *stats.InHeader:
		rows := grpcMetadataRows(e.Header)
		c.mu.Lock()
		c.state.Header = rows
		c.mu.Unlock()
		c.notify(false)
		return
	case *stats.InTrailer:
		rows := grpcMetadataRows(e.Trailer)
		c.mu.Lock()
		c.state.Trailer = rows
		c.mu.Unlock()
		return
	default:
		return
	}
	c.mu.Lock()
	if err != nil {
		c.failure = fmt.Errorf("store gRPC message: %w", err)
		c.cancel()
	} else {
		c.state.Sequence++
	}
	c.mu.Unlock()
	c.notify(false)
}
