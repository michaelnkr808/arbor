package tracking

import "github.com/michaelnkr808/arbor/internal/tree"

func RowRecord(nodes []*tree.Node, key string) *tree.Node {
	if key == "" {
		return nil
	}
	var all, runs []*tree.Node
	for _, n := range nodes {
		if n.Type != tree.NodeAgent || n.Status == tree.StatusKilled || n.Status == tree.StatusFolded || RecordKey(n) != key {
			continue
		}
		all = append(all, n)
		if LiveClaim(n) && n.Process.TmuxPID > 1 {
			runs = append(runs, n)
		}
	}
	switch {
	case len(all) == 1:
		return all[0]
	case len(runs) == 1:
		return runs[0]
	}
	return nil
}
