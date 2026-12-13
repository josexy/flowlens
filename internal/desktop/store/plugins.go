package store

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	pathpkg "path"
	"slices"
	"strconv"
	"strings"

	"github.com/josexy/flowlens/internal/desktop/runtime"
	pythonpluginservice "github.com/josexy/flowlens/internal/services/python_plugin_service"
)

// Plugin types of the Python plugin service.
type (
	Plugin              = pythonpluginservice.Plugin
	PluginRule          = pythonpluginservice.Rule
	PluginRuntimeStatus = pythonpluginservice.RuntimeStatus
	PluginFile          = pythonpluginservice.ManagedPluginFile
	PluginRegistryEvent = pythonpluginservice.RegistryEvent
	PluginStatusEvent   = pythonpluginservice.StatusEvent
)

// PluginBackend manages Python plugins.
type PluginBackend interface {
	ListPlugins() ([]*Plugin, error)
	GetPlugin(id string) (*Plugin, error)
	CreatePlugin(input pythonpluginservice.CreatePluginInput) (*Plugin, error)
	UpdatePlugin(id string, input pythonpluginservice.UpdatePluginInput) (*Plugin, error)
	UpdatePluginParams(id, params string) (*Plugin, error)
	DeletePlugin(id string) error
	ReorderPlugins(ids []string) error
	SetPluginEnabled(id string, enabled bool) (*Plugin, error)
	ValidatePlugin(id string) (*Plugin, error)
	ReloadPlugin(id string) (*Plugin, error)
	ListPluginFiles(id string) ([]string, error)
	ReadPluginFile(id, path string) (*PluginFile, error)
	CreatePluginFile(id, path string) (*Plugin, error)
	WritePluginFile(id, path, content string) (*Plugin, error)
	RenamePluginFile(id, oldPath, newPath string) (*Plugin, error)
	DeletePluginFile(id, path string) (*Plugin, error)
	CreateRule(id string, input pythonpluginservice.CreateRuleInput) (*PluginRule, error)
	UpdateRule(id, ruleID string, input pythonpluginservice.UpdateRuleInput) (*PluginRule, error)
	DeleteRule(id, ruleID string) error
	ReorderRules(id string, ruleIDs []string) error
	GetRuntimeStatus() (*PluginRuntimeStatus, error)
	OpenPluginsDirectory() error
	OpenPluginDirectory(id string) error
}

// PluginEvents publish plugin and runtime changes.
type PluginEvents struct {
	Registry Topic[PluginRegistryEvent]
	Status   Topic[PluginStatusEvent]
}

type pluginDraft struct {
	content, saved, err string
}

// PluginsStore holds the Python plugins and their editors.
type PluginsStore struct {
	changes
	drafts       changes
	subscription uint64
	rt           Runtime
	backend      PluginBackend
	connect      PluginEvents

	Plugins          []*Plugin
	SelectedPluginID string
	Files            []string
	SelectedFilePath string
	EditorContent    string
	SavedEditor      string
	EditorError      string
	editorPluginID   string
	ParamsDraft      string
	SavedParams      string
	ParamsError      string
	Runtime          *PluginRuntimeStatus
	LoadingPlugins   bool
	LoadingWorkspace bool
	Error            string
	Version          uint64

	active         map[string]bool
	enabledTargets map[string]bool
	waiters        map[string][]func(any, error)
	selectedFiles  map[string]string
	editorDrafts   map[string]pluginDraft
	paramsDrafts   map[string]pluginDraft

	pendingPluginID   string
	workspaceSequence uint64

	listSequence, pluginSequence, filesSequence, fileSequence, statusSequence int
	readSequence                                                              uint64
	refreshing                                                                bool
	pendingEvents                                                             []PluginRegistryEvent
	off                                                                       func()
	lastRegistry, lastStatus                                                  uint64
	initialized                                                               bool
}

// NewPluginsStore returns an unloaded store.
func NewPluginsStore(rt Runtime, backend PluginBackend, connect PluginEvents) *PluginsStore {
	return &PluginsStore{rt: rt, backend: backend, connect: connect, ParamsDraft: "{}", SavedParams: "{}", active: map[string]bool{}, enabledTargets: map[string]bool{}, waiters: map[string][]func(any, error){},
		selectedFiles: map[string]string{}, editorDrafts: map[string]pluginDraft{}, paramsDrafts: map[string]pluginDraft{}}
}

// SelectedPlugin returns the plugin on show.
func (s *PluginsStore) SelectedPlugin() *Plugin { s.Observe(); return s.plugin(s.SelectedPluginID) }

// HighlightedPluginID follows navigation while the current workspace still
// owns its files and drafts.
func (s *PluginsStore) HighlightedPluginID() string {
	s.Observe()
	if s.pendingPluginID != "" {
		return s.pendingPluginID
	}
	return s.SelectedPluginID
}

// ObserveDraft follows editor content independently from registry ordering.
func (s *PluginsStore) ObserveDraft() { s.Observe(); s.drafts.Observe() }

