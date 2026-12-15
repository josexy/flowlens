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
	if edit == nil {
		e.Data.Workspace.CreateGRPCTab(proxyservice.NewGRPCDraft())
		return
	}
	draft := proxyservice.NewGRPCDraft()
	draft.Endpoint, _ = proxyservice.GRPCTarget(edit.Entry)
	draft.Schema, draft.Method, draft.JSON = edit.Ref, edit.Path, edit.JSON
	draft.Metadata = proxyservice.CapturedGRPCMetadata(edit.Entry)
	// Wait for confirmation before advancing to the next selected row.
	finish := func(accept bool) {
		var key string
		if accept && (edit.Current == nil || edit.Current()) {
			key = e.Data.Workspace.CreateGRPCTab(draft)
		}
		if edit.Done != nil {
			edit.Done(key, nil)
		}
	}
	if !edit.Unknown {
		finish(true)
		return
	}
	e.Confirm.Ask(widgets.ConfirmRequest{Title: locales.GrpcConfirmation(), Message: locales.GrpcTransfer(), CancelLabel: locales.CommonCancel(),
		Confirm:  widgets.ConfirmAction{Label: locales.GrpcOpenRequest(), Color: nui.Warning, Run: func() { finish(true) }},
		OnCancel: func() { finish(false) }})
}

