package inspect

import (
	"math"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/logic"
	"github.com/josexy/flowlens/internal/desktop/store"
	desktoptheme "github.com/josexy/flowlens/internal/desktop/theme"
	proxyservice "github.com/josexy/flowlens/internal/services/proxy_service"
	"github.com/josexy/flowlens/locales"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

type timelineRow struct {
	key, label string
	span       logic.TimelineSpan
	state      proxyservice.HTTPMessageState
}

func (r timelineRow) summary() bool { return r.key == "total" || r.key == "setup" }

func connectionTracks(entry *logic.TrafficEntry, reused bool) []timelineTrack {
	if entry.Metadata == nil || entry.Metadata.ConnectionTimings == nil {
		return nil
	}
	times := entry.Metadata.ConnectionTimings
	dns := logic.TimelineSpan{Start: times.DNSStartedAtMicros, End: times.DNSEndedAtMicros}
	tcp := logic.TimelineSpan{Start: times.ConnectStartedAtMicros, End: times.ConnectEndedAtMicros}
	tls := logic.TimelineSpan{Start: times.TLSStartedAtMicros, End: times.TLSEndedAtMicros}
	if dns.Start < 0 && tcp.Start < 0 && tls.Start < 0 {
		return nil
	}
	rows := []timelineRow{
		{"dns", locales.DetailTimelineDns(), dns, ""},
		{"tcp", locales.DetailTimelineTcp(), tcp, ""},
	}
	encrypted := entry.Type == "https" || entry.Type == "wss"
	if encrypted || tls.Start >= 0 || tls.End >= 0 {
		rows = append(rows, timelineRow{"tls", locales.DetailTimelineTls(), tls, ""})
	}
	if setup := logic.ConnectionSetupSpan(dns, tcp, tls, encrypted); setup.Known() {
		rows = append(rows, timelineRow{"setup", locales.DetailTimelineSetup(), setup, ""})
	}
	tracks := timelineTracks(logic.TimelineBounds(dns, tcp, tls), rows)
	for i := range tracks {
		tracks[i].reused = reused
	}
	return tracks
}

func (p *Panel) connectionTimeline(theme nui.Theme, read func() *logic.TrafficEntry) {
	reused := ui.NewMemo(func() bool {
		entry := read()
		if entry.Metadata == nil || entry.Metadata.ConnectionTimings == nil {
			return false
		}
		switch data := p.data.(type) {
		case LiveData:
			// An earlier request can acquire its timings in a later batch.
			data.Traffic.ObserveEntries()
			return data.Traffic.ConnectionReused(entry)
		case store.HistoryDetailData:
			return data.History.Traffic.ConnectionReused(entry)
		}
		return false
	})
	tracks := ui.NewMemoFunc(func() []timelineTrack { return connectionTracks(read(), reused.Get()) }, nil)
	ui.Show(func() bool { return len(tracks.Get()) > 0 }, func() {
		ui.Column().Key("upstream").Style(s.Width(s.Fill), s.Gap(2), s.Padding(2, 0, 5, 0), s.Margin(0, 0, 4, 0),
			s.BorderWidth(0, 0, 1, 0), s.BorderColor(func() s.Color { return theme.Get().Border })).Children(func() {
			header := ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Wrap(true), s.Gap(4),
				s.Padding(4, 9), desktoptheme.FontSize(13), s.TextColor(func() s.Color { return theme.Get().Muted }))
			header.Children(func() {
				ui.Text(locales.DetailTimelineConnection).Style(s.FontWeight(600))
				ui.Show(reused, func() {
					badge := nui.Badge(theme, locales.DetailTimelineReused, nui.BadgeOptions{Color: nui.Neutral, Variant: nui.Subtle, Size: nui.SM})
					nui.Tooltip(theme, badge.Focusable(), func() string { return reusedConnectionTip(tracks.Get()) }, timelineTipOptions())
				})
			})
			timelineRows(theme, tracks.Get)
		})
	})
}

