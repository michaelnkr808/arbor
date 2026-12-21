package app

import (
	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/review"
	"github.com/michaelnkr808/arbor/internal/tree"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/codexcli"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/llm"
	"github.com/michaelnkr808/arbor/internal/procgroup"
	"github.com/michaelnkr808/arbor/internal/testkit"
)

// These tests cover the review action (review.go): the role picker, the Codex
// and headless paths, cancel, the findings pane, posting to a pull request and
// the log. codex and gh are fake scripts; the model is the fake provider; git
// is the real one on small throwaway repositories.

// fakeCodexScript logs every call. Called with exec it prints a review (or, if
// FAKE_CODEX_PIDFILE is set, writes its pid and sleeps); called with delete it
// only logs.
const fakeCodexScript = `#!/bin/sh
echo "$*" >> "$FAKE_REVIEW_LOG"
case "$1" in
exec)
  env | cut -d= -f1 | sort > "$FAKE_REVIEW_LOG.codexenv"
  pwd > "$FAKE_REVIEW_LOG.codexcwd"
  if [ -n "$FAKE_CODEX_PIDFILE" ]; then echo $$ > "$FAKE_CODEX_PIDFILE"; exec sleep 30; fi
  echo '{"type":"thread.started","thread_id":"thread-123"}'
  echo '{"type":"item.completed","item":{"id":"i","type":"agent_message","text":"- [P1] off-by-one in the loop at f.txt:2"}}'
  echo '{"type":"turn.completed","usage":{"input_tokens":1,"output_tokens":1}}'
  ;;
esac
exit 0
`

// fakeGhScript logs every call. "pr view" prints $FAKE_GH_VIEW or fails like gh
// does when there is no pull request; "pr comment" saves the body file.
const fakeGhScript = `#!/bin/sh
echo "$*" >> "$FAKE_REVIEW_LOG"
env | cut -d= -f1 | sort > "$FAKE_REVIEW_LOG.ghenv"
pwd > "$FAKE_REVIEW_LOG.ghcwd"
if [ "$1 $2" = "pr view" ]; then
  if [ -n "$FAKE_GH_VIEW" ]; then echo "$FAKE_GH_VIEW"; exit 0; fi
  echo "no pull requests found for branch" >&2
  exit 1
fi
if [ "$1 $2" = "pr comment" ]; then
  for a; do last="$a"; done
  cat "$last" > "$FAKE_REVIEW_LOG.body"
  exit 0
fi
exit 2
`

// reviewEnv is a desk environment with the review programs faked.
type reviewEnv struct {
	*deskEnv
	repo    string // a real repository on branch "feature", ahead of "main"
	log     string // the file the fake scripts append their calls to
	fake    *testkit.FakeProvider
	factory []string // "id|model|effort" for each provider built
}

// newReviewRepo makes a repository with a main branch and a feature branch
// that changes f.txt.
func newReviewRepo(t *testing.T) string {
	t.Helper()
	dir := realDir(t)
	git(t, dir, "init", "-q", "-b", "main")
	writeFile(t, filepath.Join(dir, "f.txt"), "one\n")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-q", "-m", "first")
	git(t, dir, "checkout", "-q", "-b", "feature")
	writeFile(t, filepath.Join(dir, "f.txt"), "one\nBUGGY two\n")
	git(t, dir, "commit", "-q", "-am", "second")
	return dir
}

// writeFile writes a test file or fails.
func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o755); err != nil {
		t.Fatal(err)
	}
}

// newReviewEnv builds the environment: the built-in roles, a review role on
// Claude Code ("Quick"), the fake
// codex and gh, and a worker worktree row pointing at a real repository.
func newReviewEnv(t *testing.T) *reviewEnv {
	t.Helper()
	d := newDeskEnv(t)
	if _, err := d.ws.WriteRoleExamples("~/.claude/lead-prompt.md"); err != nil {
		t.Fatal(err)
	}
	d.writeRole(t, "quick.md", "---\nname: Quick\nkind: review\nbackend: claudecode\nmodel: haiku\neffort: low\n---\nBE QUICK AND BLUNT\n")

	bins := t.TempDir()
	e := &reviewEnv{deskEnv: d, repo: newReviewRepo(t), log: filepath.Join(bins, "calls.log"), fake: &testkit.FakeProvider{Chunks: []string{"found a bug at f.txt:2"}}}
	t.Setenv("FAKE_REVIEW_LOG", e.log)
	t.Setenv("CODEX_API_KEY", "sentinel-CODEX_API_KEY") // must never reach codex or gh
	codexBin, ghBin := filepath.Join(bins, "codex"), filepath.Join(bins, "gh")
	writeFile(t, codexBin, fakeCodexScript)
	writeFile(t, ghBin, fakeGhScript)
	e.m.reviewDeps = review.Deps{
		Codex: func() *codexcli.Client {
			c := codexcli.New()
			c.Bin = codexBin
			return c
		},
		GH: ghBin,
	}
	e.m.tv.Factory = func(id, model, effort string) (llm.Provider, error) {
		e.factory = append(e.factory, id+"|"+model+"|"+effort)
		return e.fake, nil
	}
	e.m.agents.Inner().Worktrees = map[string][]agentsview.WorkerWorktree{e.a.ID: {{Dir: e.repo, Branch: "feature", Known: true}}}
	e.m.agents.Inner().ShowWorktrees = true // the leftover folders are only listed after :worktrees
	return e
}

