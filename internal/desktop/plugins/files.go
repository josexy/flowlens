package plugins

import (
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"

	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/pythonapi"
	"github.com/josexy/flowlens/internal/desktop/store"
	apptheme "github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	"github.com/josexy/flowlens/locales"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

type fileRow struct {
	key, label, path string
	depth            int
	directory        bool
}

type fileNode struct {
	children map[string]*fileNode
	file     bool
}

// FileTreeRows arranges paths as a tree, folders first.
func fileTreeRows(paths []string) []fileRow {
	root := &fileNode{children: map[string]*fileNode{}}
	for _, path := range paths {
		node := root
		parts := strings.Split(path, "/")
		for index, part := range parts {
			child := node.children[part]
			if child == nil {
				child = &fileNode{children: map[string]*fileNode{}}
				node.children[part] = child
			}
			if index == len(parts)-1 {
				child.file = true
			}
			node = child
		}
	}
	var rows []fileRow
	var visit func(*fileNode, string, int)
	visit = func(node *fileNode, prefix string, depth int) {
		names := make([]string, 0, len(node.children))
		for name := range node.children {
			names = append(names, name)
		}
		isDirectory := func(name string) bool { return len(node.children[name].children) > 0 && !node.children[name].file }
		slices.SortFunc(names, func(a, b string) int {
			if isDirectory(a) != isDirectory(b) {
				if isDirectory(a) {
					return -1
				}
				return 1
			}
			return strings.Compare(a, b)
		})
		for _, name := range names {
			child := node.children[name]
			path := name
			if prefix != "" {
				path = prefix + "/" + name
			}
			directory := isDirectory(name)
			key := "file:" + path
			if directory {
				key = "dir:" + path
			}
			rows = append(rows, fileRow{key: key, label: name, path: path, depth: depth, directory: directory})
			if len(child.children) > 0 {
				visit(child, path, depth+1)
			}
		}
	}
	visit(root, "", 0)
	return rows
}

func (v *View) filesPane(theme nui.Theme) {
	plugins := v.Data.Plugins
	ui.Column().Style(s.Width(220), s.NoShrink(true), s.Height(s.Fill), s.BorderWidth(0, 1, 0, 0), s.BorderColor(func() s.Color { return theme.Get().Border })).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Padding(6, 8)).Children(func() {
			ui.Text(locales.PythonPluginsFiles).Style(apptheme.FontSize(12), s.FontWeight(700), s.TextColor(func() s.Color { return theme.Get().Muted }))
			ui.Row().Style(s.Gap(2)).Children(func() {
				protected := func() bool {
					plugins.Observe()
					path := plugins.SelectedFilePath
					return path == "" || path == "main.py" || path == "manifest.json"
				}
				action(theme, lucide.FilePlus(), locales.PythonPluginsNewFile, nui.Neutral, nui.Ghost, nil, func() { v.fileModal.show(false, "") })
				action(theme, lucide.Pencil(), locales.PythonPluginsRenameFile, nui.Neutral, nui.Ghost, protected, func() { v.fileModal.show(true, plugins.SelectedFilePath) })
				action(theme, lucide.Trash(), locales.PythonPluginsDeleteFile, nui.Error, nui.Ghost, protected, func() { v.deleting.file.show(plugins.SelectedPluginID, plugins.SelectedFilePath) })
			})
		})
		ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(0, 4, 4, 4)).Children(func() {
				rows := ui.NewMemoFunc(func() []fileRow { plugins.Observe(); return fileTreeRows(plugins.Files) }, slices.Equal[[]fileRow])
				ui.For(rows, func(row fileRow) string { return row.key }, func(row fileRow) { v.fileRow(theme, row) })
			})
		})
	})
}

func (v *View) fileRow(theme nui.Theme, row fileRow) {
	plugins := v.Data.Plugins
	selected := func() bool { plugins.Observe(); return !row.directory && plugins.SelectedFilePath == row.path }
	var line ui.Element
	if row.directory {
		line = ui.Row()
	} else {
		line = ui.ButtonBase().Style(s.Justify(s.Start)).FocusRing(true)
		line.OnClick(func() {
			plugins.SelectFile(row.path, func(err error) {
				if err != nil {
					v.Notifier.Error(locales.PythonPluginsLoadFailed(err.Error()))
				}
			})
		})
	}
	line.Style(s.Width(s.Fill), s.MinHeight(26), s.Align(s.Center), s.Gap(4), s.Padding(0, 6, 0, float32(row.depth)*12+6), s.Radius(func() float32 { return theme.Get().Radius }), s.Dynamic(func() s.Attr {
		t := theme.Get()
		if row.directory {
			return s.TextColor(t.Muted)
		}
		if selected() {
			return s.Of(s.TextColor(t.Primary), s.Background(t.Primary.Alpha(.1)))
		}
		return s.Of(s.TextColor(t.Text), s.Hover(s.Background(t.Elevated)))
	})).Label(row.path).Children(func() {
		icon := lucide.FileCode()
		if row.directory {
			icon = lucide.Folder()
		}
		ui.Icon(icon).Style(s.Width(14), s.Height(14), s.NoShrink(true))
		ui.Text(row.label).Style(s.SingleLine(true), s.Grow(1), s.Basis(0), s.MinWidth(0), apptheme.FontSize(14))
		ui.Show(func() bool { return selected() && plugins.EditorDirty() }, func() { dot(theme) })
	})
}

