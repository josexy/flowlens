package store

import (
	"github.com/josexy/flowlens/internal/desktop/logic"
	proxyservice "github.com/josexy/flowlens/internal/services/proxy_service"
)

// Only explicit bulk releases qualify. Arrow navigation and individual
// patches never trigger a collection.
func (r Runtime) releaseTrafficMemory(rows int, body *proxyservice.TrafficBodyView) {
	if r.Jobs == nil {
		return
	}
	if rows >= 4096 || body != nil && len(body.RequestBody)+len(body.ResponseBody) >= 8<<20 {
		r.Jobs.ReleaseHeapAfterIdle()
	}
}

// detailTransition keeps a single inactive view separate from the selected
// row. Keyboard navigation can postpone loading in either traffic table.
// Only history may keep the view while reading the replacement.
type detailTransition struct {
	detailChanges changes
	deferred      bool
	retained      *DetailSnapshot
	stopRetention func()
	// OnDetailReset releases the previous viewers and their background jobs.
	OnDetailReset func()
}

// DetailDeferred is true until the table commits or abandons a keyboard choice.
func (t *detailTransition) DetailDeferred() bool { return t.deferred }

func (t *detailTransition) stopRetaining() {
	if t.stopRetention != nil {
		t.stopRetention()
		t.stopRetention = nil
	}
	t.retained = nil
}

// ReleaseRetainedDetail drops the previous view without starting a read.
func (t *detailTransition) ReleaseRetainedDetail() {
	if t.retained == nil {
		return
	}
	t.stopRetaining()
	if t.OnDetailReset != nil {
		t.OnDetailReset()
	}
}

// RetainedDetail supplies the disabled previous view during a row change.
func (t *detailTransition) RetainedDetail() *DetailSnapshot { return t.retained }

// DetailSnapshot borrows the previous record and body for display only.
type DetailSnapshot struct {
	Entry   *logic.TrafficEntry
	Body    *proxyservice.TrafficBodyView
	Version uint64
	// Loading keeps an unfinished body from appearing empty after cancellation.
	Loading bool
}

func (d *DetailSnapshot) SelectedEntry() *logic.TrafficEntry      { return d.Entry }
func (d *DetailSnapshot) BodyView() *proxyservice.TrafficBodyView { return d.Body }
func (d *DetailSnapshot) BodyVersion() uint64                     { return d.Version }
func (d *DetailSnapshot) BodyLoading() bool                       { return d.Loading }
