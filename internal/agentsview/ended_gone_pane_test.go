package agentsview

import (
	"os"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

const personShellPane = "800\tz4\t%3\t/\t"

func (r *pollRig) pollWithPersonShell(t *testing.T, extraPanes ...string) {
	t.Helper()
	r.write(t)
	panes, err := os.ReadFile(r.panes)
	if err != nil {
		t.Fatal(err)
	}
	lines := append([]string{personShellPane}, extraPanes...)
	if err := os.WriteFile(r.panes, append(panes, []byte(strings.Join(lines, "\n")+"\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
	listed, err := os.ReadFile(r.sessions)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(r.sessions, append(listed, "z4\t0\t1\t1764000000\n"...), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := r.s.pollNow()
	if cmd == nil {
		t.Fatal("no poll started")
	}
	msg, ok := cmd().(ClaudePollMsg)
	if !ok || msg.Err != nil {
		t.Fatalf("poll: %+v", msg.Err)
	}
	r.s.handlePoll(msg)
}

func (r *pollRig) agentGoneShellLeft(t *testing.T) {
	t.Helper()
	delete(r.procs.starts, 4100)
	t.Setenv("FAKE_TMUX_GONE", "1")
	r.pollWithPersonShell(t)
}

func TestAnEndedAgentWithOnlyThePersonsShellLeftReadsEnded(t *testing.T) {
	r := endedRig(t, nil)
	r.agentGoneShellLeft(t)
	row := r.z4Row(t)
	if row.State != "ended" || row.Warn || row.Rank == RankNeedsYou {
		t.Fatalf("z4's row: state %q, warn %v, rank %v; want ended, not under needs you", row.State, row.Warn, row.Rank)
	}
	if d := r.s.UnlistedDetail(row); d.Reason != "z4 has ended" || !strings.Contains(d.Hint, "only a shell you opened is left") {
		t.Errorf("the right pane says %q, %q", d.Reason, d.Hint)
	}
}

func TestKeysOnAnEndedRowWithThePersonsShellNeverReachTheShell(t *testing.T) {
	r := endedRig(t, nil)
	r.agentGoneShellLeft(t)
	row := r.z4Row(t)
	for key, why := range r.keyWords(t) {
		if !strings.Contains(why, "z4 has ended") || strings.Contains(why, "starting") {
			t.Errorf("%s on z4's row says %q", key, why)
		}
	}
	r.s.PointAgentsAt(row.Key)
	for _, key := range []tea.KeyMsg{
		{Type: tea.KeyEnter},
		{Type: tea.KeyRunes, Runes: []rune("A")},
		{Type: tea.KeyRunes, Runes: []rune("1")},
		{Type: tea.KeyRunes, Runes: []rune("2")},
		{Type: tea.KeyRunes, Runes: []rune("r")},
		{Type: tea.KeyRunes, Runes: []rune("w")},
	} {
		r.s.handleAgentsKey(key)
	}
	if r.s.agents.Answer.Mode.On || r.s.ReplyOpen() {
		t.Fatal("a key opened an answer or a reply on an ended row")
	}
	log, err := os.ReadFile(os.Getenv("FAKE_TMUX_LOG"))
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(log), "\n") {
		for _, typing := range []string{"send-keys", "paste-buffer", "load-buffer", "set-buffer", "select-pane", "switch-client", "kill-pane", "kill-session"} {
			if strings.Contains(line, typing) {
				t.Errorf("tmux was asked %q by a key on the ended row", line)
			}
		}
	}
	if len(r.sidebar.toggles) != 0 {
		t.Error("a key showed the person's shell beside Arbor")
	}
}

func TestAnAgentWhosePaneStillExistsElsewhereIsNotEnded(t *testing.T) {
	r := endedRig(t, nil)
	delete(r.procs.starts, 4100)
	t.Setenv("FAKE_TMUX_GONE", "1")
	r.pollWithPersonShell(t, "801\tarbor\t%2\t/\t")
	if row := r.z4Row(t); row.State == "ended" {
		t.Fatalf("a pane that exists in another session reads ended: %+v", row)
	}
}

func TestADeadPaneNextToThePersonsShellReadsEnded(t *testing.T) {
	r := endedRig(t, nil)
	delete(r.procs.starts, 4100)
	t.Setenv("FAKE_TMUX_PANEINFO", "\t1\tclaude")
	r.pollWithPersonShell(t, "4100\tz4\t%2\t/\t")
	row := r.z4Row(t)
	if row.State != "ended" || row.Warn || row.Rank == RankNeedsYou {
		t.Fatalf("z4's row: state %q, warn %v, rank %v", row.State, row.Warn, row.Rank)
	}
}
