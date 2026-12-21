package app

import (
	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/common"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/ui"
)

// agentRoles writes the agent roles the picker tests use, and the prompt file
// the Lead role points at.
func (d *deskEnv) agentRoles(t *testing.T) (promptFile string) {
	t.Helper()
	promptFile = filepath.Join(d.userHome, ".claude", "lead-prompt.md")
	if err := os.MkdirAll(filepath.Dir(promptFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(promptFile, []byte("be a lead"), 0o644); err != nil {
		t.Fatal(err)
	}
	d.writeRole(t, "lead.md", "---\nname: Lead\nkind: agent\nbackend: claudecode\nprompt_file: ~/.claude/lead-prompt.md\n---\n")
	d.writeRole(t, "skip.md", "---\nname: Lead (skip permissions)\nkind: agent\nbackend: claudecode\nprompt_file: ~/.claude/lead-prompt.md\nskip_permissions: true\n---\n")
	d.writeRole(t, "tuned.md", "---\nname: Tuned\nkind: agent\nbackend: claudecode\nmodel: claude-test-model\npermission: plan\n---\n")
	return promptFile
}

// openMore presses enter on the picker's "more…" line, if it is showing, so
// the whole list is there (the picker opens with one default row).
func openMore(m *Model) {
	p := m.agents.Inner().Picker
	if p == nil {
		return
	}
	for i, c := range p.Choices {
		if c.Label() == "More…" {
			p.Cursor = i
			press(m, "enter")
			return
		}
	}
}

// labels lists the picker lines, with the whole list opened.
func pickerLabels(m *Model) []string {
	openMore(m)
	var out []string
	for _, c := range m.agents.Inner().Picker.Choices {
		out = append(out, c.Label())
	}
	return out
}

// menuView is the pop-up on top of the picker, or nil when none is open.
func menuView(m *Model) *ui.PickerMenu { return m.agents.PickerView().Menu }

// menuNames lists the names of the open pop-up's lines, without the corner a
// variant is drawn with.
func menuNames(t *testing.T, m *Model) []string {
	t.Helper()
	mn := menuView(m)
	if mn == nil {
		t.Fatal("no pop-up is open")
	}
	var out []string
	for _, c := range mn.Choices {
		out = append(out, strings.TrimLeft(c.Name, " └"))
	}
	return out
}

// pickerLine presses j or k until the cursor is on the line with this label
// (the full list is open).
func pickerLine(t *testing.T, m *Model, label string) {
	t.Helper()
	for i, got := range pickerLabels(m) {
		if got == label || strings.HasPrefix(got, label+":") {
			m.agents.Inner().Picker.Cursor = i
			return
		}
	}
	t.Fatalf("no picker line %q in %v", label, pickerLabels(m))
}

// pickerMenuTo moves the cursor of the open pop-up to the line named name. The
// fold mark in front of a line is not part of the name, and a variant under a
// closed base is opened first (space on its base).
func pickerMenuTo(t *testing.T, m *Model, name string) {
	t.Helper()
	find := func() int {
		for i, n := range menuNames(t, m) {
			if n == name || strings.TrimLeft(n, " ▸▾") == name {
				return i
			}
		}
		return -1
	}
	want := find()
	for i := 0; want < 0 && i < 12; i++ { // open the closed bases one by one
		opened := false
		for j, n := range menuNames(t, m) {
			if strings.HasPrefix(n, "▸ ") {
				for menuView(m).Cursor < j {
					press(m, "j")
				}
				for menuView(m).Cursor > j {
					press(m, "k")
				}
				press(m, " ")
				opened = true
				break
			}
		}
		if !opened {
			break
		}
		want = find()
	}
	if want < 0 {
		t.Fatalf("no %q in the pop-up: %v", name, menuNames(t, m))
	}
	for menuView(m).Cursor < want {
		press(m, "j")
	}
	for menuView(m).Cursor > want {
		press(m, "k")
	}
}

// menuPick opens the pop-up of the picker line (such as "Identity"), moves to
// the line named name and presses Enter. It returns the pop-up's note, which
// says why a line that can't be picked was refused (the pop-up then stays open).
func menuPick(t *testing.T, m *Model, line, name string) string {
	t.Helper()
	pickerLine(t, m, line)
	press(m, "enter")
	pickerMenuTo(t, m, name)
	press(m, "enter")
	if !m.agentPickerOpen() { // New identity... closes the picker for its name question
		return ""
	}
	if mn := menuView(m); mn != nil {
		return mn.Note
	}
	return ""
}

// pickRole opens the picker (c), chooses the role in the Identity
// pop-up and presses Enter on the default row, which opens the session name
// question.
func pickRole(t *testing.T, m *Model, name string) {
	t.Helper()
	pressC(m)
	if !m.agentPickerOpen() {
		t.Fatalf("c did not open the picker; notice %q", m.notice)
	}
	openMore(m)
	if note := menuPick(t, m, "Identity", name); note != "" {
		t.Fatalf("the role %q can't be picked: %s", name, note)
	}
	m.agents.Inner().Picker.Cursor = 0
	press(m, "enter")
}

// pickAgent opens the picker and starts from the top line, which opens the
// session name question. A label "Start <role>" picks that role in the Identity
// pop-up first (pickRole); any other label but "Claude Code (plain)" is a
// role, picked in the same pop-up.
func pickAgent(t *testing.T, m *Model, label string) {
	t.Helper()
	if role, ok := strings.CutPrefix(label, "Start "); ok {
		pickRole(t, m, role)
		return
	}
	if label != "Claude Code (plain)" {
		pickRole(t, m, label) // any other label is an entry of the Identity pop-up too
		return
	}
	pressC(m)
	if !m.agentPickerOpen() {
		t.Fatalf("c did not open the picker; notice %q", m.notice)
	}
	m.agents.Inner().Picker.Cursor = 0
	press(m, "enter")
}

// nameAndStart types the session name and presses enter.
func nameAndStart(t *testing.T, m *Model, name string) tea.Cmd {
	t.Helper()
	return nameAndStartAt(t, m, name, m.project.Path)
}

// nameAndStartAt is nameAndStart for an agent that starts in dir.
func nameAndStartAt(t *testing.T, m *Model, name, dir string) tea.Cmd {
	t.Helper()
	if m.agents.Inner().Prompt.Stage != agentsview.StageAgentName {
		t.Fatalf("the name question is not open; notice %q", m.notice)
	}
	m.agents.Inner().Prompt.Input.SetValue(name)
	cmd := pressCmd(m, "enter")
	// In a git repo the name is followed by the "where?" question; these tests
	// are about starting in the project folder, which is the f answer.
	if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil && cmd != nil {
		for _, msg := range messages(cmd) {
			m.Update(msg)
			m.View() // drawn, so the where question takes its key
		}
		if m.agents.Inner().Prompt.Stage != agentsview.StageWhere {
			t.Fatalf("the where question is not open; notice %q", m.notice)
		}
		return pressCmd(m, "f")
	}
	return cmd
}

// ---- the picker ----

// The picker has the plain agent and the lines that shape it; the roles are
// entries of the Identity pop-up.
func TestPickerHasTheShapingLinesAndThePopUpListsTheRoles(t *testing.T) {
	e := newDeskEnv(t)
	e.agentRoles(t)
	e.writeRole(t, "careful.md", "---\nname: Careful\nkind: agent\nbackend: claudecode\n---\nBe careful.\n")
	pressC(e.m)
	want := []string{"Claude Code · sonnet · new worktree", "Identity: none", "Program: Claude Code", "Model: sonnet", "Effort: default", "Permissions: ask", "Command"}
	if got := pickerLabels(e.m); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("picker = %v\nwant     %v", got, want)
	}
	view := ansi.Strip(e.m.View())
	for _, text := range []string{"Start an agent"} {
		if !strings.Contains(view, text) {
			t.Errorf("picker view lacks %q:\n%s", text, view)
		}
	}
	if strings.Contains(view, "Tuned") {
		t.Errorf("the picker shows roles:\n%s", view)
	}
	for i, c := range e.m.agents.PickerView().Choices {
		if c.Skip {
			t.Errorf("line %d %q has Skip=%v", i, c.Name, c.Skip)
		}
	}
	// The Identity pop-up: none, the roles, then New identity.
	pickerLine(t, e.m, "Identity")
	press(e.m, "enter")
	wantMenu := "none (plain Claude Code)|Careful|Lead|Lead (skip permissions)|Tuned|New identity…"
	if got := strings.Join(menuNames(t, e.m), "|"); got != wantMenu {
		t.Errorf("Identity pop-up = %s\nwant            %s", got, wantMenu)
	}
	press(e.m, "esc") // the pop-up
	press(e.m, "esc")
	if e.m.agentPickerOpen() || len(e.tmuxCallsNamed(t, "new-session")) != 0 {
		t.Error("esc did not close the picker cleanly")
	}
}

func TestPickerOpensFromTheAgentsViewToo(t *testing.T) {
	e := newDeskEnv(t)
	goView(e.m, common.ViewAgents)
	pressAll(e.m, "c")
	if !e.m.agentPickerOpen() {
		t.Errorf("c in the Agents view: notice %q", e.m.notice)
	}
	if got := pickerLabels(e.m); strings.Join(got, "|") != "Claude Code · sonnet · new worktree|Identity: none|Program: Claude Code|Model: sonnet|Effort: default|Permissions: ask|Command" {
		t.Errorf("picker = %v", got)
	}
}

// ---- start options ----

func TestStartOptionsPerRole(t *testing.T) {
	e := newDeskEnv(t)
	prompt := e.agentRoles(t)
	roles, _, err := e.ws.LoadRoles()
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]agentsview.AgentChoice{"Claude Code (plain)": {Kind: agentsview.ChoicePlain}}
	for _, c := range e.m.agents.BuildIdentities(roles) {
		byName[c.Label()] = c
	}
	dir := e.a.Path
	marker := map[string]string{"ARBOR_LEAD_PROMPT": prompt} // set only when there is a prompt file
	cases := []struct {
		label string
		want  tmuxdesk.StartOptions
	}{
		{"Claude Code (plain)", tmuxdesk.StartOptions{Name: "n1", Dir: dir, NameAsSession: true}},
		{"Lead", tmuxdesk.StartOptions{Name: "n1", Dir: dir, PromptFile: prompt, ExtraEnv: marker, NameAsSession: true}},
		{"Lead (skip permissions)", tmuxdesk.StartOptions{Name: "n1", Dir: dir, PromptFile: prompt, SkipPermissions: true, ExtraEnv: marker, NameAsSession: true}},
		{"Tuned", tmuxdesk.StartOptions{Name: "n1", Dir: dir, Model: "claude-test-model", Permission: "plan", NameAsSession: true}},
	}
	for _, c := range cases {
		got, _ := e.m.agents.AgentOptions(byName[c.label], "n1")
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n got %+v\nwant %+v", c.label, got, c.want)
		}
	}
}

