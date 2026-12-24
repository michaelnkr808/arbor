package tracking

import (
	"encoding/json"
	"errors"
	"slices"

	"github.com/michaelnkr808/arbor/internal/tree"
)

func StopRecord(n *tree.Node) ([]byte, error) {
	if n.ResumeID == "" {
		return nil, errors.New("its conversation is not known")
	}
	saved := *n
	saved.ChildrenIDs, saved.Status, saved.ClaudeState = nil, tree.StatusIdle, "paused"
	saved.Paused, saved.StoppedByRestart = true, false
	return json.Marshal(saved)
}

func PutBackStopped(t *tree.Manager, record []byte) *tree.Node {
	var n tree.Node
	if len(record) == 0 || json.Unmarshal(record, &n) != nil || n.Type != tree.NodeAgent || n.ResumeID == "" {
		return nil
	}
	for _, r := range t.State().Nodes {
		if r.Type != tree.NodeAgent || !Current(r) {
			continue
		}
		if ProcessOf(r).Same(ProcessOf(&n)) || r.Kept && (r.ResumeID == n.ResumeID || slices.Contains(r.PrevResumeIDs, n.ResumeID)) {
			return nil
		}
	}
	back, err := t.AddRecordCopy(&n)
	if err != nil {
		return nil
	}
	if parent := t.Get(n.ParentAgentID); parent != nil && parent.Kept {
		back.ParentAgentID = parent.ID
	}
	return back
}

func RecordContinues(record []byte, r *tree.Node) bool {
	var n tree.Node
	if len(record) == 0 || json.Unmarshal(record, &n) != nil || n.ResumeID == "" {
		return false
	}
	return r.ResumeID == n.ResumeID || slices.Contains(r.PrevResumeIDs, n.ResumeID)
}

func HeldStopped(t *tree.Manager, record []byte) *tree.Node {
	for _, r := range t.State().Nodes {
		if r.Type == tree.NodeAgent && Current(r) && r.Kept && r.Paused && RecordContinues(record, r) {
			return r
		}
	}
	return nil
}

func PauseAdopted(n *tree.Node, session, flags, ownerName string) {
	if n.AskedName == "" && session != "" {
		n.AskedName = session
	}
	Unadopt(n)
	ClearProcess(n)
	Holding(n, session)
	n.Kept, n.Paused = true, true
	n.ClaudeID, n.LiveKey, n.AgentFlags, n.AgentName = "", "", flags, ownerName
}
