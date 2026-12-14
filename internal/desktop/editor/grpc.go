package editor

import (
	"context"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/inspect"
	"github.com/josexy/flowlens/internal/desktop/locale"
	"github.com/josexy/flowlens/internal/desktop/logic"
	"github.com/josexy/flowlens/internal/desktop/protolibrary"
	"github.com/josexy/flowlens/internal/desktop/runtime"
	"github.com/josexy/flowlens/internal/desktop/shortcuts"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	"github.com/josexy/flowlens/internal/pkg/protoschema"
	protoservice "github.com/josexy/flowlens/internal/services/proto_service"
	proxyservice "github.com/josexy/flowlens/internal/services/proxy_service"
	"github.com/josexy/flowlens/locales"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

func (e *Editor) OpenGRPC(edit *inspect.GRPCEdit) {
	draft := proxyservice.NewGRPCDraft()
	if edit != nil {
		draft.Endpoint, _ = proxyservice.GRPCTarget(edit.Entry)
		draft.Schema, draft.Method, draft.JSON = edit.Ref, edit.Path, edit.JSON
		draft.Metadata = proxyservice.CapturedGRPCMetadata(edit.Entry)
		if edit.Unknown {
			e.Confirm.Ask(widgets.ConfirmRequest{Title: locales.GrpcConfirmation(), Message: locales.GrpcTransfer(), CancelLabel: locales.CommonCancel(),
				Confirm: widgets.ConfirmAction{Label: locales.GrpcOpenRequest(), Color: nui.Warning, Run: func() { e.Data.Workspace.CreateGRPCTab(draft) }}})
			return
		}
	}
	e.Data.Workspace.CreateGRPCTab(draft)
}

// Opening a saved definition is local. Even a reflected source requires
// another explicit Discover action to contact the server.
func (e *Editor) OpenGRPCMethod(ref protoschema.Ref, path string) {
	d := proxyservice.NewGRPCDraft()
	d.Schema, d.Method = ref, path
	if lib := e.Host.Inspect.Library; lib != nil {
		for _, set := range lib.Library.Sets() {
			if set.ID != ref.SetID {
				continue
			}
			if set.Source.ReflectionEndpoint != "" {
				d.Endpoint = set.Source.ReflectionEndpoint
			} else if len(set.Bindings) == 1 && set.Bindings[0].Enabled {
				d.Endpoint = set.Bindings[0].Endpoint
			}
		}
	}
	e.Data.Workspace.CreateGRPCTab(d)
}

type grpcPane struct {
	requestRows
	editor             *Editor
	g                  *logic.GRPCEditorState
	split              *ui.Signal[float32]
	body               *widgets.CodeView
	positions          inspect.GRPCPositions
	positionCall       string
	text, restoreProxy string
}

func newGRPCPane(e *Editor, tab *logic.WorkspaceTab) *grpcPane {
	g := tab.GRPC
	p := &grpcPane{editor: e, g: g, split: ui.NewSignal(defaultEditorSplit), body: widgets.NewCodeView("json", false), text: g.Draft.JSON}
	p.doc, p.tabKey = e.Data.Workspace, tab.Key
	p.body.State().OnInput = e.Dispatcher.EditorInput
	p.body.SetText(g.Draft.JSON)
	p.body.OnChange = func(text string) { p.text, g.Draft.JSON = text, text; p.commit() }
	return p
}
func (p *grpcPane) sets() []protoservice.Set {
	if library := p.editor.Host.Inspect.Library; library != nil {
		return library.Sets()
	}
	return nil
}
func (p *grpcPane) definition() (protoservice.Set, bool) {
	p.observe()
	return p.editor.Host.Inspect.Library.Find(p.g.Draft.Schema)
}

func (p *grpcPane) method() (protoschema.Method, bool) {
	p.observe()
	return p.methodFor(&p.g.Draft)
}

func (p *grpcPane) methodFor(d *proxyservice.GRPCDraft) (protoschema.Method, bool) {
	if set, ok := p.editor.Host.Inspect.Library.Find(d.Schema); ok {
		for _, m := range set.Summary.Methods {
			if m.Path == d.Method {
				return m, true
			}
		}
	}
	return protoschema.Method{}, false
}

func (p *grpcPane) canSend() bool {
	p.activity()
	if p.g.Running() {
		return p.g.State.CanSend() && !p.g.Submitting
	}
	_, ok := p.method()
	return ok
}
func (p *grpcPane) send() {
	if !p.canSend() {
		return
	}
	if p.g.Running() {
		p.doc.SendGRPC(p.tabKey, false)
	} else {
		p.doc.InvokeGRPC(p.tabKey)
	}
}
func (p *grpcPane) build(t nui.Theme) {
	p.editor.Dispatcher.Handle(shortcuts.Handler{CommandID: shortcuts.RequestEditorSend,
		When: func() bool { return p.doc.ActiveTab().Key == p.tabKey && p.canSend() }, Run: p.send})
	ui.Watch(p.observe, func(_, _ uint64) {
		if p.text != p.g.Draft.JSON {
			p.text = p.g.Draft.JSON
			p.body.SetText(p.text)
		}
	})
	ui.OnCleanup(func() { p.doc.CancelGRPCDiscovery(p.tabKey) })
	ui.Column().Key("grpc-editor").Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0), s.Background(func() s.Color { return t.Get().Background })).Children(func() {
		view := p.presentation(t)
		p.connection(t, view)
		widgets.PercentSplitter(t, p.split, widgets.SplitOptions{Min: 30, Max: 76}, func() { p.input(t, view) }, func() { p.result(t, view) }).Style(s.Width(s.Fill), s.Height(s.Fill))
	})
}