func TestStartingASkipAgentSendsTheExactTmuxCallAndTagsTheRow(t *testing.T) {
	e := newDeskEnv(t)
	prompt := e.agentRoles(t)
	pickAgent(t, e.m, "Lead (skip permissions)")
	// The name question is pre-filled with a short generated name, not the
	// project folder's name.
	if got := e.m.agents.Inner().Prompt.Input.Value(); got == tmuxdesk.SanitizeName(filepath.Base(e.a.Path)) || !tmuxdesk.ValidName(got) || len(got) > 20 {
		t.Errorf("default name = %q, want a short generated one", got)
	}
	started := only[agentsview.AgentStartedMsg](t, nameAndStart(t, e.m, "arbor.live x"))
	if started.Err != nil || started.Name != "arbor-live-x" || !started.Skip {
		t.Fatalf("started = %+v", started)
	}
	e.setSessions("arbor-live-x") // tmux now has the session
	_, next := e.m.Update(started)
	feed(e.m, next) // the poll that Update asks for

	calls := e.tmuxCallsNamed(t, "new-session")
	if len(calls) != 1 {
		t.Fatalf("new-session calls = %v", calls)
	}
	args := calls[0]
	claude, err := exec.LookPath(e.bin)
	if err != nil {
		t.Fatal(err)
	}
	head := []string{"new-session", "-d", "-s", "arbor-live-x", "-c", e.a.Path, "--", "/usr/bin/env"}
	if !reflect.DeepEqual(args[:len(head)], head) {
		t.Errorf("tmux args start %q, want %q", args[:len(head)], head)
	}
	tail := []string{"ARBOR_LEAD_PROMPT=" + prompt, claude, "--dangerously-skip-permissions", "--model", "sonnet", "--append-system-prompt-file", prompt, "--name", "arbor-live-x"} // the picker's default model; --name is the tmux session's
	if got := args[len(args)-len(tail):]; !reflect.DeepEqual(got, tail) {
		t.Errorf("tmux args end %q, want %q", got, tail)
	}

	// The row of that session carries the red tag while it lives.
	e.hostInTmux("arbor-live-x", 400, 500)
	e.listing(interactive("i0000001", "x", e.a.Path, 500, "working", "busy"))
	e.poll(t)
	if tag := rowTag(e.m, "arbor-live-x"); tag != "skip" {
		t.Errorf("tag = %q, want skip", tag)
	}
}

