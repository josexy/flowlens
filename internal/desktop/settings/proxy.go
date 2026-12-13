package settings

import (
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"

	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/logic"
	apptheme "github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	settingservice "github.com/josexy/flowlens/internal/services/setting_service"
	"github.com/josexy/flowlens/locales"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

type proxyState struct {
	info                          *settingservice.CACertificateInfo
	trust                         *settingservice.CACertificateTrustStatus
	trustFailed                   bool
	loading                       bool
	changing                      bool
	generating                    bool
	generatedAt                   bool
	sequence                      int
	details, rootsOpen, certsOpen *ui.Signal[bool]
}

func (v *View) loadCA() {
	state := &v.proxy
	if v.Host.CAInfo == nil {
		return
	}
	state.sequence++
	sequence := state.sequence
	state.loading = true
	type result struct {
		info     *settingservice.CACertificateInfo
		infoErr  error
		trust    *settingservice.CACertificateTrustStatus
		trustErr error
	}
	info, trust := v.Host.CAInfo, v.Host.CATrust
	run(v, "ca", func() (result, error) {
		var out result
		out.info, out.infoErr = info()
		out.trust, out.trustErr = trust()
		return out, nil
	}, func(out result, _ error) {
		if sequence != state.sequence {
			return
		}
		state.loading = false
		if out.infoErr != nil {
			state.info = nil
			v.Notifier.Error(locales.SettingsErrorLoadCaInfo())
		} else {
			state.info = out.info
		}
		state.trustFailed = out.trustErr != nil || out.trust == nil
		if state.trustFailed {
			v.Notifier.Error(locales.SettingsCaTrustStatusUnavailable())
		} else {
			state.trust = out.trust
		}
	})
}

func (s *proxyState) hasExistingFiles() bool {
	return s.info != nil && (s.info.CertExists || s.info.KeyExists)
}

func (s *proxyState) hasTrustEntry() bool {
	return s.trust != nil && (s.trust.Present || s.trust.Installed)
}

// CA actions target the saved capture certificate configuration.
func (v *View) caConfigDirty() bool {
	settings := v.Data.Settings
	if settings.Draft == nil || settings.Current == nil {
		return false
	}
	draft, saved := settings.Draft.ProxyConfig, settings.Current.ProxyConfig
	return draft.UseBuiltinCA != saved.UseBuiltinCA || draft.CACertPath != saved.CACertPath || draft.CAKeyPath != saved.CAKeyPath
}

// caState derives the certificate panel's state for the draft's CA mode.
func (v *View) caState(builtin, caDirty bool) logic.CATrustState {
	s := &v.proxy
	return logic.DeriveCATrustState(logic.CATrustInput{
		UseBuiltinCA:     builtin,
		Info:             s.info,
		Trust:            s.trust,
		TrustLoading:     s.loading,
		TrustLoadFailed:  s.trustFailed,
		ChangingTrust:    s.changing,
		SettingsDirty:    caDirty,
		HasExistingFiles: s.hasExistingFiles(),
		Generating:       s.generating,
	})
}

func caActionHintText(hint logic.CAActionHint, action string) string {
	switch hint {
	case logic.CAActionHintLoading:
		return locales.SettingsCaTrustLoading()
	case logic.CAActionHintSaveFirst:
		return locales.SettingsCaActionsSaveFirst()
	case logic.CAActionHintUnavailable:
		return locales.SettingsCaTrustStatusUnavailable()
	default:
		return action
	}
}

func caGenerationHintText(hint logic.CAGenerationHint) string {
	switch hint {
	case logic.CAHintCustomDisabled:
		return locales.SettingsCaTrustErrorsCaCustomGenerationDisabled()
	case logic.CAHintSaveFirst:
		return locales.SettingsCaActionsSaveFirst()
	case logic.CAHintLoading:
		return locales.SettingsCaTrustLoading()
	case logic.CAHintUninstallFirst:
		return locales.SettingsCaTrustUninstallFirst()
	case logic.CAHintStatusUnavailable:
		return locales.SettingsCaTrustStatusUnavailable()
	case logic.CAHintRegenerate:
		return locales.SettingsRegenerateCa()
	default:
		return locales.SettingsGenerateCa()
	}
}

func caTrustSummary(summary logic.CATrustSummary) (string, *ui.SVG) {
	switch summary {
	case logic.CATrustLoading:
		return locales.SettingsCaTrustLoading(), lucide.LoaderCircle()
	case logic.CATrustUnavailable:
		return locales.SettingsCaTrustStatusUnavailable(), lucide.ShieldQuestionMark()
	case logic.CATrustPartial:
		return locales.SettingsCaTrustPartial(), lucide.ShieldAlert()
	case logic.CATrustInstalled:
		return locales.SettingsCaTrustInstalled(), lucide.ShieldCheck()
	default:
		return locales.SettingsCaTrustNotInstalled(), lucide.ShieldMinus()
	}
}

func caStatusText(status logic.CAStatus) string {
	switch status {
	case logic.CAStatusReady:
		return locales.SettingsCaStatusReady()
	case logic.CAStatusBuiltinUnavailable:
		return locales.SettingsCaTrustErrorsCaBuiltinUnavailable()
	case logic.CAStatusFilesMissing:
		return locales.SettingsCaFilesMissing()
	case logic.CAStatusNotCA:
		return locales.SettingsCaNotCa()
	case logic.CAStatusIncomplete:
		return locales.SettingsCaStatusIncomplete()
	default:
		return locales.SettingsCaStatusUnavailable()
	}
}

func caPanelHintText(hint logic.CAPanelHint) string {
	switch hint {
	case logic.CAPanelHintSaveFirst:
		return locales.SettingsCaActionsSaveFirst()
	case logic.CAPanelHintUninstallFirst:
		return locales.SettingsCaTrustUninstallFirst()
	default:
		return ""
	}
}

func (v *View) changeTrust() {
	state := &v.proxy
	if v.committing || state.changing || state.generating || state.loading {
		return
	}
	if v.caConfigDirty() {
		v.Notifier.Warning(locales.SettingsCaActionsSaveFirst())
		return
	}
	status := state.trust
	if status == nil || !status.Supported || status.Error != "" || state.trustFailed || status.SHA256Fingerprint == "" {
		return
	}
	install := !status.Installed && !status.Present
	change := v.Host.UninstallCA
	if install {
		change = v.Host.InstallCA
	}
	fingerprint := status.SHA256Fingerprint
	state.sequence++
	state.changing = true
	run(v, "ca-trust", func() (struct{}, error) { return struct{}{}, change(fingerprint) }, func(_ struct{}, err error) {
		switch {
		case err == nil && install:
			v.Notifier.Success(locales.SettingsCaTrustInstallSuccess())
		case err == nil:
			v.Notifier.Success(locales.SettingsCaTrustUninstallSuccess())
		case strings.Contains(err.Error(), "ca_trust_canceled"):
		case install:
			v.Notifier.Error(locales.SettingsCaTrustInstallFailed(caErrorMessage(err)))
		default:
			v.Notifier.Error(locales.SettingsCaTrustUninstallFailed(caErrorMessage(err)))
		}
		state.changing = false
		v.loadCA()
	})
}

func (v *View) generateCA(overwrite bool) {
	state := &v.proxy
	draft := v.Data.Settings.Draft
	switch {
	case !draft.ProxyConfig.UseBuiltinCA:
		v.Notifier.Warning(locales.SettingsCaTrustErrorsCaCustomGenerationDisabled())
		return
	case v.committing || state.generating || state.changing || state.loading:
		return
	case v.caConfigDirty():
		v.Notifier.Warning(locales.SettingsCaActionsSaveFirst())
		return
	case state.trust != nil && state.trust.Supported && state.hasTrustEntry():
		v.Notifier.Warning(locales.SettingsCaTrustUninstallFirst())
		return
	case state.trustFailed || (state.trust != nil && state.trust.Error != "" && state.trust.SHA256Fingerprint != ""):
		v.Notifier.Warning(locales.SettingsCaTrustStatusUnavailable())
		return
	}
	state.sequence++
	state.generating = true
	generate := v.Host.GenerateCA
	run(v, "ca-generate", func() (struct{}, error) { return struct{}{}, generate(overwrite) }, func(_ struct{}, err error) {
		if err != nil {
			v.Notifier.Error(locales.SettingsErrorGenerateCa() + " " + caErrorMessage(err))
		} else {
			state.generatedAt = true
		}
		state.generating = false
		v.loadCA()
	})
}

func (v *View) pickPath(job string, picker FilePicker, done func(string)) {
	pick, revision := v.Host.PickFile, v.pickerRevision
	run(v, "pick:"+job, func() (string, error) { return pick(picker) }, func(path string, err error) {
		if revision != v.pickerRevision {
			return
		}
		if err != nil {
			v.Notifier.Error(locales.SettingsErrorSelectCertificateFile(err.Error()))
			return
		}
		if strings.TrimSpace(path) != "" {
			done(strings.TrimSpace(path))
		}
	})
}

var (
	certificatePatterns = []string{"crt", "cer", "pem"}
	keyPatterns         = []string{"key", "pem"}
)

// certificatePicker and keyPicker describe the dialogs that choose
// certificate and private key files, as 1.0.5's.
func certificatePicker(title, message string) FilePicker {
	return FilePicker{Title: title, Message: message, FilterName: locales.SettingsCertificateFileFilter(), Patterns: certificatePatterns}
}

func keyPicker(title, message string) FilePicker {
	return FilePicker{Title: title, Message: message, FilterName: locales.SettingsPrivateKeyFileFilter(), Patterns: keyPatterns}
}

// fileInput keeps the path editor mounted while its labels and the next
// file dialog follow the window's language.
func (v *View) fileInput(theme nui.Theme, key string, target *string, input func() nui.InputOptions, buttonTitle func() string, picker func() FilePicker) {
	if buttonTitle == nil {
		buttonTitle = locales.SettingsSelectFile
	}
	mounted := true
	ui.OnCleanup(func() { mounted = false })
	ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
		ui.Box().Style(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
			nui.Input(theme, bind(v, target), input).Style(s.Width(s.Fill))
		})
		browse := nui.Button(theme, "", func() nui.ButtonOptions {
			return nui.ButtonOptions{Variant: nui.Outline, Color: nui.Neutral, Square: true, Leading: lucide.FolderOpen(), AccessibleLabel: picker().Title}
		})
		browse.OnClick(func() {
			prior := *target
			v.pickPath(key, picker(), func(path string) {
				if mounted && *target == prior && !v.committing {
					*target = path
					v.syncDirty()
				}
			})
		})
		nui.Tooltip(theme, browse, buttonTitle, nui.TooltipOptions{})
	})
}

