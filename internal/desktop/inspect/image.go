package inspect

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	_ "github.com/gen2brain/gav1d/avif" // Register AVIF for ui.DecodeBitmap without cgo or external codecs.
	"github.com/josexy/flowlens/internal/desktop/logic"
	"github.com/josexy/flowlens/internal/desktop/runtime"
	apptheme "github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	"github.com/josexy/flowlens/locales"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/webp"
)

type decodedImage struct {
	bitmap        *ui.Bitmap
	svg           *ui.SVG
	width, height int
}

// A codec may need full-size scratch pixels even for a thumbnail. Do not
// overlap decoders when users move quickly between image responses.
var decodeSlot = make(chan struct{}, 1)

const (
	maxPreviewSide = 2048
	// SVGs do not have the raster size limit. Only retain small sources.
	maxCachedSVGBytes = 256 << 10
)

// PreviewCache belongs to one HTTP workspace. Only completed previews can
// enter it. Two slots let the outgoing tab suspend before the other resumes.
type PreviewCache struct {
	recent, older *imagePreview
}

func (c *PreviewCache) suspend(i *imagePreview) {
	if c.older != nil {
		c.older.reset()
	}
	c.older, c.recent = c.recent, i
	i.cache = c
}

func (i *imagePreview) detach() {
	if c := i.cache; c != nil {
		if c.recent == i {
			c.recent, c.older = c.older, nil
		} else {
			c.older = nil
		}
		i.cache = nil
	}
}

// imagePreview decodes a picture off the main thread and shows it zoomable.
type imagePreview struct {
	cache       *PreviewCache
	identity    uint64
	body        string
	started     bool
	loading     bool
	failed      bool
	unsupported bool
	image       decodedImage
	width       int
	height      int
	// scale is the zoom over the fitted size: 1 shows the whole image in
	// the pane without upscaling it, as 1.0.5's object-contain.
	scale float64
	// offsetX and offsetY pan the image while it is zoomed past 1.
	offsetX, offsetY float32
	pane             ui.Rect
	sequence         uint64
	changed          *ui.Signal[uint64]
	menu             *ui.Signal[bool]
}

// imageSource is the picture an imagePreview shows, and the menu and Save
// of its owner: the body viewer or a multipart part's detail.
type imageSource struct {
	identity    uint64
	body        string
	contentType string
	svg         bool

	// save writes the picture's bytes; saving tells that a save is running,
	// which disables the menu's Save.
	save   func()
	saving func() bool
	// framed borders the picture, as the body pane does; a detail dialog's
	// content area has its own border.
	framed  bool
	suspend func() *PreviewCache
}

func (i *imagePreview) reset() {
	i.detach()
	*i = imagePreview{scale: 1, sequence: i.sequence + 1, changed: i.changed}
}

// imagePanePadding is the image area's padding, 1.0.5's p-2.5.
const imagePanePadding float32 = 10

// decodeImage decodes body's raw bytes. It runs in a background job, so the
// conversion to a byte slice never copies a large body on the main thread.
func decodeImage(body string, svg bool) (decodedImage, error) {
	data := []byte(body)
	if svg {
		parsed, err := ui.ParseSVG(data)
		if err != nil {
			return decodedImage{}, err
		}
		return decodedImage{svg: parsed}, nil
	}
	if bytes.HasPrefix(data, []byte("\x00\x00\x01\x00")) {
		if err := validateICO(data); err != nil {
			return decodedImage{}, err
		}
	}
	cfg, _, _ := image.DecodeConfig(bytes.NewReader(data))
	var bitmap *ui.Bitmap
	var err error
	scaled := max(cfg.Width, cfg.Height) > maxPreviewSide
	if scaled {
		bitmap, err = ui.DecodeBitmapScaled(data, maxPreviewSide)
	} else {
		bitmap, err = ui.DecodeBitmap(data)
	}
	if err != nil {
		return decodedImage{}, err
	}
	w, h := bitmap.Size()
	if scaled {
		// MyGo rotates JPEGs according to EXIF. Report the original
		// dimensions in the displayed orientation.
		if (w > h) != (cfg.Width > cfg.Height) {
			cfg.Width, cfg.Height = cfg.Height, cfg.Width
		}
		w, h = cfg.Width, cfg.Height
	}
	return decodedImage{bitmap: bitmap, width: w, height: h}, nil
}

// jobKey is the key of a preview's decoding job. It is per preview, so
// the body's preview and a part detail's never cancel each other.
func (i *imagePreview) jobKey() string { return fmt.Sprintf("inspect:image:%p", i) }