func (p *Panel) exchangeTracks(entry *logic.TrafficEntry) []timelineTrack {
	request, response := metricsOf(entry.Request), metricsOf(entry.Response)
	t := logic.NewExchangeTimeline(
		logic.TimelineSpan{Start: request.StartedAtMicros, End: request.EndedAtMicros},
		logic.TimelineSpan{Start: response.StartedAtMicros, End: response.EndedAtMicros},
	)
	middleKey, middle := "wait", locales.DetailTimelineWait()
	if t.Overlap {
		middleKey, middle = "overlap", locales.DetailTimelineOverlap()
	}
	var waiting proxyservice.HTTPMessageState
	requestState, responseState := request.State, response.State
	// Registration precedes the upstream attempt. A retry can similarly
	// leave a pending response placeholder before the first byte.
	if requestState == proxyservice.HTTPMessageStatePending && t.Request.Start < 0 {
		requestState = ""
	}
	if t.Response.Start < 0 && entry.StatusCode == 0 && (responseState == "" || responseState == proxyservice.HTTPMessageStatePending) {
		responseState = ""
		if _, live := p.data.(LiveData); live && entry.Error == nil && requestState == proxyservice.HTTPMessageStateCompleted && t.Request.Known() {
			waiting = proxyservice.HTTPMessageStatePending
			t.Middle.Start = t.Request.End
		}
	}
	return timelineTracks(t.Axis, []timelineRow{
		{"request", locales.DetailRequestSize(), t.Request, requestState},
		{middleKey, middle, t.Middle, waiting},
		{"response", locales.DetailResponseSize(), t.Response, responseState},
		{"total", locales.DetailTimelineHttpTotal(), t.Total, ""},
	})
}

func timelineTipOptions() nui.TooltipOptions {
	return nui.TooltipOptions{MaxWidth: nui.Set(float32(380)), Decoration: nui.Decoration{Slots: nui.Slots{
		nui.Label: s.Of(s.SingleLine(false), s.LineHeight(1.5), s.FontFeatures("tnum")),
		nui.Panel: s.Padding(7, 11),
	}}}
}

func (r timelineRow) durationLine() string {
	return r.label + "   ·   " + logic.FormatExactDurationMicros(r.span.Start, r.span.End)
}

func (r timelineRow) timestamps() string {
	return locales.DetailTimelineStart() + "    " + logic.FormatUnixMicrosLocal(r.span.Start) +
		"\n" + locales.DetailTimelineEnd() + "    " + logic.FormatUnixMicrosLocal(r.span.End)
}

func reusedConnectionTip(rows []timelineTrack) string {
	lines := []string{locales.DetailTimelineOriginalSetup()}
	for _, row := range rows {
		lines = append(lines, row.durationLine())
		if row.summary() {
			lines = append(lines, row.timestamps())
		}
	}
	return strings.Join(lines, "\n")
}

func timelineTip(row timelineTrack, hovered timelineRow, gapVisible bool) string {
	lines := []string{hovered.durationLine(), hovered.timestamps()}
	if origin := row.axis.Start; origin >= 0 && hovered.span.Start > origin {
		lines = append(lines, locales.DetailTimelineOffset()+"    +"+logic.FormatExactDurationMicros(origin, hovered.span.Start))
	}
	if hovered.key != row.key {
		lines = append(lines, row.durationLine())
	} else if row.key == "setup" {
		// Some intervals are too short to occupy even one pixel.
		for _, part := range row.parts {
			if part.key == "gap" {
				lines = append(lines, part.durationLine())
			}
		}
		if gapVisible && !row.reused {
			lines = append(lines, locales.DetailTimelineSetupHint())
		}
	}
	return strings.Join(lines, "\n")
}

// Each row keeps its tooltip anchor while live measurements change.
type timelineTrack struct {
	timelineRow
	axis   logic.TimelineSpan
	parts  []timelineRow
	reused bool
}

func timelineTracks(axis logic.TimelineSpan, rows []timelineRow) []timelineTrack {
	tracks := make([]timelineTrack, len(rows))
	for i, row := range rows {
		parts := rows[i : i+1]
		if row.summary() {
			parts = summaryParts(rows[:i], row.key == "setup")
		}
		tracks[i] = timelineTrack{timelineRow: row, axis: axis, parts: parts}
	}
	return tracks
}

func summaryParts(phases []timelineRow, setup bool) []timelineRow {
	parts := make([]timelineRow, 0, len(phases)+2)
	var overlap timelineRow
	for _, phase := range phases {
		if !phase.span.Known() {
			continue
		}
		if phase.key == "overlap" {
			overlap = phase
			continue
		}
		if setup && len(parts) > 0 {
			prev := parts[len(parts)-1]
			if prev.span.End < phase.span.Start {
				parts = append(parts, timelineRow{key: "gap", label: prev.label + " → " + phase.label,
					span: logic.TimelineSpan{Start: prev.span.End, End: phase.span.Start}})
			}
		}
		parts = append(parts, phase)
	}
	if overlap.key != "" {
		parts = append(parts, overlap)
	}
	return parts
}

type timelineHit struct {
	left, right float32
}

const (
	timelineHeight      = 10
	timelineHoverHeight = 16
)

type timelineTarget struct {
	source, phase string
	index         int
}

func (target timelineTarget) partIn(track timelineTrack) int {
	for i, part := range track.parts {
		// There can be two gaps, and neither has its own phase row.
		if part.key == target.phase && (part.key != "gap" || i == target.index) {
			return i
		}
	}
	return -1
}