// EditFile ignores a retiring editor's event after navigation.
func (s *PluginsStore) EditFile(id, path, content string) {
	if id == "" || path == "" || id != s.editorPluginID || path != s.SelectedFilePath || id != s.SelectedPluginID {
		return
	}
	s.EditorContent, s.EditorError = content, ""
	s.drafts.publish()
}

// EditParams applies changes to the active plugin only.
func (s *PluginsStore) EditParams(id, text, message string) {
	if id == "" || id != s.SelectedPluginID {
		return
	}
	s.ParamsDraft, s.ParamsError = text, message
	s.drafts.publish()
}

func (s *PluginsStore) plugin(id string) *Plugin {
	index := slices.IndexFunc(s.Plugins, func(plugin *Plugin) bool { return plugin.ID == id })
	if index < 0 {
		return nil
	}
	return s.Plugins[index]
}

// EditorDirty reports whether the open file has unsaved edits.
func (s *PluginsStore) EditorDirty() bool {
	s.ObserveDraft()
	return s.SelectedFilePath != "" && s.EditorContent != s.SavedEditor
}

// ParamsDirty reports whether the params have unsaved edits.
func (s *PluginsStore) ParamsDirty() bool { s.ObserveDraft(); return s.ParamsDraft != s.SavedParams }

// IsMutating reports whether a keyed change is running.
func (s *PluginsStore) IsMutating(key string) bool { s.Observe(); return s.active[key] }

func pluginMutationKey(kind string, parts ...string) string {
	return strings.Join(append([]string{kind}, parts...), ":")
}

func pluginDraftKey(id, path string) string { return id + "\x00" + path }

func sortPluginRules(rules []*PluginRule) []*PluginRule {
	result := slices.DeleteFunc(slices.Clone(rules), func(rule *PluginRule) bool { return rule == nil })
	slices.SortStableFunc(result, func(left, right *PluginRule) int {
		if left.SortOrder != right.SortOrder {
			return left.SortOrder - right.SortOrder
		}
		return strings.Compare(left.ID, right.ID)
	})
	return result
}

func normalizePlugin(plugin *Plugin) *Plugin {
	copied := *plugin
	copied.Rules = sortPluginRules(plugin.Rules)
	return &copied
}

func sortPlugins(plugins []*Plugin) {
	slices.SortStableFunc(plugins, func(left, right *Plugin) int {
		if left.SortOrder != right.SortOrder {
			return left.SortOrder - right.SortOrder
		}
		return strings.Compare(left.ID, right.ID)
	})
}

// PrettyPluginParams indents valid JSON and leaves anything else alone.
func PrettyPluginParams(value string) string {
	var out bytes.Buffer
	if err := json.Indent(&out, []byte(strings.TrimSpace(value)), "", "  "); err != nil {
		return value
	}
	return out.String()
}

// ValidatePluginParams checks that params are a JSON object.
func ValidatePluginParams(value string) error {
	var decoded any
	if err := json.Unmarshal([]byte(value), &decoded); err != nil {
		return err
	}
	if _, ok := decoded.(map[string]any); !ok {
		return errors.New("plugin params must be a JSON object")
	}
	return nil
}

func (s *PluginsStore) upsert(value *Plugin) *Plugin {
	if value == nil {
		return nil
	}
	plugin := normalizePlugin(value)
	next := slices.DeleteFunc(slices.Clone(s.Plugins), func(item *Plugin) bool { return item.ID == plugin.ID })
	next = append(next, plugin)
	sortPlugins(next)
	s.Plugins = next
	s.Version++
	return plugin
}

func (s *PluginsStore) stashEditor() {
	if s.editorPluginID == "" || s.SelectedFilePath == "" {
		return
	}
	s.editorDrafts[pluginDraftKey(s.editorPluginID, s.SelectedFilePath)] = pluginDraft{s.EditorContent, s.SavedEditor, s.EditorError}
}

func (s *PluginsStore) stashParams(id string) {
	if id != "" {
		s.paramsDrafts[id] = pluginDraft{s.ParamsDraft, s.SavedParams, s.ParamsError}
	}
}

func (s *PluginsStore) restoreParams(plugin *Plugin) {
	if draft, ok := s.paramsDrafts[plugin.ID]; ok && draft.content != draft.saved {
		s.ParamsDraft, s.SavedParams, s.ParamsError = draft.content, draft.saved, draft.err
		return
	}
	delete(s.paramsDrafts, plugin.ID)
	value := PrettyPluginParams(plugin.ParamsJSON)
	s.ParamsDraft, s.SavedParams, s.ParamsError = value, value, ""
}

func (s *PluginsStore) clearEditor() {
	s.displayFile("", "", pluginDraft{})
}

func (s *PluginsStore) displayFile(id, path string, draft pluginDraft) {
	s.editorPluginID, s.SelectedFilePath = id, path
	s.EditorContent, s.SavedEditor, s.EditorError = draft.content, draft.saved, draft.err
}

