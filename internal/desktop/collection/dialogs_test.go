package collection

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/logic"
	"github.com/josexy/flowlens/locales"
)

func TestSaveTreeSeparatesExpansionFromDestination(t *testing.T) {
	f := newFixture(t)
	root := f.folder("", "Root")
	child := f.folder(root, "Branch")
	leaf := f.folder(child, "Requests")
	f.request(leaf, "Saved request", "https://example.test/")
	f.folder(child, "Empty")
	f.reload()
	f.data.Collection.LastSelectedFolderID = leaf
	f.view.SaveTab(f.data.Workspace.CreateHTTPRequestTab(logic.DraftNew, nil))
	f.settle()
	f.tester.Advance(time.Second)
	item := func(name string) ui.AccessInfo {
		t.Helper()
		row, ok := f.tester.AccessByRole(ui.RoleTreeItem, name)
		if !ok || row.Offscreen {
			t.Fatalf("missing destination %q", name)
		}
		return row
	}
	if f.has("Saved request") || item("Requests").Expandable || item("Empty").Expandable {
		t.Fatal("folders without subfolders must be leaves in the destination picker")
	}
	branch := item("Branch")
	if !branch.Expanded || !item("Requests").Selected {
		t.Fatal("the remembered folder was not revealed")
	}
	arrow := ui.Point{X: branch.Bounds.X + branch.Bounds.W - 18, Y: branch.Bounds.Center().Y}
	f.tester.ClickAt(arrow)
	f.settle()
	if _, visible := f.tester.AccessByRole(ui.RoleTreeItem, "Requests"); visible || item("Branch").Expanded {
		t.Fatal("clicking the trailing arrow did not collapse the branch")
	}
	if f.view.save.parent.Peek() != leaf || item("Branch").Selected || !f.has("/Root/Branch/Requests") {
		t.Fatal("collapsing a branch changed the selected destination")
	}
	f.tester.ClickCount(arrow, 2)
	f.settle()
	if !item("Requests").Selected || !item("Branch").Expanded {
		t.Fatal("reopening lost the selected folder")
	}
	f.tester.Key(0, ui.KeyHome)
	f.settle()
	if f.view.save.parent.Peek() != leaf || !item("Requests").Selected {
		t.Fatal("keyboard navigation changed the destination before activation")
	}
	f.tester.Key(0, ui.KeyDown)
	f.tester.Key(0, ui.KeySpace)
	f.settle()
	if f.view.save.parent.Peek() != child || !item("Branch").Expanded {
		t.Fatal("Space must select without toggling expansion")
	}
	f.tester.ClickAt(branch.Bounds.Center())
	f.settle()
	if item("Branch").Expanded || !item("Branch").Selected || f.data.Collection.Expanded.PeekLen() != 0 {
		t.Fatal("row click must select and toggle only the dialog branch")
	}
}

func TestSaveTreeRevealsDistantDestination(t *testing.T) {
	f := newFixture(t)
	root := f.folder("", "Root")
	var last string
	for i := range 40 {
		last = f.folder(root, fmt.Sprintf("Folder %02d", i))
	}
	f.reload()
	f.data.Collection.LastSelectedFolderID = last
	f.view.SaveTab(f.data.Workspace.CreateHTTPRequestTab(logic.DraftNew, nil))
	f.settle()
	f.tester.Advance(time.Second)
	if row, ok := f.tester.AccessByRole(ui.RoleTreeItem, "Folder 39"); !ok || !row.Selected || row.Offscreen || row.Bounds.H < 28 {
		t.Fatalf("last destination not fully revealed: %+v", row)
	}
}

func TestCreateChildDialogAutofocusAndFailureRetry(t *testing.T) {
	f := newFixture(t)
	parent := f.folder("", "Parent")
	f.reload()
	f.menu("Parent", locales.ApiCollectionNewChildFolder())
	f.tester.Advance(300 * time.Millisecond)
	if dialog, ok := f.tester.AccessByRole(ui.RoleDialog, locales.ApiCollectionNewChildFolder()); !ok || dialog.Bounds.W != 420 {
		t.Fatalf("child creation dialog = %+v, found %v", dialog, ok)
	}
	f.tester.Type("  Child  ")
	f.backend.createErr = errors.New("disk full")
	f.tester.Key(0, ui.KeyEnter)
	f.settle()
	if !f.view.create.open.Peek() || f.view.create.name.Peek() != "  Child  " || f.view.folderParent != parent || f.view.create.busy.Peek() {
		t.Fatal("failure lost the draft or left creation busy")
	}
	if !f.has(locales.ApiCollectionCreateFolderFailed("disk full")) {
		t.Fatal("missing creation error")
	}
	f.backend.createErr = nil
	f.click(locales.ApiCollectionCreate())
	selected := f.data.Collection.SelectedNodeID
	if f.view.create.open.Peek() || f.data.Collection.ParentOf(selected) != parent || f.data.Collection.NodeName(selected) != "Child" || !f.has("Child") {
		t.Fatal("retry did not create and reveal the trimmed name in its parent")
	}
}

