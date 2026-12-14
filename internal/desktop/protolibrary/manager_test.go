package protolibrary

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/internal/rendertest"
	"github.com/josexy/flowlens/internal/desktop/runtime"
	"github.com/josexy/flowlens/internal/desktop/runtime/runtimetest"
	"github.com/josexy/flowlens/internal/desktop/theme"
	"github.com/josexy/flowlens/internal/desktop/widgets"
	"github.com/josexy/flowlens/internal/pkg/database"
	"github.com/josexy/flowlens/internal/pkg/protoschema"
	protoservice "github.com/josexy/flowlens/internal/services/proto_service"
	"github.com/josexy/flowlens/locales"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

func testLibrary(t *testing.T) (*Manager, *runtimetest.Window, string) {
	t.Helper()
	root := t.TempDir()
	db, err := database.OpenAt(filepath.Join(root, "library.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	library, err := protoservice.New(t.Context(), db)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, "Accounts.proto")
	if err := os.WriteFile(file, []byte(`syntax="proto3"; package accounts.v1;
 message Query { int64 id=1; }
 message User { string name=1; }
 service Accounts { rpc Get(Query) returns (User); rpc Watch(Query) returns (stream User); }`), 0600); err != nil {
		t.Fatal(err)
	}
	window := &runtimetest.Window{}
	dispatcher := runtime.NewDispatcher()
	dispatcher.SetMain(window)
	jobs := runtime.NewJobs(dispatcher)
	t.Cleanup(jobs.Close)
	m := New(library, jobs, Host{Pick: func(kind InputKind) ([]string, error) {
		if kind == Directory {
			return []string{root}, nil
		}
		return []string{file}, nil
	}})
	return m, window, file
}

func TestLibraryWaitForSave(t *testing.T) {
	m, window, file := testLibrary(t)
	preview, err := m.Library.Preview(t.Context(), protoservice.NewSet("Accounts", protoservice.Source{
		Roots: []string{filepath.Dir(file)}, Entries: []string{filepath.Base(file)},
	}), nil)
	if err != nil {
		t.Fatal(err)
	}
	var resumed, focused int
	m.Host.Show = func() bool { focused++; return true }
	proceed := func() {
		resumed++
		if m.Saving() || len(m.Sets()) != 1 {
			t.Fatal("quit resumed before publication")
		}
	}
	if m.WaitForSave(proceed) {
		t.Fatal("idle library blocked quit")
	}
	m.run(func(ctx context.Context) (protoservice.Set, error) { return m.Library.Commit(ctx, preview) })
	if !m.WaitForSave(proceed) || !m.WaitForSave(func() { t.Fatal("duplicate quit replaced the first request") }) || resumed != 0 {
		t.Fatal("quit should wait for the pending import")
	}
	m.jobs.Wait()
	window.Drain()
	if resumed != 1 || focused != 0 {
		t.Fatal("successful import did not resume quit once", resumed, focused)
	}
	draft := m.Sets()[0].Clone()
	draft.Name = ""
	m.update(draft)
	if !m.WaitForSave(proceed) {
		t.Fatal("quit ignored the pending rename")
	}
	m.jobs.Wait()
	window.Drain()
	if resumed != 1 || focused != 1 || m.problem.Peek() == "" {
		t.Fatal("failed write should stop quit and show the error")
	}
	draft.Name = "Fixed"
	m.update(draft)
	m.jobs.Wait()
	window.Drain()
	if resumed != 1 || m.Sets()[0].Name != draft.Name {
		t.Fatal("a later save resumed a canceled quit")
	}
}

func TestRenderLibrary(t *testing.T) {
	for _, lang := range []string{"en", "zh-Hans"} {
		for _, mode := range []string{"light", "dark"} {
			t.Run(lang+"-"+mode, func(t *testing.T) {
				i18n.SetLocaleFunc(func() string { return lang })
				t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
				m, window, _ := testLibrary(t)
				jobs, library := m.jobs, m.Library
				var method string
				m.Host.OpenRequest = func(_ protoschema.Ref, path string) { method = path }
				appearance := theme.Appearance{Mode: mode, DisableAnimations: true}
				if lang == "zh-Hans" {
					appearance.PrimaryColor, appearance.NeutralColor = "green", "neutral"
				}
				config := theme.Resolve(appearance).Config
				var tt *ui.Tester
				m.Host.Show = func() bool {
					if tt == nil {
						tt = rendertest.New(t, func() {
							m.Build(widgets.WindowFrame{Custom: true, Title: locales.GrpcLibrary}, func() nui.AppConfig { return config })
						}, 1080, 720)
						tt.SetLocale(lang)
					}
					return true
				}
				m.Open()
				settle := func() {
					for range 3 {
						jobs.Wait()
						window.Drain()
						tt.Frame()
					}
					tt.Advance(time.Second)
				}
				click := func(label string) {
					t.Helper()
					if err := tt.Click(label); err != nil {
						t.Fatalf("%q: %v, %v", label, err, tt.Texts())
					}
					settle()
				}
				settle()
				click(locales.GrpcImportDirectory())
				if !tt.HasText("Accounts.proto") {
					t.Fatal("directory import did not discover source files", tt.Texts())
				}
				click(locales.GrpcClose())
				click(locales.GrpcImportFiles())
				click(locales.GrpcPreview())
				if !tt.HasText(locales.GrpcMethodCount("2")) {
					t.Fatal("expected two RPC methods in the import preview", tt.Texts())
				}
				click(locales.GrpcCommit())
				if len(library.Sets()) != 1 || !tt.HasText("/accounts.v1.Accounts/Watch") || !tt.HasText("Accounts.proto") || !tt.HasText(locales.GrpcAutomatic()) {
					t.Fatal(tt.Texts())
				}
				if _, ok := tt.AccessByRole(ui.RoleButton, locales.CommonDelete()); ok {
					t.Fatal("the details pane still has a second delete button")
				}
				checkTextHover := func(label string) {
					t.Helper()
					text, ok := tt.AccessByRole(ui.RoleText, label)
					if !ok {
						t.Fatalf("missing row text %q", label)
					}
					before := len(tt.Texts())
					tt.MoveTo(text.Bounds.Center())
					tt.Advance(1500 * time.Millisecond)
					if len(tt.Texts()) != before {
						t.Fatalf("hovering %q should not show a tooltip", label)
					}
				}
				checkTextHover(locales.GrpcAutomatic())
				set := m.Sets()[0].Clone()
				set.Name = "Billing"
				set.Bindings = []protoschema.Binding{{Endpoint: "https://api.example.test", Scope: "accounts.v1.Accounts", Enabled: true}}
				m.update(set)
				settle()
				if !tt.HasExactText("https://api.example.test:443") || !tt.HasExactText("accounts.v1.Accounts") || tt.HasText(locales.GrpcAutomatic()) {
					t.Fatal("binding summary did not refresh", tt.Texts())
				}
				rendertest.Shoot(t, tt, fmt.Sprintf("proto-library-%s-%s", lang, mode))
				for _, query := range []string{"ACCOUNTS.proto", " api.example.TEST ", "accounts.v1.Accounts", "Billing"} {
					m.search.Set(query)
					settle()
					if !tt.HasText("/accounts.v1.Accounts/Watch") || tt.HasText(locales.GrpcNoResults()) {
						t.Fatal(query, tt.Texts())
					}
				}
				m.search.Set("absent.example.test")
				settle()
				if !tt.HasText(locales.GrpcNoResults()) || tt.HasText("Accounts.proto") {
					t.Fatal(tt.Texts())
				}
				click(locales.CommonClear())
				if tt.HasText(locales.GrpcNoResults()) || library.Sets()[0].Generation != set.Generation+1 {
					t.Fatal("search altered stored definitions or did not clear")
				}
				// Hold delivery of the write until the in-progress frame has painted.
				m.search.Set("accounts.v1.Accounts")
				settle()
				rename := func(value string) {
					click(locales.CommonName())
					tt.Key(ui.Cmd, ui.KeyA)
					tt.Key(0, ui.KeyBackspace)
					tt.Type(value)
					tt.Frame()
				}
				rename("Invoices")
				methodBounds, ok := tt.Find("/accounts.v1.Accounts/Get")
				if !ok {
					t.Fatal("missing method before save", tt.Texts())
				}
				before := tt.Image()
				save, ok := tt.AccessByRole(ui.RoleButton, locales.CommonSave())
				if !ok {
					t.Fatal("missing save button")
				}
				tt.ClickAt(save.Bounds.Center())
				tt.Frame()
				if pending, ok := tt.AccessByRole(ui.RoleButton, locales.CommonSave()); !ok || !pending.Busy || pending.Bounds != save.Bounds {
					t.Fatal("save should show progress in place", pending, save)
				}
				m.Open()
				if !m.Saving() || m.PreviewReflection(set, nil) {
					t.Fatal("opening the library or a discovery result interrupted a write")
				}
				rendertest.RequireSamePixels(t, before, tt.Image(), methodBounds, "method during save")
				rendertest.Shoot(t, tt, fmt.Sprintf("proto-library-saving-%s-%s", lang, mode))
				settle()
				rendertest.RequireSamePixels(t, before, tt.Image(), methodBounds, "method after save")
				if m.Sets()[0].Name != "Invoices" || m.search.Peek() != "accounts.v1.Accounts" || m.selected.Peek() != set.ID {
					t.Fatal("save lost the selection or search", tt.Texts())
				}
				rename("")
				click(locales.CommonSave())
				field, ok := tt.AccessByRole(ui.RoleTextField, locales.CommonName())
				if m.problem.Peek() == "" || !ok || field.Value != "" || m.Sets()[0].Name != "Invoices" {
					t.Fatal("failed save should keep the draft and last published name", field, tt.Texts())
				}
				rename(set.Name)
				click(locales.CommonSave())
				if m.problem.Peek() != "" || m.Sets()[0].Generation != set.Generation+3 || m.Sets()[0].Name != set.Name {
					t.Fatal("retry did not use the latest generation", tt.Texts())
				}
				click(locales.CommonClear())
				click(locales.GrpcBindings())
				if !tt.HasExactText(locales.GrpcBindingsHint()) {
					t.Fatal("missing explanation of automatic matching", tt.Texts())
				}
				rendertest.Shoot(t, tt, fmt.Sprintf("proto-library-bindings-%s-%s", lang, mode))
				click(locales.GrpcNewBinding())
				click(locales.GrpcClose())
				title, ok := tt.AccessByRole(ui.RoleText, set.Name)
				if !ok {
					t.Fatal("definition title not found", tt.Texts())
				}
				tt.ClickAt(title.Bounds.Center())
				tt.Frame()
				rendertest.Shoot(t, tt, fmt.Sprintf("proto-library-focused-%s-%s", lang, mode))
				if row, ok := tt.AccessByRole(ui.RoleListItem, set.Name); !ok || !row.Selected || !row.Focused {
					t.Fatal("definition did not receive selection and focus", row)
				}
				rendertest.RequireTextInk(t, tt, set.Name, mode == theme.ModeDark)
				click(locales.GrpcSources())
				rendertest.Shoot(t, tt, fmt.Sprintf("proto-library-sources-%s-%s", lang, mode))
				click(locales.CommonRefresh())
				click(locales.GrpcPreview())
				if !tt.HasText(locales.GrpcReplaceDefinition()) || tt.HasText(locales.GrpcCommit()) {
					t.Fatal("refresh should replace the definition in place", tt.Texts())
				}
				preview := m.page.Peek()
				m.Open()
				if m.page.Peek() != preview || m.PreviewReflection(set, nil) {
					t.Fatal("reopening replaced the preview")
				}
				click(locales.GrpcClose())
				click(locales.GrpcMethods())
				click(locales.GrpcOpenRequest())
				if method != "/accounts.v1.Accounts/Get" || !tt.HasText(locales.GrpcSearch()) {
					t.Fatal(method)
				}
				tt.Resize(860, 560)
				m.search.Set("Billing")
				settle()
				rename("Unfinished")
				click(locales.GrpcDeleteDefinition(set.Name))
				if !m.confirmDelete.Open() || m.page.Peek() != nil || !tt.HasText(locales.GrpcRemoveWarning()) ||
					!tt.HasText(locales.GrpcBindings()+" 1") || !tt.HasText(locales.GrpcReferences()+" 0") || m.PreviewReflection(set, nil) {
					t.Fatal("incomplete or interrupted deletion confirmation", tt.Texts())
				}
				rendertest.Shoot(t, tt, fmt.Sprintf("proto-library-delete-%s-%s", lang, mode))
				tt.Key(0, ui.KeyEscape)
				settle()
				if field, ok := tt.AccessByRole(ui.RoleTextField, locales.CommonName()); !ok || field.Value != "Unfinished" ||
					m.confirmDelete.Open() || m.search.Peek() != "Billing" || m.selected.Peek() != set.ID || len(library.Sets()) != 1 {
					t.Fatal("canceling deletion lost the edit or selection", field, tt.Texts())
				}
				m.preview(library.Sets()[0], nil)
				jobs.Wait()
				tt.Close()
				tt = nil
				m.End()
				m.Open()
				settle()
				if m.page.Peek() != nil || m.busy.Peek() || !tt.HasText("/accounts.v1.Accounts/Get") {
					t.Fatal("late preview reopened or window failed to restore")
				}
				long := m.Sets()[0].Clone()
				long.Name = "Accounts and Billing Services for the Production Environment"
				long.Bindings[0].Endpoint = "https://accounts.production.billing.services.example.test:443"
				m.update(long)
				settle()
				checkTextHover(long.Name)
				checkTextHover(long.Bindings[0].Endpoint)
			})
		}
	}
}

func TestRenderLibraryRowActions(t *testing.T) {
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	m, window, file := testLibrary(t)
	m.Host.OpenRequest = func(protoschema.Ref, string) { t.Fatal("opened a disabled definition") }
	schema, err := protoschema.Compile(t.Context(), []string{filepath.Dir(file)}, []string{filepath.Base(file)})
	if err != nil {
		t.Fatal(err)
	}
	var tt *ui.Tester
	appearance := ui.NewSignal(theme.ModeLight)
	m.Host.Show = func() bool {
		if tt == nil {
			tt = rendertest.New(t, func() {
				m.Build(widgets.WindowFrame{Custom: true, Title: locales.GrpcLibrary}, func() nui.AppConfig {
					return theme.Resolve(theme.Appearance{Mode: appearance.Get(), DisableAnimations: true}).Config
				})
			}, 920, 600)
			tt.SetLocale("zh-Hans")
		}
		return true
	}
	settle := func() {
		m.jobs.Wait()
		window.Drain()
		tt.Frame()
		tt.Advance(time.Second)
	}
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err, tt.Texts())
		}
		settle()
	}
	expiring := protoservice.NewSet("Expired", protoservice.Source{ReflectionEndpoint: "https://expired.test"})
	if !m.PreviewReflection(expiring, schema.Data) {
		t.Fatal("cannot preview")
	}
	settle()
	tt.Advance(16 * time.Minute)
	if p := m.page.Peek(); p == nil || p.preview != nil || len(p.set.Summary.Methods) == 0 {
		t.Fatal("expired preview must retain only its displayed summary")
	}
	click(locales.GrpcCommit())
	if m.problem.Peek() == "" || len(m.Sets()) != 0 {
		t.Fatal("expired preview was accepted")
	}
	m.show(nil)
	settle()
	for _, name := range []string{"Production", "Stage A", "Stage B", "Stage C", "Stage D", "Stage E", "Stage F"} {
		endpoint := fmt.Sprintf("https://api%d.example.test", len(m.Sets()))
		draft := protoservice.NewSet(name, protoservice.Source{ReflectionEndpoint: endpoint})
		if !m.PreviewReflection(draft, schema.Data) {
			t.Fatal("discovery did not open the library")
		}
		settle()
		click(locales.GrpcCommit())
	}
	for _, name := range []string{"Stage F", "Stage E"} {
		if row, ok := tt.AccessByRole(ui.RoleListItem, name); !ok || !row.Selected || row.Bounds.Y+row.Bounds.H > 601 {
			t.Fatal("selected definition not in view", name, row)
		}
		click(locales.GrpcDeleteDefinition(name))
		click(locales.CommonDelete())
	}
	tt.Resize(860, 560)
	m.search.Set("Stage")
	settle()
	click("Stage B")
	click(locales.CommonName())
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Unsaved")
	tt.Frame()
	rendertest.ShootThemes(t, tt, "proto-library-rows", func(dark bool) {
		if dark {
			appearance.Set(theme.ModeDark)
		} else {
			appearance.Set(theme.ModeLight)
		}
	})
	check := func(name, draft string, count int) {
		t.Helper()
		row, ok := tt.AccessByRole(ui.RoleListItem, name)
		field, found := tt.AccessByRole(ui.RoleTextField, locales.CommonName())
		if !ok || !row.Selected || !found || field.Value != draft || m.search.Peek() != "Stage" || len(m.Sets()) != count {
			t.Fatalf("want %q selected, draft %q and %d sets, got %v, %v, %v", name, draft, count, row, field, tt.Texts())
		}
	}
	click(locales.GrpcSources())
	tt.Key(0, ui.KeyRight)
	settle()
	if _, ok := tt.AccessByRole(ui.RoleTab, locales.GrpcBindings()); !ok || m.tab.Peek() != "bindings" {
		t.Fatal("arrow keys should move between the definition tabs", tt.Texts())
	}
	click(locales.GrpcAutomatic())
	for _, name := range []string{"Stage D", "Stage B"} {
		label := locales.GrpcEnableDefinition(name)
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		if sw, ok := tt.AccessByRole(ui.RoleSwitch, label); !ok || !sw.Busy || sw.Checked || !m.Saving() {
			t.Fatal("switch should show the pending change", sw)
		}
		settle()
		check("Stage B", "Unsaved", 5)
		if sw, ok := tt.AccessByRole(ui.RoleSwitch, label); !ok || sw.Busy || sw.Checked || m.Saving() {
			t.Fatal("switch did not reflect the saved state", sw)
		}
		if box, ok := tt.AccessByRole(ui.RoleCheckBox, locales.GrpcAutomatic()); !ok || box.Checked {
			t.Fatal("switch lost the pending matching preference", box)
		}
	}
	for _, set := range m.Library.Sets() {
		wantEnabled := set.Name != "Stage B" && set.Name != "Stage D"
		if set.Enabled != wantEnabled || !set.AutoMatch || set.Name == "Unsaved" {
			t.Fatal("toggle saved the wrong fields", set)
		}
	}
	click(locales.GrpcRemove())
	check("Stage B", "Unsaved", 5)
	if box, ok := tt.AccessByRole(ui.RoleCheckBox, locales.GrpcAutomatic()); !ok || box.Checked || !tt.HasExactText(locales.GrpcNoBinding()) {
		t.Fatal("removing a binding should keep the pending matching preference", box, tt.Texts())
	}
	click(locales.GrpcMethods())
	checkRequest := func(label string, disabled bool) {
		t.Helper()
		if b, ok := tt.AccessByRole(ui.RoleButton, label); !ok || b.Disabled != disabled {
			t.Fatalf("expected %q disabled=%v, got %+v", label, disabled, b)
		}
	}
	checkRequest(locales.GrpcOpenRequest(), true)
	click(locales.GrpcEnableDefinition("Stage B"))
	checkRequest(locales.GrpcOpenRequest(), false)
	click(locales.GrpcSources())
	checkRequest(locales.GrpcRequest(), false)
	click(locales.GrpcEnableDefinition("Stage B"))
	checkRequest(locales.GrpcRequest(), true)
	click(locales.GrpcMethods())
	remove := func(name string) {
		t.Helper()
		click(locales.GrpcDeleteDefinition(name))
		if _, ok := tt.AccessByRole(ui.RoleHeading, locales.GrpcDeleteDefinition(name)); !ok {
			t.Fatal("wrong target in confirmation", tt.Texts())
		}
		click(locales.CommonDelete())
	}
	click(locales.GrpcDeleteDefinition("Stage D"))
	click(locales.CommonCancel())
	check("Stage B", "Unsaved", 5)
	// A discovery can arrive independently from the main window.
	if !m.PreviewReflection(m.Sets()[0], schema.Data) {
		t.Fatal("unexpected discovery rejection")
	}
	settle()
	click(locales.GrpcClose())
	check("Stage B", "Unsaved", 5)
	remove("Stage D")
	check("Stage B", "Unsaved", 4)
	remove("Stage B")
	check("Stage C", "Stage C", 3)
	remove("Stage C")
	check("Stage A", "Stage A", 2)
	remove("Stage A")
	if !tt.HasText(locales.GrpcNoResults()) || m.search.Peek() != "Stage" || len(m.Sets()) != 1 {
		t.Fatal("deleting the last match cleared the search or removed another set", tt.Texts())
	}
	click(locales.CommonClear())
	if field, ok := tt.AccessByRole(ui.RoleTextField, locales.CommonName()); !ok || field.Value != "Production" {
		t.Fatal("clearing the filter did not reveal the remaining set", field)
	}
	// Simulate a competing update between displaying a row and changing it.
	if _, err := m.Library.Update(t.Context(), m.Sets()[0]); err != nil {
		t.Fatal(err)
	}
	before := m.Catalog()
	label := locales.GrpcEnableDefinition("Production")
	click(label)
	if sw, ok := tt.AccessByRole(ui.RoleSwitch, label); !ok || !sw.Checked || sw.Busy || m.problem.Peek() == "" || m.Catalog() != before {
		t.Fatal("failed toggle did not restore the published state", sw, tt.Texts())
	}
}