func runPlugin[T any](s *PluginsStore, job string, work func() (T, error), done func(T, error)) {
	// Reads reject stale data with their own sequence checks, but must still
	// finish their callbacks (dialogs and registry refreshes depend on them).
	// Reusing a Jobs key would silently discard a superseded read's callback.
	s.readSequence++
	s.publish()
	runtime.Run(s.rt.Jobs, "plugins:"+job+":"+strconv.FormatUint(s.readSequence, 10), func(context.Context) (T, error) { return work() }, func(value T, err error) { defer s.publish(); done(value, err) })
}

// mutate runs one change per key; a second call joins the first.
func mutate[T any](s *PluginsStore, key string, work func() (T, error), after func(T, error) (T, error), done func(T, error)) {
	if s.active[key] {
		s.waiters[key] = append(s.waiters[key], func(value any, err error) {
			typed, _ := value.(T)
			done(typed, err)
		})
		return
	}
	s.active[key] = true
	s.publish()
	runtime.Run(s.rt.Jobs, "plugins:mutate:"+key, func(context.Context) (T, error) { return work() }, func(value T, err error) {
		defer s.publish()
		finish := func(result T, failure error) {
			delete(s.active, key)
			waiters := s.waiters[key]
			delete(s.waiters, key)
			done(result, failure)
			for _, waiter := range waiters {
				waiter(result, failure)
			}
		}
		if after != nil {
			value, err = after(value, err)
		}
		finish(value, err)
	})
}

// LoadPlugins reads the list.
func (s *PluginsStore) LoadPlugins(done func(error)) {
	s.listSequence++
	sequence := s.listSequence
	s.LoadingPlugins, s.Error = true, ""
	runPlugin(s, "list", s.backend.ListPlugins, func(values []*Plugin, err error) {
		if sequence != s.listSequence {
			if done != nil {
				done(nil)
			}
			return
		}
		s.LoadingPlugins = false
		if err != nil {
			s.Error = err.Error()
			if done != nil {
				done(err)
			}
			return
		}
		plugins := make([]*Plugin, 0, len(values))
		for _, value := range values {
			if value != nil {
				plugins = append(plugins, normalizePlugin(value))
			}
		}
		sortPlugins(plugins)
		s.Plugins = plugins
		s.Version++
		if s.plugin(s.SelectedPluginID) == nil {
			s.stashEditor()
			s.stashParams(s.SelectedPluginID)
			s.SelectedPluginID = ""
			if len(plugins) > 0 {
				s.SelectedPluginID = plugins[0].ID
			}
			s.Files = nil
			s.clearEditor()
			if len(plugins) == 0 {
				s.ParamsDraft, s.SavedParams, s.ParamsError = "{}", "{}", ""
			} else {
				s.restoreParams(plugins[0])
			}
		}
		if done != nil {
			done(nil)
		}
	})
}

func (s *PluginsStore) loadPlugin(id string, done func(error)) {
	if id == "" {
		done(nil)
		return
	}
	s.pluginSequence++
	sequence := s.pluginSequence
	runPlugin(s, "plugin", func() (*Plugin, error) { return s.backend.GetPlugin(id) }, func(value *Plugin, err error) {
		if sequence != s.pluginSequence || s.SelectedPluginID != id {
			done(nil)
			return
		}
		if err != nil {
			done(err)
			return
		}
		if plugin := s.upsert(value); plugin != nil {
			draft, drafted := s.paramsDrafts[plugin.ID]
			paramsDirty := s.SelectedPluginID == plugin.ID && s.ParamsDirty()
			if !paramsDirty && (!drafted || draft.content == draft.saved) {
				pretty := PrettyPluginParams(plugin.ParamsJSON)
				s.ParamsDraft, s.SavedParams, s.ParamsError = pretty, pretty, ""
				delete(s.paramsDrafts, plugin.ID)
			}
		}
		done(nil)
	})
}

func (s *PluginsStore) loadFile(id, path string, force bool, done func(error)) {
	s.fileSequence++
	sequence := s.fileSequence
	if id == "" || path == "" {
		s.clearEditor()
		done(nil)
		return
	}
	key := pluginDraftKey(id, path)
	if draft, ok := s.editorDrafts[key]; ok && !force {
		if s.SelectedPluginID == id {
			s.displayFile(id, path, draft)
		}
		done(nil)
		return
	}
	runPlugin(s, "file", func() (*PluginFile, error) { return readPluginFile(s.backend, id, path) }, func(value *PluginFile, err error) {
		if sequence != s.fileSequence || s.SelectedPluginID != id || s.selectedFiles[id] != path {
			done(nil)
			return
		}
		if err != nil {
			done(err)
			return
		}
		// A registry refresh may have started while the editor was clean.
		// Preserve text entered while its file read was in flight.
		if s.editorPluginID == id && s.SelectedFilePath == path && s.EditorDirty() {
			s.stashEditor()
			done(nil)
			return
		}
		// A user can keep typing until a different file finishes loading.
		if s.editorPluginID == id && s.SelectedFilePath != value.Path {
			s.stashEditor()
		}
		delete(s.editorDrafts, key)
		s.displayFile(id, value.Path, pluginDraft{content: value.Content, saved: value.Content})
		done(nil)
	})
}

