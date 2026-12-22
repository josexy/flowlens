package logic

import (
	"fmt"
	"strconv"
	"strings"

	conditions "github.com/josexy/flowlens/internal/services/network_condition_service"
	"github.com/josexy/flowlens/locales"
)

func ConditionProfile(name string) string {
	switch name {
	case "3g":
		return "3G"
	case "slow4g":
		return locales.NetworkSlow4g()
	case "4g":
		return "4G"
	}
	return locales.NetworkCustom()
}
func ConditionRate(kbps int64) string {
	if kbps == conditions.Unlimited {
		return locales.NetworkUnlimited()
	}
	if kbps < 1000 {
		return strconv.FormatInt(kbps, 10) + " Kbps"
	}
	return ConditionMbps(kbps) + " Mbps"
}

// ConditionMbps preserves the last Kbps even at the maximum supported rate.
func ConditionMbps(kbps int64) string {
	return strings.TrimRight(strings.TrimRight(fmt.Sprintf("%d.%03d", kbps/1000, kbps%1000), "0"), ".")
}
func ConditionSummary(c conditions.State, full bool) string {
	if !c.Enabled {
		return locales.CommonDisabled()
	}
	if c.Mode == conditions.ByRules {
		return fmt.Sprintf("%s (%d)", locales.NetworkRules(), c.ActiveRules())
	}
	p := c.Global
	label := ConditionProfile(p.Preset)
	if !full {
		return label
	}
	return fmt.Sprintf("%s · ↓ %s  ↑ %s · %d ± %d ms", label, ConditionRate(p.DownloadKbps), ConditionRate(p.UploadKbps), p.LatencyMS, p.JitterMS)
}