func (i *imagePreview) ensure(jobs *runtime.Jobs, source imageSource) {
	if i.started && i.body == source.body && i.identity == source.identity {
		return
	}
	body, svg := source.body, source.svg
	i.reset()
	i.identity, i.body, i.started, i.loading = source.identity, body, true, true
	sequence := i.sequence
	runtime.Run(jobs, i.jobKey(), func(ctx context.Context) (decodedImage, error) {
		select {
		case <-ctx.Done():
			return decodedImage{}, ctx.Err()
		case decodeSlot <- struct{}{}:
			defer func() { <-decodeSlot }()
		}
		if err := ctx.Err(); err != nil {
			return decodedImage{}, err
		}
		return decodeImage(body, svg)
	}, func(result decodedImage, err error) {
		if sequence != i.sequence {
			return
		}
		defer i.publish()
		i.loading = false
		if err != nil {
			i.failed = true
			i.unsupported = errors.Is(err, image.ErrFormat)
			return
		}
		i.image = result
		if result.bitmap != nil {
			i.width, i.height = result.width, result.height
		}
	})
}

func (i *imagePreview) zoom(delta float64) { i.setScale(i.scale + delta) }

// setScale zooms to scale within the allowed range; at 1 or below the image
// is centered again.
func (i *imagePreview) setScale(scale float64) {
	defer i.publish()
	i.scale = logic.ClampImageScale(scale)
	if i.scale <= 1 {
		i.offsetX, i.offsetY = 0, 0
	}
}

func (i *imagePreview) resetView() { i.scale, i.offsetX, i.offsetY = 1, 0, 0; i.publish() }

func (i *imagePreview) canReset() bool { return i.scale != 1 || i.offsetX != 0 || i.offsetY != 0 }

// naturalSize is the image's own size: an SVG without one shows at 320.
func (i *imagePreview) naturalSize() (float32, float32) {
	if i.image.bitmap != nil {
		return float32(i.width), float32(i.height)
	}
	return 320, 320
}

// fittedSize is the image's size at 100%: its own size, scaled down to fit
// in a pane w by h, never up.
func fittedSize(naturalW, naturalH, w, h float32) (float32, float32) {
	if naturalW <= 0 || naturalH <= 0 {
		return 0, 0
	}
	fit := float32(1)
	if w > 0 && naturalW > w {
		fit = w / naturalW
	}
	if h > 0 && naturalH*fit > h {
		fit = h / naturalH
	}
	return naturalW * fit, naturalH * fit
}

// displaySize is the image's size at the current scale.
func (i *imagePreview) displaySize() (float32, float32) {
	naturalW, naturalH := i.naturalSize()
	w, h := fittedSize(naturalW, naturalH, i.pane.W-2*imagePanePadding, i.pane.H-2*imagePanePadding)
	return w * float32(i.scale), h * float32(i.scale)
}

func (i *imagePreview) publish() {
	if i.changed != nil {
		i.changed.Set(i.changed.Peek() + 1)
	}
}

func (i *imagePreview) build(theme nui.Theme, jobs *runtime.Jobs, source imageSource) {
	i.detach()
	if i.changed == nil {
		i.changed = ui.NewSignal(uint64(0))
	}
	i.ensure(jobs, source)
	menu := ui.NewSignal(false)
	i.menu = menu
	ui.OnCleanup(func() {
		if i.menu != menu {
			return
		}
		i.menu = nil
		if jobs == nil {
			return
		}
		jobs.Cancel(i.jobKey())
		cacheable := i.image.bitmap != nil || i.image.svg != nil && len(i.body) <= maxCachedSVGBytes
		if cacheable && source.suspend != nil {
			if cache := source.suspend(); cache != nil {
				cache.suspend(i)
				return
			}
		}
		i.reset()
	})
	ui.Show(func() bool { i.changed.Get(); return i.loading }, func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			widgets.Spinner(theme).Style(s.Width(24), s.Height(24), s.TextColor(func() s.Color { return theme.Get().Muted }))
		})
	}, func() {
		if i.failed {
			ui.Dynamic(func() {
				message := locales.DetailImagePreviewFailed()
				if i.unsupported {
					message = locales.DetailImageFormatUnsupported()
				}
				emptyState(theme, lucide.ImageOff(), message)
			})
			return
		}
		frame := ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0), s.Background(func() s.Color { return theme.Get().Background }))
		if source.framed {
			frame.Style(s.BorderWidth(1), s.BorderColor(func() s.Color { return theme.Get().Border }))
		}
		frame.Children(func() {
			i.infoBar(theme, source)
			area := ui.Box().Key("image-area").Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0), s.Overflow(s.Clip)).Label("image-area")
			area.Style(s.Dynamic(func() s.Attr {
				i.changed.Get()
				if i.scale > 1 {
					return s.Of(s.Cursor(s.CursorGrab), s.Pressed(s.Cursor(s.CursorGrabbing)))
				}
				return s.Cursor(s.CursorDefault)
			}))
			c := ui.Current()
			var x, y float32
			var held bool
			area.OnScroll(func(e ui.ScrollEvent) bool {
				if (e.Mods|c.Modifiers())&ui.Ctrl == 0 || e.DY == 0 {
					return false
				}
				if e.DY < 0 {
					i.zoom(logic.ImageScaleStep)
				} else {
					i.zoom(-logic.ImageScaleStep)
				}
				return true
			}).OnPinch(func(e ui.Pinch) {
				if e.Scale > 1 {
					i.zoom(logic.ImageScaleStep)
				} else if e.Scale < 1 {
					i.zoom(-logic.ImageScaleStep)
				}
			}).OnPointer(func(e ui.PointerEvent) {
				switch e.Kind {
				case ui.PointerPress:
					held = e.Button == 0 && i.scale > 1
				case ui.PointerCancel:
					held = false
				default:
					if held && i.scale > 1 {
						i.offsetX += e.X - x
						i.offsetY += e.Y - y
						i.publish()
					}
					if e.Kind == ui.PointerRelease {
						held = false
					}
				}
				x, y = e.X, e.Y
			})
			picture := &imageLayout{preview: i}
			area.Placer(picture).Children(func() {
				if i.image.svg != nil {
					picture.element = ui.Image(i.image.svg).Fit(ui.Contain).Style(s.TextColor(func() s.Color { return theme.Get().Text }))
				} else if i.image.bitmap != nil {
					picture.element = ui.Image(i.image.bitmap).Fit(ui.Contain).Element
				}
				picture.element.IgnoreInput(true).Label("image-picture")
			})
			ui.Effect(func() { i.changed.Get(); area.Relayout() })
			widgets.ContextMenu(theme, area, menu, func() []nui.MenuItem { i.changed.Get(); return i.menuItems(source) }, nil)
		})
	})
}

