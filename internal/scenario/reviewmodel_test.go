package scenario

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The model of one review is chosen in the review picker: h and l step it,
// the pane's header names the model that ran, the identity file is not
// touched. The headless claude of a review is a stand-in that logs its
// arguments; no real AI runs.
// reviewDesk starts Arbor with the review stand-ins: a claude that answers
// the headless call (-p) and a codex that answers "exec review", each logging
// its arguments to its own file, a Quick review role on Claude Code (model
// haiku, a prompt), and an agent in a worktree one commit ahead of main.
func reviewDesk(t *testing.T) (d *Desk, pane, name, claudeLog, codexLog, roleFile, role string) {
	t.Helper()
	d = New(t, bins)
	claudeLog = filepath.Join(d.Root, "review-calls.log")
	wrapDir := filepath.Join(d.Root, "wrap")
	if err := os.MkdirAll(wrapDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// A claude that answers the headless call (-p) with a short review and
	// logs how it was called; any other call is the usual stand-in agent.
	wrapper := "#!/bin/sh\ncase \" $* \" in\n*\" -p \"*)\n  echo \"$*\" >> " + claudeLog + "\n  cat > /dev/null\n" +
		"  echo '{\"type\":\"system\",\"subtype\":\"init\",\"apiKeySource\":\"none\",\"session_id\":\"s1\"}'\n" +
		"  echo '{\"type\":\"result\",\"subtype\":\"success\",\"is_error\":false,\"stop_reason\":\"end_turn\",\"session_id\":\"s1\",\"result\":\"- bug at f.txt:2\"}'\n" +
		"  exit 0 ;;\nesac\nexec " + filepath.Join(d.bins.Dir, "claude") + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(wrapDir, "claude"), []byte(wrapper), 0o755); err != nil {
		t.Fatal(err)
	}
	codexLog = filepath.Join(d.Root, "codex-calls.log")
	codexScript := "#!/bin/sh\necho \"$*\" >> " + codexLog + "\nif [ \"$1\" = exec ]; then\n" +
		"echo '{\"type\":\"thread.started\",\"thread_id\":\"t1\"}'\n" +
		"echo '{\"type\":\"item.completed\",\"item\":{\"id\":\"i\",\"type\":\"agent_message\",\"text\":\"- codex bug at f.txt:2\"}}'\n" +
		"echo '{\"type\":\"turn.completed\",\"usage\":{\"input_tokens\":1,\"output_tokens\":1}}'\nfi\nexit 0\n"
	if err := os.WriteFile(filepath.Join(wrapDir, "codex"), []byte(codexScript), 0o755); err != nil {
		t.Fatal(err)
	}
	d.env[0] = "PATH=" + wrapDir + ":" + strings.TrimPrefix(d.env[0], "PATH=")
	roleFile = filepath.Join(d.ArborHome, "roles", "quick.md")
	if err := os.MkdirAll(filepath.Dir(roleFile), 0o755); err != nil {
		t.Fatal(err)
	}
	role = "---\nname: Quick\nkind: review\nbackend: claudecode\nmodel: haiku\n---\nBE QUICK\n"
	if err := os.WriteFile(roleFile, []byte(role), 0o644); err != nil {
		t.Fatal(err)
	}
	pane = d.StartArbor("main")
	toList(d, pane)

	// An agent that lives in a Claude Code worktree of the project, on a branch
	// that is one commit ahead of main.
	name = "rvwagent"
	wt := filepath.Join(d.Project, ".claude", "worktrees", "wt")
	d.Git(d.Project, "worktree", "add", "-q", "-b", "feature", wt)
	if err := os.WriteFile(filepath.Join(wt, "f.txt"), []byte("one\ntwo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	d.Git(wt, "add", "f.txt")
	d.Git(wt, "commit", "-q", "-m", "work")
	d.Tmux("new-session", "-d", "-s", name, "-x", "200", "-y", "50", "-c", wt, "--", filepath.Join(d.bins.Dir, "claude"), "--name", name)
	d.Wait("agent "+name+" to run", Timeout, func() bool { _, _, ok := agentIn(d, name); return ok })
	waitRow(d, pane, name, "idle")

	return d, pane, name, claudeLog, codexLog, roleFile, role
}

func TestReviewPickerChoosesTheModelForOneReview(t *testing.T) {
	t.Parallel()
	d, pane, name, logFile, _, roleFile, role := reviewDesk(t)
	selectRow(d, pane, name)
	commandUntil(d, pane, "review", "Review with which identity?")
	d.Keys(pane, "j") // Reviewer is first; Quick is second
	s := d.WaitScreen(pane, "Quick on its own model", func(s string) bool { return strings.Contains(s, "Quick") && strings.Contains(s, "haiku") })
	if strings.Contains(s, "usually") {
		t.Errorf("the picker shows a changed model before any key:\n%s", s)
	}
	d.Keys(pane, "h") // haiku -> fable, one step to the left
	d.WaitScreen(pane, "fable chosen, with the usual model", func(s string) bool {
		return strings.Contains(s, "fable") && strings.Contains(s, "(usually haiku)")
	})
	d.Keys(pane, "Enter")
	d.WaitScreen(pane, "the pane's header naming the chosen model", func(s string) bool { return strings.Contains(s, "Review: Quick · fable") })
	d.WaitScreen(pane, "the review to finish", func(s string) bool { return strings.Contains(s, "Review finished") })

	data, _ := os.ReadFile(logFile)
	if !strings.Contains(string(data), "--model fable") || strings.Contains(string(data), "--model haiku") {
		t.Errorf("the review did not run on fable:\n%s", data)
	}
	if now, _ := os.ReadFile(roleFile); string(now) != role {
		t.Errorf("the identity file changed:\n%s", now)
	}
}

// Tab in the picker switches the provider for one review: the header names
// the provider and model, the Codex stand-in is the one called (with the
// chosen model and no prompt), the Claude one is not, and Tab does not reach
// the list behind the picker (the inbox opens on Tab there).
func TestReviewPickerSwitchesTheProviderForOneReview(t *testing.T) {
	t.Parallel()
	d, pane, name, claudeLog, codexLog, roleFile, role := reviewDesk(t)
	selectRow(d, pane, name)
	commandUntil(d, pane, "review", "Review with which identity?")
	d.Keys(pane, "j") // Quick is second
	d.WaitScreen(pane, "Quick on Claude Code", func(s string) bool { return strings.Contains(s, "Quick") && strings.Contains(s, "haiku") })
	d.Keys(pane, "Tab", "Tab", "Tab") // fast keys: three at once, an odd count, so it ends on Codex
	s := d.WaitScreen(pane, "Quick switched to Codex, its prompt not used", func(s string) bool {
		return strings.Contains(s, "Codex") && strings.Contains(s, "(usually Claude Code, haiku)") && strings.Contains(s, "prompt is not used")
	})
	if !strings.Contains(s, "Review with which identity?") {
		t.Errorf("the picker is gone after Tab:\n%s", s)
	}
	d.Keys(pane, "Enter")
	d.WaitScreen(pane, "the pane's header naming the provider and the model", func(s string) bool {
		return strings.Contains(s, "Review: Quick · Codex · ")
	})
	d.WaitScreen(pane, "the review to finish", func(s string) bool { return strings.Contains(s, "Review finished") })

	if data, _ := os.ReadFile(codexLog); !strings.Contains(string(data), "exec review") || strings.Contains(string(data), "BE QUICK") {
		t.Errorf("codex was not called as a review without the prompt:\n%s", data)
	}
	if data, _ := os.ReadFile(claudeLog); len(data) != 0 {
		t.Errorf("claude was called for a review switched to Codex:\n%s", data)
	}
	if now, _ := os.ReadFile(roleFile); string(now) != role {
		t.Errorf("the identity file changed:\n%s", now)
	}
	// Tab never reached the list behind the picker: after closing the findings
	// the agents list is what shows (the inbox would have opened on Tab there).
	d.Keys(pane, "Escape")
	waitRow(d, pane, name, "idle")
}
