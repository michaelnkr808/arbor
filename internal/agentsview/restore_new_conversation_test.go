package agentsview

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func promptFileWith(t *testing.T, text string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "id.md")
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestACodexRestoreWithNoConversationYetStartsANewOneWithItsIdentity(t *testing.T) {
	r, calls := resumeRig(t)
	var typed []string
	r.s.SetCodexPromptTyper(func(_ context.Context, _, text string) error {
		typed = append(typed, text)
		return nil
	})
	r.h.resolved = tmuxdesk.StartOptions{Program: tmuxdesk.ProgramCodex, PromptFile: promptFileWith(t, "You are Cx.\n")}
	spec := RestoreSpec{Runtime: tree.RuntimeCodex, Dir: r.alpha.Path, Name: "cx", Model: "gpt-x", Role: "Cx", NoConversation: true}
	res, err := r.s.RestoreAgent(context.Background(), spec)
	if err != nil || len(*calls) != 1 {
		t.Fatalf("err %v, starts %d", err, len(*calls))
	}
	if o := (*calls)[0]; o.Program != tmuxdesk.ProgramCodex || o.Resume != "" || o.Dir != r.alpha.Path || o.Model != "gpt-x" {
		t.Errorf("options %+v", o)
	}
	if !res.Fresh || res.NewID != "" {
		t.Errorf("result %+v", res)
	}
	if len(typed) != 1 || !strings.HasPrefix(typed[0], "You are Cx.") {
		t.Errorf("typed %q", typed)
	}
}

func TestAMuseRestoreWithNoSessionYetStartsANewOneWithItsIdentity(t *testing.T) {
	r, calls := resumeRig(t)
	museOnPath(t)
	k := programs.ByID(programs.IDMuse)
	r.h.resolved = tmuxdesk.StartOptions{Program: k.Program, PromptFile: promptFileWith(t, "You are Mu.\n")}
	spec := RestoreSpec{Runtime: k.Runtime, Dir: r.alpha.Path, Name: "mu", Role: "Mu", NoConversation: true}
	res, err := r.s.RestoreAgent(context.Background(), spec)
	if err != nil || len(*calls) != 1 {
		t.Fatalf("err %v, starts %d", err, len(*calls))
	}
	if o := (*calls)[0]; o.Program != k.Program || o.Resume != "" || len(o.Args) != 1 || !strings.HasPrefix(o.Args[0], "You are Mu.") {
		t.Errorf("options %+v", o)
	}
	if !res.Fresh {
		t.Errorf("result %+v", res)
	}
}

func TestARestoreWithNoConversationYetRefusesAnIdentityOfAnotherProgram(t *testing.T) {
	r, calls := resumeRig(t)
	r.h.resolved = tmuxdesk.StartOptions{Program: tmuxdesk.ProgramClaude, PromptFile: promptFileWith(t, "You are Cx.\n")}
	spec := RestoreSpec{Runtime: tree.RuntimeCodex, Dir: r.alpha.Path, Name: "cx", Role: "Cx", NoConversation: true}
	if _, err := r.s.RestoreAgent(context.Background(), spec); err == nil || !strings.Contains(err.Error(), "can't be used now") || len(*calls) != 0 {
		t.Errorf("err %v, starts %d", err, len(*calls))
	}
}

func TestAConversationFoundOnDiskIsResumedBesideOneAnEarlierCloseEnded(t *testing.T) {
	r, calls := resumeRig(t)
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	since := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	for i, id := range []string{"t-closed", "t-own"} {
		at := since.Add(time.Duration(i+1) * time.Minute)
		writeLines(t, filepath.Join(home, "sessions", "2026", "12", "01", "rollout-"+at.Format("2006-01-02T15-04-05")+"-"+id+".jsonl"),
			metaLine(id, r.alpha.Path, `"originator":"codex-tui","source":"cli","timestamp":"`+at.Format(time.RFC3339Nano)+`"`))
	}
	spec := RestoreSpec{Runtime: tree.RuntimeCodex, ID: "t-own", Dir: r.alpha.Path, Name: "cx", FoundSince: since, Ended: []string{"t-closed"}}
	if _, err := r.s.RestoreAgent(context.Background(), spec); err != nil || len(*calls) != 1 || (*calls)[0].Resume != "t-own" {
		t.Fatalf("err %v, starts %+v", err, *calls)
	}
}
