package capture

import (
	"context"
	"regexp"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"

	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/logic"
	"github.com/josexy/flowlens/internal/desktop/runtime"
	"github.com/josexy/flowlens/internal/desktop/shortcuts"
	"github.com/josexy/flowlens/internal/desktop/store"
	apptheme "github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	"github.com/josexy/flowlens/internal/pkg/ruleset"
	proxyservice "github.com/josexy/flowlens/internal/services/proxy_service"
	settingservice "github.com/josexy/flowlens/internal/services/setting_service"
	"github.com/josexy/flowlens/locales"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

const (
	minProxyPort = 1
	maxProxyPort = 65535
	minDNSTTL    = 1
	maxDNSTTL    = 3600
	localIPsJob  = "capture/local-ips"
)

var addressSchemePattern = regexp.MustCompile(`(?i)^[a-z][a-z\d+\-.]*://`)

type toolbarState struct {
	proxyMenu                                                 *ui.Signal[bool]
	proxyAction                                               func()
	focusProxyAction                                          bool
	hostOptions                                               *ui.Signal[[]settingservice.LocalIPAddress]
	portOpen                                                  *ui.Signal[bool]
	portValue                                                 *ui.Signal[nui.Optional[float64]]
	dnsOpen, dnsLoading, dnsApplying, dnsClearing, dnsEnabled *ui.Signal[bool]
	dnsTTL                                                    *ui.Signal[nui.Optional[float64]]
	dnsError                                                  *ui.Signal[string]
	applying                                                  *ui.Signal[bool]
	hosts                                                     hostFilterDialog
}

func newToolbar() toolbarState {
	return toolbarState{proxyMenu: ui.NewSignal(false), hostOptions: ui.NewSignalFunc([]settingservice.LocalIPAddress(nil), nil),
		portOpen: ui.NewSignal(false), portValue: ui.NewSignal(nui.Optional[float64]{}), dnsOpen: ui.NewSignal(false),
		dnsLoading: ui.NewSignal(false), dnsApplying: ui.NewSignal(false), dnsClearing: ui.NewSignal(false), dnsEnabled: ui.NewSignal(false),
		dnsTTL: ui.NewSignal(nui.Optional[float64]{}), dnsError: ui.NewSignal(""), applying: ui.NewSignal(false)}
}

func (w *Workspace) proxyConfig() *settingservice.ProxyConfig {
	w.Data.Settings.Observe()
	if w.Data.Settings.Current == nil {
		return nil
	}
	return w.Data.Settings.Current.ProxyConfig
}

func proxyScheme(mode settingservice.ProxyMode) string {
	if mode == settingservice.ProxyModeSOCKS5 {
		return "socks5"
	}
	return "http"
}

// ProxyDisplayAddress returns the listening address with a scheme.
func ProxyDisplayAddress(address string, mode settingservice.ProxyMode) string {
	address = strings.TrimSpace(address)
	if address == "" || addressSchemePattern.MatchString(address) {
		return address
	}
	return proxyScheme(mode) + "://" + address
}

func validPort(value nui.Optional[float64]) bool {
	return value.Set && value.Value == float64(int(value.Value)) && value.Value >= minProxyPort && value.Value <= maxProxyPort
}

func validTTL(value nui.Optional[float64]) bool {
	return value.Set && value.Value == float64(int(value.Value)) && value.Value >= minDNSTTL && value.Value <= maxDNSTTL
}

func (w *Workspace) toggleProxy() {
	proxy := w.Data.Proxy
	wasRunning := proxy.Status.Running
	proxy.Toggle(func(_ bool, err error) {
		switch {
		case err != nil:
			w.Notifier.Error(locales.ToolbarOperationFailed(err.Error()))
		case wasRunning:
			w.Notifier.Success(locales.ToolbarStopped())
		default:
			w.Notifier.Success(locales.ToolbarStarted())
		}
	})
}

func (w *Workspace) toggleRecording() {
	proxy := w.Data.Proxy
	proxy.SetRecordingPaused(!proxy.Status.RecordingPaused, func(_ proxyservice.ProxyStatus, err error) {
		if err != nil {
			w.Notifier.Error(locales.ToolbarOperationFailed(err.Error()))
		}
	})
}

func (w *Workspace) toggleSystemProxy() {
	proxy := w.Data.Proxy
	proxy.SetSystemProxyEnabled(!proxy.SystemProxy.Active, func(status proxyservice.SystemProxyStatus, err error) {
		switch {
		case err != nil:
			w.Notifier.Error(locales.ToolbarSystemProxyFailed(err.Error()))
		case status.Active:
			w.Notifier.Success(locales.ToolbarSystemProxyEnabled(status.Address))
		default:
			w.Notifier.Success(locales.ToolbarSystemProxyRestored())
		}
	})
}

func (w *Workspace) canClearTraffic() bool {
	w.Data.Traffic.ObserveEntries()
	return w.captureTabActive() && len(w.Data.Traffic.Entries) > 0
}

func (w *Workspace) clearTraffic() {
	w.Data.Traffic.ClearAll(func(err error) {
		if err != nil {
			w.Notifier.Error(locales.ToolbarClearFailed(err.Error()))
			return
		}
		w.Notifier.Success(locales.ToolbarCleared())
	})
}

// updateProxy saves a proxy change and restarts a running proxy if it needs
// that for the change to take effect.
func (w *Workspace) updateProxy(mutate func(*settingservice.ProxyConfig), done func(error)) {
	finish := func(err error) {
		w.toolbar.applying.Set(false)
		if err != nil {
			w.Notifier.Error(locales.ToolbarQuickSettingsFailed(err.Error()))
		}
		if done != nil {
			done(err)
		}
	}
	wasRunning := w.Data.Proxy.Status.Running
	started := w.Data.Settings.UpdateProxyConfig(mutate, func(result *proxyservice.ProxyConfigApplyResult, err error) {
		if err != nil {
			finish(err)
			return
		}
		if wasRunning && result != nil && result.RestartRequired {
			w.Data.Proxy.Restart(finish)
			return
		}
		finish(nil)
	})
	if started {
		w.toolbar.applying.Set(true)
	}
}

// Kbds returns the keys of a command for tooltips.
func (w *Workspace) Kbds(commandID string) []string { return w.kbds(commandID) }

func (w *Workspace) kbds(commandID string) []string {
	command, ok := shortcuts.CommandByID(commandID)
	if !ok {
		return nil
	}
	config := w.Data.Settings.Shortcuts()
	resolved := shortcuts.ResolveCommand(command, config)
	if resolved.Binding == nil {
		return nil
	}
	return shortcuts.KbdKeys(resolved.Binding, shortcuts.IsMacOS())
}

type toolButton struct {
	key      string
	icon     *ui.SVG
	tooltip  string
	label    string
	active   bool
	disabled bool
	kbds     []string
	run      func()
	// quick gives proxy toolbar settings compact square padding.
	quick bool
	// color is the button's color when it is not active, Neutral by default.
	color nui.Color
}

func toolbarButton(theme nui.Theme, read func() toolButton) ui.Element {
	model := ui.NewMemoFunc(read, nil)
	button := nui.Button(theme, "", func() nui.ButtonOptions {
		b := model.Get()
		color := b.color
		if color == nui.ColorDefault {
			color = nui.Neutral
		}
		if b.active {
			color = nui.Primary
		}
		label := b.label
		if label == "" {
			label = b.tooltip
		}
		options := nui.ButtonOptions{Variant: nui.Ghost, Color: color, Size: nui.SM, Square: true, Leading: b.icon, AccessibleLabel: label, Disabled: b.disabled}
		if b.quick {
			options.Slots = nui.Slots{nui.Root: s.Padding(4)}
		}
		return options
	}).Key(model.Peek().key)
	if model.Peek().run != nil {
		button.OnClick(func() {
			b := model.Peek()
			if b.run != nil && !b.disabled {
				b.run()
			}
		})
	}
	nui.Tooltip(theme, button, func() string { return model.Get().tooltip }, func() nui.TooltipOptions { return nui.TooltipOptions{Kbds: model.Get().kbds} })
	return button
}

func (w *Workspace) buildToolbar(theme nui.Theme) {
	size := ui.Current().Size()
	ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.MinHeight(36), s.Align(s.Center), s.Gap(8), s.Padding(4, 8),
		s.Background(func() s.Color { return theme.Get().MutedBackground }), s.BorderWidth(0, 0, 1, 0), s.BorderColor(func() s.Color { return theme.Get().Border })).Children(func() {
		ui.Row().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.MinHeight(28), s.Align(s.Center), s.Gap(8), s.Padding(3, 8),
			s.Background(func() s.Color { return theme.Get().Background }), s.Radius(4), s.BorderWidth(1), s.BorderColor(func() s.Color { return theme.Get().Border }), s.Shadow(s.BoxShadow{Y: 1, Blur: 2, Color: s.RGBA(0, 0, 0, 0.05)})).Children(func() {
			w.statusText(theme)
			ui.Row().Style(s.Align(s.Center), s.Dynamic(func() s.Attr {
				if size.Get().Width < 1080 {
					return s.Gap(0)
				}
				return s.Gap(4)
			}), s.NoShrink(true)).Children(func() {
				ui.Show(func() bool { return w.proxyConfig() != nil }, func() { w.quickSettings(theme) })
			})
		})
		w.startStopButtons(theme)
	})
	w.toolbar.hosts.build(theme, w)
}