func TestAPlainAgentHasNoSkipFlagAndNoTag(t *testing.T) {
	e := newDeskEnv(t)
	pickAgent(t, e.m, "Claude Code (plain)")
	started := only[agentsview.AgentStartedMsg](t, nameAndStart(t, e.m, "plain-one"))
	_, next := e.m.Update(started)
	feed(e.m, next)
	args := strings.Join(e.tmuxCallsNamed(t, "new-session")[0], " ")
	for _, bad := range []string{"--dangerously-skip-permissions", "--append-system-prompt-file", "--permission-mode", "ARBOR_LEAD_PROMPT"} {
		if strings.Contains(args, bad) {
			t.Errorf("a plain agent got %s: %s", bad, args)
		}
	}
	e.hostInTmux("plain-one", 400, 500)
	e.listing(interactive("i0000001", "x", e.a.Path, 500, "working", "busy"))
	e.poll(t)
	if tag := rowTag(e.m, "plain-one"); tag != "" {
		t.Errorf("a plain agent has the tag %q", tag)
	}
}

func TestANameClashGetsTmuxdesksSuffixAndTheTagFollowsIt(t *testing.T) {
	e := newDeskEnv(t)
	e.agentRoles(t)
	t.Setenv("FAKE_TMUX_SESSIONS", "busy-name")
	pickAgent(t, e.m, "Lead (skip permissions)")
	started := only[agentsview.AgentStartedMsg](t, nameAndStart(t, e.m, "busy-name"))
	if started.Name != "busy-name-2" {
		t.Fatalf("final name = %q, want busy-name-2", started.Name)
	}
	e.m.Update(started)
	if !e.m.agents.StartedWithSkip("busy-name-2") || e.m.agents.StartedWithSkip("busy-name") {
		t.Error("the skip tag is remembered under the wrong name")
	}
}

