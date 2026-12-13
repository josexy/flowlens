package editor

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/logic"
	apptheme "github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	"github.com/josexy/flowlens/locales"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

func settingsContent(theme nui.Theme, title func() string, controls func()) {
	widgets.PaneTitle(theme, title, nil)
	widgets.PaneContent(func() {
		ui.ScrollView().Key("settings").Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(controls)
		})
	})
}

func (r *requestRows) proxySettings(theme nui.Theme, mode, customProxy *string) {
	options := func() []nui.Option[string] {
		return []nui.Option[string]{
			{Value: logic.ProxyModeNone, Label: locales.SettingsUpstreamProxyModeNone()},
			{Value: logic.ProxyModeSystem, Label: locales.SettingsUpstreamProxyModeSystem()},
			{Value: logic.ProxyModeMITM, Label: locales.WorkspaceHttpRequestProxyModeMitm()},
			{Value: logic.ProxyModeCustom, Label: locales.SettingsUpstreamProxyModeCustom()},
		}
	}
	selection := bindField(r, mode)
	selectRow(theme, "proxy", locales.WorkspaceHttpRequestProxyMode, selection, options)
	ui.Show(func() bool { return selection.Get() == logic.ProxyModeCustom }, func() {
		label := locales.WorkspaceHttpRequestCustomProxy
		settingRow(theme, "custom", label, func() {
			nui.Input(theme, bindField(r, customProxy), func() nui.InputOptions {
				return nui.InputOptions{Label: label(), Placeholder: locales.CommonProxyUrlPlaceholder(), Size: nui.SM}
			}).Style(s.Width(s.Fill))
		})
	})
}

func tlsProfileOptions() []nui.Option[string] {
	labels := map[string]func() string{
		"golang": locales.WorkspaceHttpRequestTlsFingerprintGolang, "chrome_auto": locales.WorkspaceHttpRequestTlsFingerprintChrome,
		"firefox_auto": locales.WorkspaceHttpRequestTlsFingerprintFirefox, "safari_auto": locales.WorkspaceHttpRequestTlsFingerprintSafari,
		"edge_auto": locales.WorkspaceHttpRequestTlsFingerprintEdge, "ios_auto": locales.WorkspaceHttpRequestTlsFingerprintIos,
		"android_11_okhttp": locales.WorkspaceHttpRequestTlsFingerprintAndroid, "randomized_alpn": locales.WorkspaceHttpRequestTlsFingerprintRandom,
	}
	options := make([]nui.Option[string], 0, len(logic.TLSClientHelloIDs))
	for _, id := range logic.TLSClientHelloIDs {
		label := id
		if name, ok := labels[id]; ok {
			label = name()
		}
		options = append(options, nui.Option[string]{Value: id, Label: label})
	}
	return options
}

func settingRow(theme nui.Theme, key string, label func() string, control func()) {
	ui.Row().Key(key).Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10), s.MinHeight(36)).Children(func() {
		ui.Text(label).Style(s.Width(170), s.NoShrink(true), apptheme.FontSize(14), s.TextColor(func() s.Color { return theme.Get().Toned }))
		ui.Box().Style(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(control)
	})
}

func selectRow(theme nui.Theme, key string, label func() string, value *ui.Signal[string], options func() []nui.Option[string]) {
	settingRow(theme, key, label, func() {
		nui.Select(theme, value, options, func() nui.SelectOptions { return nui.SelectOptions{Label: label()} })
	})
}

func (r *requestRows) tlsSettings(theme nui.Theme, skip *bool, profile *string) {
	settingRow(theme, "skip-tls", locales.WorkspaceHttpRequestSkipVerifyTls, func() {
		nui.Switch(theme, bindField(r, skip), nui.SwitchOptions{Size: nui.SM}).Label(locales.WorkspaceHttpRequestSkipVerifyTls)
	})
	selectRow(theme, "tls", locales.WorkspaceHttpRequestTlsFingerprint, bindField(r, profile), tlsProfileOptions)
}

func numberField[T int | int64](r *requestRows, theme nui.Theme, key string, label, placeholder func() string, target *T, step float64, normalize func(float64) T) {
	value := widgets.EditValue(func() nui.Optional[float64] { r.observe(); return nui.Set(float64(*target)) }, func(n nui.Optional[float64]) {
		if !n.Set {
			return
		}
		if normalize != nil {
			*target = normalize(n.Value)
		} else {
			*target = T(n.Value)
		}
		r.commit()
	})
	settingRow(theme, key, label, func() {
		nui.InputNumber(theme, value, func() nui.InputNumberOptions {
			o := nui.InputNumberOptions{InputOptions: nui.InputOptions{Label: label()}, Orientation: nui.Vertical, Min: nui.Set(float64(0)), Step: step}
			if placeholder != nil {
				o.Placeholder = placeholder()
			}
			return o
		})
	})
}

func (r *requestRows) timeoutField(theme nui.Theme, target *int64) {
	numberField(r, theme, "timeout", locales.WorkspaceHttpRequestRequestTimeout, locales.WorkspaceHttpRequestRequestTimeoutPlaceholder, target, 100, nil)
}