// menuItems are the actions on the image, as 1.0.5's. Save is unavailable
// while its owner saves.
func (i *imagePreview) menuItems(source imageSource) []nui.MenuItem {
	return []nui.MenuItem{
		{ID: "zoom-in", Label: locales.DetailImageZoomIn(), Disabled: i.scale >= logic.ImageScaleMax, OnSelect: func() { i.zoom(logic.ImageScaleStep) }},
		{ID: "zoom-out", Label: locales.DetailImageZoomOut(), Disabled: i.scale <= logic.ImageScaleMin, OnSelect: func() { i.zoom(-logic.ImageScaleStep) }},
		{ID: "reset", Label: locales.DetailImageReset(), Disabled: !i.canReset(), OnSelect: i.resetView},
		widgets.MenuSeparator("save-separator"),
		{ID: "save", Label: locales.CommonSave(), Disabled: source.saving != nil && source.saving(), OnSelect: source.save},
	}
}

// imageLayout belongs to the mounted area. Place with the current box on
// the very first decoded frame, even after reopening at a different size.
type imageLayout struct {
	preview *imagePreview
	element ui.Element
}

func (*imageLayout) ContentSize() (float32, float32) { return 0, 0 }

func (l *imageLayout) Place(width, height float32) {
	if !l.element.Valid() {
		return
	}
	i := l.preview
	i.pane = ui.Rect{W: width, H: height}
	w, h := i.displaySize()
	if width <= 0 || height <= 0 {
		w, h = 0, 0
	}
	l.element.Place((width-w)/2+i.offsetX, (height-h)/2+i.offsetY, w, h)
}

func (i *imagePreview) info(source imageSource) string {
	parts := []string{}
	if format := logic.ImageFormatLabel(source.contentType); format != "" {
		parts = append(parts, format)
	}
	if i.width > 0 && i.height > 0 {
		parts = append(parts, strconv.Itoa(i.width)+" x "+strconv.Itoa(i.height))
	}
	parts = append(parts, logic.FormatFileSize(int64(len(source.body))))
	return strings.Join(parts, " | ")
}

// infoBar shows the scale, the image's format, dimensions, and size, and
// how to zoom, as 1.0.5 did above the image.
func (i *imagePreview) infoBar(theme nui.Theme, source imageSource) {
	bar := ui.Row().Key("image-info").Style(s.Width(s.Fill), s.NoShrink(true), s.MinHeight(28), s.Align(s.Center), s.Gap(10), s.Padding(0, 10, 0, 10), s.Background(func() s.Color { return theme.Get().Elevated }))
	bar.Style(s.BorderWidth(0, 0, 1, 0), s.BorderColor(func() s.Color { return theme.Get().Border })).Children(func() {
		ui.Text(func() string { i.changed.Get(); return strconv.Itoa(int(i.scale*100+0.5)) + "%" }).Style(s.NoShrink(true), apptheme.FontSize(14), s.FontWeight(600), s.FontFeatures("tnum"), s.TextColor(func() s.Color { return theme.Get().Toned }))
		ui.Text(i.info(source)).Style(s.Shrink(1), s.MinWidth(0), s.SingleLine(true), apptheme.FontSize(14), s.FontFeatures("tnum"), s.TextColor(func() s.Color { return theme.Get().Toned }))
		ui.Box().Style(s.Grow(1))
		ui.Text(locales.DetailImageZoomHint).Style(s.NoShrink(true), apptheme.FontSize(14), s.TextColor(func() s.Color { return theme.Get().Muted }))
	})
}
