package widgets

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/flowlens/locales"
	"github.com/josexy/nuxt-ui-go/icons/lucide"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

// Above these sizes, read-only text is shown plain: wrapped capture payloads
// are otherwise costly to highlight and lay out.
const (
	LargeTextThreshold = 512 * 1024
	LongLineThreshold  = 128 * 1024
)

// RequiresPlainText reports whether text is too large to highlight.
func RequiresPlainText(text string) bool {
	if ui.UTF16Len(text) >= LargeTextThreshold {
		return true
	}
	if len(text) < LongLineThreshold {
		return false
	}
	for line := range strings.SplitSeq(text, "\n") {
		if ui.UTF16Len(strings.TrimSuffix(line, "\r")) >= LongLineThreshold {
			return true
		}
	}
	return false
}

// CodeView shows or edits text with syntax highlighting. It belongs to one
// window, because it keeps scroll position and selections.
type CodeView struct {
	state    editor.State
	language string
	version  uint64
	large    bool
	wrap     *ui.Signal[bool]

	// OnChange receives the text after the user edits it.
	OnChange func(text string)
}

// NewCodeView returns an empty view of a language, named as the old editor
// named it: json, xml, html, javascript, css, python, and so on.
func NewCodeView(language string, readOnly bool) *CodeView {
	return NewCodeViewWithWrap(language, readOnly, false)
}

// NewCodeViewWithWrap sets the initial wrapping mode before the view is mounted.
func NewCodeViewWithWrap(language string, readOnly, wrap bool) *CodeView {
	view := &CodeView{language: language, wrap: ui.NewSignal(wrap)}
	view.state.Buffer = editor.NewBuffer("")
	view.state.ReadOnly = readOnly
	view.state.SoftWrap = wrap
	// The native default starts at three digits and widens as a stream grows.
	view.state.GutterDigits = 6
	// As 1.0.5's Monaco: scrolling stops at the last line.
	view.state.NoScrollPastEnd = true
	view.applyLanguage()
	return view
}

func languageByID(id string) *editor.Language {
	names := map[string]string{
		"json": "JSON", "xml": "XML", "html": "HTML", "javascript": "JavaScript", "typescript": "TypeScript",
		"css": "CSS", "python": "Python", "yaml": "YAML", "markdown": "Markdown", "shell": "Shell",
	}
	if name, ok := names[strings.ToLower(id)]; ok {
		return editor.LanguageNamed(name)
	}
	return nil
}

func (v *CodeView) applyLanguage() {
	// Read-only text shows no whitespace markers, even when selected.
	if v.state.ReadOnly {
		v.state.Whitespace = editor.WhitespaceNone
	} else {
		v.state.Whitespace = editor.WhitespaceSelection
	}
	language := languageByID(v.language)
	if v.state.ReadOnly && v.large {
		language = nil
	}
	// Raw HTTP and streamed text have no syntax language. Keep their gutter
	// unchanged when an append crosses either plain-text threshold.
	v.state.NoFolding = v.state.ReadOnly && language == nil
	v.state.Buffer.SetLanguage(language)
}

// SetText replaces the text, without an undo step and without OnChange.
func (v *CodeView) SetText(text string) {
	if v.state.ReadOnly {
		// Reset keeps the buffer's version log, including old complete texts.
		// A read-only replacement has no edits to preserve.
		v.ReplaceDocument(text)
		return
	}
	// An echoed edit must not discard selection or undo history.
	if v.state.Buffer.Len() == len(text) && v.Text() == text {
		return
	}
	v.large = RequiresPlainText(text)
	v.state.Buffer.Reset(text)
	v.version = v.state.Buffer.Version()
	v.applyLanguage()
	v.state.Refresh()
}

// ReplaceDocument keeps the editor mounted but starts a new buffer, even
// when two documents have identical text. Selection and undo belong to it.
func (v *CodeView) ReplaceDocument(text string) {
	v.large = RequiresPlainText(text)
	v.state.Buffer = editor.NewBuffer(text)
	v.version = v.state.Buffer.Version()
	v.applyLanguage()
	v.state.Select(0, 0)
	v.state.Refresh()
}

