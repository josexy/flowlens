package capture

import (
	"fmt"
	"hash/fnv"
	"slices"
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/logic"
	apptheme "github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	"github.com/josexy/flowlens/locales"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

type flowKey struct {
	key   string
	other bool
}

func flowID(node logic.DistributionNode) flowKey { return flowKey{node.Key, node.Other} }

func flowLabel(n logic.DistributionNode, host bool) string {
	switch {
	case n.Other:
		return locales.OverviewOther()
	case host && n.Key == "":
		return locales.OverviewUnknownHost()
	case !host && n.Key == logic.ProcessCategoryUnavailableKey:
		return locales.CategoryProcessUnidentified()
	}
	return n.Label
}

func flowShare(count, total int) string {
	return fmt.Sprintf("%d · %.1f%%", count, 100*float64(count)/float64(max(1, total)))
}

// An empty endpoint matches every link on that side. The missing-host
// category has its own key via the node's presence flag.
type flowTarget struct {
	left, right   flowKey
	process, host bool
}

func nodeTarget(node logic.DistributionNode, host bool) flowTarget {
	if host {
		return flowTarget{right: flowID(node), host: true}
	}
	return flowTarget{left: flowID(node), process: true}
}

func (t flowTarget) matches(p, h logic.DistributionNode) bool {
	return (!t.process || t.left == flowID(p)) && (!t.host || t.right == flowID(h))
}

func (t flowTarget) related(d *logic.TrafficDistribution, node logic.DistributionNode, host bool) bool {
	if t == (flowTarget{}) || d == nil {
		return false
	}
	if host && t.host {
		return flowID(node) == t.right
	}
	if !host && t.process {
		return flowID(node) == t.left
	}
	for i, p := range d.Processes {
		for j, h := range d.Hosts {
			if d.Links[i][j] > 0 && t.matches(p, h) && (host && h == node || !host && p == node) {
				return true
			}
		}
	}
	return false
}

var flowColors = []nui.Palette{nui.TealPalette(), nui.BluePalette(), nui.VioletPalette(), nui.OrangePalette(), nui.PinkPalette(), nui.SkyPalette(), nui.EmeraldPalette(), nui.IndigoPalette(), nui.AmberPalette(), nui.FuchsiaPalette(), nui.CyanPalette()}

func flowColor(t nui.Tokens, node logic.DistributionNode) s.Color {
	if node.Other || node.Key == "" {
		return t.Muted
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(node.Key))
	shade := 500
	if t.Dark {
		shade = 400
	}
	return flowColors[int(h.Sum32()%uint32(len(flowColors)))].Shade(shade)
}

type ribbon struct {
	i, j int
	path ui.Path
}

type flowDrawing struct {
	data        *logic.TrafficDistribution
	bounds      ui.Rect
	left, right []ui.Rect
	links       []ribbon
	pixel       float32
}

// The strips share one unit per request. Align their centers with the native
// label rows so even a very uneven distribution has room for every label.
func (g *flowDrawing) layout(d *logic.TrafficDistribution, r ui.Rect) {
	if g.data == d && g.bounds == r {
		return
	}
	g.data, g.bounds = d, r
	g.links = g.links[:0]
	unit := r.H
	for _, nodes := range [][]logic.DistributionNode{d.Processes, d.Hosts} {
		// Other is always last and can exceed every named group.
		slot := r.H / float32(len(nodes))
		for _, node := range nodes {
			unit = min(unit, slot*.72/float32(node.Count))
		}
	}
	strips := func(boxes []ui.Rect, nodes []logic.DistributionNode, x float32) []ui.Rect {
		boxes = slices.Grow(boxes[:0], len(nodes))[:len(nodes)]
		for i, n := range nodes {
			h := float32(n.Count) * unit
			boxes[i] = ui.Rect{X: x, Y: r.Y + (float32(i)+.5)*r.H/float32(len(nodes)) - h/2, W: 4, H: h}
		}
		return boxes
	}
	g.left = strips(g.left, d.Processes, r.X)
	g.right = strips(g.right, d.Hosts, r.X+r.W-4)
	x, z, mid := r.X+4, r.X+r.W-4, r.X+r.W/2
	var used [logic.MaxDistributionNodes]int
	for i, left := range g.left {
		sent := 0
		for j, right := range g.right {
			count := d.Links[i][j]
			if count == 0 {
				continue
			}
			a, b := left.Y+unit*float32(sent), right.Y+unit*float32(used[j])
			sent += count
			used[j] += count
			aa, bb := left.Y+unit*float32(sent), right.Y+unit*float32(used[j])
			// Keep the exact cumulative offsets. Give a subpixel ribbon a
			// single device pixel for both drawing and pointer inspection.
			if pad := (g.pixel - unit*float32(count)) / 2; pad > 0 {
				a, b, aa, bb = a-pad, b-pad, aa+pad, bb+pad
			}
			k := len(g.links)
			if k < cap(g.links) {
				g.links = g.links[:k+1]
			} else {
				g.links = append(g.links, ribbon{})
			}
			link := &g.links[k]
			link.i, link.j = i, j
			link.path.Reset().MoveTo(x, a).CubeTo(mid, a, mid, b, z, b).LineTo(z, bb).CubeTo(mid, bb, mid, aa, x, aa).Close()
		}
	}
}

func (g *flowDrawing) hit(x, y float32) flowTarget {
	x += g.bounds.X
	y += g.bounds.Y
	for i := len(g.links) - 1; i >= 0; i-- {
		r := &g.links[i]
		if r.path.Contains(x, y) {
			return flowTarget{flowID(g.data.Processes[r.i]), flowID(g.data.Hosts[r.j]), true, true}
		}
	}
	return flowTarget{}
}

func (g *flowDrawing) paint(p *ui.Painter, t nui.Tokens, target flowTarget) {
	for i := range g.links {
		r := &g.links[i]
		a, b := g.data.Processes[r.i], g.data.Hosts[r.j]
		alpha := float32(.34)
		if target != (flowTarget{}) {
			alpha = .1
			if target.matches(a, b) {
				alpha = .76
			}
		}
		p.FillPath(&r.path, flowColor(t, b).Alpha(alpha))
	}
	for i, r := range g.left {
		color := t.Muted
		if target.related(g.data, g.data.Processes[i], false) {
			color = t.Primary
		}
		p.Fill(r, color, 1)
	}
	for j, r := range g.right {
		p.Fill(r, flowColor(t, g.data.Hosts[j]), 1)
	}
}

type flowDiagram struct {
	view         *overviewView
	theme        nui.Theme
	hover, focus *ui.Signal[flowTarget]
	target       *ui.Memo[flowTarget]
}

func (v *overviewView) distribution(theme nui.Theme) {
	d := &flowDiagram{view: v, theme: theme, hover: ui.NewSignal(flowTarget{}), focus: ui.NewSignal(flowTarget{})}
	d.target = ui.NewMemo(func() flowTarget {
		if h := d.hover.Get(); h != (flowTarget{}) {
			return h
		}
		return d.focus.Get()
	})
	ui.Row().Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0), s.Gap(6)).Children(func() {
		d.labels(false)
		d.graph()
		d.labels(true)
	})
}