func TestBadSessionNameKeepsTheQuestionOpen(t *testing.T) {
	e := newDeskEnv(t)
	pickAgent(t, e.m, "Claude Code (plain)")
	for _, bad := range []string{"-flag", "has/slash", strings.Repeat("a", 42)} {
		if cmd := nameAndStart(t, e.m, bad); cmd != nil {
			t.Errorf("%q was accepted", bad)
		}
		if !e.m.claudePromptOpen() {
			t.Errorf("%q closed the question", bad)
		}
	}
	if len(e.tmuxCallsNamed(t, "new-session")) != 0 {
		t.Error("tmux was asked to start a session with a bad name")
	}
}

func TestAgentStartLogsTheNameOnly(t *testing.T) {
	e := newDeskEnv(t)
	e.agentRoles(t)
	e.writeRole(t, "secret.md", "---\nname: Secretive\nkind: agent\nbackend: claudecode\nmodel: model-SECRET-123\nprompt_file: ~/.claude/lead-prompt.md\n---\n")
	pickAgent(t, e.m, "Secretive")
	started := only[agentsview.AgentStartedMsg](t, nameAndStart(t, e.m, "logged-one"))
	e.m.Update(started)
	text := dayLog(t, e.claudeEnv)
	// The whole line, not a substring: MaskSecrets would hide a leaked path,
	// so only the exact text proves nothing else is on the line.
	var line string
	for _, l := range strings.Split(text, "\n") {
		if strings.Contains(l, "Agent") {
			line = l
		}
	}
	if !strings.HasSuffix(line, " · "+e.a.Name+` · Agent "logged-one" started`) {
		t.Errorf("the log line is %q", line)
	}
	for _, leak := range []string{"SECRET", "lead-prompt", e.a.Path, "Secretive"} {
		if strings.Contains(text, leak) {
			t.Errorf("the log leaks %q:\n%s", leak, text)
		}
	}
}

// ---- refusals ----

