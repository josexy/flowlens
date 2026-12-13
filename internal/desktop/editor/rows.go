package editor

import (
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/logic"
	"github.com/josexy/flowlens/internal/desktop/store"
	apptheme "github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	"github.com/josexy/flowlens/locales"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

type rowsOptions struct {
	key, value func() string
	protocol   func() logic.RequestProtocol
	commit     func()
}

// editableRows uses the shared cell commit, undo and cancel paths.
func (r *requestRows) editableRows(theme nui.Theme, rows *[]logic.EditableRow, options rowsOptions) {
	if len(*rows) == 0 {
		*rows = []logic.EditableRow{{Enabled: true}}
	}
	commit := options.commit
	if commit == nil {
		commit = r.commit
	}
	widgets.EditableRows(theme, func() widgets.EditableRowsOptions {
		r.observe()
		o := widgets.EditableRowsOptions{
			Rows: len(*rows), Enabled: func(i int) *bool { return &(*rows)[i].Enabled },
			Key: func(i int) *string { return &(*rows)[i].Key }, Value: func(i int) *string { return &(*rows)[i].Value },
			Remove:  func(i int) { *rows = removeEditableRow(*rows, i); commit() },
			Changed: func(int) { commit() },
		}
		if options.protocol != nil {
			protocol := options.protocol()
			o.ValidateName = func(name string) bool { return logic.IsValidRequestHeaderName(name, protocol) }
		}
		if options.key != nil {
			o.KeyPlaceholder = options.key()
			o.ValuePlaceholder = options.value()
		}
		return o
	})
}

func removeEditableRow(rows []logic.EditableRow, index int) []logic.EditableRow {
	if len(rows) <= 1 {
		return []logic.EditableRow{{Enabled: true}}
	}
	next := make([]logic.EditableRow, 0, len(rows)-1)
	next = append(next, rows[:index]...)
	return append(next, rows[index+1:]...)
}

func enabledRowCount(rows []logic.EditableRow) int {
	count := 0
	for _, row := range rows {
		if row.Enabled {
			count++
		}
	}
	return count
}

func serializeRows(rows []logic.EditableRow) string {
	var text strings.Builder
	for _, row := range rows {
		text.WriteString(strconv.FormatBool(row.Enabled))
		text.WriteByte(0)
		text.WriteString(row.Key)
		text.WriteByte(0)
		text.WriteString(row.Value)
		text.WriteByte(0)
	}
	return text.String()
}

func paneSelect(theme nui.Theme, label func() string, value *ui.Signal[string], options func() []nui.Option[string]) {
	ui.Text(label).Style(s.Shrink(1), s.MinWidth(0), s.SingleLine(true), apptheme.FontSize(14), s.TextColor(func() s.Color { return theme.Get().Muted }))
	nui.Select(theme, value, options, func() nui.SelectOptions { return nui.SelectOptions{Label: label(), Size: nui.XS} }).Style(s.Width(150), s.Shrink(1), s.MinWidth(0))
}

func iconAction(theme nui.Theme, key string, icon *ui.SVG, label func() string, disabled func() bool, run func()) ui.Element {
	button := nui.Button(theme, "", func() nui.ButtonOptions {
		return nui.ButtonOptions{Variant: nui.Ghost, Color: nui.Neutral, Size: nui.SM, Square: true, Leading: icon, AccessibleLabel: label(), Disabled: disabled != nil && disabled()}
	}).Key(key)
	if run != nil {
		button.OnClick(run)
	}
	nui.Tooltip(theme, button, label, nui.TooltipOptions{})
	return button
}

// requestRows is the state shared by editors with query, cookie, and header
// tables.
type requestRows struct {
	doc                 *store.WorkspaceStore
	tabKey              string
	lastURL, lastParams string
	cookieRows          []logic.EditableRow
	cookieSignature     string
}

func (r *requestRows) observe() uint64  { return r.doc.ObserveDraft(r.tabKey) }
func (r *requestRows) commit()          { r.doc.DraftChanged(r.tabKey) }
func (r *requestRows) activity() uint64 { return r.doc.ObserveTab(r.tabKey) }

// bindField publishes only real edits. Silent model replacements (including
// undo, saved metadata and normalized URLs) follow the owning draft.
func bindField[T comparable](r *requestRows, value *T, after ...func()) *ui.Signal[T] {
	return widgets.EditValue(func() T { r.observe(); return *value }, func(next T) {
		if *value == next || r.doc.FindTab(r.tabKey) == nil {
			return
		}
		*value = next
		for _, changed := range after {
			changed()
		}
		r.commit()
	})
}

func (r *requestRows) activePane(value *string) *ui.Signal[string] {
	return widgets.EditValue(func() string { r.observe(); r.activity(); return *value }, func(next string) {
		*value = next
		r.doc.TabChanged(r.tabKey)
	})
}

func hasURLQuery(raw string) bool {
	_, query, found := strings.Cut(strings.SplitN(raw, "#", 2)[0], "?")
	return found && query != ""
}

func (r *requestRows) initQuery(url *string, params *[]logic.EditableRow) {
	if hasURLQuery(*url) {
		if next := logic.ParseRequestQueryRows(*url); logic.SerializeRequestQueryRows(next) != logic.SerializeRequestQueryRows(*params) {
			*params = next
		}
	} else if next := logic.ReplaceRequestURLQuery(*url, *params); next != *url {
		*url = next
	}
	r.lastURL, r.lastParams = *url, serializeRows(*params)
}

// syncQuery keeps the URL and the query rows equal, whichever was edited.
func (r *requestRows) syncQuery(url *string, params *[]logic.EditableRow) {
	if *url != r.lastURL {
		if next := logic.ParseRequestQueryRows(*url); logic.SerializeRequestQueryRows(next) != logic.SerializeRequestQueryRows(*params) {
			*params = next
		}
		r.lastURL, r.lastParams = *url, serializeRows(*params)
		return
	}
	if seen := serializeRows(*params); seen != r.lastParams {
		r.lastParams = seen
		*url = logic.ReplaceRequestURLQuery(*url, *params)
		r.lastURL = *url
	}
}

// syncCookies imports external header changes without replacing in-progress rows.
func (r *requestRows) syncCookies(headers *[]logic.EditableRow) {
	rows := logic.RequestCookieRows(*headers)
	signature := serializeRows(rows)
	if signature != r.cookieSignature || r.cookieRows == nil {
		r.cookieRows = rows
		if len(r.cookieRows) == 0 {
			r.cookieRows = []logic.EditableRow{{Enabled: true}}
		}
		r.cookieSignature = signature
	}
}

func (e *Editor) headersPane(theme nui.Theme, shared *requestRows, headers *[]logic.EditableRow, protocol func() logic.RequestProtocol) {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0)).Children(func() {
		widgets.PaneTitle(theme, locales.WorkspaceHttpRequestRequestHeaderList, func() {
			iconAction(theme, "copy-json", lucide.Code(), locales.DetailCopyRequestHeadersJson, nil, func() {
				e.copy(logic.FormatHeaderFieldsAsJSON(logic.EditableRowsToHeaderFields(*headers)), locales.DetailRequestHeadersCopiedJson())
			})
			iconAction(theme, "copy-text", lucide.Copy(), locales.DetailCopyRequestHeadersText, nil, func() {
				e.copy(logic.FormatHeaderFieldsAsText(logic.EditableRowsToHeaderFields(*headers)), locales.DetailRequestHeadersCopiedText())
			})
			iconAction(theme, "clear", lucide.Trash(), locales.WorkspaceHttpRequestClearRequestHeaders, nil, func() {
				*headers = []logic.EditableRow{{Enabled: true}}
				shared.commit()
				e.Notifier.Success(locales.WorkspaceHttpRequestRequestHeadersCleared())
			})
			iconAction(theme, "add", lucide.Plus(), locales.WorkspaceHttpRequestAddRequestHeader, nil, func() {
				*headers = append(*headers, logic.EditableRow{Enabled: true})
				shared.commit()
			})
		})
		shared.editableRows(theme, headers, rowsOptions{protocol: protocol})
	})
}