func TestCreateDialogBlocksDuplicateSubmissionAndClosingWhileBusy(t *testing.T) {
	f := newFixture(t)
	f.click(locales.ApiCollectionNewFolder())
	f.tester.Type("Once")
	f.tester.Key(0, ui.KeyEnter)
	// Leave the worker result queued on the main dispatcher while exercising
	// the pending dialog. No backend timing or sleeps are involved.
	f.tester.Frame()
	for _, label := range []string{locales.ApiCollectionCreate(), locales.CommonCancel(), locales.ApiCollectionFolderNamePlaceholder()} {
		if control, ok := f.tester.AccessNamed(label); !ok || !control.Disabled {
			t.Fatalf("%s is not disabled while submitting: %+v", label, control)
		}
	}
	f.tester.Key(0, ui.KeyEnter)
	f.tester.Key(0, ui.KeyEscape)
	f.view.cancelCreate()
	if !f.view.create.open.Peek() || !f.view.create.busy.Peek() {
		t.Fatal("pending creation was dismissed")
	}
	f.settle()
	if f.backend.createCalls != 1 || f.view.create.open.Peek() || !f.has("Once") {
		t.Fatalf("create calls=%d, dialog=%v", f.backend.createCalls, f.view.create.open.Peek())
	}
}

func TestCreateDialogCancelClearsDraft(t *testing.T) {
	for _, closeWith := range []string{"cancel", "close", "escape"} {
		t.Run(closeWith, func(t *testing.T) {
			f := newFixture(t)
			parent := f.folder("", "Parent")
			f.reload()
			f.menu("Parent", locales.ApiCollectionNewChildFolder())
			f.tester.Type("Discard")
			switch closeWith {
			case "cancel":
				f.click(locales.CommonCancel())
			case "close":
				f.click("Close " + locales.ApiCollectionNewChildFolder())
			case "escape":
				f.tester.Key(0, ui.KeyEscape)
				f.settle()
			}
			if f.view.create.open.Peek() || f.view.create.name.Peek() != "" || f.view.folderParent != "" || f.backend.createCalls != 0 {
				t.Fatal("cancel retained a draft or saved a folder")
			}
			f.click(locales.ApiCollectionNewFolder())
			f.tester.Type("Root")
			f.tester.Key(0, ui.KeyEnter)
			f.settle()
			if id := f.data.Collection.SelectedNodeID; id == parent || f.data.Collection.ParentOf(id) != "" {
				t.Fatal("reopening retained the canceled destination")
			}
		})
	}
}

func TestCreateDialogMissingParentDoesNotCreateAtRoot(t *testing.T) {
	f := newFixture(t)
	parent := f.folder("", "Parent")
	f.reload()
	f.menu("Parent", locales.ApiCollectionNewChildFolder())
	f.tester.Type("Child")
	if err := f.service.DeleteNodes([]string{parent}); err != nil {
		t.Fatal(err)
	}
	f.tester.Key(0, ui.KeyEnter)
	f.settle()
	tree, err := f.service.ListCollection()
	if err != nil || len(tree.Folders) != 0 || !f.view.create.open.Peek() || f.view.create.name.Peek() != "Child" || f.view.folderParent != parent {
		t.Fatal("missing parent changed the destination or discarded the draft", err)
	}
}

func TestCreateDialogRejectsWhitespace(t *testing.T) {
	f := newFixture(t)
	f.click(locales.ApiCollectionNewFolder())
	f.tester.Type("   ")
	f.tester.Key(0, ui.KeyEnter)
	f.settle()
	if !f.view.create.open.Peek() || f.backend.createCalls != 0 || !f.has(locales.ApiCollectionFolderNameRequired()) {
		t.Fatal("blank name reached the backend or did not explain the validation")
	}
}

func TestNewFolderInputTakesTypingWithoutClick(t *testing.T) {
	f := newFixture(t)
	f.click(locales.ApiCollectionNewFolder())
	f.tester.Type("Typed")
	f.settle()
	if f.view.create.name.Peek() != "Typed" {
		t.Fatalf("folder name = %q", f.view.create.name.Peek())
	}
	f.tester.Key(0, ui.KeyEnter)
	f.settle()
	if !f.has("Typed") || f.view.create.open.Peek() {
		t.Fatalf("%v", f.tester.Texts())
	}
}

func TestEscapeCancelsFolderCreationDialog(t *testing.T) {
	f := newFixture(t)
	f.click(locales.ApiCollectionNewFolder())
	f.tester.Type("Dropped")
	f.settle()
	f.tester.Key(0, ui.KeyEscape)
	f.settle()
	if f.view.create.open.Peek() || !f.data.Collection.Empty() {
		t.Fatalf("creating %v, rows %+v", f.view.create.open.Peek(), f.data.Collection.Rows())
	}
	if f.has(locales.ApiCollectionFolderNamePlaceholder()) {
		t.Fatal("creation dialog still shown")
	}
}

func TestRenameDialogTakesTypingWithoutClick(t *testing.T) {
	f := newFixture(t)
	f.folder("", "Old")
	f.reload()
	f.menu("Old", locales.ApiCollectionRename())
	f.tester.Key(ui.Cmd, ui.KeyA)
	f.tester.Type("New")
	f.settle()
	f.tester.Key(0, ui.KeyEnter)
	f.settle()
	if !f.has("New") || f.has("Old") {
		t.Fatalf("%v", f.tester.Texts())
	}
}

func TestSaveDialogTakesTypingWithoutClick(t *testing.T) {
	f := newFixture(t)
	folder := f.folder("", "Folder")
	f.reload()
	f.data.Collection.SelectNode(folder)
	key := f.data.Workspace.CreateHTTPRequestTab(logic.DraftNew, nil)
	f.view.SaveTab(key)
	f.settle()
	f.tester.Key(ui.Cmd, ui.KeyA)
	f.tester.Type("Typed request")
	f.settle()
	if f.view.save.name.Peek() != "Typed request" {
		t.Fatalf("name = %q", f.view.save.name.Peek())
	}
}
