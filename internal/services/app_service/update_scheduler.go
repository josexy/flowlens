package appservice

import (
	"context"
	"sync"
	"time"
)

// AutoUpdateCheckConfig keeps update scheduling independent of settings storage.
type AutoUpdateCheckConfig struct {
	Enabled  bool
	Interval time.Duration
}

func normalizeAutoUpdateConfig(config AutoUpdateCheckConfig) AutoUpdateCheckConfig {
	if config.Interval <= 0 {
		config.Interval = 24 * time.Hour
	}
	return config
}

type updateScheduler struct {
	mu           sync.Mutex
	checkedMu    sync.Mutex // serialize successful timestamps and their persistence
	config       AutoUpdateCheckConfig
	lastChecked  time.Time
	lastAttempt  time.Time
	generation   uint64
	startupDelay time.Duration
	startupUntil time.Time
	onChecked    func(time.Time)
	controller   *updateController
	wake         chan struct{}
	done         chan struct{}
	cancel       context.CancelFunc
}

func newUpdateScheduler(controller *updateController, config AutoUpdateCheckConfig, lastChecked time.Time, onChecked func(time.Time)) *updateScheduler {
	return &updateScheduler{
		controller: controller, config: normalizeAutoUpdateConfig(config),
		lastChecked: lastChecked, onChecked: onChecked, startupDelay: 15 * time.Second,
		wake: make(chan struct{}, 1), done: make(chan struct{}),
	}
}

func (s *updateScheduler) start(parent context.Context) {
	ctx, cancel := context.WithCancel(parent)
	s.cancel = cancel
	s.startupUntil = time.Now().Add(s.startupDelay)
	go s.run(ctx)
}

func (s *updateScheduler) stop() {
	s.cancel()
	<-s.done
}

func (s *updateScheduler) notify() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *updateScheduler) configure(config AutoUpdateCheckConfig) {
	s.mu.Lock()
	defer s.mu.Unlock()
	config = normalizeAutoUpdateConfig(config)
	if config == s.config {
		return
	}
	s.config = config
	s.generation++
	s.lastAttempt = time.Time{}
	if !config.Enabled {
		s.controller.cancelBackground()
	}
	s.notify()
}

func (s *updateScheduler) checked(at time.Time) {
	s.checkedMu.Lock()
	defer s.checkedMu.Unlock()
	s.mu.Lock()
	if !at.After(s.lastChecked) {
		s.mu.Unlock()
		return
	}
	s.lastChecked = at
	s.mu.Unlock()
	if s.onChecked != nil {
		s.onChecked(at)
	}
	s.notify()
}

func (s *updateScheduler) delayLocked(now time.Time) time.Duration {
	base := s.lastChecked
	if s.lastAttempt.After(base) {
		base = s.lastAttempt
	}
	if !base.IsZero() {
		elapsed := max(time.Duration(0), now.Sub(base))
		if elapsed < s.config.Interval {
			return s.config.Interval - elapsed
		}
	}
	return max(time.Duration(0), s.startupUntil.Sub(now))
}

func (s *updateScheduler) run(ctx context.Context) {
	defer close(s.done)
	defer s.controller.cancelBackground()
	for {
		s.mu.Lock()
		enabled, generation := s.config.Enabled, s.generation
		delay := s.delayLocked(time.Now())
		s.mu.Unlock()
		var timer *time.Timer
		var tick <-chan time.Time
		if enabled {
			timer = time.NewTimer(delay)
			tick = timer.C
		}
		select {
		case <-ctx.Done():
			if timer != nil {
				timer.Stop()
			}
			return
		case <-s.wake:
			if timer != nil {
				timer.Stop()
			}
			continue
		case <-tick:
		}
		s.mu.Lock()
		if ctx.Err() != nil || !s.config.Enabled || s.generation != generation {
			s.mu.Unlock()
			continue
		}
		done := s.controller.CheckBackground()
		s.mu.Unlock()
		if done != nil {
			select {
			case <-ctx.Done():
				return
			case <-done:
			}
		}
		s.mu.Lock()
		s.lastAttempt = time.Now()
		s.mu.Unlock()
	}
}

// SetAutoUpdateCheck supplies startup preferences and successful-check storage.
// Call before ServiceStartup. Live preference changes use ConfigureAutoUpdateCheck.
func (a *AppService) SetAutoUpdateCheck(config AutoUpdateCheckConfig, lastCheckedAt time.Time, onChecked func(time.Time)) {
	a.autoUpdateMu.Lock()
	defer a.autoUpdateMu.Unlock()
	a.autoUpdateConfig = normalizeAutoUpdateConfig(config)
	a.updateLastCheckedAt, a.updateOnChecked = lastCheckedAt, onChecked
}

// ConfigureAutoUpdateCheck applies saved preferences without restarting.
func (a *AppService) ConfigureAutoUpdateCheck(config AutoUpdateCheckConfig) {
	a.autoUpdateMu.Lock()
	defer a.autoUpdateMu.Unlock()
	a.autoUpdateConfig = normalizeAutoUpdateConfig(config)
	if a.updateScheduler != nil {
		a.updateScheduler.configure(a.autoUpdateConfig)
	}
}
