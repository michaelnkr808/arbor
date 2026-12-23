package agentsview

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/crew"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

const helperLine = `{"type":"assistant","timestamp":"2026-12-12T09:00:00.000Z","message":{"role":"assistant","content":[{"type":"text","text":"working on it"}]}}`

const blockedLine = `{"type":"assistant","timestamp":"2026-12-12T09:00:00.000Z","message":{"role":"assistant","content":[{"type":"text","text":"BLOCKED\nQuestion: which colour?"}]}}`

type helperRig struct {
	s          *State
	alpha      workspace.Project
	reader     *crew.Reader
	transcript string
	session    claudecode.Session
}

var sessionStart = time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)

func newHelperRig(t *testing.T, line string, written time.Time) *helperRig {
	t.Helper()
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	s, _, alpha, _ := newState(t)
	home, cwd := t.TempDir(), t.TempDir()
	real, err := filepath.EvalSymlinks(cwd)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(home, ".claude", "projects", crew.Slug(real), "conv-1", "subagents")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	r := &helperRig{s: s, alpha: alpha, reader: crew.NewReader(home), transcript: filepath.Join(dir, "agent-w1.jsonl")}
	meta := filepath.Join(dir, "agent-w1.meta.json")
	for path, text := range map[string]string{meta: `{"agentType":"general-purpose","description":"write docs","spawnDepth":1}`, r.transcript: line + "\n"} {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, written, written); err != nil {
			t.Fatal(err)
		}
	}
	r.session = session("L1", claudecode.StateIdle)
	r.session.SessionID, r.session.Cwd, r.session.PID = "conv-1", real, 4321
	return r
}

func (r *helperRig) poll(start time.Time) {
	starts := map[string]string{}
	if !start.IsZero() {
		starts["L1"] = start.Format(tracking.PSTimeLayout)
	}
	msg := ClaudePollMsg{Sessions: []claudecode.Session{r.session}, Starts: starts}
	readCrews(r.s.agents.Ctx, &msg, r.reader, nil, false)
	place(r.s, map[string]workspace.Project{"L1": r.alpha}, r.session)
	r.s.agents.Crews = msg.Crews
}

func (r *helperRig) live() int { return r.s.liveWorkers("L1") }

func TestAHelperOlderThanItsSessionsProcessIsOver(t *testing.T) {
	for _, line := range []string{helperLine, blockedLine} {
		r := newHelperRig(t, line, sessionStart.Add(-10*24*time.Hour))
		r.poll(sessionStart)
		if got := r.live(); got != 0 {
			t.Errorf("live workers = %d, want 0", got)
		}
		if why := r.s.deleteRefusal(findRow(t, r.s, "claude:L1")); why != "" {
			t.Errorf("d refused: %q", why)
		}
		if _, blocked := r.s.openBlocked("L1"); blocked {
			t.Error("a dead helper still makes its lead need you")
		}
		if got := findRow(t, r.s, "workers:claude:L1").Name; got != MarkFolded+" 1 worker · all ended" {
			t.Errorf("workers line = %q", got)
		}
		openCrew(r.s, "claude:L1")
		if got := findRow(t, r.s, "workers:claude:L1"); strings.Contains(got.Name, "finished") {
			t.Errorf("workers line says finished: %q", got.Name)
		}
		r.s.agents.openAll = true
		row := findRow(t, r.s, "worker:L1:w1")
		if row.State != "ended without finishing" || row.Warn {
			t.Errorf("helper row state = %q, warn %v", row.State, row.Warn)
		}
		if got := listState(row); got != ListStopped {
			t.Errorf("list state = %q, want %q", got, ListStopped)
		}
		if !remoteWorkerFinished(row) {
			t.Error("another computer would count it as live")
		}
		if !r.s.agents.Crews["L1"].Workers[0].Finished {
			t.Error("a dead helper keeps the desk polling fast")
		}
	}
}

func TestAHelperWithNoSessionProcessIsOver(t *testing.T) {
	r := newHelperRig(t, helperLine, time.Now())
	r.session.PID = 0
	r.poll(time.Time{})
	if got := r.live(); got != 0 {
		t.Errorf("live workers = %d, want 0", got)
	}
}

func TestAHelperThatCannotBeProvedDeadStillRuns(t *testing.T) {
	for name, c := range map[string]struct{ written, start time.Time }{
		"quiet for hours in the same process": {sessionStart.Add(time.Minute), sessionStart},
		"the process start is unknown":        {sessionStart.Add(-24 * time.Hour), time.Time{}},
		"within a second of the start":        {sessionStart.Add(-time.Second), sessionStart},
	} {
		r := newHelperRig(t, helperLine, c.written)
		r.poll(c.start)
		if got := r.live(); got != 1 {
			t.Errorf("%s: live workers = %d, want 1", name, got)
		}
	}
}

func TestAHelperThatWritesAgainCountsAgain(t *testing.T) {
	r := newHelperRig(t, helperLine, sessionStart.Add(-time.Hour))
	r.poll(sessionStart)
	if got := r.live(); got != 0 {
		t.Fatalf("live workers = %d, want 0", got)
	}
	later := sessionStart.Add(time.Hour)
	if err := os.Chtimes(r.transcript, later, later); err != nil {
		t.Fatal(err)
	}
	r.poll(sessionStart)
	if got := r.live(); got != 1 {
		t.Errorf("live workers = %d after it wrote again, want 1", got)
	}
}
