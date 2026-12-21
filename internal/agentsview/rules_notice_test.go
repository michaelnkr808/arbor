package agentsview

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func leftOutCases() map[string]struct {
	setup func(t *testing.T, home string)
	why   string
} {
	pipe := func(t *testing.T, path string) {
		if err := syscall.Mkfifo(path, 0o600); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if f, err := os.OpenFile(path, os.O_WRONLY|syscall.O_NONBLOCK, 0); err == nil {
				f.Close()
			}
		})
	}
	return map[string]struct {
		setup func(t *testing.T, home string)
		why   string
	}{
		"too large": {func(t *testing.T, home string) {
			writeRules(t, filepath.Join(home, "rules.md"), bytes.Repeat([]byte("x"), 64*1024+1))
		}, "rules.md is larger than 64 KiB, so it was left out"},
		"a link out of the home": {func(t *testing.T, home string) {
			out := filepath.Join(t.TempDir(), "rules.md")
			writeRules(t, out, []byte("Outside.\n"))
			if err := os.Symlink(out, filepath.Join(home, "rules.md")); err != nil {
				t.Fatal(err)
			}
		}, "rules.md links outside Arbor's home, so it was left out"},
		"unreadable": {func(t *testing.T, home string) {
			path := filepath.Join(home, "rules.md")
			writeRules(t, path, []byte("A rule.\n"))
			if err := os.Chmod(path, 0); err != nil {
				t.Fatal(err)
			}
			if f, err := os.Open(path); err == nil {
				f.Close()
				t.Skip("this user can read a file with no permissions")
			}
		}, "rules.md can't be read, so it was left out"},
		"a named pipe": {func(t *testing.T, home string) {
			pipe(t, filepath.Join(home, "rules.md"))
		}, "rules.md is a named pipe, not a file, so it was left out"},
		"a link to a named pipe": {func(t *testing.T, home string) {
			p := filepath.Join(home, "notes", "pipe")
			if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
				t.Fatal(err)
			}
			pipe(t, p)
			if err := os.Symlink(p, filepath.Join(home, "rules.md")); err != nil {
				t.Fatal(err)
			}
		}, "rules.md is a named pipe, not a file, so it was left out"},
		"not UTF-8": {func(t *testing.T, home string) {
			writeRules(t, filepath.Join(home, "rules.md"), []byte("a \xff b"))
		}, "rules.md is not UTF-8 text, so it was left out"},
		"a folder": {func(t *testing.T, home string) {
			if err := os.MkdirAll(filepath.Join(home, "rules.md"), 0o700); err != nil {
				t.Fatal(err)
			}
		}, "rules.md is a folder, not a file, so it was left out"},
	}
}

func finishWithin[T any](t *testing.T, f func() T) T {
	t.Helper()
	done := make(chan T, 1)
	go func() { done <- f() }()
	select {
	case v := <-done:
		return v
	case <-time.After(10 * time.Second):
		t.Fatal("the start did not finish")
	}
	var zero T
	return zero
}

