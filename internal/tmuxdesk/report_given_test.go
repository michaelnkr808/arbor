package tmuxdesk

import (
	"context"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/codexcli"
	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestTheReportAnAgentWasGivenIsReadOnlyFromThisHomesOwnLine(t *testing.T) {
	d := New()
	d.ReportHome = filepath.Join(t.TempDir(), "a home, with a comma")
	k := programs.ByID(programs.IDCodex)
	l := k.Launch()
	words := func(line ...string) []string { return l.ReportWords(line) }
	ours := func(home string) []string {
		return ReportCommand("/opt/arbor", home, Report{Name: "abc", Key: "made-up"})
	}
	nested := func(line []string) []string {
		list := strings.TrimPrefix(words(line...)[1], l.ReportKey+"=")
		return words("/opt/helper", "turn-ended", codexcli.PreviousNotify, list)
	}
	given := words(ours(d.ReportHome)...)
	wrong := ours(d.ReportHome)
	wrong[1] = "other-word"
	for name, c := range map[string]struct {
		argv []string
		want string
	}{
		"as Arbor starts it":        {append([]string{"codex"}, given...), "abc"},
		"after other words":         {append([]string{"codex", "-m", "x", "-c", "a=1"}, given...), "abc"},
		"after the person's notify": {append([]string{"codex"}, nested(ours(d.ReportHome))...), "abc"},
		"another home":              {append([]string{"codex"}, words(ours(t.TempDir())...)...), ""},
		"another home after theirs": {append([]string{"codex"}, nested(ours(t.TempDir()))...), ""},
		"in the first message":      {append([]string{"codex", "--"}, given...), ""},
		"another notify wins":       {slices.Concat([]string{"codex"}, given, words("/opt/helper", "done")), ""},
		"another command of Arbor":  {append([]string{"codex"}, words(wrong...)...), ""},
		"cut short":                 {append([]string{"codex"}, words(ours(d.ReportHome)[:6]...)...), ""},
		"not a list":                {[]string{"codex", l.ReportFlag, l.ReportKey + "=abc"}, ""},
		"no report":                 {[]string{"codex"}, ""},
		"nothing":                   {nil, ""},
	} {
		if got := d.ReportGiven(k, c.argv); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
	for _, other := range programs.All() {
		if other.Launch().ReportKey == "" {
			if got := d.ReportGiven(other, append([]string{other.Program}, given...)); got != "" {
				t.Errorf("%s has no report and read %q", other.Name, got)
			}
		}
	}
	d.ReportHome = ""
	if got := d.ReportGiven(k, append([]string{"codex"}, given...)); got != "" {
		t.Errorf("an Arbor with no home read %q", got)
	}
}

func TestAPaneIsArborsStartOnlyWhileItsNoteNamesTheProcessItRuns(t *testing.T) {
	f := newFoundShell(t)
	pane, pidText, _ := strings.Cut(f.run("new-session", "-d", "-s", "lyra", "-P", "-F", "#{pane_id} #{pane_pid}",
		"/bin/sh", "-c", "sleep 300; true", "x", `notify=["a","b, c"]`), " ")
	pid, err := strconv.Atoi(pidText)
	if err != nil {
		t.Fatal(err)
	}
	started := func(pane string, pid int) bool { return f.d.StartedPane(context.Background(), pane, pid) }
	if started(pane, pid) {
		t.Error("a pane with no note")
	}
	f.run("set-option", "-p", "-F", "-t", pane, pidOption, pidStampFormat)
	if !started(pane, pid) {
		t.Fatalf("a pane with its note was not taken: %q", f.run("show-options", "-p", "-t", pane))
	}
	if started(f.pane, pid) || started(pane, f.pid) || started("%999", pid) || started("x", pid) || started(pane, 0) {
		t.Error("another pane or another process was taken")
	}
	f.run("respawn-pane", "-k", "-t", pane, "sleep", "300")
	now, err := strconv.Atoi(f.run("display-message", "-p", "-t", pane, "#{pane_pid}"))
	if err != nil || now == pid {
		t.Fatalf("the pane runs %d after a respawn: %v", now, err)
	}
	if started(pane, now) || started(pane, pid) {
		t.Error("a pane that runs something else by hand was taken on the old note")
	}
}
