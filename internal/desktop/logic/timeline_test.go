package logic

import "testing"

func TestConnectionSetupSpan(t *testing.T) {
	unknown := TimelineSpan{-1, -1}
	dns, tcp, tls := TimelineSpan{1, 3}, TimelineSpan{3, 9}, TimelineSpan{10, 22}
	for _, tc := range []struct {
		name          string
		dns, tcp, tls TimelineSpan
		encrypted     bool
		want          TimelineSpan
	}{
		{"includes interval before TLS", dns, tcp, tls, true, TimelineSpan{1, 22}},
		{"HTTP", dns, tcp, unknown, false, TimelineSpan{1, 9}},
		{"direct IP", unknown, tcp, tls, true, TimelineSpan{3, 22}},
		{"zero DNS", TimelineSpan{0, 0}, tcp, tls, true, TimelineSpan{0, 22}},
		{"unfinished TCP", dns, TimelineSpan{3, -1}, unknown, false, unknown},
		{"missing handshake", dns, tcp, unknown, true, unknown},
		{"inverted DNS", TimelineSpan{3, 1}, tcp, tls, true, unknown},
		{"DNS overlaps TCP", TimelineSpan{1, 4}, tcp, tls, true, unknown},
		{"TLS overlaps TCP", dns, tcp, TimelineSpan{8, 22}, true, unknown},
	} {
		if got := ConnectionSetupSpan(tc.dns, tc.tcp, tc.tls, tc.encrypted); got != tc.want {
			t.Errorf("%s: got %+v, want %+v", tc.name, got, tc.want)
		}
	}
}

func TestExchangeTimeline(t *testing.T) {
	unknown := TimelineSpan{-1, -1}
	for _, tc := range []struct {
		name                string
		request, response   TimelineSpan
		middle, total, axis TimelineSpan
		overlap             bool
	}{
		{"serial", TimelineSpan{0, 123}, TimelineSpan{456, 999}, TimelineSpan{123, 456}, TimelineSpan{0, 999}, TimelineSpan{0, 999}, false},
		{"immediate", TimelineSpan{0, 0}, TimelineSpan{0, 0}, TimelineSpan{0, 0}, TimelineSpan{0, 0}, TimelineSpan{0, 0}, false},
		{"early reply", TimelineSpan{1, 5}, TimelineSpan{3, 8}, TimelineSpan{3, 5}, TimelineSpan{1, 8}, TimelineSpan{1, 8}, true},
		{"upload outlasts reply", TimelineSpan{1, 8}, TimelineSpan{3, 5}, TimelineSpan{3, 5}, TimelineSpan{1, 5}, TimelineSpan{1, 8}, true},
		{"pending stream", TimelineSpan{1, 2}, TimelineSpan{5, -1}, TimelineSpan{2, 5}, TimelineSpan{1, -1}, TimelineSpan{1, 5}, false},
		{"missing first byte", TimelineSpan{1, 2}, TimelineSpan{-1, 8}, unknown, TimelineSpan{1, 8}, TimelineSpan{1, 8}, false},
		{"unobserved write", TimelineSpan{1, -1}, TimelineSpan{5, 9}, unknown, TimelineSpan{1, 9}, TimelineSpan{1, 9}, false},
		{"canceled", TimelineSpan{1, -1}, unknown, unknown, TimelineSpan{1, -1}, unknown, false},
		{"inverted", TimelineSpan{2, 1}, TimelineSpan{4, 3}, unknown, TimelineSpan{2, 3}, TimelineSpan{2, 3}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := NewExchangeTimeline(tc.request, tc.response)
			if got.Request != tc.request || got.Response != tc.response || got.Middle != tc.middle ||
				got.Total != tc.total || got.Axis != tc.axis || got.Overlap != tc.overlap {
				t.Fatalf("unexpected timeline %+v", got)
			}
		})
	}
}
