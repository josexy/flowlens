package logic

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"strings"
)

const MaxDistributionNodes = 8

// Other is separate from the key. A real host can be named "Other".
type DistributionNode struct {
	Key, Label, IconKey string
	Other               bool
	Count               int
}

type TrafficDistribution struct {
	Processes, Hosts []DistributionNode
	Links            [MaxDistributionNodes][MaxDistributionNodes]int
}

func compareNode(a, b DistributionNode) int {
	if n := cmp.Compare(b.Count, a.Count); n != 0 {
		return n
	}
	return cmp.Compare(a.Key, b.Key)
}

// Keep at most limit candidates while scanning the frequency maps. Reserve
// slots for the remainder and, when possible, the unidentified group.
func topNodes[K comparable](ctx context.Context, counts map[K]int, limit, total int, unidentified K, keyOf func(K) string) ([]DistributionNode, error) {
	n := min(limit, len(counts))
	overflow := len(counts) > limit
	if overflow {
		n--
	}
	list := make([]DistributionNode, 0, limit)
	reserve := overflow && n > 1 && counts[unidentified] > 0
	if reserve {
		n--
	}
	seen := 0
	for id, count := range counts {
		if seen%512 == 0 && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		seen++
		if reserve && id == unidentified {
			continue
		}
		if len(list) == n && count < list[n-1].Count {
			continue
		}
		key := keyOf(id)
		node := DistributionNode{Key: key, Label: key, Count: count}
		if len(list) == n && compareNode(node, list[n-1]) >= 0 {
			continue
		}
		i, _ := slices.BinarySearchFunc(list, node, compareNode)
		if len(list) == n {
			list = list[:n-1]
		}
		list = slices.Insert(list, i, node)
	}
	if reserve {
		node := DistributionNode{Key: keyOf(unidentified), Count: counts[unidentified]}
		i, _ := slices.BinarySearchFunc(list, node, compareNode)
		list = slices.Insert(list, i, node)
	}
	if overflow {
		for _, node := range list {
			total -= node.Count
		}
		list = append(list, DistributionNode{Other: true, Count: total})
	}
	return list, nil
}

func nodeIndex(nodes []DistributionNode, prefix, key string) int {
	for i, n := range nodes {
		if value, ok := strings.CutPrefix(n.Key, prefix); n.Other || ok && value == key {
			return i
		}
	}
	panic("unrepresented traffic category")
}

// BuildTrafficDistribution counts marginals first, so even a history of
// unique process/host pairs needs just one bounded matrix of links.
func BuildTrafficDistribution(ctx context.Context, rows []*TrafficEntry, limit int) (*TrafficDistribution, error) {
	limit = max(2, min(limit, MaxDistributionNodes))
	processes, hosts := make(map[processIdentity]int), make(map[string]int)
	for i, row := range rows {
		if i%512 == 0 && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		// Only reserve a large map when most of the first batch was
		// distinct. A busy stream to a few hosts needs no such storage.
		if i == len(rows)/16 && i >= 256 && len(hosts) > i*3/4 {
			grown := make(map[string]int, len(rows))
			maps.Copy(grown, hosts)
			hosts = grown
		}
		processes[trafficProcessIdentity(row)]++
		hosts[TrafficCategoryHost(row)]++
	}
	left, err := topNodes(ctx, processes, limit, len(rows), processIdentity{}, processIdentity.key)
	if err != nil {
		return nil, err
	}
	right, err := topNodes(ctx, hosts, limit, len(rows), "", func(host string) string { return host })
	if err != nil {
		return nil, err
	}
	d := &TrafficDistribution{Processes: left, Hosts: right}
	for i, row := range rows {
		if i%512 == 0 && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		id := trafficProcessIdentity(row)
		if id.prefix == "" {
			id.value = ProcessCategoryUnavailableKey
		}
		a, b := nodeIndex(left, id.prefix, id.value), nodeIndex(right, "", TrafficCategoryHost(row))
		if n := &left[a]; !n.Other {
			p := processCategory(row, n.Key)
			if n.Label == n.Key || p.DisplayName != "" {
				n.Label = p.Label
			}
			if n.IconKey == "" {
				n.IconKey = p.IconKey
			}
		}
		d.Links[a][b]++
	}
	return d, ctx.Err()
}
