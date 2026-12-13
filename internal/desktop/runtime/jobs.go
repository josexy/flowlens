package runtime

import (
	"context"
	"fmt"
	stdruntime "runtime"
	"strings"
	"sync"
	"time"

	"github.com/josexy/flowlens/internal/pkg/logger"
)

// Jobs runs service calls off the main thread and delivers each result only
// if it is still wanted when it arrives on the main thread.
type Jobs struct {
	dispatcher *Dispatcher

	mu        sync.Mutex
	next      uint64
	running   map[string]*runningJob
	closed    bool
	workers   int
	idle      *sync.Cond
	heapTimer *time.Timer
	lastTrim  time.Time
}

type runningJob struct {
	id      uint64
	cancel  context.CancelFunc
	deliver func()
}

// NewJobs returns Jobs that deliver results through dispatcher.
func NewJobs(dispatcher *Dispatcher) *Jobs {
	j := &Jobs{dispatcher: dispatcher, running: make(map[string]*runningJob)}
	j.idle = sync.NewCond(&j.mu)
	return j
}

// Run calls work on its own goroutine and then done on the main thread with
// its result. A later Run with the same key cancels this one, and done is not
// called for a job that was superseded, canceled, or finished after Close.
func Run[T any](jobs *Jobs, key string, work func(context.Context) (T, error), done func(T, error)) {
	ctx, cancel := context.WithCancel(context.Background())

	jobs.mu.Lock()
	if jobs.closed {
		jobs.mu.Unlock()
		cancel()
		return
	}
	if previous := jobs.running[key]; previous != nil {
		previous.cancel()
	}
	jobs.next++
	id := jobs.next
	jobs.running[key] = &runningJob{id: id, cancel: cancel}
	jobs.workers++
	jobs.mu.Unlock()

	go func() {
		defer jobs.workerDone()
		value, err := runWork(ctx, work)
		jobs.postResult(key, id, func() {
			if done != nil {
				done(value, err)
			}
		})
	}()
}

// runWork turns a panic in a service call into an error, so that one failed
// operation reports a failure instead of ending the application.
func runWork[T any](ctx context.Context, work func(context.Context) (T, error)) (value T, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			stack := make([]byte, 16<<10)
			stack = stack[:stdruntime.Stack(stack, false)]
			logger.G().Errorf("Background job panicked: %v\n%s", recovered, stack)
			err = fmt.Errorf("internal error: %v", recovered)
		}
	}()
	return work(ctx)
}

// Queue only the identity. Cancel or supersede can then drop even a large
// completed result immediately, while the main thread is still busy.
func (j *Jobs) postResult(key string, id uint64, deliver func()) {
	j.mu.Lock()
	current := j.running[key]
	if current == nil || current.id != id {
		j.mu.Unlock()
		return
	}
	current.deliver = deliver
	j.mu.Unlock()
	j.dispatcher.Post(func() {
		if apply := j.finish(key, id); apply != nil {
			apply()
		}
	})
}

func (j *Jobs) finish(key string, id uint64) func() {
	j.mu.Lock()
	defer j.mu.Unlock()
	current := j.running[key]
	if current == nil || current.id != id {
		return nil
	}
	current.cancel()
	delete(j.running, key)
	return current.deliver
}

// Active reports whether the job for key has not finished.
func (j *Jobs) Active(key string) bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.running[key] != nil
}

// Cancel abandons the job for key: its context is canceled and its result is
// discarded.
func (j *Jobs) Cancel(key string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if current := j.running[key]; current != nil {
		current.cancel()
		delete(j.running, key)
	}
}

// CancelPrefix abandons every job whose key starts with prefix, such as the
// jobs that belong to a window being closed.
func (j *Jobs) CancelPrefix(prefix string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	for key, current := range j.running {
		if strings.HasPrefix(key, prefix) {
			current.cancel()
			delete(j.running, key)
		}
	}
}

func (j *Jobs) workerDone() {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.workers--
	if j.workers == 0 {
		j.idle.Broadcast()
	}
}

// Wait blocks until every worker has returned. A timer can start a new job
// concurrently with Wait, including when there were no previous workers.
func (j *Jobs) Wait() {
	j.mu.Lock()
	defer j.mu.Unlock()
	for j.workers != 0 {
		j.idle.Wait()
	}
}

// Close abandons all jobs, refuses new ones, and waits for running work to
// return.
func (j *Jobs) Close() {
	j.mu.Lock()
	j.closed = true
	if j.heapTimer != nil {
		j.heapTimer.Stop()
		j.heapTimer = nil
	}
	for key, current := range j.running {
		current.cancel()
		delete(j.running, key)
	}
	j.mu.Unlock()
	j.Wait()
}
