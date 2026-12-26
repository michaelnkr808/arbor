package agentsview

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func (r *answerRig) codexSender(t *testing.T, name string) string {
	t.Helper()
	p, _, err := r.h.ws.ProjectByID(r.cursor(t).ProjectID)
	if err != nil {
		t.Fatal(err)
	}
	r.s.agents.CodexPanes = append(r.s.agents.CodexPanes, CodexPane{Name: name, State: CodexIdle, Path: p.Path, PaneID: "%31", ProjectID: p.ID, ProjectName: p.Name, Found: true})
	dir := tmuxdesk.MailDir(r.h.ws.MailDropRoot(), name)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	return dir
}

func (r *answerRig) dropMail(t *testing.T, dir, project, to, text string) {
	t.Helper()
	if err := workspace.WriteMailDrop(dir, workspace.MailDrop{ID: workspace.NewHeldID(), Project: project, To: to, Text: text, At: r.s.now().UTC()}); err != nil {
		t.Fatal(err)
	}
}

func runDrops(t *testing.T, s *State, cmd tea.Cmd) {
	t.Helper()
	for i := 0; cmd != nil && i < 8; i++ {
		switch msg := cmd().(type) {
		case mailDropsMsg:
			cmd = s.handleMailDrops(msg)
		case mailDropsPosted:
			s.handleMailDropsPosted(msg)
			return
		case tea.BatchMsg:
			for _, c := range msg {
				runDrops(t, s, c)
			}
			return
		default:
			t.Fatalf("unexpected %T", msg)
		}
	}
}

func TestAMessageLeftInACodexAgentsMailFolderGoesToTheMailboxWithTheTargetsPane(t *testing.T) {
	r, _ := heldRig(t)
	t.Setenv("FAKE_TMUX_OWN", "4242")
	project := r.cursor(t).ProjectID
	dir := r.codexSender(t, "cx1")
	r.dropMail(t, dir, project, "ag", "the tests pass")
	runDrops(t, r.s, r.s.mailDropTick())
	mail := r.mailFile(t)
	if len(mail) != 1 {
		t.Fatalf("mail %+v notice %q", mail, r.h.notice)
	}
	if m := mail[0]; m.From != "cx1" || m.To != "ag" || m.Project != project || m.Text != "the tests pass" || m.Pane != "%7" || m.PanePID != 4242 {
		t.Errorf("mail %+v", m)
	}
	if left, _ := os.ReadDir(dir); len(left) != 0 {
		t.Errorf("left in the folder: %v", left)
	}
	if r.s.agents.Answer.Held.dropping {
		t.Errorf("still marked as reading the folders")
	}
}

func TestAMessageLeftInAMailFolderIsRefusedWithANotice(t *testing.T) {
	r, _ := heldRig(t)
	t.Setenv("FAKE_TMUX_OWN", "4242")
	project := r.cursor(t).ProjectID
	dir := r.codexSender(t, "cx1")
	for _, c := range []struct{ project, to, text, want string }{
		{project, "nobody", "hi", "nobody is not listed"},
		{project, "cx1", "hi", "addressed to its own sender"},
		{"elsewhere", "ag", "hi", "cx1 is not a Codex agent Arbor lists in that project"},
		{project, "ag", strings.Repeat("a", 10001), "the message is too long by"},
		{project, "ag", "stale", "older than a day"},
	} {
		r.h.notice = ""
		if c.text == "stale" {
			if err := workspace.WriteMailDrop(dir, workspace.MailDrop{ID: workspace.NewHeldID(), Project: c.project, To: c.to, Text: c.text, At: r.s.now().Add(-25 * time.Hour).UTC()}); err != nil {
				t.Fatal(err)
			}
		} else {
			r.dropMail(t, dir, c.project, c.to, c.text)
		}
		runDrops(t, r.s, r.s.mailDropTick())
		if !strings.Contains(r.h.notice, "A message from cx1 was not sent: ") || !strings.Contains(r.h.notice, c.want) {
			t.Errorf("%s: notice %q", c.to, r.h.notice)
		}
		for _, mail := range r.mailFile(t) {
			if mail.From != workspace.MailFromArbor || mail.To != "cx1" {
				t.Errorf("%s: mail %+v", c.to, mail)
			}
		}
		if left, _ := os.ReadDir(dir); len(left) != 0 {
			t.Errorf("%s: left %v", c.to, left)
		}
	}
	stray := filepath.Join(r.h.ws.MailDropRoot(), "notcodex")
	if err := os.MkdirAll(stray, 0o700); err != nil {
		t.Fatal(err)
	}
	r.dropMail(t, stray, project, "ag", "hi")
	runDrops(t, r.s, r.s.mailDropTick())
	if left, _ := os.ReadDir(stray); len(left) != 1 {
		t.Errorf("a folder of no listed Codex agent was read: %v", left)
	}
}