func TestTheStatusLineSaysWhyTheRulesWereLeftOut(t *testing.T) {
	starts := map[string]func(t *testing.T, r *branchRig) (name, final string){
		"plain": func(t *testing.T, r *branchRig) (string, string) {
			return pickerStart(t, r, tmuxdesk.StartOptions{Name: "w1"})
		},
		"identity": func(t *testing.T, r *branchRig) (string, string) {
			return pickerStart(t, r, tmuxdesk.StartOptions{Name: "rev", PromptFile: identityFile(t)})
		},
		"lead": func(t *testing.T, r *branchRig) (string, string) {
			if err := r.h.ws.SetProjectLead(r.alpha.ID, "plan"); err != nil {
				t.Fatal(err)
			}
			return pickerStart(t, r, tmuxdesk.StartOptions{Name: "plan"})
		},
		"restart and w": func(t *testing.T, r *branchRig) (string, string) {
			return againStart(t, r, "back", "Resumed back, continuing its own conversation", func(s *State) (Restored, error) {
				st, err := s.ResumeAgent(context.Background(), tree.RuntimeClaude, "conv", r.alpha.Path, "back", false)
				return Restored{Name: st.Name, Pane: st.Pane, PID: st.PID}, err
			})
		},
		"close": func(t *testing.T, r *branchRig) (string, string) {
			return againStart(t, r, "back", "Typed /close into back", func(s *State) (Restored, error) {
				st, err := s.StartFresh(context.Background(), r.alpha.Path, "back", false)
				return Restored{Name: st.Name, Pane: st.Pane, PID: st.PID}, err
			})
		},
		"R": func(t *testing.T, r *branchRig) (string, string) {
			return againStart(t, r, "back", "Restored back, continuing its own conversation.", func(s *State) (Restored, error) {
				res, err := s.RestoreAgent(context.Background(), RestoreSpec{Runtime: tree.RuntimeClaude, ID: "conv", Dir: r.alpha.Path, Name: "back", ProjectID: r.alpha.ID})
				return res, err
			})
		},
	}
	for reason, c := range leftOutCases() {
		for kind, start := range starts {
			t.Run(reason+"/"+kind, func(t *testing.T) {
				r := newBranchRig(t, tree.RuntimeClaude)
				r.h.home = t.TempDir()
				writeLines(t, filepath.Join(claudeSessionDir(r.h.home, r.alpha.Path), "conv.jsonl"), `{}`)
				r.s.SetOutsideOps(t.TempDir(), onlyArborRuns, nil)
				r.s.SetRestoreStart(func(_ context.Context, o tmuxdesk.StartOptions, _ int) (tmuxdesk.Started, bool, error) {
					return tmuxdesk.Started{Name: o.Name, Pane: "%5", PID: 55}, true, nil
				})
				c.setup(t, r.h.ws.Home())
				name, final := start(t, r)
				want := name + " started without your rules: " + c.why
				if !strings.Contains(final, want) {
					t.Errorf("final status line %q, want it to say %q", final, want)
				}
			})
		}
	}
}

func pickerStart(t *testing.T, r *branchRig, opts tmuxdesk.StartOptions) (string, string) {
	t.Helper()
	opts.Dir = r.alpha.Path
	cmd := r.s.startAgentWith(opts, r.alpha.ID, "", false, "")
	msg := finishWithin(t, func() tea.Msg { return cmd() })
	r.s.AfterUpdate()
	r.s.Update(msg)
	r.s.AfterUpdate()
	if !strings.HasPrefix(r.h.notice, "Started "+opts.Name) {
		t.Errorf("the start's own notice is gone: %q", r.h.notice)
	}
	return opts.Name, r.h.notice
}

func againStart(t *testing.T, r *branchRig, name, settled string, start func(s *State) (Restored, error)) (string, string) {
	t.Helper()
	type out struct {
		res Restored
		err error
	}
	got := finishWithin(t, func() out {
		res, err := start(r.s)
		return out{res, err}
	})
	if got.err != nil || got.res.Name == "" {
		t.Fatalf("start again: %+v %v", got.res, got.err)
	}
	r.s.AfterUpdate()
	r.s.NoteRestarted(RestoreSpec{Runtime: tree.RuntimeClaude, Dir: r.alpha.Path, Name: name, ProjectID: r.alpha.ID}, got.res)
	r.h.notice = settled
	r.s.AfterUpdate()
	if !strings.HasPrefix(r.h.notice, strings.TrimSuffix(settled, ".")) {
		t.Errorf("the start's own notice is gone: %q", r.h.notice)
	}
	return got.res.Name, r.h.notice
}

