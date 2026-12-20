package logic

import (
	"cmp"
	"context"
	"fmt"
	"net/url"
	"slices"
	"strings"
)

func localeCompare(left, right string) int {
	if compared := cmp.Compare(strings.ToLower(left), strings.ToLower(right)); compared != 0 {
		return compared
	}
	return cmp.Compare(left, right)
}

// HostSummaryItem counts the requests of a host.
type HostSummaryItem struct {
	Host  string
	Count int
}

// ProcessKinds of a summary item.
const (
	ProcessResolved    = "resolved"
	ProcessUnavailable = "unavailable"
)

// ProcessSummaryItem counts the requests of a process.
type ProcessSummaryItem struct {
	Kind, ProcessKey, Label, DisplayName, ProcessName, IconKey string
	Count                                                      int
}

// BuildHostSummary counts entries per host, sorted by host.
func BuildHostSummary(entries []*TrafficEntry) []HostSummaryItem {
	counts := map[string]int{}
	for _, entry := range entries {
		if host := TrafficCategoryHost(entry); host != "" {
			counts[host]++
		}
	}
	items := make([]HostSummaryItem, 0, len(counts))
	for host, count := range counts {
		items = append(items, HostSummaryItem{Host: host, Count: count})
	}
	slices.SortFunc(items, func(a, b HostSummaryItem) int { return localeCompare(a.Host, b.Host) })
	return items
}

func compareProcessItems(left, right ProcessSummaryItem) int {
	if left.Kind != right.Kind {
		if left.Kind == ProcessUnavailable {
			return 1
		}
		return -1
	}
	if compared := localeCompare(left.Label, right.Label); compared != 0 {
		return compared
	}
	return localeCompare(left.ProcessKey, right.ProcessKey)
}

// BuildProcessSummary counts entries per process, sorted by name, with
// unidentified processes last.
func BuildProcessSummary(entries []*TrafficEntry, unavailableLabel string, keepUnavailable bool) []ProcessSummaryItem {
	summaries := map[processIdentity]*ProcessSummaryItem{}
	unavailable := 0
	for _, entry := range entries {
		id := trafficProcessIdentity(entry)
		if id.prefix == "" {
			unavailable++
			continue
		}
		item, ok := summaries[id]
		if !ok {
			process := processCategory(entry, id.key())
			summaries[id] = &ProcessSummaryItem{
				Kind: ProcessResolved, ProcessKey: process.Key, Label: process.Label,
				DisplayName: process.DisplayName, ProcessName: process.ProcessName, IconKey: process.IconKey, Count: 1,
			}
			continue
		}
		item.Count++
		process := processCategory(entry, item.ProcessKey)
		if item.DisplayName == "" && process.DisplayName != "" {
			item.DisplayName, item.Label = process.DisplayName, process.DisplayName
		}
		if item.ProcessName == "" && process.ProcessName != "" {
			item.ProcessName = process.ProcessName
			if item.DisplayName == "" {
				item.Label = process.ProcessName
			}
		}
		if item.IconKey == "" {
			item.IconKey = process.IconKey
		}
	}
	result := make([]ProcessSummaryItem, 0, len(summaries)+1)
	for _, item := range summaries {
		result = append(result, *item)
	}
	slices.SortFunc(result, compareProcessItems)
	if unavailable > 0 || keepUnavailable {
		result = append(result, ProcessSummaryItem{Kind: ProcessUnavailable, ProcessKey: ProcessCategoryUnavailableKey, Label: strings.TrimSpace(unavailableLabel), Count: unavailable})
	}
	return result
}

func retainSelectedHosts(visible, all []HostSummaryItem, selected map[string]bool) []HostSummaryItem {
	result := slices.Clone(visible)
	shown := map[string]bool{}
	for _, item := range visible {
		shown[item.Host] = true
	}
	for host := range selected {
		if !shown[host] {
			result = append(result, HostSummaryItem{Host: host})
		}
	}
	_ = all
	slices.SortFunc(result, func(a, b HostSummaryItem) int { return localeCompare(a.Host, b.Host) })
	return result
}

