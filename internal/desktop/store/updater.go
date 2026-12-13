package store

import (
	"context"

	"github.com/josexy/flowlens/internal/desktop/runtime"
	appservice "github.com/josexy/flowlens/internal/services/app_service"
)

// UpdaterBackend is the update service.
type UpdaterBackend interface {
	GetUpdateSnapshot() appservice.UpdateSnapshot
	CheckForUpdates() error
	DownloadUpdate(restartAfterInstall bool) error
	CancelUpdate() error
	RestartForUpdate() error
}

// UpdaterStore mirrors the state of the update service for every window.
type UpdaterStore struct {
	changes
	subscription        uint64
	Snapshot            appservice.UpdateSnapshot
	ActionPending       bool
	RestartAfterInstall bool
	Initialized         bool

	rt      Runtime
	backend UpdaterBackend
	offs    []func()
}

// NewUpdaterStore returns an empty store.
func NewUpdaterStore(rt Runtime, backend UpdaterBackend) *UpdaterStore {
	return &UpdaterStore{rt: rt, backend: backend, RestartAfterInstall: true, Snapshot: appservice.UpdateSnapshot{Phase: appservice.UpdatePhaseIdle, ApplyMode: appservice.UpdateApplyModeManual}}
}

// Phase is the current phase.
func (s *UpdaterStore) Phase() appservice.UpdatePhase { s.Observe(); return s.Snapshot.Phase }

// Busy reports whether an operation is running.
func (s *UpdaterStore) Busy() bool {
	switch s.Phase() {
	case appservice.UpdatePhaseChecking, appservice.UpdatePhaseInstalling:
		return true
	}
	return false
}

// SelfUpdate reports whether the installation can replace itself.
func (s *UpdaterStore) SelfUpdate() bool {
	s.Observe()
	return s.Snapshot.ApplyMode == appservice.UpdateApplyModeSelf
}

// ApplySnapshot takes a state that is not older than the current one.
func (s *UpdaterStore) ApplySnapshot(next appservice.UpdateSnapshot) {
	if next.Revision < s.Snapshot.Revision || s.Snapshot == next {
		return
	}
	s.Snapshot = next
	s.publish()
}

// Initialize subscribes to the service and reads its state.
func (s *UpdaterStore) Initialize(updates Topic[appservice.UpdateSnapshot], post func(func())) {
	if s.Initialized || s.offs != nil {
		return
	}
	generation := s.subscription
	s.offs = []func(){
		updates.Subscribe(func(snapshot appservice.UpdateSnapshot) {
			post(func() {
				if generation == s.subscription {
					s.ApplySnapshot(snapshot)
				}
			})
		}),
	}
	runtime.Run(s.rt.Jobs, "updater:initialize", func(context.Context) (appservice.UpdateSnapshot, error) {
		return s.backend.GetUpdateSnapshot(), nil
	}, func(snapshot appservice.UpdateSnapshot, err error) {
		s.Initialized = true
		if err == nil && snapshot.Revision >= s.Snapshot.Revision {
			s.Snapshot = snapshot
		}
		s.publish()
	})
}

// Cleanup unsubscribes, after which Initialize subscribes again.
func (s *UpdaterStore) Cleanup() {
	s.subscription++
	s.rt.Jobs.Cancel("updater:initialize")
	for _, off := range s.offs {
		off()
	}
	s.offs, s.Initialized = nil, false
}

func (s *UpdaterStore) run(action func() error, done func(error)) {
	if s.ActionPending {
		return
	}
	s.ActionPending = true
	s.publish()
	runtime.Run(s.rt.Jobs, "updater:action", func(context.Context) (struct{}, error) { return struct{}{}, action() }, func(_ struct{}, err error) {
		s.ActionPending = false
		s.publish()
		if done != nil {
			done(err)
		}
	})
}

// SetRestartAfterInstall changes the choice for the next installation.
func (s *UpdaterStore) SetRestartAfterInstall(restart bool) {
	if s.RestartAfterInstall != restart {
		s.RestartAfterInstall = restart
		s.publish()
	}
}

// Check looks for a newer version.
func (s *UpdaterStore) Check(done func(error)) { s.run(s.backend.CheckForUpdates, done) }

// Download downloads, verifies, and stages the version found.
func (s *UpdaterStore) Download(done func(error)) {
	restart := s.RestartAfterInstall
	s.run(func() error { return s.backend.DownloadUpdate(restart) }, done)
}

// Cancel stops the running operation.
func (s *UpdaterStore) Cancel(done func(error)) { s.run(s.backend.CancelUpdate, done) }

// Restart asks to restart into the staged version.
func (s *UpdaterStore) Restart(done func(error)) { s.run(s.backend.RestartForUpdate, done) }
