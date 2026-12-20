package logic

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"testing"

	proxy "github.com/josexy/flowlens/internal/services/proxy_service"
)

func TestOverviewDistribution(t *testing.T) {
	var rows []*TrafficEntry
	add := func(name, host string, n int) {
		for range n {
			rows = append(rows, &TrafficEntry{Host: host, Metadata: &proxy.Metadata{Process: &proxy.ProcessInfo{Status: proxy.ProcessStatusResolved, AppID: name, DisplayName: "Browser"}}})
		}
	}
	add("A", "X", 6)
	add("A", "Y", 2)
	add("B", "Y", 4)
	check := func(limit int) *TrafficDistribution {
		t.Helper()
		d, err := BuildTrafficDistribution(t.Context(), rows, limit)
		if err != nil {
			t.Fatal(err)
		}
		var total int
		for i, p := range d.Processes {
			sum := 0
			for j := range d.Hosts {
				sum += d.Links[i][j]
			}
			if sum != p.Count {
				t.Fatal(p, sum)
			}
			total += sum
		}
		for j, h := range d.Hosts {
			sum := 0
			for i := range d.Processes {
				sum += d.Links[i][j]
			}
			if sum != h.Count {
				t.Fatal(h, sum)
			}
		}
		if total != len(rows) {
			t.Fatal(total)
		}
		return d
	}
	d := check(8)
	if len(d.Processes) != 2 || d.Processes[0].Label != "Browser" || d.Processes[0].Count != 8 || d.Hosts[0].Key != "X" || d.Links[0][0] != 6 || d.Links[0][1] != 2 || d.Links[1][1] != 4 {
		t.Fatal(d)
	}
	slices.Reverse(rows)
	if !reflect.DeepEqual(d, check(8)) {
		t.Fatal("unstable ties")
	}
	add("C", "Other", 5)
	rows = append(rows, &TrafficEntry{})
	for i := range 20 {
		key := fmt.Sprint(i)
		add(key, key, 1)
	}
	d = check(5)
	if len(d.Processes) != 5 || len(d.Hosts) != 5 || d.Hosts[2].Key != "Other" || d.Hosts[2].Other || !d.Hosts[4].Other || d.Links[4][4] != 20 || d.Links[3][3] != 1 {
		t.Fatal(d)
	}
	for limit := 2; limit <= 8; limit++ {
		check(limit)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := BuildTrafficDistribution(ctx, rows, 4); err != context.Canceled {
		t.Fatal(err)
	}
}

func TestDistributionRepeatedPathsAndStableKeys(t *testing.T) {
	process := &proxy.ProcessInfo{Status: proxy.ProcessStatusResolved, DisplayName: "Browser", ExecutablePath: "C:/Program Files/Browser/bin/browser.exe"}
	row := categoryEntry(1, "shared.test", process)
	rows := make([]*TrafficEntry, 5000)
	for i := range rows {
		rows[i] = row
	}
	ctx := t.Context()
	allocs := testing.AllocsPerRun(5, func() {
		d, err := BuildTrafficDistribution(ctx, rows, 6)
		if err != nil || d.Processes[0].Key != "exe:"+process.ExecutablePath || d.Links[0][0] != len(rows) {
			t.Fatal(err, d)
		}
	})
	if allocs > 100 {
		t.Fatalf("per-row identity allocation: %.0f", allocs)
	}
	rows[0] = categoryEntry(2, "shared.test", &proxy.ProcessInfo{Status: proxy.ProcessStatusResolved, DisplayName: "Browser", AppID: process.ExecutablePath})
	d, err := BuildTrafficDistribution(ctx, rows, 6)
	if err != nil || len(d.Processes) != 2 || d.Links[0][0] != 4999 || d.Links[1][0] != 1 || d.Processes[1].Key != "app:"+process.ExecutablePath {
		t.Fatal(err, d)
	}
}