func TestAFailedStartLeavesNoReasonForTheNextStartOfItsName(t *testing.T) {
	for _, c := range []struct {
		what, name string
		next       func(t *testing.T, r *branchRig, settle func(tmuxdesk.StartOptions, string) string, path string) string
	}{
		{"codex", "w1", func(t *testing.T, r *branchRig, settle func(tmuxdesk.StartOptions, string) string, _ string) string {
			return settle(tmuxdesk.StartOptions{Program: tmuxdesk.ProgramCodex, Name: "w1", Dir: r.alpha.Path}, r.alpha.ID)
		}},
		{"personal", "w1", func(t *testing.T, r *branchRig, settle func(tmuxdesk.StartOptions, string) string, _ string) string {
			return settle(tmuxdesk.StartOptions{Name: "w1", Dir: t.TempDir()}, workspace.PersonalID)
		}},
		{"branch", "try-the-other-way", func(t *testing.T, r *branchRig, _ func(tmuxdesk.StartOptions, string) string, _ string) string {
			r.branch(t, "try the other way")
			r.s.AfterUpdate()
			return r.h.notice
		}},
		{"claude with good rules", "w1", func(t *testing.T, r *branchRig, settle func(tmuxdesk.StartOptions, string) string, path string) string {
			writeRules(t, path, []byte("A rule.\n"))
			return settle(tmuxdesk.StartOptions{Name: "w1", Dir: r.alpha.Path}, r.alpha.ID)
		}},
	} {
		t.Run(c.what, func(t *testing.T) {
			r := newBranchRig(t, tree.RuntimeClaude)
			path := filepath.Join(r.h.ws.Home(), "rules.md")
			if err := os.MkdirAll(path, 0o700); err != nil {
				t.Fatal(err)
			}
			settle := func(opts tmuxdesk.StartOptions, project string) string {
				t.Helper()
				cmd := r.s.startAgentWith(opts, project, "", false, "")
				msg := finishWithin(t, func() tea.Msg { return cmd() })
				r.s.AfterUpdate()
				r.s.Update(msg)
				r.s.AfterUpdate()
				return r.h.notice
			}
			r.failAt = true
			if got := settle(tmuxdesk.StartOptions{Name: c.name, Dir: r.alpha.Path}, r.alpha.ID); strings.Contains(got, "without your rules") {
				t.Errorf("a start that failed says its rules were left out: %q", got)
			}
			r.failAt = false
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if notice := c.next(t, r, settle, path); strings.Contains(notice, "without your rules") {
				t.Errorf("%s start after a failed one: %q", c.what, notice)
			}
		})
	}
}

func TestResumingAnAgentArborDidNotStartSaysWhyOnce(t *testing.T) {
	r := newBranchRig(t, tree.RuntimeClaude)
	r.h.home = t.TempDir()
	writeLines(t, filepath.Join(claudeSessionDir(r.h.home, r.alpha.Path), "conv.jsonl"), `{}`)
	r.s.SetOutsideOps(t.TempDir(), onlyArborRuns, nil)
	r.s.SetRestoreStart(func(_ context.Context, o tmuxdesk.StartOptions, _ int) (tmuxdesk.Started, bool, error) {
		return tmuxdesk.Started{Name: o.Name, Pane: "%5", PID: 55}, true, nil
	})
	if err := os.MkdirAll(filepath.Join(r.h.ws.Home(), "rules.md"), 0o700); err != nil {
		t.Fatal(err)
	}
	_, final := againStart(t, r, "mine", "Resumed mine in ~/alpha, continuing its own conversation", func(s *State) (Restored, error) {
		st, err := s.ResumeAgent(context.Background(), tree.RuntimeClaude, "conv", r.alpha.Path, "mine", false)
		return Restored{Name: st.Name, Pane: st.Pane, PID: st.PID}, err
	})
	if want := "mine started without your rules: rules.md is a folder, not a file, so it was left out"; strings.Count(final, want) != 1 {
		t.Errorf("final status line %q, want it once: %q", final, want)
	}
	r.h.notice = "Something else"
	r.s.NoteRestarted(RestoreSpec{Runtime: tree.RuntimeClaude, Dir: r.alpha.Path, Name: "mine", ProjectID: r.alpha.ID}, Restored{Name: "mine", Pane: "%7", PID: 4242})
	r.s.AfterUpdate()
	if r.h.notice != "Something else" {
		t.Errorf("the reason came back: %q", r.h.notice)
	}
}
