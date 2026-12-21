package tmuxdesk

import (
	"context"
	"strings"
	"testing"
)

const keptOpenWords = "another pane keeps the tmux session exp open"

func projectMark(run func(...string) string, session string) string {
	return strings.TrimSpace(run("show-options", "-t", "="+session+":", "-qv", ProjectOption))
}

func TestARestartBesideAPersonsPaneSaysWhyAndLeavesThePane(t *testing.T) {
	for _, add := range [][]string{
		{"split-window", "-d", "-t", "=exp:", "-P", "-F", "#{pane_id} #{pane_pid}", "sleep", "600"},
		{"new-window", "-d", "-t", "=exp:", "-P", "-F", "#{pane_id} #{pane_pid}", "sleep", "600"},
	} {
		t.Run(add[0], func(t *testing.T) {
			d, run := privateDesk(t)
			ctx := context.Background()
			dir := t.TempDir()
			st, err := d.StartRecorded(ctx, StartOptions{Name: "exp", Dir: dir, ProjectID: "proj-1"})
			if err != nil {
				t.Fatal(err)
			}
			own := strings.TrimSpace(run(add...))
			if out, err := d.StopStarted(ctx, st.Name, st.Pane, st.PID); err != nil || out != Stopped {
				t.Fatalf("stop = %v %v", out, err)
			}
			again, reused, err := d.RestoreRecorded(ctx, StartOptions{Name: "exp", Dir: dir, NoLeftover: true, ProjectID: "proj-1"}, st.PID)
			if err != nil {
				t.Fatal(err)
			}
			if again.Name != "exp-2" || reused {
				t.Fatalf("came back as %q (reused %v), want exp-2 in a new session", again.Name, reused)
			}
			if again.Left != "exp" || !strings.Contains(again.Note, keptOpenWords) {
				t.Errorf("started = %+v, want it to say another pane keeps exp open", again)
			}
			if got := strings.TrimSpace(run("list-panes", "-s", "-t", "=exp", "-F", "#{pane_id} #{pane_pid}")); got != own {
				t.Errorf("the person's session now has panes %q, want only %q", got, own)
			}
			if got := projectMark(run, "exp"); got != "proj-1" {
				t.Errorf("the person's session project mark = %q, want it left as it was", got)
			}
		})
	}
}

func TestACloseBesideAPersonsIdleShellLeavesTheShell(t *testing.T) {
	d, run := privateDesk(t)
	ctx := context.Background()
	dir := t.TempDir()
	home := leftoverHome
	leftoverHome = func() string { return "" }
	defer func() { leftoverHome = home }()
	st, err := d.StartRecorded(ctx, StartOptions{Name: "exp", Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	own := strings.TrimSpace(run("split-window", "-d", "-t", "=exp:", "-c", dir, "-P", "-F", "#{pane_id} #{pane_pid}"))
	if out, err := d.StopStarted(ctx, st.Name, st.Pane, st.PID); err != nil || out != Stopped {
		t.Fatalf("stop = %v %v", out, err)
	}
	again, reused, err := d.RestoreRecorded(ctx, StartOptions{Name: "exp", Dir: dir}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if reused || again.Name != "exp-2" || !strings.Contains(again.Note, keptOpenWords) {
		t.Errorf("started = %+v (reused %v), want exp-2 beside the person's shell, saying why", again, reused)
	}
	if got := strings.TrimSpace(run("list-panes", "-s", "-t", "=exp", "-F", "#{pane_id} #{pane_pid}")); got != own {
		t.Errorf("the person's shell is now %q, want %q untouched", got, own)
	}
}

func TestOtherReasonsForATakenNameSayNothingNew(t *testing.T) {
	cases := []struct {
		name  string
		setup func(t *testing.T, d *Desk, run func(...string) string, dir string)
		opts  StartOptions
	}{
		{"another project's live agent", func(t *testing.T, d *Desk, run func(...string) string, dir string) {
			if _, err := d.StartRecorded(context.Background(), StartOptions{Name: "exp", Dir: t.TempDir(), ProjectID: "proj-1"}); err != nil {
				t.Fatal(err)
			}
		}, StartOptions{Name: "exp", NoLeftover: true, ProjectID: "proj-2"}},
		{"a one-pane session the person made", func(t *testing.T, d *Desk, run func(...string) string, dir string) {
			run("new-session", "-d", "-s", "exp", "sleep", "600")
			run("set-option", "-t", "=exp:", ProjectOption, "proj-1")
		}, StartOptions{Name: "exp", ProjectID: "proj-1"}},
		{"one idle shell in the agent's folder", func(t *testing.T, d *Desk, run func(...string) string, dir string) {
			run("new-session", "-d", "-s", "exp", "-c", dir)
			run("set-option", "-t", "=exp:", ProjectOption, "proj-1")
		}, StartOptions{Name: "exp", NoLeftover: true, ProjectID: "proj-1"}},
		{"a project mark and two panes but no stop", func(t *testing.T, d *Desk, run func(...string) string, dir string) {
			run("new-session", "-d", "-s", "exp", "sleep", "600")
			run("split-window", "-d", "-t", "=exp:", "sleep", "600")
			run("set-option", "-t", "=exp:", ProjectOption, "proj-1")
		}, StartOptions{Name: "exp", NoLeftover: true, ProjectID: "proj-1"}},
		{"a stop mark naming a pane that still runs", func(t *testing.T, d *Desk, run func(...string) string, dir string) {
			pane := strings.TrimSpace(run("new-session", "-d", "-s", "exp", "-P", "-F", "#{pane_id}", "sleep", "600"))
			run("split-window", "-d", "-t", "=exp:", "sleep", "600")
			run("set-option", "-t", "=exp:", ProjectOption, "proj-1")
			run("set-option", "-t", "=exp:", "@arbor-left", pane)
		}, StartOptions{Name: "exp", NoLeftover: true, ProjectID: "proj-1"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d, run := privateDesk(t)
			dir := t.TempDir()
			c.setup(t, d, run, dir)
			before := run("list-panes", "-s", "-t", "=exp", "-F", "#{pane_id} #{pane_pid}")
			mark := projectMark(run, "exp")
			o := c.opts
			o.Dir = dir
			again, _, err := d.RestoreRecorded(context.Background(), o, 0)
			if err != nil {
				t.Fatal(err)
			}
			if again.Name != "exp-2" || again.Note != "" || again.Left != "" {
				t.Errorf("started = %+v, want exp-2 with no note and nothing left", again)
			}
			if got := run("list-panes", "-s", "-t", "=exp", "-F", "#{pane_id} #{pane_pid}"); got != before {
				t.Errorf("session exp changed: %q, was %q", got, before)
			}
			if got := projectMark(run, "exp"); got != mark {
				t.Errorf("session exp project mark = %q, was %q", got, mark)
			}
		})
	}
}