func (w *Workspace) statusText(theme nui.Theme) {
	proxy := w.Data.Proxy
	address := func() string {
		proxy.Observe()
		mode := settingservice.ProxyModeHTTP
		if config := w.proxyConfig(); config != nil {
			mode = config.Mode
		}
		return ProxyDisplayAddress(proxy.Status.Address, mode)
	}
	ui.Row().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Align(s.Center), s.Gap(8), s.Overflow(s.Clip)).Children(func() {
		ui.Box().Style(s.Width(7), s.Height(7), s.Radius(4), s.NoShrink(true), s.Background(func() s.Color {
			proxy.Observe()
			if proxy.Status.Running {
				return theme.Get().Success
			}
			return theme.Get().Error
		}))
		ui.Text(func() string {
			proxy.Observe()
			if proxy.Status.Running {
				return locales.ToolbarProxyRunning(address())
			}
			return locales.ToolbarProxyNotRunning()
		}).Style(s.SingleLine(true), s.Shrink(1), apptheme.FontSize(14), s.TextColor(func() s.Color { return theme.Get().Toned }))
		w.conditionBadge(theme)
		ui.Show(func() bool { proxy.Observe(); return proxy.Status.Running && address() != "" }, func() {
			nui.Button(theme, "", func() nui.ButtonOptions {
				return nui.ButtonOptions{Variant: nui.Ghost, Color: nui.Neutral, Size: nui.XS, Square: true, Leading: lucide.Copy(), AccessibleLabel: locales.ToolbarCopyAddress()}
			}).OnClick(func() {
				ui.Current().WriteClipboard(address())
				w.Notifier.Success(locales.ToolbarCopied())
			})
		})
	})
}

