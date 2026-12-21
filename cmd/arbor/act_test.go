package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/machines"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

type fakeActOps struct {
	agents    []actAgent
	listErr   error
	lockErr   error
	locked    int
	released  int
	screen    string
	replyErr  error
	cut       bool
	replies   []string
	answers   []int
	targets   []tmuxdesk.Target
	programs  []string
	closed    bool
	closes    []string
	closeDone bool
	closeSaid string
}

func (f *fakeActOps) Agents(context.Context) ([]actAgent, error) { return f.agents, f.listErr }
func (f *fakeActOps) Lock(context.Context) (func(), error) {
	if f.lockErr != nil {
		return nil, f.lockErr
	}
	f.locked++
	return func() { f.released++ }, nil
}
func (f *fakeActOps) Reply(_ context.Context, t tmuxdesk.Target, program, text string) (bool, error) {
	f.targets, f.programs = append(f.targets, t), append(f.programs, program)
	if f.replyErr != nil {
		return false, f.replyErr
	}
	f.replies = append(f.replies, text)
	return f.cut, nil
}
func (f *fakeActOps) Screen(context.Context, string) (string, error) { return f.screen, nil }
func (f *fakeActOps) Answer(_ context.Context, t tmuxdesk.Target, p tmuxdesk.Prompt, n int) (string, error) {
	f.targets = append(f.targets, t)
	f.answers = append(f.answers, n)
	return p.ShortLabel(n), nil
}
func (f *fakeActOps) Release() { f.closed = true }
func (f *fakeActOps) CloseAgent(_ context.Context, pane, id, name string) (bool, string) {
	f.closes = append(f.closes, pane+" "+id+" "+name)
	return f.closeDone, f.closeSaid
}

func alphaOps() *fakeActOps {
	return &fakeActOps{agents: []actAgent{
		{Row: machines.Row{ID: "head:p1", Heading: true, Name: "proj"}, Why: "that row is not an agent of its own; act on its lead"},
		{Row: machines.Row{ID: "claude:a", Pane: "%7", Name: "alpha"}, Target: tmuxdesk.Target{PaneID: "%7", Session: "alpha", PID: 4321}, Program: tmuxdesk.ProgramClaude},
		{Row: machines.Row{ID: "opencode:o", Pane: "%8", Name: "oc"}, Why: "Arbor can't tell when to type into OpenCode yet"},
	}}
}

func runActLine(t *testing.T, ops actOps, req machines.ActRequest) machines.ActResult {
	t.Helper()
	var in, out, errOut bytes.Buffer
	if err := machines.EncodeRequest(&in, req); err != nil {
		t.Fatal(err)
	}
	code := runAct(nil, &in, &out, &errOut, func(string) (actOps, error) { return ops, nil })
	if code != 0 {
		t.Fatalf("exit %d, stderr %q", code, errOut.String())
	}
	r, err := machines.DecodeResult(out.Bytes())
	if err != nil {
		t.Fatalf("the answer %q: %v", out.String(), err)
	}
	return r
}

const nastyText = "it's \"done\"; $(touch /tmp/arbor-act-x) `id` && rm -rf ~ | cat\nsecond line\twith a tab \\ end é"

func TestActReplyTypesTheExactTextIntoTheNamedAgent(t *testing.T) {
	ops := alphaOps()
	r := runActLine(t, ops, machines.ActRequest{Version: machines.ActVersion, Act: machines.ActReply, ID: "claude:a", Pane: "%7", Text: nastyText})
	if !r.Done || r.Said != "sent to alpha" {
		t.Fatalf("the answer: %+v", r)
	}
	if len(ops.replies) != 1 || ops.replies[0] != nastyText {
		t.Fatalf("typed %q, want %q", ops.replies, nastyText)
	}
	if ops.targets[0] != (tmuxdesk.Target{PaneID: "%7", Session: "alpha", PID: 4321}) || ops.programs[0] != tmuxdesk.ProgramClaude {
		t.Fatalf("typed into %+v as %q", ops.targets[0], ops.programs[0])
	}
	if ops.locked != 1 || ops.released != 1 || !ops.closed {
		t.Fatalf("lock taken %d, released %d, closed %v", ops.locked, ops.released, ops.closed)
	}
}

