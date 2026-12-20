package store

import (
	"context"
	"maps"

	"github.com/josexy/flowlens/internal/desktop/runtime"
	settingservice "github.com/josexy/flowlens/internal/services/setting_service"
)

// Ordinary and quick proxy saves have no authority over the independently
// committed layout. Their snapshots can predate a narrow save's completion.
func (s *SettingsStore) acceptPreferences(next *settingservice.Settings, before *settingservice.TrafficDetailConfig) {
	if before != s.Current.TrafficDetailConfig {
		next.TrafficDetailConfig = s.Current.TrafficDetailConfig
	}
	s.Current = next
}

type OverviewPanel uint8

const (
	DistributionPanel OverviewPanel = iota
	TimelinePanel
)

// Keep explicit edits made during a write separate so a failed change cannot
// hitch a ride on the next save. Later edits of the same field win.
type layoutEdits struct {
	orientation            settingservice.TrafficDetailLayout
	distribution, timeline *bool
	height                 float32
	splits                 map[string]float32
	done                   func(error)
}

func (e layoutEdits) apply(base *settingservice.TrafficDetailConfig) *settingservice.TrafficDetailConfig {
	c := base.Clone()
	if c == nil {
		c = &settingservice.TrafficDetailConfig{Layout: settingservice.TrafficDetailLayoutVertical}
	}
	if e.orientation != "" {
		c.Layout = e.orientation
	}
	if e.distribution != nil {
		c.Overview.Distribution = *e.distribution
	}
	if e.timeline != nil {
		c.Overview.Timeline = *e.timeline
	}
	if e.height != 0 {
		c.Overview.Height = e.height
	}
	if len(e.splits) > 0 {
		if c.Splits == nil {
			c.Splits = make(map[string]float32)
		}
		maps.Copy(c.Splits, e.splits)
	}
	return c
}

func (s *SettingsStore) layout() *settingservice.TrafficDetailConfig {
	s.detailChanges.Observe()
	if s.layoutPreview != nil {
		return s.layoutPreview
	}
	if s.Current == nil {
		return nil
	}
	return s.Current.TrafficDetailConfig
}

func (s *SettingsStore) TrafficOverview() settingservice.TrafficOverviewConfig {
	var o settingservice.TrafficOverviewConfig
	if c := s.layout(); c != nil {
		o = c.Overview
	}
	if o.Height == 0 {
		o.Height = settingservice.DefaultOverviewHeight
	}
	return o
}

// TimelineSaved distinguishes a temporary close from one committed to disk.
func (s *SettingsStore) TimelineSaved() bool {
	s.detailChanges.Observe()
	return s.Current != nil && s.Current.TrafficDetailConfig != nil && s.Current.TrafficDetailConfig.Overview.Timeline
}

func (s *SettingsStore) ToggleOverview(panel OverviewPanel) {
	if s.Current == nil {
		return
	}
	o := s.TrafficOverview()
	switch panel {
	case DistributionPanel:
		s.layoutPending.distribution = new(!o.Distribution)
	case TimelinePanel:
		s.layoutPending.timeline = new(!o.Timeline)
	default:
		return
	}
	s.previewLayout(false)
}

func (s *SettingsStore) SetOverviewHeight(height float32) {
	if s.Current == nil || !(height >= settingservice.MinOverviewHeight && height <= settingservice.MaxOverviewHeight) || height == s.TrafficOverview().Height {
		return
	}
	s.layoutPending.height = height
	s.previewLayout(true)
}

func (s *SettingsStore) TrafficDetailLayout() settingservice.TrafficDetailLayout {
	if c := s.layout(); c != nil {
		return normalizeDetailLayout(c.Layout)
	}
	return settingservice.TrafficDetailLayoutVertical
}

func (s *SettingsStore) ToggleTrafficDetailLayout(done func(error)) bool {
	if s.Current == nil || s.SavingTrafficDetailConfig {
		return false
	}
	next := settingservice.TrafficDetailLayoutHorizontal
	if s.TrafficDetailLayout() == next {
		next = settingservice.TrafficDetailLayoutVertical
	}
	s.layoutPending.orientation = next
	s.layoutPending.done = done
	s.previewLayout(false)
	return true
}

func (s *SettingsStore) TrafficDetailSplit(name string, fallback float32) float32 {
	if c := s.layout(); c != nil {
		if percent, ok := c.Splits[name]; ok {
			return percent
		}
	}
	return fallback
}

func (s *SettingsStore) SetTrafficDetailSplit(name string, percent float32) {
	if s.Current == nil || percent == s.TrafficDetailSplit(name, 0) {
		return
	}
	if s.layoutPending.splits == nil {
		s.layoutPending.splits = make(map[string]float32)
	}
	s.layoutPending.splits[name] = percent
	s.previewLayout(true)
}

func (s *SettingsStore) previewLayout(debounce bool) {
	if s.stopDetailSave != nil {
		s.stopDetailSave()
		s.stopDetailSave = nil
	}
	base := s.layoutWriting
	if base == nil {
		base = s.Current.TrafficDetailConfig
	}
	s.layoutPreview = s.layoutPending.apply(base)
	if debounce && s.afterLayoutSave == nil {
		s.stopDetailSave = s.clock.After(detailSaveDelay, func() {
			s.stopDetailSave = nil
			s.saveLayout()
			s.detailChanges.publish()
		})
	} else {
		s.saveLayout()
	}
	s.detailChanges.publish()
}

// WaitForLayoutSave is the last quit guard. Flush a pending divider edit
// through the existing queue, including edits made during an older write.
func (s *SettingsStore) WaitForLayoutSave(proceed func()) bool {
	if s.layoutPreview == nil {
		return false
	}
	if s.afterLayoutSave == nil {
		s.afterLayoutSave = proceed
	}
	if s.stopDetailSave != nil {
		s.stopDetailSave()
		s.stopDetailSave = nil
	}
	s.saveLayout()
	return true
}

func (s *SettingsStore) saveLayout() {
	if s.layoutWriting != nil || s.stopDetailSave != nil || s.layoutPreview == nil {
		return
	}
	config, done := s.layoutPreview, s.layoutPending.done
	s.layoutWriting = config
	s.layoutPending = layoutEdits{}
	s.SavingTrafficDetailConfig = true
	runtime.Run(s.rt.Jobs, trafficDetailJob, func(context.Context) (struct{}, error) {
		return struct{}{}, s.deps.Backend.SaveTrafficDetailConfig(config)
	}, func(_ struct{}, err error) {
		s.layoutWriting = nil
		s.SavingTrafficDetailConfig = false
		if err == nil {
			s.Current.TrafficDetailConfig = config
		}
		if s.layoutPreview == config {
			s.layoutPreview = nil
		} else {
			s.layoutPreview = s.layoutPending.apply(s.Current.TrafficDetailConfig)
			s.saveLayout()
		}
		s.detailChanges.publish()
		if done != nil {
			done(err)
		} else if err != nil && s.OnLayoutError != nil {
			s.OnLayoutError(err)
		}
		if resume := s.afterLayoutSave; resume != nil && s.layoutPreview == nil {
			s.afterLayoutSave = nil
			resume()
		}
	})
}
