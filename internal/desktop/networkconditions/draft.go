// Package networkconditions builds the nonmodal editor for the live proxy.
package networkconditions

import (
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/google/uuid"
	"github.com/josexy/flowlens/internal/desktop/logic"
	"github.com/josexy/flowlens/internal/desktop/store"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	"github.com/josexy/flowlens/internal/pkg/urlpattern"
	conditions "github.com/josexy/flowlens/internal/services/network_condition_service"
	"github.com/josexy/flowlens/locales"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

type rateField struct{ Value, Unit string }
type profileForm struct {
	Name            string
	Down, Up        rateField
	Latency, Jitter string
}

func rateFieldOf(n int64) rateField {
	if n == conditions.Unlimited {
		return rateField{"", "unlimited"}
	}
	if n >= 1000 {
		return rateField{logic.ConditionMbps(n), "Mbps"}
	}
	return rateField{strconv.FormatInt(n, 10), "Kbps"}
}
func formOf(p conditions.Profile) profileForm {
	return profileForm{p.Preset, rateFieldOf(p.DownloadKbps), rateFieldOf(p.UploadKbps), strconv.FormatInt(p.LatencyMS, 10), strconv.FormatInt(p.JitterMS, 10)}
}
func (r rateField) parse() (int64, error) {
	if r.Unit == "unlimited" {
		return conditions.Unlimited, nil
	}
	return conditions.ParseRate(r.Value, r.Unit)
}
func (f profileForm) parse() (conditions.Profile, string) {
	p := conditions.Profile{Preset: f.Name}
	var err error
	if p.DownloadKbps, err = f.Down.parse(); err != nil {
		return p, "down"
	}
	if p.UploadKbps, err = f.Up.parse(); err != nil {
		return p, "up"
	}
	if p.LatencyMS, err = strconv.ParseInt(strings.TrimSpace(f.Latency), 10, 64); err != nil || p.LatencyMS < 0 || p.LatencyMS > conditions.MaxDelayMS {
		return p, "latency"
	}
	if p.JitterMS, err = strconv.ParseInt(strings.TrimSpace(f.Jitter), 10, 64); err != nil || p.Validate() != nil {
		return p, "jitter"
	}
	return p, ""
}

type ruleDraft struct {
	key  string
	rule conditions.Rule
	form profileForm
}
type draft struct {
	revision int64
	mode     string
	global   profileForm
	rows     []*ruleDraft
	selected *ui.Signal[*ruleDraft]
}

func (d *draft) row(id string) *ruleDraft {
	for _, r := range d.rows {
		if r.key == id {
			return r
		}
	}
	return nil
}
func (d *draft) values(enabled bool) (conditions.State, *ruleDraft, string) {
	c := conditions.State{Revision: d.revision, Enabled: enabled, Mode: d.mode}
	p, issue := d.global.parse()
	if issue != "" {
		return c, nil, issue
	}
	c.Global = p
	for _, item := range d.rows {
		r := item.rule
		if r.UnavailableReason == "" {
			if strings.TrimSpace(r.Name) == "" || len(r.Name) > 256 || !utf8.ValidString(r.Name) {
				return c, item, "name"
			}
			r.URLPattern = strings.TrimSpace(r.URLPattern)
			if _, err := urlpattern.Compile(r.URLPattern); err != nil {
				return c, item, "pattern"
			}
			r.Profile, issue = item.form.parse()
			if issue != "" {
				return c, item, issue
			}
		}
		c.Rules = append(c.Rules, r)
	}
	return c, nil, ""
}

type View struct {
	store      *store.ConditionStore
	draft      *ui.Signal[*draft]
	search     *ui.Signal[string]
	version    *ui.Signal[uint64]
	dirty      *ui.Signal[bool]
	applying   *ui.Signal[bool]
	validating *ui.Signal[bool]
	confirm    widgets.ConfirmDialog
	closed     bool
	asking     bool
}

func New(s *store.ConditionStore) *View {
	v := &View{
		store: s, draft: ui.NewSignal((*draft)(nil)), search: ui.NewSignal(""),
		version: ui.NewSignal(uint64(0)), dirty: ui.NewSignal(false),
		applying: ui.NewSignal(false), validating: ui.NewSignal(false),
	}
	v.revert()
	return v
}
func (v *View) End()           { v.closed = true; v.confirm.Cancel() }
func (v *View) Dirty() bool    { return v.dirty.Peek() }
func (v *View) Guarding() bool { return v.asking }
func (v *View) revert() {
	c := v.store.Applied
	if c.Revision < 0 {
		return
	}
	selected := 0
	if old := v.draft.Peek(); old != nil {
		selected = max(0, slices.Index(old.rows, old.selected.Peek()))
	}
	d := &draft{revision: c.Revision, mode: c.Mode, global: formOf(c.Global), selected: ui.NewSignal((*ruleDraft)(nil))}
	for _, r := range c.Rules {
		d.rows = append(d.rows, &ruleDraft{r.ID, r, formOf(r.Profile)})
	}
	if len(d.rows) > 0 {
		d.selected.Set(d.rows[min(selected, len(d.rows)-1)])
	}
	v.draft.Set(d)
	v.dirty.Set(false)
	v.validating.Set(false)
}
func (v *View) change() {
	v.version.Set(v.version.Peek() + 1)
	v.dirty.Set(true)
}
func (v *View) conflict() bool {
	v.store.Observe()
	v.version.Get()
	d := v.draft.Get()
	return d != nil && v.dirty.Get() && d.revision != v.store.Applied.Revision
}
func (v *View) apply(done func()) {
	d := v.draft.Peek()
	if d == nil || !v.store.Ready() || v.conflict() {
		return
	}
	c, row, issue := d.values(v.store.Applied.Enabled)
	if issue != "" {
		v.validating.Set(true)
		if row != nil {
			d.mode = conditions.ByRules
			v.search.Set("")
			d.selected.Set(row)
		} else {
			d.mode = conditions.Global
		}
		v.change()
		return
	}
	v.applying.Set(true)
	v.store.Write(c, func(ok bool) {
		if v.closed {
			return
		}
		v.applying.Set(false)
		if !ok || v.draft.Peek() != d {
			return
		}
		v.revert()
		if done != nil {
			done()
		}
	})
}
func (v *View) add(d *draft) {
	p := conditions.Preset("3g")
	item := &ruleDraft{key: uuid.NewString(), form: formOf(p)}
	item.rule.Name = locales.RewriteRulesNewName()
	item.rule.Method = "ALL"
	v.search.Set("")
	d.rows = append(d.rows, item)
	d.selected.Set(item)
	v.change()
}
func (v *View) remove(d *draft, r *ruleDraft) {
	v.confirm.Ask(widgets.ConfirmRequest{Title: locales.RewriteRulesDelete(), Message: locales.RewriteRulesDeleteConfirm(r.rule.Name), CancelLabel: locales.CommonCancel(), Confirm: widgets.ConfirmAction{Label: locales.CommonDelete(), Color: nui.Error, Run: func() {
		if v.draft.Peek() != d {
			return
		}
		i := slices.Index(d.rows, r)
		if i < 0 {
			return
		}
		d.rows = slices.Delete(d.rows, i, i+1)
		if len(d.rows) == 0 {
			d.selected.Set(nil)
		} else {
			d.selected.Set(d.rows[min(i, len(d.rows)-1)])
		}
		v.change()
	}}})
}

// Guard also protects update restarts. Each prompt owns one continuation.
func (v *View) Guard(update bool, proceed func()) bool {
	if v.asking {
		return true
	}
	if !v.Dirty() {
		return false
	}
	v.asking = true
	msg := locales.NetworkUnsaved()
	if update {
		msg = locales.NetworkRestart()
	}
	v.confirm.Ask(widgets.ConfirmRequest{Title: locales.NetworkTitle(), Message: msg, CancelLabel: locales.CommonCancel(), OnCancel: func() { v.asking = false },
		ConfirmDisabledReason: func() string {
			if v.conflict() {
				return locales.NetworkResolveConflict()
			}
			if v.store.Saving {
				return locales.NetworkSaving()
			}
			if !v.store.Ready() {
				return locales.AppLoading()
			}
			return ""
		},
		Confirm: widgets.ConfirmAction{Label: locales.CommonApply(), Run: func() {
			v.apply(func() { v.asking = false; proceed() })
			v.store.AfterWrite(func(bool) { v.asking = false })
		}},
		Secondary: &widgets.ConfirmAction{Label: locales.NetworkDiscard(), Color: nui.Error, Run: func() { v.asking = false; v.revert(); proceed() }},
	})
	return true
}
