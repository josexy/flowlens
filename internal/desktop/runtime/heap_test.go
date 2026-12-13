package runtime

import (
	"testing"
	"testing/synctest"
	"time"
)

func TestBulkReleaseCoalescesAndStopsAtShutdown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		jobs := NewJobs(NewDispatcher())
		state := func() (*time.Timer, uint64) {
			jobs.mu.Lock()
			defer jobs.mu.Unlock()
			return jobs.heapTimer, jobs.next
		}
		jobs.ReleaseHeapAfterIdle()
		first, _ := state()
		jobs.ReleaseHeapAfterIdle()
		if timer, _ := state(); first == nil || first != timer {
			t.Fatal("a burst of releases scheduled multiple timers")
		}
		time.Sleep(heapReleaseDelay)
		synctest.Wait()
		if timer, count := state(); count != 1 || timer != nil {
			t.Fatal("first release did not run")
		}
		jobs.ReleaseHeapAfterIdle()
		time.Sleep(heapReleaseCooldown - time.Millisecond)
		synctest.Wait()
		if _, count := state(); count != 1 {
			t.Fatal("second release ran before cooldown")
		}
		time.Sleep(time.Millisecond)
		synctest.Wait()
		if _, count := state(); count != 2 {
			t.Fatal("trailing release did not run")
		}
		jobs.ReleaseHeapAfterIdle()
		jobs.Close()
		jobs.ReleaseHeapAfterIdle()
		time.Sleep(heapReleaseCooldown)
		synctest.Wait()
		if timer, count := state(); timer != nil || count != 2 {
			t.Fatal("shutdown left a release scheduled")
		}
	})
}
