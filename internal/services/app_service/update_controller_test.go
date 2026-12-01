package appservice

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

func TestBackgroundCheckOutcomesAndPromotion(t *testing.T) {
	for _, initial := range []UpdatePhase{UpdatePhaseIdle, UpdatePhaseAvailable} {
		for _, result := range []string{"available", "up-to-date", "error", "cancel"} {
			for _, promote := range []bool{false, true} {
				t.Run(string(initial)+"/"+result+"/promote="+fmt.Sprint(promote), func(t *testing.T) {
					synctest.Test(t, func(t *testing.T) {
						finish := make(chan struct{})
						calls, checked := 0, 0
						var events []UpdateSnapshot
						c := newUpdateController(&fakeUpdateEngine{check: func(ctx context.Context) (*Release, error) {
							calls++
							select {
							case <-finish:
							case <-ctx.Done():
								return nil, ctx.Err()
							}
							if result == "error" {
								return nil, errors.New("rate limited")
							}
							if result == "available" {
								return &Release{Version: "2.0.0"}, nil
							}
							return nil, nil
						}}, "0.0.0-dev", UpdateApplyModeManual, func(s UpdateSnapshot) { events = append(events, s) }, nil)
						defer c.Shutdown()
						c.onChecked = func(at time.Time) {
							if at.IsZero() {
								t.Error("zero timestamp")
							}
							checked++
						}
						c.snapshot.Phase = initial
						if initial == UpdatePhaseAvailable {
							c.snapshot.Release = &UpdateRelease{Version: "1.5.0"}
						}
						before := c.Snapshot()
						done := c.CheckBackground()
						if done == nil {
							t.Fatal("background check skipped")
						}
						synctest.Wait()
						if !reflect.DeepEqual(c.Snapshot(), before) || len(events) != 0 {
							t.Fatal("silent check changed state")
						}
						if c.CheckBackground() != nil {
							t.Fatal("overlapping background check")
						}
						if promote {
							if err := c.Check(); err != nil {
								t.Fatal(err)
							}
							if got := c.Snapshot(); got.Phase != UpdatePhaseChecking || !got.CanCancel {
								t.Fatalf("promotion = %+v", got)
							}
							if err := c.Check(); !errors.Is(err, errUpdateBusy) {
								t.Fatal("second manual check started")
							}
						}
						if result == "cancel" {
							if promote {
								if err := c.Cancel(); err != nil {
									t.Fatal(err)
								}
							} else {
								c.cancelBackground()
							}
						} else {
							close(finish)
						}
						<-done
						got := c.Snapshot()
						want := initial
						if result == "available" {
							want = UpdatePhaseAvailable
						}
						if result == "up-to-date" && (promote || initial == UpdatePhaseAvailable) {
							want = UpdatePhaseUpToDate
						}
						if promote && result == "error" {
							want = UpdatePhaseError
						}
						if promote && result == "cancel" {
							want = UpdatePhaseIdle
						}
						if got.Phase != want || got.CanCancel || calls != 1 {
							t.Fatalf("outcome = %+v, calls %d", got, calls)
						}
						wantChecked := 0
						if result == "available" || result == "up-to-date" {
							wantChecked = 1
						}
						if checked != wantChecked {
							t.Fatalf("checked %d times", checked)
						}
						if !promote && (result == "error" || result == "cancel") && !reflect.DeepEqual(before, got) {
							t.Fatal("silent failure discarded state")
						}
						if result == "available" && (got.Release == nil || got.Release.Version != "2.0.0" || events[len(events)-1].Phase != UpdatePhaseAvailable) {
							t.Fatal("release was not broadcast")
						}
						if result == "up-to-date" && got.Release != nil {
							t.Fatal("outdated release retained")
						}
					})
				})
			}
		}
	}
}

func TestBackgroundCheckSkipsProtectedStates(t *testing.T) {
	for _, phase := range []UpdatePhase{UpdatePhaseInstalling, UpdatePhaseReady, UpdatePhaseError} {
		c := newUpdateController(&fakeUpdateEngine{check: func(context.Context) (*Release, error) { t.Error("check ran"); return nil, nil }}, "1.0.0", UpdateApplyModeSelf, nil, nil)
		c.snapshot.Phase = phase
		if phase == UpdatePhaseError {
			c.snapshot.Failure = &UpdateFailure{Stage: UpdatePhaseReady, Message: "restart failed"}
		}
		before := c.Snapshot()
		if c.CheckBackground() != nil || !reflect.DeepEqual(before, c.Snapshot()) {
			t.Fatalf("changed protected phase %s", phase)
		}
		c.Shutdown()
		if c.CheckBackground() != nil {
			t.Fatal("started after shutdown")
		}
	}
}

