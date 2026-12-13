package store

import (
	"errors"
	"testing"

	"github.com/josexy/flowlens/internal/desktop/runtime/runtimetest"
)

type pluginEnabledBackend struct{ PluginBackend }

func (pluginEnabledBackend) SetPluginEnabled(id string, enabled bool) (*Plugin, error) {
	return &Plugin{ID: id, Enabled: enabled}, nil
}

func TestPluginEnabledPendingValueSurvivesJoinedCompletion(t *testing.T) {
	rt := NewRuntime()
	window := &runtimetest.Window{}
	rt.Dispatcher.SetMain(window)
	t.Cleanup(rt.Close)
	s := NewPluginsStore(rt, pluginEnabledBackend{}, PluginEvents{})
	s.Plugins = []*Plugin{{ID: "first"}}
	finished := 0
	s.SetPluginEnabled("first", true, func(_ *Plugin, err error) {
		if err != nil {
			t.Error(err)
		}
		finished++
		s.SetPluginEnabled("first", false, func(_ *Plugin, err error) {
			if err != nil {
				t.Error(err)
			}
			finished++
		})
	})
	s.SetPluginEnabled("first", false, func(_ *Plugin, err error) {
		if err != nil {
			t.Error(err)
		}
		finished++
		if s.PluginEnabled("first") || !s.plugin("first").Enabled {
			t.Error("joined completion cleared the next write's pending value")
		}
	})
	if !s.PluginEnabled("first") || s.plugin("first").Enabled {
		t.Fatal("pending value replaced the saved snapshot or a duplicate replaced the target")
	}
	for range 3 {
		rt.Jobs.Wait()
		window.Drain()
	}
	if finished != 3 || s.PluginEnabled("first") || len(s.enabledTargets) != 0 {
		t.Fatal("enable writes did not settle", finished)
	}
}

type pluginFilesBackend struct {
	PluginBackend
	files   []string
	listErr error
}

func (b *pluginFilesBackend) GetPlugin(id string) (*Plugin, error) {
	return &Plugin{ID: id, ParamsJSON: "{}"}, nil
}
func (b *pluginFilesBackend) ListPluginFiles(string) ([]string, error) { return b.files, b.listErr }
func (b *pluginFilesBackend) ReadPluginFile(_, path string) (*PluginFile, error) {
	return &PluginFile{Path: path, Content: "saved"}, nil
}
func (b *pluginFilesBackend) RenamePluginFile(id, _, _ string) (*Plugin, error) {
	return &Plugin{ID: id}, nil
}
func (b *pluginFilesBackend) DeletePluginFile(id, _ string) (*Plugin, error) {
	return &Plugin{ID: id}, nil
}

func pluginFilesStore(t *testing.T) (*PluginsStore, *runtimetest.Window) {
	t.Helper()
	rt := NewRuntime()
	window := &runtimetest.Window{}
	rt.Dispatcher.SetMain(window)
	t.Cleanup(rt.Close)
	s := NewPluginsStore(rt, &pluginFilesBackend{files: []string{"main.py", "extra.py"}}, PluginEvents{})
	s.SelectedPluginID, s.editorPluginID, s.SelectedFilePath = "first", "first", "extra.py"
	s.selectedFiles["first"] = "extra.py"
	s.EditorContent, s.SavedEditor = "draft", "saved"
	return s, window
}

func TestPluginNavigationCommitsOnlyTheLatestWorkspace(t *testing.T) {
	s, window := pluginFilesStore(t)
	s.Plugins = []*Plugin{{ID: "first"}, {ID: "second"}, {ID: "third"}}
	s.EditParams("first", "params draft", "")
	var finished int
	done := func(err error) {
		if err != nil {
			t.Error(err)
		}
		finished++
	}
	settle := func() {
		for range 3 {
			s.rt.Jobs.Wait()
			window.Drain()
		}
	}
	s.SelectPlugin("second", done)
	if s.HighlightedPluginID() != "second" || !s.LoadingWorkspace || s.EditorContent != "draft" || s.SelectedPluginID != "first" {
		t.Fatal("the previous workspace was cleared before the next one was ready")
	}
	s.SelectPlugin("first", done)
	settle()
	if finished != 2 || s.LoadingWorkspace || s.SelectedPluginID != "first" || s.EditorContent != "draft" {
		t.Fatal("returning to the visible plugin did not cancel the pending switch")
	}
	s.SelectPlugin("second", done)
	s.SelectPlugin("third", done)
	settle()
	if finished != 4 || s.SelectedPluginID != "third" || s.SelectedFilePath != "main.py" || s.EditorContent != "saved" {
		t.Fatal("an obsolete plugin replaced the latest selection")
	}
	backend := s.backend.(*pluginFilesBackend)
	backend.listErr = errors.New("files unavailable")
	var failure error
	s.SelectPlugin("second", func(err error) { failure = err })
	settle()
	if failure == nil || s.LoadingWorkspace || s.HighlightedPluginID() != "third" || s.EditorContent != "saved" {
		t.Fatal("failed navigation left a stale or empty workspace")
	}
	backend.listErr = nil
	s.SelectPlugin("first", done)
	settle()
	if s.SelectedFilePath != "extra.py" || s.EditorContent != "draft" || s.ParamsDraft != "params draft" {
		t.Fatal("navigation lost the previous file or parameter draft")
	}
}

