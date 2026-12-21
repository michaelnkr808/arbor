package agentsview

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
)

type startShot struct {
	path, text string
}

func rulesPromptFile(t *testing.T, r *branchRig) string {
	t.Helper()
	return filepath.Join(r.h.ws.Home(), "rules.md")
}

func identityFile(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "reviewer.md")
	if err := os.WriteFile(path, []byte("You review code.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func shotOf(t *testing.T, r *branchRig, idFile string, opts tmuxdesk.StartOptions) startShot {
	t.Helper()
	if opts.PromptFile == "" {
		return startShot{}
	}
	text := readText(t, opts.PromptFile)
	norm := func(s string) string {
		s = strings.ReplaceAll(s, r.h.ws.Home(), "<home>")
		s = strings.ReplaceAll(s, r.alpha.Path, "<alpha>")
		return strings.ReplaceAll(s, filepath.Dir(idFile), "<id>")
	}
	return startShot{norm(opts.PromptFile), norm(text)}
}

func startShots(t *testing.T, r *branchRig, idFile string) map[string]startShot {
	t.Helper()
	ws := r.h.ws
	shots := map[string]startShot{}
	start := func(name string, opts tmuxdesk.StartOptions) tmuxdesk.StartOptions {
		t.Helper()
		opts.Dir = r.alpha.Path
		r.run(t, r.s.startAgentWith(opts, r.alpha.ID, "", false, ""))
		got := r.opts[len(r.opts)-1]
		shots[name] = shotOf(t, r, idFile, got)
		return got
	}
	plain := start("plain", tmuxdesk.StartOptions{Name: "w1"})
	shots["plain restart"] = shotOf(t, r, idFile, optsOf(r.s.briefed(tmuxdesk.StartOptions{Program: tmuxdesk.ProgramClaude, Name: "w1", PromptFile: plain.PromptFile, Resume: "c1", Dir: r.alpha.Path}, "")))
	shots["plain resume"] = shotOf(t, r, idFile, optsOf(r.s.briefedKeeping(tmuxdesk.StartOptions{Program: tmuxdesk.ProgramClaude, Name: "w1", Resume: "c1", Dir: r.alpha.Path})))
	ident := start("identity", tmuxdesk.StartOptions{Name: "rev", PromptFile: idFile})
	shots["identity restart"] = shotOf(t, r, idFile, optsOf(r.s.briefed(tmuxdesk.StartOptions{Program: tmuxdesk.ProgramClaude, Name: "rev", PromptFile: ident.PromptFile, Resume: "c2", Dir: r.alpha.Path}, "")))
	shots["codex"] = shotOf(t, r, idFile, optsOf(r.s.briefed(tmuxdesk.StartOptions{Program: tmuxdesk.ProgramCodex, Name: "cx", Dir: r.alpha.Path}, r.alpha.ID)))
	shots["opencode"] = shotOf(t, r, idFile, optsOf(r.s.briefed(tmuxdesk.StartOptions{Program: tmuxdesk.ProgramOpenCode, Name: "oc", Dir: r.alpha.Path}, r.alpha.ID)))
	if err := ws.SetProjectLead(r.alpha.ID, "plan"); err != nil {
		t.Fatal(err)
	}
	lead := start("lead", tmuxdesk.StartOptions{Name: "plan"})
	shots["lead restart"] = shotOf(t, r, idFile, optsOf(r.s.briefed(tmuxdesk.StartOptions{Program: tmuxdesk.ProgramClaude, Name: "plan", PromptFile: lead.PromptFile, Resume: "c3", Dir: r.alpha.Path}, "")))
	shots["lead resume"] = shotOf(t, r, idFile, optsOf(r.s.briefedKeeping(tmuxdesk.StartOptions{Program: tmuxdesk.ProgramClaude, Name: "plan", Resume: "c3", Dir: r.alpha.Path})))
	return shots
}

func TestWithoutRulesEveryStartIsAsBefore(t *testing.T) {
	base := newBranchRig(t, tree.RuntimeClaude)
	idFile := identityFile(t)
	want := startShots(t, base, idFile)
	if want["plain"] != (startShot{}) || want["plain restart"] != (startShot{}) || want["plain resume"] != (startShot{}) {
		t.Fatalf("a plain start without rules has a prompt file: %+v", want)
	}
	if want["identity"].path != "<id>/reviewer.md" || want["identity restart"].path != "<id>/reviewer.md" {
		t.Fatalf("an identity start without rules: %+v %+v", want["identity"], want["identity restart"])
	}
	if want["codex"] != (startShot{}) || want["opencode"] != (startShot{}) {
		t.Fatalf("codex or opencode got a prompt file: %+v %+v", want["codex"], want["opencode"])
	}
	if want["lead"].path != strings.ReplaceAll(base.h.ws.BriefPromptPath(base.alpha.ID, "plan"), base.h.ws.Home(), "<home>") || want["lead"] != want["lead restart"] || want["lead"] != want["lead resume"] {
		t.Fatalf("lead starts: %+v / %+v / %+v", want["lead"], want["lead restart"], want["lead resume"])
	}
	big := bytes.Repeat([]byte("x"), 64*1024+1)
	cases := map[string]func(t *testing.T, path string){
		"empty":      func(t *testing.T, path string) { writeRules(t, path, nil) },
		"whitespace": func(t *testing.T, path string) { writeRules(t, path, []byte("  \n\t\n\n")) },
		"too large":  func(t *testing.T, path string) { writeRules(t, path, big) },
		"bad utf-8":  func(t *testing.T, path string) { writeRules(t, path, []byte("never \xff\xfe comment\n")) },
		"unreadable": func(t *testing.T, path string) {
			writeRules(t, path, []byte("Never write comments.\n"))
			if err := os.Chmod(path, 0); err != nil {
				t.Fatal(err)
			}
			if f, err := os.Open(path); err == nil {
				f.Close()
				t.Skip("this user can read a file with no permissions")
			}
		},
		"a folder": func(t *testing.T, path string) {
			if err := os.MkdirAll(path, 0o700); err != nil {
				t.Fatal(err)
			}
		},
		"a link out of the home": func(t *testing.T, path string) {
			out := filepath.Join(t.TempDir(), "rules.md")
			writeRules(t, out, []byte("Never write comments.\n"))
			if err := os.Symlink(out, path); err != nil {
				t.Fatal(err)
			}
		},
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			r := newBranchRig(t, tree.RuntimeClaude)
			setup(t, rulesPromptFile(t, r))
			got := startShots(t, r, idFile)
			for start, w := range want {
				w.path = strings.ReplaceAll(w.path, base.alpha.ID, r.alpha.ID)
				w.text = strings.ReplaceAll(w.text, base.alpha.ID, r.alpha.ID)
				if got[start] != w {
					t.Errorf("%s:\n got %+v\nwant %+v", start, got[start], w)
				}
			}
		})
	}
}

