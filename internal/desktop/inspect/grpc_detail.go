package inspect

import (
	"context"
	"fmt"
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/logic"
	"github.com/josexy/flowlens/internal/desktop/runtime"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	"github.com/josexy/flowlens/internal/pkg/grpcwire"
	"github.com/josexy/flowlens/internal/pkg/protoschema"
	protoservice "github.com/josexy/flowlens/internal/services/proto_service"
	proxyservice "github.com/josexy/flowlens/internal/services/proxy_service"
	"github.com/josexy/flowlens/locales"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

type rpcDetail struct {
	raw, problem, codec string
	decoded             protoschema.Decoded
	size                int
}

// Retain the original bytes for explicit inspection even if decompression fails.
func readRPCPayload(ctx context.Context, g *proxyservice.GRPCSnapshot, r proxyservice.GRPCRow) (raw, payload []byte, err error) {
	raw, err = g.ReadFrame(ctx, r.Frame)
	if err != nil {
		return nil, nil, err
	}
	_, encoding := rpcCodec(g, r.Direction)
	payload, err = r.Payload(raw, encoding)
	return raw, payload, err
}

func decodeRPCPayload(ctx context.Context, library *protoservice.Service, ref protoschema.Ref, name string, payload []byte) (protoschema.Decoded, error) {
	schema, err := library.Schema(ctx, ref)
	if err != nil {
		return protoschema.Decoded{}, err
	}
	return schema.Decode(ctx, name, payload)
}

func readRPCMessage(ctx context.Context, g *proxyservice.GRPCSnapshot, r proxyservice.GRPCRow, library *protoservice.Service, ref protoschema.Ref, name string, client bool) *rpcDetail {
	codec, _ := rpcCodec(g, r.Direction)
	raw, payload, err := readRPCPayload(ctx, g, r)
	d := &rpcDetail{size: -1, codec: codec, raw: string(raw)}
	if err != nil {
		d.problem = err.Error()
		return d
	}
	d.size = len(payload)
	if client {
		d.raw = string(payload)
	}
	if codec != "proto" {
		return d
	}
	if name != "" && (g.ClientSchema != nil || library != nil) {
		if g.ClientSchema != nil {
			d.decoded, err = g.ClientSchema.Decode(ctx, name, payload)
		} else {
			d.decoded, err = decodeRPCPayload(ctx, library, ref, name, payload)
		}
		if err != nil {
			d.problem = err.Error()
		}
	}
	return d
}

func (c *rpcList) open(row proxyservice.GRPCRow) {
	if c.disposed || c.lists[c.side] != c || row.Direction != c.side || row.Position == 0 {
		return
	}
	c.current.Set(row)
	c.selected.Set(rpcKey(row))
	c.detail.Set(nil)
	c.opened.Set(true)
}
func (c *Conversation) decode(digest string) {
	g, r, ref := c.snapshot.Peek(), c.current.Peek(), c.match.Peek().Ref
	if !c.opened.Peek() || g == nil {
		return
	}
	c.detail.Set(nil)
	var lib *protoservice.Service
	if c.deps.Library != nil {
		lib = c.deps.Library.Library
	}
	name, client := c.name(r.Direction), c.src.Client
	runtime.Run(c.deps.Runtime.Jobs, c.job()+"decode", func(ctx context.Context) (*rpcDetail, error) {
		return readRPCMessage(ctx, g, r, lib, ref, name, client), nil
	}, func(d *rpcDetail, err error) {
		_, current := c.schemaInfo()
		if c.disposed || current != digest || !c.opened.Peek() || c.match.Peek().Ref != ref || c.current.Peek() != r || g != c.snapshot.Peek() {
			return
		}
		if err != nil {
			d = &rpcDetail{problem: err.Error(), size: -1}
		}
		c.detail.Set(d)
	})
}
func (c *Conversation) saveFrame(r proxyservice.GRPCRow) {
	if c.saving.Peek() || c.deps.PickSavePath == nil || c.disposed {
		return
	}
	g := c.snapshot.Peek()
	side := "request"
	if r.Direction == grpcwire.Response {
		side = "response"
	}
	path, err := c.deps.PickSavePath(fmt.Sprintf("grpc-%s-%d.bin", side, r.Position))
	if err != nil {
		c.deps.Notifier.Error(err.Error())
		return
	}
	if path == "" || g != c.snapshot.Peek() || c.disposed {
		return
	}
	c.saving.Set(true)
	runtime.Run(c.deps.Runtime.Jobs, c.job()+"save", func(ctx context.Context) (struct{}, error) {
		return struct{}{}, g.SaveFrame(ctx, r.Frame, path)
	}, func(_ struct{}, err error) {
		c.saving.Set(false)
		if err != nil {
			c.deps.Notifier.Error(err.Error())
		} else {
			c.deps.Notifier.Success(locales.GrpcSavedFrame())
		}
		c.resume()
	})
}
func (c *Conversation) Dialogs(t nui.Theme) {
	type target struct {
		row    proxyservice.GRPCRow
		ref    protoschema.Ref
		digest string
	}
	ui.Watch(func() target {
		if !c.opened.Get() {
			return target{}
		}
		_, digest := c.schemaInfo()
		return target{c.current.Get(), c.match.Get().Ref, digest}
	}, func(next, previous target) {
		if next.row.Position != 0 {
			c.decode(next.digest)
		} else if previous.row.Position != 0 {
			c.deps.Runtime.Jobs.Cancel(c.job() + "decode")
			c.detail.Set(nil)
			c.resume()
		}
	})
	widgets.DetailDialog(t, c.opened, func() widgets.DetailDialogOptions {
		r, d := c.current.Get(), c.detail.Get()
		title := locales.GrpcMessage() + " #" + strconv.FormatUint(r.Position, 10)
		o := widgets.DetailDialogOptions{Title: title}
		if !c.src.Client {
			o.Actions = append(o.Actions, widgets.DetailAction{Key: "save", Icon: lucide.Download(), Label: locales.GrpcSaveFrame(), Disabled: c.saving.Get() || c.deps.PickSavePath == nil, Run: func() { c.saveFrame(r) }})
		}
		if d != nil && d.decoded.JSON != "" {
			o.Actions = append(o.Actions, widgets.DetailAction{Key: "copy", Icon: lucide.Copy(), Label: locales.GrpcCopyJSON(), Run: func() {
				ui.Current().WriteClipboard(d.decoded.JSON)
				c.deps.Notifier.Success(locales.DetailBodyCopied())
			}})
			m, known := c.method()
			if known && !c.src.Client && r.Direction == grpcwire.Request && c.deps.EditGRPC != nil {
				o.Actions = append(o.Actions, widgets.DetailAction{Key: "edit", Icon: lucide.Pencil(), Label: locales.GrpcEditMessage(), Run: func() {
					edit := GRPCEdit{Entry: c.snapshot.Peek().Entry, Path: m.Path, Ref: c.match.Peek().Ref, JSON: d.decoded.JSON, Unknown: d.decoded.Unknown}
					c.opened.Set(false)
					c.deps.EditGRPC(edit)
				}})
			}
		}
		o.Header = func(t nui.Theme) {
			ui.Text(func() string {
				r := c.current.Get()
				title := c.direction(r.Direction) + " · " + logic.FormatFileSize(int64(r.Length))
				if r.Compressed {
					title += " · " + c.encoding(r)
					if d := c.detail.Get(); d != nil && d.size >= 0 {
						title += " → " + logic.FormatFileSize(int64(d.size))
					}
				}
				if name := c.name(r.Direction); name != "" {
					title += " · " + name
				}
				return title
			}).Style(s.SingleLine(true), s.Grow(1), s.MinWidth(0))
		}
		o.Content = func(t nui.Theme) {
			ui.DynamicOn(c.detail.Get, func(d *rpcDetail) {
				if d == nil {
					ui.Text(locales.AppLoading)
					return
				}
				c.showDetail(t, d)
			})
		}
		return o
	})
}

func (c *Conversation) showDetail(t nui.Theme, d *rpcDetail) {
	mode := "hex"
	if d.decoded.Message != nil {
		mode = "fields"
	}
	choice := ui.NewSignal(mode)
	var json *widgets.CodeView
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0)).Children(func() {
		if d.problem != "" {
			widgets.PaneWarning(t, func() string { return locales.GrpcDecodeFailure() + " · " + d.problem })
		} else if d.codec != "proto" {
			widgets.PaneWarning(t, func() string { return locales.GrpcUnsupported() + " · " + d.codec })
		}
		if d.decoded.Unknown {
			widgets.PaneWarning(t, locales.GrpcUnknownFields)
		}
		if d.raw == "" && !c.src.Client {
			return
		}
		rpcLine(func() {
			tab := func(id string, label func() string) {
				rpcButton(t, "grpc-"+id, label, func() bool { return choice.Get() == id }, func() { choice.Set(id) })
			}
			if d.decoded.Message != nil {
				tab("fields", locales.GrpcFields)
			}
			if d.decoded.JSON != "" {
				tab("json", func() string { return "ProtoJSON" })
			}
			tab("hex", locales.DetailHex)
			rpcHint(t, c.decision)
		})
		ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Basis(0)).Children(func() {
			ui.DynamicOn(choice.Get, func(mode string) {
				switch mode {
				case "hex":
					NewHexView(c.deps).Build(t, 1, d.raw, true)
				case "fields":
					showRPCFields(t, d.decoded.Message)
				case "json":
					if json == nil {
						json = rpcJSONView(d.decoded.JSON)
					}
					json.BuildUnframed(c.deps.Settings.CodeFont)
				}
			})
		})
	})
}
