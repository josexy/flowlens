package editor

import (
	"context"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/logic"
	"github.com/josexy/flowlens/internal/desktop/runtime"
	apptheme "github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	proxyservice "github.com/josexy/flowlens/internal/services/proxy_service"
	"github.com/josexy/flowlens/locales"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

const consolePreviewLength = 240

// consoleRowHeight matches the shared compact table at the default font size.
const consoleRowHeight = 28

// File names 1.0.5 suggested for the console and for one entry.
const (
	consoleFilename      = "flowlens-python-console.log"
	consoleEntryFilename = "flowlens-python-console-entry.log"
)

// Console columns, with 1.0.5's starting widths and bounds. Output takes
// the room the others leave.
const (
	consoleColumnTime   = "time"
	consoleColumnType   = "type"
	consoleColumnSource = "source"
	consoleColumnOutput = "output"
)

// consoleColumnIDs are the console's columns in the order columns
// gives them.
var consoleColumnIDs = []string{consoleColumnTime, consoleColumnType, consoleColumnSource, consoleColumnOutput}

func (v *consoleView) columns(theme nui.Theme) []nui.TableColumn[logic.PluginLogEntry] {
	columns := []nui.TableColumn[logic.PluginLogEntry]{
		{ID: consoleColumnTime, Title: locales.WorkspaceHttpRequestConsoleColumnTime(), Width: 152, MinWidth: 120, MaxWidth: 360},
		{ID: consoleColumnType, Title: locales.WorkspaceHttpRequestConsoleColumnType(), Width: 96, MinWidth: 80, MaxWidth: 260},
		{ID: consoleColumnSource, Title: locales.WorkspaceHttpRequestConsoleColumnSource(), Width: 120, MinWidth: 96, MaxWidth: 420},
		{ID: consoleColumnOutput, Title: locales.WorkspaceHttpRequestConsoleColumnOutput(), MinWidth: 240, MaxWidth: 900},
	}
	for index := range columns {
		columns[index].Cell = func(entry logic.PluginLogEntry) {
			v.cellBuilds++
			v.cell(theme, &entry, index)
		}
	}
	return columns
}

type consoleView struct {
	editor       *Editor
	key          string
	state        *logic.HTTPEditorState
	layout       *ui.Signal[ui.TableLayout]
	rows         *ui.ListElement[logic.PluginLogEntry, string]
	cellBuilds   int
	detail       *logic.PluginLogEntry
	open, saving *ui.Signal[bool]
	wrap         widgets.DetailWrap
	view         *widgets.CodeView
}

func newConsoleView(e *Editor, key string, state *logic.HTTPEditorState) *consoleView {
	return &consoleView{editor: e, key: key, state: state, view: widgets.NewCodeView("plaintext", true),
		open: ui.NewSignal(false), saving: ui.NewSignal(false), layout: ui.NewSignalFunc(ui.TableLayout{}, ui.TableLayout.Equal)}
}

func (v *consoleView) observe() {
	v.editor.Data.Workspace.ObserveTab(v.key)
	v.editor.Data.Workspace.ObserveDraft(v.key)
}

func consoleSource(entry *logic.PluginLogEntry) string {
	switch {
	case entry.PluginID == logic.CurrentRequestScriptPluginID:
		return locales.WorkspaceHttpRequestConsoleCurrentScript()
	case strings.TrimSpace(entry.PluginName) != "":
		return strings.TrimSpace(entry.PluginName)
	case entry.PluginID != "":
		return entry.PluginID
	default:
		return locales.WorkspaceHttpRequestConsoleUnknownPlugin()
	}
}

func consoleLevelLabel(level string) string {
	switch logic.PythonLogLevelKey(level) {
	case "debug":
		return locales.WorkspaceHttpRequestConsoleLevelDebug()
	case "warning":
		return locales.WorkspaceHttpRequestConsoleLevelWarning()
	case "error":
		return locales.WorkspaceHttpRequestConsoleLevelError()
	default:
		return locales.WorkspaceHttpRequestConsoleLevelInfo()
	}
}

func consoleStreamLabel(stream string) string {
	if logic.PythonLogStreamKey(stream) == "stderr" {
		return locales.WorkspaceHttpRequestConsoleTypeStderr()
	}
	return locales.WorkspaceHttpRequestConsoleTypeStdout()
}

func consoleStreamIcon(stream string) *ui.SVG {
	if logic.PythonLogStreamKey(stream) == "stderr" {
		return lucide.TriangleAlert()
	}
	return lucide.Terminal()
}

// consoleTone returns the badge color of a tone, as 1.0.5's tone classes:
// neutral, the accent, warning and error.
func consoleTone(tone string) nui.Color {
	switch tone {
	case logic.PythonToneError:
		return nui.Error
	case logic.PythonToneWarning:
		return nui.Warning
	case logic.PythonToneNeutral:
		return nui.Neutral
	default:
		return nui.Primary
	}
}

// consolePill is an entry's level, or its stream and level, in a round
// pill of its tone.
func consolePill(theme nui.Theme, entry *logic.PluginLogEntry, label string, icon *ui.SVG) ui.Element {
	return nui.Badge(theme, label, nui.BadgeOptions{
		Color: consoleTone(logic.PythonLogTone(entry.Stream, entry.Level)), Variant: nui.Soft, Size: nui.SM, Leading: icon,
		Decoration: nui.Decoration{Slots: nui.Slots{nui.Root: s.Radius(999)}},
	}).Style(s.MinWidth(0))
}

func (v *consoleView) allText() string {
	return logic.PythonConsoleText(v.state.ScriptConsoleEntries, consoleSource)
}

func (v *consoleView) save(filename, text string) {
	deps := v.editor.Host.Inspect
	if deps.PickSavePath == nil || deps.SaveBody == nil || v.saving.Peek() || text == "" {
		return
	}
	v.saving.Set(true)
	runtime.Run(deps.Runtime.Jobs, "editor:console-save:"+v.key, func(context.Context) (struct{}, error) {
		path, err := deps.PickSavePath(filename)
		if err != nil || strings.TrimSpace(path) == "" {
			return struct{}{}, err
		}
		return struct{}{}, deps.SaveBody(proxyservice.SaveBodyToFileRequest{Path: path, Body: text, ContentType: "text/plain; charset=utf-8"})
	}, func(_ struct{}, err error) {
		v.saving.Set(false)
		if err != nil {
			v.editor.Notifier.Error(locales.WorkspaceHttpRequestConsoleSaveFailed(err.Error()))
		}
	})
}

// clear empties the console and closes the entry detail.
func (v *consoleView) clear() {
	v.closeDetail()
	v.editor.Data.Workspace.ClearScriptConsole(v.key)
}

// closeGoneDetail closes the detail of an entry no longer in the console, as
// after Clear or a new send.
func (v *consoleView) closeGoneDetail(entries []logic.PluginLogEntry) {
	if v.detail == nil {
		return
	}
	for index := range entries {
		if entries[index].EventID == v.detail.EventID && entries[index].ExecutionID == v.detail.ExecutionID {
			return
		}
	}
	v.closeDetail()
}

func (v *consoleView) closeDetail() {
	v.open.Set(false)
	v.detail = nil
	if v.view.Text() != "" {
		v.view = widgets.NewCodeView("plaintext", true)
	}
}

func (v *consoleView) build(theme nui.Theme) {
	entries := func() []logic.PluginLogEntry { v.observe(); return v.state.ScriptConsoleEntries }
	empty := func() bool { return len(entries()) == 0 }
	running := func() bool { v.observe(); return v.state.IsSending }
	ui.WatchFunc(entries, func(current, _ []logic.PluginLogEntry) { v.closeGoneDetail(current) }, nil)
	ui.Column().Key("console").Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0)).Children(func() {
		widgets.PaneToolbar(func() {
			v.status(theme, running, func() int { return len(entries()) })
		}, func() {
			iconAction(theme, "copy-all", lucide.Copy(), locales.WorkspaceHttpRequestConsoleCopyAll, empty, func() { v.editor.copy(v.allText(), locales.WorkspaceHttpRequestConsoleCopied()) })
			iconAction(theme, "save-all", lucide.Download(), locales.WorkspaceHttpRequestConsoleSave, func() bool { return empty() || v.saving.Get() }, func() { v.save(consoleFilename, v.allText()) })
			iconAction(theme, "clear", lucide.Trash(), locales.WorkspaceHttpRequestConsoleClear, empty, v.clear)
		})
		ui.Show(empty, func() {
			ui.Dynamic(func() {
				title := locales.WorkspaceHttpRequestConsoleEmpty()
				if running() {
					title = locales.WorkspaceHttpRequestConsoleWaitingOutput()
				}
				emptyPane(theme, lucide.Terminal(), title, "")
			})
		}, func() {
			widgets.PaneContent(func() {
				ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.BorderWidth(1), s.BorderColor(func() s.Color { return theme.Get().Border })).Children(func() {
					ui.Dynamic(func() {
						id := func(entry logic.PluginLogEntry) string { return strconv.FormatUint(entry.EventID, 10) }
						table := widgets.ActionTable(theme, entries, id, v.columns(theme), func() nui.TableOptions {
							return nui.TableOptions{Label: locales.WorkspaceHttpRequestConsole(), Columns: v.layout}
						}, func(key string) {
							for _, entry := range v.state.ScriptConsoleEntries {
								if id(entry) == key {
									v.detail = &entry
									v.view.SetText(entry.Message)
									v.open.Set(true)
									return
								}
							}
						})
						v.rows = table.Rows.FollowEnd()
						ui.OnCleanup(func() {
							if v.rows == table.Rows {
								v.rows = nil
							}
						})
					})
				})
			})
		})
	})
	v.detailDialog(theme)
}

