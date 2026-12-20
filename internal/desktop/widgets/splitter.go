package widgets

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

// SplitOptions describes a percentage split. Hiding a pane unmounts only
// that pane's content and preserves the divider position for reopening.
type SplitOptions struct {
	Min, Max              float32
	Label                 func() string
	Limits                func() (float32, float32)
	Vertical              func() bool
	HideFirst, HideSecond func() bool
	OnChange              func(float32)
}

// PercentSplitter lets layout divide the available space on the first paint.
// Nuxt's default leading width is computed from Size(), which is zero until
// after that paint and one frame behind during resizes. Keep its divider,
// keyboard controls and constraints, but give the panes flex shares.
func PercentSplitter(theme nui.Theme, share *ui.Signal[float32], o SplitOptions, first, second func()) ui.Element {
	pane := func(hidden func() bool, build func()) func() {
		if hidden == nil {
			return build
		}
		return func() { ui.Show(func() bool { return !hidden() }, build) }
	}
	return nui.Splitter(theme, share, func() nui.SplitterOptions {
		vertical := o.Vertical != nil && o.Vertical()
		hideFirst := o.HideFirst != nil && o.HideFirst()
		hideSecond := o.HideSecond != nil && o.HideSecond()
		closed := hideFirst || hideSecond
		size := func(weight float32, hidden bool) s.Attr {
			if hidden {
				// Offset the one-DIP divider track, which stays in the layout.
				margin := s.MarginEnd(-1)
				if vertical {
					margin = s.MarginBottom(-1)
				}
				return s.Of(s.Basis(0), s.Grow(0), margin)
			}
			minimum := 40 * theme.Get().Density
			if vertical {
				return s.Of(s.Basis(0), s.Grow(weight), s.MinHeight(minimum))
			}
			return s.Of(s.Basis(0), s.Grow(weight), s.MinWidth(minimum))
		}
		label := ""
		if o.Label != nil {
			label = o.Label()
		}
		low, high := o.Min, o.Max
		percent := share.Get()
		if o.Limits != nil {
			low, high = o.Limits()
			percent = max(low, min(high, percent))
		}
		return nui.SplitterOptions{
			Label:   label,
			Percent: true, Vertical: vertical, Disabled: closed,
			Min: nui.Set(low), Max: nui.Set(high), OnChange: o.OnChange,
			Decoration: nui.Decoration{Slots: nui.Slots{
				nui.Leading: size(percent, hideFirst), nui.Trailing: size(100-percent, hideSecond),
				nui.SeparatorSlot: s.Invisible(closed), nui.Indicator: s.Invisible(closed),
			}},
		}
	}, pane(o.HideFirst, first), pane(o.HideSecond, second))
}