func recordingLabel(c *ui.Context, theme nui.Tokens, text string) float32 {
	return c.ShapeText(text, s.Of(s.Font(theme.Font), s.FontSize(apptheme.TextSize(c, 14)), s.FontWeight(500)), 0).Width
}

func (w *Workspace) startStopButtons(theme nui.Theme) {
	c := ui.Current()
	proxy := w.Data.Proxy
	running := func() bool { proxy.Observe(); return proxy.Status.Running }
	busy := func() bool { proxy.Observe(); return proxy.Toggling || w.toolbar.applying.Get() }
	type action struct {
		label   string
		color   nui.Color
		variant nui.Variant
		icon    *ui.SVG
	}
	current := ui.NewMemo(func() action {
		if !running() {
			return action{locales.ToolbarStart(), nui.Primary, nui.Solid, lucide.Power()}
		}
		if proxy.Status.RecordingPaused {
			return action{locales.ToolbarResumeRecording(), nui.Primary, nui.Solid, lucide.Play()}
		}
		return action{locales.ToolbarPauseRecording(), nui.Neutral, nui.Outline, lucide.Pause()}
	})
	arrowWidth := func() float32 { return apptheme.TextSize(c, 32) }
	width := ui.NewMemo(func() float32 {
		tk := theme.Get()
		var widest float32
		for i, text := range []string{locales.ToolbarStart(), locales.ToolbarPauseRecording(), locales.ToolbarResumeRecording()} {
			line := recordingLabel(c, tk, text)
			if i > 0 {
				line += arrowWidth() - 1
			}
			widest = max(widest, line)
		}
		density := tk.Density
		if density <= 0 {
			density = 1
		}
		return widest + apptheme.TextSize(c, 20) + 26*density + 2
	})
	main := nui.FieldGroupItem{ID: "primary", Build: func(palette nui.Theme) ui.Element {
		button := nui.Button(palette, func() string { return current.Get().label }, func() nui.ButtonOptions {
			v := current.Get()
			proxy.Observe()
			return nui.ButtonOptions{Color: v.color, Variant: v.variant, Size: nui.MD, Leading: v.icon, Loading: proxy.Toggling, Disabled: busy()}
		}).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Justify(s.Center))
		w.toolbar.proxyAction = func() { button.Focus() }
		ui.OnCleanup(func() { w.toolbar.proxyAction = nil })
		ui.Watch(busy, func(blocked, _ bool) {
			button.DimDisabled(proxy.Toggling)
			if !blocked && w.toolbar.focusProxyAction {
				w.toolbar.focusProxyAction = false
				cancel := c.After(0, func() {
					if button.Valid() {
						button.Focus()
					}
				})
				ui.OnCleanup(cancel)
			}
		})
		button.OnClick(func() {
			w.toolbar.focusProxyAction = button.FocusWithin()
			if proxy.Status.Running {
				w.toggleRecording()
			} else {
				w.toggleProxy()
			}
		})
		return button
	}}
	arrow := nui.FieldGroupItem{ID: "menu", Build: func(palette nui.Theme) ui.Element {
		button := nui.Button(palette, "", func() nui.ButtonOptions {
			v := current.Get()
			return nui.ButtonOptions{Color: v.color, Variant: v.variant, Leading: lucide.ChevronDown(), Square: true, AccessibleLabel: locales.ToolbarProxyActions(), Disabled: busy()}
		}).Style(s.Width(arrowWidth), s.NoShrink(true), s.Dynamic(func() s.Attr {
			if current.Get().variant == nui.Solid {
				return s.Of(s.BorderWidth(0, 0, 0, 1), s.BorderColor(theme.Get().Background.Alpha(0.3)))
			}
			return s.Attr{}
		}))
		ui.Watch(func() bool { proxy.Observe(); return proxy.Toggling }, func(on, _ bool) { button.DimDisabled(on) })
		widgets.DropdownMenu(theme, button, w.toolbar.proxyMenu, func() []nui.MenuItem {
			return []nui.MenuItem{{ID: "stop-proxy", Label: locales.ToolbarStop(), Icon: lucide.Power(), Color: nui.Error, Disabled: busy(), Close: nui.Set(false),
				OnSelect: func() { w.toolbar.proxyMenu.Set(false); w.toolbar.focusProxyAction = true; w.toggleProxy() }}}
		}, func() nui.MenuOptions {
			return nui.MenuOptions{Label: locales.ToolbarProxyActions(), Disabled: busy(), Width: nui.Set(width.Get()), Placement: nui.Set(nui.BottomEnd)}
		})
		return button
	}}
	ui.Row().Style(s.Align(s.Center), s.Gap(8), s.NoShrink(true)).Children(func() {
		nui.FieldGroup(theme, nui.FieldGroupOptions{}, func() []nui.FieldGroupItem {
			if running() {
				return []nui.FieldGroupItem{main, arrow}
			}
			return []nui.FieldGroupItem{main}
		}).Style(s.Width(width.Get), s.NoShrink(true))
		toolbarButton(theme, func() toolButton {
			return toolButton{key: "clear", icon: lucide.Trash(), tooltip: locales.ToolbarClear(), color: nui.Error, disabled: !w.canClearTraffic(), kbds: w.kbds(shortcuts.CaptureClearTraffic), run: w.clearTraffic}
		})
	})
}

