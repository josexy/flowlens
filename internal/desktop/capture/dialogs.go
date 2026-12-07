package capture

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/runtime"
	"github.com/josexy/flowlens/internal/desktop/store"
	apptheme "github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	proxyservice "github.com/josexy/flowlens/internal/services/proxy_service"
	settingservice "github.com/josexy/flowlens/internal/services/setting_service"
	"github.com/josexy/flowlens/locales"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

const (
	maxResendCount  = 1000
	maxAliasLength  = 120
	jobResendPrefix = "capture:resend:"
)

type hostFilterRow struct {
	id    int
	value string
}

type hostFilterDialog struct {
	open             bool
	include, exclude []hostFilterRow
	nextID           int
	// focusID is the row added last, whose input takes the focus.
	focusID int
}

func (d *hostFilterDialog) rows(values []string) []hostFilterRow {
	rows := make([]hostFilterRow, len(values))
	for index, value := range values {
		d.nextID++
		rows[index] = hostFilterRow{id: d.nextID, value: value}
	}
	return rows
}

func (d *hostFilterDialog) show(config *settingservice.ProxyConfig) {
	d.include, d.exclude, d.focusID = d.rows(config.IncludeHosts), d.rows(config.ExcludeHosts), 0
	d.open = true
}

func (d *hostFilterDialog) add(rows *[]hostFilterRow) {
	d.nextID++
	d.focusID = d.nextID
	*rows = append(*rows, hostFilterRow{id: d.nextID})
}

func normalizeHostRows(rows []hostFilterRow) []string {
	values := make([]string, 0, len(rows))
	for _, row := range rows {
		if value := strings.TrimSpace(row.value); value != "" {
			values = append(values, value)
		}
	}
	return values
}

func (d *hostFilterDialog) section(c *ui.Context, theme nui.Theme, key, title string, rows *[]hostFilterRow, saving bool) {
	ui.Column(c.Key(key)).FillWidth().Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Margin(0, 0, 8, 0).Children(func() {
			ui.Text(c, title).Bold().FontSize(apptheme.TextSize(c, 14)).TextColor(theme.Highlighted)
			ui.Text(c, strconv.Itoa(len(*rows))).SingleLine().FontSize(apptheme.TextSize(c, 14)).FontWeight(500).TextColor(theme.Muted).Background(theme.Elevated).PaddingX(6).MinWidth(18).MinHeight(18).Radius(9)
			ui.Box(c).Grow(1)
			add := nui.Button(c.Key(key+"-add"), theme, locales.CommonAdd(), nui.ButtonOptions{Color: nui.Neutral, Variant: nui.Outline, Leading: lucide.Plus(), Disabled: saving}).DimDisabled(false)
			if !saving {
				add.OnClick(func() { d.add(rows) })
			}
		})
		if len(*rows) == 0 {
			return
		}
		ui.Scroll(c.Key("rows")).FillWidth().MinHeight(0).MaxHeight(220).Border(1, theme.Border).Radius(8).Background(theme.Elevated).Children(func() {
			ui.Column(c).FillWidth().Gap(8).Padding(10).Children(func() {
				for index := range *rows {
					row := &(*rows)[index]
					id := row.id
					ui.Row(c.Key(id)).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Box(c).Grow(1).Basis(0).MinWidth(0).Children(func() {
							options := nui.InputOptions{
								Label: title, Placeholder: locales.SettingsHostFilterPlaceholder(), Disabled: saving,
								OnSubmit: func(string) { d.add(rows) },
							}
							if id == d.focusID {
								options.Style = widgets.AutoFocus()
							}
							nui.Input(c, theme, &row.value, options).DimDisabled(false)
						})
						remove := nui.Button(c.Key("remove"), theme, "", nui.ButtonOptions{Variant: nui.Ghost, Color: nui.Neutral, Square: true, Leading: lucide.Trash(), AccessibleLabel: locales.SettingsRemoveDomainFilter(), Disabled: saving}).DimDisabled(false)
						if !saving {
							remove.OnClick(func() { removeHostRow(rows, id) })
						}
					})
				}
			})
		})
	})
}

func removeHostRow(rows *[]hostFilterRow, id int) {
	next := make([]hostFilterRow, 0, len(*rows))
	for _, row := range *rows {
		if row.id != id {
			next = append(next, row)
		}
	}
	*rows = next
}

