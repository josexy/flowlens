// Package prototest drives the Proto Library alongside an inspector or editor.
package prototest

import (
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/internal/rendertest"
	"github.com/josexy/flowlens/internal/desktop/protolibrary"
	"github.com/josexy/flowlens/internal/desktop/store"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

type Window struct {
	*ui.Tester
	t       testing.TB
	library *protolibrary.Manager
	settle  func()
}

// Open verifies the entry point requests a window, then mounts it separately
// so both windows observe the same catalog and run their own bindings.
func Open(t testing.TB, library *protolibrary.Manager, settings *store.SettingsStore, launch, settle func()) *Window {
	t.Helper()
	requested := false
	library.Host.Show = func() bool { requested = true; return true }
	launch()
	if !requested {
		t.Fatal("Proto Library window was not requested")
	}
	lang := i18n.Locale()
	// NewTester resets the test locale. Restore the caller's language
	// before creating the second window's controls.
	ready := ui.NewSignal(false)
	tt := rendertest.New(t, func() {
		ui.Show(ready.Get, func() {
			library.Build(widgets.WindowFrame{}, func() nui.AppConfig { return settings.Theme().Config })
		})
	}, 1080, 720)
	tt.SetLocale(lang)
	ready.Set(true)
	rendertest.SettleTheme(tt)
	return &Window{Tester: tt, t: t, library: library, settle: settle}
}

func (w *Window) Click(label string) {
	w.t.Helper()
	if err := w.Tester.Click(label); err != nil {
		w.t.Fatalf("library click %q: %v, %v", label, err, w.Texts())
	}
	w.settle()
	w.Frame()
	w.Advance(time.Second)
}

func (w *Window) Close() {
	w.Tester.Close()
	w.library.End()
	w.settle()
}
