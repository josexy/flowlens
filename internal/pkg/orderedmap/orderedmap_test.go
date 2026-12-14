package orderedmap

import (
	"encoding/json"
	"iter"
	"slices"
	"sync"
	"testing"
)

func TestEmptyAndClear(t *testing.T) {
	for _, tc := range []struct {
		name string
		m    *OrderedMap[string, int]
	}{
		{"new", New[string, int]()},
		{"with capacity", NewWithCapacity[string, int](64)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := tc.m
			checkEmpty := func() {
				t.Helper()
				if m.Len() != 0 || m.Front() != nil || m.Back() != nil || len(m.Keys()) != 0 || len(m.Values()) != 0 {
					t.Fatalf("expected empty map, got %v", m)
				}
				if v, ok := m.Get("a"); ok || v != 0 || m.Contains("a") {
					t.Fatalf("missing key: got %d, %t", v, ok)
				}
			}
			checkEmpty()
			if !m.Set("a", 1) || m.Len() != 1 || !m.Contains("a") || m.Contains("b") {
				t.Fatal("first insert did not add exactly one key")
			}
			m.Set("b", 2)
			m.Clear()
			checkEmpty()
			if m.Contains("b") {
				t.Fatal("Clear retained second key")
			}
			if !m.Set("c", 3) || m.Len() != 1 {
				t.Fatal("cannot reuse map after Clear")
			}
		})
	}
}

func TestSetOrderAndValues(t *testing.T) {
	for _, tc := range []struct {
		name     string
		front    bool
		key      string
		inserted bool
		keys     []string
		values   []int
	}{
		{"append", false, "d", true, []string{"a", "b", "c", "d"}, []int{1, 2, 3, 99}},
		{"update in place", false, "b", false, []string{"a", "b", "c"}, []int{1, 99, 3}},
		{"prepend", true, "d", true, []string{"d", "a", "b", "c"}, []int{99, 1, 2, 3}},
		{"update at front", true, "b", false, []string{"b", "a", "c"}, []int{99, 1, 3}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := New[string, int]()
			m.Set("a", 1)
			m.Set("b", 2)
			m.Set("c", 3)
			set := m.Set
			if tc.front {
				set = m.SetFront
			}
			if got := set(tc.key, 99); got != tc.inserted {
				t.Fatalf("inserted = %t, want %t", got, tc.inserted)
			}
			if got, ok := m.Get(tc.key); !ok || got != 99 {
				t.Fatalf("Get(%q) = %d, %t", tc.key, got, ok)
			}
			if m.Len() != len(tc.keys) || !slices.Equal(m.Keys(), tc.keys) || !slices.Equal(m.Values(), tc.values) {
				t.Fatalf("keys %v, values %v, want %v, %v", m.Keys(), m.Values(), tc.keys, tc.values)
			}
		})
	}
}

func TestGetOrSet(t *testing.T) {
	m := New[string, int]()
	if v, loaded := m.GetOrSet("k", 7); loaded || v != 7 || m.Len() != 1 {
		t.Fatalf("insert: %d, loaded=%t, len=%d", v, loaded, m.Len())
	}
	if v, loaded := m.GetOrSet("k", 99); !loaded || v != 7 || m.Len() != 1 {
		t.Fatalf("existing: %d, loaded=%t, len=%d", v, loaded, m.Len())
	}
	if v, ok := m.Get("k"); !ok || v != 7 {
		t.Fatalf("Get after GetOrSet: %d, %t", v, ok)
	}
}

func TestDelete(t *testing.T) {
	m := New[string, int]()
	m.Set("a", 1)
	m.Set("b", 2)
	m.Set("c", 3)
	if v, ok := m.Delete("b"); !ok || v != 2 || m.Contains("b") {
		t.Fatalf("delete: %d, %t, remaining %v", v, ok, m)
	}
	if v, ok := m.Delete("b"); ok || v != 0 {
		t.Fatalf("second delete: %d, %t", v, ok)
	}
	if m.Len() != 2 || !slices.Equal(m.Keys(), []string{"a", "c"}) {
		t.Fatalf("after deletion: %v", m)
	}
	m.Delete("a")
	m.Delete("c")
	if m.Len() != 0 || m.Front() != nil || m.Back() != nil {
		t.Fatal("deleting all elements did not empty map")
	}
}

func TestDeleteFront(t *testing.T) {
	m := New[int, int]()
	for i := range 5 {
		m.Set(i, i+10)
	}
	for i := range 5 {
		if v, ok := m.DeleteFront(); !ok || v != i+10 || m.Contains(i) || m.Len() != 4-i {
			t.Fatalf("step %d: %d, %t, remaining %v", i, v, ok, m)
		}
	}
	if v, ok := m.DeleteFront(); ok || v != 0 || m.Front() != nil || m.Back() != nil {
		t.Fatalf("empty: %d, %t", v, ok)
	}
}