func writeRules(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestRulesComeFirstInEveryClaudeStartArborMakes(t *testing.T) {
	base := newBranchRig(t, tree.RuntimeClaude)
	idFile := identityFile(t)
	before := startShots(t, base, idFile)
	r := newBranchRig(t, tree.RuntimeClaude)
	writeRules(t, rulesPromptFile(t, r), []byte("\r\nNever write code comments.\r\nFix the cause.\r\n\n"))
	got := startShots(t, r, idFile)
	head := "Rules for every agent (from Arbor's rules.md):\nNever write code comments.\nFix the cause.\n"
	prompts := strings.ReplaceAll(filepath.Join(r.h.ws.Home(), "projects", r.alpha.ID, "prompts"), r.h.ws.Home(), "<home>")
	at := func(name string) string {
		return strings.ReplaceAll(r.h.ws.BriefPromptPath(r.alpha.ID, name), r.h.ws.Home(), "<home>")
	}
	for start, want := range map[string]startShot{
		"plain":            {at("w1"), head},
		"plain restart":    {at("w1"), head},
		"plain resume":     {at("w1"), head},
		"identity":         {at("rev"), head + "\nYou review code.\n"},
		"identity restart": {at("rev"), head + "\nYou review code.\n"},
		"lead":             {at("plan"), head + "\n" + strings.ReplaceAll(before["lead"].text, base.alpha.ID, r.alpha.ID)},
		"lead restart":     {at("plan"), head + "\n" + strings.ReplaceAll(before["lead"].text, base.alpha.ID, r.alpha.ID)},
		"lead resume":      {at("plan"), head + "\n" + strings.ReplaceAll(before["lead"].text, base.alpha.ID, r.alpha.ID)},
		"codex":            {},
		"opencode":         {},
	} {
		if got[start] != want {
			t.Errorf("%s:\n got %+v\nwant %+v", start, got[start], want)
		}
		if want.path != "" && filepath.Dir(want.path) != prompts {
			t.Errorf("%s: %s is not in the project's prompts folder", start, want.path)
		}
	}
	for _, name := range []string{"w1", "rev", "plan"} {
		info, err := os.Stat(r.h.ws.BriefPromptPath(r.alpha.ID, name))
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("%s: %v %v, want mode 0600", name, info, err)
		}
	}
	if got := r.h.ws.OriginalPrompt(r.h.ws.BriefPromptPath(r.alpha.ID, "rev")); got != idFile {
		t.Errorf("the identity traced back from the composed file: %q, want %q", got, idFile)
	}
	if got := r.h.ws.OriginalPrompt(r.h.ws.BriefPromptPath(r.alpha.ID, "w1")); got != "" {
		t.Errorf("a plain start traced back to %q, want no identity", got)
	}
	if note := r.s.roles.note; strings.Contains(note, "rules.md") {
		t.Errorf("note %q with rules that were used", note)
	}
}

