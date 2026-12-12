package widgets

import (
	"context"
	"regexp"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/runtime"
	proxyservice "github.com/josexy/flowlens/internal/services/proxy_service"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

const processIconCacheSize = 256

var processIconKeyPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

// ProcessIconSource reads stored process icons.
type ProcessIconSource func(key string) (*proxyservice.ProcessIconData, error)

// ProcessIcons caches process icons for every window.
type ProcessIcons struct {
	cache   *IconCache[*ui.Bitmap]
	viewers map[string]*iconViewers
	jobs    *runtime.Jobs
}

// Only visible icons need a subscription. No bitmap lives on this signal.
type iconViewers struct {
	count   int
	version *ui.Signal[uint64]
}

// NewProcessIcons returns an empty icon store that loads through jobs.
func NewProcessIcons(jobs *runtime.Jobs, source ProcessIconSource) *ProcessIcons {
	icons := &ProcessIcons{jobs: jobs}
	icons.cache = NewIconCache(processIconCacheSize, func(key string, finish func(*ui.Bitmap, bool)) {
		runtime.Run(jobs, "process-icon/"+key, func(context.Context) (*ui.Bitmap, error) {
			return decodeProcessIcon(source, key)
		}, func(bitmap *ui.Bitmap, err error) {
			finish(bitmap, err == nil && bitmap != nil)
			icons.notify(key)
		})
	})
	return icons
}

func decodeProcessIcon(source ProcessIconSource, key string) (*ui.Bitmap, error) {
	data, err := source(key)
	if err != nil || data == nil || data.MIMEType != "image/png" || len(data.Data) == 0 {
		return nil, err
	}
	return ui.DecodeBitmap(data.Data)
}

// Bitmap returns the icon for key, loading it if needed.
func (icons *ProcessIcons) Bitmap(key string) *ui.Bitmap {
	if !processIconKeyPattern.MatchString(key) {
		return nil
	}
	bitmap, _ := icons.cache.Get(key)
	return bitmap
}

func (icons *ProcessIcons) notify(key string) {
	if v := icons.viewers[key]; v != nil {
		v.version.Set(v.version.Peek() + 1)
	}
}

// Delete discards a key and rejects any pending result for its previous file.
func (icons *ProcessIcons) Delete(key string) {
	if icons.jobs != nil {
		icons.jobs.Cancel("process-icon/" + key)
	}
	icons.cache.Delete(key)
	icons.notify(key)
}

// Clear clears retained pixels and pending requests after local data cleanup.
func (icons *ProcessIcons) Clear() {
	if icons.jobs != nil {
		icons.jobs.CancelPrefix("process-icon/")
	}
	icons.cache.Clear()
	for key := range icons.viewers {
		icons.notify(key)
	}
}

func (icons *ProcessIcons) observe(key string) *ui.Signal[*ui.Bitmap] {
	c := ui.Current()
	if icons.viewers == nil {
		icons.viewers = make(map[string]*iconViewers)
	}
	viewers := icons.viewers[key]
	if viewers == nil {
		viewers = &iconViewers{version: ui.NewSignal(uint64(0))}
		icons.viewers[key] = viewers
	}
	viewers.count++
	ui.OnCleanup(func() {
		viewers.count--
		if viewers.count == 0 {
			delete(icons.viewers, key)
		}
	})
	bitmap := ui.NewSignal((*ui.Bitmap)(nil))
	ui.Watch(viewers.version.Get, func(_, _ uint64) {
		bitmap.Set(icons.Bitmap(key))
		if missed, ok := icons.cache.missing[key]; ok {
			// Retry only while this exact key is still displayed.
			wait := iconRetryDelay - icons.cache.now().Sub(missed)
			if wait > 0 {
				ui.OnCleanup(c.After(wait, func() { icons.notify(key) }))
			}
		}
	})
	return bitmap
}

// ProcessIcon follows an identity through a late lookup, deletion and retry.
func ProcessIcon(icons *ProcessIcons, key func() string, size float32, theme nui.Theme) ui.Element {
	fill := s.Of(s.Width(s.Fill), s.Height(s.Fill))
	placeholder := func() {
		ui.Icon(lucide.AppWindow()).Style(fill, s.TextColor(func() s.Color { return theme.Get().Muted }))
	}
	return ui.Box().Style(s.Width(size), s.Height(size), s.NoShrink(true)).Children(func() {
		ui.DynamicOn(key, func(k string) {
			if icons == nil || !processIconKeyPattern.MatchString(k) {
				placeholder()
				return
			}
			bitmap := icons.observe(k)
			ui.DynamicOn(bitmap.Get, func(b *ui.Bitmap) {
				if b == nil {
					placeholder()
					return
				}
				ui.Image(b).Fit(ui.Contain).Style(fill)
			})
		})
	})
}
