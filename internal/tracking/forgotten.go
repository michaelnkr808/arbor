package tracking

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"time"

	"github.com/michaelnkr808/arbor/internal/flagwords"
	"github.com/michaelnkr808/arbor/internal/tree"
)

const DeletedWhy = "deleted with d"

type DeletedRecord struct {
	Node *tree.Node
	Raw  json.RawMessage
}

type deletedLine struct {
	RemovedAt string          `json:"removed_at"`
	Project   string          `json:"project"`
	Why       string          `json:"why"`
	Record    json.RawMessage `json:"record"`
}

func DeletedRecords(st *tree.TreeState, saved []byte, claimed func(conv string) bool) []DeletedRecord {
	var file struct {
		Nodes map[string]json.RawMessage `json:"nodes"`
	}
	if json.Unmarshal(saved, &file) != nil {
		return nil
	}
	pointed := map[string]bool{}
	for _, n := range st.Nodes {
		if n.ParentAgentID != "" {
			pointed[n.ParentAgentID] = true
		}
	}
	for _, raw := range file.Nodes {
		var o struct {
			ParentAgentID string `json:"parent_agent"`
		}
		if json.Unmarshal(raw, &o) == nil && o.ParentAgentID != "" {
			pointed[o.ParentAgentID] = true
		}
	}
	ids := make([]string, 0, len(st.Nodes))
	for id := range st.Nodes {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	var out []DeletedRecord
	for _, id := range ids {
		n := st.Nodes[id]
		raw, ok := file.Nodes[id]
		if !ok || n.ID != id || pointed[id] || !deletedShaped(n) || anyConvClaimed(n, claimed) {
			continue
		}
		if !savedAsDeleted(raw, id) {
			continue
		}
		out = append(out, DeletedRecord{Node: n, Raw: raw})
	}
	return out
}

func deletedShaped(n *tree.Node) bool {
	return BindsByProcess(n) &&
		n.Status == tree.StatusKilled &&
		n.EndedByYou &&
		n.Kept &&
		!n.Paused &&
		!n.StoppedByRestart &&
		!n.Outside &&
		len(n.ChildrenIDs) == 0 &&
		n.ResumeID == "" &&
		n.Process == (tree.Process{}) &&
		n.WorktreePath == "" &&
		n.WorktreeBranch == "" &&
		n.ClaudeWorktree == "" &&
		n.BaseBranch == "" &&
		n.ForkPoint == "" &&
		n.BranchKind == "" &&
		n.Summary == "" &&
		n.MergeAsked == "" &&
		n.MergeAskSummary == "" &&
		n.MergedNote == ""
}

func anyConvClaimed(n *tree.Node, claimed func(conv string) bool) bool {
	for _, conv := range append([]string{n.ResumeID, n.GivenID}, n.PrevResumeIDs...) {
		if conv != "" && claimed(conv) {
			return true
		}
	}
	return false
}

func savedAsDeleted(raw json.RawMessage, id string) bool {
	var keys map[string]json.RawMessage
	if json.Unmarshal(raw, &keys) != nil {
		return false
	}
	known := savedKeys()
	for k := range keys {
		if !known[k] {
			return false
		}
	}
	var n tree.Node
	return json.Unmarshal(raw, &n) == nil && n.ID == id && deletedShaped(&n)
}

func savedKeys() map[string]bool {
	out := map[string]bool{}
	for _, t := range []reflect.Type{reflect.TypeOf(tree.Node{}), reflect.TypeOf(tree.Process{})} {
		for i := 0; i < t.NumField(); i++ {
			name, _, _ := strings.Cut(t.Field(i).Tag.Get("json"), ",")
			if name != "" && name != "-" {
				out[name] = true
			}
		}
	}
	return out
}

func DropDeleted(t *tree.Manager, saved []byte, project, home string, claimed func(conv string) bool, log func(text string) error) (int, error) {
	found := DeletedRecords(t.State(), saved, claimed)
	if len(found) == 0 {
		return 0, nil
	}
	if err := keepDeleted(filepath.Join(home, RemovedRecordsFile), project, found, time.Now()); err != nil {
		return 0, err
	}
	names := make([]string, len(found))
	for i, d := range found {
		names[i] = fmt.Sprintf("%q (record %s)", d.Node.Title, d.Node.ID)
	}
	text := fmt.Sprintf("Removed the saved record of 1 agent deleted with d: %s; a copy is in %s", names[0], RemovedRecordsFile)
	if len(found) > 1 {
		text = fmt.Sprintf("Removed the saved records of %d agents deleted with d: %s; a copy of each is in %s", len(found), strings.Join(names, ", "), RemovedRecordsFile)
	}
	if err := log(text); err != nil {
		return 0, err
	}
	removed := 0
	for _, d := range found {
		if err := t.RemoveNode(d.Node.ID); err != nil {
			return removed, err
		}
		removed++
	}
	return removed, nil
}

func keepDeleted(path, project string, found []DeletedRecord, now time.Time) error {
	old, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	kept := keptAlready(old)
	var buf []byte
	for _, d := range found {
		var record bytes.Buffer
		if err := json.Compact(&record, flagwords.KeepIn(d.Raw, "agent_flags", "launch_lost")); err != nil {
			return err
		}
		if kept[project+"\x00"+record.String()] {
			continue
		}
		line, err := json.Marshal(deletedLine{RemovedAt: now.UTC().Format(time.RFC3339), Project: project, Why: DeletedWhy, Record: record.Bytes()})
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