// captureTabActive reports whether the live capture tab is on show.
func (w *Workspace) captureTabActive() bool {
	return w.Data.Workspace == nil || w.Data.Workspace.ActiveTab().Type == logic.TabTypeCapture
}

func (w *Workspace) quickSettings(theme nui.Theme) {
	w.modeMenu(theme)
	w.hostMenu(theme)
	w.portPopover(theme)
	ui.Show(func() bool { w.Data.Proxy.Observe(); return w.Data.Proxy.SystemProxy.Supported }, func() {
		toolbarButton(theme, func() toolButton {
			w.Data.Proxy.Observe()
			status := w.Data.Proxy.SystemProxy
			tooltip := locales.ToolbarSystemProxyOff()
			switch {
			case status.Active:
				tooltip = locales.ToolbarSystemProxyOn(status.Address)
			case !status.ModeSupported:
				tooltip = locales.ToolbarSystemProxyModeUnsupported(strings.ToUpper(string(w.proxyConfig().Mode)))
			}
			return toolButton{key: "system-proxy", icon: lucide.MonitorUp(), tooltip: tooltip, active: status.Active, quick: true,
				disabled: !status.ModeSupported && !status.Active, kbds: w.kbds(shortcuts.CaptureToggleSystemProxy), run: w.toggleSystemProxy}
		})
	})
	toggle := func(key string, field func(*settingservice.ProxyConfig) *bool, icons [2]func() *ui.SVG, label, on, off func() string) {
		toolbarButton(theme, func() toolButton {
			value := *field(w.proxyConfig())
			tooltip := off()
			if value {
				tooltip = on()
			}
			return toolButton{key: key, icon: pick(value, icons[0], icons[1]), tooltip: tooltip, label: label(), active: value, quick: true, run: func() {
				if w.toolbar.applying.Peek() {
					return
				}
				w.updateProxy(func(config *settingservice.ProxyConfig) { *field(config) = !value }, nil)
			}}
		})
	}
	toggle("disable-proxy", func(c *settingservice.ProxyConfig) *bool { return &c.DisableProxy }, [2]func() *ui.SVG{lucide.Unplug, lucide.Plug}, locales.ToolbarDisableProxy, locales.ToolbarDisableProxyOn, locales.ToolbarDisableProxyOff)
	toggle("disable-http2", func(c *settingservice.ProxyConfig) *bool { return &c.DisableHTTP2 }, [2]func() *ui.SVG{lucide.Heading2, lucide.Heading2}, locales.ToolbarDisableHttp2, locales.ToolbarDisableHttp2On, locales.ToolbarDisableHttp2Off)
	toggle("anti-cache", func(c *settingservice.ProxyConfig) *bool { return &c.AntiCache }, [2]func() *ui.SVG{lucide.DatabaseZap, lucide.Database}, locales.ToolbarAntiCache, locales.ToolbarAntiCacheOn, locales.ToolbarAntiCacheOff)
	w.dnsPopover(theme)
	toggle("anti-comp", func(c *settingservice.ProxyConfig) *bool { return &c.AntiComp }, [2]func() *ui.SVG{lucide.File, lucide.FileArchive}, locales.ToolbarAntiComp, locales.ToolbarAntiCompOn, locales.ToolbarAntiCompOff)
	toggle("skip-tls", func(c *settingservice.ProxyConfig) *bool { return &c.SkipVerifyTLS }, [2]func() *ui.SVG{lucide.ShieldOff, lucide.ShieldCheck}, locales.ToolbarSkipVerifyTls, locales.ToolbarSkipVerifyTlsOn, locales.ToolbarSkipVerifyTlsOff)
	toolbarButton(theme, func() toolButton {
		config := w.proxyConfig()
		count := len(config.IncludeHosts) + len(config.ExcludeHosts)
		return toolButton{key: "host-filter", icon: lucide.ListFilter(), tooltip: locales.ToolbarHostFilterTooltip(strconv.Itoa(count)), active: count > 0, quick: true, run: func() { w.toolbar.hosts.show(config) }}
	})
	if w.Data.Rewrite != nil {
		ruleToolbarButton(theme, w, w.Data.Rewrite, ruleToolbarControl{key: "rewrite-rules", icon: lucide.Repeat2(), label: locales.MenuRewriteRules, empty: locales.RewriteRulesNoRules, section: store.WorkspaceRewriteRules})
	}
	if w.Data.Breakpoint != nil {
		ruleToolbarButton(theme, w, w.Data.Breakpoint.RuleStore, ruleToolbarControl{key: "breakpoints", icon: lucide.CirclePause(), label: locales.MenuBreakpoints, empty: locales.BreakpointRulesNoRules, section: store.WorkspaceBreakpoints,
			waiting: func() int {
				if w.Data.BreakpointQueue != nil {
					return len(w.Data.BreakpointQueue.Items)
				}
				return 0
			},
			disable: w.Data.Breakpoint.DisableAndExecuteAll})
	}
	w.conditionGauge(theme)
}