func TestAMessageLeftInAMailFolderIsKeptWhenTheMailboxCantTakeIt(t *testing.T) {
	r, now := heldRig(t)
	t.Setenv("FAKE_TMUX_OWN", "4242")
	project := r.cursor(t).ProjectID
	for i := 0; i < workspace.MaxMailPerAgent; i++ {
		r.postMail(t, project, "waiting", *now)
	}
	dir := r.codexSender(t, "cx1")
	r.dropMail(t, dir, project, "ag", "the tests pass")
	runDrops(t, r.s, r.s.mailDropTick())
	if !strings.Contains(r.h.notice, "Messages from cx1 to ag wait in cx1's mail folder: ag's mailbox is full") {
		t.Errorf("notice %q", r.h.notice)
	}
	if left, _ := os.ReadDir(dir); len(left) != 1 {
		t.Fatalf("left %v", left)
	}
	r.h.notice = ""
	runDrops(t, r.s, r.s.mailDropTick())
	if r.h.notice != "" {
		t.Errorf("said twice: %q", r.h.notice)
	}
	if _, err := r.h.ws.ChangeHeldMail(func(_ map[string]workspace.HeldMessage, mail *[]workspace.MailMessage) { *mail = nil }); err != nil {
		t.Fatal(err)
	}
	runDrops(t, r.s, r.s.mailDropTick())
	if mail := r.mailFile(t); len(mail) != 1 || mail[0].Text != "the tests pass" || mail[0].From != "cx1" {
		t.Errorf("mail %+v notice %q", mail, r.h.notice)
	}
	if left, _ := os.ReadDir(dir); len(left) != 0 {
		t.Errorf("left %v", left)
	}
}

func TestQuickSendsFromOneCodexAgentArriveInTheOrderTheyWereSent(t *testing.T) {
	r, _ := heldRig(t)
	t.Setenv("FAKE_TMUX_OWN", "4242")
	project := r.cursor(t).ProjectID
	dir := r.codexSender(t, "cx1")
	for i := 1; i <= 6; i++ {
		if _, err := workspace.LeaveMailDrop(dir, workspace.MailDrop{Project: project, To: "ag", Text: strconv.Itoa(i), At: r.s.now().UTC()}); err != nil {
			t.Fatal(err)
		}
	}
	runDrops(t, r.s, r.s.mailDropTick())
	mail := r.mailFile(t)
	var got []string
	for _, m := range mail {
		got = append(got, m.Text)
	}
	if strings.Join(got, ",") != "1,2,3,4,5,6" {
		t.Errorf("arrived %v, notice %q", got, r.h.notice)
	}
}

func TestDropsForAFullMailboxTakeNoSlotsAndWaitInOrder(t *testing.T) {
	r, now := heldRig(t)
	t.Setenv("FAKE_TMUX_OWN", "4242")
	project := r.cursor(t).ProjectID
	for i := 0; i < workspace.MaxMailPerAgent; i++ {
		r.postMail(t, project, "waiting", *now)
	}
	dir := r.codexSender(t, "cx1")
	for i := 1; i <= maxDropsPerTick+5; i++ {
		if _, err := workspace.LeaveMailDrop(dir, workspace.MailDrop{Project: project, To: "ag", Text: strconv.Itoa(i), At: r.s.now().UTC()}); err != nil {
			t.Fatal(err)
		}
	}
	runDrops(t, r.s, r.s.mailDropTick())
	if left, _ := os.ReadDir(dir); len(left) != maxDropsPerTick+5 {
		t.Fatalf("taken while the mailbox is full: %d left", len(left))
	}
	if _, err := r.h.ws.ChangeHeldMail(func(_ map[string]workspace.HeldMessage, mail *[]workspace.MailMessage) { *mail = nil }); err != nil {
		t.Fatal(err)
	}
	var got []string
	for i := 0; i < 6; i++ {
		runDrops(t, r.s, r.s.mailDropTick())
		mail := r.mailFile(t)
		for _, m := range mail {
			got = append(got, m.Text)
		}
		if _, err := r.h.ws.ChangeHeldMail(func(_ map[string]workspace.HeldMessage, mail *[]workspace.MailMessage) { *mail = nil }); err != nil {
			t.Fatal(err)
		}
	}
	var want []string
	for i := 1; i <= maxDropsPerTick+5; i++ {
		want = append(want, strconv.Itoa(i))
	}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("arrived %v", got)
	}
}

func TestThePickersCommandLineLeavesTheProfileOutWhereTheStartDoes(t *testing.T) {
	t.Setenv("CODEX_HOME", t.TempDir())
	old := tmuxdesk.MailRoot
	tmuxdesk.MailRoot = filepath.Join(t.TempDir(), "mail-drop")
	t.Cleanup(func() { tmuxdesk.MailRoot = old })
	project := t.TempDir()
	c := AgentChoice{startProgram: "codex", Where: "project folder", dir: project}
	if got := c.commandWord(); !strings.Contains(got, "arbor_worktree") {
		t.Fatalf("no profile with the mail folder: %q", got)
	}
	if err := os.MkdirAll(filepath.Join(project, ".codex"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, ".codex", "config.toml"), []byte("model = \"x\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := c.commandWord(); strings.Contains(got, "arbor_worktree") || !strings.Contains(got, "--sandbox workspace-write") {
		t.Errorf("a project with its own Codex config: %q", got)
	}
}
