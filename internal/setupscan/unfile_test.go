package setupscan

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func takeOverWork(t *testing.T) (*world, *workspace.Workspace, string, string) {
	t.Helper()
	w := newWorld(t)
	repo := w.repo("code/api")
	w.procs = []Proc{
		{PID: 10, PPID: 1, TTY: "??", Start: startA, Command: "tmux"},
		{PID: 399, PPID: 10, TTY: "ttys009", Start: startA, Command: "-zsh"},
		{PID: 400, PPID: 399, TTY: "ttys009", Start: startA, Command: "claude"},
	}
	w.card(400, "conv-400", repo, startA, "work:@1.%5")
	w.server = "1764900000:10"
	w.panes[399] = tmuxdesk.PaneOwner{Session: "work", PaneID: "%5"}
	s, ok := sessionOf(Scan(w.sys()), 400)
	if !ok || !s.PaneAlone {
		t.Fatalf("session = %+v", s)
	}
	ws := workspace.Open(w.arbor)
	res, err := ApplyChoice(ws, w.sys(), Choice{Adopt: []Session{s}})
	if err != nil || len(res.Added) != 1 {
		t.Fatalf("take-over: %+v %v", res, err)
	}
	return w, ws, repo, res.Added[0].ID
}

func takeOverOther(t *testing.T, w *world, ws *workspace.Workspace, repo, tmux string) {
	t.Helper()
	w.procs = append(w.procs[:1:1],
		Proc{PID: 599, PPID: 10, TTY: "ttys011", Start: startA, Command: "-zsh"},
		Proc{PID: 600, PPID: 599, TTY: "ttys011", Start: startA, Command: "claude"})
	w.card(600, "conv-600", repo, startA, tmux+":@2.%9")
	w.panes[599] = tmuxdesk.PaneOwner{Session: tmux, PaneID: "%9"}
	s, ok := sessionOf(Scan(w.sys()), 600)
	if !ok || !s.PaneAlone {
		t.Fatalf("second session = %+v", s)
	}
	if _, err := ApplyChoice(ws, w.sys(), Choice{Adopt: []Session{s}}); err != nil {
		t.Fatal(err)
	}
}

func TestTheFilingOfAnEndedTakeOverIsTakenBack(t *testing.T) {
	w, ws, repo, project := takeOverWork(t)
	if f, _ := ws.AgentFilings(); f["work"].ProjectID != project {
		t.Fatalf("work was not filed: %+v", f)
	}
	takeOverOther(t, w, ws, repo, "other")
	f, _ := ws.AgentFilings()
	if _, ok := f["work"]; ok {
		t.Errorf("the ended take-over's tmux session is still filed: %+v", f)
	}
	if f["other"].ProjectID == "" {
		t.Errorf("the new take-over was not filed: %+v", f)
	}
}

func TestAFilingTheOwnerChangedSurvivesAnEndedTakeOver(t *testing.T) {
	w, ws, repo, _ := takeOverWork(t)
	if err := ws.SetAgentFiling("work", "another-project"); err != nil {
		t.Fatal(err)
	}
	takeOverOther(t, w, ws, repo, "other")
	if f, _ := ws.AgentFilings(); f["work"].ProjectID != "another-project" {
		t.Errorf("a filing made with m was dropped: %+v", f)
	}
}

func TestAFilingBusyWhenASessionEndedIsTakenBackAtTheNextSetup(t *testing.T) {
	w, ws, repo, _ := takeOverWork(t)
	lockFile, err := os.OpenFile(filepath.Join(ws.Home(), "agent_projects.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer lockFile.Close()
	if err := syscall.Flock(int(lockFile.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	takeOverOther(t, w, ws, repo, "other")
	if f, _ := ws.AgentFilings(); f["work"].ProjectID == "" {
		t.Fatalf("the filing went while another window held the lock: %+v", f)
	}
	rec, _, _ := LoadRecord(w.arbor)
	kept := false
	for _, tk := range rec.Taken {
		kept = kept || tk.Filed == "work"
	}
	if !kept {
		t.Fatalf("the ended take-over was forgotten before its filing was taken back: %+v", rec.Taken)
	}
	if err := syscall.Flock(int(lockFile.Fd()), syscall.LOCK_UN); err != nil {
		t.Fatal(err)
	}
	s, _ := sessionOf(Scan(w.sys()), 600)
	if _, err := ApplyChoice(ws, w.sys(), Choice{Adopt: []Session{s}}); err != nil {
		t.Fatal(err)
	}
	if f, _ := ws.AgentFilings(); f["work"].ProjectID != "" {
		t.Errorf("the filing was not taken back at the next setup: %+v", f)
	}
	rec, _, _ = LoadRecord(w.arbor)
	for _, tk := range rec.Taken {
		if tk.Filed == "work" {
			t.Errorf("the ended take-over is still noted: %+v", rec.Taken)
		}
	}
}