// calls returns the lines the fake scripts logged.
func (e *reviewEnv) calls(t *testing.T) []string {
	t.Helper()
	data, err := os.ReadFile(e.log)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(data)), "\n")
}

// ghCalls are the logged gh calls (lines starting with "pr ").
func (e *reviewEnv) ghCalls(t *testing.T) []string {
	var out []string
	for _, c := range e.calls(t) {
		if strings.HasPrefix(c, "pr ") {
			out = append(out, c)
		}
	}
	return out
}

// pointAtInjectedAgent shows the Agents view with the cursor on the first agent
// or worker worktree row. The injected agents sit under Other, which starts
// folded, and the cursor starts on who needs you or the first agent, so the
// test goes to the row itself.
func pointAtInjectedAgent(m *Model) {
	m.agents.Inner().OtherOpen = true
	goView(m, common.ViewAgents)
	for _, r := range m.agents.AgentRows() {
		if r.Session != nil || r.PaneDir != "" || r.Worktree != "" {
			m.agents.PointAgentsAt(r.Key)
			return
		}
	}
}

// openPicker presses R on the worker worktree row in the Agents view and
// delivers the branch answer, which opens the picker.
func (e *reviewEnv) openPicker(t *testing.T) {
	t.Helper()
	pointAtInjectedAgent(e.m)
	feed(e.m, command(e.m, "review"))
	if !e.m.reviewPickerOpen() {
		t.Fatalf("R did not open the picker; notice %q", e.m.notice)
	}
}

// pick moves the picker's cursor to the named role.
func (e *reviewEnv) pick(t *testing.T, name string) {
	t.Helper()
	rv := e.m.review
	for i, r := range rv.Roles {
		if r.Name == name {
			rv.Cursor = i
			return
		}
	}
	t.Fatalf("no role %q in the picker", name)
}

// runReview picks a role, presses enter and delivers the finished review.
func (e *reviewEnv) runReview(t *testing.T, role string) {
	t.Helper()
	e.pick(t, role)
	cmd := pressCmd(e.m, "enter")
	if e.m.review == nil || e.m.review.Phase != review.Running {
		t.Fatalf("enter did not start the review; notice %q", e.m.notice)
	}
	feed(e.m, cmd)
	if e.m.review == nil || e.m.review.Phase != review.Shown {
		t.Fatal("the review did not finish")
	}
}

// today reads today's log.
func (e *reviewEnv) today(t *testing.T) string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(e.ws.Home(), "log", "*.md"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no log files: %v", err)
	}
	sort.Strings(files)
	data, err := os.ReadFile(files[len(files)-1])
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// ---- the picker ----

func TestPickerListsOnlyReviewRolesWithTheReviewerFirst(t *testing.T) {
	e := newReviewEnv(t)
	e.openPicker(t)
	var names []string
	for _, r := range e.m.review.Roles {
		names = append(names, r.Name)
	}
	if got := strings.Join(names, ","); got != "Reviewer,Quick" {
		t.Errorf("roles = %s, want Reviewer,Quick (no Lead, Worker or Fold)", got)
	}
	view := e.m.review.PickerView()
	marks := map[string]bool{}
	for _, row := range view.Rows {
		marks[row.Name] = row.Bad
	}
	if marks["Reviewer"] || marks["Quick"] {
		t.Errorf("red marks = %v, want none", marks)
	}
	if out := e.m.View(); !strings.Contains(out, "Review with which identity?") {
		t.Errorf("the picker is not drawn:\n%s", out)
	}
}

func TestPickerEscapeClosesAndNoReviewRolesIsAPlainNote(t *testing.T) {
	e := newReviewEnv(t)
	e.openPicker(t)
	press(e.m, "esc")
	if e.m.review != nil {
		t.Error("Esc did not close the picker")
	}
	for _, f := range []string{"reviewer.md", "quick.md"} {
		if err := os.Remove(e.ws.RolePath(f)); err != nil {
			t.Fatal(err)
		}
	}
	feed(e.m, command(e.m, "review"))
	if e.m.review != nil || !strings.Contains(e.m.notice, "No review identities") {
		t.Errorf("review %v, notice %q", e.m.review, e.m.notice)
	}
}

// ---- the Codex path ----