func TestMoveAndTraverse(t *testing.T) {
	for _, tc := range []struct {
		name, key string
		want      []string
	}{
		{"front", "c", []string{"c", "a", "b"}},
		{"back", "a", []string{"b", "c", "a"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := New[string, int]()
			move := m.MoveToFront
			if tc.name == "back" {
				move = m.MoveToBack
			}
			if move("missing") {
				t.Fatal("moved a missing key")
			}
			m.Set("a", 1)
			m.Set("b", 2)
			m.Set("c", 3)
			if !move(tc.key) || !slices.Equal(m.Keys(), tc.want) {
				t.Fatalf("keys = %v, want %v", m.Keys(), tc.want)
			}
			if m.Front() == nil || m.Front().Key() != tc.want[0] || m.Back() == nil || m.Back().Key() != tc.want[2] {
				t.Fatalf("incorrect ends: %v", m)
			}
			var keys []string
			for e := m.Front(); e != nil; e = m.Next(e) {
				keys = append(keys, e.Key())
			}
			if !slices.Equal(keys, tc.want) {
				t.Fatalf("traversal = %v, want %v", keys, tc.want)
			}
		})
	}
}

func TestIteration(t *testing.T) {
	m := New[int, int]()
	for i := range 5 {
		m.Set(i, i*2)
	}
	for _, tc := range []struct {
		name string
		seq  iter.Seq2[int, int]
		want []int
		stop int
	}{
		{"forward", m.All(), []int{0, 1, 2, 3, 4}, 2},
		{"backward", m.Backward(), []int{4, 3, 2, 1, 0}, 3},
		{"for each", m.ForEach, []int{0, 1, 2, 3, 4}, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, n := range []int{len(tc.want), tc.stop} {
				var keys []int
				for k, v := range tc.seq {
					if v != 2*k {
						t.Fatalf("value at %d = %d, want %d", k, v, 2*k)
					}
					keys = append(keys, k)
					if n == tc.stop && len(keys) == n {
						break
					}
				}
				if !slices.Equal(keys, tc.want[:n]) {
					t.Fatalf("keys = %v, want %v", keys, tc.want[:n])
				}
			}
		})
	}
}

func TestFilter(t *testing.T) {
	m := New[int, int]()
	for i := range 6 {
		m.Set(i, i)
	}
	even := m.Filter(func(_, v int) bool { return v%2 == 0 })
	if even.Len() != 3 || !slices.Equal(even.Keys(), []int{0, 2, 4}) {
		t.Fatalf("even = %v", even)
	}
	if none := m.Filter(func(k, v int) bool { return false }); none.Len() != 0 {
		t.Fatalf("expected no matches, got %v", none)
	}
}

func TestOrderedRepresentations(t *testing.T) {
	m := New[string, int]()
	check := func(wantJSON, wantText string) {
		t.Helper()
		data, err := json.Marshal(m)
		if err != nil || string(data) != wantJSON {
			t.Fatalf("marshal: %s, %v, want %s", data, err, wantJSON)
		}
		if got := m.String(); got != wantText {
			t.Fatalf("String = %q, want %q", got, wantText)
		}
	}
	check("{}", "OrderedMap{}")
	m.Set("one", 1)
	m.Set("two", 2)
	m.Set("three", 3)
	check(`{"one":1,"two":2,"three":3}`, "OrderedMap{one:1, two:2, three:3}")
	decoded := New[string, int]()
	if err := json.Unmarshal([]byte(`{"gamma":30,"alpha":10,"beta":20}`), decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.Len() != 3 || !slices.Equal(decoded.Keys(), []string{"gamma", "alpha", "beta"}) || !slices.Equal(decoded.Values(), []int{30, 10, 20}) {
		t.Fatalf("decoded %v", decoded)
	}
}

func TestMarshalUnmarshalRoundtrip(t *testing.T) {
	m := New[string, string]()
	m.Set("second", "two")
	m.Set("first", "one")
	data, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	restored := New[string, string]()
	if err := json.Unmarshal(data, restored); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(m.Keys(), restored.Keys()) || !slices.Equal(m.Values(), restored.Values()) {
		t.Fatalf("round trip: %v, want %v", restored, m)
	}
}

func TestConcurrentReadWrite(t *testing.T) {
	om := New[int, int]()
	const goroutines = 50
	const ops = 100

	var wg sync.WaitGroup
	for g := range goroutines {
		wg.Go(func() {
			for i := range ops {
				om.Set(g*ops+i, i)
			}
		})
		wg.Go(func() {
			for range ops {
				_ = om.Len()
				_ = om.Keys()
			}
		})
		wg.Go(func() {
			for i := range ops {
				om.Delete(g*ops + i)
			}
		})
	}
	wg.Wait()
	if om.Len() != len(om.Keys()) {
		t.Fatal("key count disagrees with length after concurrent mutations")
	}
}

func TestConcurrentForEach(t *testing.T) {
	om := New[int, int]()
	for i := range 100 {
		om.Set(i, i)
	}

	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			count := 0
			om.ForEach(func(k, v int) bool {
				if k != count || v != k {
					t.Errorf("entry %d: %d=%d", count, k, v)
					return false
				}
				count++
				return true
			})
			if count != 100 {
				t.Errorf("visited %d entries, want 100", count)
			}
		})
	}
	wg.Wait()
}

func TestTailValuesReturnsLatestInsertionWindow(t *testing.T) {
	om := New[int, string]()
	om.Set(1, "one")
	om.Set(2, "two")
	om.Set(3, "three")
	om.Set(4, "four")

	if got := om.TailValues(2); !slices.Equal(got, []string{"three", "four"}) {
		t.Fatalf("TailValues(2) = %v, want [three four]", got)
	}
	if got := om.TailValues(10); !slices.Equal(got, []string{"one", "two", "three", "four"}) {
		t.Fatalf("TailValues(10) = %v, want all values", got)
	}
	if got := om.TailValues(0); len(got) != 0 {
		t.Fatalf("TailValues(0) = %v, want empty", got)
	}
}