func TestAgentStartRefusals(t *testing.T) {
	t.Run("Personal has no folder", func(t *testing.T) {
		e := newDeskEnv(t)
		e.m.project = PersonalProject()
		e.m.agents.Inner().CursorKey = "gone" // no row: c refuses (no project is taken by default)
		pressC(e.m)
		if e.m.agentPickerOpen() || !strings.Contains(e.m.notice, ":project") {
			t.Errorf("picker=%v notice=%q", e.m.agentPickerOpen(), e.m.notice)
		}
	})
	t.Run("no tmux", func(t *testing.T) {
		e := newDeskEnv(t)
		e.desk.TmuxBin = filepath.Join(e.dir, "no-such-tmux")
		pickAgent(t, e.m, "Claude Code (plain)")
		if e.m.claudePromptOpen() || !strings.Contains(e.m.notice, "tmux wasn't found") {
			t.Errorf("prompt=%v notice=%q", e.m.claudePromptOpen(), e.m.notice)
		}
	})
	t.Run("no claude for the desk", func(t *testing.T) {
		e := newDeskEnv(t)
		e.desk.ClaudeBin = filepath.Join(e.dir, "no-such-claude")
		pickAgent(t, e.m, "Claude Code (plain)")
		if e.m.claudePromptOpen() || !strings.Contains(e.m.notice, "Claude Code wasn't found") {
			t.Errorf("prompt=%v notice=%q", e.m.claudePromptOpen(), e.m.notice)
		}
	})
	t.Run("no claude at all", func(t *testing.T) {
		e := newDeskEnv(t)
		missing := e.client()
		missing.Bin = filepath.Join(e.dir, "nope")
		e.m.EnableClaude(missing)
		t.Setenv("PATH", e.dir)
		pressC(e.m)
		if e.m.agentPickerOpen() || !strings.Contains(e.m.notice, "wasn't found on PATH") {
			t.Errorf("picker=%v notice=%q", e.m.agentPickerOpen(), e.m.notice)
		}
	})
	t.Run("an agent is still starting", func(t *testing.T) {
		e := newDeskEnv(t)
		e.m.agents.Inner().StartingAgent = true
		pickAgent(t, e.m, "Claude Code (plain)")
		if e.m.claudePromptOpen() || !strings.Contains(e.m.notice, "still starting") {
			t.Errorf("prompt=%v notice=%q", e.m.claudePromptOpen(), e.m.notice)
		}
	})
	t.Run("another failure keeps tmux's words", func(t *testing.T) {
		e := newDeskEnv(t)
		t.Setenv("FAKE_TMUX_FAIL", "create window failed: something")
		pickAgent(t, e.m, "Claude Code (plain)")
		e.m.Update(only[agentsview.AgentStartedMsg](t, nameAndStart(t, e.m, "bad-one")))
		if !strings.Contains(e.m.notice, "Could not start the agent") || !strings.Contains(e.m.notice, "create window failed") {
			t.Errorf("notice = %q", e.m.notice)
		}
	})
}

// ---- worker worktrees ----

