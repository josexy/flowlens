package store

import (
	"time"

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

// DetailTransitionDelay bounds the time spent showing a previous view while
// the selected record and its visible panes are prepared.
const DetailTransitionDelay = 180 * time.Millisecond

// detailTransition keeps a single inactive view separate from the selected row.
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

func (t *detailTransition) startDeadline(clock Clock) {
	if t.stopRetention != nil || t.retained == nil {
		return
	}
	retained := t.retained
	t.stopRetention = clock.After(DetailTransitionDelay, func() {
		if t.retained == retained {
			retained.Expired = true
			t.ReleaseRetainedDetail()
			t.detailChanges.publish()
		}
	})
}

// CommitDetail drops the snapshot when the mounted panel can replace its
// contents in place. Forced expiry additionally tears down the old viewers.
func (t *detailTransition) CommitDetail() {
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
	t.CommitDetail()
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
	// Live gRPC panes borrow a separate reader even when Body is nil.
	grpc bool
	// Only deadline expiry lets the incoming reader outlive the old view.
	Expired bool
}

func (d *DetailSnapshot) SelectedEntry() *logic.TrafficEntry      { return d.Entry }
func (d *DetailSnapshot) BodyView() *proxyservice.TrafficBodyView { return d.Body }
func (d *DetailSnapshot) BodyVersion() uint64                     { return d.Version }
func (d *DetailSnapshot) BodyLoading() bool                       { return d.Loading }
