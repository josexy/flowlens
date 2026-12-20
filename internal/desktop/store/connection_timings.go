package store

import "github.com/josexy/flowlens/internal/desktop/logic"

// Match the TCP phase ownership used by HAR. A tunnel may be redialed, and
// even the first request often starts after its connection was established.
type connectionKey struct {
	source, destination string
	established         int64
	tcpStart, tcpEnd    int64
}

type connectionOwner struct {
	start int64
	id    uint64
}

func connectionUse(entry *logic.TrafficEntry) (connectionKey, connectionOwner, bool) {
	if entry == nil || entry.Metadata == nil || entry.Request == nil || entry.Request.Metrics == nil || logic.IsRawTCP(entry) {
		return connectionKey{}, connectionOwner{}, false
	}
	md, m := entry.Metadata, entry.Request.Metrics
	c := md.ConnectionTimings
	if c == nil || c.ConnectStartedAtMicros < 0 || c.ConnectEndedAtMicros < c.ConnectStartedAtMicros ||
		m.StartedAtMicros < 0 || m.EndedAtMicros >= 0 && c.ConnectEndedAtMicros > m.EndedAtMicros ||
		md.LocalConnectionEstablishedAt.IsZero() && md.LocalSourceAddr == "" && md.LocalDestinationAddr == "" {
		return connectionKey{}, connectionOwner{}, false
	}
	key := connectionKey{md.LocalSourceAddr, md.LocalDestinationAddr, md.LocalConnectionEstablishedAt.UnixMicro(),
		c.ConnectStartedAtMicros, c.ConnectEndedAtMicros}
	return key, connectionOwner{m.StartedAtMicros, entry.ID}, true
}

func (a connectionOwner) before(b connectionOwner) bool {
	return a.start < b.start || a.start == b.start && a.id < b.id
}

type connectionOwners map[connectionKey]connectionOwner

func (owners *connectionOwners) observe(entry *logic.TrafficEntry) (connectionKey, bool) {
	key, use, ok := connectionUse(entry)
	if !ok {
		return connectionKey{}, false
	}
	if *owners == nil {
		*owners = make(connectionOwners)
	}
	first, found := (*owners)[key]
	if !found || use.before(first) {
		(*owners)[key] = use
	}
	return key, found
}

// A history never gains new rows. Keep only connections used more than once
// after the background scan of the unfiltered summaries.
type historyConnections struct {
	seen, shared connectionOwners
}

func (c *historyConnections) observe(entry *logic.TrafficEntry) {
	if key, repeated := c.seen.observe(entry); repeated {
		if c.shared == nil {
			c.shared = make(connectionOwners)
		}
		c.shared[key] = c.seen[key]
	}
}

// ConnectionReused uses the unfiltered source, independent of table ordering.
func (t *trafficChanges) ConnectionReused(entry *logic.TrafficEntry) bool {
	if source := t.connectionSource; source != nil {
		source.ObserveEntries()
		return source.ConnectionReused(entry)
	}
	key, use, ok := connectionUse(entry)
	first, found := t.connections[key]
	return ok && found && first.id != use.id && first.before(use)
}

func (s *TrafficStore) observeConnections(entries []*logic.TrafficEntry) {
	for _, entry := range entries {
		s.connections.observe(entry)
	}
	s.trimConnections()
}

// Bound the live index without losing the first observation of connections
// still in the window when their original requests have been evicted.
func (s *TrafficStore) trimConnections() {
	if len(s.connections) <= 2*TrafficEntryCap {
		return
	}
	active := make(connectionOwners, len(s.Entries))
	for _, p := range s.pinned {
		if key, _, ok := connectionUse(p.Live.Selected); ok {
			if first, found := s.connections[key]; found {
				active[key] = first
			}
		}
	}
	for _, entry := range s.Entries {
		if key, _, ok := connectionUse(entry); ok {
			active[key] = s.connections[key]
		}
	}
	s.connections = active
}