func (d *flowDiagram) data() *logic.TrafficDistribution {
	if result := d.view.result.Get(); result != nil {
		return result.distribution
	}
	return nil
}

func (d *flowDiagram) graph() {
	var g flowDrawing
	var pointer ui.Point
	var hovering bool
	box := ui.Box().Key("ribbons").Style(s.Grow(1), s.Basis(0), s.MinWidth(16), s.Height(s.Fill))
	ui.Watch(d.data, func(data, _ *logic.TrafficDistribution) {
		if hovering && data != nil && box.Valid() {
			bounds := box.Bounds()
			g.layout(data, bounds)
			d.hover.Set(g.hit(pointer.X-bounds.X, pointer.Y-bounds.Y))
		}
	})
	ui.Effect(func() {
		d.theme.Get()
		d.target.Get()
		d.view.result.Get()
		if box.Valid() {
			box.Repaint()
		}
	})
	box.Draw(func(p *ui.Painter, r ui.Rect) {
		data := d.view.result.Peek()
		if data == nil || data.distribution == nil || r.W <= 8 || r.H <= 0 {
			return
		}
		if pixel := 1 / p.Scale(); g.pixel != pixel {
			g.pixel, g.data = pixel, nil
		}
		g.layout(data.distribution, r)
		g.paint(p, d.theme.Peek(), d.target.Peek())
	})
	box.OnPointerMove(func(x, y float32) {
		r := box.Bounds()
		pointer, hovering = ui.Point{X: r.X + x, Y: r.Y + y}, true
		d.hover.Set(g.hit(x, y))
	}).OnHover(func(in bool) {
		if !in {
			hovering = false
			d.hover.Set(flowTarget{})
		}
	})
	tip := func() string {
		h := d.hover.Get()
		data := d.view.result.Get()
		if !h.process || !h.host || data == nil || data.distribution == nil {
			return ""
		}
		for i, a := range data.distribution.Processes {
			for j, b := range data.distribution.Hosts {
				if count := data.distribution.Links[i][j]; count > 0 && h.matches(a, b) {
					return flowLabel(a, false) + " → " + flowLabel(b, true) + " · " + flowShare(count, data.count)
				}
			}
		}
		return ""
	}
	nui.Tooltip(d.theme, box, tip, func() nui.TooltipOptions { return nui.TooltipOptions{Disabled: tip() == ""} })
}

