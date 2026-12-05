package agentsview

import (
	"context"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/ui"
)

// The owner's extra flags (agents_flags.go): typed on the picker's Command
// line, saved on the agent's record, and given again at every start again.

func typeInto(s *State, text string) {
	s.HandlePickerKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(text)})
}

// onCommandLine moves the picker's cursor to the Command line and presses Enter.
func onCommandLine(t *testing.T, s *State) {
	t.Helper()
	p := s.agents.Picker
	for i, c := range p.Choices {
		if c.Kind == choiceFlags {
			p.Cursor = i
			press(s, "enter")
			return
		}
	}
	t.Fatal("no Command line in the picker")
}

func TestThePickerCommandLineTakesExtraFlagsAndStartsWithThem(t *testing.T) {
	s, h := pickerRig(t)
	p := s.agents.Picker
	if view := s.pickerView(); !strings.Contains(strings.Join(commandRows(view.Choices), "\n"), "claude --model") {
		t.Errorf("the Command line does not show the command: %+v", view.Choices)
	}
	onCommandLine(t, s)
	if p.Menu == nil || !p.Menu.typing {
		t.Fatalf("Enter on the Command line opened no text box (notice %q)", h.notice)
	}
	typeInto(s, "--add-dir ~/data --verbose")
	press(s, "enter")
	if p.Menu != nil {
		t.Fatalf("the box stayed open: %q", p.Menu.note)
	}
	want := []string{"--add-dir", h.home + "/data", "--verbose"}
	opts, problem := s.AgentOptions(p.Choices[0], "n1")
	if problem != "" || !slices.Equal(opts.ExtraFlags, want) {
		t.Fatalf("options flags = %q (%q), want %q", opts.ExtraFlags, problem, want)
	}
	if view := s.pickerView(); !strings.Contains(strings.Join(commandRows(view.Choices), "\n"), "--verbose") {
		t.Errorf("the extra flags are not drawn on the Command line: %+v", view.Choices)
	}
	// the started message carries them, for the agent's record
	if got := (AgentStartedMsg{}).withRole("", opts).Flags; got != tmuxdesk.JoinFlags(want) {
		t.Errorf("started message flags = %q", got)
	}
	s.HandleAgentStarted(AgentStartedMsg{Name: "n1", Flags: "--verbose", Program: tmuxdesk.ProgramClaude})
	if got := s.agents.Started["n1"].Flags; got != "--verbose" {
		t.Errorf("the start record has flags %q", got)
	}
}

func TestThePickerRefusesAFlagArborControlsAndSaysWhich(t *testing.T) {
	s, _ := pickerRig(t)
	p := s.agents.Picker
	onCommandLine(t, s)
	typeInto(s, "--verbose --resume abc")
	press(s, "enter")
	if p.Menu == nil || !strings.Contains(p.Menu.note, "--resume") || !strings.Contains(p.Menu.note, "conversation") {
		t.Fatalf("no plain refusal: menu %+v", p.Menu)
	}
	if p.Flags != "" {
		t.Errorf("a refused text was kept: %q", p.Flags)
	}
	press(s, "esc")
	if p.Menu != nil || p.Flags != "" {
		t.Errorf("Esc kept something: menu %v flags %q", p.Menu, p.Flags)
	}
}

func TestExtraFlagsAreRefusedForACodexIdentity(t *testing.T) {
	s, h := pickerRig(t)
	c := s.agents.Picker.Choices[0]
	c.Flags = "--verbose"
	h.resolved = tmuxdesk.StartOptions{Program: tmuxdesk.ProgramCodex}
	c.Kind, c.Role.Name = choiceRole, "codex-role"
	if _, problem := s.AgentOptions(c, "n"); !strings.Contains(problem, "Claude Code") {
		t.Errorf("a Codex start with extra flags: %q", problem)
	}
}