type ruleToolbarControl struct {
	key          string
	label, empty func() string
	icon         *ui.SVG
	section      store.WorkspaceSection
	waiting      func() int
	disable      func(func(bool))
}

func ruleToolbarButton[R any, P ruleset.Ptr[R]](theme nui.Theme, w *Workspace, rules *store.RuleStore[R, P], control ruleToolbarControl) {
	done := func(ok bool) {
		if !ok {
			w.Notifier.Error(locales.ToolbarOperationFailed(rules.Error))
		}
	}
	setEnabled := func(value bool) {
		if !rules.Ready() || rules.Busy() {
			return
		}
		if !value && control.waiting != nil && control.waiting() > 0 {
			control.disable(done)
			return
		}
		rules.SetEnabled(value, done)
	}
	state := func() (bool, func(ruleset.Meta) bool) {
		rules.Observe()
		enabled := rules.State.Enabled
		pendingKind, pendingID, pendingEnabled := "", "", false
		if pending := rules.Pending; pending != nil {
			pendingKind, pendingID, pendingEnabled = pending.Kind, pending.ID, pending.Enabled
			if pending.Kind == store.RuleMutationEnabled {
				enabled = pending.Enabled
			}
		}
		ruleEnabled := func(meta ruleset.Meta) bool {
			if pendingKind == store.RuleMutationRuleEnabled && pendingID == meta.ID {
				return pendingEnabled
			}
			return meta.Enabled
		}
		return enabled, ruleEnabled
	}
	model := func() toolButton {
		enabled, ruleEnabled := state()
		count := 0
		for index := range rules.State.Rules {
			if ruleEnabled(*P(&rules.State.Rules[index]).RuleMeta()) {
				count++
			}
		}
		tooltip := locales.ToolbarRulesOff(strconv.Itoa(count), control.label(), strconv.Itoa(len(rules.State.Rules)))
		if enabled {
			tooltip = locales.ToolbarRulesOn(strconv.Itoa(count), control.label(), strconv.Itoa(len(rules.State.Rules)))
		}
		if !rules.Ready() {
			tooltip = locales.ToolbarRulesLoading(control.label())
			if rules.Error != "" {
				tooltip = locales.ToolbarRulesUnavailable(control.label())
			}
		}
		return toolButton{key: control.key, icon: control.icon, label: control.label(), tooltip: tooltip, active: enabled, quick: true,
			run: func() { setEnabled(!rules.State.Enabled) }}
	}
	anchor := toolbarButton(theme, model)
	size := ui.Current().Size()
	widgets.ContextMenu(theme, anchor, nil, func() []nui.MenuItem {
		enabled, ruleEnabled := state()
		// Keep focus and opacity stable during writes; callbacks guard Busy().
		disabled := !rules.Ready()
		items := []nui.MenuItem{{
			ID: "master", Label: locales.ToolbarRulesEnable(), Checked: nui.Set(enabled), Disabled: disabled,
			Close: nui.Set(false), OnCheckedChange: setEnabled,
		}, widgets.MenuSeparator("rules")}
		for index := range rules.State.Rules {
			meta := *P(&rules.State.Rules[index]).RuleMeta()
			label := meta.Name
			if strings.TrimSpace(label) == "" {
				label = meta.URLPattern
			}
			items = append(items, nui.MenuItem{
				ID: "rule:" + meta.ID, Label: label, Description: meta.UnavailableReason,
				Checked: nui.Set(ruleEnabled(meta)), Disabled: disabled || meta.UnavailableReason != "",
				Close: nui.Set(false), OnCheckedChange: func(value bool) {
					if rules.Ready() && !rules.Busy() && meta.UnavailableReason == "" {
						rules.SetRuleEnabled(meta.ID, value, done)
					}
				},
			})
		}
		if len(rules.State.Rules) == 0 {
			items = append(items, nui.MenuItem{ID: "empty", Label: control.empty(), Disabled: true})
		}
		return append(items, widgets.MenuSeparator("navigation"), nui.MenuItem{
			ID: "open", Label: locales.ToolbarRulesOpen(),
			OnSelect: func() { w.Data.Workbench.ShowSection(control.section) },
		})
	}, func() nui.MenuOptions {
		return nui.MenuOptions{Label: control.label(), Width: nui.Set[float32](150), MaxHeight: nui.Set(min(max(float32(0), size.Get().Height-24), float32(360)))}
	})
}