// git runs a git command in dir for a test and fails on any error.
func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	full := append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)
	if out, err := exec.Command("git", full...).CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func TestWorkerWorktreesListUnderTheirProjectEveryOtherPoll(t *testing.T) {
	e := newDeskEnv(t)
	if err := os.RemoveAll(filepath.Join(e.a.Path, ".git")); err != nil { // the fake empty .git folder
		t.Fatal(err)
	}
	git(t, e.a.Path, "init", "-q")
	if err := os.WriteFile(filepath.Join(e.a.Path, "f.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, e.a.Path, "add", ".")
	git(t, e.a.Path, "commit", "-q", "-m", "first")
	worker := filepath.Join(e.a.Path, ".claude", "worktrees", "agent-abc123")
	git(t, e.a.Path, "worktree", "add", "-q", "-b", "worktree-agent-abc123", worker)
	touch := func(name string) {
		if err := os.WriteFile(filepath.Join(worker, name), []byte("y"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	touch("one.txt")
	// A folder that is not named agent-* is not a worker worktree.
	if err := os.MkdirAll(filepath.Join(e.a.Path, ".claude", "worktrees", "feature-x"), 0o755); err != nil {
		t.Fatal(err)
	}
	e.listing()

	wantRow := func(count string) string {
		return "worker worktree: worktree-agent-abc123 | " + count
	}
	e.poll(t) // poll 1 reads the worktrees
	if strings.Contains(strings.Join(rowNames(e.m), "\n"), "worker worktree") {
		t.Fatalf("a leftover worktree is in the default list: %q", rowNames(e.m))
	}
	// :worktrees lists them, read only: it counts the changed files through
	// gitwork's diff and touches nothing.
	feed(e.m, command(e.m, "worktrees"))
	rows := rowNames(e.m)
	if !contains(rows, wantRow("1 changed file")) {
		t.Fatalf("rows = %q", rows)
	}
	if _, err := os.Stat(worker); err != nil {
		t.Errorf("the worktree folder is gone: %v", err)
	}
	if out, err := exec.Command("git", "-C", e.a.Path, "branch", "--list", "worktree-agent-abc123").Output(); err != nil || !strings.Contains(string(out), "worktree-agent-abc123") {
		t.Errorf("the branch is gone: %q %v", out, err)
	}
	// It sits under This project's heading, after "nothing running".
	if rows[0] != "## "+e.a.Name {
		t.Errorf("first row = %q", rows[0])
	}

	touch("two.txt")
	e.poll(t) // poll 2 does not read them
	if !contains(rowNames(e.m), wantRow("1 changed file")) {
		t.Errorf("the second poll re-read the worktrees: %q", rowNames(e.m))
	}
	e.poll(t) // poll 3 does
	if !contains(rowNames(e.m), wantRow("2 changed files")) {
		t.Errorf("the third poll did not re-read the worktrees: %q", rowNames(e.m))
	}

	// The cursor can rest on one (R reviews its branch), but it offers no
	// other action: enter only points at R.
	goView(e.m, common.ViewAgents)
	landed := false
	for i := 0; i < 12 && !landed; i++ {
		press(e.m, "j")
		if row, ok := e.m.agents.CursorRow(); ok && strings.Contains(row.Name, "worker worktree") {
			landed = true
			press(e.m, "enter")
			if !strings.Contains(e.m.notice, ":review reviews") {
				t.Errorf("enter on a worker worktree said %q", e.m.notice)
			}
		}
	}
	if !landed {
		t.Fatal("the cursor never landed on the worker worktree")
	}
}

func TestWorktreeBranchComesFromTheWorktreesOwnFiles(t *testing.T) {
	dir := t.TempDir()
	worker := filepath.Join(dir, "agent-1")
	gitdir := filepath.Join(dir, "gitdirs", "agent-1")
	for _, d := range []string{worker, gitdir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write := func(path, text string) {
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(worker, ".git"), "gitdir: "+gitdir+"\n")
	write(filepath.Join(gitdir, "HEAD"), "ref: refs/heads/feature/the-branch\n")
	if got := agentsview.WorktreeBranch(worker); got != "feature/the-branch" {
		t.Errorf("branch = %q", got)
	}
	write(filepath.Join(gitdir, "HEAD"), "0123456789abcdef\n") // detached HEAD
	if got := agentsview.WorktreeBranch(worker); got != "agent-1" {
		t.Errorf("detached HEAD gave %q, want the folder name", got)
	}
	if got := agentsview.WorktreeBranch(filepath.Join(dir, "missing")); got != "missing" {
		t.Errorf("missing folder gave %q", got)
	}
}

// ---- helpers ----

// rowTag is the tag of the Agents row with this name.
func rowTag(m *Model, name string) string {
	for _, r := range m.agents.AgentRows() {
		if r.Name == name {
			return r.Tag
		}
	}
	return "<no such row>"
}

func TestWorktreesCommandTogglesTheListAndNeverDeletesAnything(t *testing.T) {
	e := newDeskEnv(t)
	dir := filepath.Join(e.a.Path, ".claude", "worktrees", "agent-zzz")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	e.listing()
	e.poll(t)
	e.m.agents.Inner().Worktrees = map[string][]agentsview.WorkerWorktree{e.a.ID: {{Dir: dir, Branch: "feat", Changed: 3, Known: true}}}
	goView(e.m, common.ViewAgents)
	if contains(rowNames(e.m), "worker worktree: feat | 3 changed files") {
		t.Fatal("hidden by default")
	}
	command(e.m, "worktrees")
	if !contains(rowNames(e.m), "worker worktree: feat | 3 changed files") {
		t.Fatalf("rows = %q", rowNames(e.m))
	}
	command(e.m, "worktrees")
	if contains(rowNames(e.m), "worker worktree: feat | 3 changed files") {
		t.Error("the second :worktrees should hide them again")
	}
	if _, err := os.Stat(dir); err != nil {
		t.Errorf("the folder was touched: %v", err)
	}
}
