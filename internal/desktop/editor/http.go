package editor

import (
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/logic"
	"github.com/josexy/flowlens/internal/desktop/pythonapi"
	"github.com/josexy/flowlens/internal/desktop/shortcuts"
	apptheme "github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	"github.com/josexy/flowlens/locales"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

const defaultEditorSplit float32 = 50

var requestMethods = []string{"GET", "POST", "PUT", "DELETE", "PATCH", "HEAD", "OPTIONS"}

// httpPane shows one HTTP Request Editor tab.
type httpPane struct {
	editor *Editor
	key    string
	tab    *logic.WorkspaceTab
	state  *logic.HTTPEditorState
	requestRows
	formData  formDataView
	bodyGuard int

	body, script         *widgets.CodeView
	bodyText, scriptText string

	split                             *ui.Signal[float32]
	restoreProxy, seenMethod, seenURL string

	response *responseView
}

func bodyLanguage(bodyType string) string {
	switch bodyType {
	case logic.BodyTypeJSON:
		return "json"
	case logic.BodyTypeXML:
		return "xml"
	default:
		return "plaintext"
	}
}

func newHTTPPane(e *Editor, tab *logic.WorkspaceTab) *httpPane {
	state := tab.HTTP
	p := &httpPane{editor: e, key: tab.Key, tab: tab, state: state, split: ui.NewSignal(defaultEditorSplit), seenMethod: state.Method, seenURL: state.URL}
	p.doc, p.tabKey = e.Data.Workspace, tab.Key
	p.formData.rows = &p.requestRows
	p.initQuery(&state.URL, &state.Params)
	p.seenURL = state.URL
	p.body = widgets.NewCodeView(bodyLanguage(state.RequestBodyType), false)
	p.body.State().OnInput = e.Dispatcher.EditorInput
	p.body.SetText(state.RequestBodyText)
	p.bodyText = state.RequestBodyText
	p.body.OnChange = func(text string) {
		p.bodyText, state.RequestBodyText = text, text
		p.commit()
	}
	p.script = widgets.NewCodeView("python", false)
	p.script.State().OnInput = e.Dispatcher.EditorInput
	p.script.SetText(state.InlineScriptSource)
	p.scriptText = state.InlineScriptSource
	p.script.OnChange = func(text string) {
		p.scriptText, state.InlineScriptSource = text, text
		p.commit()
	}
	pythonapi.Attach(p.script)
	p.response = newResponseView(e, tab.Key, state)
	return p
}

func (p *httpPane) busy() bool { p.activity(); return p.state.IsSending || p.state.IsStreaming }

func (p *httpPane) syncState() {
	state := p.state
	p.syncQuery(&state.URL, &state.Params)
	if state.Method != p.seenMethod || state.URL != p.seenURL {
		p.seenMethod, p.seenURL = state.Method, state.URL
		state.Headers = logic.SynchronizeRequestRouteHeaders(state.Headers, logic.RequestProtocol(state.Settings.Protocol), state.URL)
		p.editor.Data.Workspace.UpdateRequestTabTitle(p.key, state.URL)
	}
	p.syncCookies(&state.Headers)
	if state.RequestBodyText != p.bodyText {
		p.bodyText = state.RequestBodyText
		p.body.SetText(state.RequestBodyText)
	}
	if state.InlineScriptSource != p.scriptText {
		p.scriptText = state.InlineScriptSource
		p.script.SetText(state.InlineScriptSource)
	}
	p.body.SetLanguage(bodyLanguage(state.RequestBodyType))
}

func (p *httpPane) send() {
	if problem := p.editor.Data.Workspace.SendTab(p.key, p.editor.pythonEnabled()); problem != "" {
		p.editor.Notifier.Error(problem)
	}
}

func (p *httpPane) stop() { p.editor.Data.Workspace.StopTab(p.key) }

func (p *httpPane) declareShortcuts() {
	workspace := p.editor.Data.Workspace
	p.editor.Dispatcher.Handle(shortcuts.Handler{
		CommandID: shortcuts.RequestEditorSend,
		When:      func() bool { return workspace.ActiveKey == p.key && !p.busy() },
		Run:       p.send,
	})
}

func (p *httpPane) build(theme nui.Theme) {
	p.declareShortcuts()
	ui.Watch(p.observe, func(_, _ uint64) { p.syncState() })
	ui.Watch(p.busy, func(busy, _ bool) { p.script.SetReadOnly(busy) })
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0), s.Background(func() s.Color { return theme.Get().Background })).Children(func() {
		p.requestLine(theme)
		nui.Splitter(theme, p.split, nui.SplitterOptions{Percent: true, Min: nui.Set[float32](30), Max: nui.Set[float32](82)},
			func() { p.requestPanel(theme) },
			func() { p.response.build(theme) },
		).Style(s.Width(s.Fill), s.Height(s.Fill))
	})
}