// Both ends of a linked highlight follow the same animation. Connection and
// exchange tracks have independent owners and scales.
type timelineHover struct {
	active *ui.Signal[timelineTarget]
	raised timelineTarget // retained while shrinking on pointer leave
	height *ui.Animated
}

func (h *timelineHover) set(next timelineTarget, motion nui.MotionTokens) {
	if h.active.Peek() == next {
		return
	}
	target := float32(timelineHeight)
	if next.phase != "" {
		h.raised = next
		target = timelineHoverHeight
	}
	h.active.Set(next)
	if motion.Disabled || motion.Reduce || motion.Transition <= 0 {
		h.height.Jump(target)
	} else {
		h.height.Animate(target, ui.Animation{Duration: motion.Transition})
	}
}

func timelineRows(theme nui.Theme, tracks func() []timelineTrack) {
	rows := ui.NewMemoFunc(tracks, nil)
	hover := &timelineHover{active: ui.NewSignal(timelineTarget{}), height: ui.NewAnimated(timelineHeight, ui.Smooth)}
	group := ui.Column().Style(s.Width(s.Fill), s.Gap(2))
	// Anchor segment tips outside the group so neither highlight is covered.
	segmentTip := ui.NewMemo(func() string {
		target := hover.active.Get()
		if target.source == "" {
			return ""
		}
		for _, track := range rows.Get() {
			if track.key != target.source {
				continue
			}
			if i := target.partIn(track); i >= 0 {
				return timelineTip(track, track.parts[i], false)
			}
			return timelineTip(track, track.timelineRow, false)
		}
		return ""
	})
	nui.Tooltip(theme, group, segmentTip.Get, timelineTipOptions())
	group.Children(func() {
		ui.ForStore(rows.Get, func(t timelineTrack) string { return t.key }, func(item *ui.Store[timelineTrack]) {
			timelineRowView(theme, item, hover)
		})
	})
}

type timelineBar struct {
	hits  []timelineHit
	hover *timelineHover
}

func timelineRowView(theme nui.Theme, item *ui.Store[timelineTrack], hover *timelineHover) {
	c := ui.Current()
	key := item.Peek().key
	line := overviewRow(theme, key).Style(s.Align(s.Center), desktoptheme.FontSize(14)).Focusable()
	line.Children(func() {
		label := ui.Text(func() string { return item.Get().label }).Style(s.Width(func() float32 { return desktoptheme.TextSize(c, 76) }),
			s.TextColor(func() s.Color { return theme.Get().Toned }))
		// Reserve the hover height so growing a segment cannot reflow the rows.
		bar := ui.Box().Style(s.Grow(1), s.Basis(0), s.MinWidth(24), s.Height(timelineHoverHeight)).AccessHidden(true)
		view := timelineBar{hover: hover}
		// Bar-local bounds come directly from the last paint, so the
		// pointer and the colors agree even on a one-pixel interval.
		bar.OnPointerMove(func(x, _ float32) {
			parts := item.Peek().parts
			for i, hit := range view.hits {
				if x >= hit.left && x < hit.right && i < len(parts) {
					hover.set(timelineTarget{source: key, phase: parts[i].key, index: i}, theme.Peek().Motion)
					return
				}
			}
			hover.set(timelineTarget{source: key}, theme.Peek().Motion)
		}).OnHover(func(in bool) {
			if in {
				// Pick the group anchor on entry, before the first move picks a part.
				hover.set(timelineTarget{source: key}, theme.Peek().Motion)
			} else if hover.active.Peek().source == key {
				hover.set(timelineTarget{}, theme.Peek().Motion)
			}
		})
		var gapVisible *ui.Signal[bool]
		if item.Peek().key == "setup" {
			gapVisible = ui.NewSignal(false)
		}
		ui.Effect(func() {
			theme.Get()
			item.Get()
			hover.active.Get()
			hover.height.Get()
			if bar.Valid() {
				bar.Repaint()
			}
		})
		bar.Draw(func(p *ui.Painter, r ui.Rect) {
			visible := view.draw(p, r, theme.Peek(), item.Peek())
			if gapVisible != nil && visible != gapVisible.Peek() {
				// Resizing can change whether a gap spans a pixel. Publish after paint.
				c.Post(func() {
					if bar.Valid() {
						gapVisible.Set(visible)
					}
				})
			}
		})
		value := ui.Row().Style(s.Width(func() float32 { return desktoptheme.TextSize(c, 82) }),
			s.Justify(s.End), s.Align(s.Center), s.Wrap(true), s.Gap(4))
		if item.Peek().summary() {
			label.Style(s.FontWeight(600))
			value.Style(s.FontWeight(600))
		}
		tip := ui.NewMemo(func() string {
			if hover.active.Get().source == key {
				return ""
			}
			track := item.Get()
			return timelineTip(track, track.timelineRow, gapVisible != nil && gapVisible.Get())
		})
		nui.Tooltip(theme, line, tip.Get, timelineTipOptions())
		value.Children(func() {
			ui.Text(func() string {
				span := item.Get().span
				return logic.FormatDurationMicros(span.Start, span.End)
			}).Style(s.FontFeatures("tnum"), s.TextColor(func() s.Color { return theme.Get().Text })).Selectable()
			ui.DynamicOn(func() proxyservice.HTTPMessageState { return item.Get().state }, func(state proxyservice.HTTPMessageState) {
				stateBadge(theme, state)
			})
		})
	})
}

