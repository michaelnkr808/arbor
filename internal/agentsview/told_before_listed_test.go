package agentsview

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

const paneTmux = `#!/bin/sh
if [ "$1" = "-u" ]; then shift; fi
if [ "$1" = display-message ]; then
  target=""; prev=""; fmt=""
  for a in "$@"; do
    if [ "$prev" = "-t" ]; then target="$a"; fi
    prev="$a"; fmt="$a"
  done
  case "$target" in
    %*)
      if [ -f "$PANE_TMUX_DIR/broken" ]; then echo "lost server" >&2; exit 1; fi
      if [ ! -f "$PANE_TMUX_DIR/$target" ]; then echo; exit 0; fi
      read -r pid session program < "$PANE_TMUX_DIR/$target"
      case "$fmt" in
        *session_name*pane_pid*|*pane_current_command*) ;;
        *session_name*) printf '%s\t%s\n' "$target" "$session"; exit 0 ;;
      esac
      FAKE_TMUX_OWN="$pid"
      FAKE_TMUX_PANEINFO=$(printf '%s\t%s\t%s\t%s' "$session" "$program" "$pid" "$program")
      export FAKE_TMUX_OWN FAKE_TMUX_PANEINFO
      ;;
  esac
fi
exec "$PANE_TMUX_FAKE" "$@"
`

type unlistedRig struct {
	*branchRig
	k     programs.Kind
	now   time.Time
	panes string
	pane  int
	typed error
}

func eachUnlisted(t *testing.T, run func(t *testing.T, r *unlistedRig)) {
	t.Helper()
	eachToldAgain(t, func(t *testing.T, b *branchRig, k programs.Kind) {
		r := &unlistedRig{branchRig: b, k: k, now: time.Now().Add(-48 * time.Hour), panes: t.TempDir(), pane: 4}
		fake, err := filepath.Abs("../tmuxdesk/testdata/fake-tmux.sh")
		if err != nil {
			t.Fatal(err)
		}
		bin := filepath.Join(t.TempDir(), "tmux")
		if err := os.WriteFile(bin, []byte(paneTmux), 0o755); err != nil {
			t.Fatal(err)
		}
		screen := filepath.Join(t.TempDir(), "screen")
		writeLines(t, screen, "busy")
		t.Setenv("PANE_TMUX_DIR", r.panes)
		t.Setenv("PANE_TMUX_FAKE", fake)
		t.Setenv("FAKE_TMUX_CAPTURE", screen)
		d := r.s.desk
		d.TmuxBin, d.Timeout = bin, 5*time.Second
		d.Getenv = func(string) string { return "" }
		d.ReadJob = func(_ context.Context, pid int) (tmuxdesk.Job, error) {
			return tmuxdesk.Job{PGID: pid, TPGID: pid, TTY: "ttys001"}, nil
		}
		a := &r.s.agents
		a.Polled, a.Now = true, func() time.Time { return r.now }
		a.Answer.Held.active = func(context.Context) (map[string]bool, error) { return map[string]bool{}, nil }
		r.s.SetCodexPromptTyper(func(context.Context, string, string) error { return r.typed })
		r.s.SetRestoreStart(func(_ context.Context, o tmuxdesk.StartOptions, _ int) (tmuxdesk.Started, bool, error) {
			_ = os.Remove(filepath.Join(r.panes, fmt.Sprintf("%%%d", r.pane)))
			r.pane++
			r.runs(t, r.pane, o.Name)
			return tmuxdesk.Started{Name: o.Name, Pane: r.paneID(), PID: r.pid()}, false, nil
		})
		r.lead(t, "again")
		r.runs(t, r.pane, "again")
		r.lists("again")
		run(t, r)
	})
}

