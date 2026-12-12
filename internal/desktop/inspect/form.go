package inspect

import (
	"context"
	"fmt"

	"github.com/egoist/mygo/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/logic"
	"github.com/josexy/flowlens/internal/desktop/runtime"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	"github.com/josexy/flowlens/locales"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

// Form view limits.
const (
	// formRowLimit is how many fields or parts a view lists.
	formRowLimit = 10000
	// formInlineBytes bounds a text shown in a cell and its editor. The
	// editor lays out an unbroken token in time that grows with the square
	// of its length: 8 KiB opens in about 0.2 s, 64 KiB took 10 s.
	formInlineBytes = 8 * 1024
)

// formKey identifies what a formView parsed.
type formKey struct {
	identity    uint64
	body        string
	contentType string
	mode        logic.BodyTab
}

// formParse is the result of parsing a form body.
type formParse struct {
	// rows are a URL-encoded body's fields, ready to show.
	rows      []widgets.KeyValue
	shortened bool
	multipart logic.MultipartForm
	omitted   bool
}

// formView shows a URL-encoded or multipart form body as name/value rows.
// It parses only while its mode is shown, off the main thread for a large
// body, and its results belong to the body they were parsed from.
type formView struct {
	deps Dependencies

	key      formKey
	keyed    bool
	sequence uint64
	parsing  bool
	result   *formParse

	// rows, kinds, and shortened are the multipart rows built from result
	// in rowsLocale; they are built again when the language changes.
	rows       []widgets.KeyValue
	kinds      []logic.MultipartValueKind
	shortened  bool
	rowsLocale string

	detail  *partDetail
	changed *ui.Signal[uint64]
}

func newFormView(deps Dependencies) *formView {
	return &formView{deps: deps, detail: newPartDetail(deps), changed: ui.NewSignal(uint64(0))}
}

func (f *formView) jobKey() string { return fmt.Sprintf("inspect:form:%p", f) }

// cancel abandons parsing and the part detail's decoding.
func (f *formView) cancel() {
	if jobs := f.deps.Runtime.Jobs; jobs != nil {
		jobs.Cancel(f.jobKey())
	}
	f.detail.cancel()
}

// reset drops the parsed body: a parse in progress is abandoned and its
// result discarded, and an open part detail is closed and released.
func (f *formView) reset() {
	f.cancel()
	f.sequence++
	f.key, f.keyed, f.parsing, f.result = formKey{}, false, false, nil
	f.rows, f.kinds, f.shortened, f.rowsLocale = nil, nil, false, ""
	f.detail.release()
}

// shortenInline bounds a text shown inline, reporting whether it was cut.
func shortenInline(text string) (string, bool) {
	if len(text) <= formInlineBytes {
		return text, false
	}
	return logic.PreviewPrefix(text, formInlineBytes), true
}

// parseFormBody parses body for mode. It reads only its arguments, so a
// background job can run it.
func parseFormBody(ctx context.Context, body, contentType string, mode logic.BodyTab) (formParse, error) {
	if mode == logic.BodyTabMultipart {
		multipart, err := logic.ParseMultipartForm(ctx, contentType, body, formRowLimit)
		return formParse{multipart: multipart, omitted: multipart.Omitted}, err
	}
	form, err := logic.ParseFormBody(ctx, body, formRowLimit)
	if err != nil {
		return formParse{}, err
	}
	result := formParse{rows: make([]widgets.KeyValue, len(form.Fields)), omitted: form.Omitted}
	for index, field := range form.Fields {
		name, cutName := shortenInline(field.Name)
		value, cutValue := shortenInline(field.Value)
		result.rows[index] = widgets.KeyValue{Key: name, Value: value}
		result.shortened = result.shortened || cutName || cutValue
	}
	return result, nil
}

// ensure parses content for mode unless it already has.
func (f *formView) ensure(content BodyContent, mode logic.BodyTab) {
	key := formKey{identity: content.Identity, body: content.Body, contentType: content.ContentType, mode: mode}
	if f.keyed && f.key == key {
		return
	}
	f.reset()
	f.key, f.keyed = key, true
	body, contentType := content.Body, content.ContentType
	if len(body) < asyncParseThreshold {
		result, err := parseFormBody(context.Background(), body, contentType, mode)
		f.apply(result, err)
		return
	}
	f.parsing = true
	sequence := f.sequence
	runtime.Run(f.deps.Runtime.Jobs, f.jobKey(), func(ctx context.Context) (formParse, error) {
		return parseFormBody(ctx, body, contentType, mode)
	}, func(result formParse, err error) {
		if sequence != f.sequence {
			return
		}
		f.parsing = false
		f.apply(result, err)
		f.changed.Set(f.changed.Peek() + 1)
	})
}

func (f *formView) apply(result formParse, err error) {
	if err != nil {
		// Only a failed job gets here: show the body as unreadable.
		result = formParse{multipart: logic.MultipartForm{Problem: logic.MultipartUnreadable}}
	}
	f.result = &result
}

// multipartRows builds the rows of the parts of body once per result and
// language: text fields as their text, and file parts as their file.
func (f *formView) multipartRows(body string) []widgets.KeyValue {
	locale := i18n.Locale()
	if f.rows != nil && f.rowsLocale == locale {
		return f.rows
	}
	parts := f.result.multipart.Parts
	f.rows, f.kinds = make([]widgets.KeyValue, len(parts)), make([]logic.MultipartValueKind, len(parts))
	f.shortened, f.rowsLocale = false, locale
	for index, part := range parts {
		name, cutName := shortenInline(orPlaceholder(part.Name, locales.DetailFormUnnamed()))
		kind := logic.MultipartPartKind(part)
		value, cutValue := shortenInline(partValueLabel(part, kind, body))
		f.shortened = f.shortened || cutName || cutValue
		f.rows[index], f.kinds[index] = widgets.KeyValue{Key: name, Value: value}, kind
	}
	return f.rows
}

// partValueLabel is a part's value in the grid: a text field's text, and a
// file part's name. Types and sizes show only in the part detail.
func partValueLabel(part logic.MultipartPart, kind logic.MultipartValueKind, body string) string {
	if kind == logic.MultipartText {
		return part.Value(body)
	}
	return orPlaceholder(part.FileName, locales.DetailMultipartNoFileName())
}

// notices are what the view states below its rows: why a list is
// incomplete, and that long values are shortened.
func (f *formView) notices(mode logic.BodyTab) []string {
	if f.parsing || f.result == nil {
		return nil
	}
	var notices []string
	if mode == logic.BodyTabMultipart {
		switch f.result.multipart.Problem {
		case logic.MultipartTruncated:
			notices = append(notices, locales.DetailMultipartTruncated())
		case logic.MultipartMalformed:
			notices = append(notices, locales.DetailMultipartMalformed())
		}
	}
	if f.result.omitted {
		notices = append(notices, locales.DetailFormRowsOmitted(fmt.Sprint(formRowLimit)))
	}
	if f.result.shortened || mode == logic.BodyTabMultipart && f.shortened {
		notices = append(notices, locales.DetailFormValuesShortened())
	}
	return notices
}

// build shows content's fields or parts for mode.
func (f *formView) build(theme nui.Theme, content BodyContent, mode logic.BodyTab) {
	f.ensure(content, mode)
	f.detail.build(theme)
	ui.Dynamic(func() {
		f.changed.Get()
		if f.parsing || f.result == nil {
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				widgets.Spinner(theme).Style(s.Width(24), s.Height(24), s.TextColor(func() s.Color { return theme.Get().Muted }))
			})
			return
		}
		if mode == logic.BodyTabForm {
			if len(f.result.rows) == 0 {
				emptyState(theme, lucide.ListX(), locales.DetailFormEmpty())
				return
			}
			rows := f.result.rows
			widgets.FieldGrid(theme, func() []widgets.KeyValue { return rows }, widgets.FieldGridOptions{Label: locales.DetailForm()})
			return
		}
		if f.result.multipart.Problem == logic.MultipartUnreadable {
			emptyState(theme, lucide.FileX(), locales.DetailMultipartUnreadable())
			return
		}
		body := content.Body
		rows := f.multipartRows(body)
		if len(rows) == 0 {
			emptyState(theme, lucide.ListX(), locales.DetailFormEmpty())
			return
		}
		result, kinds := f.result, f.kinds
		widgets.FieldGrid(theme, func() []widgets.KeyValue { return rows }, widgets.FieldGridOptions{Label: locales.DetailMultipart(), ValueOpen: func(row int) *widgets.FieldGridOpen {
			var icon *ui.SVG
			switch kinds[row] {
			case logic.MultipartImage:
				icon = lucide.Image()
			case logic.MultipartBinary:
				icon = lucide.File()
			case logic.MultipartTextFile:
				icon = lucide.FileText()
			default:
				return nil
			}
			part := result.multipart.Parts[row]
			return &widgets.FieldGridOpen{Icon: icon, Label: locales.DetailOpenPart(rows[row].Key), Run: func() {
				if f.result == result {
					f.detail.show(part, body)
				}
			}}
		}})
	})
}