func TestManualCheckRecordsSuccessAndShutdownWaitsForCallback(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		callback := make(chan struct{})
		c := newUpdateController(&fakeUpdateEngine{check: func(context.Context) (*Release, error) { return nil, nil }}, "1.0.0", UpdateApplyModeSelf, nil, nil)
		checked := 0
		c.onChecked = func(time.Time) { checked++; <-callback }
		if err := c.Check(); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		stopped := make(chan struct{})
		go func() { c.Shutdown(); close(stopped) }()
		synctest.Wait()
		select {
		case <-stopped:
			t.Fatal("shutdown did not wait for persistence")
		default:
		}
		close(callback)
		<-stopped
		if checked != 1 || c.Snapshot().Phase != UpdatePhaseUpToDate {
			t.Fatal("manual success not recorded")
		}
	})
}

func TestDownloadCancelsSilentBackgroundCheck(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		checkCanceled, installed := false, false
		c := newUpdateController(&fakeUpdateEngine{
			check: func(ctx context.Context) (*Release, error) {
				<-ctx.Done()
				checkCanceled = true
				return nil, ctx.Err()
			},
			download: func(context.Context) error {
				installed = true
				return nil
			},
		}, "1.0.0", UpdateApplyModeSelf, nil, nil)
		defer c.Shutdown()
		c.snapshot.Phase = UpdatePhaseAvailable
		c.snapshot.Release = &UpdateRelease{Version: "1.2.0"}

		done := c.CheckBackground()
		if done == nil {
			t.Fatal("background check skipped")
		}
		synctest.Wait()
		if err := c.Download(false); err != nil {
			t.Fatalf("Download during silent check: %v", err)
		}
		synctest.Wait()
		if !checkCanceled || !installed || c.Snapshot().Phase != UpdatePhaseReady {
			t.Fatalf("canceled=%v installed=%v snapshot=%+v", checkCanceled, installed, c.Snapshot())
		}
	})
}

type fakeUpdateEngine struct {
	check    func(context.Context) (*Release, error)
	download func(context.Context) error
}

func (f *fakeUpdateEngine) Check(ctx context.Context) (*Release, error) {
	return f.check(ctx)
}

func (f *fakeUpdateEngine) DownloadAndInstall(ctx context.Context) error {
	return f.download(ctx)
}

func TestUpdateControllerCheckFindsManualRelease(t *testing.T) {
	engine := &fakeUpdateEngine{
		check: func(context.Context) (*Release, error) {
			return &Release{
				Version:      "1.1.0",
				Name:         "FlowLens 1.1.0",
				Notes:        "Changes",
				ArtifactName: "flowlens_v1.1.0_windows_x64_setup.exe",
				ArtifactSize: 42,
				ReleaseURL:   "https://github.com/josexy/flowlens/releases/tag/v1.1.0",
			}, nil
		},
		download: func(context.Context) error { return nil },
	}
	controller := newUpdateController(engine, "1.0.2", UpdateApplyModeManual, nil, nil)

	if err := controller.Check(); err != nil {
		t.Fatalf("Check: %v", err)
	}
	snapshot := waitForUpdatePhase(t, controller, UpdatePhaseAvailable)
	if snapshot.ApplyMode != UpdateApplyModeManual || snapshot.Release == nil {
		t.Fatalf("unexpected snapshot: %#v", snapshot)
	}
	if snapshot.Release.ReleaseURL != "https://github.com/josexy/flowlens/releases/tag/v1.1.0" {
		t.Fatalf("ReleaseURL = %q", snapshot.Release.ReleaseURL)
	}
	if err := controller.Download(false); !errors.Is(err, errUpdateManualOnly) {
		t.Fatalf("manual Download error = %v, want %v", err, errUpdateManualOnly)
	}
}