func (v *consoleView) status(theme nui.Theme, running func() bool, count func() int) {
	ui.Row().Style(s.MinWidth(0), s.Align(s.Center), s.Gap(8)).Children(func() {
		// Scope the repeating animation to the running operation. Incoming
		// batches can change the count without restarting the pulse.
		ui.Show(func() bool { return running() && !theme.Get().Motion.Disabled }, func() {
			ease := ui.CubicBezier(.4, 0, .6, 1)
			pulse := ui.Keyframes([]ui.Keyframe{{At: 0, Value: 1}, {At: time.Second, Value: .5, Ease: ease}, {At: 2 * time.Second, Value: 1, Ease: ease}}, ui.KeyframeOptions{Repeat: ui.RepeatForever, NonMotion: true})
			ui.Box().Style(s.Width(8), s.Height(8), s.NoShrink(true), s.Radius(4), s.Background(func() s.Color { return theme.Get().Primary }), s.Opacity(pulse.Get)).Role(ui.RoleNone)
		}, func() {
			ui.Box().Style(s.Width(8), s.Height(8), s.NoShrink(true), s.Radius(4), s.Background(func() s.Color {
				if running() {
					return theme.Get().Primary
				}
				return theme.Get().Muted
			})).Role(ui.RoleNone)
		})
		ui.Text(func() string {
			if running() {
				return locales.WorkspaceHttpRequestConsoleRunning()
			}
			return locales.WorkspaceHttpRequestConsoleEntries(strconv.Itoa(count()))
		}).Style(s.SingleLine(true), s.Shrink(1), s.MinWidth(0), apptheme.FontSize(14), s.TextColor(func() s.Color { return theme.Get().Muted }))
	})
}