func readPluginFile(backend PluginBackend, id, path string) (*PluginFile, error) {
	file, err := backend.ReadPluginFile(id, path)
	if err != nil {
		return nil, err
	}
	if file == nil {
		return nil, errors.New("read plugin file returned no content")
	}
	return file, nil
}

func pluginFiles(values []string, preferred string) ([]string, string) {
	files := slices.Clone(values)
	slices.Sort(files)
	switch {
	case slices.Contains(files, preferred):
		return files, preferred
	case slices.Contains(files, "main.py"):
		return files, "main.py"
	case len(files) > 0:
		return files, files[0]
	default:
		return files, ""
	}
}

func (s *PluginsStore) loadFiles(id string, reloadClean bool, done func(error)) {
	if s.SelectedPluginID != id {
		done(nil)
		return
	}
	if id == "" {
		s.Files = nil
		s.clearEditor()
		done(nil)
		return
	}
	s.filesSequence++
	sequence := s.filesSequence
	runPlugin(s, "files", func() ([]string, error) { return s.backend.ListPluginFiles(id) }, func(values []string, err error) {
		if sequence != s.filesSequence || s.SelectedPluginID != id {
			done(nil)
			return
		}
		if err != nil {
			done(err)
			return
		}
		files, path := pluginFiles(values, s.selectedFiles[id])
		s.Files = files
		s.selectedFiles[id] = path
		if path == "" {
			s.clearEditor()
			done(nil)
			return
		}
		s.stashEditor()
		draft, drafted := s.editorDrafts[pluginDraftKey(id, path)]
		editorDirty := s.editorPluginID == id && s.SelectedFilePath == path && s.EditorContent != s.SavedEditor
		force := reloadClean && !editorDirty && (!drafted || draft.content == draft.saved)
		s.loadFile(id, path, force, done)
	})
}

// Read the workspace in one job so switching plugins never publishes an
// empty editor between the previous document and the new one.
func (s *PluginsStore) loadWorkspace(id string, done func(error)) {
	type workspace struct {
		plugin *Plugin
		files  []string
		path   string
		file   *PluginFile
	}
	s.workspaceSequence++
	sequence, prior := s.workspaceSequence, s.plugin(id)
	s.pendingPluginID, s.LoadingWorkspace = id, true
	backend, preferred := s.backend, s.selectedFiles[id]
	_, drafted := s.editorDrafts[pluginDraftKey(id, preferred)]
	runPlugin(s, "workspace", func() (workspace, error) {
		plugin, err := backend.GetPlugin(id)
		if err != nil {
			return workspace{}, err
		}
		values, err := backend.ListPluginFiles(id)
		if err != nil {
			return workspace{}, err
		}
		files, path := pluginFiles(values, preferred)
		result := workspace{plugin: plugin, files: files, path: path}
		if path != "" && (path != preferred || !drafted) {
			result.file, err = readPluginFile(backend, id, path)
		}
		return result, err
	}, func(next workspace, err error) {
		if sequence != s.workspaceSequence {
			done(nil)
			return
		}
		s.pendingPluginID, s.LoadingWorkspace = "", false
		plugin := s.plugin(id)
		if plugin == nil || next.plugin == nil {
			done(err)
			return
		}
		// Keep a newer registry or mutation result that arrived during I/O.
		if plugin == prior {
			plugin = s.upsert(next.plugin)
		}
		s.stashEditor()
		if id != s.SelectedPluginID {
			s.stashParams(s.SelectedPluginID)
			s.pluginSequence++
			s.filesSequence++
			s.fileSequence++
			s.SelectedPluginID = id
			s.restoreParams(plugin)
		} else if !s.ParamsDirty() {
			s.restoreParams(plugin)
		}
		s.Files, s.selectedFiles[id] = next.files, next.path
		// A save can finish during navigation. Take the latest draft on the
		// main thread, including its updated saved text and any error.
		if draft, ok := s.editorDrafts[pluginDraftKey(id, next.path)]; ok {
			s.displayFile(id, next.path, draft)
		} else if next.file != nil {
			s.displayFile(id, next.file.Path, pluginDraft{content: next.file.Content, saved: next.file.Content})
		} else {
			s.clearEditor()
		}
		done(err)
	})
}

// SelectPlugin shows a plugin, keeping the drafts of the last one.
func (s *PluginsStore) SelectPlugin(id string, done func(error)) {
	if id == "" || id == s.HighlightedPluginID() {
		done(nil)
		return
	}
	if id == s.SelectedPluginID && s.SelectedFilePath != "" {
		// Returning to the visible plugin cancels an unfinished switch.
		s.workspaceSequence++
		s.pendingPluginID, s.LoadingWorkspace = "", false
		s.publish()
		done(nil)
		return
	}
	s.loadWorkspace(id, done)
}

// SelectFile opens a file of the selected plugin.
func (s *PluginsStore) SelectFile(path string, done func(error)) {
	defer s.publish()
	id := s.SelectedPluginID
	if id == "" || path == "" || path == s.SelectedFilePath {
		done(nil)
		return
	}
	s.stashEditor()
	s.selectedFiles[id] = path
	s.loadFile(id, path, false, done)
}