func (p *grpcPane) connection(t nui.Theme, view grpcView) {
	g, d := p.g, &p.g.Draft
	requestLine(t, "grpc-connection", func() {
		ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Basis(0), s.Align(s.Center), s.Gap(5)).Children(func() {
			scheme := widgets.EditValue(func() string {
				p.observe()
				if strings.HasPrefix(d.Endpoint, "http://") {
					return "http"
				}
				return "https"
			}, func(next string) {
				_, rest, ok := strings.Cut(d.Endpoint, "://")
				if !ok {
					rest = d.Endpoint
				}
				d.Endpoint = next + "://" + rest
				p.commit()
			})
			ctx := ui.Current()
			schemeWidth := func() float32 {
				if ctx.Locale() == locale.ChineseTag {
					return 5.5 * t.Get().FontSize
				}
				return 7 * t.Get().FontSize
			}
			nui.Select(t, scheme, func() []nui.Option[string] {
				return []nui.Option[string]{{Value: "https", Label: locales.GrpcTLS()}, {Value: "http", Label: locales.GrpcPlain()}}
			}, func() nui.SelectOptions {
				return nui.SelectOptions{Label: locales.GrpcTLS(), Size: nui.SM}
			}).Style(s.Width(schemeWidth), s.Shrink(1))
			urlField{url: bindField(&p.requestRows, &d.Endpoint), label: locales.GrpcEndpoint, mitm: func() bool { p.observe(); return d.ProxyMode == proxyservice.SendRequestProxyModeMITM },
				toggleMITM: func() {
					d.ProxyMode = proxyservice.SendRequestProxyMode(logic.ToggleMITMProxyMode(string(d.ProxyMode), &p.restoreProxy))
					p.commit()
				},
			}.build(t)
		})
		ui.Show(func() bool {
			p.activity()
			return view.holding.Get() || !g.Running() || g.State.ClientStreaming && !g.State.HalfClosed
		}, func() {
			label := func() string {
				p.activity()
				if g.Running() {
					if view.holding.Get() {
						return locales.GrpcInvoke()
					}
					return locales.WorkspaceHttpRequestSend()
				}
				if m, ok := p.method(); ok && m.ClientStreaming {
					return locales.GrpcStart()
				}
				return locales.GrpcInvoke()
			}
			b := requestLineButton(t, label, func() nui.ButtonOptions {
				return nui.ButtonOptions{Color: nui.Primary, Leading: lucide.Send(), Disabled: !p.canSend()}
			}).Key("grpc-invoke").Busy(view.holding).Style(s.When(view.holding, s.Disabled(s.Opacity(1)))).OnClick(p.send)
			nui.Tooltip(t, b, label, func() nui.TooltipOptions { return nui.TooltipOptions{Kbds: p.editor.kbds(shortcuts.RequestEditorSend)} })
		})
		ui.Show(func() bool { p.activity(); return g.Running() && g.State.ClientStreaming && !g.State.HalfClosed }, func() {
			requestLineButton(t, locales.GrpcEnd, func() nui.ButtonOptions {
				return nui.ButtonOptions{Color: nui.Neutral, Variant: nui.Outline, Disabled: !p.canSend()}
			}).OnClick(func() { p.doc.SendGRPC(p.tabKey, true) })
		})
		ui.Show(func() bool { p.activity(); return g.Running() && !view.holding.Get() }, func() {
			requestLineButton(t, locales.CommonCancel, func() nui.ButtonOptions {
				return nui.ButtonOptions{Color: nui.Error, Variant: nui.Soft, Leading: lucide.Square()}
			}).OnClick(func() { p.doc.CancelGRPC(p.tabKey) })
		})
	})
}
func (p *grpcPane) selectors(t nui.Theme) {
	const none = "@none"
	library := p.editor.Host.Inspect.Library
	d := &p.g.Draft
	requestLine(t, "grpc-schema", func() {
		// Resolve against the live library without rewriting a saved draft.
		current := widgets.EditValue(func() string {
			if set, ok := p.definition(); ok {
				return set.ID
			}
			return none
		}, func(id string) {
			if set, ok := library.Find(protoschema.Ref{SetID: id}); ok {
				d.Schema = set.Ref()
				p.commit()
			}
		})
		nui.Select(t, current, func() []nui.Option[string] {
			options := []nui.Option[string]{{Value: none, Label: locales.GrpcSelectDefinition(), Disabled: true}}
			for _, set := range p.sets() {
				options = append(options, nui.Option[string]{Label: set.Name, Value: set.ID, Disabled: set.Problem != ""})
			}
			return options
		}, func() nui.SelectOptions {
			return nui.SelectOptions{Label: locales.GrpcDefinition(), Size: nui.SM}
		}).Style(s.Grow(1), s.MinWidth(0), s.Basis(0))
		if library != nil {
			iconAction(t, "grpc-library", lucide.BookOpen(), locales.GrpcLibrary, nil, library.Open)
			nui.Button(t, func() string {
				p.activity()
				if p.g.Discovering {
					return locales.GrpcCancelDiscovery()
				}
				return locales.GrpcDiscover()
			}, func() nui.ButtonOptions {
				p.activity()
				if p.g.Discovering {
					return nui.ButtonOptions{Size: nui.SM, Variant: nui.Outline, Color: nui.Error, Leading: lucide.Square()}
				}
				return nui.ButtonOptions{Size: nui.SM, Variant: nui.Outline, Color: nui.Neutral, Leading: lucide.Radar()}
			}).OnClick(p.discover)
		}
	})
	requestLine(t, "grpc-method", func() {
		selected := widgets.EditValue(func() string {
			if m, ok := p.method(); ok {
				return m.Path
			}
			return none
		}, func(path string) {
			if path == none {
				return
			}
			d.Method = path
			p.doc.UpdateRequestTabTitle(p.tabKey, d.Endpoint+path)
			p.commit()
		})
		nui.Select(t, selected, func() []nui.Option[string] {
			out := []nui.Option[string]{{Value: none, Label: locales.GrpcSelectMethod(), Disabled: true}}
			if set, ok := p.definition(); ok {
				for _, m := range set.Summary.Methods {
					out = append(out, nui.Option[string]{Value: m.Path, Label: m.Path})
				}
			}
			return out
		}, func() nui.SelectOptions {
			return nui.SelectOptions{Label: locales.GrpcSelectMethod(), Size: nui.SM}
		}).Style(s.Grow(1), s.MinWidth(0), s.Basis(0))
		ui.Text(func() string {
			if m, ok := p.method(); ok {
				return protolibrary.Shape(m)
			}
			return ""
		}).Style(s.SingleLine(true), s.TextColor(func() s.Color { return t.Get().Muted }))
	})
	ui.Show(func() bool {
		p.activity()
		p.observe()
		current := &p.g.Current
		return p.g.Running() && (d.Endpoint != current.Endpoint || d.Schema != current.Schema || d.Method != current.Method)
	}, func() {
		target := func() string {
			p.activity()
			return locales.GrpcActiveCall(strings.TrimSuffix(p.g.Current.Endpoint, "/") + p.g.Current.Method)
		}
		hint := ui.Text(target).Style(s.Width(s.Fill), s.SingleLine(true), s.NoShrink(true), s.Padding(4, 8), s.TextColor(func() s.Color { return t.Get().Muted }))
		nui.Tooltip(t, hint, target, nui.TooltipOptions{})
	})
}