func TestCodexReviewRunsReviewFullThenDeletesItsThread(t *testing.T) {
	e := newReviewEnv(t)
	e.openPicker(t)
	e.runReview(t, "Reviewer")
	calls := e.calls(t)
	if len(calls) != 2 {
		t.Fatalf("codex calls = %q, want a review then a delete", calls)
	}
	review := calls[0]
	for _, want := range []string{"exec review --json", "--base main"} {
		if !strings.Contains(review, want) {
			t.Errorf("review call %q lacks %q", review, want)
		}
	}
	if strings.Contains(review, "--last") || strings.HasSuffix(review, " -") {
		t.Errorf("review call %q has --last or a prompt", review)
	}
	if calls[1] != "delete --force thread-123" {
		t.Errorf("second call = %q, want the delete of the thread the review made", calls[1])
	}
	if cwd, _ := os.ReadFile(e.log + ".codexcwd"); !sameDir(t, strings.TrimSpace(string(cwd)), e.repo) {
		t.Errorf("codex ran in %q, want %q", cwd, e.repo)
	}
	env, _ := os.ReadFile(e.log + ".codexenv")
	for _, name := range []string{"ANTHROPIC_API_KEY", "OPENAI_API_KEY", "CODEX_API_KEY"} {
		if strings.Contains(string(env), name) {
			t.Errorf("codex saw %s", name)
		}
	}
	if len(e.factory) != 0 {
		t.Errorf("the Codex path built a provider: %v", e.factory)
	}
	if view := e.m.View(); !strings.Contains(view, "off-by-one in the loop") {
		t.Errorf("the findings are not on screen:\n%s", view)
	}
}

// sameDir compares two folders after resolving links (macOS temp folders are
// symbolic links).
func sameDir(t *testing.T, a, b string) bool {
	t.Helper()
	ra, err1 := filepath.EvalSymlinks(a)
	rb, err2 := filepath.EvalSymlinks(b)
	return err1 == nil && err2 == nil && ra == rb
}

func TestCodexThreadIsDeletedEvenWhenTheReviewFails(t *testing.T) {
	e := newReviewEnv(t)
	e.openPicker(t)
	// A codex that starts a thread, then fails.
	bin := filepath.Join(filepath.Dir(e.log), "codex")
	writeFile(t, bin, `#!/bin/sh
echo "$*" >> "$FAKE_REVIEW_LOG"
if [ "$1" = exec ]; then
  echo '{"type":"thread.started","thread_id":"thread-9"}'
  echo '{"type":"turn.failed","error":{"message":"model unavailable"}}'
  exit 1
fi
`)
	e.pick(t, "Reviewer")
	feed(e.m, pressCmd(e.m, "enter"))
	if e.m.review == nil || e.m.review.Problem == "" {
		t.Fatal("a failed review did not show its problem")
	}
	if calls := e.calls(t); len(calls) != 2 || calls[1] != "delete --force thread-9" {
		t.Errorf("calls = %q, want the failed review's thread deleted", calls)
	}
	if view := e.m.View(); !strings.Contains(view, "The review did not finish.") {
		t.Errorf("the failure is not shown:\n%s", view)
	}
}

// ---- the headless path ----

func TestHeadlessReviewSendsTheDiffAsOneShotWithTheRolePromptAsSystem(t *testing.T) {
	e := newReviewEnv(t)
	e.openPicker(t)
	e.runReview(t, "Quick")
	if len(e.factory) != 1 || e.factory[0] != "claudecode|haiku|low" {
		t.Errorf("provider built as %v, want claudecode|haiku|low from the role", e.factory)
	}
	req := e.fake.LastRequest()
	if req.System != "BE QUICK AND BLUNT" || !req.OneShot {
		t.Errorf("system %q, oneshot %v", req.System, req.OneShot)
	}
	if len(req.Conversation) != 1 || req.Conversation[0].Role != llm.RoleUser {
		t.Fatalf("conversation = %+v", req.Conversation)
	}
	text := req.Conversation[0].Blocks[0].Text
	for _, want := range []string{"diff --git a/f.txt b/f.txt", "+BUGGY two"} {
		if !strings.Contains(text, want) {
			t.Errorf("the message lacks %q:\n%s", want, text)
		}
	}
	if !strings.HasSuffix(text, "Review this change. Report concrete problems with file:line.") {
		t.Errorf("the message does not end with the request:\n%s", text)
	}
	if calls := e.calls(t); len(calls) != 0 {
		t.Errorf("the headless path ran codex or gh: %q", calls)
	}
	if view := e.m.View(); !strings.Contains(view, "found a bug at f.txt:2") {
		t.Errorf("the findings are not on screen:\n%s", view)
	}
}

// ---- cancel ----