func (w *Workspace) modeMenu(theme nui.Theme) {
	tooltip := func() string { return locales.ToolbarQuickMode(strings.ToUpper(string(w.proxyConfig().Mode))) }
	anchor := toolbarButton(theme, func() toolButton {
		return toolButton{key: "mode", icon: lucide.Network(), tooltip: tooltip(), quick: true}
	})
	widgets.DropdownMenu(theme, anchor, nil, func() []nui.MenuItem {
		config := w.proxyConfig()
		item := func(label string, mode settingservice.ProxyMode) nui.MenuItem {
			return nui.MenuItem{ID: string(mode), Label: label, Radio: true, Checked: nui.Set(config.Mode == mode), OnSelect: func() {
				if mode != config.Mode {
					w.updateProxy(func(target *settingservice.ProxyConfig) { target.Mode = mode }, nil)
				}
			}}
		}
		return []nui.MenuItem{item("HTTP", settingservice.ProxyModeHTTP), item("SOCKS5", settingservice.ProxyModeSOCKS5)}
	}, func() nui.MenuOptions { return nui.MenuOptions{Label: tooltip()} })
}

func (w *Workspace) refreshLocalIPs() {
	list := w.Host.ListLocalIPs
	jobs := w.Data.Runtime.Jobs
	if list == nil || jobs.Active(localIPsJob) {
		return
	}
	runtime.Run(jobs, localIPsJob, func(context.Context) ([]settingservice.LocalIPAddress, error) {
		return list(), nil
	}, func(options []settingservice.LocalIPAddress, err error) {
		if err == nil {
			w.toolbar.hostOptions.Set(options)
		}
	})
}