func (v *View) upstream(theme nui.Theme, proxy *settingservice.ProxyConfig) {
	row(theme, locales.ToolbarUpstreamProxy, nil, func() {
		mode := widgets.EditValue(func() settingservice.UpstreamProxyMode { v.observe(); return proxy.UpstreamMode }, func(next settingservice.UpstreamProxyMode) {
			proxy.UpstreamMode = next
			if next != settingservice.UpstreamProxyModeCustom {
				proxy.UpstreamProxy = ""
			}
			v.syncDirty()
		})
		ui.Box().Style(s.Width(320)).Children(func() {
			nui.Select(theme, mode, func() []nui.Option[settingservice.UpstreamProxyMode] {
				return []nui.Option[settingservice.UpstreamProxyMode]{
					{Value: settingservice.UpstreamProxyModeNone, Label: locales.SettingsUpstreamProxyModeNone()},
					{Value: settingservice.UpstreamProxyModeSystem, Label: locales.SettingsUpstreamProxyModeSystem()},
					{Value: settingservice.UpstreamProxyModeCustom, Label: locales.SettingsUpstreamProxyModeCustom()},
				}
			}, func() nui.SelectOptions { return nui.SelectOptions{Label: locales.ToolbarUpstreamProxy()} })
		})
		ui.Show(func() bool { return mode.Get() == settingservice.UpstreamProxyModeCustom }, func() {
			value := bind(v, &proxy.UpstreamProxy)
			nui.Input(theme, value, func() nui.InputOptions {
				return nui.InputOptions{Label: locales.SettingsUpstreamProxyModeCustom(), Placeholder: locales.CommonProxyUrlPlaceholder(), Invalid: !validUpstream(value.Get())}
			}).Style(s.Width(s.Fill))
		})
	})
}