func (p *httpPane) requestLine(theme nui.Theme) {
	state := p.state
	requestLine(theme, "request-line", func() {
		urlField{
			url: bindField(&p.requestRows, &state.URL), label: locales.WorkspaceHttpRequestUrlPlaceholder,
			method: func() { widgets.MethodSelect(theme, bindField(&p.requestRows, &state.Method), requestMethods, nil) },
			mitm:   func() bool { p.observe(); return state.Settings.ProxyMode == logic.ProxyModeMITM },
			toggleMITM: func() {
				state.Settings.ProxyMode = logic.ToggleMITMProxyMode(state.Settings.ProxyMode, &p.restoreProxy)
				p.commit()
			},
			submit: func(string) {
				if !p.busy() {
					p.send()
				}
			},
		}.build(theme)
		p.pluginsSwitch(theme)
		p.primaryButton(theme)
	})
}

func (p *httpPane) pluginsSwitch(theme nui.Theme) {
	state := p.state
	enabled := func() bool { p.observe(); return p.editor.pythonEnabled() }
	on := bindField(&p.requestRows, &state.PluginsEnabled)
	tooltip := func() string {
		if !enabled() {
			return locales.WorkspaceHttpRequestPluginsGlobalDisabled()
		}
		if on.Get() {
			return locales.WorkspaceHttpRequestPluginsEnabled()
		}
		return locales.WorkspaceHttpRequestPluginsBypassed()
	}
	box := widgets.RequestLineBox(theme).Key("plugins").Style(s.Gap(8), s.Padding(0, 10))
	box.Children(func() {
		ui.Icon(lucide.FileCode()).Style(s.Width(16), s.Height(16), s.NoShrink(true), s.TextColor(func() s.Color {
			t := theme.Get()
			if enabled() && on.Get() {
				return t.Primary
			}
			return t.Muted
		}))
		nui.Switch(theme, on, func() nui.SwitchOptions { return nui.SwitchOptions{Disabled: !enabled() || p.busy(), Size: nui.SM} }).Label(locales.WorkspaceHttpRequestPluginsToggle)
	})
	nui.Tooltip(theme, box, tooltip, nui.TooltipOptions{})
}

func (p *httpPane) primaryButton(theme nui.Theme) {
	primaryAction(theme, func() lineAction {
		p.activity()
		label, tooltip, icon, color := locales.WorkspaceHttpRequestSend(), locales.WorkspaceHttpRequestSendRequest(), lucide.Send(), nui.Primary
		run := p.send
		var kbds []string
		switch {
		case p.state.IsStreaming:
			label, tooltip, icon, color, run = locales.CommonStop(), locales.WorkspaceHttpRequestStopStream(), lucide.Square(), nui.Error, p.stop
		case p.state.IsSending:
			label, tooltip, icon, color, run = locales.CommonStop(), locales.WorkspaceHttpRequestStopRequest(), lucide.Square(), nui.Error, p.stop
		default:
			kbds = p.editor.kbds(shortcuts.RequestEditorSend)
		}
		return lineAction{label, tooltip, icon, color, kbds, run}
	})
}

