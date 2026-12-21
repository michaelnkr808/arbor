package app

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/crew"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func writeComposed(t *testing.T, e *deskEnv, path, role string) {
	t.Helper()
	ws := e.m.ws
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("You are a reviewer.\n\nThis project has a shared brief."), 0o600); err != nil {
		t.Fatal(err)
	}
	if role == "" {
		return
	}
	copyPath := ws.RolePromptCopy("reviewer.md")
	if err := os.MkdirAll(filepath.Dir(copyPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ws.RolePath("reviewer.md"), []byte("---\nname: "+role+"\nkind: agent\nbackend: claudecode\nprompt_file: "+copyPath+"\n---\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(copyPath, []byte("You are a reviewer."), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path+".source", []byte(copyPath), 0o600); err != nil {
		t.Fatal(err)
	}
}

func handPromptEnv(t *testing.T, session string, promptFor func(e *deskEnv) string) *deskEnv {
	t.Helper()
	e := newDeskEnv(t)
	web := e.a
	m := e.m
	e.inTmux(t, "arbor")
	t.Setenv("HOME", e.userHome)
	t.Cleanup(agentsview.SetBackgroundCommands(func(int) ([]string, error) { return nil, nil }))
	m.leadSendFn = (&fakeSend{}).send

	const pid, start, sid = 7400, "Sat Nov 28 10:00:00 2026", "sess-hand"
	cards := t.TempDir()
	card := `{"pid":7400,"sessionId":"` + sid + `","cwd":"` + web.Path + `","procStart":"` + start +
		`","kind":"interactive","tmux":"` + session + `:@1.%74","status":"idle"}`
	if err := os.WriteFile(filepath.Join(cards, "7400.json"), []byte(card), 0o600); err != nil {
		t.Fatal(err)
	}
	m.agents.SetOutsideOps(cards, func(p int) (string, error) {
		if p == pid {
			return start, nil
		}
		return "", os.ErrNotExist
	}, func(int, syscall.Signal) error { return nil })
	prompt := promptFor(e)
	m.agents.SetLaunchReader(func(p int) ([]string, error) {
		if p != pid {
			return nil, os.ErrNotExist
		}
		return []string{"/usr/local/bin/claude", "--chrome", "--name", session, "--append-system-prompt-file", prompt}, nil
	})
	real, err := filepath.EvalSymlinks(web.Path)
	if err != nil {
		t.Fatal(err)
	}
	transcript := filepath.Join(e.userHome, ".claude", "projects", crew.Slug(real), sid+".jsonl")
	if err := os.MkdirAll(filepath.Dir(transcript), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(transcript, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	e.procs[pid] = 1
	e.setPanes("7400\t" + session + "\t%74\t" + web.Path + "\t")
	e.listing(fakeSession{ID: "ag000074", Name: session, Cwd: web.Path, State: "idle", Status: "idle", PID: pid, SessionID: sid})
	e.poll(t)
	return e
}

func askClose(t *testing.T, e *deskEnv, name string) {
	t.Helper()
	selectAgent(t, e.m, name)
	colon(e.m, "close")
}

func TestCloseAcceptsAHandRelaunchWithThePromptArborWroteForIt(t *testing.T) {
	e := handPromptEnv(t, "hand", func(e *deskEnv) string {
		p := e.m.ws.BriefPromptPath(e.a.ID, "hand")
		writeComposed(t, e, p, "")
		return p
	})
	askClose(t, e, "hand")
	if e.m.closing.phase != closeConfirm || e.m.closing.outside == nil {
		t.Fatalf("no question: %v %q", e.m.closing.phase, e.m.notice)
	}
	if e.m.closing.outside.launch.PromptFile != "" || e.m.closing.outside.role != "" {
		t.Errorf("carried launch %+v role %q", e.m.closing.outside.launch, e.m.closing.outside.role)
	}
}

func TestCloseCarriesTheIdentityOfAHandRelaunchedAgent(t *testing.T) {
	e := handPromptEnv(t, "hand", func(e *deskEnv) string {
		p := e.m.ws.BriefPromptPath(e.a.ID, "hand")
		writeComposed(t, e, p, "Reviewer")
		return p
	})
	askClose(t, e, "hand")
	if e.m.closing.phase != closeConfirm || e.m.closing.outside == nil || e.m.closing.outside.role != "Reviewer" {
		t.Fatalf("question %v %q outside %+v", e.m.closing.phase, e.m.notice, e.m.closing.outside)
	}
	n := e.m.keyStore().tree.Get(e.m.closing.node)
	n.Paused, n.Outside = true, false
	e.m.closing.phase, e.m.closing.token, e.m.closing.claimUntil = closeStopping, "tok-hand", time.Now().Add(time.Minute)
	if err := e.m.ws.ClaimClose(e.m.closing.claimKey, workspace.CloseClaim{Token: "tok-hand", Until: e.m.closing.claimUntil}, time.Now()); err != nil {
		t.Fatal(err)
	}
	e.m.closeStopped(&e.m.closing)
	if n.AgentRole != "Reviewer" {
		t.Errorf("the record's identity after the close = %q, want Reviewer", n.AgentRole)
	}
}

func TestCloseRefusesAClashNamedAgentWhosePlainNameBelongsToAnother(t *testing.T) {
	e := handPromptEnv(t, "hand-2", func(e *deskEnv) string {
		p := e.m.ws.BriefPromptPath(e.a.ID, "hand-2")
		writeComposed(t, e, p, "Reviewer")
		notes := workspace.TeamNotes{"hand": workspace.TeamNote{Role: "Planner"}}
		if err := e.m.ws.SaveTeamNotes(e.a.ID, notes); err != nil {
			t.Fatal(err)
		}
		return p
	})
	askClose(t, e, "hand-2")
	if e.m.closing.phase != closeNone || e.m.notice == "" {
		t.Fatalf("accepted: %v %q", e.m.closing.phase, e.m.notice)
	}
}

func TestCloseStillRefusesAHandRelaunchWithAnotherPromptFile(t *testing.T) {
	e := handPromptEnv(t, "hand", func(e *deskEnv) string {
		p := filepath.Join(e.userHome, "mine.md")
		writeComposed(t, e, p, "")
		return p
	})
	askClose(t, e, "hand")
	if e.m.closing.phase != closeNone || e.m.notice == "" {
		t.Fatalf("a foreign prompt file was accepted: %v %q", e.m.closing.phase, e.m.notice)
	}
}

func TestCloseRefusesAHandRelaunchWithAnotherAgentsPrompt(t *testing.T) {
	e := handPromptEnv(t, "hand", func(e *deskEnv) string {
		p := e.m.ws.BriefPromptPath(e.a.ID, "someone-else")
		writeComposed(t, e, p, "")
		return p
	})
	askClose(t, e, "hand")
	if e.m.closing.phase != closeNone {
		t.Fatalf("another agent's prompt file was accepted: %v %q", e.m.closing.phase, e.m.notice)
	}
}

func TestCloseRefusesALookAlikePromptThatIsALink(t *testing.T) {
	e := handPromptEnv(t, "hand", func(e *deskEnv) string {
		target := filepath.Join(e.userHome, "elsewhere.md")
		writeComposed(t, e, target, "")
		p := e.m.ws.BriefPromptPath(e.a.ID, "hand")
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, p); err != nil {
			t.Fatal(err)
		}
		return p
	})
	askClose(t, e, "hand")
	if e.m.closing.phase != closeNone {
		t.Fatalf("a linked prompt file was accepted: %v %q", e.m.closing.phase, e.m.notice)
	}
}