func TestActRefusesWhatIsNotItsAgent(t *testing.T) {
	cases := []struct {
		name, id, pane, want string
	}{
		{"a pane with no agent", "claude:a", "%99", "pane %99 is not one of the agents there"},
		{"another agent in the pane", "claude:b", "%7", "the agent in pane %7 is not the one you picked any more; look again"},
		{"a program Arbor does not type into", "opencode:o", "%8", "Arbor can't tell when to type into OpenCode yet"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ops := alphaOps()
			r := runActLine(t, ops, machines.ActRequest{Version: machines.ActVersion, Act: machines.ActReply, ID: c.id, Pane: c.pane, Text: "hello"})
			if r.Done || r.Said != c.want {
				t.Fatalf("the answer %+v, want a refusal %q", r, c.want)
			}
			if len(ops.replies)+len(ops.targets) != 0 || ops.locked != 0 {
				t.Fatalf("something was typed: %q %+v, lock %d", ops.replies, ops.targets, ops.locked)
			}
		})
	}
}

func TestActSaysWhyTheFarSideRefusedTheReply(t *testing.T) {
	ops := alphaOps()
	ops.replyErr = tmuxdesk.ErrBoxNotEmpty
	r := runActLine(t, ops, machines.ActRequest{Version: machines.ActVersion, Act: machines.ActReply, ID: "claude:a", Pane: "%7", Text: "hello"})
	if r.Done || r.Said != "nothing sent to alpha: "+tmuxdesk.ErrBoxNotEmpty.Error() {
		t.Fatalf("the answer %+v", r)
	}
	ops = alphaOps()
	ops.lockErr = errors.Join(errors.New("busy"))
	r = runActLine(t, ops, machines.ActRequest{Version: machines.ActVersion, Act: machines.ActReply, ID: "claude:a", Pane: "%7", Text: "hello"})
	if r.Done || !strings.HasPrefix(r.Said, "could not take the typing lock") || len(ops.replies) != 0 {
		t.Fatalf("the answer %+v, typed %q", r, ops.replies)
	}
	ops = alphaOps()
	ops.cut = true
	r = runActLine(t, ops, machines.ActRequest{Version: machines.ActVersion, Act: machines.ActReply, ID: "claude:a", Pane: "%7", Text: "hello"})
	if !r.Done || r.Said != "sent to alpha (cut to fit)" {
		t.Fatalf("the answer %+v", r)
	}
}

func TestActTypingLockBusyIsSaidPlainly(t *testing.T) {
	home := t.TempDir()
	ws := workspace.Open(home)
	held, err := ws.TypingLock(0)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Release()
	_, err = ws.TypingLockCtx(context.Background(), 0)
	if err == nil {
		t.Fatal("a second typing lock was taken")
	}
	if got := lockFailure(err); got != "another Arbor window there is typing into an agent; try again in a moment" {
		t.Fatalf("the busy lock says %q", got)
	}
}

