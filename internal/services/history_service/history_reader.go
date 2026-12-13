package historyservice

import (
	"context"
	"io"
	"slices"

	proxyservice "github.com/josexy/flowlens/internal/services/proxy_service"
)

type historyContextReader struct {
	ctx    context.Context
	reader io.Reader
}

// Only immutable table summaries participate. A scan owns the dictionary,
// so closing a history cannot leave strings or rows in a global cache.
type summaryCache struct {
	strings  map[string]string
	previous *proxyservice.TrafficEntry
}

func (c *summaryCache) common(s string) string {
	if s == "" || len(s) > 256 {
		return s
	}
	if saved, ok := c.strings[s]; ok {
		return saved
	}
	if len(c.strings) < 4096 {
		c.strings[s] = s
	}
	return s
}

func (c *summaryCache) compact(entry *proxyservice.TrafficEntry) {
	if c.previous == nil {
		c.previous = &proxyservice.TrafficEntry{}
		c.strings = make(map[string]string)
	}
	prev := c.previous
	entry.Type = c.common(entry.Type)
	entry.Method = c.common(entry.Method)
	entry.Host = c.common(entry.Host)
	entry.Status = c.common(entry.Status)
	entry.Request = c.message(entry.Request, prev.Request)
	entry.Response = c.message(entry.Response, prev.Response)
	if md := entry.Metadata; md != nil {
		md.LocalSourceAddr = c.common(md.LocalSourceAddr)
		md.LocalDestinationAddr = c.common(md.LocalDestinationAddr)
		md.RemoteSourceAddr = c.common(md.RemoteSourceAddr)
		md.RemoteDestinationAddr = c.common(md.RemoteDestinationAddr)
		if last := prev.Metadata; last != nil {
			md.Process = shareEqual(md.Process, last.Process)
			md.ConnectionTimings = shareEqual(md.ConnectionTimings, last.ConnectionTimings)
			entry.Metadata = shareEqual(md, last)
		}
	}
	c.previous = entry
}

func shareEqual[T comparable](value, previous *T) *T {
	if value != nil && previous != nil && *value == *previous {
		return previous
	}
	return value
}

func (c *summaryCache) message(m, last *proxyservice.HTTPMessage) *proxyservice.HTTPMessage {
	if m == nil {
		return nil
	}
	m.Proto = c.common(m.Proto)
	if last == nil {
		return m
	}
	m.Metrics = shareEqual(m.Metrics, last.Metrics)
	// Summary decoding retains only the first Content-Type and no trailers.
	if slices.Equal(m.HeaderFields, last.HeaderFields) {
		m.HeaderFields = last.HeaderFields
		if m.Proto == last.Proto && m.Metrics == last.Metrics &&
			m.HeadersTruncated == last.HeadersTruncated && m.HeaderOrderUnavailable == last.HeaderOrderUnavailable &&
			m.TrailersTruncated == last.TrailersTruncated && m.TrailerOrderUnavailable == last.TrailerOrderUnavailable {
			return last
		}
	}
	return m
}

func (r historyContextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(p[:min(len(p), 64<<10)])
}