// A record with flags: every way to start the agent again gives them, in its
// start options; one without the field starts as before.
func TestEveryStartAgainGivesTheSavedExtraFlags(t *testing.T) {
	saved := "--add-dir '/a b' --verbose"
	want := []string{"--add-dir", "/a b", "--verbose"}
	for way, start := range map[string]func(r *roleRig) tmuxdesk.StartOptions{
		"resume (w, :restart)": func(r *roleRig) tmuxdesk.StartOptions { return r.resume(t, "boss") },
		"close": func(r *roleRig) tmuxdesk.StartOptions {
			if _, err := r.s.StartFresh(context.Background(), r.alpha.Path, "boss", false); err != nil {
				t.Fatal(err)
			}
			return r.opts[len(r.opts)-1]
		},
		"restore (R)": func(r *roleRig) tmuxdesk.StartOptions {
			if _, err := r.s.RestoreAgent(context.Background(), RestoreSpec{ID: "conv", Dir: r.alpha.Path, Name: "boss", Flags: saved}); err != nil {
				t.Fatal(err)
			}
			return r.restored[len(r.restored)-1]
		},
	} {
		r := newRoleRig(t)
		r.recordNode(t, "boss", "", "", "") // a plain agent: no identity at all
		for _, n := range r.h.tree.State().Nodes {
			if n.Process.TmuxSession == "boss" {
				n.AgentFlags = saved
			}
		}
		r.s.syncRoles()
		o := start(r)
		if !slices.Equal(o.ExtraFlags, want) {
			t.Errorf("%s: flags = %q, want %q", way, o.ExtraFlags, want)
		}
	}
	// an old record, with no such field
	r := newRoleRig(t)
	r.recordNode(t, "boss", "", "", "")
	if o := r.resume(t, "boss"); len(o.ExtraFlags) != 0 {
		t.Errorf("an old record got flags %q", o.ExtraFlags)
	}
	// a saved text Arbor refuses now is left out, and the owner told
	r = newRoleRig(t)
	r.recordNode(t, "boss", "", "", "")
	for _, n := range r.h.tree.State().Nodes {
		if n.Process.TmuxSession == "boss" {
			n.AgentFlags = "--resume x"
		}
	}
	r.s.syncRoles()
	if o := r.resume(t, "boss"); len(o.ExtraFlags) != 0 {
		t.Errorf("a refused saved text was given: %q", o.ExtraFlags)
	}
	if r.s.roles.note == "" {
		t.Error("the owner was not told the flags were left out")
	}
}

func TestTheDetailsShowTheExtraFlags(t *testing.T) {
	m := &State{}
	m.agents.Started = map[string]StartedAgent{"a": {Flags: "--verbose"}}
	if got := m.extraFlagsOf("", "a"); got != "--verbose" {
		t.Errorf("from the start record: %q", got)
	}
	m.roles.by = map[string]roleRecord{"b": {Flags: "--debug", Project: "p1"}}
	if got := m.extraFlagsOf("p1", "b"); got != "--debug" {
		t.Errorf("from the saved record: %q", got)
	}
	if got := m.extraFlagsOf("p1", "c"); got != "" {
		t.Errorf("for an agent with none: %q", got)
	}
	// the same session name in another project is another agent
	if got := m.extraFlagsOf("p2", "b"); got != "" {
		t.Errorf("another project's agent shows %q", got)
	}
	m.agents.Started["a"] = StartedAgent{Flags: "--verbose", ProjectID: "p1"}
	if got := m.extraFlagsOf("p2", "a"); got != "" {
		t.Errorf("another project's start record shows %q", got)
	}
}

func commandRows(cs []ui.PickerChoice) []string {
	var out []string
	for _, c := range cs {
		if c.Name == "Command" {
			out = append(out, c.Name+" "+c.Detail+" "+c.Tail)
		}
	}
	return out
}

var _ = tree.RootID

// ---- flags the owner typed that Arbor's own launch check must not refuse ----

const ownerFlagsText = "--debug api --mcp-config /x/mcp.json --allowedTools Bash"

func ownerFlags(t *testing.T) []string {
	t.Helper()
	words, err := tmuxdesk.ParseExtraFlags(ownerFlagsText, "")
	if err != nil {
		t.Fatal(err)
	}
	return words
}

