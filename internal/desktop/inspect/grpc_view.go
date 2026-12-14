package inspect

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/logic"
	"github.com/josexy/flowlens/internal/desktop/protolibrary"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	"github.com/josexy/flowlens/internal/pkg/grpcwire"
	proxyservice "github.com/josexy/flowlens/internal/services/proxy_service"
	"github.com/josexy/flowlens/locales"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

func rpcLine(content func()) {
	ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Align(s.Center), s.Padding(2, 8), s.Gap(5)).Children(content)
}
func rpcHint(t nui.Theme, label func() string) {
	ui.Text(label).Style(s.SingleLine(true), s.Grow(1), s.Basis(0), s.MinWidth(0), s.TextColor(func() s.Color { return t.Get().Muted }))
}
func rpcButton(t nui.Theme, key string, label func() string, on func() bool, run func()) {
	nui.Button(t, label, func() nui.ButtonOptions {
		opt := nui.ButtonOptions{Color: nui.Neutral, Size: nui.XS, Variant: nui.Ghost}
		if on() {
			opt.Color = nui.Primary
			opt.Variant = nui.Soft
		}
		return opt
	}).Key(key).OnClick(run)
}

func (c *Conversation) Build(t nui.Theme, side grpcwire.Direction) {
	c.mount(side).build(t)
}

// PrepareResponse starts the normal page read before a fast client call
// replaces the displayed result. Build takes over the same page and cursor.
func (c *Conversation) PrepareResponse() func() bool {
	view := c.prepareList(grpcwire.Response)
	return func() bool {
		return c.problem.Get() != "" || view.pageErr.Get() != "" || view.page.Get() != nil
	}
}

func (c *Conversation) mount(side grpcwire.Direction) *rpcList {
	view := c.prepareList(side)
	ui.OnCleanup(func() {
		if c.lists[side] == view {
			c.lists[side] = nil
			c.deps.Runtime.Jobs.Cancel(view.pageJob)
			c.deps.Runtime.Jobs.Cancel(view.previewJob())
			c.resume()
		}
	})
	return view
}

func (c *Conversation) prepareList(side grpcwire.Direction) *rpcList {
	if view := c.lists[side]; view != nil {
		return view
	}
	position := c.positions.sides[side]
	if position == nil {
		position = &rpcPosition{follow: true, scroll: ui.NewScrollState(), selected: ui.NewSignal("")}
		c.positions.sides[side] = position
	}
	view := &rpcList{
		Conversation: c, rpcPosition: position, side: side, pageJob: fmt.Sprintf("%spage:%d", c.job(), side),
		preview: ui.NewSignal[*rpcPreview](nil),
		page:    ui.NewSignal[*rpcPage](nil), pageErr: ui.NewSignal(""),
	}
	c.lists[side] = view
	if snapshot := c.snapshot.Peek(); snapshot != nil {
		if p := c.previews[side]; p != nil && snapshot.Count[side] == 1 && !snapshot.Unavailable[side] && !snapshot.Degraded {
			// A snapshot can only append to an existing frame. watchPreview
			// rechecks the method and schema before reusing the document.
			view.page.Set(&rpcPage{rows: []proxyservice.GRPCRow{p.row}})
		} else if c.release == nil {
			if c.pending == nil {
				c.Refresh()
			}
		} else {
			view.refresh(nil, snapshot)
		}
	}
	return view
}

func (c *Conversation) shape() string {
	if m, ok := c.method(); ok {
		return protolibrary.Shape(m)
	}
	return locales.GrpcUnknownShape()
}

func (c *rpcList) latestButton(t nui.Theme) {
	ui.Show(func() bool { return c.Count(c.side) > 1 }, func() {
		ui.Dynamic(func() { iconButton(t, "grpc-latest", lucide.ArrowDownToLine(), locales.GrpcLatest(), false, c.jump) })
	})
}

func (c *rpcList) build(t nui.Theme) {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0), s.MinWidth(0)).Children(func() {
		if c.src.Client {
			widgets.PaneToolbar(func() {
				ui.Text(func() string { return c.name(c.side) }).Style(s.MinWidth(0), s.SingleLine(true)).TooltipTruncated()
			}, func() { c.latestButton(t) })
		}
		ui.Show(func() bool { return c.problem.Get() != "" }, func() { widgets.PaneWarning(t, c.problem.Get) })
		ui.Show(func() bool { return c.pageErr.Get() != "" }, func() { widgets.PaneWarning(t, c.pageErr.Get) })
		ui.Show(func() bool { return c.snapshot.Get() != nil }, func() {
			ui.Show(func() bool { return c.notice() != "" }, func() { widgets.PaneWarning(t, c.notice) })
			ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Basis(0)).Children(func() {
				ui.DynamicOn(c.preview.Get, func(preview *rpcPreview) {
					if preview != nil {
						c.showPreview(t, preview)
						return
					}
					ui.Show(func() bool { p := c.page.Get(); return p != nil && len(p.rows) != 0 }, func() {
						widgets.PaneContent(func() { c.rows(t) })
					}, func() {
						ui.Show(func() bool { return c.page.Get() != nil && c.notice() == "" }, func() {
							ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
								ui.Text(locales.GrpcEmpty).Style(s.TextColor(func() s.Color { return t.Get().Muted }))
							})
						})
					})
				})
			})
			ui.Show(func() bool {
				p := c.page.Get()
				return p != nil && (c.Count(c.side) > proxyservice.GRPCPageSize || uint64(len(p.rows)) < c.Count(c.side))
			}, func() { c.pagination(t) })
		}, func() {
			ui.Show(func() bool { return c.problem.Get() == "" }, func() { ui.Text(locales.GrpcOpening).Style(s.Padding(12)) })
		})
	})
}

