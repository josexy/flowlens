package capture

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"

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
	open             *ui.Signal[bool]
	version          *ui.Signal[int]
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
	d.open.Set(true)
}

func (d *hostFilterDialog) add(rows *[]hostFilterRow) {
	d.nextID++
	d.focusID = d.nextID
	*rows = append(slices.Clone(*rows), hostFilterRow{id: d.nextID})
	d.version.Set(d.version.Peek() + 1)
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

func (d *hostFilterDialog) section(theme nui.Theme, title func() string, rows *[]hostFilterRow, saving func() bool) {
	ids := ui.NewMemoFunc(func() []int {
		d.version.Get()
		keys := make([]int, len(*rows))
		for i, row := range *rows {
			keys[i] = row.id
		}
		return keys
	}, slices.Equal[[]int])
	ui.Column().Style(s.Width(s.Fill)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.Margin(0, 0, 8, 0)).Children(func() {
			ui.Text(title).Style(s.FontWeight(700), apptheme.FontSize(14), s.TextColor(func() s.Color { return theme.Get().Highlighted }))
			ui.Text(func() string { return strconv.Itoa(len(ids.Get())) }).Style(s.SingleLine(true), apptheme.FontSize(14), s.FontWeight(500), s.TextColor(func() s.Color { return theme.Get().Muted }), s.Background(func() s.Color { return theme.Get().Elevated }), s.Padding(0, 6), s.MinWidth(18), s.MinHeight(18), s.Radius(9))
			ui.Box().Style(s.Grow(1))
			nui.Button(theme, locales.CommonAdd, func() nui.ButtonOptions {
				return nui.ButtonOptions{Color: nui.Neutral, Variant: nui.Outline, Leading: lucide.Plus(), Disabled: saving()}
			}).OnClick(func() { d.add(rows) })
		})
		ui.Show(func() bool { return len(ids.Get()) > 0 }, func() {
			ui.ScrollView().Style(s.Width(s.Fill), s.MinHeight(0), s.MaxHeight(220), s.BorderWidth(1), s.BorderColor(func() s.Color { return theme.Get().Border }), s.Radius(8), s.Background(func() s.Color { return theme.Get().Elevated })).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(8), s.Padding(10)).Children(func() {
					ui.For(ids, func(id int) int { return id }, func(id int) {
						find := func() *hostFilterRow {
							for i := range *rows {
								if (*rows)[i].id == id {
									return &(*rows)[i]
								}
							}
							return nil
						}
						value := widgets.EditValue(func() string {
							d.version.Get()
							if row := find(); row != nil {
								return row.value
							}
							return ""
						}, func(next string) {
							if row := find(); row != nil {
								row.value = next
							}
						})
						ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
							ui.Box().Style(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
								input := nui.Input(theme, value, func() nui.InputOptions {
									return nui.InputOptions{
										Label: title(), Placeholder: locales.SettingsHostFilterPlaceholder(), Disabled: saving(),
										OnSubmit: func(string) {
											if !saving() {
												d.add(rows)
											}
										},
									}
								})
								input.DimDisabled(false)
								if id == d.focusID {
									input.AutoFocus()
								}
							})
							nui.Button(theme, "", func() nui.ButtonOptions {
								return nui.ButtonOptions{Variant: nui.Ghost, Color: nui.Neutral, Square: true, Leading: lucide.Trash(), AccessibleLabel: locales.SettingsRemoveDomainFilter(), Disabled: saving()}
							}).OnClick(func() { removeHostRow(rows, id); d.version.Set(d.version.Peek() + 1) })
						})
					})
				})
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