func TestRulesAreReadAgainAtEachStart(t *testing.T) {
	r := newBranchRig(t, tree.RuntimeClaude)
	path := rulesPromptFile(t, r)
	writeRules(t, path, []byte("First rule.\n"))
	r.run(t, r.s.startAgentWith(tmuxdesk.StartOptions{Name: "w1", Dir: r.alpha.Path}, r.alpha.ID, "", false, ""))
	first := r.opts[len(r.opts)-1].PromptFile
	if got := readText(t, first); !strings.Contains(got, "First rule.") {
		t.Fatalf("first start:\n%s", got)
	}
	writeRules(t, path, []byte("Second rule.\n"))
	again := optsOf(r.s.briefed(tmuxdesk.StartOptions{Program: tmuxdesk.ProgramClaude, Name: "w1", PromptFile: first, Resume: "c1", Dir: r.alpha.Path}, ""))
	if got := readText(t, again.PromptFile); again.PromptFile != first || !strings.Contains(got, "Second rule.") || strings.Contains(got, "First rule.") {
		t.Fatalf("restart at %s:\n%s", again.PromptFile, got)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	gone := optsOf(r.s.briefed(tmuxdesk.StartOptions{Program: tmuxdesk.ProgramClaude, Name: "w1", PromptFile: again.PromptFile, Resume: "c1", Dir: r.alpha.Path}, ""))
	if gone.PromptFile != "" {
		t.Errorf("with rules.md gone a plain restart has prompt file %q, want none", gone.PromptFile)
	}
}

func TestRulesLeftOutStartWithoutThem(t *testing.T) {
	for name, c := range map[string]struct {
		setup func(t *testing.T, path string)
		note  string
	}{
		"too large": {func(t *testing.T, path string) { writeRules(t, path, bytes.Repeat([]byte("x"), 64*1024+1)) }, "rules.md is larger than 64 KiB, so it was left out"},
		"bad utf-8": {func(t *testing.T, path string) { writeRules(t, path, []byte("a \xff b")) }, "rules.md is not UTF-8 text, so it was left out"},
		"a folder": {func(t *testing.T, path string) {
			if err := os.MkdirAll(path, 0o700); err != nil {
				t.Fatal(err)
			}
		}, "rules.md is a folder, not a file, so it was left out"},
		"a named pipe": {func(t *testing.T, path string) {
			if err := syscall.Mkfifo(path, 0o600); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if f, err := os.OpenFile(path, os.O_WRONLY|syscall.O_NONBLOCK, 0); err == nil {
					f.Close()
				}
			})
		}, "rules.md is a named pipe, not a file, so it was left out"},
		"a link out of the home": {func(t *testing.T, path string) {
			out := filepath.Join(t.TempDir(), "rules.md")
			writeRules(t, out, []byte("Outside.\n"))
			if err := os.Symlink(out, path); err != nil {
				t.Fatal(err)
			}
		}, "rules.md links outside Arbor's home, so it was left out"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newBranchRig(t, tree.RuntimeClaude)
			c.setup(t, rulesPromptFile(t, r))
			started := make(chan struct{})
			go func() {
				r.run(t, r.s.startAgentWith(tmuxdesk.StartOptions{Name: "w1", Dir: r.alpha.Path}, r.alpha.ID, "", false, ""))
				close(started)
			}()
			select {
			case <-started:
			case <-time.After(10 * time.Second):
				t.Fatal("the start did not finish")
			}
			if got := r.opts[len(r.opts)-1].PromptFile; got != "" {
				t.Errorf("started with %s", got)
			}
		})
	}
	exactly := 64 * 1024
	r := newBranchRig(t, tree.RuntimeClaude)
	writeRules(t, rulesPromptFile(t, r), bytes.Repeat([]byte("y"), exactly))
	r.run(t, r.s.startAgentWith(tmuxdesk.StartOptions{Name: "w1", Dir: r.alpha.Path}, r.alpha.ID, "", false, ""))
	if got := r.opts[len(r.opts)-1].PromptFile; got == "" || !strings.Contains(readText(t, got), strings.Repeat("y", exactly)) {
		t.Errorf("rules of exactly 64 KiB were not given whole: %q", got)
	}
}