func (p *httpPane) requestPanel(theme nui.Theme) {
	state := p.state
	ui.Column().Key("request-panel").Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0)).Children(func() {
		selected := p.activePane(&state.ActiveRequestTab)
		tabs := func() []nui.TabItem {
			p.observe()
			queryCount := logic.CountRequestQueryRows(state.Params)
			cookieCount := logic.CountRequestCookieRows(state.Headers)
			script := nui.TabItem{ID: logic.RequestTabScript, Label: locales.WorkspaceHttpRequestInlineScript()}
			if state.InlineScriptEnabled {
				script.Icon = lucide.CircleCheck()
			}
			items := []nui.TabItem{
				{ID: logic.RequestTabHeaders, Label: locales.DetailRequestHeaders() + "(" + strconv.Itoa(enabledRowCount(state.Headers)) + ")"},
				{ID: logic.RequestTabQuery, Label: locales.DetailQuery() + "(" + strconv.Itoa(queryCount) + ")"},
				{ID: logic.RequestTabCookies, Label: locales.DetailCookies() + "(" + strconv.Itoa(cookieCount) + ")"},
				{ID: logic.RequestTabBody, Label: locales.DetailRequestBody()},
				script,
				{ID: logic.RequestTabSettings, Label: locales.WorkspaceHttpRequestSettings()},
			}
			return items
		}
		widgets.TabStrip(theme, selected, tabs, widgets.TabStripOptions{Label: locales.DetailRequestHeaders, PaddingX: 10})
		ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
			ui.DynamicOn(selected.Get, func(tab string) {
				switch tab {
				case logic.RequestTabQuery:
					p.editor.queryPane(theme, &p.requestRows, &state.Params)
				case logic.RequestTabCookies:
					p.editor.cookiesPane(theme, &p.requestRows, &state.Headers)
				case logic.RequestTabBody:
					p.bodyPane(theme)
				case logic.RequestTabScript:
					p.scriptPane(theme)
				case logic.RequestTabSettings:
					p.settingsPane(theme)
				default:
					p.editor.headersPane(theme, &p.requestRows, &state.Headers, func() logic.RequestProtocol { return logic.RequestProtocol(state.Settings.Protocol) })
				}
			})
		})
	})
}

func (p *httpPane) bodyPane(theme nui.Theme) {
	state := p.state
	options := func() []nui.Option[string] {
		return []nui.Option[string]{
			{Value: logic.BodyTypeNone, Label: locales.WorkspaceHttpRequestBodyTypeNone()},
			{Value: logic.BodyTypeJSON, Label: locales.WorkspaceHttpRequestBodyTypeJson()},
			{Value: logic.BodyTypeText, Label: locales.WorkspaceHttpRequestBodyTypeText()},
			{Value: logic.BodyTypeXML, Label: locales.WorkspaceHttpRequestBodyTypeXml()},
			{Value: logic.BodyTypeFile, Label: locales.WorkspaceHttpRequestBodyTypeFile()},
			{Value: logic.BodyTypeFormData, Label: locales.WorkspaceHttpRequestBodyTypeFormData()},
			{Value: logic.BodyTypeURLEncoded, Label: locales.WorkspaceHttpRequestBodyTypeUrlencoded()},
		}
	}
	kind := bindField(&p.requestRows, &state.RequestBodyType)
	isText := func() bool {
		switch kind.Get() {
		case logic.BodyTypeJSON, logic.BodyTypeText, logic.BodyTypeXML:
			return true
		}
		return false
	}
	widgets.PaneToolbar(func() {
		paneSelect(theme, locales.WorkspaceHttpRequestBodyType, kind, options)
	}, func() {
		ui.Show(isText, func() { widgets.WordWrapButton(theme, p.body) })
		ui.Show(func() bool { return kind.Get() == logic.BodyTypeFormData }, func() {
			iconAction(theme, "clear", lucide.Trash(), locales.WorkspaceHttpRequestFormDataClearAll, nil, func() {
				p.formData.guards = nil
				state.RequestBodyFormData = []logic.FormDataItem{logic.NewFormDataRow()}
				p.commit()
			})
			iconAction(theme, "add", lucide.Plus(), locales.WorkspaceHttpRequestFormDataAddRow, nil, func() {
				state.RequestBodyFormData = append(state.RequestBodyFormData, logic.NewFormDataRow())
				p.commit()
			})
		})
		ui.Show(func() bool { return kind.Get() == logic.BodyTypeURLEncoded }, func() {
			iconAction(theme, "clear", lucide.Trash(), locales.WorkspaceHttpRequestFormDataClearAll, nil, func() {
				state.RequestBodyURLEncoded = []logic.EditableRow{{Enabled: true}}
				p.commit()
			})
			iconAction(theme, "add", lucide.Plus(), locales.WorkspaceHttpRequestFormDataAddRow, nil, func() {
				state.RequestBodyURLEncoded = append(state.RequestBodyURLEncoded, logic.EditableRow{Enabled: true})
				p.commit()
			})
		})
	})
	ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
		ui.Show(isText, func() { widgets.PaneContent(func() { p.body.Build(theme, p.editor.Data.Settings.CodeFont) }) }, func() {
			ui.DynamicOn(kind.Get, func(v string) {
				switch v {
				case logic.BodyTypeFile:
					widgets.PaneContent(func() {
						p.editor.fileControl(theme, &p.requestRows, p.key+":body", &state.RequestBodyFile, &p.bodyGuard)
					})
				case logic.BodyTypeFormData:
					p.formData.build(theme, p.editor, p.key, &state.RequestBodyFormData)
				case logic.BodyTypeURLEncoded:
					p.editableRows(theme, &state.RequestBodyURLEncoded, rowsOptions{key: locales.WorkspaceHttpRequestFormDataNamePlaceholder, value: locales.WorkspaceHttpRequestFormDataValuePlaceholder})
				}
			})
		})
	})
}