func (p *grpcPane) discover() {
	if p.g.Discovering {
		p.doc.CancelGRPCDiscovery(p.tabKey)
		return
	}
	lib := p.editor.Host.Inspect.Library
	p.doc.DiscoverGRPC(p.tabKey, func(endpoint string, raw []byte, err error) {
		if err != nil {
			p.editor.Notifier.Titled(widgets.SeverityError, locales.GrpcReflection(), err.Error())
			return
		}
		ep, err := protoschema.Endpoint(endpoint)
		if err != nil {
			p.editor.Notifier.Error(err.Error())
			return
		}
		set := protoservice.NewSet(ep, protoservice.Source{ReflectionEndpoint: ep})
		for _, saved := range lib.Library.Sets() {
			if saved.ID == p.g.Draft.Schema.SetID && saved.Source.ReflectionEndpoint == ep {
				set = saved
				break
			}
		}
		lib.PreviewReflection(set, raw)
	})
}
func (p *grpcPane) template() {
	d := p.g.Draft
	set, ok := p.definition()
	if !ok {
		return
	}
	lib := p.editor.Host.Inspect.Library.Library
	run := func() {
		runtime.Run(p.editor.Data.Runtime.Jobs, "workspace:"+p.tabKey+":template", func(ctx context.Context) (string, error) {
			schema, err := lib.Schema(ctx, d.Schema)
			if err != nil {
				return "", err
			}
			return schema.Template(d.Method)
		}, func(body string, err error) {
			now := p.g.Draft
			current, ok := p.definition()
			if !ok || current.Digest != set.Digest || now.Schema != d.Schema || now.Method != d.Method || now.JSON != d.JSON || p.doc.FindTab(p.tabKey) == nil {
				return
			}
			if err != nil {
				p.editor.Notifier.Error(err.Error())
				return
			}
			p.g.Draft.JSON = body
			p.commit()
		})
	}
	if d.JSON != "" && strings.TrimSpace(d.JSON) != "{}" {
		p.editor.Confirm.Ask(widgets.ConfirmRequest{Title: locales.GrpcTemplate(), Message: locales.GrpcReplace(), CancelLabel: locales.CommonCancel(), Confirm: widgets.ConfirmAction{Label: locales.GrpcTemplate(), Color: nui.Warning, Run: run}})
	} else {
		run()
	}
}