func (b *timelineBar) draw(p *ui.Painter, r ui.Rect, colors nui.Tokens, track timelineTrack) bool {
	row, axis := track.timelineRow, track.axis
	total := row.summary()
	b.hits = b.hits[:0]
	r.Y += (r.H - timelineHeight) / 2
	r.H = timelineHeight
	p.Fill(r, colors.Elevated, 3)
	if r.W <= 0 || axis.End <= axis.Start || !row.span.Known() {
		return false
	}
	// Snap shared time boundaries, never the widths of individual phases.
	scale := p.Scale()
	left, right := math.Round(float64(r.X*scale)), math.Round(float64((r.X+r.W)*scale))
	pixel := func(stamp int64) float64 {
		fraction := float64(stamp-axis.Start) / float64(axis.End-axis.Start)
		return left + math.Round(fraction*(right-left))
	}
	// On the summary the striped interval owns its entire width. Keep the
	// original request and response times for the individual tooltips.
	var overlap logic.TimelineSpan
	if n := len(track.parts); total && n > 0 && track.parts[n-1].key == "overlap" {
		overlap = track.parts[n-1].span
	}
	paint := func(rect ui.Rect, key string) {
		if track.reused {
			// Keep phases distinguishable on the combined bar while showing
			// that setup belongs to the original connection.
			color := colors.BorderAccented
			switch key {
			case "dns":
				color = colors.Dimmed
			case "tcp":
				color = colors.Muted
			case "tls":
				color = colors.Toned
			}
			p.Fill(rect, color, 0)
			return
		}
		shade := 500
		if colors.Dark {
			shade = 400
		}
		var color s.Color
		switch key {
		case "dns":
			color = nui.VioletPalette().Shade(shade)
		case "tcp":
			color = nui.CyanPalette().Shade(shade)
		case "tls":
			color = nui.PinkPalette().Shade(shade)
		case "gap":
			color = colors.Dimmed
		case "request":
			color = colors.Info
		case "wait":
			color = colors.Warning
		case "response":
			color = colors.Success
		case "overlap":
			p.Fill(rect, colors.Success, 0)
			rect.H /= 2
			color = colors.Info
		}
		p.Fill(rect, color, 0)
	}
	raisedIndex := b.hover.raised.partIn(track)
	var raised ui.Rect
	gapVisible := false
	p.Clip(r, 3, func() {
		for i, part := range track.parts {
			span := part.span
			span.Start = max(span.Start, row.span.Start)
			span.End = min(span.End, row.span.End)
			if overlap.End > overlap.Start {
				switch part.key {
				case "request":
					span.End = overlap.Start
				case "response":
					span.Start = overlap.End
				}
			}
			if span.End <= span.Start {
				b.hits = append(b.hits, timelineHit{})
				continue
			}
			start, end := pixel(span.Start), pixel(span.End)
			// A subpixel marker on an individual row never moves a neighbor
			// in the summary.
			if !total && start == end {
				start = min(start, right-1)
				end = start + 1
			}
			b.hits = append(b.hits, timelineHit{float32(start)/scale - r.X, float32(end)/scale - r.X})
			rect := ui.Rect{X: float32(start) / scale, Y: r.Y, W: float32(end-start) / scale, H: r.H}
			if part.key == "gap" && rect.W > 0 {
				gapVisible = true
			}
			if i == raisedIndex {
				raised = rect
			}
			paint(rect, part.key)
		}
	})
	if h := b.hover.height.Peek(); h > r.H && raised.H > 0 {
		raised.Y -= (h - r.H) / 2
		raised.H = h
		if raised.W == 0 {
			// A subpixel phase has a marker only on its own row. Point out
			// its boundary above and below the summary without replacing a pixel.
			raised.X = min(raised.X, float32(right-1)/scale)
			raised.W = 1 / scale
			raised.H = (h - r.H) / 2
			paint(raised, track.parts[raisedIndex].key)
			raised.Y = r.Y + r.H
			paint(raised, track.parts[raisedIndex].key)
			return gapVisible
		}
		p.Clip(raised, min(3, raised.W/2), func() {
			paint(raised, track.parts[raisedIndex].key)
		})
	}
	return gapVisible
}