func (d *flowDiagram) labels(host bool) {
	items := func() []logic.DistributionNode {
		data := d.data()
		if data == nil {
			return nil
		}
		if host {
			return data.Hosts
		}
		return data.Processes
	}
	ui.Column().Style(s.Width(s.Percent(30)), s.MaxWidth(230), s.Height(s.Fill), s.MinWidth(0)).Children(func() {
		ui.ForStore(items, flowID, func(item *ui.Store[logic.DistributionNode]) {
			row := ui.Box().Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0), s.Justify(s.Center))
			row.Children(func() { d.label(item, host) })
		})
	})
}

func (d *flowDiagram) label(item *ui.Store[logic.DistributionNode], host bool) {
	n := item.Peek()
	target := nodeTarget(n, host)
	name := func() string { return logic.TrafficCellPreview(flowLabel(item.Get(), host)) }
	filter := d.view.table.source.Filter()
	selected := func() bool {
		filter.Observe()
		if n.Other || n.Key == "" {
			return false
		}
		if host {
			return slices.Contains(filter.SelectedHosts, n.Key)
		}
		return slices.Contains(filter.SelectedProcessKeys, n.Key)
	}
	describe := func(label string) string {
		if data := d.view.result.Get(); data != nil {
			return label + " · " + flowShare(item.Get().Count, data.count)
		}
		return ""
	}
	row := ui.ButtonBase().FocusRing(true).Label(func() string { return describe(name()) }).Style(s.Width(s.Fill), s.Height(s.Fill), s.MaxHeight(30), s.MinWidth(0), s.Padding(0, 5), s.Gap(4), s.Align(s.Center), s.Justify(s.Start), s.Radius(5), s.BorderWidth(1),
		d.theme.Style(func(t nui.Tokens) s.Attr {
			accent := t.Primary
			if host {
				accent = flowColor(t, n)
			}
			if selected() || d.target.Get().related(d.data(), item.Get(), host) {
				return s.Of(s.BorderColor(accent.Alpha(.6)), s.Background(accent.Alpha(.11)))
			}
			return s.Of(s.BorderColor(s.Transparent))
		}))
	if n.Other || n.Key == "" {
		row.Role(ui.RoleGroup).Focusable()
	} else {
		row.Role(ui.RoleCheckBox).Checked(selected).OnClick(func() { d.view.toggleNode(item.Peek(), host) })
	}
	set := func(sig *ui.Signal[flowTarget], on bool) {
		if on {
			sig.Set(target)
		} else if sig.Peek() == target {
			sig.Set(flowTarget{})
		}
	}
	row.OnHover(func(on bool) { set(d.hover, on) }).OnFocus(func(on bool) { set(d.focus, on) })
	ui.OnCleanup(func() { set(d.hover, false); set(d.focus, false) })
	row.Children(func() {
		if host {
			ui.Icon(lucide.Globe()).Style(s.Width(13), s.Height(13), s.NoShrink(true), s.TextColor(func() s.Color { return flowColor(d.theme.Get(), n) }))
		} else {
			widgets.ProcessIcon(d.view.table.deps.Icons, func() string { return item.Get().IconKey }, 14, d.theme)
		}
		ui.Text(name).Style(s.MinWidth(0), s.Shrink(1), s.SingleLine(true), apptheme.FontSize(12), s.FontWeight(500), s.TextColor(func() s.Color { return d.theme.Get().Text }))
		ui.Text(func() string { return "· " + strconv.Itoa(item.Get().Count) }).Style(s.NoShrink(true), s.SingleLine(true), apptheme.FontSize(12), s.FontFeatures("tnum"), s.TextColor(func() s.Color { return d.theme.Get().Toned }))
	})
	nui.Tooltip(d.theme, row, func() string { return describe(flowLabel(item.Get(), host)) }, nui.TooltipOptions{})
}

func (v *overviewView) toggleNode(node logic.DistributionNode, host bool) {
	d := v.result.Peek()
	if d == nil || d.distribution == nil || node.Other || node.Key == "" || v.table.overviews[v.kind] != v {
		return
	}
	in := v.read()
	if !v.acceptsGesture(d.input, in) {
		return
	}
	f := v.table.source.Filter()
	// Between live refreshes a label can still be visible after attribution
	// or eviction removed its final match. Check the key before applying it.
	if in.version != d.input.version && !slices.ContainsFunc(f.Filtered(), func(row *logic.TrafficEntry) bool {
		if host {
			return logic.TrafficCategoryHost(row) == node.Key
		}
		return logic.TrafficProcessCategory(row).Key == node.Key
	}) {
		return
	}
	if host {
		f.ToggleHost(node.Key)
	} else {
		f.ToggleProcess(node.Key)
	}
}