// LoadRuntimeStatus reads whether the runtime is ready.
func (s *PluginsStore) LoadRuntimeStatus(done func(error)) {
	s.statusSequence++
	sequence := s.statusSequence
	runPlugin(s, "status", s.backend.GetRuntimeStatus, func(value *PluginRuntimeStatus, err error) {
		if sequence == s.statusSequence && err == nil {
			s.Runtime = value
		}
		done(err)
	})
}

func (s *PluginsStore) drainRegistry() {
	if len(s.pendingEvents) == 0 {
		s.refreshing = false
		return
	}
	events := s.pendingEvents
	s.pendingEvents = nil
	prior := s.SelectedPluginID
	s.LoadPlugins(func(err error) {
		if err != nil {
			s.refreshing = false
			return
		}
		selected := s.SelectedPluginID
		touched, files := false, false
		for _, event := range events {
			if event.PluginID == selected && selected != "" {
				touched = true
				files = files || event.Change == "files_changed"
			}
		}
		next := func(error) { s.drainRegistry() }
		switch {
		case prior != selected && selected != "":
			s.loadWorkspace(selected, next)
		case !touched:
			s.drainRegistry()
		case files:
			s.loadFiles(selected, true, next)
		default:
			s.loadPlugin(selected, next)
		}
	})
}

func (s *PluginsStore) onRegistry(event PluginRegistryEvent) {
	if event.EventID <= s.lastRegistry {
		return
	}
	s.lastRegistry = event.EventID
	s.pendingEvents = append(s.pendingEvents, event)
	if !s.refreshing {
		s.refreshing = true
		s.drainRegistry()
	}
}

func (s *PluginsStore) onStatus(event PluginStatusEvent) {
	if event.EventID <= s.lastStatus {
		return
	}
	s.lastStatus = event.EventID
	status := event.Status
	s.statusSequence++
	s.Runtime = &status
	s.publish()
}

// Initialize follows changes and loads the plugins once.
func (s *PluginsStore) Initialize() {
	if s.initialized {
		return
	}
	s.initialized = true
	if s.connect.Registry != nil && s.connect.Status != nil {
		generation := s.subscription
		post := func(fn func()) {
			s.rt.Dispatcher.Post(func() {
				if s.initialized && s.subscription == generation {
					fn()
				}
			})
		}
		offRegistry := s.connect.Registry.Subscribe(func(event PluginRegistryEvent) { post(func() { s.onRegistry(event) }) })
		offStatus := s.connect.Status.Subscribe(func(event PluginStatusEvent) { post(func() { s.onStatus(event) }) })
		s.off = func() { offRegistry(); offStatus() }
	}
	report := func(err error) {
		if err != nil {
			s.Error = err.Error()
		}
	}
	s.LoadRuntimeStatus(report)
	s.LoadPlugins(func(err error) {
		report(err)
		if s.SelectedPluginID != "" {
			s.loadWorkspace(s.SelectedPluginID, report)
		}
	})
}

// Cleanup stops following changes.
func (s *PluginsStore) Cleanup() {
	s.subscription++
	s.initialized = false
	if s.off != nil {
		s.off()
		s.off = nil
	}
}

// CreatePlugin adds a plugin and shows it.
func (s *PluginsStore) CreatePlugin(name, description string, done func(*Plugin, error)) {
	mutate(s, "plugin:create", func() (*Plugin, error) {
		return s.backend.CreatePlugin(pythonpluginservice.CreatePluginInput{Name: name, Description: description, ParamsJSON: "{}"})
	}, nil, func(value *Plugin, err error) {
		if err != nil {
			done(nil, err)
			return
		}
		plugin := s.upsert(value)
		if plugin == nil {
			done(nil, errors.New("create plugin returned no plugin"))
			return
		}
		s.SelectPlugin(plugin.ID, func(err error) { done(plugin, err) })
	})
}

func (s *PluginsStore) upsertAfter(message string) func(*Plugin, error) (*Plugin, error) {
	return func(value *Plugin, err error) (*Plugin, error) {
		if err != nil {
			return nil, err
		}
		plugin := s.upsert(value)
		if plugin == nil {
			return nil, errors.New(message)
		}
		return plugin, nil
	}
}

// UpdateMetadata changes a plugin's name and description.
func (s *PluginsStore) UpdateMetadata(id, name, description string, done func(*Plugin, error)) {
	current := s.plugin(id)
	if current == nil {
		done(nil, errors.New("plugin not found"))
		return
	}
	params := current.ParamsJSON
	mutate(s, pluginMutationKey("plugin:update", id), func() (*Plugin, error) {
		return s.backend.UpdatePlugin(id, pythonpluginservice.UpdatePluginInput{Name: name, Description: description, ParamsJSON: params})
	}, s.upsertAfter("update plugin returned no plugin"), done)
}