func (v *View) certificateActions(theme nui.Theme, read func() logic.CATrustState) {
	state := &v.proxy
	ui.Show(func() bool { return read().TrustActions }, func() {
		label := func() string {
			if read().Action == logic.CATrustUninstall {
				return locales.SettingsCaTrustUninstall()
			}
			return locales.SettingsCaTrustInstall()
		}
		button := nui.Button(theme, "", func() nui.ButtonOptions {
			ca := read()
			icon := lucide.ShieldPlus()
			if ca.Action == logic.CATrustUninstall {
				icon = lucide.ShieldMinus()
			}
			return nui.ButtonOptions{Variant: nui.Outline, Color: nui.Neutral, Size: nui.SM, Square: true, Leading: icon, AccessibleLabel: label(), Disabled: v.busy() || ca.ActionDisabled, Loading: state.changing}
		}).OnClick(v.changeTrust)
		nui.Tooltip(theme, button, func() string { return caActionHintText(read().ActionHint, label()) }, nui.TooltipOptions{})
	})
	button := nui.Button(theme, "", func() nui.ButtonOptions {
		v.observe()
		label, icon := locales.SettingsGenerateCa(), lucide.FilePlus()
		if state.hasExistingFiles() {
			label, icon = locales.SettingsRegenerateCa(), lucide.RefreshCw()
		}
		return nui.ButtonOptions{Variant: nui.Outline, Color: nui.Neutral, Size: nui.SM, Square: true, Leading: icon, AccessibleLabel: label, Disabled: v.busy() || read().GenerationDisabled, Loading: state.generating}
	}).OnClick(func() {
		if state.hasExistingFiles() {
			v.Confirm.Ask(confirmRequest(locales.SettingsRegenerateCa(), locales.SettingsRegenerateCaConfirm(), locales.SettingsRegenerateCa(), nui.Warning, func() { v.generateCA(true) }))
			return
		}
		v.generateCA(false)
	})
	nui.Tooltip(theme, button, func() string { return caGenerationHintText(read().GenerationHint) }, nui.TooltipOptions{})
}