func TestUpdateControllerCancelCheckReturnsToIdle(t *testing.T) {
	started := make(chan struct{})
	engine := &fakeUpdateEngine{
		check: func(ctx context.Context) (*Release, error) {
			close(started)
			<-ctx.Done()
			return nil, ctx.Err()
		},
		download: func(context.Context) error { return nil },
	}
	controller := newUpdateController(engine, "1.0.2", UpdateApplyModeSelf, nil, nil)

	if err := controller.Check(); err != nil {
		t.Fatalf("Check: %v", err)
	}
	<-started
	if err := controller.Cancel(); err != nil {
		t.Fatalf("Cancel: %v", err)
	}
	snapshot := controller.Snapshot()
	if snapshot.Phase != UpdatePhaseIdle || snapshot.CanCancel || snapshot.Failure != nil {
		t.Fatalf("cancelled snapshot = %#v", snapshot)
	}
}

func TestUpdateControllerInstallTracksBytes(t *testing.T) {
	downloadStarted := make(chan struct{})
	downloadDone := make(chan struct{})
	engine := &fakeUpdateEngine{
		check: func(context.Context) (*Release, error) {
			return &Release{
				Version:      "1.1.0",
				ArtifactName: "flowlens_windows_amd64.exe",
				ArtifactSize: 100,
			}, nil
		},
		download: func(context.Context) error {
			close(downloadStarted)
			<-downloadDone
			return nil
		},
	}
	var eventsMu sync.Mutex
	var events []UpdateSnapshot
	controller := newUpdateController(engine, "1.0.2", UpdateApplyModeSelf, func(snapshot UpdateSnapshot) {
		eventsMu.Lock()
		events = append(events, snapshot)
		eventsMu.Unlock()
	}, nil)

	if err := controller.Check(); err != nil {
		t.Fatalf("Check: %v", err)
	}
	waitForUpdatePhase(t, controller, UpdatePhaseAvailable)
	if err := controller.Download(false); err != nil {
		t.Fatalf("Download: %v", err)
	}
	<-downloadStarted
	controller.FrameworkProgress(Progress{Written: 25, Total: 100, Rate: 12.5})
	if progress := controller.Snapshot().Progress; progress == nil || progress.Written != 25 {
		t.Fatalf("progress = %#v", progress)
	}
	controller.FrameworkProgress(Progress{Written: 100, Total: 100})
	if snapshot := controller.Snapshot(); snapshot.Phase != UpdatePhaseInstalling || snapshot.CanCancel {
		t.Fatalf("finishing snapshot = %#v", snapshot)
	}
	if err := controller.Cancel(); !errors.Is(err, errUpdateCannotBeCanceled) {
		t.Fatalf("cancel during finishing: %v", err)
	}
	controller.FrameworkProgress(Progress{Written: 5, Total: 200})
	if !controller.Snapshot().CanCancel {
		t.Fatal("full download fallback must allow cancellation")
	}
	close(downloadDone)
	waitForUpdatePhase(t, controller, UpdatePhaseReady)

	eventsMu.Lock()
	defer eventsMu.Unlock()
	foundProgress := false
	for _, event := range events {
		if event.Progress != nil && event.Progress.Written == 25 && event.Phase == UpdatePhaseInstalling && event.CanCancel {
			foundProgress = true
		}
	}
	if !foundProgress {
		t.Fatal("no complete snapshot with download progress", events)
	}
}

func TestUpdateControllerCancelDownloadKeepsRelease(t *testing.T) {
	downloadStarted := make(chan struct{})
	engine := &fakeUpdateEngine{
		check: func(context.Context) (*Release, error) {
			return &Release{
				Version:      "1.1.0",
				ArtifactName: "flowlens_windows_amd64.exe",
			}, nil
		},
		download: func(ctx context.Context) error {
			close(downloadStarted)
			<-ctx.Done()
			return ctx.Err()
		},
	}
	controller := newUpdateController(engine, "1.0.2", UpdateApplyModeSelf, nil, nil)

	if err := controller.Check(); err != nil {
		t.Fatalf("Check: %v", err)
	}
	waitForUpdatePhase(t, controller, UpdatePhaseAvailable)
	if err := controller.Download(false); err != nil {
		t.Fatalf("Download: %v", err)
	}
	<-downloadStarted
	if err := controller.Cancel(); err != nil {
		t.Fatalf("Cancel: %v", err)
	}
	snapshot := controller.Snapshot()
	if snapshot.Phase != UpdatePhaseAvailable || snapshot.Release == nil || snapshot.Failure != nil {
		t.Fatalf("cancelled download snapshot = %#v", snapshot)
	}
}

