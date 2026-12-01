package appservice

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestUpdateSchedulerStartupTiming(t *testing.T) {
	for _, tc := range []struct {
		name      string
		age, wait time.Duration
		never     bool
	}{
		{"never", 0, 15 * time.Second, true},
		{"overdue", 25 * time.Hour, 15 * time.Second, false},
		{"recent", 23 * time.Hour, time.Hour, false},
		{"nearly due", 24*time.Hour - 5*time.Second, 5 * time.Second, false},
		{"future", -time.Hour, 24 * time.Hour, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				a := New()
				var calls, recorded atomic.Int32
				a.SetUpdateEngine(&fakeUpdateEngine{check: func(context.Context) (*Release, error) { calls.Add(1); return nil, nil }}, UpdateApplyModeManual)
				last := time.Now().Add(-tc.age)
				if tc.never {
					last = time.Time{}
				}
				a.SetAutoUpdateCheck(AutoUpdateCheckConfig{true, 24 * time.Hour}, last, func(time.Time) { recorded.Add(1) })
				if err := a.ServiceStartup(context.Background()); err != nil {
					t.Fatal(err)
				}
				defer a.ShutdownUpdater()
				synctest.Wait()
				time.Sleep(tc.wait - time.Nanosecond)
				synctest.Wait()
				if calls.Load() != 0 {
					t.Fatal("checked too early")
				}
				time.Sleep(time.Nanosecond)
				synctest.Wait()
				if calls.Load() != 1 || recorded.Load() != 1 || a.GetUpdateSnapshot().Phase != UpdatePhaseIdle {
					t.Fatalf("calls=%d recorded=%d snapshot=%+v", calls.Load(), recorded.Load(), a.GetUpdateSnapshot())
				}
			})
		})
	}
}

func TestUpdateSchedulerWaitsFullIntervalAfterAttempt(t *testing.T) {
	for _, fail := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			a := New()
			var calls, recorded atomic.Int32
			a.SetUpdateEngine(&fakeUpdateEngine{check: func(context.Context) (*Release, error) {
				calls.Add(1)
				time.Sleep(5 * time.Minute)
				if fail {
					return nil, errors.New("offline")
				}
				return nil, nil
			}}, UpdateApplyModeManual)
			a.SetAutoUpdateCheck(AutoUpdateCheckConfig{true, time.Hour}, time.Time{}, func(time.Time) { recorded.Add(1) })
			if err := a.ServiceStartup(context.Background()); err != nil {
				t.Fatal(err)
			}
			defer a.ShutdownUpdater()
			synctest.Wait()
			time.Sleep(15*time.Second + 5*time.Minute)
			synctest.Wait()
			if calls.Load() != 1 {
				t.Fatalf("calls=%d", calls.Load())
			}
			if (recorded.Load() == 1) == fail {
				t.Fatalf("records=%d fail=%v", recorded.Load(), fail)
			}
			time.Sleep(time.Hour - time.Nanosecond)
			synctest.Wait()
			if calls.Load() != 1 {
				t.Fatal("retried before full interval")
			}
			time.Sleep(time.Nanosecond)
			synctest.Wait()
			if calls.Load() != 2 {
				t.Fatal("next attempt missing")
			}
		})
	}
}

func TestUpdateSchedulerLiveConfigurationAndManualSuccess(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := New()
		var calls atomic.Int32
		a.SetUpdateEngine(&fakeUpdateEngine{check: func(context.Context) (*Release, error) { calls.Add(1); return nil, nil }}, UpdateApplyModeManual)
		a.SetAutoUpdateCheck(AutoUpdateCheckConfig{false, 24 * time.Hour}, time.Now(), nil)
		if err := a.ServiceStartup(context.Background()); err != nil {
			t.Fatal(err)
		}
		defer a.ShutdownUpdater()
		synctest.Wait()
		time.Sleep(7 * time.Hour)
		synctest.Wait()
		if calls.Load() != 0 {
			t.Fatal("disabled scheduler checked")
		}
		a.ConfigureAutoUpdateCheck(AutoUpdateCheckConfig{true, 12 * time.Hour})
		synctest.Wait()
		time.Sleep(4 * time.Hour)
		synctest.Wait()
		if calls.Load() != 0 {
			t.Fatal("enabled scheduler ignored remaining interval")
		}
		a.ConfigureAutoUpdateCheck(AutoUpdateCheckConfig{true, 6 * time.Hour})
		synctest.Wait()
		if calls.Load() != 1 {
			t.Fatal("shorter overdue interval did not check")
		}
		time.Sleep(time.Hour)
		if err := a.CheckForUpdates(); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		time.Sleep(5 * time.Hour)
		synctest.Wait()
		if calls.Load() != 2 {
			t.Fatal("manual success did not move pending timer")
		}
		a.ConfigureAutoUpdateCheck(AutoUpdateCheckConfig{false, 6 * time.Hour})
		synctest.Wait()
		time.Sleep(24 * time.Hour)
		synctest.Wait()
		if calls.Load() != 2 {
			t.Fatal("disabled timer fired")
		}
	})
}

func TestUpdateSchedulerDisableAndShutdownRunningCheck(t *testing.T) {
	for _, promote := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			a := New()
			var canceled atomic.Bool
			a.SetUpdateEngine(&fakeUpdateEngine{check: func(ctx context.Context) (*Release, error) { <-ctx.Done(); canceled.Store(true); return nil, ctx.Err() }}, UpdateApplyModeSelf)
			a.SetAutoUpdateCheck(AutoUpdateCheckConfig{true, time.Hour}, time.Time{}, func(time.Time) { t.Error("recorded canceled check") })
			if err := a.ServiceStartup(context.Background()); err != nil {
				t.Fatal(err)
			}
			synctest.Wait()
			time.Sleep(15 * time.Second)
			synctest.Wait()
			if promote {
				if err := a.CheckForUpdates(); err != nil {
					t.Fatal(err)
				}
			}
			a.ConfigureAutoUpdateCheck(AutoUpdateCheckConfig{false, time.Hour})
			synctest.Wait()
			if canceled.Load() == promote {
				t.Fatalf("canceled=%v promoted=%v", canceled.Load(), promote)
			}
			a.ShutdownUpdater()
			if !canceled.Load() {
				t.Fatal("shutdown left check running")
			}
			if err := a.ServiceShutdown(); err != nil {
				t.Fatal(err)
			}
			a.ConfigureAutoUpdateCheck(AutoUpdateCheckConfig{true, time.Hour})
			time.Sleep(2 * time.Hour)
			synctest.Wait()
			if a.updates.CheckBackground() != nil {
				t.Fatal("shutdown controller restarted")
			}
		})
	}
}