func (v *View) certificateDetails(theme nui.Theme, info *settingservice.CACertificateInfo) {
	if info == nil {
		return
	}
	open := v.proxy.details
	nui.Button(theme, func() string {
		if open.Get() {
			return locales.SettingsCaHideDetails()
		}
		return locales.SettingsCaShowDetails()
	}, func() nui.ButtonOptions {
		icon := lucide.ChevronRight()
		if open.Get() {
			icon = lucide.ChevronDown()
		}
		return nui.ButtonOptions{Variant: nui.Ghost, Color: nui.Neutral, Leading: icon}
	}).Style(s.AlignSelf(s.Start)).OnClick(func() { open.Set(!open.Peek()) })
	ui.Show(open, func() {
		muted := s.TextColor(func() s.Color { return theme.Get().Muted })
		ui.Row().Style(s.Width(s.Fill), s.Gap(16), s.Wrap(true)).Children(func() {
			for _, item := range []struct {
				label func() string
				value bool
			}{
				{locales.SettingsCaCertExists, info.CertExists}, {locales.SettingsCaKeyExists, info.KeyExists}, {locales.SettingsCaValidPair, info.ValidPair}, {locales.SettingsCaIsCa, info.IsCA},
			} {
				ui.Column().Style(s.Gap(2)).Children(func() {
					ui.Text(item.label).Style(apptheme.FontSize(12), muted)
					text := locales.SettingsNo
					if item.value {
						text = locales.SettingsYes
					}
					ui.Text(text).Style(apptheme.FontSize(14), s.FontWeight(700), s.TextColor(func() s.Color {
						if item.value {
							return theme.Get().Success
						}
						return theme.Get().Warning
					}))
				})
			}
		})
		detail := func(label func() string, value string) {
			if value == "" {
				return
			}
			ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
				ui.Text(label).Style(apptheme.FontSize(12), muted)
				ui.Text(value).Selectable().Style(apptheme.FontSize(14), s.TextColor(func() s.Color { return theme.Get().Text }), s.Width(s.Fill))
			})
		}
		micros := func(value int64) string {
			if value == 0 {
				return ""
			}
			return logic.FormatUnixMicrosLocal(value)
		}
		detail(locales.SettingsCaSubject, info.Subject)
		detail(locales.SettingsCaIssuer, info.Issuer)
		detail(locales.SettingsCaValidFrom, micros(info.NotBeforeMicros))
		detail(locales.SettingsCaValidTo, micros(info.NotAfterMicros))
		detail(locales.SettingsCaFingerprint, info.SHA256Fingerprint)
	})
}