func TestUpdateControllerRejectsOverlappingOperations(t *testing.T) {
	started := make(chan struct{})
	engine := &fakeUpdateEngine{
		check: func(ctx context.Context) (*Release, error) {
			close(started)
			<-ctx.Done()
			return nil, ctx.Err()
		},
		download: func(context.Context) error { return nil },
	}
	controller := newUpdateController(engine, "1.0.2", UpdateApplyModeSelf, nil, nil)

	if err := controller.Check(); err != nil {
		t.Fatalf("first Check: %v", err)
	}
	<-started
	if err := controller.Check(); !errors.Is(err, errUpdateBusy) {
		t.Fatalf("second Check error = %v, want %v", err, errUpdateBusy)
	}
	if err := controller.Cancel(); err != nil {
		t.Fatalf("Cancel: %v", err)
	}
}

func waitForUpdatePhase(t *testing.T, controller *updateController, phase UpdatePhase) UpdateSnapshot {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		snapshot := controller.Snapshot()
		if snapshot.Phase == phase {
			return snapshot
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("timed out waiting for update phase %q; last snapshot: %#v", phase, controller.Snapshot())
	return UpdateSnapshot{}
}

func TestUpdateControllerAutomaticRestartOutcomes(t *testing.T) {
	for _, tc := range []struct {
		name                   string
		auto, cancel, shutdown bool
		err                    error
		phase                  UpdatePhase
		restarts               int
	}{
		{"automatic", true, false, false, nil, UpdatePhaseReady, 1},
		{"later", false, false, false, nil, UpdatePhaseReady, 0},
		{"bad signature", true, false, false, errors.New("invalid signature"), UpdatePhaseError, 0},
		{"canceled", true, true, false, context.Canceled, UpdatePhaseAvailable, 0},
		{"install wins cancel race", true, true, false, nil, UpdatePhaseReady, 0},
		{"shutdown", true, false, true, context.Canceled, UpdatePhaseAvailable, 0},
		{"install wins shutdown race", true, false, true, nil, UpdatePhaseReady, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			started, release := make(chan struct{}), make(chan struct{})
			engine := &fakeUpdateEngine{
				check: func(context.Context) (*Release, error) { return &Release{Version: "2.0.0"}, nil },
				download: func(ctx context.Context) error {
					close(started)
					if tc.cancel || tc.shutdown {
						<-ctx.Done()
					} else {
						<-release
					}
					return tc.err
				},
			}
			var controller *updateController
			restarts := 0
			controller = newUpdateController(engine, "1.0.0", UpdateApplyModeSelf, nil, func() {
				// The request must be made without the state lock and only
				// once the service can honor the guarded restart request.
				if controller.Snapshot().Phase != UpdatePhaseReady {
					t.Error("restart before ready")
				}
				restarts++
			})
			if err := controller.Check(); err != nil {
				t.Fatal(err)
			}
			waitForUpdatePhase(t, controller, UpdatePhaseAvailable)
			if err := controller.Download(tc.auto); err != nil {
				t.Fatal(err)
			}
			<-started
			controller.mu.Lock()
			done := controller.operation.done
			controller.mu.Unlock()
			switch {
			case tc.cancel:
				if err := controller.Cancel(); err != nil {
					t.Fatal(err)
				}
			case tc.shutdown:
				controller.Shutdown()
			default:
				close(release)
			}
			<-done
			snapshot := controller.Snapshot()
			if snapshot.Phase != tc.phase || restarts != tc.restarts || snapshot.RestartAfterInstall != tc.auto {
				t.Fatalf("snapshot %+v, restart requests %d", snapshot, restarts)
			}
			// Merely reading state (including reopening a window) cannot
			// repeat an automatic request that the user may have declined.
			controller.Snapshot()
			if restarts != tc.restarts {
				t.Fatal("automatic restart repeated")
			}
			controller.Shutdown()
			if err := controller.Restart(); err == nil {
				t.Fatal("restart accepted during shutdown")
			}
		})
	}
}
