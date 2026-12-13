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

func TestConfirmRunsConfirmAction(t *testing.T) {
	dialog, result := &ConfirmDialog{}, ""
	tester := rendertest.New(t, dialogView(dialog, &Notifier{}), 800, 600)
	dialog.Ask(deleteRequest(&result))
	tester.Frame()
	if !tester.HasText("Delete this?") {
		t.Fatalf("texts %q", tester.Texts())
	}
	if err := tester.Click("Yes"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if result != "confirm" || dialog.Open() {
		t.Fatalf("result %q, open %v", result, dialog.Open())
	}
}

func TestCancelRunsCancelAction(t *testing.T) {
	dialog, result := &ConfirmDialog{}, ""
	tester := rendertest.New(t, dialogView(dialog, &Notifier{}), 800, 600)
	dialog.Ask(deleteRequest(&result))
	tester.Frame()
	if err := tester.Click("No"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if result != "cancel" || dialog.Open() {
		t.Fatalf("result %q, open %v", result, dialog.Open())
	}
}

func TestDismissingCountsAsCancel(t *testing.T) {
	dialog, result := &ConfirmDialog{}, ""
	tester := rendertest.New(t, dialogView(dialog, &Notifier{}), 800, 600)
	dialog.Ask(deleteRequest(&result))
	tester.Frame()
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	if result != "cancel" || dialog.Open() {
		t.Fatalf("result %q, open %v", result, dialog.Open())
	}
}

func TestSecondaryAction(t *testing.T) {
	dialog, result := &ConfirmDialog{}, ""
	tester := rendertest.New(t, dialogView(dialog, &Notifier{}), 800, 600)
	request := deleteRequest(&result)
	request.Secondary = &ConfirmAction{Label: "Discard", Run: func() { result = "discard" }}
	dialog.Ask(request)
	tester.Frame()
	if err := tester.Click("Discard"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if result != "discard" {
		t.Fatalf("result %q", result)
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

func TestNotificationTimeoutsFollowSeverity(t *testing.T) {
	if severityTimeout(SeverityError) <= severityTimeout(SeverityWarning) || severityTimeout(SeverityWarning) <= severityTimeout(SeveritySuccess) {
		t.Fatal("more severe notifications should stay longer")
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

func TestProgressProbeSeesNativeProgress(t *testing.T) {
	// Check the same accessibility probe against a real progress indicator.
	tt := rendertest.New(t, func() { ui.ProgressBar(float64(0.5)) }, 300, 150)
	if _, ok := tt.AccessByRole(ui.RoleProgress, ""); !ok {
		t.Fatal("progress indicator missing from accessibility tree")
	}
}

func TestDefaultTimeouts(t *testing.T) {
	notifier := &Notifier{}
	tester := rendertest.New(t, notifyView(notifier), 1000, 700)
	notifier.Success("Short")
	tester.Frame()
	tester.Advance(1500 * time.Millisecond)
	if !tester.HasText("Short") {
		t.Fatal("success toast left before 1.8 s")
	}
	tester.Advance(2 * time.Second)
	if tester.HasText("Short") {
		t.Fatal("success toast stayed past 1.8 s")
	}
}

func TestWithTimeoutKeepsToastLonger(t *testing.T) {
	notifier := &Notifier{}
	tester := rendertest.New(t, notifyView(notifier), 1000, 700)
	notifier.WithTimeout(8*time.Second).Titled(SeverityWarning, "Import failed", "1 of 2 files failed")
	tester.Frame()
	tester.Advance(7 * time.Second)
	if !tester.HasText("Import failed") {
		t.Fatal("8 s toast left before 7 s")
	}
	tester.Advance(2 * time.Second)
	if tester.HasText("Import failed") {
		t.Fatal("8 s toast stayed past 9 s")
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
			tt.Advance(tc.expected - 250*time.Millisecond)
			if !tt.HasText("Result") || countLabel(tt, "Detail") != 1 || n.Pending() != 0 {
				t.Fatalf("queue %d texts %v", n.Pending(), tt.Texts())
			}
			tt.Advance(time.Second)
			tt.Advance(time.Second)
			if tt.HasText("Result") {
				t.Fatal("toast repeated or failed to expire")
			}
		})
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
