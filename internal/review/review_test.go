package review

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/llm"
	"github.com/michaelnkr808/arbor/internal/testkit"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// fakeHost is a Host that records what the review asked of it.
type fakeHost struct {
	ws       *workspace.Workspace
	notice   string
	logged   []string
	logErr   error
	nextID   int
	deps     Deps
	provider llm.Provider
	setting  string            // the model chosen in Settings, for every provider
	settings map[string]string // when set: the model chosen in Settings, per provider (wins over setting)
	efforts  []string          // the effort of each provider built
	models   []string          // the model of each provider built
	provErr  error             // what NewProvider fails with, nil for none
	width    int
	height   int
	catalog  []string
	claims   int
}

func newHost() *fakeHost { return &fakeHost{width: 60, height: 10} }

func (h *fakeHost) Notice(text string)              { h.notice = text }
func (h *fakeHost) LogEvent(text string) error      { h.logged = append(h.logged, text); return h.logErr }
func (h *fakeHost) Workspace() *workspace.Workspace { return h.ws }
func (h *fakeHost) PaneSize() (int, int)            { return h.width, h.height }
func (h *fakeHost) Spinner() string                 { return " * " }
func (h *fakeHost) UserHome() string                { return "/home/x" }
func (h *fakeHost) EditorSetting() string           { return "" }
func (h *fakeHost) NextID() int                     { h.nextID++; return h.nextID }
func (h *fakeHost) Deps() Deps                      { return h.deps }
func (h *fakeHost) ModelSetting(provider string) string {
	if h.settings != nil {
		return h.settings[provider]
	}
	return h.setting
}
func (h *fakeHost) CodexModels() []string { return h.catalog }
func (h *fakeHost) ClaimCodexModels() bool {
	h.claims++
	return h.claims == 1
}
func (h *fakeHost) SetCodexModels(names []string) { h.catalog = names }
func (h *fakeHost) ReleaseCodexModels()           { h.claims = 0 }
func (h *fakeHost) ClaudeMissing() error          { return errors.New("no claude") }
func (h *fakeHost) CodexMissing() error           { return errors.New("no codex") }
func (h *fakeHost) NewProvider(_, model, effort string) (llm.Provider, error) {
	if h.provErr != nil {
		return nil, h.provErr
	}
	h.models = append(h.models, model)
	h.efforts = append(h.efforts, effort)
	return h.provider, nil
}

// quick is a review role on Claude Code, which runs through the provider.
var quick = workspace.Role{Name: "Quick", Kind: workspace.RoleReview, Backend: workspace.BackendClaudeCode}

