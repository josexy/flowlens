package inspect

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/logic"
	apptheme "github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	proxyservice "github.com/josexy/flowlens/internal/services/proxy_service"
	"github.com/josexy/flowlens/locales"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

// Views of a part detail.
const (
	partTabText  = "text"
	partTabImage = "image"
	partTabHex   = "hex"
)

// partDetail shows one file part of a multipart body: a text file's text,
// an image, as the body Image view shows one, or its bytes. Save, the image
// menu's Save, and the hex view's Export share one busy flag.
type partDetail struct {
	deps Dependencies

	open *ui.Signal[bool]
	part logic.MultipartPart
	// value is the part's bytes, a substring of the body.
	value    string
	kind     logic.MultipartValueKind
	partType string
	tab      string
	// opening identifies each opening, so the hex selection and the image
	// start over.
	opening uint64

	image  imagePreview
	choice *ui.Signal[string]
	hex    *HexView
	saving *ui.Signal[bool]

	// text shows a text file; textReady tells that it holds one.
	text      *widgets.CodeView
	textReady bool
	wrap      widgets.DetailWrap
}

func newPartDetail(deps Dependencies) *partDetail {
	d := &partDetail{deps: deps, tab: partTabHex, open: ui.NewSignal(false), choice: ui.NewSignal(partTabHex), saving: ui.NewSignal(false), text: widgets.NewCodeView("plaintext", true)}
	d.hex = d.newHex()
	return d
}

func (d *partDetail) newHex() *HexView {
	hex := NewHexView(d.deps)
	hex.SelectionFilename = "multipart-selection.bin"
	hex.Exporting = d.saving
	return hex
}

// show opens part of body.
func (d *partDetail) show(part logic.MultipartPart, body string) {
	d.release()
	d.part, d.value = part, part.Value(body)
	d.kind, d.partType = logic.MultipartPartKind(part), logic.MultipartPartType(part)
	switch d.kind {
	case logic.MultipartImage:
		d.tab = partTabImage
	case logic.MultipartTextFile:
		d.tab = partTabText
		d.text.SetLanguage(logic.EditorLanguage(logic.ClassifyBody(d.partType, false)))
		d.text.SetText(d.value)
		d.textReady = true
	default:
		d.tab = partTabHex
	}
	d.opening++
	d.choice.Set(d.tab)
	d.open.Set(true)
}

// cancel abandons the image decoding.
func (d *partDetail) cancel() {
	if jobs := d.deps.Runtime.Jobs; jobs != nil {
		jobs.Cancel(d.image.jobKey())
	}
}

// release closes the detail and drops the part's bytes, its image, its
// text, and its hex source. A save in progress keeps its own copy and its
// busy flag.
func (d *partDetail) release() {
	d.cancel()
	if d.open.Peek() {
		d.open.Set(false)
	}
	d.part, d.value, d.kind, d.partType = logic.MultipartPart{}, "", "", ""
	d.image.reset()

	if d.hex.source != nil {
		d.hex = d.newHex()
	}
	if d.textReady {
		d.text, d.textReady = widgets.NewCodeView("plaintext", true), false
	}
}

func (d *partDetail) imageSource() imageSource {
	return imageSource{
		identity: d.opening, body: d.value, contentType: d.partType,
		svg:  logic.ClassifyBody(d.partType, d.part.Binary) == logic.BodySVG,
		save: d.save, saving: d.saving.Get,
	}
}

func (d *partDetail) save() {
	if d.saving.Peek() || d.value == "" {
		return
	}
	saveToFile(d.deps, d.saving, logic.MultipartPartFilename(d.part), proxyservice.SaveBodyToFileRequest{Body: d.value, ContentType: d.partType})
}

// build owns the modal and its selection until close or source replacement.
func (d *partDetail) build(theme nui.Theme) {
	ui.Watch(d.open.Get, func(open, wasOpen bool) {
		if !open && wasOpen {
			d.release()
		}
	})
	ui.Watch(d.choice.Get, func(choice, _ string) { d.tab = choice })
	widgets.DetailDialog(theme, d.open, func() widgets.DetailDialogOptions {
		d.open.Get()
		return widgets.DetailDialogOptions{
			Title: locales.DetailMultipartPart(), Header: func(t nui.Theme) { ui.Dynamic(func() { d.header(t) }) },
			Actions: d.actions(), Wrap: &d.wrap,
			Content: func(palette nui.Theme) {
				ui.DynamicOn(d.choice.Get, func(tab string) {
					switch {
					case tab == partTabImage && d.kind == logic.MultipartImage:
						d.image.build(palette, d.deps.Runtime.Jobs, d.imageSource())
					case tab == partTabText && d.kind == logic.MultipartTextFile:
						view := d.text
						ui.Watch(d.wrap.On, func(on, _ bool) { view.SetWordWrap(on) })
						view.BuildUnframed(d.deps.Settings.CodeFont)
					default:
						d.hex.Build(palette, d.opening, d.value, d.part.Binary)
					}
				})
			},
		}
	})
}

// actions are Wrap and Copy for a text file, then Save, which an empty part
// does not offer.
func (d *partDetail) actions() []widgets.DetailAction {
	var actions []widgets.DetailAction
	if d.kind == logic.MultipartTextFile {
		actions = append(actions, d.wrap.Action(locales.DetailWrapBody()), widgets.DetailAction{Key: "copy", Icon: lucide.Copy(), Label: locales.DetailCopyPartText(), Run: func() {
			text := d.value
			ui.Current().WriteClipboard(text)
			d.deps.Notifier.Success(locales.DetailBodyCopied())
		}})
	}
	return append(actions, widgets.DetailAction{Key: "save", Icon: lucide.Download(), Label: locales.DetailSavePart(), Disabled: d.saving.Get() || d.value == "", Run: d.save})
}

// header shows the part's field name, file name, type, and size, and for
// an image part its views.
func (d *partDetail) header(palette nui.Theme) {
	nui.Badge(palette, orPlaceholder(d.part.Name, locales.DetailFormUnnamed()), nui.BadgeOptions{Color: nui.Neutral, Size: nui.LG}).Style(s.NoShrink(true), s.MaxWidth(200))
	ui.Text(orPlaceholder(d.part.FileName, locales.DetailMultipartNoFileName())).Style(s.SingleLine(true), s.Shrink(1), s.MinWidth(0), apptheme.FontSize(14), s.TextColor(func() s.Color { return palette.Get().Text }))
	nui.Badge(palette, orPlaceholder(d.part.ContentType, locales.DetailMultipartNoType()), nui.BadgeOptions{Color: nui.Info}).Style(s.NoShrink(true), s.MaxWidth(200))
	ui.Text(logic.FormatFileSize(int64(len(d.value)))).Style(s.SingleLine(true), s.NoShrink(true), apptheme.FontSize(14), s.FontFeatures("tnum"), s.TextColor(func() s.Color { return palette.Get().Muted }))
	var items []nui.TabItem
	switch d.kind {
	case logic.MultipartImage:
		items = []nui.TabItem{{ID: partTabImage, Label: locales.DetailPreview()}, {ID: partTabHex, Label: locales.DetailHex()}}
	case logic.MultipartTextFile:
		items = []nui.TabItem{{ID: partTabText, Label: locales.DetailPartText()}, {ID: partTabHex, Label: locales.DetailHex()}}
	}
	if items != nil {
		ui.Box().Style(s.Grow(1))
		widgets.PillTabs(palette, d.choice, items, locales.DetailMultipartPart).Style(s.NoShrink(true))
	}
}

func orPlaceholder(value, placeholder string) string {
	if value == "" {
		return placeholder
	}
	return value
}
