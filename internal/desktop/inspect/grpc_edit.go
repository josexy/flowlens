package inspect

import (
	"context"

	"github.com/josexy/flowlens/internal/desktop/protolibrary"
	"github.com/josexy/flowlens/internal/desktop/runtime"
	"github.com/josexy/flowlens/internal/pkg/grpcwire"
	"github.com/josexy/flowlens/internal/pkg/protoschema"
	proxyservice "github.com/josexy/flowlens/internal/services/proxy_service"
	"github.com/josexy/flowlens/locales"
)

// Resolve localized guidance when the table displays it on the main thread.
type grpcEditHint func() string

func (hint grpcEditHint) Error() string { return hint() }

// ShowGRPCRequest selects the request pane even if the panel has yet to mount.
func (p *Panel) ShowGRPCRequest() {
	p.requestTab = tabRequestBody
	p.requestChoice.Set(tabRequestBody)
	p.rpcTab[grpcwire.Request].Set(rpcMessages)
	if entry := p.data.SelectedEntry(); entry != nil && entry.ID == p.entryID {
		p.syncBodyDemand(entry)
	}
}

// EditGRPCRequest uses an independent reader. Editing a row must neither
// replace a live inspector subscription nor request both complete HTTP bodies.
func (p *Panel) EditGRPCRequest(job string, id uint64, focus bool, current func() bool, done func(string, error)) {
	lib := p.deps.Library
	load := p.deps.OpenGRPC(id).Load
	service, catalog, sets := lib.Library, lib.Catalog(), lib.Sets()
	// Prefer the definition currently displayed after a binding change.
	var selected protoschema.Match
	if c := p.rpc.Peek(); c != nil && !c.disposed && c.id == id {
		selected = c.match.Peek()
	}
	valid := func() bool { return current() && service.Catalog() == catalog }
	runtime.Run(p.deps.Runtime.Jobs, job, func(ctx context.Context) (*GRPCEdit, error) {
		g, err := load(ctx)
		if err != nil {
			return nil, err
		}
		defer g.Close()
		if g == nil || !proxyservice.IsGRPC(g.Entry) || g.Entry.ID != id {
			return nil, grpcEditHint(locales.DetailRequestBodyUnavailable)
		}
		if hint := grpcEditProblem(g); hint != nil {
			return nil, hint
		}
		endpoint, path := proxyservice.GRPCTarget(g.Entry)
		match := selected
		if match.State == "" {
			match = initialRPCMatch(g.Match, catalog.Resolve(endpoint, path), path, sets)
		}
		set, ok := protolibrary.FindSet(sets, match.Ref)
		method, known := rpcMethod(set.Summary, path)
		if !ok || !known {
			return nil, grpcEditHint(locales.GrpcEditConfigure)
		}
		rows, err := g.Rows(ctx, grpcwire.Request, 0)
		if err != nil {
			return nil, err
		}
		d, err := decodeRPCRow(ctx, g, rows[0], service, match.Ref, method.Input)
		if err != nil || d.JSON == "" {
			return nil, grpcEditHint(locales.GrpcDecodeFailure)
		}
		return &GRPCEdit{Entry: g.Entry, Path: path, Ref: match.Ref, JSON: d.JSON, Unknown: d.Unknown}, nil
	}, func(edit *GRPCEdit, err error) {
		if !valid() {
			done("", nil)
		} else if err != nil {
			done("", err)
		} else {
			edit.Background, edit.Current, edit.Done = !focus, valid, done
			p.deps.EditGRPC(*edit)
		}
	})
}

func grpcEditProblem(g *proxyservice.GRPCSnapshot) error {
	const side = grpcwire.Request
	pending := g.Pending[side]
	codec, _ := rpcCodec(g, side)
	switch {
	case g.Unavailable[side]:
		return grpcEditHint(locales.DetailRequestBodyUnavailable)
	case !g.Framed[side] || codec != "proto":
		return grpcEditHint(locales.GrpcUnsupported)
	case g.Count[side] > 1:
		return grpcEditHint(locales.GrpcEditSelect)
	case pending.Invalid || pending.Prefix != 0:
		return grpcEditHint(locales.GrpcPartial)
	case g.Count[side] == 0:
		return grpcEditHint(locales.GrpcEmpty)
	}
	return nil
}
