package capture

import (
	"slices"

	"github.com/josexy/flowlens/internal/desktop/logic"
)

func (t *Table) rowIndex(id uint64) int {
	if id == 0 {
		return -1
	}
	if row := t.mounted[id]; row != nil {
		if i := row.index.Peek(); i >= 0 && i < len(t.rows) && t.rows[i].ID == id {
			return i
		}
	}
	return slices.Index(t.items.Peek(), id)
}

func (t *Table) replaceSelection(index int) {
	id := t.rows[index].ID
	t.selection.Replace(id)
	t.active.Set(id)
	t.syncChoice(true)
}

// The native set retains missing keys. Rebuild it only when identities
// actually disappear. Replace also sheds the old map's high-water capacity.
func (t *Table) pruneSelection(items []uint64) {
	count := t.selection.PeekLen()
	cursor := t.active.Peek()
	first, focus := uint64(0), uint64(0)
	if current := t.source.SelectedEntry(); current != nil {
		focus = current.ID
	}
	found := false
	remaining := 0
	for _, row := range items {
		if row == cursor {
			found = true
		}
		if count > 0 && t.selection.PeekHas(row) {
			remaining++
			if first == 0 || row == focus {
				first = row
			}
		}
	}
	if count != remaining {
		survivors := make([]uint64, 0, remaining)
		for _, row := range items {
			if t.selection.PeekHas(row) {
				survivors = append(survivors, row)
			}
		}
		t.selection.Replace(survivors...)
		t.menu.Set(false)
		t.menuTarget = tableMenuTarget{}
	}
	if !found {
		t.active.Set(first)
	}
}

// Selection changes never open a closed panel. A modifier may put the
// keyboard cursor on a deselected row without changing the inspection.
func (t *Table) syncChoice(changed bool) {
	if !changed {
		return
	}
	n := t.selection.PeekLen()
	t.source.SetSelectedCount(n)
	if n == 0 {
		t.focusEntry(nil)
		return
	}
	active := t.active.Peek()
	if t.selection.PeekHas(active) {
		if i := t.rowIndex(active); i >= 0 {
			t.focusEntry(t.rows[i])
			return
		}
	}
	if old := t.source.SelectedEntry(); old != nil && t.selection.PeekHas(old.ID) {
		if i := t.rowIndex(old.ID); i >= 0 {
			t.focusEntry(t.rows[i])
			return
		}
	}
	for _, entry := range t.rows {
		if t.selection.PeekHas(entry.ID) {
			t.focusEntry(entry)
			return
		}
	}
}

func (t *Table) focusEntry(entry *logic.TrafficEntry) {
	var id uint64
	if entry != nil {
		id = entry.ID
	}
	t.inspected.Set(id)
	if t.source.SelectedEntry() != entry {
		t.source.SelectEntry(entry)
	}
}

func (t *Table) showDetails(entry *logic.TrafficEntry) {
	if entry == nil || !t.selection.PeekHas(entry.ID) {
		return
	}
	index := t.rowIndex(entry.ID)
	if index < 0 {
		return
	}
	t.focusEntry(t.rows[index])
	t.source.SetShowDetail(true)
	t.focusList()
}

func (t *Table) CloseDetails() {
	t.source.SetShowDetail(false)
	t.focusList()
}

func (t *Table) focusList() {
	t.focusRequested = t.list == nil
	if t.list != nil {
		t.list.Focus()
	}
}