func (c *rpcList) jump() {
	if g := c.snapshot.Peek(); g != nil {
		c.fetch(latestStart(g.Count[c.side]), true)
	}
}
func (c *rpcList) pagination(t nui.Theme) {
	rpcLine(func() {
		ui.Dynamic(func() {
			p := c.page.Get()
			iconButton(t, "grpc-previous", lucide.ChevronLeft(), locales.GrpcPreviousPage(), p.start == 0, func() { c.fetch(uint64(max(int64(p.start)-proxyservice.GRPCPageSize, 0)), false) })
		})
		rpcHint(t, func() string {
			p := c.page.Get()
			end := p.start + uint64(len(p.rows))
			length := c.Count(c.side)
			text := fmt.Sprintf("%d–%d / %d", p.start+1, end, length)
			if length > end {
				text += fmt.Sprintf("   +%d", length-end)
			}
			return text
		})
		ui.Dynamic(func() {
			p := c.page.Get()
			n := c.Count(c.side)
			next := p.start + uint64(len(p.rows))
			iconButton(t, "grpc-next", lucide.ChevronRight(), locales.GrpcNextPage(), next >= n, func() { c.fetch(next, false) })
		})
	})
}

func (c *Conversation) encoding(r proxyservice.GRPCRow) string {
	if c.src.Client {
		return locales.GrpcApplicationPayload()
	}
	if !r.Compressed {
		return "identity"
	}
	_, enc := rpcCodec(c.snapshot.Get(), r.Direction)
	if enc == "" {
		return "?"
	}
	return enc
}

func (c *Conversation) rowText(r proxyservice.GRPCRow) string {
	size, name := logic.FormatFileSize(int64(r.Length)), c.name(r.Direction)
	if c.src.Client {
		summary := fmt.Sprintf("#%d  ·  %s", r.Position, size)
		if name != "" {
			summary += "  ·  " + name
		}
		return summary
	}
	return fmt.Sprintf("#%d  %s  ·  %s  ·  %s  %s", r.Position, c.direction(r.Direction), size, c.encoding(r), name)
}

func rpcRowStyle(t nui.Theme, row ui.ListRow) s.Attr {
	return t.Style(func(tok nui.Tokens) s.Attr {
		bg := tok.Background
		if row.Selected() {
			bg = tok.Elevated
		}
		// Override the focused list's accent text along with its background.
		return s.Of(s.Background(bg), s.TextColor(tok.Highlighted), s.Hover(s.Background(tok.Elevated)), s.BorderWidth(0, 0, 1, 0), s.BorderColor(tok.Border))
	})
}

func (c *rpcList) rows(t nui.Theme) {
	get := func() []proxyservice.GRPCRow {
		p := c.page.Get()
		if p == nil {
			return nil
		}
		return p.rows
	}
	list := ui.List(get, rpcKey, func(r proxyservice.GRPCRow, row ui.ListRow) {
		// RowLabel supports type-ahead, but a rematch can change the type
		// while the same row stays mounted.
		row.Element().Label(func() string { return c.rowText(r) })
		if c.src.Client {
			row.Element().Description(func() string { return c.direction(r.Direction) })
		}
		ui.Row().Key("grpc-row-"+rpcKey(r)).Style(s.Width(s.Fill), s.Height(34), s.Padding(0, 9), s.Align(s.Center), s.Gap(7), rpcRowStyle(t, row)).OnClick(func() { c.open(r) }).Children(func() {
			ui.Dynamic(func() {
				send := r.Direction == grpcwire.Request
				icon, color := lucide.ArrowDown(), t.Get().Success
				if send {
					icon, color = lucide.ArrowUp(), t.Get().Primary
				}
				ui.Icon(icon).Style(s.Width(14), s.Height(14), s.TextColor(color))
			})
			if c.src.Client {
				ui.Text(func() string { return c.rowText(r) }).Style(s.SingleLine(true), s.Grow(1), s.MinWidth(0), s.FontFeatures("tnum"))
				return
			}
			ui.Text(fmt.Sprintf("#%d", r.Position)).Style(s.SingleLine(true), s.FontWeight(600), s.FontFeatures("tnum"))
			ui.Spacer()
			if r.Compressed {
				ui.Text(func() string { return c.encoding(r) }).Style(s.SingleLine(true), s.MinWidth(0), s.TextColor(func() s.Color { return t.Get().Muted }))
			}
			ui.Text(logic.FormatFileSize(int64(r.Length))).Style(s.SingleLine(true), s.NoShrink(true), s.FontFeatures("tnum"))
			ui.Icon(lucide.ChevronRight()).Style(s.Width(14), s.Height(14), s.TextColor(func() s.Color { return t.Get().Muted }))
		})
	}).RowHeight(34).Select(c.selected).OnActivate(c.open).RowLabel(c.rowText)
	list.TrackScroll(c.scroll).Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0), s.BorderWidth(1), s.BorderColor(func() s.Color { return t.Get().Border }))
	if c.follow {
		list.FollowEnd()
	}
	c.list = list
	ui.OnCleanup(func() {
		if c.list == list {
			// The user may have scrolled away without another stream update.
			c.follow = c.follow && c.scroll.Y() >= c.scroll.MaxY()
			c.list = nil
		}
	})
}
