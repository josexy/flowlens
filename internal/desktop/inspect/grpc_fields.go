package inspect

import (
	"encoding/base64"
	"fmt"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/locales"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
	pr "google.golang.org/protobuf/reflect/protoreflect"
)

// Only enumerate a level after it is opened. Formatting scalar values is
// deferred to visible list rows.
type rpcField struct {
	name   string
	fd     pr.FieldDescriptor
	value  pr.Value
	parent *rpcField
}

func (f *rpcField) expandable() bool {
	switch f.value.Interface().(type) {
	case pr.List, pr.Map, pr.Message:
		return true
	}
	return false
}
func (f *rpcField) children() []*rpcField {
	var children []*rpcField
	add := func(label string, fd pr.FieldDescriptor, v pr.Value) {
		children = append(children, &rpcField{label, fd, v, f})
	}
	switch v := f.value.Interface().(type) {
	case pr.Message:
		v.Range(func(d pr.FieldDescriptor, v pr.Value) bool {
			add(fmt.Sprintf("#%d  %s", d.Number(), d.Name()), d, v)
			return true
		})
		slices.SortFunc(children, func(a, b *rpcField) int { return int(a.fd.Number() - b.fd.Number()) })
	case pr.List:
		for i := 0; i < v.Len(); i++ {
			add(fmt.Sprintf("[%d]", i), f.fd, v.Get(i))
		}
	case pr.Map:
		v.Range(func(k pr.MapKey, v pr.Value) bool { add(k.String(), f.fd.MapValue(), v); return true })
		slices.SortFunc(children, func(a, b *rpcField) int { return strings.Compare(a.name, b.name) })
	}
	return children
}
func (f *rpcField) text() string {
	switch v := f.value.Interface().(type) {
	case pr.Message:
		return string(v.Descriptor().FullName())
	case pr.List:
		return fmt.Sprintf("%s [%d]", f.fd.Kind(), v.Len())
	case pr.Map:
		return fmt.Sprintf("map [%d]", v.Len())
	case []byte:
		text := base64.StdEncoding.EncodeToString(v[:min(120, len(v))])
		if len(v) > 120 {
			text += "…"
		}
		return fmt.Sprintf("bytes [%d]  %s", len(v), text)
	case pr.EnumNumber:
		if d := f.fd.Enum().Values().ByNumber(v); d != nil {
			return fmt.Sprintf("%s (%d)", d.Name(), v)
		}
	case string:
		if len(v) > 240 {
			v = v[:240] + "…"
		}
		return strconv.Quote(v)
	}
	return fmt.Sprintf("%s   %v", f.fd.Kind(), f.value.Interface())
}

func showRPCFields(t nui.Theme, msg pr.Message) {
	level := ui.NewSignal(&rpcField{value: pr.ValueOfMessage(msg)})
	ui.DynamicOn(level.Get, func(parent *rpcField) {
		if parent.parent != nil {
			rpcLine(func() {
				iconButton(t, "grpc-up", lucide.ArrowLeft(), locales.GrpcClose(), false, func() { level.Set(parent.parent) })
				rpcHint(t, func() string { return parent.name })
			})
		}
		children := parent.children()
		if len(children) == 0 {
			ui.Text(locales.GrpcNoFields).Style(s.Padding(10))
			return
		}
		expand := func(f *rpcField) {
			if f.expandable() {
				level.Set(f)
			}
		}
		ui.List(func() []*rpcField { return children }, func(f *rpcField) *rpcField { return f }, func(f *rpcField, row ui.ListRow) {
			ui.Row().Style(s.Width(s.Fill), s.Height(34), s.Padding(0, 10), s.Gap(14), s.Align(s.Center), rpcRowStyle(t, row)).OnClick(func() { expand(f) }).Children(func() {
				ui.Text(f.name).Style(s.SingleLine(true), s.Width(210), s.Shrink(1), s.FontWeight(600))
				ui.Text(f.text()).Style(s.SingleLine(true), s.Grow(1), s.MinWidth(0))
				if f.expandable() {
					ui.Icon(lucide.ChevronRight()).Style(s.Width(14), s.Height(14))
				}
			})
		}).RowHeight(34).Select(ui.NewSignal[*rpcField](nil)).OnActivate(expand).Style(s.Width(s.Fill), s.MinHeight(0), s.Grow(1), s.Basis(0))
	})
}