func (w *Workspace) localIPs() []settingservice.LocalIPAddress {
	if options := w.toolbar.hostOptions.Get(); len(options) > 0 {
		return options
	}
	return []settingservice.LocalIPAddress{{Label: "ALL", Value: "0.0.0.0"}, {Label: "127.0.0.1", Value: "127.0.0.1"}}
}

func (w *Workspace) hostMenu(theme nui.Theme) {
	tooltip := func() string { return locales.ToolbarQuickHost(w.proxyConfig().Host) }
	anchor := toolbarButton(theme, func() toolButton {
		return toolButton{key: "host", icon: lucide.Router(), tooltip: tooltip(), quick: true}
	})
	items := func() []nui.MenuItem {
		config := w.proxyConfig()
		var items []nui.MenuItem
		for _, option := range w.localIPs() {
			value := option.Value
			items = append(items, nui.MenuItem{ID: value, Label: option.Label, Radio: true, Checked: nui.Set(config.Host == value), OnSelect: func() {
				if value != config.Host {
					w.updateProxy(func(target *settingservice.ProxyConfig) { target.Host = value }, nil)
				}
			}})
		}
		return items
	}
	widgets.DropdownMenu(theme, anchor, nil, items, func() nui.MenuOptions {
		return nui.MenuOptions{Label: tooltip(), OnOpenChange: func(open bool) {
			if open {
				w.refreshLocalIPs()
			}
		}}
	})
}

func toolbarNumber(theme nui.Theme, value *ui.Signal[nui.Optional[float64]], label, problem func() string, busy func() bool) {
	nui.FormField(theme, func() nui.FormFieldOptions {
		return nui.FormFieldOptions{Label: label(), Error: problem(), Disabled: busy()}
	}, func(field nui.Theme) {
		nui.InputNumber(field, value, func() nui.InputNumberOptions {
			return nui.InputNumberOptions{
				InputOptions: nui.InputOptions{Label: label(), Disabled: busy()}, Orientation: nui.Vertical, Step: 1, AllowInvalid: true,
			}
		}).DimDisabled(false)
	}).DimDisabled(false)
}

func (w *Workspace) portPopover(theme nui.Theme) {
	state := &w.toolbar
	saving := func() bool { w.Data.Settings.Observe(); return state.applying.Get() || w.Data.Settings.Saving }
	anchor := toolbarButton(theme, func() toolButton {
		config := w.proxyConfig()
		return toolButton{key: "port", icon: lucide.Hash(), tooltip: locales.ToolbarQuickPort(strconv.Itoa(config.Port)), quick: true, run: func() {
			if saving() {
				return
			}
			state.portValue.Set(nui.Set(float64(config.Port)))
			state.portOpen.Set(!state.portOpen.Peek())
		}}
	})
	nui.Popover(theme, anchor, state.portOpen, func() nui.PopoverOptions {
		return nui.PopoverOptions{Label: locales.ToolbarPort(), Width: nui.Set[float32](280), Dismissible: nui.Set(!saving())}
	}, func() {
		valid := func() bool { return validPort(state.portValue.Get()) }
		toolbarNumber(theme, state.portValue, locales.ToolbarPort, func() string {
			if !valid() {
				return locales.ToolbarInvalidPort()
			}
			return ""
		}, saving)
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
			nui.Button(theme, locales.CommonCancel, func() nui.ButtonOptions {
				return nui.ButtonOptions{Color: nui.Neutral, Variant: nui.Outline, Disabled: saving()}
			}).DimDisabled(false).OnClick(func() { state.portOpen.Set(false) })
			nui.Button(theme, locales.CommonSave, func() nui.ButtonOptions { return nui.ButtonOptions{Disabled: saving() || !valid()} }).OnClick(func() {
				if !saving() && valid() {
					w.savePort(w.proxyConfig(), int(state.portValue.Peek().Value))
				}
			})
		})
	})
}

func (w *Workspace) savePort(config *settingservice.ProxyConfig, port int) {
	if port == config.Port {
		w.toolbar.portOpen.Set(false)
		return
	}
	w.updateProxy(func(target *settingservice.ProxyConfig) { target.Port = port }, func(err error) {
		if err == nil {
			w.toolbar.portOpen.Set(false)
		}
	})
}

