package agentsview

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tokens"
)

func workGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func TestABranchsOwnCommitsComeFromItsLog(t *testing.T) {
	repo := t.TempDir()
	workGit(t, repo, "init", "-q", "-b", "main")
	commit := func(dir, name string) string {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}
		workGit(t, dir, "add", "-A")
		workGit(t, dir, "commit", "-q", "-m", name)
		return workGit(t, dir, "rev-parse", "HEAD")
	}
	base := commit(repo, "base")
	author, next := filepath.Join(t.TempDir(), "author"), filepath.Join(t.TempDir(), "next")
	workGit(t, repo, "worktree", "add", "-q", "-b", "worktree/author", author)
	one, two := commit(author, "one"), commit(author, "two")
	workGit(t, repo, "worktree", "add", "-q", "-b", "next", next, two)

	logs := &BranchLogs{}
	read := func(dir string) BranchWork { w, _ := logs.Read(dir); return w }
	if w := read(author); w.On != "worktree/author" || w.Started != base || !slices.Equal(w.Made, []string{one, two}) || w.Unread {
		t.Errorf("the author: %+v", w)
	}
	if w := read(next); w.On != "next" || w.Started != two || len(w.Made) != 0 || w.Unread {
		t.Errorf("a branch from the author's head: %+v", w)
	}
	three := commit(next, "three")
	if w := read(next); !slices.Equal(w.Made, []string{three}) {
		t.Errorf("after its first commit: %+v", w)
	}
	onMain := commit(repo, "main2")
	workGit(t, author, "rebase", "-q", "main")
	rebased := workGit(t, author, "rev-parse", "HEAD")
	if w := read(author); w.Made[len(w.Made)-1] != rebased {
		t.Errorf("after a rebase to %s: %+v", rebased, w)
	}
	workGit(t, next, "reset", "-q", "--hard", base)
	workGit(t, next, "merge", "-q", "--ff-only", "main")
	if w := read(next); slices.Contains(w.Made, onMain) {
		t.Errorf("a fast-forward counts as its own work: %+v", w)
	}
	workGit(t, next, "checkout", "-q", "--detach")
	if w := read(next); w.On != "" || !w.Unread {
		t.Errorf("on no branch: %+v", w)
	}
	if err := os.Remove(filepath.Join(repo, ".git", "logs", "refs", "heads", "worktree", "author")); err != nil {
		t.Fatal(err)
	}
	if w := read(author); w.On != "worktree/author" || !w.Unread || len(w.Made) != 0 {
		t.Errorf("without a log: %+v", w)
	}
}

func TestARowSaysWhyItsWordsWereNotRead(t *testing.T) {
	home := t.TempDir()
	start := time.UnixMilli(1800000000000)
	codex := []CodexPane{{Name: "c1", Path: "/work/s", Created: start}, {Name: "c2", Path: "/work/s", Created: start}, {Name: "c3", Path: "/work/own", Created: start}}
	open := []CodexPane{{Name: "o1", Path: "/work/s", Created: start, Runtime: "opencode"}, {Name: "o2", Path: "/work/s", Created: start, Runtime: "opencode"}, {Name: "o3", Path: "/work/own", Created: start, Runtime: "opencode"}}
	const id = "5b6c7d8e-4444-4abc-9def-0123456789ab"
	basic := []CodexPane{{Name: "g1", Path: "/work/g", Runtime: "grok"}, {Name: "g2", Path: "/work/g", Runtime: "grok"}, {Name: "a1", Path: "/work/a", Runtime: "agy"}}
	conv := func(name string) string { return map[string]string{"g2": id}[name] }
	sessions := []claudecode.Session{{ID: "x1", Cwd: "/work/s"}, {ID: "x2", Cwd: "/work/s", SessionID: id}}
	cache := &tokens.Cache{}
	targets := tokenTargets(home, filepath.Join(home, ".codex"), sessions, map[string]string{"x1": "x1", "x2": "x2"}, codex)
	of := programTargets(home, open, basic, conv, &openCodeSeen{})
	figs, later := readProgramsInTurn(cache, of)
	got := unreadRows(cache, sessions, targets, codex, slices.Concat(open, basic), of, figs, later)
	oc, gk, ag := programs.ByID(programs.IDOpenCode), programs.ByID(programs.IDGrok), programs.ByID(programs.IDAntigravity)
	want := map[string]UnreadWhy{
		programs.ClaudeKey("x1"): UnreadLost, programs.CodexKey("c1"): UnreadLost, programs.CodexKey("c2"): UnreadLost,
		oc.RowKey("o1"): UnreadLost, oc.RowKey("o2"): UnreadLost, gk.RowKey("g1"): UnreadLost, ag.RowKey("a1"): UnreadLost,
	}
	for key, why := range want {
		if got[key] != why {
			t.Errorf("%s: %v, want %v", key, got[key], why)
		}
	}
	if len(got) != len(want) {
		t.Errorf("rows whose conversation is known are marked too: %v", got)
	}
	for i := range targets {
		targets[i].Later = true
	}
	if got := unreadRows(cache, sessions, targets, codex, nil, nil, nil, nil); got[programs.CodexKey("c3")] != UnreadLater {
		t.Errorf("a row whose turn has not come: %v", got)
	}
}

func TestWordsWithNoTimeKeepWhenTheyWereFirstSeen(t *testing.T) {
	at := time.Unix(1800000000, 0)
	a := &agentsState{Now: func() time.Time { return at }}
	see := func(text string) time.Time {
		a.Last = map[string]string{"k": text}
		if text == "" {
			a.Last = nil
		}
		a.seeWords()
		at = at.Add(time.Minute)
		return a.lastSeen["k"].at
	}
	first := see("one")
	if see("one") != first || see("") != first || see("one") != first {
		t.Error("the same words moved")
	}
	if got := see("two"); !got.Equal(first.Add(4 * time.Minute)) {
		t.Errorf("new words seen at %v", got)
	}
}