func (v *View) certificateSection(theme nui.Theme, proxy *settingservice.ProxyConfig) {
	state := &v.proxy
	ca := ui.NewMemo(func() logic.CATrustState { v.observe(); return v.caState(proxy.UseBuiltinCA, v.caConfigDirty()) })
	v.section(theme, locales.SettingsSectionCertificate, false, func() { v.certificateActions(theme, ca.Get) }, func() {
		ui.DynamicOn(ca.Get, func(ca logic.CATrustState) {
			ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(12), s.Align(s.Center)).Children(func() {
				status := func(text string, icon *ui.SVG, color func() s.Color) {
					ui.Row().Style(s.Gap(6), s.MinWidth(0), s.Align(s.Center)).Children(func() {
						ui.Icon(icon).Style(s.Width(16), s.Height(16), s.NoShrink(true), s.TextColor(color))
						ui.Text(text).Style(s.MinWidth(0), apptheme.FontSize(14), s.TextColor(color))
					})
				}
				icon := lucide.Info()
				if ca.Status == logic.CAStatusReady {
					icon = lucide.CircleCheck()
				}
				status(caStatusText(ca.Status), icon, func() s.Color {
					t := theme.Get()
					switch ca.Status {
					case logic.CAStatusReady:
						return t.Success
					case logic.CAStatusUnavailable:
						return t.Muted
					}
					return t.Warning
				})
				if ca.ShowSummary {
					text, icon := caTrustSummary(ca.Summary)
					status(text, icon, func() s.Color {
						t := theme.Get()
						switch ca.SummaryTone {
						case logic.CAToneWarning:
							return t.Warning
						case logic.CAToneSuccess:
							return t.Success
						}
						return t.Muted
					})
				}
			})
			if hint := caPanelHintText(ca.PanelHint); hint != "" {
				ui.Text(hint).Style(apptheme.FontSize(14), s.TextColor(func() s.Color { return theme.Get().Muted }), s.Width(s.Fill))
			}
		})
		info := func() *settingservice.CACertificateInfo { v.observe(); return state.info }
		issue := func() string {
			i := info()
			if !proxy.UseBuiltinCA && i != nil && i.CertExists && i.KeyExists {
				return i.Error
			}
			return ""
		}
		ui.Show(func() bool { return issue() != "" }, func() {
			ui.Text(issue).Style(apptheme.FontSize(12), s.TextColor(func() s.Color { return theme.Get().Muted }), s.Width(s.Fill))
		})
		ui.Show(func() bool { v.observe(); return state.generatedAt }, func() {
			nui.Alert(theme, func() nui.AlertOptions {
				return nui.AlertOptions{Title: locales.SettingsCaGeneratedRestartNotice(), Color: nui.Success, Variant: nui.Soft}
			})
		})
		row(theme, locales.SettingsCaUseBuiltin, nil, func() {
			nui.Switch(theme, bind(v, &proxy.UseBuiltinCA), func() nui.SwitchOptions {
				v.observe()
				return nui.SwitchOptions{Disabled: state.generating || state.changing || state.loading}
			}).DimDisabled(false).Label(locales.SettingsCaUseBuiltin)
		})
		ui.Show(func() bool { v.observe(); return !proxy.UseBuiltinCA }, func() {
			row(theme, locales.ToolbarCaCertPath, nil, func() {
				v.fileInput(theme, "ca-cert-file", &proxy.CACertPath, func() nui.InputOptions {
					return nui.InputOptions{Label: locales.ToolbarCaCertPath()}
				}, locales.SettingsSelectCaCertFile, func() FilePicker {
					return certificatePicker(locales.SettingsSelectCaCertFile(), locales.SettingsSelectCaCertFileMessage())
				})
			})
			row(theme, locales.ToolbarCaKeyPath, nil, func() {
				v.fileInput(theme, "ca-key-file", &proxy.CAKeyPath, func() nui.InputOptions {
					return nui.InputOptions{Label: locales.ToolbarCaKeyPath()}
				}, locales.SettingsSelectCaKeyFile, func() FilePicker {
					return keyPicker(locales.SettingsSelectCaKeyFile(), locales.SettingsSelectCaKeyFileMessage())
				})
			})
		})
		ui.DynamicOn(info, func(i *settingservice.CACertificateInfo) { v.certificateDetails(theme, i) })
	})
}

