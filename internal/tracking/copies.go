package tracking

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/michaelnkr808/arbor/internal/tree"
)

const RemovedRecordsFile = "removed-records.jsonl"

type StartCopy struct {
	Node *tree.Node
	Kept *tree.Node
}

type removedRecord struct {
	RemovedAt string     `json:"removed_at"`
	Project   string     `json:"project"`
	Kept      string     `json:"kept"`
	Record    *tree.Node `json:"record"`
}

func StartCopies(st *tree.TreeState, claimed func(conv string) bool) []StartCopy {
	pointed := map[string]bool{}
	for _, n := range st.Nodes {
		if n.ParentAgentID != "" {
			pointed[n.ParentAgentID] = true
		}
	}
	groups := map[string][]*tree.Node{}
	var order []string
	for _, parent := range st.Nodes {
		for _, id := range parent.ChildrenIDs {
			n := st.Nodes[id]
			if n == nil || n.ParentID != parent.ID || !copyShaped(n) {
				continue
			}
			key, ok := copyKey(n)
			if !ok {
				continue
			}
			if groups[key] == nil {
				order = append(order, key)
			}
			groups[key] = append(groups[key], n)
		}
	}
	sort.Strings(order)
	var out []StartCopy
	for _, key := range order {
		g := groups[key]
		if len(g) < 2 || claimed(g[0].ResumeID) || anyPointed(g, pointed) {
			continue
		}
		kept := g[0]
		for _, n := range g[1:] {
			if n.Process.ProcAt > kept.Process.ProcAt {
				kept = n
			}
		}
		for _, n := range g {
			if n != kept {
				out = append(out, StartCopy{Node: n, Kept: kept})
			}
		}
	}
	return out
}

func copyShaped(n *tree.Node) bool {
	p := n.Process
	return BindsByProcess(n) &&
		Current(n) &&
		n.StoppedByRestart &&
		!n.Paused &&
		!n.Outside &&
		len(n.ChildrenIDs) == 0 &&
		n.ResumeID != "" &&
		n.ClaudeID != "" &&
		p.TmuxSession != "" &&
		p.TmuxPane != "" &&
		p.ProcServer != "" &&
		p.TmuxPID > 1 &&
		p.AgentPID == p.TmuxPID &&
		p.ProcAt > 0 &&
		p.ReplacedPID == 0
}

func copyKey(n *tree.Node) (string, bool) {
	data, err := json.Marshal(n)
	if err != nil {
		return "", false
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(data, &fields) != nil {
		return "", false
	}
	delete(fields, "id")
	delete(fields, "proc_at")
	key, err := json.Marshal(fields)
	return string(key), err == nil
}

func anyPointed(g []*tree.Node, pointed map[string]bool) bool {
	for _, n := range g {
		if pointed[n.ID] {
			return true
		}
	}
	return false
}

func DropStartCopies(t *tree.Manager, project, home string, claimed func(conv string) bool, log func(text string) error) (int, error) {
	copies := StartCopies(t.State(), claimed)
	if len(copies) == 0 {
		return 0, nil
	}
	path := filepath.Join(home, RemovedRecordsFile)
	if err := keepRemoved(path, project, copies, time.Now()); err != nil {
		return 0, err
	}
	for _, c := range copies {
		text := fmt.Sprintf("Removed record %s, a duplicate of agent %q (conversation %s) left by the old wrapped-start bug; record %s stays; the removed one is saved in %s",
			c.Node.ID, c.Node.Process.TmuxSession, c.Node.ResumeID, c.Kept.ID, RemovedRecordsFile)
		if err := log(text); err != nil {
			return 0, err
		}
	}
	removed := 0
	for _, c := range copies {
		if err := t.RemoveNode(c.Node.ID); err != nil {
			return removed, err
		}
		removed++
	}
	return removed, nil
}

func keepRemoved(path, project string, copies []StartCopy, now time.Time) error {
	old, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	kept := keptAlready(old)
	var buf []byte
	for _, c := range copies {
		record, err := json.Marshal(c.Node)
		if err != nil {
			return err
		}
		if kept[project+"\x00"+string(record)] {
			continue
		}
		line, err := json.Marshal(removedRecord{RemovedAt: now.UTC().Format(time.RFC3339), Project: project, Kept: c.Kept.ID, Record: c.Node})
		if err != nil {
			return err
		}
		buf = append(append(buf, line...), '\n')
	}
	if len(buf) == 0 {
		return nil
	}
	return appendLines(path, old, buf)
}

func appendLines(path string, old, buf []byte) error {
	if len(old) > 0 && old[len(old)-1] != '\n' {
		buf = append([]byte{'\n'}, buf...)
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	_, werr := f.Write(buf)
	serr := f.Sync()
	return errors.Join(werr, serr, f.Close())
}

func keptAlready(data []byte) map[string]bool {
	kept := map[string]bool{}
	for _, line := range bytes.Split(data, []byte("\n")) {
		var r struct {
			Project string          `json:"project"`
			Record  json.RawMessage `json:"record"`
		}
		if json.Unmarshal(line, &r) != nil {
			continue
		}
		var compact bytes.Buffer
		if json.Compact(&compact, r.Record) == nil {
			kept[r.Project+"\x00"+compact.String()] = true
		}
	}
	return kept
}
