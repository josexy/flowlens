package inspect

import (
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

	open bool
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
	menu   widgets.PointMenu
	hex    *HexView
	saving bool

	// text shows a text file; textReady tells that it holds one.
	text      *widgets.CodeView
	textReady bool
	wrap      widgets.DetailWrap
	clipboard *string
}

func newPartDetail(deps Dependencies) *partDetail {
	d := &partDetail{deps: deps, tab: partTabHex, text: widgets.NewCodeView("plaintext", true)}
	d.hex = d.newHex()
	return d
}

func (d *partDetail) newHex() *HexView {
	hex := NewHexView(d.deps)
	hex.SelectionFilename = "multipart-selection.bin"
	hex.Exporting = &d.saving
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
	d.open = true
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
	d.open = false
	d.part, d.value, d.kind, d.partType = logic.MultipartPart{}, "", "", ""
	d.image.reset()
	d.menu.State.Open = false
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
		menu: &d.menu, save: d.save, saving: d.saving,
	}
}

func (d *partDetail) save() {
	if d.saving || d.value == "" {
		return
	}
	saveToFile(d.deps, &d.saving, logic.MultipartPartFilename(d.part), proxyservice.SaveBodyToFileRequest{Body: d.value, ContentType: d.partType})
}

// build shows the detail while it is open. Call it on every build of its
// owner, so that closing it releases the part.
func (d *partDetail) build(c *ui.Context, theme nui.Theme) {
	if d.clipboard != nil {
		c.WriteClipboard(*d.clipboard)
		d.clipboard = nil
	}
	widgets.DetailDialog(c.Key("part-detail"), theme, &d.open, widgets.DetailDialogOptions{
		Title:   locales.DetailMultipartPart(),
		Header:  d.header,
		Actions: d.actions(),
		Wrap:    &d.wrap,
		Content: func(c *ui.Context, palette nui.Theme) {
			switch {
			case d.tab == partTabImage && d.kind == logic.MultipartImage:
				d.image.build(c, palette, d.deps.Runtime.Jobs, d.imageSource())
			case d.tab == partTabText && d.kind == logic.MultipartTextFile:
				d.text.SetWordWrap(d.wrap.On())
				d.text.BuildUnframed(c, d.deps.Settings.CodeFont())
			default:
				d.hex.Build(c, palette, d.opening, d.value, d.part.Binary)
			}
		},
	})
	if !d.open && (d.value != "" || d.image.started || d.hex.source != nil || d.textReady) {
		d.release()
	}
}

// actions are Wrap and Copy for a text file, then Save, which an empty part
// does not offer.
func (d *partDetail) actions() []widgets.DetailAction {
	var actions []widgets.DetailAction
	if d.kind == logic.MultipartTextFile {
		actions = append(actions, d.wrap.Action(locales.DetailWrapBody()), widgets.DetailAction{Key: "copy", Icon: lucide.Copy(), Label: locales.DetailCopyPartText(), Run: func() {
			text := d.value
			d.clipboard = &text
			d.deps.Notifier.Success(locales.DetailBodyCopied())
		}})
	}
	return append(actions, widgets.DetailAction{Key: "save", Icon: lucide.Download(), Label: locales.DetailSavePart(), Disabled: d.saving || d.value == "", Run: d.save})
}

// header shows the part's field name, file name, type, and size, and for
// an image part its views.
func (d *partDetail) header(c *ui.Context, palette nui.Theme) {
	nui.Badge(c, palette, orPlaceholder(d.part.Name, locales.DetailFormUnnamed()), nui.BadgeOptions{Color: nui.Neutral, Size: nui.LG}).Shrink(0).MaxWidth(200)
	ui.Text(c, orPlaceholder(d.part.FileName, locales.DetailMultipartNoFileName())).SingleLine().Shrink(1).MinWidth(0).FontSize(apptheme.TextSize(c, 14)).TextColor(palette.Text)
	nui.Badge(c, palette, orPlaceholder(d.part.ContentType, locales.DetailMultipartNoType()), nui.BadgeOptions{Color: nui.Info}).Shrink(0).MaxWidth(200)
	ui.Text(c, logic.FormatFileSize(int64(len(d.value)))).SingleLine().Shrink(0).FontSize(apptheme.TextSize(c, 14)).FontFeatures("tnum").TextColor(palette.Muted)
	var items []widgets.PillTab
	switch d.kind {
	case logic.MultipartImage:
		items = []widgets.PillTab{{ID: partTabImage, Label: locales.DetailPreview()}, {ID: partTabHex, Label: locales.DetailHex()}}
	case logic.MultipartTextFile:
		items = []widgets.PillTab{{ID: partTabText, Label: locales.DetailPartText()}, {ID: partTabHex, Label: locales.DetailHex()}}
	}
	if items != nil {
		ui.Box(c).Grow(1)
		widgets.PillTabs(c.Key("part-tabs"), palette, &d.tab, items, locales.DetailMultipartPart()).Shrink(0)
	}
}

func orPlaceholder(value, placeholder string) string {
	if value == "" {
		return placeholder
	}
	return value
}
