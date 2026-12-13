package runtime

import (
	"context"
	"runtime/debug"
	"runtime/metrics"
	"time"
)

const (
	heapReleaseDelay     = time.Second
	heapReleaseCooldown  = 30 * time.Second
	heapReleaseThreshold = 32 << 20
)

// ReleaseHeapAfterIdle coalesces bulk releases. Give unmounts and canceled
// readers time to finish. A burst during cooldown gets one trailing attempt.
func (j *Jobs) ReleaseHeapAfterIdle() {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.closed || j.heapTimer != nil {
		return
	}
	delay := max(heapReleaseDelay, time.Until(j.lastTrim.Add(heapReleaseCooldown)))
	j.heapTimer = time.AfterFunc(delay, func() {
		j.mu.Lock()
		j.heapTimer = nil
		j.lastTrim = time.Now()
		j.mu.Unlock()
		Run(j, "runtime:release-heap", func(ctx context.Context) (struct{}, error) {
			samples := []metrics.Sample{
				{Name: "/memory/classes/heap/objects:bytes"},
				{Name: "/memory/classes/heap/free:bytes"},
				{Name: "/memory/classes/heap/unused:bytes"},
			}
			metrics.Read(samples)
			var held uint64
			for _, sample := range samples {
				held += sample.Value.Uint64()
			}
			if held >= heapReleaseThreshold && ctx.Err() == nil {
				debug.FreeOSMemory()
			}
			return struct{}{}, nil
		}, nil)
	})
}