func (w *Workspace) dnsPopover(theme nui.Theme) {
	state := &w.toolbar
	proxy := w.Data.Proxy
	working := func() bool { return state.dnsApplying.Get() || state.dnsClearing.Get() }
	busy := func() bool {
		w.Data.Settings.Observe()
		return working() || state.dnsLoading.Get() || w.Data.Settings.Saving
	}
	anchor := toolbarButton(theme, func() toolButton {
		proxy.Observe()
		tooltip := locales.ToolbarDnsCacheOff()
		if proxy.DNSCache.Enabled {
			tooltip = locales.ToolbarDnsCacheOn()
		}
		return toolButton{key: "dns", icon: lucide.Globe(), tooltip: tooltip, label: locales.ToolbarDnsCache(), active: proxy.DNSCache.Enabled, quick: true, run: func() {
			if working() {
				return
			}
			state.dnsOpen.Set(!state.dnsOpen.Peek())
		}}
	})
	ui.Watch(state.dnsOpen.Get, func(open, _ bool) {
		if !open {
			return
		}
		state.dnsLoading.Set(true)
		state.dnsError.Set("")
		proxy.RefreshDNSCache(func(status proxyservice.DNSCacheStatus) {
			state.dnsLoading.Set(false)
			state.dnsEnabled.Set(status.Enabled)
			state.dnsTTL.Set(nui.Set(float64(status.TTLSeconds)))
		})
	})
	nui.Popover(theme, anchor, state.dnsOpen, func() nui.PopoverOptions {
		return nui.PopoverOptions{Label: locales.ToolbarDnsCache(), Width: nui.Set[float32](280), Dismissible: nui.Set(!working())}
	}, func() {
		valid := func() bool { return validTTL(state.dnsTTL.Get()) }
		nui.Switch(theme, state.dnsEnabled, func() nui.SwitchOptions {
			return nui.SwitchOptions{Label: locales.ToolbarDnsCacheEnabled(), Disabled: busy()}
		}).DimDisabled(false)
		toolbarNumber(theme, state.dnsTTL, locales.ToolbarDnsCacheTtl, func() string {
			if !valid() {
				return locales.ToolbarDnsCacheInvalidTtl()
			}
			return ""
		}, busy)
		ui.Show(func() bool { return state.dnsError.Get() != "" }, func() {
			ui.Text(state.dnsError).Style(apptheme.FontSize(12), s.TextColor(func() s.Color { return theme.Get().Error }))
		})
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
			clear := nui.Button(theme, locales.ToolbarDnsCacheClear, func() nui.ButtonOptions {
				return nui.ButtonOptions{Color: nui.Neutral, Variant: nui.Outline, Disabled: busy()}
			}).OnClick(w.clearDNS)
			apply := nui.Button(theme, locales.CommonApply, func() nui.ButtonOptions { return nui.ButtonOptions{Disabled: busy() || !valid()} }).OnClick(w.applyDNS)
			ui.Watch(func() bool { return state.dnsClearing.Get() || state.dnsLoading.Get() }, func(on, _ bool) { clear.DimDisabled(on) })
			ui.Watch(func() bool { return state.dnsApplying.Get() || state.dnsLoading.Get() || !valid() }, func(on, _ bool) { apply.DimDisabled(on) })
		})
	})
}

func (w *Workspace) clearDNS() {
	state := &w.toolbar
	state.dnsClearing.Set(true)
	state.dnsError.Set("")
	w.Data.Proxy.ClearDNSCache(func() {
		state.dnsClearing.Set(false)
		w.Notifier.Success(locales.ToolbarDnsCacheCleared())
	})
}

func (w *Workspace) applyDNS() {
	state := &w.toolbar
	enabled, ttl := state.dnsEnabled.Peek(), int(state.dnsTTL.Peek().Value)
	state.dnsApplying.Set(true)
	state.dnsError.Set("")
	if !w.Data.Settings.UpdateProxyConfig(func(target *settingservice.ProxyConfig) {
		target.DNSCacheEnabled, target.DNSCacheTTLSeconds = enabled, ttl
	}, func(_ *proxyservice.ProxyConfigApplyResult, err error) {
		state.dnsApplying.Set(false)
		if err != nil {
			// The draft stays for another try; the icon shows the backend's state.
			state.dnsError.Set(locales.ToolbarOperationFailed(err.Error()))
			w.Data.Proxy.RefreshDNSCache(nil)
			return
		}
		w.Data.Proxy.RefreshDNSCache(nil)
		state.dnsOpen.Set(false)
	}) {
		state.dnsApplying.Set(false)
	}
}

// pick returns on's icon when active and off's otherwise.
func pick(active bool, on, off func() *ui.SVG) *ui.SVG {
	if active {
		return on()
	}
	return off()
}