func key(s string) tea.KeyMsg {
	switch s {
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "left":
		return tea.KeyMsg{Type: tea.KeyLeft}
	case "right":
		return tea.KeyMsg{Type: tea.KeyRight}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
}

func tabKey() tea.KeyMsg { return tea.KeyMsg{Type: tea.KeyTab} }

// run executes a command and returns its message.
func run(t *testing.T, cmd tea.Cmd) tea.Msg {
	t.Helper()
	if cmd == nil {
		t.Fatal("expected a command")
	}
	return cmd()
}

// runningReview starts a headless review of a real repository and returns the
// state (running) and the finished message.
func runningReview(t *testing.T, h *fakeHost) (*State, DoneMsg) {
	t.Helper()
	repo := newReviewRepo(t)
	h.provider = &testkit.FakeProvider{Chunks: []string{"- bug at f.txt:2"}}
	rv := &State{Phase: Picking, Target: Target{Dir: repo, Branch: "feature", Base: "main"}, Roles: []workspace.Role{quick}}
	cmd, closed := rv.HandleKey(h, key("enter"))
	if closed || rv.Phase != Running || rv.ID != 1 {
		t.Fatalf("enter did not start the review: phase %v id %d closed %v", rv.Phase, rv.ID, closed)
	}
	done, ok := run(t, cmd).(DoneMsg)
	if !ok {
		t.Fatal("the review did not finish with a DoneMsg")
	}
	return rv, done
}

func TestTargetErrorAndNoRolesAreNoticesAndOpenNoPicker(t *testing.T) {
	h := newHost()
	rv, _ := HandleTarget(h, nil, TargetMsg{Err: errors.New("it is on main itself")})
	if rv != nil || !strings.HasPrefix(h.notice, "Can't review: it is on main") {
		t.Errorf("error: state %v, notice %q", rv, h.notice)
	}
	h.ws = workspace.Open(t.TempDir()) // an Arbor home with no review roles
	rv, _ = HandleTarget(h, nil, TargetMsg{Target: Target{Branch: "feature", Base: "main"}})
	if rv != nil || !strings.Contains(h.notice, "No review identities") {
		t.Errorf("no roles: state %v, notice %q", rv, h.notice)
	}
	open := &State{Phase: Picking}
	if got, _ := HandleTarget(h, open, TargetMsg{}); got != open {
		t.Error("an answer arriving while a review is open replaced it")
	}
}

func TestPickerMovesStaysInsideTheListAndEscapeCloses(t *testing.T) {
	h := newHost()
	rv := &State{Phase: Picking, Roles: []workspace.Role{quick, quick, quick}}
	for _, k := range []string{"j", "j", "j", "j"} {
		rv.HandleKey(h, key(k))
	}
	if rv.Cursor != 2 {
		t.Errorf("cursor %d after four downs on three rows", rv.Cursor)
	}
	rv.HandleKey(h, key("k"))
	if rv.Cursor != 1 {
		t.Errorf("cursor %d after one up", rv.Cursor)
	}
	if _, closed := rv.HandleKey(h, key("esc")); !closed {
		t.Error("esc did not close the picker")
	}
}

func TestARefusedRoleKeepsThePickerOpenWithItsReason(t *testing.T) {
	h := newHost()
	zed := workspace.Role{Name: "Zed", Kind: workspace.RoleReview, Backend: "nowhere"}
	rv := &State{Phase: Picking, Roles: []workspace.Role{zed}}
	cmd, closed := rv.HandleKey(h, key("enter"))
	if cmd != nil || closed || rv.Phase != Picking || !strings.Contains(h.notice, "backend can't do this") {
		t.Errorf("cmd %v closed %v phase %v notice %q", cmd != nil, closed, rv.Phase, h.notice)
	}
	if h.nextID != 0 {
		t.Error("a refused role used up a review id")
	}
}

func TestAFinishedReviewShowsFindingsAndLogsNamesOnly(t *testing.T) {
	h := newHost()
	rv, done := runningReview(t, h)
	rv.HandleDone(h, done)
	if rv.Phase != Shown || rv.Findings != "- bug at f.txt:2" || h.notice != "Review finished" {
		t.Errorf("phase %v, findings %q, notice %q", rv.Phase, rv.Findings, h.notice)
	}
	if len(h.logged) != 1 || strings.Contains(h.logged[0], "f.txt") || !strings.Contains(h.logged[0], "Quick") {
		t.Errorf("log lines %q", h.logged)
	}
}

func TestALateAnswerForAnotherReviewIsDropped(t *testing.T) {
	h := newHost()
	rv, done := runningReview(t, h)
	done.ID = 99
	rv.HandleDone(h, done)
	if rv.Phase != Running {
		t.Errorf("a stale answer finished the review: phase %v", rv.Phase)
	}
	var none *State
	if cmd := none.HandleDone(h, done); cmd != nil { // nil is "no review open"
		t.Error("a nil review handled a message")
	}
}

func TestAFailedAndAnEmptyReviewAreShownInPlainWords(t *testing.T) {
	h := newHost()
	rv, _ := runningReview(t, h)
	rv.HandleDone(h, DoneMsg{ID: rv.ID, Err: errors.New("boom")})
	if rv.Problem != "boom" || rv.Phase != Shown {
		t.Errorf("problem %q phase %v", rv.Problem, rv.Phase)
	}
	rv2, _ := runningReview(t, newHost())
	rv2.HandleDone(h, DoneMsg{ID: rv2.ID, Text: "  \n"})
	if !rv2.Empty || !strings.Contains(rv2.Findings, "no findings") {
		t.Errorf("empty %v findings %q", rv2.Empty, rv2.Findings)
	}
}

func TestALogFailureIsNotedOnTheReview(t *testing.T) {
	h := newHost()
	rv, done := runningReview(t, h)
	h.logErr = errors.New("disk full")
	rv.HandleDone(h, done)
	if !strings.Contains(rv.Note, "writing the log failed") {
		t.Errorf("note %q", rv.Note)
	}
}

func TestXCancelsARunningReviewAndEscapeToo(t *testing.T) {
	for _, k := range []string{"x", "esc", "q"} {
		h := newHost()
		rv, _ := runningReview(t, h)
		if _, closed := rv.HandleKey(h, key(k)); !closed || h.notice != "Review cancelled" {
			t.Errorf("%s: closed %v notice %q", k, closed, h.notice)
		}
		if rv.Cancel == nil {
			t.Errorf("%s: no cancel func to call", k)
		}
	}
}

func TestFindingsPageAndScrollStayInside(t *testing.T) {
	h := newHost()
	h.height = 8
	lines := make([]string, 40)
	for i := range lines {
		lines[i] = "finding line"
	}
	rv := &State{Phase: Shown, Findings: strings.Join(lines, "\n")}
	rv.HandleKey(h, key("G"))
	bottom := rv.Scroll
	if bottom == 0 {
		t.Fatal("G did not scroll")
	}
	rv.HandleKey(h, key("j"))
	if rv.Scroll != bottom {
		t.Errorf("scrolled past the end: %d > %d", rv.Scroll, bottom)
	}
	rv.HandleKey(h, key("g"))
	rv.HandleKey(h, key(" "))
	if rv.Scroll <= 0 || rv.Scroll >= bottom {
		t.Errorf("a page down moved to %d (bottom %d)", rv.Scroll, bottom)
	}
	rv.HandleKey(h, key("k"))
	rv.ScrollBy(h, -1000)
	if rv.Scroll != 0 {
		t.Errorf("scrolled above the top: %d", rv.Scroll)
	}
	if _, closed := rv.HandleKey(h, key("q")); !closed {
		t.Error("q did not close the findings")
	}
}

// fakeGh writes a gh that logs its arguments and says what the test wants.
func fakeGh(t *testing.T, view string) (bin, log string) {
	t.Helper()
	dir := t.TempDir()
	bin, log = filepath.Join(dir, "gh"), filepath.Join(dir, "calls")
	script := "#!/bin/sh\necho \"$*\" >> " + log + "\nif [ \"$1 $2\" = \"pr view\" ]; then echo '" + view + "'; fi\nexit 0\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin, log
}

func TestPostingAsksFirstAndPostsOnlyAfterY(t *testing.T) {
	h := newHost()
	var log string
	h.deps.GH, log = fakeGh(t, `{"number":7,"state":"OPEN","url":"https://github.com/acme/widgets/pull/7"}`)
	rv := &State{Phase: Shown, ID: 3, Role: quick, Findings: "- bug", Target: Target{Dir: t.TempDir(), Branch: "feature"}}

	pr, ok := run(t, mustCmd(rv.HandleKey(h, key("p")))).(PRMsg)
	if !ok || pr.Number != 7 || pr.Repo != "acme/widgets" || !rv.Checking {
		t.Fatalf("pr %+v ok %v checking %v", pr, ok, rv.Checking)
	}
	rv.HandlePR(h, pr)
	if rv.Asking != 7 || rv.AskRepo != "acme/widgets" || rv.Checking {
		t.Fatalf("asking %d repo %q checking %v", rv.Asking, rv.AskRepo, rv.Checking)
	}
	// n (or any key but y) declines and posts nothing.
	if cmd, _ := rv.HandleKey(h, key("n")); cmd != nil || rv.Note != "Not posted" || rv.Asking != 0 {
		t.Errorf("n: cmd %v note %q asking %d", cmd != nil, rv.Note, rv.Asking)
	}
	// Ask again and say y: exactly one comment.
	rv.HandlePR(h, pr)
	posted, ok := run(t, mustCmd(rv.HandleKey(h, key("y")))).(PostedMsg)
	if !ok || posted.Err != nil || posted.Number != 7 || !rv.Posting {
		t.Fatalf("posted %+v ok %v posting %v", posted, ok, rv.Posting)
	}
	rv.HandlePosted(h, posted)
	if rv.Posted != 7 || rv.Posting || rv.Note != "Posted on PR #7" {
		t.Errorf("posted %d posting %v note %q", rv.Posted, rv.Posting, rv.Note)
	}
	if last := h.logged[len(h.logged)-1]; last != "Review posted on PR #7" {
		t.Errorf("log %q", last)
	}
	data, _ := os.ReadFile(log)
	if n := strings.Count(string(data), "pr comment"); n != 1 {
		t.Errorf("%d comments posted:\n%s", n, data)
	}
	// A second p says it is done and runs nothing.
	if cmd, _ := rv.HandleKey(h, key("p")); cmd != nil || rv.Note != "Already posted on PR #7" {
		t.Errorf("second p: cmd %v note %q", cmd != nil, rv.Note)
	}
}

func mustCmd(cmd tea.Cmd, _ bool) tea.Cmd { return cmd }

func TestPostingHasNothingToPostForAFailedOrEmptyReview(t *testing.T) {
	h := newHost()
	for _, rv := range []*State{{Phase: Shown, Problem: "boom"}, {Phase: Shown, Empty: true}} {
		if cmd, _ := rv.HandleKey(h, key("p")); cmd != nil || rv.Note != "Nothing to post" {
			t.Errorf("cmd %v note %q", cmd != nil, rv.Note)
		}
	}
}

func TestPRAnswersBecomePlainNotes(t *testing.T) {
	h := newHost()
	rv := &State{Phase: Shown, ID: 1, Checking: true, Target: Target{Branch: "feature"}}
	rv.HandlePR(h, PRMsg{ID: 1})
	if !strings.Contains(rv.Note, "No open pull request for feature") || rv.Asking != 0 {
		t.Errorf("note %q asking %d", rv.Note, rv.Asking)
	}
	rv.HandlePR(h, PRMsg{ID: 2, Number: 9}) // another review's answer
	if rv.Asking != 0 {
		t.Error("an answer for another review opened the question")
	}
	rv.HandlePR(h, PRMsg{ID: 1, Err: errors.New("gh could not look")})
	if rv.Note != "gh could not look" || h.notice != rv.Note {
		t.Errorf("note %q notice %q", rv.Note, h.notice)
	}
}

func TestCloseCancelsTheRunAndRemovesTheTempFile(t *testing.T) {
	f := filepath.Join(t.TempDir(), "findings.md")
	if err := os.WriteFile(f, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	cancelled := false
	rv := &State{Cancel: func() { cancelled = true }, TmpFile: f}
	rv.Close()
	if _, err := os.Stat(f); !cancelled || err == nil {
		t.Errorf("cancelled %v, temp file still there: %v", cancelled, err == nil)
	}
	var none *State
	none.Close() // closing no review is fine
}
