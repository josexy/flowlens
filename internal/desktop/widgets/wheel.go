package widgets

import "github.com/egoist/mygo/ui"

// HorizontalWheel makes a horizontal scroll strip, such as a row of tabs,
// scroll sideways with a vertical wheel. It takes the wheel axis that moved
// more, as FlowLens 1.0.5 did. Ctrl+wheel, a strip that does not overflow,
// and a strip already at its end in that direction leave the event to the
// content around the strip. state must track the strip's scrolling
// (TrackScroll); HorizontalWheel installs it. onScroll, when given, runs
// after the wheel scrolls the strip.
func HorizontalWheel(strip ui.Element, state *ui.ScrollState, onScroll ...func()) ui.Element {
	c := ui.Current()
	return strip.TrackScroll(state).OnScroll(func(ev ui.ScrollEvent) bool {
		if (ev.Mods|c.Modifiers())&ui.Ctrl != 0 {
			return false
		}
		if !ScrollStripBy(state, dominantAxis(ev.DX, ev.DY)) {
			return false
		}
		for _, fn := range onScroll {
			fn()
		}
		return true
	})
}

// ScrollStripBy scrolls a horizontal strip by delta and reports whether it
// moved.
func ScrollStripBy(state *ui.ScrollState, delta float32) bool {
	x := state.X()
	next := min(max(x+delta, 0), state.MaxX())
	if next == x {
		return false
	}
	state.ScrollTo(next, state.Y())
	return true
}

func dominantAxis(dx, dy float32) float32 {
	if abs32(dy) > abs32(dx) {
		return dy
	}
	return dx
}

func abs32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

// WheelScroll adds horizontal wheel handling to a mounted strip.
func WheelScroll(strip ui.Element) ui.Element {
	return HorizontalWheel(strip, ui.NewScrollState())
}