func collapsibleHead(theme nui.Theme, title, summary func() string, color func() s.Color, open *ui.Signal[bool], actions func()) {
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
		ui.ButtonBase().Style(s.Align(s.Center), s.Gap(6)).FocusRing(true).Label(title).Description(summary).Expanded(open.Get).OnClick(func() { open.Set(!open.Peek()) }).Children(func() {
			ui.Icon(lucide.ChevronRight()).Style(s.Width(14), s.Height(14), s.TextColor(func() s.Color { return theme.Get().Muted }), s.Rotate(func() float32 {
				if open.Get() {
					return 90
				}
				return 0
			}))
			ui.Text(title).Style(apptheme.FontSize(14), s.TextColor(func() s.Color { return theme.Get().Text }))
			ui.Text(summary).Style(apptheme.FontSize(14), s.TextColor(color))
		})
		actions()
	})
}

func (v *View) rootCAs(theme nui.Theme, proxy *settingservice.ProxyConfig) {
	state := &v.proxy
	muted := func() s.Color { return theme.Get().Muted }
	summary := func() string {
		v.observe()
		if count := len(proxy.RootCAPaths); count > 0 {
			return locales.SettingsRootCasCount(strconv.Itoa(count))
		}
		return locales.SettingsNoRootCas()
	}
	collapsibleHead(theme, locales.SettingsSectionRootCas, summary, muted, state.rootsOpen, func() {
		anchor := nui.Button(theme, locales.CommonAdd, func() nui.ButtonOptions {
			return nui.ButtonOptions{Variant: nui.Outline, Color: nui.Neutral, Leading: lucide.Plus(), Trailing: lucide.ChevronDown(), AccessibleLabel: locales.SettingsAddRootCaAction()}
		})
		widgets.DropdownMenu(theme, anchor, nil, func() []nui.MenuItem {
			return []nui.MenuItem{
				{ID: "files", Label: locales.SettingsSelectFiles(), Icon: lucide.FolderOpen(), OnSelect: func() { v.pickRoots(proxy) }},
				{ID: "manual", Label: locales.SettingsAddPathManually(), Icon: lucide.Pencil(), OnSelect: func() { proxy.RootCAPaths = append(proxy.RootCAPaths, ""); state.rootsOpen.Set(true); v.syncDirty() }},
			}
		}, func() nui.MenuOptions {
			return nui.MenuOptions{Label: locales.SettingsAddRootCaAction(), Placement: nui.Set(nui.BottomEnd)}
		})
	})
	ui.Show(state.rootsOpen, func() {
		ui.DynamicOn(func() int { v.observe(); return len(proxy.RootCAPaths) }, func(count int) {
			if count == 0 {
				ui.Text(locales.SettingsNoRootCasDesc).Style(apptheme.FontSize(14), s.TextColor(muted), s.Width(s.Fill))
				return
			}
			for i := range count {
				number := strconv.Itoa(i + 1)
				ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
					ui.Box().Style(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
						v.fileInput(theme, "root-"+number, &proxy.RootCAPaths[i], func() nui.InputOptions {
							label := locales.SettingsRootCaPathPlaceholder()
							return nui.InputOptions{Label: label + " " + number, Placeholder: label}
						}, nil, func() FilePicker {
							return certificatePicker(locales.SettingsSelectRootCaFile(), locales.SettingsSelectRootCaFileMessage())
						})
					})
					removeButton(theme, locales.SettingsRemoveRootCa, number, func() {
						proxy.RootCAPaths = slices.Delete(slices.Clone(proxy.RootCAPaths), i, i+1)
						v.syncDirty()
					})
				})
			}
		})
	})
}

