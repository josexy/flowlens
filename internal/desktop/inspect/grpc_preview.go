package inspect

import (
	"context"
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/runtime"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	"github.com/josexy/flowlens/internal/pkg/grpcwire"
	"github.com/josexy/flowlens/internal/pkg/protoschema"
	proxyservice "github.com/josexy/flowlens/internal/services/proxy_service"
	"github.com/josexy/flowlens/locales"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

type rpcPreview struct {
	rpcPreviewTarget
	view    *widgets.CodeView
	loading bool
	unknown bool
	problem string
}

// An append to the other side leaves this key and the mounted editor intact.
type rpcPreviewTarget struct {
	row      proxyservice.GRPCRow
	ref      protoschema.Ref
	name     string
	encoding string
	digest   string
}

func (c *rpcList) previewTarget() rpcPreviewTarget {
	g, p := c.snapshot.Get(), c.page.Get()
	if g == nil || c.deps.Library == nil || g.Count[c.side] != 1 || p == nil || len(p.rows) != 1 || g.Unavailable[c.side] {
		return rpcPreviewTarget{}
	}
	codec, encoding := rpcCodec(g, c.side)
	m, _ := c.method()
	if codec != "proto" || c.side == grpcwire.Request && m.ClientStreaming || c.side == grpcwire.Response && m.ServerStreaming {
		return rpcPreviewTarget{}
	}
	_, digest := c.schemaInfo()
	return rpcPreviewTarget{row: p.rows[0], ref: c.match.Get().Ref, name: c.name(c.side), encoding: encoding, digest: digest}
}

func (c *rpcList) previewJob() string { return c.pageJob + ":preview" }

func (c *rpcList) watchPreview() {
	ui.Watch(c.previewTarget, func(target, _ rpcPreviewTarget) {
		jobs := c.deps.Runtime.Jobs
		jobs.Cancel(c.previewJob())
		if p := c.previews[c.side]; p != nil && p.rpcPreviewTarget == target {
			c.preview.Set(p)
			c.resume()
			return
		}
		c.previews[c.side] = nil
		if target.row.Position == 0 {
			c.preview.Set(nil)
			c.resume()
			return
		}
		loading := target.name != ""
		c.preview.Set(&rpcPreview{rpcPreviewTarget: target, loading: loading})
		if !loading {
			c.resume()
			return
		}
		g, lib := c.snapshot.Peek(), c.deps.Library.Library
		runtime.Run(jobs, c.previewJob(), func(ctx context.Context) (protoschema.Decoded, error) {
			_, payload, err := readRPCPayload(ctx, g, target.row)
			if err != nil {
				return protoschema.Decoded{}, err
			}
			return decodeRPCPayload(ctx, lib, target.ref, target.name, payload)
		}, func(d protoschema.Decoded, err error) {
			defer c.resume()
			if c.disposed || c.lists[c.side] != c || c.snapshot.Peek() != g || c.previewTarget() != target {
				return
			}
			p := &rpcPreview{rpcPreviewTarget: target, unknown: d.Unknown}
			if err != nil {
				p.problem = err.Error()
			} else {
				p.view = rpcJSONView(d.JSON)
				c.previews[c.side] = p
			}
			c.preview.Set(p)
		})
	})
}

func rpcJSONView(text string) *widgets.CodeView {
	view := widgets.NewCodeView("json", true)
	view.State().GutterDigits = 3
	view.SetText(text)
	return view
}

func (c *rpcList) caption(t nui.Theme) {
	ui.Show(func() bool {
		return c.page.Get() != nil && (c.preview.Get() == nil || c.name(c.side) == "")
	}, func() {
		label := ui.Text(func() string {
			name := c.name(c.side)
			if name == "" {
				name = c.path()
			} else {
				name = name[strings.LastIndexByte(name, '.')+1:]
			}
			if c.preview.Get() == nil {
				return fmt.Sprintf("%s (%d) · %s", c.direction(c.side), c.Count(c.side), name)
			}
			return name
		}).Style(s.SingleLine(true), s.Grow(1), s.Basis(0), s.MinWidth(0), s.TextColor(func() s.Color { return t.Get().Muted }))
		nui.Tooltip(t, label, c.info, nui.TooltipOptions{})
	})
}

func (c *rpcList) info() string {
	lines := []string{c.path() + " · " + c.shape(), c.decision()}
	if p := c.preview.Get(); p != nil {
		lines = append(lines, c.rowText(p.row))
	} else if name := c.name(c.side); name != "" {
		lines = append(lines, name)
	}
	if g := c.snapshot.Get(); g != nil {
		endpoint, path := proxyservice.GRPCTarget(g.Entry)
		if target, err := protoschema.Endpoint(endpoint); err == nil {
			lines = append(lines, target)
		}
		if lib := c.deps.Library; lib != nil && c.match.Get().Ref.SetID == "" {
			candidates := lib.Catalog().Candidates(endpoint, path)
			if len(candidates) > 1 {
				for _, ref := range candidates {
					if set, ok := lib.Find(ref); ok {
						lines = append(lines, set.Name)
					}
				}
			}
		}
	}
	return strings.Join(lines, "\n")
}

func (c *rpcList) actions(t nui.Theme) {
	ui.Show(func() bool { return c.snapshot.Get() != nil }, func() {
		if c.deps.Library != nil {
			ui.Dynamic(func() {
				iconButton(t, "grpc-library", lucide.BookOpen(), locales.GrpcLibrary(), false, c.deps.Library.Open)
			})
		}
		c.latestButton(t)
		ui.DynamicOn(c.preview.Get, func(p *rpcPreview) {
			if p == nil {
				return
			}
			ui.Dynamic(func() {
				iconButton(t, "grpc-details", lucide.Maximize2(), locales.GrpcViewMessage(), false, func() { c.open(p.row) })
			})
			if p.view != nil {
				wrapButton(t, p.view)
				ui.Dynamic(func() {
					iconButton(t, "grpc-copy", lucide.Copy(), locales.GrpcCopyJSON(), false, func() {
						ui.Current().WriteClipboard(p.view.Text())
						c.deps.Notifier.Success(locales.DetailBodyCopied())
					})
				})
			}
			ui.Dynamic(func() {
				iconButton(t, "grpc-save", lucide.Download(), locales.GrpcSaveFrame(), c.saving.Get() || c.deps.PickSavePath == nil, func() { c.saveFrame(p.row) })
			})
		})
	})
}

func (c *rpcList) showPreview(t nui.Theme, p *rpcPreview) {
	if p.problem != "" {
		widgets.PaneWarning(t, func() string { return locales.GrpcDecodeFailure() + " · " + p.problem })
	}
	if p.view != nil {
		widgets.PaneContent(func() { p.view.Build(t, c.deps.Settings.CodeFont) })
		if p.unknown {
			widgets.PaneWarning(t, locales.GrpcUnknownFields)
		}
		return
	}
	ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Align(s.Center), s.Justify(s.Center), s.Gap(6)).Children(func() {
		if p.loading {
			widgets.Spinner(t)
			return
		}
		if p.problem != "" {
			nui.Button(t, locales.GrpcViewMessage, nui.ButtonOptions{Leading: lucide.Maximize2(), Size: nui.SM, Variant: nui.Soft}).OnClick(func() { c.open(p.row) })
			return
		}
		ui.Text(c.decision).Style(s.SingleLine(true), s.TextColor(func() s.Color { return t.Get().Muted }))
		nui.Button(t, locales.GrpcConfigureProto, nui.ButtonOptions{Leading: lucide.BookOpen(), Size: nui.SM, Variant: nui.Soft}).OnClick(c.deps.Library.Open)
		nui.Button(t, locales.GrpcViewHex, nui.ButtonOptions{Color: nui.Neutral, Variant: nui.Ghost, Size: nui.XS}).OnClick(func() { c.open(p.row) })
	})
}