func permissionScreen(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("../../internal/tmuxdesk/testdata/claude-2.1.323-permission.txt")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestActLooksAtTheQuestionAndAnswersOnlyThatOne(t *testing.T) {
	ops := alphaOps()
	ops.screen = permissionScreen(t)
	want := tmuxdesk.ParsePrompt(ops.screen)
	if !want.Answerable() {
		t.Fatal("the sample screen holds no question")
	}
	look := runActLine(t, ops, machines.ActRequest{Version: machines.ActVersion, Act: machines.ActPrompt, ID: "claude:a", Pane: "%7"})
	if !look.Done || look.Block != want.Block || len(look.Options) != len(want.Options) || len(look.Above) == 0 {
		t.Fatalf("the look: %+v", look)
	}
	if ops.locked != 0 || len(ops.answers) != 0 {
		t.Fatal("a look typed something or took the lock")
	}

	stale := runActLine(t, ops, machines.ActRequest{Version: machines.ActVersion, Act: machines.ActAnswer, ID: "claude:a", Pane: "%7", Choice: 1, Block: look.Block + "x"})
	if stale.Done || stale.Said != "the question on alpha's screen changed; look again" || len(ops.answers) != 0 {
		t.Fatalf("an answer to another question: %+v, pressed %v", stale, ops.answers)
	}
	none := runActLine(t, ops, machines.ActRequest{Version: machines.ActVersion, Act: machines.ActAnswer, ID: "claude:a", Pane: "%7", Choice: 9, Block: look.Block})
	if none.Done || none.Said != "the question has no option 9" || len(ops.answers) != 0 {
		t.Fatalf("option 9: %+v, pressed %v", none, ops.answers)
	}
	n := look.Options[0].Number
	done := runActLine(t, ops, machines.ActRequest{Version: machines.ActVersion, Act: machines.ActAnswer, ID: "claude:a", Pane: "%7", Choice: n, Block: look.Block})
	if !done.Done || done.Said != "answered alpha: "+want.ShortLabel(n) || len(ops.answers) != 1 || ops.answers[0] != n {
		t.Fatalf("the answer: %+v, pressed %v", done, ops.answers)
	}
	if ops.targets[0].PaneID != "%7" || ops.released != ops.locked {
		t.Fatalf("answered %+v; lock %d released %d", ops.targets[0], ops.locked, ops.released)
	}

	ops.screen = "just a shell prompt\n$ "
	quiet := runActLine(t, ops, machines.ActRequest{Version: machines.ActVersion, Act: machines.ActPrompt, ID: "claude:a", Pane: "%7"})
	if quiet.Done || quiet.Said != "alpha is not asking a numbered question" {
		t.Fatalf("no question: %+v", quiet)
	}
}

func TestActAnswersABadRequestWithARefusal(t *testing.T) {
	for _, in := range []string{"", "not json\n", "{\"arbor_act\":1,\"act\":\"reply\",\"id\":\"claude:a\",\"pane\":\"7; rm -rf ~\",\"text\":\"x\"}\n",
		"{\"arbor_act\":2,\"act\":\"reply\",\"id\":\"claude:a\",\"pane\":\"%7\",\"text\":\"x\"}\n"} {
		ops := alphaOps()
		var out, errOut bytes.Buffer
		opened := false
		code := runAct(nil, strings.NewReader(in), &out, &errOut, func(string) (actOps, error) { opened = true; return ops, nil })
		r, err := machines.DecodeResult(out.Bytes())
		if code != 0 || err != nil || r.Done || !strings.HasPrefix(r.Said, "could not read the request") {
			t.Errorf("%q: exit %d, answer %+v (%v)", in, code, r, err)
		}
		if opened {
			t.Errorf("%q: the agents were listed for a bad request", in)
		}
	}
	var out, errOut bytes.Buffer
	if code := runAct([]string{"extra"}, strings.NewReader(""), &out, &errOut, nil); code != 2 {
		t.Fatalf("an extra argument: exit %d", code)
	}
}

func TestActTargetFollowsTheProgramRules(t *testing.T) {
	claude := agentsview.HeadlessRow{Row: agentsview.Row{Key: "claude:a", Runtime: "claude", TmuxName: "alpha", Session: &claudecode.Session{ID: "a", PID: 4321}}}
	if tg, program, why := actTarget(claude, "%7"); why != "" || program != tmuxdesk.ProgramClaude || tg != (tmuxdesk.Target{PaneID: "%7", Session: "alpha", PID: 4321}) {
		t.Fatalf("claude: %+v %q %q", tg, program, why)
	}
	codex := agentsview.HeadlessRow{Row: agentsview.Row{Key: "codex:c", Runtime: "codex", TmuxName: "cx"}}
	if tg, program, why := actTarget(codex, "%9"); why != "" || program != tmuxdesk.ProgramCodex || tg != (tmuxdesk.Target{PaneID: "%9", Session: "cx"}) {
		t.Fatalf("codex: %+v %q %q", tg, program, why)
	}
	refused := map[string]agentsview.HeadlessRow{
		"heading":    {Row: agentsview.Row{Head: true, Runtime: "claude"}},
		"worker":     {Row: agentsview.Row{Key: "worker:a/w", Worker: true, Runtime: "claude", TmuxName: "alpha", Session: &claudecode.Session{PID: 4321}}},
		"workers":    {Row: agentsview.Row{WorkersGroup: true}},
		"recent":     {Row: agentsview.Row{Key: "rec", Runtime: "claude", ProjectID: agentsview.RecentKey, TmuxName: "alpha", Session: &claudecode.Session{PID: 4321}}},
		"paused":     {Row: agentsview.Row{Key: "node:1", NodeID: "1", RecordRuntime: "claude", Runtime: "claude"}},
		"terminal":   {Row: agentsview.Row{Key: "claude:t", Runtime: "claude", Session: &claudecode.Session{PID: 4321}}},
		"no process": {Row: agentsview.Row{Key: "claude:g", Runtime: "claude", TmuxName: "g", Session: &claudecode.Session{}}},
		"opencode":   {Row: agentsview.Row{Key: "opencode:o", Runtime: "opencode", TmuxName: "o"}},
	}
	for name, r := range refused {
		if tg, program, why := actTarget(r, "%7"); why == "" || tg != (tmuxdesk.Target{}) || program != "" {
			t.Errorf("%s: %+v %q %q, want a refusal", name, tg, program, why)
		}
	}
	if _, _, why := actTarget(claude, "7"); why == "" {
		t.Error("a pane that is not a pane id was taken")
	}
}
