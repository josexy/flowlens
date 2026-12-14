package capture

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/logic"
	"github.com/josexy/flowlens/internal/desktop/store"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	"github.com/josexy/flowlens/locales"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

func filterTabLabel(tab string) string {
	switch tab {
	case logic.TabAll:
		return locales.FilterAll()
	case logic.TabHTTP:
		return locales.FilterHttp()
	case logic.TabHTTPS:
		return locales.FilterHttps()
	case logic.TabWebSocket:
		return locales.FilterWebsocket()
	case logic.TabSSE:
		return locales.FilterSse()
	case logic.TabGRPC:
		return "gRPC"
	case logic.TabTCP:
		return locales.FilterTcp()
	case logic.TabHTTP1:
		return locales.FilterHttp1()
	case logic.TabHTTP2:
		return locales.FilterHttp2()
	case logic.TabJSON:
		return locales.FilterJson()
	case logic.TabXML:
		return locales.FilterXml()
	case logic.TabText:
		return locales.FilterText()
	case logic.TabHTML:
		return locales.FilterHtml()
	case logic.TabJS:
		return locales.FilterJs()
	case logic.TabImage:
		return locales.FilterImage()
	case logic.TabMedia:
		return locales.FilterMedia()
	case logic.TabBinary:
		return locales.FilterBinary()
	default:
		return tab
	}
}

// BuildFilterBar builds the type tabs and the search box. The tabs scroll
// sideways when they overflow, with a vertical wheel too.
func BuildFilterBar(theme nui.Theme, filter *store.FilterStore, focus *func()) {
	active := widgets.EditValue(func() string { filter.Observe(); return filter.ActiveTab }, filter.SetActiveTab)
	search := widgets.EditValue(func() string { filter.Observe(); return filter.SearchText }, filter.SetSearch)
	ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.MinHeight(32), s.Align(s.Center), s.Gap(6), s.Padding(2, 8), s.Background(func() s.Color { return theme.Get().Background }), s.BorderWidth(0, 0, 1, 0), s.BorderColor(func() s.Color { return theme.Get().Border })).Children(func() {
		strip := ui.ScrollView().Key("filter-tabs").Style(s.Direction(s.Horizontal), s.Overflow(s.ScrollX), s.Grow(1), s.Basis(0), s.MinWidth(0)).Scrollbars(false)
		widgets.WheelScroll(strip).Children(func() {
			widgets.PillTabs(theme, active, func() []nui.TabItem {
				items := make([]nui.TabItem, len(logic.TrafficFilterTabs))
				for index, tab := range logic.TrafficFilterTabs {
					items[index] = nui.TabItem{ID: tab, Label: filterTabLabel(tab)}
				}
				return items
			}, locales.TrafficType)
		})
		ui.Box().Style(s.Width(200), s.NoShrink(true), s.Padding(0, 4)).Children(func() {
			input := nui.Input(theme, search, func() nui.InputOptions {
				return nui.InputOptions{
					Label: locales.FilterSearchPlaceholder(), Placeholder: locales.FilterSearchPlaceholder(),
					Leading: lucide.Search(), Size: nui.SM, Clearable: true, ClearLabel: locales.ToolbarClear(),
				}
			})
			*focus = func() { input.Focus() }
			ui.OnCleanup(func() { *focus = nil })
		})
	})
}