// DeletePlugin removes a plugin and its files.
func (s *PluginsStore) DeletePlugin(id string, done func(error)) {
	mutate(s, pluginMutationKey("plugin:delete", id), func() (struct{}, error) {
		return struct{}{}, s.backend.DeletePlugin(id)
	}, nil, func(_ struct{}, err error) {
		if err != nil {
			done(err)
			return
		}
		s.Plugins = slices.DeleteFunc(slices.Clone(s.Plugins), func(plugin *Plugin) bool { return plugin.ID == id })
		s.Version++
		for key := range s.editorDrafts {
			if strings.HasPrefix(key, id+"\x00") {
				delete(s.editorDrafts, key)
			}
		}
		delete(s.paramsDrafts, id)
		delete(s.selectedFiles, id)
		if s.SelectedPluginID != id {
			done(nil)
			return
		}
		s.SelectedPluginID = ""
		s.Files = nil
		s.clearEditor()
		if len(s.Plugins) == 0 {
			done(nil)
			return
		}
		selected := s.Plugins[0]
		s.SelectedPluginID = selected.ID
		s.restoreParams(selected)
		s.loadWorkspace(selected.ID, done)
	})
}

func (s *PluginsStore) reloadOnFailure(err error) {
	if err != nil {
		s.LoadPlugins(nil)
	}
}

func (s *PluginsStore) changePlugin(key, message string, work func() (*Plugin, error), done func(*Plugin, error)) {
	mutate(s, key, work, s.upsertAfter(message), func(plugin *Plugin, err error) {
		s.reloadOnFailure(err)
		done(plugin, err)
	})
}

// SetPluginEnabled turns a plugin on or off.
func (s *PluginsStore) SetPluginEnabled(id string, enabled bool, done func(*Plugin, error)) {
	key := pluginMutationKey("plugin:enabled", id)
	finish := done
	if !s.IsMutating(key) {
		s.enabledTargets[id] = enabled
		finish = func(plugin *Plugin, err error) {
			delete(s.enabledTargets, id)
			done(plugin, err)
		}
	}
	s.changePlugin(key, "update plugin state returned no plugin", func() (*Plugin, error) {
		return s.backend.SetPluginEnabled(id, enabled)
	}, finish)
}

// PluginEnabled displays the requested switch value until persistence finishes.
// The plugin snapshot remains authoritative for execution and failure recovery.
func (s *PluginsStore) PluginEnabled(id string) bool {
	if enabled, pending := s.enabledTargets[id]; pending {
		return enabled
	}
	plugin := s.plugin(id)
	return plugin != nil && plugin.Enabled
}

// ValidatePlugin checks a plugin's saved files.
func (s *PluginsStore) ValidatePlugin(id string, done func(*Plugin, error)) {
	s.changePlugin(pluginMutationKey("plugin:validate", id), "validation returned no plugin", func() (*Plugin, error) {
		return s.backend.ValidatePlugin(id)
	}, done)
}

// ReloadPlugin reloads a plugin from its saved files.
func (s *PluginsStore) ReloadPlugin(id string, done func(*Plugin, error)) {
	s.changePlugin(pluginMutationKey("plugin:reload", id), "reload returned no plugin", func() (*Plugin, error) {
		return s.backend.ReloadPlugin(id)
	}, done)
}

// SetOrderLocal arranges the list before the order is saved.
func (s *PluginsStore) SetOrderLocal(ordered []*Plugin) {
	next := make([]*Plugin, len(ordered))
	for index, plugin := range ordered {
		copied := *plugin
		copied.SortOrder = index
		next[index] = &copied
	}
	s.Plugins = next
	s.Version++
	s.publish()
}

// ReorderPlugins saves the plugin order.
func (s *PluginsStore) ReorderPlugins(ids []string, done func(error)) {
	ids = slices.Clone(ids)
	previous := slices.Clone(s.Plugins)
	ordered := make([]*Plugin, 0, len(ids))
	for _, id := range ids {
		if plugin := s.plugin(id); plugin != nil {
			ordered = append(ordered, plugin)
		}
	}
	s.SetOrderLocal(ordered)
	mutate(s, "plugin:reorder", func() (struct{}, error) { return struct{}{}, s.backend.ReorderPlugins(ids) }, nil, func(_ struct{}, err error) {
		if err != nil {
			s.LoadPlugins(func(loadErr error) {
				if loadErr != nil {
					s.Plugins = previous
				}
				done(err)
			})
			return
		}
		done(nil)
	})
}