// AppendText adds text at the end, as a stream delivers it.
func (v *CodeView) AppendText(text string) {
	if text == "" {
		return
	}
	buffer := v.state.Buffer
	edit := editor.Edit{Start: buffer.Len(), End: buffer.Len(), Text: text}
	if v.state.ReadOnly {
		// Streamed output is not a user edit: preserve the existing text and
		// selection without retaining an undo step for each received chunk.
		buffer.EditRemote(edit)
		buffer.MarkSaved()
	} else {
		buffer.Edit(edit)
	}
	v.version = buffer.Version()
	if !v.large && buffer.Len() >= LongLineThreshold && RequiresPlainText(buffer.String()) {
		v.large = true
		v.applyLanguage()
	}
	v.state.Refresh()
}

// Text returns the current text.
func (v *CodeView) Text() string { return v.state.Buffer.String() }

// SetLanguage changes the highlighting language.
func (v *CodeView) SetLanguage(language string) {
	if v.language != language {
		v.language = language
		v.applyLanguage()
		v.state.Refresh()
	}
}

// SetReadOnly changes whether the text can be edited.
func (v *CodeView) SetReadOnly(readOnly bool) {
	if v.state.ReadOnly != readOnly {
		v.state.ReadOnly = readOnly
		v.applyLanguage()
		v.state.Refresh()
	}
}

// SetWordWrap changes whether long lines wrap.
func (v *CodeView) SetWordWrap(wrap bool) {
	if v.state.SoftWrap == wrap {
		return
	}
	v.state.SoftWrap = wrap
	v.state.Refresh()
	v.wrap.Set(wrap)
}

// WordWrap reports whether long lines wrap.
func (v *CodeView) WordWrap() bool { return v.wrap.Get() }

// PlainText reports whether the text is shown without highlighting because of
// its size.
func (v *CodeView) PlainText() bool { return v.state.ReadOnly && v.large }

// State returns the editor state, for options such as completions.
func (v *CodeView) State() *editor.State { return &v.state }

// Build fills the pane, leaving focus and accessibility on the editor.
func (v *CodeView) Build(palette nui.Theme, font func() ui.Font) ui.Element {
	var element ui.Element
	ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0), s.BorderWidth(1), s.BorderColor(func() s.Color { return palette.Get().Border }), s.Overflow(s.Clip)).Children(func() {
		element = v.BuildUnframed(font)
	})
	return element
}

// BuildUnframed keeps the document mounted across changes to its appearance.
func (v *CodeView) BuildUnframed(font func() ui.Font) ui.Element {
	c := ui.Current()
	type appearance struct {
		native *ui.Theme
		font   ui.Font
	}
	ui.Watch(func() appearance { return appearance{c.Theme(), font()} }, func(a, _ appearance) {
		f := a.font
		v.state.Font = editor.Font{Family: f.Family, Size: f.Size, Weight: f.Weight, Italic: f.Italic, Features: f.Features}
		v.state.LineHeight = 18.0 / 13.0
		v.state.Theme = theme.Editor(a.native)
		v.state.Refresh()
	})
	// editor.View reads the locale once for its internal commands. Keep that
	// read local so changing the language never rebuilds the surrounding form.
	element := ui.Untrack(func() ui.Element { return editor.View(&v.state) })
	// MyGo beta.12 detaches the editor before a dialog's exit animation
	// blurs it. Run blur while its context is still live. Cleanups run in
	// reverse order, so this must be registered after editor.View.
	ui.OnCleanup(func() {
		if element.Valid() && element.Focused() {
			element.IgnoreInput(true)
		}
	})
	finishComposition := v.protectComposition(element)
	ui.Watch(v.state.Version, func(_, _ uint64) {
		// The code editor writes preedit text directly to the buffer. Repair
		// a canceled replacement before publishing its final version.
		finishComposition()
		version := v.state.Buffer.Version()
		if version == v.version {
			return
		}
		v.version = version
		if !v.state.ReadOnly && v.OnChange != nil {
			v.OnChange(v.Text())
		}
	})
	return element.Style(s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0))
}

// WordWrapButton toggles soft wrapping of view, highlighted while on.
func WordWrapButton(palette nui.Theme, view *CodeView) {
	button := nui.Button(palette, "", func() nui.ButtonOptions {
		color := nui.Neutral
		if view.WordWrap() {
			color = nui.Primary
		}
		return nui.ButtonOptions{Variant: nui.Ghost, Color: color, Size: nui.SM, Square: true, Leading: lucide.TextWrap(), AccessibleLabel: locales.CommonWordWrap()}
	})
	button.OnClick(func() { view.SetWordWrap(!view.WordWrap()) })
	nui.Tooltip(palette, button, locales.CommonWordWrap, nui.TooltipOptions{})
}