// Opening a saved definition is local. Even a reflected source requires
// another explicit Discover action to contact the server.
func (e *Editor) OpenGRPCMethod(ref protoschema.Ref, path string) {
	set, ok := e.Host.Inspect.Library.FindEnabled(ref)
	if !ok {
		return
	}
	d := proxyservice.NewGRPCDraft()
	d.Schema, d.Method = ref, path
	if set.Source.ReflectionEndpoint != "" {
		d.Endpoint = set.Source.ReflectionEndpoint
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
	return p.editor.Host.Inspect.Library.FindEnabled(p.g.Draft.Schema)
}

func (p *grpcPane) method() (protoschema.Method, bool) {
	p.observe()
	return p.methodFor(&p.g.Draft)
}

func (p *grpcPane) methodFor(d *proxyservice.GRPCDraft) (protoschema.Method, bool) {
	if set, ok := p.editor.Host.Inspect.Library.FindEnabled(d.Schema); ok {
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

// Both controls edit one endpoint. Only the address field omits the scheme.
func (p *grpcPane) endpointFields() (scheme, address *ui.Signal[string]) {
	endpoint := bindField(&p.requestRows, &p.g.Draft.Endpoint)
	scheme = widgets.EditValue(func() string {
		protocol, _ := logic.SplitGRPCEndpoint(endpoint.Get())
		if protocol == "" {
			return "https"
		}
		return protocol
	}, func(next string) {
		_, host := logic.SplitGRPCEndpoint(endpoint.Peek())
		endpoint.Set(next + "://" + host)
	})
	address = widgets.EditValue(func() string {
		_, host := logic.SplitGRPCEndpoint(endpoint.Get())
		return host
	}, func(next string) {
		if _, current := logic.SplitGRPCEndpoint(endpoint.Peek()); next == current {
			return
		}
		protocol, host := logic.SplitGRPCEndpoint(next)
		if protocol == "" {
			protocol = scheme.Peek()
		}
		endpoint.Set(protocol + "://" + host)
		// Strip a pasted prefix even if the host itself did not change.
		address.Set(host)
	})
	return scheme, address
}

func (p *grpcPane) connection(t nui.Theme, view grpcView) {
	d := &p.g.Draft
	line := requestLine(t, "grpc-connection").Style(s.Wrap(true))
	size := line.Size()
	line.Children(func() {
		ctx := ui.Current()
		schemeWidth := func() float32 {
			if ctx.Locale() == locale.ChineseTag {
				return 5.5 * t.Get().FontSize
			}
			return 8 * t.Get().FontSize
		}
		// Reserve the scheme and proxy toggle before sharing the remaining space.
		fixed := func() float32 { return schemeWidth() + 31 } // 26 for the shield and 5 for its inset.
		scheme, address := p.endpointFields()
		urlField{
			url: address, scheme: scheme, label: locales.GrpcEndpoint,
			leading: func() { widgets.GRPCSchemeSelect(t, scheme).Style(s.Width(schemeWidth)) },
			mitm:    func() bool { p.observe(); return d.ProxyMode == proxyservice.SendRequestProxyModeMITM },
			toggleMITM: func() {
				d.ProxyMode = proxyservice.SendRequestProxyMode(logic.ToggleMITMProxyMode(string(d.ProxyMode), &p.restoreProxy))
				p.commit()
			},
		}.build(t).Style(s.Basis(fixed))
		choices := ui.Row().Key("grpc-selectors").Style(s.Grow(2), s.MinWidth(0), s.Basis(0), s.Align(s.Center), s.Gap(5))
		actions := ui.Row().Style(s.NoShrink(true), s.Align(s.Center), s.Gap(6))
		buttons := actions.Size()
		// Move both selects together. Measure the actions separately because a
		// stream adds buttons, and keep the controls mounted across resizes.
		choices.Style(s.When(func() bool {
			const minFieldWidthEm = 42
			w := size.Get().Width
			return w > 0 && w-buttons.Get().Width < minFieldWidthEm*t.Get().FontSize
		}, s.Order(1), s.Basis(s.Fill)))
		choices.Children(func() { p.selectors(t) })
		actions.Children(func() { p.actions(t, view) })
	})
	ui.Show(func() bool {
		p.activity()
		if !p.g.Running() {
			return false
		}
		// The selectors can be empty while a stream still accepts messages.
		_, available := p.definition()
		current := &p.g.Current
		return !available || d.Endpoint != current.Endpoint || d.Schema != current.Schema || d.Method != current.Method
	}, func() {
		target := func() string {
			p.activity()
			return locales.GrpcActiveCall(strings.TrimSuffix(p.g.Current.Endpoint, "/") + p.g.Current.Method)
		}
		hint := ui.Text(target).Style(s.Width(s.Fill), s.SingleLine(true), s.NoShrink(true), s.Padding(4, 8), s.TextColor(func() s.Color { return t.Get().Muted }))
		nui.Tooltip(t, hint, target, nui.TooltipOptions{})
	})
}

func (p *grpcPane) actions(t nui.Theme, view grpcView) {
	g := p.g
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
}

func (p *grpcPane) selectors(t nui.Theme) {
	const none = "@none"
	library := p.editor.Host.Inspect.Library
	d := &p.g.Draft
	// Resolve against the live library without rewriting a saved draft.
	current := widgets.EditValue(func() string {
		if set, ok := p.definition(); ok {
			return set.ID
		}
		return none
	}, func(id string) {
		if set, ok := library.FindEnabled(protoschema.Ref{SetID: id}); ok {
			d.Schema = set.Ref()
			p.commit()
		}
	})
	definition := nui.Select(t, current, func() []nui.Option[string] {
		options := []nui.Option[string]{{Value: none, Label: locales.GrpcSelectDefinition(), Disabled: true}}
		for _, set := range p.sets() {
			if !set.Enabled {
				continue
			}
			options = append(options, nui.Option[string]{Label: set.Name, Value: set.ID, Disabled: set.Problem != ""})
		}
		return options
	}, func() nui.SelectOptions {
		return nui.SelectOptions{Label: locales.GrpcDefinition(), Size: nui.SM, Leading: lucide.FileCodeCorner()}
	}).Key("grpc-schema").Style(s.Grow(2), s.MinWidth(0), s.Basis(0), s.MinHeight(widgets.RequestLineHeight))
	definition.TooltipTruncated()

	method := ui.NewMemo(func() protoschema.Method {
		m, _ := p.method()
		return m
	})
	selected := widgets.EditValue(func() string {
		if path := method.Get().Path; path != "" {
			return path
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
	slots := nui.Slots{
		nui.Leading: s.TextColor(func() s.Color { return t.Get().Primary }),
		nui.Label:   s.When(func() bool { return selected.Get() != none }, s.Collapse(true), s.Invisible(true)),
	}
	picker := nui.Select(t, selected, func() []nui.Option[string] {
		out := []nui.Option[string]{{Value: none, Label: locales.GrpcSelectMethod(), Disabled: true}}
		if set, ok := library.FindEnabled(protoschema.Ref{SetID: current.Get()}); ok {
			for _, m := range set.Summary.Methods {
				out = append(out, grpcMethodOption(m))
			}
		}
		return out
	}, func() nui.SelectOptions {
		o := nui.SelectOptions{Label: locales.GrpcSelectMethod(), Size: nui.SM, Decoration: nui.Decoration{Slots: slots}}
		if m := method.Get(); m.Path != "" {
			o.Leading = grpcMethodIcon(m)
		}
		return o
	}).Key("grpc-method").Style(s.Grow(3), s.MinWidth(0), s.Basis(0), s.MinHeight(widgets.RequestLineHeight))
	// Replace only the trigger label so the path can ellipsize at the start.
	// Select still owns the full value, keyboard search and the empty prompt.
	picker.Children(func() {
		ui.Show(func() bool { return selected.Get() != none }, func() {
			grpcMethodLabel(t, picker, method.Get)
		})
	})
	if library != nil {
		iconAction(t, "grpc-library", lucide.BookOpen(), locales.GrpcLibrary, nil, library.Open)
		p.discoveryButton(t)
	}
}

func (p *grpcPane) discoveryButton(t nui.Theme) {
	label := func() string {
		p.activity()
		if p.g.Discovering {
			return locales.GrpcCancelDiscovery()
		}
		return locales.GrpcDiscover()
	}
	button := nui.Button(t, "", func() nui.ButtonOptions {
		o := nui.ButtonOptions{Size: nui.SM, Variant: nui.Ghost, Color: nui.Neutral, Leading: lucide.Radar(), Square: true, AccessibleLabel: label()}
		if p.g.Discovering {
			o.Leading, o.Color, o.Variant = lucide.Square(), nui.Error, nui.Soft
		}
		return o
	}).Key("grpc-discover").OnClick(p.discover)
	nui.Tooltip(t, button, label, nui.TooltipOptions{})
}

func grpcMethodIcon(m protoschema.Method) *ui.SVG {
	switch {
	case m.ClientStreaming && m.ServerStreaming:
		return lucide.ArrowRightLeft()
	case m.ClientStreaming:
		return lucide.ChevronsRight()
	case m.ServerStreaming:
		return lucide.ChevronsLeft()
	default:
		return lucide.ArrowRight()
	}
}

func grpcMethodLabel(t nui.Theme, anchor ui.Element, method func() protoschema.Method) {
	ui.Spans(func() []ui.Span {
		value := method().Path
		i := max(0, strings.LastIndexByte(value, '/'))
		return []ui.Span{
			{Text: value[:i], Style: s.TextColor(t.Get().Muted)},
			{Text: value[i:], Style: s.Of(s.TextColor(t.Get().Highlighted), s.FontWeight(500))},
		}
	}).TruncateStart().Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true))
	nui.Tooltip(t, anchor, func() string {
		m := method()
		return protolibrary.Shape(m) + " · " + m.Path
	}, nui.TooltipOptions{MaxWidth: nui.Set(float32(640)), Decoration: nui.Decoration{Slots: nui.Slots{nui.Label: s.SingleLine(false)}}})
}

func grpcMethodOption(m protoschema.Method) nui.Option[string] {
	return nui.Option[string]{Value: m.Path, Label: m.Path, Description: protolibrary.Shape(m), Build: func(t nui.Theme) {
		row := ui.Row().Style(s.Align(s.Center), s.Gap(6), s.Grow(1), s.MinWidth(0))
		row.Children(func() {
			ui.Icon(grpcMethodIcon(m)).Style(s.Size(16), s.NoShrink(true))
			grpcMethodLabel(t, row, func() protoschema.Method { return m })
		})
	}}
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
		if saved, ok := p.definition(); ok && saved.Source.ReflectionEndpoint == ep {
			set = saved
		}
		if !lib.PreviewReflection(set, raw) {
			p.editor.Notifier.Warning(locales.GrpcLibraryBusy())
		}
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
			schema, err := lib.SchemaForCall(ctx, d.Schema)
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