// SaveFile writes the open file.
func (s *PluginsStore) SaveFile(done func(*Plugin, error)) {
	id, path := s.SelectedPluginID, s.SelectedFilePath
	if id == "" || path == "" {
		done(nil, errors.New("select a plugin file before saving"))
		return
	}
	content, savedBefore := s.EditorContent, s.SavedEditor
	key := pluginDraftKey(id, path)
	s.EditorError = ""
	mutate(s, pluginMutationKey("file:save", id, path), func() (*Plugin, error) {
		return s.backend.WritePluginFile(id, path, content)
	}, func(value *Plugin, err error) (*Plugin, error) {
		var plugin *Plugin
		if err == nil {
			if plugin = s.upsert(value); plugin == nil {
				err = errors.New("save returned no plugin")
			}
		}
		current := s.SelectedPluginID == id && s.SelectedFilePath == path
		if err != nil {
			if current {
				s.EditorError = err.Error()
				s.stashEditor()
			} else {
				draft, drafted := s.editorDrafts[key]
				if !drafted {
					draft = pluginDraft{content: content, saved: savedBefore}
				}
				draft.err = err.Error()
				s.editorDrafts[key] = draft
			}
			return nil, err
		}
		if current {
			s.SavedEditor = content
			s.editorDrafts[key] = pluginDraft{content: s.EditorContent, saved: content}
		} else if draft, drafted := s.editorDrafts[key]; drafted {
			s.editorDrafts[key] = pluginDraft{content: draft.content, saved: content}
		}
		return plugin, nil
	}, done)
}

func (s *PluginsStore) reloadFiles(id string, plugin *Plugin, done func(*Plugin, error)) {
	s.loadFiles(id, false, func(err error) { done(plugin, err) })
}

func normalizePluginFilePath(path string) string {
	return pathpkg.Clean(strings.ReplaceAll(strings.TrimSpace(path), "\\", "/"))
}

// CreateFile adds an empty file and opens it.
func (s *PluginsStore) CreateFile(path string, done func(*Plugin, error)) {
	path = normalizePluginFilePath(path)
	id := s.SelectedPluginID
	if id == "" {
		done(nil, errors.New("select a plugin before creating a file"))
		return
	}
	mutate(s, pluginMutationKey("file:create", id, path), func() (*Plugin, error) {
		return s.backend.CreatePluginFile(id, path)
	}, s.upsertAfter("create file returned no plugin"), func(plugin *Plugin, err error) {
		if err != nil {
			done(nil, err)
			return
		}
		s.selectedFiles[id] = path
		delete(s.editorDrafts, pluginDraftKey(id, path))
		s.reloadFiles(id, plugin, done)
	})
}

// RenameFile renames the open file, keeping its draft.
func (s *PluginsStore) RenameFile(next string, done func(*Plugin, error)) {
	next = normalizePluginFilePath(next)
	id, current := s.SelectedPluginID, s.SelectedFilePath
	if id == "" || current == "" {
		done(nil, errors.New("select a plugin file before renaming"))
		return
	}
	s.stashEditor()
	mutate(s, pluginMutationKey("file:rename", id, current), func() (*Plugin, error) {
		return s.backend.RenamePluginFile(id, current, next)
	}, s.upsertAfter("rename file returned no plugin"), func(plugin *Plugin, err error) {
		if err != nil {
			done(nil, err)
			return
		}
		if s.SelectedPluginID == id && s.SelectedFilePath == current {
			s.stashEditor()
			s.clearEditor()
		}
		oldKey := pluginDraftKey(id, current)
		if draft, ok := s.editorDrafts[oldKey]; ok {
			delete(s.editorDrafts, oldKey)
			s.editorDrafts[pluginDraftKey(id, next)] = draft
		}
		s.selectedFiles[id] = next
		s.reloadFiles(id, plugin, done)
	})
}

// DeleteFile removes the open file.
func (s *PluginsStore) DeleteFile(done func(*Plugin, error)) {
	id, path := s.SelectedPluginID, s.SelectedFilePath
	if id == "" || path == "" {
		done(nil, errors.New("select a plugin file before deleting"))
		return
	}
	mutate(s, pluginMutationKey("file:delete", id, path), func() (*Plugin, error) {
		return s.backend.DeletePluginFile(id, path)
	}, s.upsertAfter("delete file returned no plugin"), func(plugin *Plugin, err error) {
		if err != nil {
			done(nil, err)
			return
		}
		delete(s.editorDrafts, pluginDraftKey(id, path))
		if s.SelectedPluginID == id && s.SelectedFilePath == path {
			s.clearEditor()
		}
		if s.selectedFiles[id] == path {
			delete(s.selectedFiles, id)
		}
		s.reloadFiles(id, plugin, done)
	})
}