func saveDialog(theme nui.Theme, open *ui.Signal[bool], title func() string, saving func() bool, save func(), content func(nui.Theme)) {
	nui.Modal(theme, open, func() nui.ModalOptions {
		return nui.ModalOptions{Title: title(), Dismissible: nui.Set(!saving()), Close: &nui.ButtonOptions{Disabled: saving()},
			Footer: func(palette nui.Theme) {
				ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
					nui.Button(palette, locales.CommonCancel, func() nui.ButtonOptions {
						return nui.ButtonOptions{Color: nui.Neutral, Variant: nui.Outline, Disabled: saving()}
					}).DimDisabled(false).OnClick(func() { open.Set(false) })
					nui.Button(palette, locales.CommonSave, func() nui.ButtonOptions {
						return nui.ButtonOptions{Leading: lucide.Save(), Loading: saving(), Disabled: saving()}
					}).OnClick(save)
				})
			}}
	}, content)
}

func (d *hostFilterDialog) build(theme nui.Theme, w *Workspace) {
	d.open = ui.NewSignal(false)
	d.version = ui.NewSignal(0)
	saving := w.toolbar.applying.Get
	saveDialog(theme, d.open, locales.ToolbarHostFilterTitle, saving, func() {
		include, exclude := normalizeHostRows(d.include), normalizeHostRows(d.exclude)
		w.updateProxy(func(target *settingservice.ProxyConfig) { target.IncludeHosts, target.ExcludeHosts = include, exclude }, func(err error) {
			if err == nil {
				d.open.Set(false)
			}
		})
	}, func(palette nui.Theme) {
		w.Dispatcher.NoteModal()
		ui.Column().Style(s.Width(s.Fill), s.Gap(18)).Children(func() {
			d.section(palette, locales.SettingsIncludeHosts, &d.include, saving)
			d.section(palette, locales.SettingsExcludeHosts, &d.exclude, saving)
		})
	})
}

type aliasDialog struct {
	open, saving *ui.Signal[bool]
	draft        *ui.Signal[string]
	historyKey   string
}

func newAliasDialog() aliasDialog {
	return aliasDialog{open: ui.NewSignal(false), saving: ui.NewSignal(false), draft: ui.NewSignal("")}
}

func (d *aliasDialog) show(key, value string) {
	if d.saving.Peek() {
		return
	}
	d.historyKey = key
	d.draft.Set(value)
	d.open.Set(true)
}

func (w *Workspace) ShowAliasDialog() {
	w.alias.show("", w.Data.Proxy.Status.CaptureAlias)
}

func (w *Workspace) showHistoryAliasDialog(key string) {
	if w.clearingHistory.Peek() {
		return
	}
	if metadata := w.Data.History.MetadataFor(key); metadata != nil {
		w.alias.show(key, metadata.Alias)
	}
}