// A stale record follows the new process of its agent although the process
// runs with flags ParseLaunch has never heard of: the node's own saved flags
// are taken out before the check. Without them saved, such a process is refused.
func TestAStaleRecordFollowsAProcessWithTheOwnersFlags(t *testing.T) {
	r := newStaleRig(t)
	r.argv[900] = append(r.argv[900][:len(r.argv[900])-2:len(r.argv[900])-2], append(ownerFlags(t), "--resume", "conv")...)
	if _, ok := r.find(); ok {
		t.Fatal("a process with unknown flags was taken though the node saved none")
	}
	r.node.Flags = tmuxdesk.JoinFlags(ownerFlags(t))
	r.in.tried = map[string]time.Time{} // the refusal is remembered between polls
	if _, ok := r.find(); !ok {
		t.Error("the node's saved flags were not taken out before the check")
	}
}

// After a restart an agent is recognised by its marks, flags and all: the
// session's @arbor-flags option says which words are the owner's, and the
// record the recognition writes keeps them for the next start.
func TestARecognisedAgentWithTheOwnersFlagsKeepsThem(t *testing.T) {
	flags := ownerFlags(t)
	build := func(t *testing.T, option string) *pollRig {
		r := newPollRig(t)
		r.specialist(t, func(a *pollAgent) { a.args = append(slices.Clone(a.args), flags...); a.flags = option })
		r.poll(t)
		return r
	}
	r := build(t, "")
	if w := r.s.whoIs(sessionOf(t, r.s, "term-r")); w.origin == tracking.ByMarks {
		t.Fatal("recognised with unknown flags and no option naming them")
	}
	r = build(t, tmuxdesk.EncodeFlagsOption("api-reviewer", flags))
	rec, ok := r.s.agents.Recognised["term-r"]
	if !ok || rec.Flags != tmuxdesk.JoinFlags(flags) {
		t.Fatalf("recognised = %+v (ok %v)", rec, ok)
	}
	r.h.project = r.api
	found := false
	for _, e := range r.s.TreeEntries() {
		if e.ID == "term-r" {
			found = true
			if e.StartedFlags != tmuxdesk.JoinFlags(flags) {
				t.Errorf("the tree entry carries flags %q, so the node record would lose them", e.StartedFlags)
			}
		}
	}
	if !found {
		t.Error("no tree entry for the recognised agent")
	}
}

// The saved flags are taken out only where Arbor puts them (last, or last before
// --resume ID): the same words earlier in the command line stay and are checked.
func TestParseLaunchWithoutTakesTheFlagsOutOnlyWhereArborPutsThem(t *testing.T) {
	flags := "--append-system-prompt-file /x/other.md"
	// a prompt file hidden among Arbor's own flags is not the owner's flags
	hidden := []string{"claude", "--append-system-prompt-file", "/x/other.md", "--name", "a", "--verbose"}
	if _, why := ParseLaunchWithout(hidden, "--verbose"); why != "" {
		t.Errorf("flags last were not taken out: %q", why)
	}
	early := []string{"claude", "--debug", "api", "--name", "a", "--debug", "api"}
	if _, why := ParseLaunchWithout(early, "--debug api"); why == "" {
		t.Error("an early copy of the words was taken out with the last one")
	}
	l, why := ParseLaunchWithout([]string{"claude", "--model", "opus", "--debug", "api", "--resume", "conv"}, "--debug api")
	if why != "" || l.Model != "opus" {
		t.Errorf("before --resume: %+v %q", l, why)
	}
	if _, why := ParseLaunchWithout([]string{"claude", "--debug", "api", "--model", "opus"}, "--debug api"); why == "" {
		t.Error("the words in the middle were taken out")
	}
	_ = flags
}

// Regression: a bare word among the flags would be claude's first
// message ("kill-server" started an investigation). The picker refuses it and says why.
func TestThePickerRefusesABareWordThatWouldBeTheFirstMessage(t *testing.T) {
	s, _ := pickerRig(t)
	p := s.agents.Picker
	onCommandLine(t, s)
	typeInto(s, "--debug 'hooks;' kill-server")
	press(s, "enter")
	if p.Menu == nil || !strings.Contains(p.Menu.note, "kill-server isn't a flag") || !strings.Contains(p.Menu.note, "first message") || p.Flags != "" {
		t.Fatalf("not refused: menu %+v flags %q", p.Menu, p.Flags)
	}
}