func TestPluginFileRefreshFinishesSupersededCallbacksAndKeepsDraft(t *testing.T) {
	s, window := pluginFilesStore(t)
	finished := 0
	done := func(err error) {
		if err != nil {
			t.Error(err)
		}
		finished++
	}
	// A mutation's refresh and a registry notification can arrive together.
	s.loadFiles("first", false, done)
	s.loadFiles("first", true, done)
	for range 4 {
		s.rt.Jobs.Wait()
		window.Drain()
	}
	if finished != 2 || s.EditorContent != "draft" || !s.EditorDirty() {
		t.Fatalf("callbacks = %d, content = %q, dirty = %v", finished, s.EditorContent, s.EditorDirty())
	}
}

func TestPluginFileRefreshPreservesEditsMadeDuringRead(t *testing.T) {
	s, window := pluginFilesStore(t)
	s.EditorContent = s.SavedEditor
	finished := false
	s.loadFile("first", "extra.py", true, func(err error) {
		if err != nil {
			t.Error(err)
		}
		finished = true
	})
	s.EditorContent = "typed during refresh"
	s.rt.Jobs.Wait()
	window.Drain()
	if !finished || s.EditorContent != "typed during refresh" || !s.EditorDirty() {
		t.Fatalf("finished = %v, content = %q", finished, s.EditorContent)
	}
}

func TestPluginFileMutationsDoNotChangeAnotherPluginEditor(t *testing.T) {
	for _, operation := range []string{"rename", "delete"} {
		t.Run(operation, func(t *testing.T) {
			s, window := pluginFilesStore(t)
			finished := false
			done := func(_ *Plugin, err error) {
				if err != nil {
					t.Error(err)
				}
				finished = true
			}
			if operation == "rename" {
				s.RenameFile("renamed.py", done)
			} else {
				s.DeleteFile(done)
			}
			// Switch before the completed background operation reaches the UI.
			s.SelectedPluginID, s.editorPluginID, s.SelectedFilePath = "second", "second", "main.py"
			s.EditorContent = "second draft"
			s.rt.Jobs.Wait()
			window.Drain()
			if !finished || s.SelectedFilePath != "main.py" || s.EditorContent != "second draft" {
				t.Fatalf("finished = %v, path = %q, content = %q", finished, s.SelectedFilePath, s.EditorContent)
			}
		})
	}
}

func TestPluginFileDeleteDoesNotRestoreDeletedDraft(t *testing.T) {
	s, window := pluginFilesStore(t)
	s.editorDrafts[pluginDraftKey("first", "main.py")] = pluginDraft{content: "main draft", saved: "saved"}
	s.backend.(*pluginFilesBackend).files = []string{"main.py"}
	finished := false
	s.DeleteFile(func(_ *Plugin, err error) {
		if err != nil {
			t.Error(err)
		}
		finished = true
	})
	for range 4 {
		s.rt.Jobs.Wait()
		window.Drain()
	}
	if !finished || s.SelectedFilePath != "main.py" || s.EditorContent != "main draft" {
		t.Fatalf("finished = %v, path = %q, content = %q", finished, s.SelectedFilePath, s.EditorContent)
	}
	if _, ok := s.editorDrafts[pluginDraftKey("first", "extra.py")]; ok {
		t.Fatal("deleted file draft survived")
	}
}

func TestPluginFileSwitchStashesTypingUntilReadCompletes(t *testing.T) {
	s, window := pluginFilesStore(t)
	done := func(err error) {
		if err != nil {
			t.Error(err)
		}
	}
	s.SelectFile("main.py", done)
	s.EditFile("first", "extra.py", "edited during navigation")
	s.rt.Jobs.Wait()
	window.Drain()
	if s.SelectedFilePath != "main.py" || s.EditorContent != "saved" {
		t.Fatal("wrong destination", s.SelectedFilePath)
	}
	s.SelectFile("extra.py", done)
	if s.EditorContent != "edited during navigation" || !s.EditorDirty() {
		t.Fatal("latest edit was lost", s.EditorContent)
	}
}