func (d *hostFilterDialog) build(c *ui.Context, theme nui.Theme, w *Workspace, _ *settingservice.ProxyConfig) {
	if !d.open {
		return
	}
	w.Dispatcher.NoteModal()
	saving := w.toolbar.applying
	nui.ModalWithOptions(c.Key("host-filter-modal"), theme, &d.open, nui.ModalOptions{
		Title: locales.ToolbarHostFilterTitle(), Dismissible: nui.Set(!saving), Close: &nui.ButtonOptions{Disabled: saving},
		Footer: func(c *ui.Context, palette nui.Theme) {
			ui.Row(c).FillWidth().Justify(ui.End).Gap(8).Children(func() {
				cancel := nui.Button(c.Key("host-cancel"), palette, locales.CommonCancel(), nui.ButtonOptions{Color: nui.Neutral, Variant: nui.Outline, Disabled: saving}).DimDisabled(false)
				if !saving {
					cancel.OnClick(func() { d.open = false })
				}
				save := nui.Button(c.Key("host-save"), palette, locales.CommonSave(), nui.ButtonOptions{Leading: lucide.Save(), Loading: saving, Disabled: saving}).DimDisabled(false)
				if !saving {
					save.OnClick(func() {
						include, exclude := normalizeHostRows(d.include), normalizeHostRows(d.exclude)
						w.updateProxy(func(target *settingservice.ProxyConfig) {
							target.IncludeHosts, target.ExcludeHosts = include, exclude
						}, func(error) { d.open = false })
					})
				}
			})
		},
	}, func(palette nui.Theme) {
		ui.Column(c).FillWidth().Gap(18).Children(func() {
			d.section(c, palette, "include", locales.SettingsIncludeHosts(), &d.include, saving)
			d.section(c, palette, "exclude", locales.SettingsExcludeHosts(), &d.exclude, saving)
		})
	})
}

type aliasDialog struct {
	open       bool
	saving     bool
	draft      string
	historyKey string // Empty targets the live capture; otherwise a saved key.
}

// ShowAliasDialog asks for a name for the current session.
func (w *Workspace) ShowAliasDialog() {
	if !w.alias.saving {
		w.alias = aliasDialog{open: true, draft: w.Data.Proxy.Status.CaptureAlias}
	}
}

func (w *Workspace) showHistoryAliasDialog(key string) {
	if w.alias.saving || w.clearingHistory {
		return
	}
	if metadata := w.Data.History.MetadataFor(key); metadata != nil {
		w.alias = aliasDialog{open: true, draft: metadata.Alias, historyKey: key}
	}
}

func (d *aliasDialog) save(w *Workspace) {
	if !d.open || d.saving {
		return
	}
	alias := strings.TrimSpace(d.draft)
	historyKey := d.historyKey
	d.saving = true
	finish := func(err error) {
		d.saving = false
		if err != nil {
			if historyKey == "" {
				w.Notifier.Error(locales.CaptureAliasSaveFailed(err.Error()))
			} else {
				w.Notifier.Error(locales.HistoryRenameFailed(err.Error()))
			}
			return
		}
		d.open = false
		switch {
		case historyKey != "" && alias == "":
			w.Notifier.Success(locales.HistoryRenameCleared())
		case historyKey != "":
			w.Notifier.Success(locales.HistoryRenameSaved())
		case alias == "":
			w.Notifier.Success(locales.CaptureAliasCleared())
		default:
			w.Notifier.Success(locales.CaptureAliasSaved())
		}
	}
	if historyKey == "" {
		w.Data.Proxy.UpdateHistoryAlias(alias, finish)
		return
	}
	w.Data.History.Rename(historyKey, alias, func(metadata *proxyservice.HistoryMetadata, err error) {
		if err == nil && w.Data.Workspace != nil && w.Data.History.MetadataFor(historyKey) != nil {
			w.Data.Workspace.UpdateHistoryTabTitle(historyKey, historyTabTitle(metadata))
		}
		finish(err)
	})
}

func (d *aliasDialog) build(c *ui.Context, theme nui.Theme, w *Workspace) {
	if !d.open {
		return
	}
	w.Dispatcher.NoteModal()
	saving := d.saving
	title, placeholder := locales.CaptureRename(), locales.CaptureAliasPlaceholder()
	if d.historyKey != "" {
		title, placeholder = locales.HistoryRename(), locales.HistoryRenamePlaceholder()
	}
	nui.ModalWithOptions(c.Key("alias-modal"), theme, &d.open, nui.ModalOptions{
		Title: title, Dismissible: nui.Set(!saving), Close: &nui.ButtonOptions{Disabled: saving},
		Footer: func(c *ui.Context, palette nui.Theme) {
			ui.Row(c).FillWidth().Justify(ui.End).Gap(8).Children(func() {
				cancel := nui.Button(c.Key("alias-cancel"), palette, locales.CommonCancel(), nui.ButtonOptions{Color: nui.Neutral, Variant: nui.Outline, Disabled: saving}).DimDisabled(false)
				if !saving {
					cancel.OnClick(func() { d.open = false })
				}
				save := nui.Button(c.Key("alias-save"), palette, locales.CommonSave(), nui.ButtonOptions{Leading: lucide.Save(), Loading: saving, Disabled: saving}).DimDisabled(false)
				if !saving {
					save.OnClick(func() { d.save(w) })
				}
			})
		},
	}, func(palette nui.Theme) {
		nui.Input(c.Key("alias-input"), palette, &d.draft, nui.InputOptions{
			Label: title, Placeholder: placeholder, MaxLength: maxAliasLength, Disabled: saving,
			OnSubmit: func(string) { d.save(w) }, Style: widgets.AutoFocus(),
		}).DimDisabled(false)
	})
}