func (p *httpPane) scriptPane(theme nui.Theme) {
	label := locales.WorkspaceHttpRequestInlineScriptEnable
	widgets.PaneToolbar(func() {
		ui.Text(label).Style(s.Shrink(1), s.MinWidth(0), s.SingleLine(true), apptheme.FontSize(14), s.TextColor(func() s.Color { return theme.Get().Muted }))
		nui.Switch(theme, bindField(&p.requestRows, &p.state.InlineScriptEnabled), func() nui.SwitchOptions { return nui.SwitchOptions{Disabled: p.busy(), Size: nui.SM} }).Label(label).Style(s.NoShrink(true))
	}, func() {
		if p.editor.Host.ShowPythonHelp != nil {
			iconAction(theme, "help", lucide.BookOpen(), locales.PythonPluginHelpTitle, nil, p.editor.Host.ShowPythonHelp)
		}
		widgets.WordWrapButton(theme, p.script)
	})
	widgets.PaneContent(func() { p.script.Build(theme, p.editor.Data.Settings.CodeFont) })
	ui.Show(func() bool { p.observe(); return !p.editor.pythonEnabled() }, func() { widgets.PaneWarning(theme, locales.WorkspaceHttpRequestInlineScriptRuntimeDisabled) })
}

func (p *httpPane) settingsPane(theme nui.Theme) {
	state := p.state
	settings := &state.Settings
	protocols := func() []nui.Option[string] {
		return []nui.Option[string]{
			{Value: string(logic.ProtocolAuto), Label: locales.WorkspaceHttpRequestProtocolAuto()},
			{Value: string(logic.ProtocolHTTP1), Label: "HTTP/1.1"},
			{Value: string(logic.ProtocolHTTP2), Label: "HTTP/2"},
		}
	}
	settingsContent(theme, locales.WorkspaceHttpRequestSettings, func() {
		protocol := bindField(&p.requestRows, &settings.Protocol, func() {
			state.Headers = logic.ConvertRequestRouteHeaders(state.Headers, logic.RequestProtocol(settings.Protocol), state.URL)
		})
		selectRow(theme, "protocol", locales.WorkspaceHttpRequestProtocol, protocol, protocols)
		p.proxySettings(theme, &settings.ProxyMode, &settings.CustomProxy)
		p.tlsSettings(theme, &settings.SkipVerifyTLS, &settings.TLSClientHelloID)
		settingRow(theme, "h2", locales.WorkspaceHttpRequestHttp2Fingerprint, func() {
			nui.Input(theme, bindField(&p.requestRows, &settings.HTTP2Fingerprint), func() nui.InputOptions {
				return nui.InputOptions{Label: locales.WorkspaceHttpRequestHttp2Fingerprint(), Size: nui.SM, Disabled: protocol.Get() == string(logic.ProtocolHTTP1)}
			}).Style(s.Width(s.Fill))
		})
		p.timeoutField(theme, &settings.TimeoutMs)
		numberField(&p.requestRows, theme, "redirects", locales.WorkspaceHttpRequestMaxRedirects, nil, &settings.MaxRedirects, 1, logic.NormalizeHTTPMaxRedirects)
	})
}

