package networkconditionservice

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"path/filepath"
	"sync"
	"testing"

	"github.com/josexy/flowlens/internal/pkg/database"
	"github.com/josexy/flowlens/internal/pkg/ruleset"
)

func TestProfiles(t *testing.T) {
	for _, p := range []Profile{{"3g", 500, 500, 400, 50}, {"slow4g", 1600, 750, 150, 30}, {"4g", 9000, 1500, 60, 10}} {
		if Preset(p.Preset) != p || p.Validate() != nil {
			t.Fatal(p)
		}
	}
	for _, p := range []Profile{{Custom, Unlimited, Unlimited, MaxDelayMS, 0}, {Custom, 1, maxRate, 0, 0}} {
		if p.Validate() != nil {
			t.Fatal(p)
		}
	}
	for _, p := range []Profile{{Custom, 0, 1, 0, 0}, {Custom, 1, -2, 0, 0}, {Custom, 1, math.MaxInt64, 0, 0}, {Custom, 1, 1, MaxDelayMS, 1}, {Custom, 1, 1, -1, 0}, {Custom, 1, 1, 4, 5}, {Custom, 1, 1, 3, -1}, {"3g", 1, 1, 1, 1}} {
		if p.Validate() == nil {
			t.Fatal(p)
		}
	}
	for input, want := range map[string]int64{"1.6": 1600, "0.0010": 1, "1": 1000, "0.0001": 0, "1e4": 0, "-1": 0, "": 0, "NaN": 0, "0": 0, "99999999999999999": 0} {
		if got, err := ParseRate(input, "Mbps"); got != want || (err == nil) != (want > 0) {
			t.Fatal(input, got, err)
		}
	}
	if got, err := ParseRate("1000", "Kbps"); err != nil || BytesPerSecond(got) != 125000 {
		t.Fatal(got, err)
	}
}