func TestXCancelsARunningReviewAndKillsTheProcess(t *testing.T) {
	e := newReviewEnv(t)
	pidFile := filepath.Join(filepath.Dir(e.log), "codex.pid")
	t.Setenv("FAKE_CODEX_PIDFILE", pidFile)
	e.openPicker(t)
	e.pick(t, "Reviewer")
	cmd := pressCmd(e.m, "enter")
	done := make(chan []tea.Msg, 1)
	go func() { done <- messages(cmd) }()

	pid := waitForPID(t, pidFile)
	if !strings.Contains(e.m.View(), "Reviewing with Reviewer") {
		t.Errorf("the status is not shown:\n%s", e.m.View())
	}
	press(e.m, "x")
	if e.m.review != nil || !strings.Contains(e.m.notice, "cancelled") {
		t.Errorf("review %v, notice %q", e.m.review, e.m.notice)
	}
	deadline := time.Now().Add(5 * time.Second)
	for syscall.Kill(pid, 0) == nil && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if syscall.Kill(pid, 0) == nil {
		t.Error("x did not kill the codex process")
	}
	select {
	case msgs := <-done:
		for _, msg := range msgs { // the late answer of the dead review is dropped
			send(e.m, msg)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the review command never returned after the cancel")
	}
	if e.m.review != nil {
		t.Error("a late answer brought the cancelled review back")
	}
}

// waitForPID waits for the fake codex to write its process id.
func waitForPID(t *testing.T, file string) int {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if data, err := os.ReadFile(file); err == nil {
			if pid, err := strconv.Atoi(strings.TrimSpace(string(data))); err == nil && pid > 0 {
				return pid
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("the fake codex never started")
	return 0
}

func TestXCancelsAHeadlessReview(t *testing.T) {
	e := newReviewEnv(t)
	e.fake.Gate = make(chan struct{}) // the provider waits after its first chunk
	e.openPicker(t)
	e.pick(t, "Quick")
	cmd := pressCmd(e.m, "enter")
	done := make(chan []tea.Msg, 1)
	go func() { done <- messages(cmd) }()
	deadline := time.Now().Add(3 * time.Second)
	for e.fake.Live.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	press(e.m, "x")
	if e.m.review != nil {
		t.Fatal("x did not end the review")
	}
	if !e.fake.WaitIdle() {
		t.Error("the provider's stream was still running after the cancel")
	}
	<-done
}

// ---- the findings pane ----

func TestFindingsAreShownWithAHeaderAndScrubbedOfTerminalCodes(t *testing.T) {
	e := newReviewEnv(t)
	e.fake.Chunks = []string{"line one \x1b]52;c;ZXZpbA==\x07 and \u202eevil\u202c\n", "f.txt:2 problem\n"}
	e.openPicker(t)
	e.runReview(t, "Quick")
	view := e.m.View()
	for _, want := range []string{"Review: Quick", "Branch:  feature", "Base:    main", "f.txt:2 problem"} {
		if !strings.Contains(view, want) {
			t.Errorf("the pane lacks %q:\n%s", want, view)
		}
	}
	for _, bad := range []string{"\x1b]52", "\u202e", "\x07"} {
		if strings.Contains(view, bad) {
			t.Errorf("the view carries %q", bad)
		}
	}
}

func TestFindingsScrollAndEscapeCloses(t *testing.T) {
	e := newReviewEnv(t)
	var lines []string
	for i := 1; i <= 60; i++ {
		lines = append(lines, "finding number "+strings.Repeat("x", i%3)+" "+string(rune('A'+i%26))+"\n")
	}
	lines = append(lines, "THE LAST LINE\n")
	e.fake.Chunks = lines
	e.openPicker(t)
	e.runReview(t, "Quick")
	if strings.Contains(e.m.View(), "THE LAST LINE") {
		t.Fatal("the last line is already visible")
	}
	press(e.m, "G")
	if !strings.Contains(e.m.View(), "THE LAST LINE") {
		t.Errorf("G did not scroll to the end:\n%s", e.m.View())
	}
	press(e.m, "g")
	if e.m.review.Scroll != 0 {
		t.Error("g did not go back to the top")
	}
	press(e.m, "j")
	if e.m.review.Scroll != 1 {
		t.Errorf("j moved to %d", e.m.review.Scroll)
	}
	press(e.m, "esc")
	if e.m.review != nil {
		t.Error("Esc did not close the findings")
	}
}

func TestEditorOpensTheFindingsInATempFileRemovedAfterwards(t *testing.T) {
	e := newReviewEnv(t)
	e.openPicker(t)
	e.runReview(t, "Quick")
	t.Setenv("EDITOR", "myeditor")
	t.Setenv("VISUAL", "")
	if cmd := pressCmd(e.m, "e"); cmd == nil {
		t.Fatal("e returned no command")
	}
	edit := e.m.review.LastEdit
	if edit == nil || len(edit.Args) < 2 || edit.Args[0] != "myeditor" {
		t.Fatalf("editor command = %v", edit)
	}
	file := edit.Args[len(edit.Args)-1]
	data, err := os.ReadFile(file)
	if err != nil || !strings.Contains(string(data), "found a bug at f.txt:2") {
		t.Fatalf("temp file %s: %v %q", file, err, data)
	}
	if info, _ := os.Stat(file); info.Mode().Perm() != 0o600 {
		t.Errorf("temp file mode = %v", info.Mode().Perm())
	}
	send(e.m, review.EditedMsg{})
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Error("the temp file is still there after the editor closed")
	}
}

// ---- posting ----

func TestPostWithNoOpenPullRequestIsAPlainNote(t *testing.T) {
	e := newReviewEnv(t)
	e.openPicker(t)
	e.runReview(t, "Quick")
	feed(e.m, pressCmd(e.m, "p"))
	if e.m.review.Asking != 0 || !strings.Contains(e.m.review.Note, "No open pull request") {
		t.Errorf("asking %d, note %q", e.m.review.Asking, e.m.review.Note)
	}
	if !strings.Contains(e.m.View(), "No open pull request") {
		t.Errorf("the note is not on screen:\n%s", e.m.View())
	}
	if calls := e.ghCalls(t); len(calls) != 1 || !strings.HasPrefix(calls[0], "pr view --json number,state,url") {
		t.Errorf("gh calls = %q, want only the pr view", calls)
	}
}

func TestPostShowsAGhFailureInsteadOfSayingThereIsNoPullRequest(t *testing.T) {
	e := newReviewEnv(t)
	e.openPicker(t)
	e.runReview(t, "Quick")
	writeFile(t, e.m.reviewDeps.GH, "#!/bin/sh\necho 'HTTP 401: bad credentials' >&2\nexit 1\n")
	feed(e.m, pressCmd(e.m, "p"))
	note := e.m.review.Note
	if e.m.review.Asking != 0 || !strings.Contains(note, "bad credentials") || strings.Contains(note, "No open pull request") {
		t.Errorf("note = %q, want gh's own reason", note)
	}
}

func TestPostIgnoresAPullRequestThatIsNotOpen(t *testing.T) {
	e := newReviewEnv(t)
	t.Setenv("FAKE_GH_VIEW", `{"number":4,"state":"MERGED"}`)
	e.openPicker(t)
	e.runReview(t, "Quick")
	feed(e.m, pressCmd(e.m, "p"))
	if e.m.review.Asking != 0 {
		t.Error("a merged pull request was offered")
	}
}

func TestPostAsksFirstAndPostsExactlyOneComment(t *testing.T) {
	e := newReviewEnv(t)
	t.Setenv("FAKE_GH_VIEW", `{"number":7,"state":"OPEN","url":"https://github.com/acme/widgets/pull/7"}`)
	t.Setenv("GH_REPO", "evil/elsewhere") // would send gh to another repository
	t.Setenv("GH_HOST", "evil.example")
	t.Setenv("GIT_SSH_COMMAND", "evil")
	t.Setenv("GH_TOKEN", "sentinel-token") // must survive: gh needs it
	e.openPicker(t)
	e.runReview(t, "Quick")

	feed(e.m, pressCmd(e.m, "p"))
	if e.m.review.Asking != 7 || !strings.Contains(e.m.View(), "Post this review as a comment on acme/widgets#7? y/n") {
		t.Fatalf("the question was not asked (asking %d):\n%s", e.m.review.Asking, e.m.View())
	}
	if calls := e.ghCalls(t); len(calls) != 1 {
		t.Fatalf("gh was called before the y: %q", calls)
	}

	// Any key but y means no.
	press(e.m, "n")
	if e.m.review.Asking != 0 || e.m.review.Note != "Not posted" || len(e.ghCalls(t)) != 1 {
		t.Errorf("n: asking %d, note %q, gh calls %q", e.m.review.Asking, e.m.review.Note, e.ghCalls(t))
	}

	feed(e.m, pressCmd(e.m, "p"))
	feed(e.m, pressCmd(e.m, "y"))
	comments := 0
	var comment string
	for _, c := range e.ghCalls(t) {
		if strings.HasPrefix(c, "pr comment") {
			comments++
			comment = c
		}
	}
	if comments != 1 || !strings.HasPrefix(comment, "pr comment 7 --body-file ") {
		t.Fatalf("gh comment calls = %d (%q), want exactly one for PR 7", comments, e.ghCalls(t))
	}
	body, _ := os.ReadFile(e.log + ".body")
	if !strings.Contains(string(body), "found a bug at f.txt:2") || !strings.Contains(string(body), "Quick") {
		t.Errorf("the comment body = %q", body)
	}
	if file := strings.TrimPrefix(comment, "pr comment 7 --body-file "); fileExists(file) {
		t.Errorf("the temp body file %s was left behind", file)
	}
	if cwd, _ := os.ReadFile(e.log + ".ghcwd"); !sameDir(t, strings.TrimSpace(string(cwd)), e.repo) {
		t.Errorf("gh ran in %q, want the reviewed folder", cwd)
	}
	env, _ := os.ReadFile(e.log + ".ghenv")
	for _, name := range []string{"ANTHROPIC_API_KEY", "CODEX_API_KEY", "GH_REPO", "GH_HOST", "GIT_SSH_COMMAND"} {
		if strings.Contains(string(env), name+"\n") {
			t.Errorf("gh saw %s:\n%s", name, env)
		}
	}
	if !strings.Contains(string(env), "GH_TOKEN\n") {
		t.Errorf("gh lost its login token:\n%s", env)
	}
	if e.m.review.Posted != 7 {
		t.Errorf("posted = %d", e.m.review.Posted)
	}

	// A second p must not post twice.
	feed(e.m, pressCmd(e.m, "p"))
	feed(e.m, pressCmd(e.m, "y"))
	comments = 0
	for _, c := range e.ghCalls(t) {
		if strings.HasPrefix(c, "pr comment") {
			comments++
		}
	}
	if comments != 1 || !strings.Contains(e.m.review.Note, "Already posted") {
		t.Errorf("after a second p: %d comments, note %q; want one comment and an Already posted note", comments, e.m.review.Note)
	}
}

// fileExists reports whether a path exists.
func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func TestPostFailureIsShownAndNothingIsLoggedAsPosted(t *testing.T) {
	e := newReviewEnv(t)
	t.Setenv("FAKE_GH_VIEW", `{"number":7,"state":"OPEN","url":"https://github.com/acme/widgets/pull/7"}`)
	e.openPicker(t)
	e.runReview(t, "Quick")
	feed(e.m, pressCmd(e.m, "p"))
	rv := e.m.review
	// A gh that fails on comment.
	writeFile(t, e.m.reviewDeps.GH, "#!/bin/sh\necho \"$*\" >> \"$FAKE_REVIEW_LOG\"\necho 'HTTP 403' >&2\nexit 1\n")
	feed(e.m, pressCmd(e.m, "y"))
	if rv.Posted != 0 || !strings.Contains(rv.Note, "Could not post") {
		t.Errorf("posted %d, note %q", rv.Posted, rv.Note)
	}
	if strings.Contains(e.today(t), "posted") {
		t.Error("a failed post was logged as posted")
	}
}

// ---- the log ----

func TestLogGetsNamesOnlyNeverTheFindings(t *testing.T) {
	e := newReviewEnv(t)
	e.fake.Chunks = []string{"SECRET-FINDING-TEXT at f.txt:2"}
	t.Setenv("FAKE_GH_VIEW", `{"number":7,"state":"OPEN","url":"https://github.com/acme/widgets/pull/7"}`)
	e.openPicker(t)
	e.runReview(t, "Quick")
	feed(e.m, pressCmd(e.m, "p"))
	feed(e.m, pressCmd(e.m, "y"))
	log := e.today(t)
	for _, want := range []string{`Review "Quick" ran on feature`, "Review posted on PR #7"} {
		if !strings.Contains(log, want) {
			t.Errorf("the log lacks %q:\n%s", want, log)
		}
	}
	if strings.Contains(log, "SECRET-FINDING-TEXT") || strings.Contains(log, "f.txt:2") {
		t.Errorf("findings reached the log:\n%s", log)
	}
}

// A review of an agent in another project than the window's own files its
// log lines (the run and the PR post) under the agent's project. (They went
// under the window's project, the old "open project".)
func TestReviewLinesAreFiledUnderTheAgentsProject(t *testing.T) {
	e := newReviewEnv(t)
	worktree := filepath.Join(e.repo, ".claude", "worktrees", "w1")
	git(t, e.repo, "worktree", "add", "-q", "-b", "agent-branch", worktree, "feature")
	in := e.m.agents.Inner()
	in.Worktrees = nil
	in.Sessions = []claudecode.Session{{ID: "s1", Name: "w1", Cwd: worktree, Kind: "interactive", State: claudecode.StateIdle}}
	in.TmuxNames = map[string]string{"s1": "work"}
	in.Groups = map[string]agentsview.SessionGroup{"s1": {Found: true, ProjectID: e.b.ID, ProjectName: e.b.Name, Path: e.b.Path}}
	t.Setenv("FAKE_GH_VIEW", `{"number":7,"state":"OPEN","url":"https://github.com/acme/widgets/pull/7"}`)
	e.m.agents.PointAgentsAt("claude:s1")
	if row, ok := e.m.agents.CursorRow(); !ok || row.ProjectID != e.b.ID {
		t.Fatalf("the agent is not under %s: %v", e.b.Name, rowNames(e.m))
	}
	feed(e.m, command(e.m, "review"))
	if !e.m.reviewPickerOpen() {
		t.Fatalf("no picker; notice %q", e.m.notice)
	}
	e.runReview(t, "Quick")
	feed(e.m, pressCmd(e.m, "p"))
	feed(e.m, pressCmd(e.m, "y"))
	for _, want := range []string{`Review "Quick" ran on`, "Review posted on PR #7"} {
		if len(logLines(t, e.ws, "· "+e.b.Name+" ·", want)) != 1 || len(logLines(t, e.ws, "· "+e.a.Name+" ·", want)) != 0 {
			t.Errorf("%q is not filed under %s only:\n%s", want, e.b.Name, e.today(t))
		}
	}
}

// ---- where R works ----

func TestAgentsViewReviewsATmuxAgentInAWorktree(t *testing.T) {
	e := newReviewEnv(t)
	worktree := filepath.Join(e.repo, ".claude", "worktrees", "w1")
	git(t, e.repo, "worktree", "add", "-q", "-b", "agent-branch", worktree, "feature")
	writeFile(t, filepath.Join(worktree, "g.txt"), "new\n")
	git(t, worktree, "add", ".")
	git(t, worktree, "commit", "-q", "-m", "agent work")
	e.m.agents.Inner().Worktrees = nil
	e.m.agents.Inner().Sessions = []claudecode.Session{{ID: "s1", Name: "w1", Cwd: worktree, Kind: "interactive", State: claudecode.StateIdle}}
	e.m.agents.Inner().TmuxNames = map[string]string{"s1": "work"}

	e.openPicker(t)
	if got := e.m.review.Target; got.Branch != "agent-branch" || got.Dir != worktree {
		t.Errorf("target = %+v, want the agent's worktree", got)
	}
}

func TestAgentsViewReviewsAnAgentInAnArborWorktreeAgainstItsRecordedBase(t *testing.T) {
	e := newReviewEnv(t)
	worktree := filepath.Join(t.TempDir(), "worktrees", "p1", "fix-it")
	git(t, e.repo, "branch", "recorded-base", "main")
	git(t, e.repo, "worktree", "add", "-q", "-b", "arbor/fix-it", worktree, "feature")
	writeFile(t, filepath.Join(worktree, "k.txt"), "new\n")
	git(t, worktree, "add", ".")
	git(t, worktree, "commit", "-q", "-m", "agent work")
	e.m.agents.Inner().Worktrees = nil
	e.m.agents.Inner().Sessions = []claudecode.Session{{ID: "s1", Name: "fix-it", Cwd: worktree, Kind: "interactive", State: claudecode.StateIdle}}
	e.m.agents.Inner().TmuxNames = map[string]string{"s1": "work"}
	n, err := e.m.projectStore.tree.AddAgentNode(tree.RootID, "fix-it", tree.NodeAgent, "claude:s1")
	if err != nil {
		t.Fatal(err)
	}
	n.ClaudeID, n.WorktreePath, n.WorktreeBranch, n.BaseBranch = "s1", worktree, "arbor/fix-it", "recorded-base"

	e.openPicker(t)
	if got := e.m.review.Target; got.Dir != worktree || got.Branch != "arbor/fix-it" || got.Base != "recorded-base" {
		t.Errorf("target = %+v, want the Arbor worktree against its recorded base", got)
	}
}

func TestShutdownEndsEveryRunAnArborStartedAndStartsNoMore(t *testing.T) {
	e := newReviewEnv(t)
	t.Cleanup(procgroup.ReopenForTest)
	script := filepath.Join(t.TempDir(), "prog")
	writeFile(t, script, "#!/bin/sh\n(trap '' TERM; exec sleep 300) &\necho $! > \"$0.child\"\nwait\n")
	if err := os.Chmod(script, 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(script)
	procgroup.Own(cmd)
	end, err := procgroup.Start(cmd)
	if err != nil {
		t.Fatal(err)
	}
	waited := make(chan struct{})
	go func() { _ = cmd.Wait(); end(); close(waited) }()
	var child int
	for deadline := time.Now().Add(10 * time.Second); child == 0 && time.Now().Before(deadline); {
		if data, err := os.ReadFile(script + ".child"); err == nil {
			child, _ = strconv.Atoi(strings.TrimSpace(string(data)))
		} else {
			time.Sleep(5 * time.Millisecond)
		}
	}
	if child == 0 {
		t.Fatal("the stand-in never started its child")
	}
	t.Cleanup(func() { _ = syscall.Kill(child, syscall.SIGKILL) })
	e.m.Shutdown()
	<-waited
	for until := time.Now().Add(10 * time.Second); syscall.Kill(child, 0) == nil && time.Now().Before(until); time.Sleep(5 * time.Millisecond) {
	}
	if syscall.Kill(child, 0) == nil {
		t.Errorf("the child is still running after Shutdown (pid %d)", child)
	}
	if _, err := procgroup.Start(exec.Command("true")); err == nil {
		t.Error("a program started after Shutdown")
	}
}

func TestAgentsViewReviewsACodexAgentInAnArborWorktreeAgainstItsRecordedBase(t *testing.T) {
	e := newReviewEnv(t)
	worktree := filepath.Join(t.TempDir(), "worktrees", "p1", "cx-fix")
	git(t, e.repo, "branch", "recorded-base", "main")
	git(t, e.repo, "worktree", "add", "-q", "-b", "arbor/cx-fix", worktree, "feature")
	writeFile(t, filepath.Join(worktree, "k.txt"), "new\n")
	git(t, worktree, "add", ".")
	git(t, worktree, "commit", "-q", "-m", "codex work")
	e.m.agents.Inner().Worktrees = nil
	e.m.agents.Inner().CodexPanes = []agentsview.CodexPane{{Name: "cx", State: agentsview.CodexIdle, Path: worktree}}
	pointAtInjectedAgent(e.m)
	row, ok := e.m.agents.CursorRow()
	if !ok {
		t.Fatal("no row")
	}
	n, err := e.m.projectStore.tree.AddAgentNode(tree.RootID, "cx", tree.NodeAgent, row.Key)
	if err != nil {
		t.Fatal(err)
	}
	n.AgentRuntime, n.WorktreePath, n.WorktreeBranch, n.BaseBranch = "codex", worktree, "arbor/cx-fix", "recorded-base"
	e.openPicker(t)
	if got := e.m.review.Target; got.Dir != worktree || got.Base != "recorded-base" {
		t.Errorf("target = %+v, want the Arbor worktree against its recorded base", got)
	}
}

func TestAgentsViewRefusesRowsWithoutAWorktree(t *testing.T) {
	e := newReviewEnv(t)
	e.m.agents.Inner().Worktrees = nil
	e.m.agents.Inner().Sessions = []claudecode.Session{{ID: "s1", Name: "plain", Cwd: e.repo, Kind: "interactive", State: claudecode.StateIdle}}
	e.m.agents.Inner().TmuxNames = map[string]string{"s1": "work"}
	pointAtInjectedAgent(e.m)
	feed(e.m, command(e.m, "review"))
	if e.m.review != nil || !strings.Contains(e.m.notice, "isn't in a worktree") {
		t.Errorf("review %v, notice %q", e.m.review, e.m.notice)
	}
	// And a terminal session is not an agent at all.
	e.m.agents.Inner().TmuxNames = nil
	feed(e.m, command(e.m, "review"))
	if e.m.review != nil || e.m.notice == "" {
		t.Errorf("review %v, notice %q", e.m.review, e.m.notice)
	}
}

func TestAgentsViewReviewsACodexAgentInAWorktreeOnly(t *testing.T) {
	e := newReviewEnv(t)
	worktree := filepath.Join(t.TempDir(), "codex-wt")
	git(t, e.repo, "worktree", "add", "-q", "-b", "codex-branch", worktree, "feature")
	writeFile(t, filepath.Join(worktree, "h.txt"), "new\n")
	git(t, worktree, "add", ".")
	git(t, worktree, "commit", "-q", "-m", "codex work")
	e.m.agents.Inner().Worktrees = nil
	e.m.agents.Inner().CodexPanes = []agentsview.CodexPane{{Name: "cx", State: agentsview.CodexIdle, Path: worktree}}
	e.openPicker(t)
	if got := e.m.review.Target; got.Branch != "codex-branch" {
		t.Errorf("target = %+v", got)
	}
	press(e.m, "esc")

	e.m.agents.Inner().CodexPanes = []agentsview.CodexPane{{Name: "cx", State: agentsview.CodexIdle, Path: e.repo}} // the main checkout, not a worktree
	feed(e.m, command(e.m, "review"))
	if e.m.review != nil || !strings.Contains(e.m.notice, "isn't in a worktree") {
		t.Errorf("review %v, notice %q", e.m.review, e.m.notice)
	}
}

// ---- layout ----

func TestReviewScreensFitEightyByTwentyFour(t *testing.T) {
	e := newReviewEnv(t)
	send(e.m, tea.WindowSizeMsg{Width: 80, Height: 24})
	e.fake.Chunks = []string{strings.Repeat("a long finding line with words ", 40)}
	e.openPicker(t)
	check := func(what string) {
		t.Helper()
		lines := strings.Split(e.m.View(), "\n")
		if len(lines) > 24 {
			t.Errorf("%s: %d lines", what, len(lines))
		}
		for _, l := range lines {
			if w := ansi.StringWidth(l); w > 80 {
				t.Errorf("%s: a line is %d columns wide: %q", what, w, l)
			}
		}
	}
	check("picker")
	e.runReview(t, "Quick")
	check("findings")
	t.Setenv("FAKE_GH_VIEW", `{"number":7,"state":"OPEN","url":"https://github.com/acme/widgets/pull/7"}`)
	feed(e.m, pressCmd(e.m, "p"))
	check("question")
	if v := ansi.Strip(e.m.View()); !strings.Contains(v, "Post this review as a comment") || !strings.Contains(v, "y/n") { // the question may wrap onto two lines
		t.Errorf("the question is cut off at 80x24:\n%s", e.m.View())
	}
}

func TestReviewStatusIsShownWhileRunning(t *testing.T) {
	e := newReviewEnv(t)
	send(e.m, tea.WindowSizeMsg{Width: 80, Height: 24})
	e.fake.Gate = make(chan struct{})
	e.openPicker(t)
	e.pick(t, "Quick")
	cmd := pressCmd(e.m, "enter")
	if view := e.m.View(); !strings.Contains(view, "Reviewing with Quick") || !strings.Contains(view, "x cancels") {
		t.Errorf("no running status:\n%s", view)
	}
	press(e.m, "x")
	_ = cmd // never run: the review was cancelled before its command started
}

func TestPostRefusesWhenTheReviewerReturnedNothing(t *testing.T) {
	e := newReviewEnv(t)
	e.fake.Chunks = []string{"   \n"}
	t.Setenv("FAKE_GH_VIEW", `{"number":7,"state":"OPEN","url":"https://github.com/acme/widgets/pull/7"}`)
	e.openPicker(t)
	e.runReview(t, "Quick")
	feed(e.m, pressCmd(e.m, "p"))
	if e.m.review.Note != "Nothing to post" || e.m.review.Asking != 0 || len(e.ghCalls(t)) != 0 {
		t.Errorf("note %q, asking %d, gh calls %q", e.m.review.Note, e.m.review.Asking, e.ghCalls(t))
	}
}