// formDataView edits Form Data rows.
type formDataView struct {
	rows   *requestRows
	guards map[string]int
}

func (v *formDataView) begin(id string) func() bool {
	if v.guards == nil {
		v.guards = map[string]int{}
	}
	v.guards[id]++
	seen := v.guards[id]
	return func() bool { return v.guards[id] == seen && v.rows.doc.FindTab(v.rows.tabKey) != nil }
}

func (v *formDataView) build(theme nui.Theme, e *Editor, key string, items *[]logic.FormDataItem) {
	if len(*items) == 0 {
		*items = []logic.FormDataItem{logic.NewFormDataRow()}
	}
	number := func(index int) string { return strconv.Itoa(index + 1) }
	widgets.PaneContent(func() {
		widgets.EditableGrid(theme, func() widgets.EditableGridOptions {
			v.rows.observe()
			return widgets.EditableGridOptions{Changed: func(int) { v.rows.commit() },
				Label: locales.WorkspaceHttpRequestBodyTypeFormData(), Rows: len(*items),
				RowKey:  func(i int) any { return (*items)[i].ID },
				Enabled: func(i int) *bool { return &(*items)[i].Enabled },
				Key:     func(i int) *string { return &(*items)[i].Name },
				Value: func(i int) *string {
					if (*items)[i].ItemType == logic.FormDataItemFile {
						return nil
					}
					return &(*items)[i].Value
				},
				EnabledLabel:     func(i int) string { return locales.WorkspaceHttpRequestFormDataColEnabled() + " " + number(i) },
				KeyLabel:         func(i int) string { return locales.WorkspaceHttpRequestFormDataNamePlaceholder() + " " + number(i) },
				ValueLabel:       func(i int) string { return locales.WorkspaceHttpRequestFormDataValuePlaceholder() + " " + number(i) },
				KeyPlaceholder:   locales.WorkspaceHttpRequestFormDataNamePlaceholder(),
				ValuePlaceholder: locales.WorkspaceHttpRequestFormDataValuePlaceholder(),
				Row: func(i int, row ui.Element) {
					id := (*items)[i].ID
					over := ui.NewSignal(false)
					row.OnFileDragOver(over.Set).OnFileDrop(func(paths []string) {
						over.Set(false)
						if indexOfFormRow(*items, id) >= 0 {
							e.useDroppedFile(key+":"+id, paths, v.begin(id), v.setFile(items, id))
						}
					}).Style(theme.Style(func(t nui.Tokens) s.Attr {
						return s.When(over, s.Background(t.Accented), s.BorderWidth(1), s.BorderColor(t.Primary))
					}))
				},
				ValueCell: func(i int) { v.fileCell(theme, e, key, items, i) },
				Actions:   func(i int) { v.rowMenu(theme, e, key, items, i) },
			}
		})
	})
}

// setFile returns how the row id takes a chosen file.
func (v *formDataView) setFile(items *[]logic.FormDataItem, id string) func(*logic.RequestFileValue) {
	return func(file *logic.RequestFileValue) {
		v.mutate(items, id, func(row *logic.FormDataItem) {
			row.File, row.ItemType, row.Value = file, logic.FormDataItemFile, ""
		})
	}
}