func fixture(t *testing.T, db *sql.DB) (*Service, State) {
	t.Helper()
	if db == nil {
		var err error
		db, err = database.OpenAt(filepath.Join(t.TempDir(), "test.db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
	}
	s := New(db)
	s.ServiceStartup(t.Context())
	t.Cleanup(func() { s.ServiceShutdown() })
	c, err := s.GetState(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return s, c
}
func TestConditionRules(t *testing.T) {
	s, c := fixture(t, nil)
	if c.Enabled || c.Mode != Global || c.Global != Preset("3g") || len(c.Rules) != 0 {
		t.Fatal(c)
	}
	c.Mode, c.Enabled = ByRules, true
	c.Rules = []Rule{
		{Meta: ruleset.Meta{Name: "first", Enabled: true, URLPattern: "https://Host/x%2F*?Y=*"}, Method: "POST", Profile: Preset("4g")},
		{Meta: ruleset.Meta{Name: "fallback", Enabled: true, URLPattern: "*"}, Method: "ALL", Profile: Preset("slow4g")},
	}
	saved, err := s.Apply(c)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Apply(c); !errors.Is(err, ruleset.ErrRevisionConflict) {
		t.Fatal(err)
	}
	const url = "https://HOST/x%2Fabc?Y=a"
	for _, tc := range [][3]string{{"POST", url, "first"}, {"POST", "https://host/x/abc?Y=a", "fallback"}, {"GET", url, "fallback"}, {"POST", "https://host/x%2fabc?y=a", "fallback"}} {
		m, ok := s.Match(tc[0], tc[1])
		if !ok || m.RuleName != tc[2] {
			t.Fatal(tc, m)
		}
	}
	saved.Rules[0], saved.Rules[1] = saved.Rules[1], saved.Rules[0]
	saved, err = s.Apply(saved)
	if err != nil {
		t.Fatal(err)
	}
	m, _ := s.Match("POST", url)
	if m.RuleName != "fallback" || saved.Global != Preset("3g") {
		t.Fatal(m, saved)
	}
	saved.Rules[0].Enabled = false
	saved.Mode = Global
	saved, err = s.Apply(saved)
	if err != nil {
		t.Fatal(err)
	}
	m, _ = s.Match("POST", url)
	if m.RuleID != "" || m.Profile != Preset("3g") || saved.ActiveRules() != 1 {
		t.Fatal(m, saved)
	}
	for _, bad := range []Rule{{Method: "BAD"}, {Meta: ruleset.Meta{ID: controlID}}, saved.Rules[1]} {
		invalid := saved.Clone()
		invalid.Rules = append(invalid.Rules, bad)
		if _, err = s.Apply(invalid); err == nil {
			t.Fatal("accepted invalid rule")
		}
	}
}

func TestConditionPatternWhitespace(t *testing.T) {
	db, err := database.OpenAt(filepath.Join(t.TempDir(), "rules.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	s, c := fixture(t, db)
	const pattern = "https://Host/a%2Fb?x=*"
	c.Enabled, c.Mode = true, ByRules
	c.Rules = []Rule{{
		Meta:   ruleset.Meta{Name: "padded", Enabled: true, URLPattern: " \t" + pattern + "\u3000"},
		Method: "POST", Profile: Preset("4g"),
	}}
	saved, err := s.Apply(c)
	if err != nil {
		t.Fatal(err)
	}
	if got := saved.Rules[0].URLPattern; got != pattern {
		t.Errorf("saved pattern = %q, want %q", got, pattern)
	}
	invalid := saved.Clone()
	invalid.Rules[0].URLPattern = " \t\u3000"
	if _, err := s.Apply(invalid); err == nil {
		t.Fatal("accepted whitespace-only pattern")
	}
	check := func(s *Service) {
		t.Helper()
		if m, ok := s.Match("POST", "https://host/a%2Fb?x=1"); !ok || m.RuleID != saved.Rules[0].ID {
			t.Fatal("missing match for trimmed pattern", m)
		}
	}
	check(s)
	s.ServiceShutdown()
	// Older versions could also save padded and entirely blank patterns.
	if _, err := db.Exec(`INSERT INTO network_condition_rules
		SELECT 'legacy', 'legacy', 1, 2, 'GET', ' https://host/old/* ', kind, profile_json, 0, 0 FROM network_condition_rules WHERE kind='rule'
		UNION ALL
		SELECT 'blank', 'blank', 1, 3, 'ALL', '   ', kind, profile_json, 0, 0 FROM network_condition_rules WHERE kind='rule'`); err != nil {
		t.Fatal(err)
	}
	s, loaded := fixture(t, db)
	if loaded.Revision != saved.Revision || len(loaded.Rules) != 3 || loaded.Rules[0].URLPattern != pattern {
		t.Fatal("unexpected persisted rule", loaded)
	}
	check(s)
	if m, ok := s.Match("GET", "https://host/old/item"); !ok || m.RuleID != "legacy" || loaded.ActiveRules() != 2 || loaded.Rules[2].UnavailableReason == "" {
		t.Fatal("legacy rule availability", m, loaded)
	}
}

func TestConditionPersistence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "saved.db")
	open := func() *sql.DB {
		db, err := database.OpenAt(path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
		return db
	}
	db := open()
	exec := func(q string) {
		t.Helper()
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	exec("INSERT INTO network_condition_rules VALUES('future','test',1,1,'ALL','*','future','{}',0,0)")
	s, c := fixture(t, db)
	if len(c.Rules) != 1 || c.Rules[0].UnavailableReason == "" || c.ActiveRules() != 0 {
		t.Fatal(c)
	}
	c.Enabled = true
	c.Mode = ByRules
	c, err := s.Apply(c)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Match("GET", "https://a/"); ok {
		t.Fatal("unsupported match")
	}
	signal := s.current.Load().release
	exec("CREATE TRIGGER fail BEFORE UPDATE ON network_condition_rules BEGIN SELECT RAISE(ABORT,'fail'); END")
	c.Enabled = false
	c.Mode = Global
	if _, err = s.Apply(c); err == nil {
		t.Fatal("missing rollback")
	}
	select {
	case <-signal:
		t.Fatal("failed disable released waiters")
	default:
	}
	s.ServiceShutdown()
	db.Close()
	db = open()
	s, c = fixture(t, db)
	if !c.Enabled || c.Revision != 1 || c.Mode != ByRules || c.Rules[0].UnavailableReason == "" {
		t.Fatal(c)
	}
	exec("DROP TRIGGER fail; DELETE FROM network_condition_rules WHERE id='@global'")
	s.ServiceShutdown()
	db.Close()
	db = open()
	s = New(db)
	s.ServiceStartup(t.Context())
	defer s.ServiceShutdown()
	if err = s.WaitReady(t.Context()); err == nil {
		t.Fatal("accepted missing control")
	}
	if _, err = s.Apply(c); err == nil {
		t.Fatal("overwrote invalid control")
	}
}

func TestConditionPublication(t *testing.T) {
	s, c := fixture(t, nil)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if !errors.Is(s.WaitReady(ctx), context.Canceled) {
		t.Fatal("cancellation ignored")
	}
	c.Enabled = true
	var wg sync.WaitGroup
	results := make(chan error, 8)
	for range cap(results) {
		wg.Go(func() { _, err := s.Apply(c); results <- err })
	}
	wg.Wait()
	close(results)
	n := 0
	for err := range results {
		if err == nil {
			n++
		} else if !errors.Is(err, ruleset.ErrRevisionConflict) {
			t.Fatal(err)
		}
	}
	if n != 1 {
		t.Fatal(n)
	}
	c, _ = s.GetState(t.Context())
	for range 20 {
		before, _ := s.Match("GET", "*")
		for _, enable := range []bool{true, false, true} {
			c.Enabled = enable
			var err error
			c, err = s.Apply(c)
			if err != nil {
				t.Fatal(err)
			}
			if enable {
				now, _ := s.Match("GET", "*")
				select {
				case <-now.Release:
					t.Fatal("released current policy")
				default:
				}
			}
		}
		now, _ := s.Match("GET", "*")
		if now.Release == before.Release {
			t.Fatal("reused signal")
		}
		select {
		case <-before.Release:
		default:
			t.Fatal("missed disable")
		}
	}
}
