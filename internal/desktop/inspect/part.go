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
	partTabImage = "image"
	partTabHex   = "hex"
)

// partDetail shows one image or binary part of a multipart body: its image,
// as the body Image view shows one, or its bytes. Save, the image menu's
// Save, and the hex view's Export share one busy flag.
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
}

func newPartDetail(deps Dependencies) *partDetail {
	d := &partDetail{deps: deps, tab: partTabHex}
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
	d.tab = partTabHex
	if d.kind == logic.MultipartImage {
		d.tab = partTabImage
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

// release closes the detail and drops the part's bytes, its image, and its
// hex source. A save in progress keeps its own copy and its busy flag.
func (d *partDetail) release() {
	d.cancel()
	d.open = false
	d.part, d.value, d.kind, d.partType = logic.MultipartPart{}, "", "", ""
	d.image.reset()
	d.menu.State.Open = false
	if d.hex.source != nil {
		d.hex = d.newHex()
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
	widgets.DetailDialog(c.Key("part-detail"), theme, &d.open, widgets.DetailDialogOptions{
		Title:  locales.DetailMultipartPart(),
		Header: d.header,
		Actions: []widgets.DetailAction{
			{Key: "save", Icon: lucide.Download(), Label: locales.DetailSavePart(), Disabled: d.saving, Run: d.save},
		},
		Content: func(c *ui.Context, palette nui.Theme) {
			if d.tab == partTabImage && d.kind == logic.MultipartImage {
				d.image.build(c, palette, d.deps.Runtime.Jobs, d.imageSource())
				return
			}
			d.hex.Build(c, palette, d.opening, d.value, d.part.Binary)
		},
	})
	if !d.open && (d.value != "" || d.image.started || d.hex.source != nil) {
		d.release()
	}
}

// header shows the part's field name, file name, type, and size, and for
// an image part its views.
func (d *partDetail) header(c *ui.Context, palette nui.Theme) {
	nui.Badge(c, palette, orPlaceholder(d.part.Name, locales.DetailFormUnnamed()), nui.BadgeOptions{Color: nui.Neutral, Size: nui.LG}).Shrink(0).MaxWidth(200)
	ui.Text(c, orPlaceholder(d.part.FileName, locales.DetailMultipartNoFileName())).SingleLine().Shrink(1).MinWidth(0).FontSize(apptheme.TextSize(c, 14)).TextColor(palette.Text)
	nui.Badge(c, palette, orPlaceholder(d.part.ContentType, locales.DetailMultipartNoType()), nui.BadgeOptions{Color: nui.Info}).Shrink(0).MaxWidth(200)
	ui.Text(c, logic.FormatFileSize(int64(len(d.value)))).SingleLine().Shrink(0).FontSize(apptheme.TextSize(c, 14)).FontFeatures("tnum").TextColor(palette.Muted)
	if d.kind == logic.MultipartImage {
		ui.Box(c).Grow(1)
		items := []widgets.PillTab{{ID: partTabImage, Label: locales.DetailPreview()}, {ID: partTabHex, Label: locales.DetailHex()}}
		widgets.PillTabs(c.Key("part-tabs"), palette, &d.tab, items, locales.DetailMultipartPart()).Shrink(0)
	}
}

func orPlaceholder(value, placeholder string) string {
	if value == "" {
		return placeholder
	}
	return value
}