func TestRulesLinkInsideTheHomeIsFollowed(t *testing.T) {
	r := newBranchRig(t, tree.RuntimeClaude)
	inside := filepath.Join(r.h.ws.Home(), "notes", "my-rules.md")
	writeRules(t, inside, []byte("Inside rule.\n"))
	if err := os.Symlink(inside, rulesPromptFile(t, r)); err != nil {
		t.Fatal(err)
	}
	r.run(t, r.s.startAgentWith(tmuxdesk.StartOptions{Name: "w1", Dir: r.alpha.Path}, r.alpha.ID, "", false, ""))
	if got := r.opts[len(r.opts)-1].PromptFile; got == "" || !strings.Contains(readText(t, got), "Inside rule.") {
		t.Errorf("prompt file %q", got)
	}
}

func TestPersonalStartsGetNoRules(t *testing.T) {
	r := newBranchRig(t, tree.RuntimeClaude)
	writeRules(t, rulesPromptFile(t, r), []byte("A rule.\n"))
	got := optsOf(r.s.briefed(tmuxdesk.StartOptions{Program: tmuxdesk.ProgramClaude, Name: "solo", Dir: t.TempDir()}, ""))
	if got.PromptFile != "" {
		t.Errorf("a start outside any project got %q", got.PromptFile)
	}
}

func TestRulesNotWrittenSayTheStartLacksTheCurrentRules(t *testing.T) {
	r := newBranchRig(t, tree.RuntimeClaude)
	writeRules(t, rulesPromptFile(t, r), []byte("A rule.\n"))
	prompts := filepath.Dir(r.h.ws.BriefPromptPath(r.alpha.ID, "w1"))
	if err := os.MkdirAll(filepath.Dir(prompts), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(t.TempDir(), prompts); err != nil {
		t.Fatal(err)
	}
	_, final := pickerStart(t, r, tmuxdesk.StartOptions{Name: "w1"})
	if got := r.opts[len(r.opts)-1].PromptFile; got != "" {
		t.Errorf("started with %s", got)
	}
	if !strings.Contains(final, "w1 started without your rules: Arbor couldn't write its prompt file with the current rules in rules.md") {
		t.Errorf("final status line %q", final)
	}
}