func removeButton(theme nui.Theme, label func() string, number string, run func()) {
	nui.Button(theme, "", func() nui.ButtonOptions {
		return nui.ButtonOptions{Variant: nui.Ghost, Color: nui.Neutral, Size: nui.SM, Square: true, Leading: lucide.Trash(), AccessibleLabel: label() + " " + number}
	}).OnClick(run)
}

func (v *View) pickRoots(proxy *settingservice.ProxyConfig) {
	pick, revision := v.Host.PickFiles, v.pickerRevision
	picker := certificatePicker(locales.SettingsSelectRootCaFiles(), locales.SettingsSelectRootCaFilesMessage())
	run(v, "pick-roots", func() ([]string, error) { return pick(picker) }, func(paths []string, err error) {
		if revision != v.pickerRevision || v.committing || v.Data.Settings.Draft == nil || v.Data.Settings.Draft.ProxyConfig != proxy {
			return
		}
		if err != nil {
			v.Notifier.Error(locales.SettingsErrorSelectCertificateFile(err.Error()))
			return
		}
		defer v.syncDirty()
		existing := map[string]bool{}
		for _, path := range proxy.RootCAPaths {
			if trimmed := strings.TrimSpace(path); trimmed != "" {
				existing[trimmed] = true
			}
		}
		for _, path := range paths {
			if trimmed := strings.TrimSpace(path); trimmed != "" && !existing[trimmed] {
				proxy.RootCAPaths = append(proxy.RootCAPaths, trimmed)
				existing[trimmed] = true
				v.proxy.rootsOpen.Set(true)
			}
		}
	})
}

func certificateWarning(cert *settingservice.ClientCertConfig) string {
	if !cert.Enabled {
		return ""
	}
	var missing []string
	if strings.TrimSpace(cert.Hostname) == "" {
		missing = append(missing, locales.SettingsClientCertTargetHost())
	}
	if strings.TrimSpace(cert.CertPath) == "" {
		missing = append(missing, locales.SettingsClientCertFile())
	}
	if strings.TrimSpace(cert.KeyPath) == "" {
		missing = append(missing, locales.SettingsClientKeyFile())
	}
	if len(missing) == 0 {
		return ""
	}
	return locales.SettingsClientCertMissingFields(strings.Join(missing, locales.SettingsFieldSeparator()))
}

func (v *View) clientCerts(theme nui.Theme, proxy *settingservice.ProxyConfig) {
	open := v.proxy.certsOpen
	incomplete := ui.NewMemo(func() bool {
		v.observe()
		for i := range proxy.ClientCerts {
			if certificateWarning(&proxy.ClientCerts[i]) != "" {
				return true
			}
		}
		return false
	})
	summary := func() string {
		v.observe()
		count := len(proxy.ClientCerts)
		if count == 0 {
			return locales.SettingsNoClientCerts()
		}
		if incomplete.Get() {
			return locales.SettingsClientCertsIncomplete(strconv.Itoa(count))
		}
		return locales.SettingsClientCertsCount(strconv.Itoa(count))
	}
	color := func() s.Color {
		if incomplete.Get() {
			return theme.Get().Warning
		}
		return theme.Get().Muted
	}
	collapsibleHead(theme, locales.SettingsSectionClientCerts, summary, color, open, func() {
		nui.Button(theme, locales.SettingsAddClientCert, nui.ButtonOptions{Variant: nui.Outline, Color: nui.Neutral, Leading: lucide.Plus()}).OnClick(func() {
			proxy.ClientCerts = append(proxy.ClientCerts, settingservice.ClientCertConfig{Enabled: true})
			open.Set(true)
			v.syncDirty()
		})
	})
	ui.Show(open, func() {
		ui.DynamicOn(func() int { v.observe(); return len(proxy.ClientCerts) }, func(count int) {
			if count == 0 {
				ui.Text(locales.SettingsNoClientCertsDesc).Style(apptheme.FontSize(14), s.TextColor(func() s.Color { return theme.Get().Muted }), s.Width(s.Fill))
				return
			}
			for i := range count {
				v.clientCert(theme, proxy, i)
			}
		})
	})
}