// CanSaveCapture reports whether the current capture can be saved now.
func (w *Workspace) CanSaveCapture() bool {
	return w.Data.Traffic.Statistics.Total > 0 && !w.Data.Proxy.Restarting
}

// SaveCapture saves the current capture to history and starts a new session.
func (w *Workspace) SaveCapture() {
	if w.CanSaveCapture() {
		w.restartCapture(true, locales.CaptureRestartSavedSuccess())
	}
}

func (w *Workspace) restartCapture(saveCurrent bool, success string) {
	w.Data.Proxy.RestartCapture(saveCurrent, func(err error) {
		if err != nil {
			w.Notifier.Error(locales.CaptureRestartFailed(err.Error()))
			return
		}
		if saveCurrent && w.Data.History != nil {
			w.Data.History.LoadList()
		}
		w.Data.Workbench.SelectCaptureItem(store.CaptureItemLive)
		w.Notifier.Success(success)
	})
}

// Restart begins a new capture session, asking what to do with existing
// records.
func (w *Workspace) Restart() {
	if w.Data.Traffic.Statistics.Total == 0 {
		w.restartCapture(false, locales.CaptureRestartSuccess())
		return
	}
	w.Confirm.Ask(widgets.ConfirmRequest{
		Title: locales.CaptureRestart(), Message: locales.CaptureRestartConfirm(),
		Confirm:     widgets.ConfirmAction{Label: locales.CaptureRestartSave(), Run: func() { w.restartCapture(true, locales.CaptureRestartSavedSuccess()) }},
		Secondary:   &widgets.ConfirmAction{Label: locales.CaptureRestartDiscard(), Color: nui.Error, Run: func() { w.restartCapture(false, locales.CaptureRestartDiscardedSuccess()) }},
		CancelLabel: locales.CommonCancel(),
	})
}

// resendDialog sends one request repeatedly.
type resendDialog struct {
	open, sending, cancelled bool
	entryID                  uint64
	sequence                 uint64
	cancel                   context.CancelFunc

	count, delay, interval                nui.Optional[float64]
	countState, delayState, intervalState nui.NumberState
	useProxy                              bool
	upstream                              string
}

func validResendCount(value nui.Optional[float64]) bool {
	return value.Set && value.Value == float64(int(value.Value)) && value.Value >= 1 && value.Value <= maxResendCount
}

func (d *resendDialog) show(entryID uint64) {
	if d.sending {
		return
	}
	*d = resendDialog{
		open: true, entryID: entryID, sequence: d.sequence, useProxy: true,
		count: nui.Set[float64](3), delay: nui.Set[float64](0), interval: nui.Set[float64](1000),
	}
}

func (d *resendDialog) stop() {
	if d.cancel != nil {
		d.cancel()
	}
}

func (d *resendDialog) config() proxyservice.ResendConfig {
	config := proxyservice.ResendConfig{
		Count: int(d.count.Value), DelayMs: int64(d.delay.Value), IntervalMs: int64(d.interval.Value), UseProxy: d.useProxy,
	}
	if !d.useProxy {
		config.UpstreamProxy = d.upstream
	}
	return config
}

func (d *resendDialog) start(t *Table) {
	if d.sending || !validResendCount(d.count) || t.deps.Resend == nil {
		return
	}
	config := d.config()
	id := d.entryID
	ctx, cancel := context.WithCancel(context.Background())
	d.sending, d.cancelled, d.cancel = true, false, cancel
	d.sequence++
	runtime.Run(t.deps.Runtime.Jobs, jobResendPrefix+strconv.FormatUint(d.sequence, 10), func(context.Context) (proxyservice.ResendResult, error) {
		return t.deps.Resend(ctx, id, config)
	}, func(result proxyservice.ResendResult, err error) {
		cancel()
		d.sending, d.cancel = false, nil
		switch {
		case errors.Is(err, context.Canceled):
			d.cancelled = d.open
		case err != nil:
			t.deps.Notifier.Error(locales.ResendModalError(err.Error()))
		default:
			t.deps.Notifier.Success(locales.ResendModalSuccess(strconv.Itoa(result.Failed), strconv.Itoa(result.Success)))
			d.open = false
		}
	})
}

