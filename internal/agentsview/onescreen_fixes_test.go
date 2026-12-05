package agentsview

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tokens"
)

// ownersTmux pretends the owner's tmux has prefix C-a and h/Left on
// select-pane -L (the fake tmux reads these two variables).
func ownersTmux(t *testing.T) {
	t.Helper()
	keys := filepath.Join(t.TempDir(), "keys")
	if err := os.WriteFile(keys, []byte("bind-key -r -T prefix h select-pane -L\nbind-key -r -T prefix Left select-pane -L\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_TMUX_KEYS", keys)
	t.Setenv("FAKE_TMUX_PREFIX", "C-a")
}

// the shown agent's header is board A's line, with the context
// figure left out when it is unknown.
func TestOneScreenShownAgentHeaderMatchesBoardA(t *testing.T) {
	if got := labelBorderOne("F", "auth-fix", "alpha", "feat/auth", "38k"); got != " F · auth-fix · alpha · feat/auth · ctx 38k " {
		t.Errorf("header = %q", got)
	}
	if got := labelBorderOne("F", "auth-fix", "alpha", "", ""); got != " F · auth-fix · alpha " {
		t.Errorf("header without branch and ctx = %q", got)
	}
	if got := labelBorderOne("", "a#b", "", "", "6%"); got != " ab · ctx 6% " {
		t.Errorf("header without a letter = %q", got)
	}

	ownersTmux(t)
	r, fs := labelRig(t)
	r.s.agents.Tokens = map[string]tokens.Figure{"claude:s2": {Tokens: 38000}}
	fs.outcome = tmuxdesk.Shown
	r.s.syncLabels()
	l2 := r.s.LabelOf("claude:s2")
	if _, used := r.key(l2); !used {
		t.Fatal("letter not used")
	}
	if len(fs.labels) != 1 {
		t.Fatalf("labels = %q", fs.labels)
	}
	got := fs.labels[0]
	if !strings.HasPrefix(got, " "+l2+" · bg · alpha") || !strings.HasSuffix(got, " · ctx 38k ") || strings.Contains(got, "back to Arbor") {
		t.Errorf("one screen header = %q", got)
	}
}

// after showing an agent the notice is one short phrase with the
// owner's own prefix and key (never a hardcoded Ctrl-b).
func TestOneScreenWayBackNoticeIsShortAndReadFromTmux(t *testing.T) {
	ownersTmux(t)
	r, fs := labelRig(t)
	fs.outcome = tmuxdesk.Shown
	r.s.syncLabels()
	if _, used := r.key(r.s.LabelOf("claude:s2")); !used {
		t.Fatal("letter not used")
	}
	got := r.h.notice
	if !strings.HasPrefix(got, "Ctrl-a ") || !strings.HasSuffix(got, " back to the list") || strings.Contains(got, "Ctrl-b") || strings.Contains(got, "\n") || len(got) > 40 {
		t.Errorf("notice = %q, want something like \"Ctrl-a h back to the list\"", got)
	}

}