// cell builds a console row's column on one line within the shared table row.
func (v *consoleView) cell(theme nui.Theme, entry *logic.PluginLogEntry, col int) {
	ui.Row().Style(s.Width(s.Fill), s.MinWidth(0), s.Align(s.Center), s.Gap(6)).Children(func() {
		switch consoleColumnIDs[col] {
		case consoleColumnTime:
			ui.Text(logic.FormatUnixMicrosLocal(entry.Timestamp)).Style(s.SingleLine(true), s.MinWidth(0), apptheme.FontSize(14), s.FontFeatures("tnum"), s.TextColor(func() s.Color { return theme.Get().Toned }))
		case consoleColumnType:
			ui.Icon(consoleStreamIcon(entry.Stream)).Style(s.Width(14), s.Height(14), s.NoShrink(true), s.TextColor(func() s.Color { return theme.Get().Text })).Label(consoleStreamLabel(entry.Stream))
			consolePill(theme, entry, consoleLevelLabel(entry.Level), nil)
		case consoleColumnSource:
			ui.Text(consoleSource(entry)).Style(s.SingleLine(true), s.MinWidth(0), apptheme.FontSize(14), s.TextColor(func() s.Color { return theme.Get().Toned }))
		default:
			ui.Text(logic.PythonLogPreview(entry.Message, consolePreviewLength)).Style(s.SingleLine(true), s.Shrink(1), s.MinWidth(0), apptheme.FontSize(14), s.TextColor(func() s.Color { return theme.Get().Text }))
			if count := logic.PythonLogLineCount(entry.Message); count > 1 {
				ui.Text(locales.WorkspaceHttpRequestConsoleLines(strconv.Itoa(count))).Style(s.SingleLine(true), s.NoShrink(true), apptheme.FontSize(12), s.TextColor(func() s.Color { return theme.Get().Muted }))
			}
		}
	})
}

