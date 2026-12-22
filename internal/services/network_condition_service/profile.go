// Package networkconditionservice owns the saved proxy policy and publishes
// detached selections. Listener clocks and exchange state live in the proxy.
package networkconditionservice

import (
	"errors"
	"math"
	"strconv"
	"strings"
	"time"
)

const (
	Global           = "global"
	ByRules          = "rules"
	Custom           = "custom"
	Unlimited  int64 = -1
	maxRate          = math.MaxInt64 / 125
	MaxDelayMS       = int64(math.MaxInt64 / time.Millisecond)
)

type Profile struct {
	Preset                   string
	DownloadKbps, UploadKbps int64
	LatencyMS, JitterMS      int64
}

func Preset(name string) Profile {
	switch name {
	case "3g":
		return Profile{name, 500, 500, 400, 50}
	case "slow4g":
		return Profile{name, 1600, 750, 150, 30}
	case "4g":
		return Profile{name, 9000, 1500, 60, 10}
	}
	return Profile{}
}

// ParseRate performs an exact decimal conversion without float rounding.
func ParseRate(value, unit string) (int64, error) {
	bad := errors.New("expected a positive whole number of Kbps")
	whole, frac, point := strings.Cut(strings.TrimSpace(value), ".")
	if whole == "" || point && frac == "" || strings.Trim(whole+frac, "0123456789") != "" {
		return 0, bad
	}
	places := 0
	switch unit {
	case "Mbps":
		places = 3
	case "Kbps":
	default:
		return 0, bad
	}
	frac = strings.TrimRight(frac, "0")
	if len(frac) > places {
		return 0, bad
	}
	n, err := strconv.ParseInt(whole+frac+strings.Repeat("0", places-len(frac)), 10, 64)
	if err != nil || n < 1 || n > maxRate {
		return 0, bad
	}
	return n, nil
}

func BytesPerSecond(kbps int64) int64 {
	if kbps <= 0 || kbps > maxRate {
		return 0
	}
	return kbps * 125
}

func (p Profile) Validate() error {
	if p.DownloadKbps != Unlimited && BytesPerSecond(p.DownloadKbps) == 0 {
		return errors.New("invalid download rate")
	}
	if p.UploadKbps != Unlimited && BytesPerSecond(p.UploadKbps) == 0 {
		return errors.New("invalid upload rate")
	}
	if p.LatencyMS < 0 || p.LatencyMS > MaxDelayMS {
		return errors.New("invalid latency")
	}
	if p.JitterMS < 0 || p.JitterMS > p.LatencyMS || p.JitterMS > MaxDelayMS-p.LatencyMS {
		return errors.New("invalid jitter")
	}
	if p.Preset != Custom && p != Preset(p.Preset) {
		return errors.New("unsupported network profile")
	}
	return nil
}