func (e *Editor) queryPane(theme nui.Theme, shared *requestRows, params *[]logic.EditableRow) {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0)).Children(func() {
		widgets.PaneTitle(theme, locales.WorkspaceHttpRequestQueryList, func() {
			iconAction(theme, "copy", lucide.Copy(), locales.WorkspaceHttpRequestCopyQuery, nil, func() {
				e.copy(logic.SerializeRequestQueryRows(*params), locales.WorkspaceHttpRequestQueryCopied())
			})
			iconAction(theme, "clear", lucide.Trash(), locales.WorkspaceHttpRequestClearQueryParameters, nil, func() {
				*params = []logic.EditableRow{{Enabled: true}}
				shared.commit()
				e.Notifier.Success(locales.WorkspaceHttpRequestQueryParametersCleared())
			})
			iconAction(theme, "add", lucide.Plus(), locales.WorkspaceHttpRequestAddQueryParameter, nil, func() {
				*params = append(*params, logic.EditableRow{Enabled: true})
				shared.commit()
			})
		})
		shared.editableRows(theme, params, rowsOptions{key: locales.WorkspaceHttpRequestQueryKeyPlaceholder, value: locales.WorkspaceHttpRequestQueryValuePlaceholder})
	})
}

func (e *Editor) cookiesPane(theme nui.Theme, shared *requestRows, headers *[]logic.EditableRow) {
	// Publish the actual headers and the edited rows in the same draft revision.
	commit := func() {
		*headers = logic.ReplaceRequestCookieHeaders(*headers, shared.cookieRows)
		shared.cookieSignature = serializeRows(logic.RequestCookieRows(*headers))
		shared.commit()
	}
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0)).Children(func() {
		widgets.PaneTitle(theme, locales.DetailCookieList, func() {
			iconAction(theme, "copy", lucide.Copy(), locales.DetailCopyCookieHeader, nil, func() {
				e.copy(logic.FormatHeaderFieldsAsText(logic.HeadersRecordToFields(logic.RequestCookieHeadersRecord(*headers))), locales.DetailCookieHeaderCopied())
			})
			iconAction(theme, "clear", lucide.Trash(), locales.WorkspaceHttpRequestClearCookies, nil, func() {
				shared.cookieRows = []logic.EditableRow{{Enabled: true}}
				commit()
				e.Notifier.Success(locales.WorkspaceHttpRequestCookiesCleared())
			})
			iconAction(theme, "add", lucide.Plus(), locales.WorkspaceHttpRequestAddCookie, nil, func() {
				shared.cookieRows = append(shared.cookieRows, logic.EditableRow{Enabled: true})
				shared.commit()
			})
		})
		shared.editableRows(theme, &shared.cookieRows, rowsOptions{key: locales.WorkspaceHttpRequestCookieNamePlaceholder, value: locales.WorkspaceHttpRequestCookieValuePlaceholder, commit: commit})
	})
}

// fileControl accepts a result only for the still-current tab and choice.
func (e *Editor) fileControl(theme nui.Theme, r *requestRows, job string, file **logic.RequestFileValue, guard *int) {
	apply := func(value *logic.RequestFileValue) { *file = value; r.commit() }
	begin := func() func() bool {
		*guard++
		seen := *guard
		return func() bool { return *guard == seen && r.doc.FindTab(r.tabKey) != nil }
	}
	widgets.FileDropArea(theme, func() widgets.FileDropOptions {
		r.observe()
		return widgets.FileDropOptions{
			File:     *file,
			OnChoose: func() { e.pickFile(job, begin(), apply) },
			OnDrop:   func(paths []string) { e.useDroppedFile(job, paths, begin(), apply) },
			OnClear:  func() { *guard++; apply(nil) },
		}
	})
}
