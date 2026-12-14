package widgets

import (
	"testing"
	"time"

	"github.com/josexy/flowlens/internal/desktop/internal/rendertest"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/internal/menutest"
	nui "github.com/josexy/nuxt-ui-go/ui"
)

func dialogView(dialog *ConfirmDialog, notifier *Notifier) func() {
	config := nui.DefaultApp()
	return func() {
		theme := nui.App(config)
		notifier.Show(theme)
		dialog.Build(theme)
	}
}

func deleteRequest(result *string) ConfirmRequest {
	return ConfirmRequest{
		Title:       "Delete",
		Message:     "Delete this?",
		Confirm:     ConfirmAction{Label: "Yes", Color: nui.Error, Run: func() { *result = "confirm" }},
		CancelLabel: "No",
		OnCancel:    func() { *result = "cancel" },
	}
}

func TestConfirmDialogActions(t *testing.T) {
	for _, tc := range []struct {
		action, want string
	}{
		{"Yes", "confirm"},
		{"No", "cancel"},
		{"Escape", "cancel"},
		{"Discard", "discard"},
	} {
		t.Run(tc.action, func(t *testing.T) {
			dialog, result := &ConfirmDialog{}, ""
			tester := rendertest.New(t, dialogView(dialog, &Notifier{}), 800, 600)
			request := deleteRequest(&result)
			if tc.action == "Discard" {
				request.Secondary = &ConfirmAction{Label: tc.action, Run: func() { result = "discard" }}
			}
			dialog.Ask(request)
			tester.Frame()
			if !tester.HasText("Delete this?") {
				t.Fatalf("texts %q", tester.Texts())
			}
			if tc.action == "Escape" {
				tester.Key(0, ui.KeyEscape)
			} else if err := tester.Click(tc.action); err != nil {
				t.Fatal(err)
			}
			tester.Frame()
			if result != tc.want || dialog.Open() {
				t.Fatalf("result %q, want %q, open %v", result, tc.want, dialog.Open())
			}
		})
	}
}

func TestReplacingAnOpenDialogCancelsIt(t *testing.T) {
	dialog := &ConfirmDialog{}
	first, second := "", ""
	dialog.Ask(deleteRequest(&first))
	dialog.Ask(deleteRequest(&second))
	if first != "cancel" || second != "" || !dialog.Open() {
		t.Fatalf("first %q, second %q, open %v", first, second, dialog.Open())
	}
}

func TestNotificationsAreShownOnce(t *testing.T) {
	notifier := &Notifier{}
	tester := rendertest.New(t, dialogView(&ConfirmDialog{}, notifier), 800, 600)
	notifier.Success("Saved")
	notifier.Titled(SeverityError, "Failed", "Could not save")
	tester.Frame()
	if notifier.Pending() != 0 {
		t.Fatalf("pending %d", notifier.Pending())
	}
	for _, text := range []string{"Saved", "Failed", "Could not save"} {
		if !tester.HasText(text) {
			t.Fatalf("missing %q in %q", text, tester.Texts())
		}
	}
}

func notifyView(notifier *Notifier) func() {
	config := nui.DefaultApp()
	return func() {
		theme := nui.App(config)
		notifier.Show(theme)
	}
}

// RequireTopCenterToast fails unless text is shown centered horizontally
// near the top of a window width wide.
func RequireTopCenterToast(t testing.TB, tester *ui.Tester, text string, width float32) {
	t.Helper()
	rect, ok := tester.Find(text)
	if !ok {
		t.Fatalf("no toast %q in %v", text, tester.Texts())
	}
	center := rect.X + rect.W/2
	if center < width/2-60 || center > width/2+60 || rect.Y > 120 {
		t.Fatalf("toast %q at %+v, want top-center of a %v-wide window", text, rect, width)
	}
}

func TestToastsAreTopCenterWithoutProgress(t *testing.T) {
	notifier := &Notifier{}
	tester := rendertest.New(t, notifyView(notifier), 1000, 700)
	notifier.Success("Saved")
	tester.Frame()
	tester.Frame()
	RequireTopCenterToast(t, tester, "Saved", 1000)
	if _, ok := tester.AccessByRole(ui.RoleProgress, ""); ok {
		t.Fatal("toast shows a progress bar")
	}
}

func TestNotificationExpiryAfterMount(t *testing.T) {
	for _, tc := range []struct {
		name     string
		show     func(*Notifier)
		duration time.Duration
	}{
		{"success", func(n *Notifier) { n.Success("Result") }, 1800 * time.Millisecond},
		{"warning", func(n *Notifier) { n.Warning("Result") }, 3 * time.Second},
		{"error", func(n *Notifier) { n.Error("Result") }, 4 * time.Second},
		{"custom", func(n *Notifier) {
			n.WithTimeout(8*time.Second).Titled(SeverityWarning, "Result", "1 of 2 files failed")
		}, 8 * time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			notifier := &Notifier{}
			tester := rendertest.New(t, notifyView(notifier), 1000, 700)
			tc.show(notifier)
			tester.Frame()
			checkNotificationExpiry(t, tester, tc.duration, "")
		})
	}
}