// quick sends a request with a fixed configuration, reporting the result
// without the dialog.
func (d *resendDialog) quick(t *Table, id uint64, config proxyservice.ResendConfig) {
	d.sequence++
	runtime.Run(t.deps.Runtime.Jobs, jobResendPrefix+strconv.FormatUint(d.sequence, 10), func(ctx context.Context) (proxyservice.ResendResult, error) {
		return t.deps.Resend(ctx, id, config)
	}, func(result proxyservice.ResendResult, err error) {
		if err != nil {
			t.deps.Notifier.Error(locales.ResendModalError(err.Error()))
			return
		}
		t.deps.Notifier.Success(locales.ResendModalSuccess(strconv.Itoa(result.Failed), strconv.Itoa(result.Success)))
	})
}

func (d *resendDialog) numberRow(c *ui.Context, theme nui.Theme, key, label string, value *nui.Optional[float64], state *nui.NumberState, options nui.InputNumberOptions) {
	ui.Row(c.Key(key)).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
		ui.Text(c, label).Width(120).Shrink(0).FontSize(apptheme.TextSize(c, 14)).TextColor(theme.Toned)
		ui.Box(c).Grow(1).Basis(0).MinWidth(0).Children(func() {
			options.InputOptions = nui.InputOptions{Label: label, Disabled: d.sending}
			options.Orientation = nui.Vertical
			options.AllowInvalid = true
			nui.InputNumber(c, theme, value, state, options)
		})
	})
}

func (d *resendDialog) build(c *ui.Context, theme nui.Theme, t *Table) {
	if !d.open {
		return
	}
	sending := d.sending
	wasOpen := d.open
	valid := validResendCount(d.count)
	nui.ModalWithOptions(c.Key("resend-modal"), theme, &d.open, nui.ModalOptions{
		Title: locales.ResendModalTitle(), Dismissible: nui.Set(!sending), CloseButton: nui.Set(!sending),
		Footer: func(c *ui.Context, palette nui.Theme) {
			ui.Row(c).FillWidth().Justify(ui.End).Gap(8).Children(func() {
				cancel := nui.Button(c.Key("resend-cancel"), palette, locales.CommonCancel(), nui.ButtonOptions{Color: nui.Neutral, Variant: nui.Outline, Disabled: sending})
				if !sending {
					cancel.OnClick(func() { d.open = false })
				}
				if sending {
					nui.Button(c.Key("resend-stop"), palette, locales.CommonStop(), nui.ButtonOptions{Color: nui.Error, Leading: lucide.Square()}).OnClick(d.stop)
					return
				}
				confirm := nui.Button(c.Key("resend-confirm"), palette, locales.ResendModalConfirm(), nui.ButtonOptions{Disabled: !valid})
				if valid {
					confirm.OnClick(func() { d.start(t) })
				}
			})
		},
	}, func(palette nui.Theme) {
		ui.Column(c).FillWidth().Gap(12).Children(func() {
			d.numberRow(c, palette, "count", locales.ResendModalCount(), &d.count, &d.countState, nui.InputNumberOptions{Min: nui.Set[float64](1), Max: nui.Set[float64](maxResendCount), Step: 1})
			d.numberRow(c, palette, "delay", locales.ResendModalDelay(), &d.delay, &d.delayState, nui.InputNumberOptions{Min: nui.Set[float64](0), Step: 100})
			d.numberRow(c, palette, "interval", locales.ResendModalInterval(), &d.interval, &d.intervalState, nui.InputNumberOptions{Min: nui.Set[float64](0), Step: 100})
			ui.Row(c.Key("use-proxy")).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
				ui.Text(c, locales.ResendModalUseProxy()).Width(120).Shrink(0).FontSize(apptheme.TextSize(c, 14)).TextColor(palette.Toned)
				nui.Switch(c, palette, &d.useProxy, nui.SwitchOptions{Label: locales.ResendModalUseProxy(), Disabled: sending})
			})
			if !d.useProxy {
				ui.Row(c.Key("upstream")).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
					ui.Text(c, locales.ResendModalUpstreamProxy()).Width(120).Shrink(0).FontSize(apptheme.TextSize(c, 14)).TextColor(palette.Toned)
					ui.Box(c).Grow(1).Basis(0).MinWidth(0).Children(func() {
						nui.Input(c, palette, &d.upstream, nui.InputOptions{Label: locales.ResendModalUpstreamProxy(), Placeholder: locales.CommonProxyUrlPlaceholder(), Disabled: sending})
					})
				})
			}
			if d.cancelled {
				nui.Alert(c, palette, nui.AlertOptions{Title: locales.ResendModalCancelled(), Color: nui.Neutral, Variant: nui.Subtle, Icon: lucide.CircleStop()})
			}
		})
	})
	if wasOpen && !d.open && sending {
		d.stop()
	}
}