// detailDialog shows an entry as 1.0.5 did: its time, a pill of its stream
// and level, and its source, above its message.
func (v *consoleView) detailDialog(theme nui.Theme) {
	ui.Watch(v.open.Get, func(on, was bool) {
		if !on && was {
			v.closeDetail()
		}
	})
	widgets.DetailDialog(theme, v.open, func() widgets.DetailDialogOptions {
		v.open.Get()
		entry := v.detail
		if entry == nil {
			return widgets.DetailDialogOptions{Title: locales.WorkspaceHttpRequestConsoleEntryDetail(), Wrap: &v.wrap}
		}
		return widgets.DetailDialogOptions{
			Title: locales.WorkspaceHttpRequestConsoleEntryDetail(),
			Header: func(palette nui.Theme) {
				ui.Dynamic(func() {
					ui.Text(logic.FormatUnixMicrosLocal(entry.Timestamp)).Style(s.NoShrink(true), apptheme.FontSize(14), s.FontWeight(500), s.TextColor(func() s.Color { return palette.Get().Toned }))
					consolePill(palette, entry, consoleStreamLabel(entry.Stream)+" · "+consoleLevelLabel(entry.Level), consoleStreamIcon(entry.Stream)).Style(s.NoShrink(true))
					ui.Text(consoleSource(entry)).Style(s.SingleLine(true), s.MinWidth(0), apptheme.FontSize(14), s.TextColor(func() s.Color { return palette.Get().Muted }))
				})
			},
			Actions: []widgets.DetailAction{
				v.wrap.Action(locales.WorkspaceHttpRequestConsoleWrap()),
				{Key: "copy", Icon: lucide.Copy(), Label: locales.WorkspaceHttpRequestConsoleCopyEntry(), Run: func() {
					v.editor.copy(entry.Message, locales.WorkspaceHttpRequestConsoleEntryCopied())
				}},
				{Key: "save", Icon: lucide.Download(), Label: locales.WorkspaceHttpRequestConsoleSaveEntry(), Disabled: v.saving.Get(), Run: func() { v.save(consoleEntryFilename, entry.Message) }},
			},
			Wrap: &v.wrap,
			Content: func(palette nui.Theme) {
				view := v.view
				ui.Watch(v.wrap.On, func(on, _ bool) { view.SetWordWrap(on) })
				c := ui.Current()
				view.BuildUnframed(func() ui.Font { return ui.Font{Family: palette.Get().Font, Size: apptheme.TextSize(c, 14)} })
			},
		}
	})
}