func TestAutoFocusFocusesRevealedInput(t *testing.T) {
	config := nui.DefaultApp()
	shown, value := ui.NewSignal(false), ui.NewSignal("")
	tester := rendertest.New(t, func() {
		theme := nui.App(config)
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			nui.Button(theme, "Reveal", nui.ButtonOptions{}).OnClick(func() { shown.Set(true) })
			ui.Show(shown, func() {
				nui.Input(theme, value, nui.InputOptions{Placeholder: "Name"}).AutoFocus()
			})
		})
	}, 400, 200)
	tester.Frame()
	if err := tester.Click("Reveal"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	tester.Frame()
	if active, _ := tester.TextInputActive(); !active {
		t.Fatal("revealed input does not have the focus")
	}
	tester.Type("abc")
	tester.Frame()
	if value.Peek() != "abc" {
		t.Fatalf("value = %q", value.Peek())
	}
}

func TestNotificationsQueuedBeforeMountExpireOnce(t *testing.T) {
	for _, tc := range []struct {
		kind              Severity
		timeout, expected time.Duration
	}{
		{SeverityInfo, 0, 1800 * time.Millisecond}, {SeverityWarning, 0, 3 * time.Second},
		{SeverityError, 0, 4 * time.Second}, {SeveritySuccess, 5 * time.Second, 5 * time.Second},
		{SeverityWarning, 8 * time.Second, 8 * time.Second},
	} {
		t.Run(tc.expected.String(), func(t *testing.T) {
			n := &Notifier{}
			n.WithTimeout(tc.timeout).Titled(tc.kind, "Result", "Detail")
			tt := rendertest.New(t, notifyView(n), 600, 400)
			checkNotificationExpiry(t, tt, tc.expected, "Detail")
			if n.Pending() != 0 {
				t.Fatalf("pending notifications = %d", n.Pending())
			}
		})
	}
}

func checkNotificationExpiry(t *testing.T, tt *ui.Tester, duration time.Duration, detail string) {
	t.Helper()
	tt.Advance(duration - 250*time.Millisecond)
	if !tt.HasText("Result") || (detail != "" && countLabel(tt, detail) != 1) {
		t.Fatalf("expected one toast before %s, got %v", duration, tt.Texts())
	}
	tt.Advance(time.Second)
	tt.Advance(time.Second)
	if tt.HasText("Result") {
		t.Fatalf("toast repeated or stayed past %s", duration)
	}
}

func countLabel(tt *ui.Tester, label string) int {
	count := 0
	for _, text := range tt.Texts() {
		if text == label {
			count++
		}
	}
	return count
}

func TestFilteredMenuReturnsFocusWithinDialog(t *testing.T) {
	open, menu, query := ui.NewSignal(false), ui.NewSignal(false), ui.NewSignal("")
	behind := 0
	tt := rendertest.New(t, func() {
		palette := nui.App(nui.DefaultApp())
		ui.Button("Launch").AutoFocus().OnClick(func() { open.Set(true) })
		ui.Shortcut(0, ui.KeyX, func() { behind++ })
		nui.Modal(palette, open, nui.ModalOptions{Title: "Picker"}, func(t nui.Theme) {
			anchor := nui.Button(t, "Choices", nui.ButtonOptions{}).AutoFocus()
			DropdownMenu(t, anchor, menu, func() []nui.MenuItem {
				return []nui.MenuItem{{ID: "one", Label: "example"}}
			}, func() nui.MenuOptions { return nui.MenuOptions{Filter: true, SearchTerm: query} })
		})
	}, 720, 620)
	tt.Key(0, ui.KeyEnter)
	tt.Advance(time.Second)
	if err := tt.Click("Choices"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	tt.Key(0, ui.KeyX)
	tt.Type("x")
	if query.Peek() != "x" || behind != 0 {
		t.Fatalf("query %q background %d", query.Peek(), behind)
	}
	tt.Key(0, ui.KeyEscape)
	if query.Peek() != "" || !menu.Peek() || !open.Peek() {
		t.Fatal("first Escape must clear only the filter")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Advance(time.Second)
	if menutest.Shown(tt) || !open.Peek() || !tt.Focused("Choices") {
		t.Fatalf("dialog focus lost %v", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Advance(time.Second)
	if open.Peek() || !tt.Focused("Launch") {
		t.Fatal("launch button did not regain focus")
	}
}