// fileCell is a file row's value: a chip naming the file, which picks one
// when clicked.
func (v *formDataView) fileCell(theme nui.Theme, e *Editor, key string, items *[]logic.FormDataItem, index int) {
	id := (*items)[index].ID
	file := func() *logic.RequestFileValue {
		v.rows.observe()
		if i := indexOfFormRow(*items, id); i >= 0 {
			return (*items)[i].File
		}
		return nil
	}
	chip := ui.ButtonBase().FocusRing(true).Style(s.Width(s.Fill), s.Height(28), s.Justify(s.Start), s.Gap(6), s.Padding(0, 10), s.BorderWidth(1), s.Radius(999),
		theme.Style(func(t nui.Tokens) s.Attr {
			color := t.Muted
			if file() != nil {
				color = t.Text
			}
			return s.Of(s.TextColor(color), s.BorderColor(t.Border))
		})).Label(func() string {
		return locales.WorkspaceHttpRequestFormDataRowMenuUpload() + " " + strconv.Itoa(index+1)
	})
	chip.OnClick(func() { e.pickFile(key+":"+id, v.begin(id), v.setFile(items, id)) })
	chip.Children(func() {
		ui.Icon(lucide.File()).Style(s.Width(16), s.Height(16), s.NoShrink(true))
		ui.Text(func() string {
			if f := file(); f != nil {
				return f.Name
			}
			return locales.WorkspaceHttpRequestFormDataFilePlaceholder()
		}).Style(s.SingleLine(true), s.Grow(1), s.Basis(0), s.MinWidth(0), apptheme.FontSize(14))
	})
	nui.Tooltip(theme, chip, func() string {
		if f := file(); f != nil {
			return f.Path
		}
		return ""
	}, nui.TooltipOptions{})
}

// rowMenu is a row's actions: text or file, upload, and delete.
func (v *formDataView) rowMenu(theme nui.Theme, e *Editor, key string, items *[]logic.FormDataItem, index int) {
	id := (*items)[index].ID
	number := strconv.Itoa(index + 1)
	anchor := nui.Button(theme, "", func() nui.ButtonOptions {
		return nui.ButtonOptions{Variant: nui.Ghost, Color: nui.Neutral, Size: nui.SM, Square: true, Leading: lucide.Ellipsis(), AccessibleLabel: locales.WorkspaceHttpRequestFormDataRowMenuActions() + " " + number}
	})
	widgets.DropdownMenu(theme, anchor, nil, func() []nui.MenuItem {
		return []nui.MenuItem{
			{ID: "text", Label: locales.WorkspaceHttpRequestFormDataRowMenuText(), OnSelect: func() {
				v.begin(id)
				v.mutate(items, id, func(row *logic.FormDataItem) { row.ItemType, row.File = logic.FormDataItemText, nil })
			}},
			{ID: "file", Label: locales.WorkspaceHttpRequestFormDataRowMenuFile(), OnSelect: func() {
				v.mutate(items, id, func(row *logic.FormDataItem) { row.ItemType, row.Value = logic.FormDataItemFile, "" })
			}},
			{ID: "upload", Label: locales.WorkspaceHttpRequestFormDataRowMenuUpload(), OnSelect: func() { e.pickFile(key+":"+id, v.begin(id), v.setFile(items, id)) }},
			{ID: "delete", Label: locales.WorkspaceHttpRequestFormDataRowMenuDelete(), OnSelect: func() {
				v.begin(id)
				if position := indexOfFormRow(*items, id); position >= 0 {
					defer v.rows.commit()
					if len(*items) <= 1 {
						*items = []logic.FormDataItem{logic.NewFormDataRow()}
						return
					}
					next := make([]logic.FormDataItem, 0, len(*items)-1)
					next = append(next, (*items)[:position]...)
					*items = append(next, (*items)[position+1:]...)
				}
			}},
		}
	}, func() nui.MenuOptions {
		return nui.MenuOptions{Label: locales.WorkspaceHttpRequestFormDataRowMenuActions()}
	})
}

func (v *formDataView) mutate(items *[]logic.FormDataItem, id string, change func(*logic.FormDataItem)) {
	if position := indexOfFormRow(*items, id); position >= 0 {
		defer v.rows.commit()
		change(&(*items)[position])
	}
}

func indexOfFormRow(items []logic.FormDataItem, id string) int {
	for position := range items {
		if items[position].ID == id {
			return position
		}
	}
	return -1
}
