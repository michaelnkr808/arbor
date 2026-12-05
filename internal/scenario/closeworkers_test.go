package scenario

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/crew"
)

// fakeWorker writes one crew worker's files under the lead's session folder in
// the desk's HOME, as Claude Code does: agent-ID.meta.json and the worker's
// transcript agent-ID.jsonl, which ends on a SubagentHandback report when
// there is one.
func fakeWorker(d *Desk, lead Agent, id string, finished bool, report string) {
	d.T.Helper()
	cwd := lead.Cwd
	if real, err := filepath.EvalSymlinks(cwd); err == nil {
		cwd = real
	}
	dir := filepath.Join(d.Home, ".claude", "projects", crew.Slug(cwd), lead.SessionID, "subagents")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		d.T.Fatal(err)
	}
	meta, _ := json.Marshal(map[string]any{"agentType": "general-purpose", "description": "job " + id, "spawnDepth": 1, "finished": finished})
	var log strings.Builder
	line := func(v any) {
		b, _ := json.Marshal(v)
		log.Write(b)
		log.WriteByte('\n')
	}
	line(map[string]any{"type": "user", "message": map[string]any{"content": "do the thing"}})
	if report != "" {
		line(map[string]any{"type": "assistant", "timestamp": stamp(-10 * time.Second), "message": map[string]any{"stop_reason": "tool_use", "content": []any{
			map[string]any{"type": "tool_use", "id": "toolu_" + id, "name": "SubagentHandback", "input": map[string]any{"message": report}},
		}}})
	}
	for name, data := range map[string]string{"agent-" + id + ".meta.json": string(meta), "agent-" + id + ".jsonl": log.String()} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0o644); err != nil {
			d.T.Fatal(err)
		}
	}
}

// Regression: :close on a lead said "Not closed: ... 2 workers still
// running" although no worker process ran. Its workers had ended on a BLOCKED
// report (meta.json says finished) and the lead had started new ones. A worker
// that is really running (meta not finished) still refuses the close.
func TestCloseAllowedWhenItsWorkersEndedBlocked(t *testing.T) {
	d, pane := open(t)
	name, lead := ready(d, pane)
	fakeWorker(d, lead, "run1", false, "")
	fakeWorker(d, lead, "blk1", true, "BLOCKED\nQuestion: which color?")
	leadAnswers(d, lead, "blk1")
	selectRow(d, pane, name)
	d.WaitText(pane, "2 workers") // Arbor has read the crew
	command(d, pane, "close")
	d.WaitText(pane, "1 worker still running")
	if s := d.Screen(pane); strings.Contains(s, "Close "+name+"?") {
		t.Fatalf(":close asked with a worker running:\n%s", s)
	}

	// The running worker ends too (meta finished); both ended BLOCKED or DONE.
	fakeWorker(d, lead, "run1", true, "DONE\nwrote the docs")
	d.WaitText(pane, "▸ 1 worker") // the crew line counts one: the BLOCKED worker is listed but not running
	commandUntil(d, pane, "close", "Close "+name+"?")
	confirm(d, pane, "Close "+name+"?")
	waitNewConversation(d, name, lead)
	d.WaitText(pane, "Closed "+name)
	noCopies(d, name)
}

// stamp is a transcript timestamp, an offset from now.
func stamp(off time.Duration) string { return time.Now().Add(off).UTC().Format(time.RFC3339Nano) }

// leadAnswers appends to the lead's own transcript what Claude Code writes
// when a worker's report reaches the lead and the lead ends its turn after it:
// the lead has handled the report (it answered, or started new workers), so
// the worker no longer makes the lead need the owner.
func leadAnswers(d *Desk, lead Agent, workerID string) {
	d.T.Helper()
	f, err := os.OpenFile(transcriptOf(d, lead), os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0o644)
	if err != nil {
		d.T.Fatal(err)
	}
	defer f.Close()
	for _, v := range []any{
		map[string]any{"type": "user", "timestamp": stamp(-5 * time.Second), "message": map[string]any{"content": "<agent-message from=\"" + workerID + "\">BLOCKED</agent-message>"}},
		map[string]any{"type": "assistant", "timestamp": stamp(-4 * time.Second), "message": map[string]any{"stop_reason": "end_turn", "content": []any{}}},
	} {
		b, _ := json.Marshal(v)
		if _, err := f.Write(append(b, '\n')); err != nil {
			d.T.Fatal(err)
		}
	}
}