func retainSelectedProcesses(visible, all []ProcessSummaryItem, selected map[string]bool) []ProcessSummaryItem {
	result := slices.Clone(visible)
	shown := map[string]bool{}
	for _, item := range visible {
		shown[item.ProcessKey] = true
	}
	for _, item := range all {
		if selected[item.ProcessKey] && !shown[item.ProcessKey] {
			item.Count = 0
			result = append(result, item)
		}
	}
	slices.SortFunc(result, compareProcessItems)
	return result
}

// BuildCategoryFacets summarizes hosts narrowed by the selected processes and
// processes narrowed by the selected hosts. With selections on both sides,
// selected items with no matches stay listed.
func BuildCategoryFacets(entries []*TrafficEntry, hosts, processes map[string]bool, unavailableLabel string) ([]HostSummaryItem, []ProcessSummaryItem) {
	narrow := func(hostSet, processSet map[string]bool) []*TrafficEntry {
		if len(hostSet) == 0 && len(processSet) == 0 {
			return entries
		}
		matched := make([]*TrafficEntry, 0, len(entries))
		for _, entry := range entries {
			if TrafficMatchesCategoryFilters(entry, hostSet, processSet) {
				matched = append(matched, entry)
			}
		}
		return matched
	}
	keepUnavailable := processes[ProcessCategoryUnavailableKey]
	hostItems := BuildHostSummary(narrow(nil, processes))
	processItems := BuildProcessSummary(narrow(hosts, nil), unavailableLabel, keepUnavailable)
	if len(hosts) > 0 && len(processes) > 0 {
		hostItems = retainSelectedHosts(hostItems, BuildHostSummary(entries), hosts)
		processItems = retainSelectedProcesses(processItems, BuildProcessSummary(entries, unavailableLabel, keepUnavailable), processes)
	}
	return hostItems, processItems
}

// StructureNodeType is what a structure tree node represents.
type StructureNodeType string

// Structure node types.
const (
	StructureHost    StructureNodeType = "host"
	StructureSegment StructureNodeType = "segment"
	StructureLeaf    StructureNodeType = "leaf"
)

// StructureNode is one node of a host's URL tree.
type StructureNode struct {
	Key, Label, Host, ContentType, TrafficKind string
	Type                                       StructureNodeType
	Depth                                      int
	EntryIDs                                   []uint64
	Children                                   []*StructureNode

	childByIdentity map[string]*StructureNode
}

func pathSegments(entry *TrafficEntry) []string {
	if IsRawTCP(entry) {
		kind := "TCP"
		if entry.RawTCP != nil && entry.RawTCP.TLS {
			kind = "TCP-TLS"
		}
		target := TrafficTargetPort(entry)
		if target == "" {
			target = TrafficTarget(entry)
		}
		if target == "" {
			target = UnknownValue
		}
		return []string{kind, target}
	}
	path := entry.Path
	if parsed, err := url.Parse(entry.URL); err == nil && parsed.Scheme != "" && parsed.EscapedPath() != "" {
		path = parsed.EscapedPath()
	}
	path = strings.TrimSpace(path)
	if path == "" || path == "/" {
		return []string{"/"}
	}
	var segments []string
	for segment := range strings.SplitSeq(path, "/") {
		if segment = strings.TrimSpace(segment); segment != "" {
			segments = append(segments, segment)
		}
	}
	if len(segments) == 0 {
		return []string{"/"}
	}
	return segments
}

func entryContentType(entry *TrafficEntry) string {
	if entry.Response == nil {
		return ""
	}
	value, _ := FirstHeaderValue(entry.Response.HeaderFields, "Content-Type")
	return value
}

func sortStructure(ctx context.Context, nodes []*StructureNode) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	slices.SortFunc(nodes, func(a, b *StructureNode) int { return localeCompare(a.Label, b.Label) })
	for _, node := range nodes {
		node.childByIdentity = nil
		if len(node.Children) > 0 {
			if err := sortStructure(ctx, node.Children); err != nil {
				return err
			}
		}
	}
	return ctx.Err()
}