func (d *aliasDialog) save(w *Workspace) {
	if !d.open.Peek() || d.saving.Peek() {
		return
	}
	alias := strings.TrimSpace(d.draft.Peek())
	historyKey := d.historyKey
	d.saving.Set(true)
	finish := func(err error) {
		d.saving.Set(false)
		if err != nil {
			if historyKey == "" {
				w.Notifier.Error(locales.CaptureAliasSaveFailed(err.Error()))
			} else {
				w.Notifier.Error(locales.HistoryRenameFailed(err.Error()))
			}
			return
		}
		d.open.Set(false)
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

func (d *aliasDialog) build(theme nui.Theme, w *Workspace) {
	title := func() string {
		d.open.Get()
		if d.historyKey != "" {
			return locales.HistoryRename()
		}
		return locales.CaptureRename()
	}
	saveDialog(theme, d.open, title, d.saving.Get, func() { d.save(w) }, func(palette nui.Theme) {
		w.Dispatcher.NoteModal()
		nui.Input(palette, d.draft, func() nui.InputOptions {
			placeholder := locales.CaptureAliasPlaceholder()
			if d.historyKey != "" {
				placeholder = locales.HistoryRenamePlaceholder()
			}
			return nui.InputOptions{Label: title(), Placeholder: placeholder, MaxLength: maxAliasLength, Disabled: d.saving.Get(), OnSubmit: func(string) { d.save(w) }}
		}).DimDisabled(false).AutoFocus()
	})
}

// CanSaveCapture reports whether the current capture can be saved now.
func (w *Workspace) CanSaveCapture() bool {
	w.Data.Traffic.ObserveStatistics()
	w.Data.Proxy.Observe()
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
	open, sending, cancelled *ui.Signal[bool]
	entryID, sequence        uint64
	cancel                   context.CancelFunc
	count, delay, interval   *ui.Signal[nui.Optional[float64]]
	useProxy                 *ui.Signal[bool]
	upstream                 *ui.Signal[string]
}

func newResendDialog() resendDialog {
	return resendDialog{open: ui.NewSignal(false), sending: ui.NewSignal(false), cancelled: ui.NewSignal(false), useProxy: ui.NewSignal(true), upstream: ui.NewSignal(""),
		count: ui.NewSignal(nui.Set[float64](3)), delay: ui.NewSignal(nui.Set[float64](0)), interval: ui.NewSignal(nui.Set[float64](1000))}
}

func (d *resendDialog) reset() {
	d.stop()
	d.sequence++
	d.entryID = 0
	d.sending.Set(false)
	d.open.Set(false)
}

func validResendCount(value nui.Optional[float64]) bool {
	return value.Set && value.Value == float64(int(value.Value)) && value.Value >= 1 && value.Value <= maxResendCount
}

func (d *resendDialog) show(entryID uint64) {
	if d.sending.Peek() {
		return
	}
	d.entryID = entryID
	d.count.Set(nui.Set[float64](3))
	d.delay.Set(nui.Set[float64](0))
	d.interval.Set(nui.Set[float64](1000))
	d.cancelled.Set(false)
	d.useProxy.Set(true)
	d.upstream.Set("")
	d.open.Set(true)
}

func (d *resendDialog) stop() {
	if d.cancel != nil {
		d.cancel()
	}
}

func (d *resendDialog) config() proxyservice.ResendConfig {
	config := proxyservice.ResendConfig{
		Count: int(d.count.Peek().Value), DelayMs: int64(d.delay.Peek().Value), IntervalMs: int64(d.interval.Peek().Value), UseProxy: d.useProxy.Peek(),
	}
	if !d.useProxy.Peek() {
		config.UpstreamProxy = d.upstream.Peek()
	}
	return config
}

func (d *resendDialog) start(t *Table) {
	if d.sending.Peek() || !validResendCount(d.count.Peek()) || t.deps.Resend == nil || t.rowIndex(d.entryID) < 0 {
		return
	}
	config := d.config()
	id := d.entryID
	ctx, cancel := context.WithCancel(context.Background())
	d.sending.Set(true)
	d.cancelled.Set(false)
	d.cancel = cancel
	d.sequence++
	sequence := d.sequence
	resend := t.deps.Resend
	runtime.Run(t.deps.Runtime.Jobs, jobResendPrefix+strconv.FormatUint(d.sequence, 10), func(context.Context) (proxyservice.ResendResult, error) {
		return resend(ctx, id, config)
	}, func(result proxyservice.ResendResult, err error) {
		cancel()
		if sequence != d.sequence {
			return
		}
		d.sending.Set(false)
		d.cancel = nil
		switch {
		case errors.Is(err, context.Canceled):
			d.cancelled.Set(d.open.Peek())
		case err != nil:
			t.deps.Notifier.Error(locales.ResendModalError(err.Error()))
		default:
			t.deps.Notifier.Success(locales.ResendModalSuccess(strconv.Itoa(result.Failed), strconv.Itoa(result.Success)))
			d.open.Set(false)
		}
	})
}

// quick sends a request with a fixed configuration, reporting the result
// without the dialog.
func (d *resendDialog) quick(t *Table, id uint64, config proxyservice.ResendConfig) {
	d.sequence++
	resend := t.deps.Resend
	runtime.Run(t.deps.Runtime.Jobs, jobResendPrefix+strconv.FormatUint(d.sequence, 10), func(ctx context.Context) (proxyservice.ResendResult, error) {
		return resend(ctx, id, config)
	}, func(result proxyservice.ResendResult, err error) {
		if err != nil {
			t.deps.Notifier.Error(locales.ResendModalError(err.Error()))
			return
		}
		t.deps.Notifier.Success(locales.ResendModalSuccess(strconv.Itoa(result.Failed), strconv.Itoa(result.Success)))
	})
}

func (d *resendDialog) build(theme nui.Theme, t *Table) {
	nui.Modal(theme, d.open, func() nui.ModalOptions {
		return nui.ModalOptions{Title: locales.ResendModalTitle(), Dismissible: nui.Set(!d.sending.Get()), CloseButton: nui.Set(!d.sending.Get()),
			Footer: func(palette nui.Theme) {
				ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
					nui.Button(palette, locales.CommonCancel, func() nui.ButtonOptions {
						return nui.ButtonOptions{Color: nui.Neutral, Variant: nui.Outline, Disabled: d.sending.Get()}
					}).OnClick(func() { d.open.Set(false) })
					ui.Show(d.sending.Get, func() {
						nui.Button(palette, locales.CommonStop, nui.ButtonOptions{Color: nui.Error, Leading: lucide.Square()}).OnClick(d.stop)
					}, func() {
						nui.Button(palette, locales.ResendModalConfirm, func() nui.ButtonOptions { return nui.ButtonOptions{Disabled: !validResendCount(d.count.Get())} }).OnClick(func() { d.start(t) })
					})
				})
			}}
	}, func(palette nui.Theme) {
		if t.deps.Dispatcher != nil {
			t.deps.Dispatcher.NoteModal()
		}
		field := func(label func() string, control func()) {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
				ui.Text(label).Style(s.Width(120), s.NoShrink(true), apptheme.FontSize(14), s.TextColor(func() s.Color { return palette.Get().Toned }))
				ui.Box().Style(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(control)
			})
		}
		number := func(label func() string, value *ui.Signal[nui.Optional[float64]], options nui.InputNumberOptions) {
			field(label, func() {
				nui.InputNumber(palette, value, func() nui.InputNumberOptions {
					o := options
					o.InputOptions = nui.InputOptions{Label: label(), Disabled: d.sending.Get()}
					o.Orientation = nui.Vertical
					o.AllowInvalid = true
					return o
				})
			})
		}
		ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
			number(locales.ResendModalCount, d.count, nui.InputNumberOptions{Min: nui.Set[float64](1), Max: nui.Set[float64](maxResendCount), Step: 1})
			number(locales.ResendModalDelay, d.delay, nui.InputNumberOptions{Min: nui.Set[float64](0), Step: 100})
			number(locales.ResendModalInterval, d.interval, nui.InputNumberOptions{Min: nui.Set[float64](0), Step: 100})
			field(locales.ResendModalUseProxy, func() {
				nui.Switch(palette, d.useProxy, func() nui.SwitchOptions {
					return nui.SwitchOptions{Label: locales.ResendModalUseProxy(), Disabled: d.sending.Get()}
				})
			})
			ui.Show(func() bool { return !d.useProxy.Get() }, func() {
				field(locales.ResendModalUpstreamProxy, func() {
					nui.Input(palette, d.upstream, func() nui.InputOptions {
						return nui.InputOptions{Label: locales.ResendModalUpstreamProxy(), Placeholder: locales.CommonProxyUrlPlaceholder(), Disabled: d.sending.Get()}
					})
				})
			})
			ui.Show(d.cancelled.Get, func() {
				nui.Alert(palette, func() nui.AlertOptions {
					return nui.AlertOptions{Title: locales.ResendModalCancelled(), Color: nui.Neutral, Variant: nui.Subtle, Icon: lucide.CircleStop()}
				})
			})
		})
	})
}
