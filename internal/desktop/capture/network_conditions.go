package capture

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/logic"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	conditions "github.com/josexy/flowlens/internal/services/network_condition_service"
	"github.com/josexy/flowlens/locales"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

func (w *Workspace) conditionStatus(full bool) string {
	c := w.Data.Conditions
	c.Observe()
	p := w.Data.Proxy
	p.Observe()
	state := c.Applied
	text := logic.ConditionSummary(state, full)
	if full && state.Enabled && !p.Status.Running {
		text = locales.ToolbarStopped() + " · " + text
	} else if full && state.Enabled {
		text = locales.CommonEnabled() + " · " + text
	}
	if !full {
		return text
	}
	if c.Loading {
		text = locales.AppLoading()
	} else if c.Saving {
		text += " · " + locales.NetworkSaving()
	} else if c.Error != "" {
		text += " · " + c.Error
	}
	return locales.NetworkTitle() + " · " + text
}
func (w *Workspace) conditionBadge(t nui.Theme) {
	c := w.Data.Conditions
	if c == nil {
		return
	}
	ui.Show(func() bool { c.Observe(); return c.Applied.Enabled }, func() {
		badge := nui.Badge(t, func() string { return w.conditionStatus(false) }, func() nui.BadgeOptions {
			w.Data.Proxy.Observe()
			o := nui.BadgeOptions{Color: nui.Warning, Variant: nui.Soft, Size: nui.SM}
			if !w.Data.Proxy.Status.Running {
				o.Leading = lucide.Pause()
			}
			return o
		}).Style(s.NoShrink(true))
		nui.Tooltip(t, badge, func() string { return w.conditionStatus(true) }, nui.TooltipOptions{})
	})
}

func (w *Workspace) conditionGauge(t nui.Theme) {
	c := w.Data.Conditions
	if c == nil {
		return
	}
	open := func() {
		if w.Host.OpenConditions != nil {
			w.Host.OpenConditions()
		}
	}
	anchor := toolbarButton(t, func() toolButton {
		label := w.conditionStatus(true)
		return toolButton{key: "network-conditions", icon: lucide.Gauge(), label: label, tooltip: label, active: c.Applied.Enabled, quick: true, run: open}
	})
	widgets.ContextMenu(t, anchor, nil, func() []nui.MenuItem {
		c.Observe()
		a := c.Applied
		choice := "off"
		if a.Enabled {
			choice = a.Global.Preset
			if a.Mode == conditions.ByRules {
				choice = a.Mode
			}
		}
		var items []nui.MenuItem
		for _, key := range []string{"off", "3g", "slow4g", "4g", conditions.ByRules} {
			label, desc := logic.ConditionProfile(key), ""
			if key == "off" {
				label = locales.NetworkOff()
			}
			if key == conditions.ByRules {
				label = locales.NetworkRules()
				if a.ActiveRules() == 0 {
					desc = locales.NetworkNoRules()
				}
			}
			if !c.Ready() {
				desc = w.conditionStatus(true)
			}
			items = append(items, nui.MenuItem{ID: key, Label: label, Description: desc, Disabled: !c.Ready(), Checked: nui.Set(choice == key && a.Revision >= 0), OnCheckedChange: func(bool) {
				if c.Ready() {
					c.Quick(key, func(ok bool) {
						if !ok {
							w.Notifier.Error(locales.ToolbarOperationFailed(c.Error))
						}
					})
				}
			}})
		}
		return append(items, widgets.MenuSeparator("configure"), nui.MenuItem{ID: "open", Label: locales.ToolbarRulesOpen(), OnSelect: open})
	}, func() nui.MenuOptions {
		return nui.MenuOptions{Label: locales.NetworkTitle(), Width: nui.Set[float32](232)}
	})
}