// BuildStructureTree groups entries by host and URL path.
func BuildStructureTree(entries []*TrafficEntry) []*StructureNode {
	roots, _ := BuildStructureBranches(context.Background(), entries, nil)
	return roots
}

// BuildStructureBranches builds paths for the requested host keys. A nil set
// requests all paths. Deferred roots remain expandable (non-nil children)
// without keeping the source rows or constructing their URL trees.
func BuildStructureBranches(ctx context.Context, entries []*TrafficEntry, paths map[string]bool) ([]*StructureNode, error) {
	hosts := map[string]*StructureNode{}
	for i, entry := range entries {
		if i%512 == 0 && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		host := TrafficCategoryHost(entry)
		if host == "" {
			continue
		}
		kind := "http"
		if IsRawTCP(entry) {
			kind = "raw-tcp"
		}
		current, ok := hosts[host]
		if !ok {
			current = &StructureNode{Key: "host:" + host, Label: host, Type: StructureHost, Host: host, Children: []*StructureNode{}}
			hosts[host] = current
		}
		if paths != nil && !paths[current.Key] {
			continue
		}
		current.EntryIDs = append(current.EntryIDs, entry.ID)
		segments := pathSegments(entry)
		for index, segment := range segments {
			leaf := index == len(segments)-1
			identity := kind + ":" + segment
			var next *StructureNode
			if !leaf {
				next = current.childByIdentity[identity]
			}
			if next == nil {
				next = &StructureNode{
					Key: fmt.Sprintf("%s/%s:%d:%d", current.Key, identity, entry.ID, index), Label: segment, Host: host,
					Depth: current.Depth + 1, TrafficKind: kind, Type: StructureSegment,
				}
				if leaf {
					next.Type, next.ContentType = StructureLeaf, entryContentType(entry)
				}
				current.Children = append(current.Children, next)
				if !leaf {
					if current.childByIdentity == nil {
						current.childByIdentity = make(map[string]*StructureNode)
					}
					current.childByIdentity[identity] = next
				}
			}
			next.EntryIDs = append(next.EntryIDs, entry.ID)
			current = next
		}
	}
	roots := make([]*StructureNode, 0, len(hosts))
	for _, node := range hosts {
		roots = append(roots, node)
	}
	if err := sortStructure(ctx, roots); err != nil {
		return nil, err
	}
	return roots, nil
}

// FilterHostSummary keeps hosts containing query.
func FilterHostSummary(items []HostSummaryItem, query string) []HostSummaryItem {
	normalized := strings.ToLower(strings.TrimSpace(query))
	if normalized == "" {
		return items
	}
	return slices.DeleteFunc(slices.Clone(items), func(item HostSummaryItem) bool {
		return !strings.Contains(strings.ToLower(item.Host), normalized)
	})
}

// FilterProcessSummary keeps processes whose visible names contain query.
func FilterProcessSummary(items []ProcessSummaryItem, query string) []ProcessSummaryItem {
	normalized := strings.ToLower(strings.TrimSpace(query))
	if normalized == "" {
		return items
	}
	return slices.DeleteFunc(slices.Clone(items), func(item ProcessSummaryItem) bool {
		for _, value := range []string{item.Label, item.DisplayName, item.ProcessName} {
			if strings.Contains(strings.ToLower(value), normalized) {
				return false
			}
		}
		return true
	})
}

// FilterStructureByHost keeps the roots whose host contains query.
func FilterStructureByHost(roots []*StructureNode, query string) []*StructureNode {
	normalized := strings.ToLower(strings.TrimSpace(query))
	if normalized == "" {
		return roots
	}
	return slices.DeleteFunc(slices.Clone(roots), func(node *StructureNode) bool {
		return !strings.Contains(strings.ToLower(node.Host), normalized)
	})
}
