// Package store holds the interface's application state. State changes only
// on the main thread; slow service calls run as jobs whose results return to
// the main thread through the dispatcher.
package store

import (
	"github.com/egoist/mygo/ui"
	"github.com/josexy/flowlens/internal/desktop/logic"
	"github.com/josexy/flowlens/internal/desktop/runtime"
	"github.com/josexy/flowlens/internal/pkg/ruleset"
	breakpointservice "github.com/josexy/flowlens/internal/services/breakpoint_service"
	rewriteservice "github.com/josexy/flowlens/internal/services/rewrite_service"
)

// changes is a main-thread dependency for one store or one independent part
// of it. The records themselves stay with their owner. Publish once the
// mutation is consistent so observers never see a half-reconciled result.
type changes struct{ revision *ui.Signal[uint64] }

// Observe subscribes the calling binding and returns the observed revision.
func (c *changes) Observe() uint64 {
	if c.revision == nil {
		c.revision = ui.NewSignal(uint64(0))
	}
	return c.revision.Get()
}

func (c *changes) publish() {
	if c.revision != nil {
		c.revision.Set(c.revision.Peek() + 1)
	}
}

// Runtime carries the interface's threading primitives into each store.
type Runtime struct {
	Dispatcher *runtime.Dispatcher
	Jobs       *runtime.Jobs
}

// NewRuntime returns a Runtime with a new dispatcher.
func NewRuntime() Runtime {
	dispatcher := runtime.NewDispatcher()
	return Runtime{Dispatcher: dispatcher, Jobs: runtime.NewJobs(dispatcher)}
}

// Close stops job delivery and waits for running jobs.
func (r Runtime) Close() {
	r.Jobs.Close()
	r.Dispatcher.Close()
}

// Topic is a service topic as the stores use it. serviceruntime.Topic
// satisfies it. A subscriber only posts to the dispatcher, so it never
// blocks the publisher.
type Topic[T any] interface {
	Subscribe(fn func(T)) (off func())
}

// Store is the root of the application state.
type Store struct {
	Runtime         Runtime
	Settings        *SettingsStore
	Workbench       *WorkbenchStore
	Events          *EventRouter
	Traffic         *TrafficStore
	Filter          *FilterStore
	Proxy           *ProxyStore
	History         *HistoryStore
	Workspace       *WorkspaceStore
	Collection      *CollectionStore
	Rewrite         *RewriteStore
	Breakpoint      *BreakpointStore
	Conditions      *ConditionStore
	BreakpointQueue *BreakpointQueueStore
	Plugins         *PluginsStore
	Updater         *UpdaterStore
	MemStats        *MemStatsStore
	shutdown        *ui.Signal[bool]
	// ClearProcessIcons forgets the process icons the windows hold, after
	// local data is cleared.
	ClearProcessIcons func()

	storage StorageBackend
}

// BeginShutdown shows the shutdown indicator exactly once.
func (s *Store) BeginShutdown() { s.shutdown.Set(true) }

// ShuttingDown follows the shutdown coordinator's loading state.
func (s *Store) ShuttingDown() bool { return s.shutdown.Get() }

// Dependencies are the services the stores use.
type Dependencies struct {
	Settings          SettingsDependencies
	Storage           StorageBackend
	Updater           UpdaterBackend
	MemStats          MemStatsBackend
	Traffic           TrafficBackend
	Proxy             ProxyBackend
	History           HistoryBackend
	Requests          RequestBackend
	Saved             SavedRequestBackend
	Collection        CollectionBackend
	Rewrite           RewriteBackend
	Breakpoint        BreakpointBackend
	Conditions        ConditionBackend
	ConditionChanges  Topic[ruleset.Changed]
	BreakpointQueue   BreakpointQueueBackend
	BreakpointChanges Topic[breakpointservice.Changed]
	BreakpointPending Topic[breakpointservice.QueueChanged]
	BreakpointSkipped Topic[breakpointservice.Skipped]
	Plugins           PluginBackend
	PluginEvents      PluginEvents
	// RewriteChanges publishes rule changes.
	RewriteChanges Topic[rewriteservice.Changed]
}

// New returns a Store with empty state.
func New(rt Runtime, dependencies Dependencies) *Store {
	events := NewEventRouter()
	data := &Store{
		shutdown:  ui.NewSignal(false),
		Runtime:   rt,
		Settings:  NewSettingsStore(rt, dependencies.Settings),
		Workbench: NewWorkbenchStore(),
		Events:    events,
		storage:   dependencies.Storage,
	}
	if dependencies.Traffic != nil {
		data.Traffic = NewTrafficStore(rt, dependencies.Traffic, events, nil)
		data.Filter = NewFilterStore(func() ([]*logic.TrafficEntry, uint64) {
			return data.Traffic.Entries, data.Traffic.EntriesVersion
		})
	}
	if dependencies.MemStats != nil {
		data.MemStats = NewMemStatsStore(rt, dependencies.MemStats)
	}
	if dependencies.Updater != nil {
		data.Updater = NewUpdaterStore(rt, dependencies.Updater)
	}
	if dependencies.Proxy != nil {
		data.Proxy = NewProxyStore(rt, dependencies.Proxy)
	}
	if dependencies.History != nil {
		data.History = NewHistoryStore(rt, dependencies.History)
	}
	if dependencies.Requests != nil {
		data.Workspace = NewWorkspaceStore(rt, dependencies.Requests, dependencies.Saved, nil)
	}
	if dependencies.Rewrite != nil {
		data.Rewrite = NewRewriteStore(rt, dependencies.Rewrite, dependencies.RewriteChanges)
	}
	if dependencies.Breakpoint != nil {
		data.Breakpoint = NewBreakpointStore(rt, dependencies.Breakpoint, dependencies.BreakpointChanges)
	}
	if dependencies.Conditions != nil {
		data.Conditions = NewConditionStore(rt, dependencies.Conditions, dependencies.ConditionChanges)
	}
	if dependencies.BreakpointQueue != nil {
		data.BreakpointQueue = NewBreakpointQueueStore(rt, dependencies.BreakpointQueue, dependencies.BreakpointPending, dependencies.BreakpointSkipped)
	}
	if dependencies.Plugins != nil {
		data.Plugins = NewPluginsStore(rt, dependencies.Plugins, dependencies.PluginEvents)
	}
	if dependencies.Collection != nil {
		data.Collection = NewCollectionStore(rt, dependencies.Collection, data.Workspace)
	}
	return data
}