func (r *unlistedRig) runs(t *testing.T, pane int, name string) {
	t.Helper()
	line := fmt.Sprintf("%d %s %s\n", 1000+pane, name, r.k.Program)
	if err := os.WriteFile(filepath.Join(r.panes, fmt.Sprintf("%%%d", pane)), []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
}

func (r *unlistedRig) paneID() string { return fmt.Sprintf("%%%d", r.pane) }

func (r *unlistedRig) pid() int { return 1000 + r.pane }

func (r *unlistedRig) lists(names ...string) {
	a := &r.s.agents
	a.CodexPanes, a.BasicPanes = nil, nil
	for _, name := range names {
		p := CodexPane{Name: name, Runtime: r.k.Runtime, State: CodexIdle, PaneID: r.paneID(), Path: r.alpha.Path, ProjectID: r.alpha.ID, ProjectName: r.alpha.Name, Found: true}
		if r.k.IsCodex() {
			a.CodexPanes = append(a.CodexPanes, p)
		} else {
			a.BasicPanes = append(a.BasicPanes, p)
		}
	}
}

func (r *unlistedRig) polls(t *testing.T, n int) {
	t.Helper()
	for range n {
		r.now = r.now.Add(heldRetryGap + time.Second)
		r.s.agents.Polls++
		cmd := r.s.heldTick()
		for i := 0; cmd != nil && i < 6; i++ {
			msg, ok := cmd().(heldMsg)
			if !ok {
				break
			}
			cmd = r.s.handleHeld(msg)
		}
		r.s.agents.Answer.Held.reading = false
	}
}

func (r *unlistedRig) waiting(t *testing.T) (held []workspace.HeldMessage, mail []workspace.MailMessage) {
	t.Helper()
	all, mail, problem := r.h.ws.LoadHeldMail()
	if problem != "" {
		t.Fatal(problem)
	}
	for _, e := range all {
		held = append(held, e)
	}
	return held, mail
}

func (r *unlistedRig) ways() map[string]func(t *testing.T) {
	ctx := context.Background()
	const name = "again"
	return map[string]func(t *testing.T){
		":restart": func(t *testing.T) {
			if _, err := r.s.ResumeAgent(ctx, r.k.Runtime, againConversation, r.alpha.Path, name, false); err != nil {
				t.Fatal(err)
			}
		},
		"w and back": func(t *testing.T) {
			if _, _, err := r.s.ResumePaused(ctx, r.k.Runtime, againConversation, r.alpha.Path, name, false); err != nil {
				t.Fatal(err)
			}
		},
		"R": func(t *testing.T) {
			if _, err := r.s.RestoreAgent(ctx, RestoreSpec{Runtime: r.k.Runtime, ID: againConversation, Dir: r.alpha.Path, Name: name, ProjectID: r.alpha.ID}); err != nil {
				t.Fatal(err)
			}
		},
		":close": func(t *testing.T) {
			r.h.resolved = tmuxdesk.StartOptions{Program: r.k.Program, PromptFile: promptFileWith(t, "You are Px. "+strings.Repeat("word ", 1586)+"end")}
			r.s.roles.mu.Lock()
			r.s.roles.by = map[string]roleRecord{name: {Role: "Px", Project: r.alpha.ID}}
			r.s.roles.mu.Unlock()
			var err error
			switch {
			case r.k.IsCodex():
				_, err = r.s.StartCodexFresh(ctx, r.alpha.Path, name, false, "", "")
			case r.k.IsGrok():
				_, err = r.s.StartGrokFresh(ctx, r.alpha.Path, name, againConversation)
			default:
				_, err = r.s.StartScreenFresh(ctx, r.k, r.alpha.Path, name, false, "")
			}
			if err != nil {
				t.Fatal(err)
			}
		},
	}
}

func eachUnlistedWay(t *testing.T, run func(t *testing.T, r *unlistedRig, way string, starts func(t *testing.T))) {
	t.Helper()
	for _, way := range []string{":restart", "w and back", "R", ":close"} {
		t.Run(way, func(t *testing.T) {
			eachUnlisted(t, func(t *testing.T, r *unlistedRig) { run(t, r, way, r.ways()[way]) })
		})
	}
}

func TestAProjectMessageWaitsForAListThatStillShowsTheRunBefore(t *testing.T) {
	eachUnlistedWay(t, func(t *testing.T, r *unlistedRig, way string, starts func(t *testing.T)) {
		starts(t)
		r.polls(t, 3)
		held, mail := r.waiting(t)
		if len(held) != 0 || len(mail) != 1 || mail[0].From != workspace.MailFromArbor || mail[0].Pane != r.paneID() {
			t.Fatalf("before the list knows it: held %+v, mail %+v, notice %q, log %q", held, mail, r.h.notice, r.h.logs)
		}
		if place, _, _ := r.h.ws.ToldPlace(r.alpha.ID, "again"); place != workspace.PlaceLead {
			t.Errorf("counts as %q", place)
		}
		r.lists()
		r.polls(t, 3)
		r.lists("again")
		r.polls(t, 1)
		held, mail = r.waiting(t)
		if len(held) != 1 || len(mail) != 0 || held[0].Pane != r.paneID() || held[0].Stopped != "" || !strings.Contains(held[0].Text, "for your information only") {
			t.Errorf("once listed: held %+v, mail %+v, notice %q", held, mail, r.h.notice)
		}
	})
}

func TestMailRightAfterARestartWaitsForTheList(t *testing.T) {
	eachUnlistedWay(t, func(t *testing.T, r *unlistedRig, way string, starts func(t *testing.T)) {
		starts(t)
		r.toldNow(t, true)
		m := workspace.MailMessage{ID: workspace.NewHeldID(), Project: r.alpha.ID, To: "again", From: "helper", Text: "the tests pass", At: r.now.UTC(), Pane: r.paneID(), PanePID: r.pid()}
		if err := r.h.ws.PostMail(m); err != nil {
			t.Fatal(err)
		}
		r.polls(t, 3)
		if held, mail := r.waiting(t); len(held) != 0 || len(mail) != 1 {
			t.Fatalf("held %+v, mail %+v, notice %q", held, mail, r.h.notice)
		}
		r.lists("again")
		r.polls(t, 1)
		if held, _ := r.waiting(t); len(held) != 1 || held[0].From != "helper" || held[0].Stopped != "" {
			t.Errorf("held %+v, notice %q", held, r.h.notice)
		}
	})
}

func TestMailWaitsWhileTmuxCantSayWhetherItsRunIsThere(t *testing.T) {
	eachUnlisted(t, func(t *testing.T, r *unlistedRig) {
		r.ways()[":restart"](t)
		broken := filepath.Join(r.panes, "broken")
		writeLines(t, broken, "")
		r.polls(t, 2)
		if held, mail := r.waiting(t); len(held) != 0 || len(mail) != 1 {
			t.Fatalf("held %+v, mail %+v, notice %q", held, mail, r.h.notice)
		}
		if err := os.Remove(broken); err != nil {
			t.Fatal(err)
		}
		r.lists("again")
		r.polls(t, 1)
		if held, _ := r.waiting(t); len(held) != 1 || held[0].Stopped != "" {
			t.Errorf("held %+v, notice %q", held, r.h.notice)
		}
	})
}

func TestMailForARunThatEndedOrWasStartedAgainStillGoes(t *testing.T) {
	eachUnlisted(t, func(t *testing.T, r *unlistedRig) {
		for name, newer := range map[string]bool{"ended": false, "a newer start is listed": true} {
			r.ways()[":restart"](t)
			r.toldNow(t, true)
			m := workspace.MailMessage{ID: workspace.NewHeldID(), Project: r.alpha.ID, To: "again", From: "helper", Text: "the tests pass", At: r.now.UTC(), Pane: r.paneID(), PanePID: r.pid()}
			if err := r.h.ws.PostMail(m); err != nil {
				t.Fatal(err)
			}
			old := r.pane
			r.ways()[":restart"](t)
			if newer {
				r.runs(t, old, "again")
			}
			r.lists("again")
			r.polls(t, 1)
			if held, mail := r.waiting(t); len(held) != 0 || len(mail) != 0 || !strings.Contains(r.h.notice, "was restarted since it was sent") {
				t.Errorf("%s: held %+v, mail %+v, notice %q", name, held, mail, r.h.notice)
			}
		}
	})
}

func TestAKeptFirstMessageWaitsForTheListToo(t *testing.T) {
	for name, listed := range map[string][]string{"the run before is listed": {"again"}, "nothing is listed": nil} {
		t.Run(name, func(t *testing.T) {
			eachUnlisted(t, func(t *testing.T, r *unlistedRig) {
				if r.k.FirstPrompt != programs.PromptTyped {
					t.Skip("its first message goes in with its start")
				}
				r.typed = tmuxdesk.ErrComposerNotShown
				r.h.resolved = tmuxdesk.StartOptions{Program: r.k.Program, PromptFile: promptFileWith(t, "You are Px.")}
				r.lists(listed...)
				if _, err := r.s.RestoreAgent(context.Background(), RestoreSpec{Runtime: r.k.Runtime, Dir: r.alpha.Path, Name: "again", ProjectID: r.alpha.ID, Role: "Px", NoConversation: true}); err != nil {
					t.Fatal(err)
				}
				r.polls(t, 3)
				held, _ := r.waiting(t)
				if len(held) != 1 || !held[0].First || held[0].Stopped != "" && !held[0].Gone {
					t.Fatalf("before the list knows it: held %+v, notice %q", held, r.h.notice)
				}
				r.lists("again")
				r.polls(t, 2)
				if held, _ := r.waiting(t); len(held) != 1 || held[0].Stopped != "" || held[0].State != workspace.HeldWaiting {
					t.Errorf("once listed: held %+v, notice %q", held, r.h.notice)
				}
			})
		})
	}
}