// SaveParams writes the params.
func (s *PluginsStore) SaveParams(done func(*Plugin, error)) {
	id := s.SelectedPluginID
	if id == "" {
		done(nil, errors.New("select a plugin before saving params"))
		return
	}
	toSave, savedBefore := s.ParamsDraft, s.SavedParams
	s.ParamsError = ""
	mutate(s, pluginMutationKey("params:save", id), func() (*Plugin, error) {
		if err := ValidatePluginParams(toSave); err != nil {
			return nil, err
		}
		return s.backend.UpdatePluginParams(id, toSave)
	}, func(value *Plugin, err error) (*Plugin, error) {
		var plugin *Plugin
		if err == nil {
			if plugin = s.upsert(value); plugin == nil {
				err = errors.New("save params returned no plugin")
			}
		}
		current := s.SelectedPluginID == id
		if err != nil {
			if current {
				s.ParamsError = err.Error()
				s.stashParams(id)
			} else {
				draft, drafted := s.paramsDrafts[id]
				if !drafted {
					draft = pluginDraft{content: toSave, saved: savedBefore}
				}
				draft.err = err.Error()
				s.paramsDrafts[id] = draft
			}
			return nil, err
		}
		pretty := PrettyPluginParams(plugin.ParamsJSON)
		if current {
			if s.ParamsDraft == toSave {
				s.ParamsDraft = pretty
			}
			s.SavedParams = pretty
			if s.ParamsDraft == pretty {
				delete(s.paramsDrafts, id)
			} else {
				s.stashParams(id)
			}
		} else if draft, drafted := s.paramsDrafts[id]; drafted {
			content := draft.content
			if content == toSave {
				content = pretty
			}
			if content == pretty {
				delete(s.paramsDrafts, id)
			} else {
				s.paramsDrafts[id] = pluginDraft{content: content, saved: pretty}
			}
		}
		return plugin, nil
	}, done)
}

func (s *PluginsStore) replaceRules(id string, rules []*PluginRule) {
	plugin := s.plugin(id)
	if plugin == nil {
		return
	}
	copied := *plugin
	copied.Rules = rules
	s.upsert(&copied)
}

func (s *PluginsStore) rulesOf(id string) []*PluginRule {
	if plugin := s.plugin(id); plugin != nil {
		return sortPluginRules(plugin.Rules)
	}
	return nil
}

// CreateRule adds a match-all rule.
func (s *PluginsStore) CreateRule(id string, done func(*PluginRule, error)) {
	mutate(s, pluginMutationKey("rule:create", id), func() (*PluginRule, error) {
		return s.backend.CreateRule(id, pythonpluginservice.CreateRuleInput{Enabled: true, Method: "*", URLPattern: "*"})
	}, nil, func(rule *PluginRule, err error) {
		if err == nil && rule == nil {
			err = errors.New("create rule returned no rule")
		}
		if err != nil {
			done(nil, err)
			return
		}
		s.replaceRules(id, append(s.rulesOf(id), rule))
		done(rule, nil)
	})
}

// UpdateRule changes a rule.
func (s *PluginsStore) UpdateRule(id, ruleID string, input pythonpluginservice.UpdateRuleInput, done func(*PluginRule, error)) {
	mutate(s, pluginMutationKey("rule:update", id, ruleID), func() (*PluginRule, error) {
		return s.backend.UpdateRule(id, ruleID, input)
	}, nil, func(rule *PluginRule, err error) {
		if err == nil && rule == nil {
			err = errors.New("update rule returned no rule")
		}
		if err != nil {
			done(nil, err)
			return
		}
		rules := s.rulesOf(id)
		for index := range rules {
			if rules[index].ID == rule.ID {
				rules[index] = rule
			}
		}
		s.replaceRules(id, rules)
		done(rule, nil)
	})
}

// DeleteRule removes a rule.
func (s *PluginsStore) DeleteRule(id, ruleID string, done func(error)) {
	mutate(s, pluginMutationKey("rule:delete", id, ruleID), func() (struct{}, error) {
		return struct{}{}, s.backend.DeleteRule(id, ruleID)
	}, nil, func(_ struct{}, err error) {
		if err == nil {
			s.replaceRules(id, slices.DeleteFunc(s.rulesOf(id), func(rule *PluginRule) bool { return rule.ID == ruleID }))
		}
		done(err)
	})
}

// ReorderRules saves the rule order.
func (s *PluginsStore) ReorderRules(id string, ruleIDs []string, done func(error)) {
	ruleIDs = slices.Clone(ruleIDs)
	previous := s.rulesOf(id)
	byID := map[string]*PluginRule{}
	for _, rule := range previous {
		byID[rule.ID] = rule
	}
	ordered := make([]*PluginRule, 0, len(ruleIDs))
	for index, ruleID := range ruleIDs {
		if rule := byID[ruleID]; rule != nil {
			copied := *rule
			copied.SortOrder = index
			ordered = append(ordered, &copied)
		}
	}
	s.replaceRules(id, ordered)
	mutate(s, pluginMutationKey("rule:reorder", id), func() (struct{}, error) {
		return struct{}{}, s.backend.ReorderRules(id, ruleIDs)
	}, nil, func(_ struct{}, err error) {
		if err != nil {
			s.replaceRules(id, previous)
		}
		done(err)
	})
}

// OpenPluginDirectory shows a plugin's directory.
func (s *PluginsStore) OpenPluginDirectory(id string, done func(error)) {
	runPlugin(s, "open-plugin", func() (struct{}, error) { return struct{}{}, s.backend.OpenPluginDirectory(id) }, func(_ struct{}, err error) { done(err) })
}

// OpenPluginsDirectory shows the root directory.
func (s *PluginsStore) OpenPluginsDirectory(done func(error)) {
	runPlugin(s, "open-root", func() (struct{}, error) { return struct{}{}, s.backend.OpenPluginsDirectory() }, func(_ struct{}, err error) { done(err) })
}