func (v *View) clientCert(theme nui.Theme, proxy *settingservice.ProxyConfig, i int) {
	cert := &proxy.ClientCerts[i]
	number := strconv.Itoa(i + 1)
	nui.Card(theme, nui.CardOptions{Decoration: nui.Decoration{Slots: nui.Slots{nui.Body: s.Of(s.Padding(10), s.Gap(8))}}}, func() {
		title := func() string {
			v.observe()
			if name := strings.TrimSpace(cert.Hostname); name != "" {
				return name
			}
			return locales.SettingsClientCertNewTitle(number)
		}
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			on := bind(v, &cert.Enabled)
			nui.Switch(theme, on, nui.SwitchOptions{}).Label(title)
			ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(2)).Children(func() {
				ui.Text(title).Style(s.SingleLine(true), apptheme.FontSize(14), s.TextColor(func() s.Color { return theme.Get().Text }))
				ui.Text(func() string {
					if on.Get() {
						return locales.CommonEnabled()
					}
					return locales.CommonDisabled()
				}).Style(apptheme.FontSize(12), s.TextColor(func() s.Color { return theme.Get().Muted }))
			})
			removeButton(theme, locales.SettingsRemoveClientCert, number, func() {
				proxy.ClientCerts = slices.Delete(slices.Clone(proxy.ClientCerts), i, i+1)
				v.syncDirty()
			})
		})
		nui.FormField(theme, func() nui.FormFieldOptions {
			return nui.FormFieldOptions{Label: locales.SettingsClientCertTargetHost(), Help: locales.SettingsClientCertTargetHostHint()}
		}, func(field nui.Theme) {
			nui.Input(field, bind(v, &cert.Hostname), func() nui.InputOptions {
				return nui.InputOptions{Label: locales.SettingsClientCertTargetHost() + " " + number, Placeholder: locales.SettingsClientCertTargetHostPlaceholder()}
			}).Style(s.Width(s.Fill))
		})
		nui.FormField(theme, func() nui.FormFieldOptions { return nui.FormFieldOptions{Label: locales.SettingsClientCertFile()} }, func(field nui.Theme) {
			v.fileInput(field, "client-cert-"+number, &cert.CertPath, func() nui.InputOptions {
				return nui.InputOptions{Label: locales.SettingsClientCertFile() + " " + number, Placeholder: locales.SettingsClientCertPathPlaceholder()}
			}, nil, func() FilePicker {
				return certificatePicker(locales.SettingsSelectClientCertFile(), locales.SettingsSelectClientCertFileMessage())
			})
		})
		nui.FormField(theme, func() nui.FormFieldOptions { return nui.FormFieldOptions{Label: locales.SettingsClientKeyFile()} }, func(field nui.Theme) {
			v.fileInput(field, "client-key-"+number, &cert.KeyPath, func() nui.InputOptions {
				return nui.InputOptions{Label: locales.SettingsClientKeyFile() + " " + number, Placeholder: locales.SettingsClientKeyPathPlaceholder()}
			}, nil, func() FilePicker {
				return keyPicker(locales.SettingsSelectClientKeyFile(), locales.SettingsSelectClientKeyFileMessage())
			})
		})
		warning := ui.NewMemo(func() string { v.observe(); return certificateWarning(cert) })
		ui.Show(func() bool { return warning.Get() != "" }, func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
				ink := s.TextColor(func() s.Color { return theme.Get().Warning })
				ui.Icon(lucide.Info()).Style(s.Width(14), s.Height(14), s.NoShrink(true), ink)
				ui.Text(warning).Style(apptheme.FontSize(12), ink, s.Grow(1), s.MinWidth(0))
			})
		})
	}).Style(s.Width(s.Fill))
}

func (v *View) proxyPage(theme nui.Theme, draft *settingservice.Settings) {
	proxy := draft.ProxyConfig
	v.section(theme, locales.SettingsSectionConnection, false, nil, func() {
		v.upstream(theme, proxy)
		row(theme, locales.SettingsProcessAttributionLabel, nil, func() {
			nui.Switch(theme, bind(v, &draft.ProcessAttributionConfig.Enabled), nui.SwitchOptions{}).Label(locales.SettingsProcessAttributionLabel)
		})
	})
	v.certificateSection(theme, proxy)
	v.section(theme, locales.SettingsSectionUpstreamTls, false, nil, func() {
		v.rootCAs(theme, proxy)
		v.clientCerts(theme, proxy)
	})
}