func (v *View) editorPane(theme nui.Theme) {
	plugins := v.Data.Plugins
	ui.Column().Style(s.Width(s.Fill), s.Grow(3), s.Basis(0), s.MinHeight(0)).Children(func() {
		ui.DynamicOn(func() string { plugins.Observe(); return plugins.SelectedFilePath }, func(path string) {
			if path == "" {
				widgets.EmptyState(theme, func() nui.EmptyOptions {
					return nui.EmptyOptions{Icon: lucide.FileCode(), Title: locales.PythonPluginsNoFileSelected()}
				})
				return
			}
			language := fileLanguage(path)
			editor := widgets.NewCodeView(language, false)
			if language == "python" {
				pythonapi.Attach(editor)
				v.python = editor
				ui.OnCleanup(func() {
					if v.python == editor {
						v.python = nil
					}
				})
			}
			// Plugins commonly open the same path (main.py). Swap its document
			// and edit owner together, without unmounting the native editor.
			type document struct{ id, text string }
			ui.Watch(func() document {
				plugins.ObserveDraft()
				return document{plugins.SelectedPluginID, plugins.EditorContent}
			}, func(next, prev document) {
				if plugins.SelectedFilePath != path {
					return
				}
				if next.id != prev.id {
					id := next.id
					editor.OnChange = func(text string) { plugins.EditFile(id, path, text) }
					editor.ReplaceDocument(next.text)
				} else {
					editor.SetText(next.text)
				}
			})
			ui.Box().Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0), s.Padding(8, 10)).Children(func() { editor.Build(theme, v.Data.Settings.CodeFont) })
		})
		message(theme, func() string { plugins.ObserveDraft(); return plugins.EditorError })
	})
}

func (v *View) detailPane(theme nui.Theme, read func() *store.Plugin) {
	ui.Column().Style(s.Width(s.Fill), s.Grow(2), s.Basis(0), s.MinHeight(0), s.BorderWidth(1, 0, 0, 0), s.BorderColor(func() s.Color { return theme.Get().Border })).Children(func() {
		ui.Box().Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(0, 8)).Children(func() {
			nui.Tabs(theme, v.detailTab, func() []nui.TabItem {
				return []nui.TabItem{{ID: "rules", Label: locales.PythonPluginsRules()}, {ID: "params", Label: locales.PythonPluginsParams()}}
			}, func() nui.TabsOptions {
				return nui.TabsOptions{Label: locales.PythonPluginsRules(), Size: nui.SM, Content: nui.Set(false), Underline: true}
			})
		})
		ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
			ui.DynamicOn(func() string { return read().ID }, func(id string) {
				rules := newRulesPane()
				params := widgets.NewCodeView("json", false)
				ui.DynamicOn(v.detailTab.Get, func(tab string) {
					if tab == "params" {
						v.paramsPane(theme, id, params)
						return
					}
					rules.build(theme, v, id, read)
				})
			})
		})
	})
}

func (v *View) paramsPane(theme nui.Theme, id string, code *widgets.CodeView) {
	plugins := v.Data.Plugins
	ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Padding(6, 10), s.Gap(8)).Children(func() {
		ui.Text(locales.PythonPluginsParamsHint).Style(apptheme.FontSize(12), s.TextColor(func() s.Color { return theme.Get().Muted }), s.Grow(1), s.Basis(0), s.MinWidth(0))
		ui.Row().Style(s.Gap(4)).Children(func() {
			nui.Button(theme, locales.PythonPluginsFormat, nui.ButtonOptions{Variant: nui.Ghost, Color: nui.Neutral, Size: nui.XS, Leading: lucide.TextAlignStart()}).OnClick(v.formatParams)
			nui.Button(theme, locales.PythonPluginsSaveParams, func() nui.ButtonOptions {
				return nui.ButtonOptions{Size: nui.XS, Leading: lucide.Save(), Disabled: !plugins.ParamsDirty(), Loading: plugins.IsMutating("params:save:" + id)}
			}).OnClick(v.saveParams)
		})
	})
	message(theme, func() string { plugins.ObserveDraft(); return plugins.ParamsError })
	code.OnChange = func(text string) { plugins.EditParams(id, text, "") }
	ui.Watch(func() string { plugins.ObserveDraft(); return plugins.ParamsDraft }, func(text, _ string) {
		if plugins.SelectedPluginID == id {
			code.SetText(text)
		}
	})
	ui.Box().Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0), s.Padding(8, 10)).Children(func() { code.Build(theme, v.Data.Settings.CodeFont) })
}

func (v *View) formatParams() {
	plugins := v.Data.Plugins
	if err := store.ValidatePluginParams(plugins.ParamsDraft); err != nil {
		if err.Error() == "plugin params must be a JSON object" {
			plugins.EditParams(plugins.SelectedPluginID, plugins.ParamsDraft, locales.PythonPluginsParamsObjectRequired())
		} else {
			plugins.EditParams(plugins.SelectedPluginID, plugins.ParamsDraft, err.Error())
		}
		return
	}
	plugins.EditParams(plugins.SelectedPluginID, store.PrettyPluginParams(plugins.ParamsDraft), "")
}
