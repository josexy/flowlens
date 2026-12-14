package protolibrary

import (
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
	"github.com/josexy/flowlens/internal/pkg/database"
	"github.com/josexy/flowlens/internal/pkg/protoschema"
	protoservice "github.com/josexy/flowlens/internal/services/proto_service"
	"github.com/josexy/flowlens/locales"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

func TestRenderLibrary(t *testing.T) {
	for _, lang := range []string{"en", "zh-Hans"} {
		for _, mode := range []string{"light", "dark"} {
			t.Run(lang+"-"+mode, func(t *testing.T) {
				i18n.SetLocaleFunc(func() string { return lang })
				t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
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
				var method string
				m := New(library, jobs, Host{Pick: func(kind InputKind) ([]string, error) {
					if kind == Directory {
						return []string{root}, nil
					}
					return []string{file}, nil
				}, OpenRequest: func(_ protoschema.Ref, path string) { method = path }})
				appearance := theme.Appearance{Mode: mode, DisableAnimations: true}
				if lang == "zh-Hans" {
					appearance.PrimaryColor, appearance.NeutralColor = "green", "neutral"
				}
				config := theme.Resolve(appearance).Config
				tt := rendertest.New(t, func() {
					palette := theme.Begin(func() nui.AppConfig { return config })
					nui.Button(palette, "Launch", nui.ButtonOptions{}).OnClick(m.Open)
					m.Build(palette)
				}, 1080, 730)
				tt.SetLocale(lang)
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
				click("Launch")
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
				tt.Key(0, ui.KeyEscape)
				settle()
				if m.open.Peek() || m.page.Peek() != nil {
					t.Fatal("Escape did not return to caller")
				}
				click("Launch")
				click(locales.GrpcMethods())
				click(locales.GrpcOpenRequest())
				if method != "/accounts.v1.Accounts/Get" || m.open.Peek() {
					t.Fatal(method)
				}
				m.Open()
				m.preview(library.Sets()[0], nil)
				jobs.Wait()
				m.close()
				settle()
				if m.page.Peek() != nil || m.open.Peek() {
					t.Fatal("late preview reopened")
				}
			})
		}
	}
}
