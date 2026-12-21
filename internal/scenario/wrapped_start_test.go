package scenario

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func wrappedClaudeDesk(t *testing.T) (*Desk, string) {
	t.Helper()
	return wrappedClaudeDeskWith(t, nil)
}

func wrappedClaudeDeskWith(t *testing.T, more func(t *testing.T, d *Desk, dir string)) (*Desk, string) {
	t.Helper()
	t.Parallel()
	d := New(t, bins)
	wrapDir := filepath.Join(d.Root, "wrap")
	if err := os.MkdirAll(wrapDir, 0o755); err != nil {
		t.Fatal(err)
	}
	program, err := os.ReadFile(filepath.Join(d.bins.Dir, "claude"))
	if err != nil {
		t.Fatal(err)
	}
	realProgram := filepath.Join(d.Root, "realbin", "claude.real")
	if err := os.MkdirAll(filepath.Dir(realProgram), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(realProgram, program, 0o755); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\n" + shQuote(realProgram) + " \"$@\"\nexit $?\n"
	if err := os.WriteFile(filepath.Join(wrapDir, "claude"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if more != nil {
		more(t, d, wrapDir)
	}
	d.env[0] = "PATH=" + wrapDir + ":" + strings.TrimPrefix(d.env[0], "PATH=")
	pane := d.StartArbor("main")
	toList(d, pane)
	return d, pane
}

func startAgentInFolder(d *Desk, pane string) string {
	d.T.Helper()
	before := len(d.Agents())
	d.Press(pane, "c", "the start picker", func(s string) bool { return strings.Contains(s, "Start an agent") })
	s := d.Press(pane, "Enter", "the name question", func(s string) bool { return nameLine.MatchString(s) })
	name := nameLine.FindStringSubmatch(s)[1]
	d.Keys(pane, "C-f")
	d.Wait("agent "+name+" to run", Timeout, func() bool { return len(d.Agents()) > before && d.HasSession(name) })
	waitRow(d, pane, name, "idle")
	return name
}

func besideArbor(d *Desk, arbor, pane string) bool {
	window := ""
	for _, p := range d.Panes() {
		if p.ID == arbor {
			window = p.Window
		}
	}
	for _, p := range d.Panes() {
		if p.ID == pane {
			return window != "" && p.Window == window
		}
	}
	return false
}

func originIn(d *Desk, name string) string {
	d.T.Helper()
	code, out := inLeadPane(d, "main", "list", "--json")
	if code != 0 {
		d.T.Fatalf("arbor list --json: exit %d\n%s", code, out)
	}
	var list struct {
		Agents []struct {
			Name   string `json:"name"`
			Origin string `json:"origin"`
		} `json:"agents"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &list); err != nil {
		d.T.Fatalf("arbor list --json: %v\n%s", err, out)
	}
	origin := ""
	for _, a := range list.Agents {
		if a.Name == name {
			if origin != "" {
				d.T.Errorf("arbor list --json names %s twice\n%s", name, out)
			}
			origin = a.Origin
		}
	}
	return origin
}

func oneWrappedRecord(d *Desk, pane, name string) {
	d.T.Helper()
	a, p, ok := agentIn(d, name)
	if !ok || a.PID == p.PID {
		d.T.Fatalf("%s: the stand-in is not a child of its pane's wrapper (stand-in %+v, pane %+v)\n%s", name, a, p, d.Dump())
	}
	var recs []map[string]any
	defer func() {
		if d.T.Failed() {
			d.T.Logf("%s: stand-in %d in pane %s pid %d; records %v; origin rows %s", name, a.PID, p.ID, p.PID, recs, listRows(d.Screen(pane)))
		}
	}()
	d.Wait("one record of "+name+" holding its pane and its claude", Timeout, func() bool {
		recs = recordsOf(d, name)
		return len(recs) == 1 && recs[0]["tmux_pid"] == float64(p.PID) && recs[0]["agent_pid"] == float64(a.PID)
	})
	d.WaitScreen(pane, "the list to show "+name+" once", func(s string) bool { return len(rowsOf(s, name)) == 1 })
	if got := originIn(d, name); got != "arbor" {
		d.T.Errorf("origin of %s is %q, want arbor", name, got)
	}
	if recs := recordsOf(d, name); len(recs) != 1 {
		d.T.Errorf("records of %s: %v", name, recs)
	}
}

func TestWrappedFolderStartOpensRepliesAndHasOneRecordThroughItsFirstPause(t *testing.T) {
	d, pane := wrappedClaudeDesk(t)
	name := startAgentInFolder(d, pane)
	oneWrappedRecord(d, pane, name)
	_, agentPane, _ := agentIn(d, name)
	selectRow(d, pane, name)
	d.Keys(pane, "Enter")
	d.Wait(name+" open beside Arbor", Timeout, func() bool { return besideArbor(d, pane, agentPane.ID) })
	d.Keys(pane, "Enter")
	d.Wait(name+" back in its own session", Timeout, func() bool { _, p, ok := agentIn(d, name); return ok && p.ID == agentPane.ID })
	reply(d, pane, name, "first message for "+name)

	pause(d, pane, name)
	d.Wait("the pane of "+name+" to close", Timeout, func() bool {
		for _, p := range d.Panes() {
			if p.Session == name {
				return false
			}
		}
		return len(d.Agents()) == 0
	})
	if recs := recordsOf(d, name); len(recs) != 1 || recs[0]["paused"] != true {
		t.Errorf("records of %s after w paused it: %v", name, recs)
	}

	d.Keys(pane, "q")
	d.Wait("Arbor to quit or ask", Timeout, func() bool {
		return !d.HasSession("main") || strings.Contains(d.Screen(pane), "Quit anyway? y/n")
	})
	if d.HasSession("main") {
		d.Keys(pane, "y")
	}
	d.Wait("Arbor to quit", Timeout, func() bool { return !d.HasSession("main") })
	pane = d.StartArbor("main")
	toList(d, pane)
	listRow(d, pane, name, "paused")
	d.WaitScreen(pane, "the list to show "+name+" once", func(s string) bool { return len(rowsOf(s, name)) == 1 })
	if recs := recordsOf(d, name); len(recs) != 1 || recs[0]["paused"] != true {
		t.Errorf("records of %s after the reopen: %v", name, recs)
	}
}

func earlyStartTimes(t *testing.T, d *Desk, dir string) {
	t.Helper()
	real, err := exec.LookPath("ps")
	if err != nil {
		t.Fatal(err)
	}
	shift := `perl -MTime::Local -pe 'BEGIN{@M=qw(Jan Feb Mar Apr May Jun Jul Aug Sep Oct Nov Dec);@D=qw(Sun Mon Tue Wed Thu Fri Sat);%m=map{$M[$_]=>$_}0..11} s/\b(Sun|Mon|Tue|Wed|Thu|Fri|Sat) (Jan|Feb|Mar|Apr|May|Jun|Jul|Aug|Sep|Oct|Nov|Dec) +(\d+) (\d\d):(\d\d):(\d\d) (\d{4})\b/my @g=gmtime(timegm($6,$5,$4,$3,$m{$2},$7)-2);sprintf("%s %s %2d %02d:%02d:%02d %d",$D[$g[6]],$M[$g[4]],$g[3],$g[2],$g[1],$g[0],$g[5]+1900)/ge'`
	script := "#!/bin/sh\nout=$(" + shQuote(real) + " \"$@\")\ncode=$?\n[ -n \"$out\" ] && printf '%s\\n' \"$out\" | " + shift + "\nexit $code\n"
	if err := os.WriteFile(filepath.Join(dir, "ps"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	d.env = append(d.env, "ARBOR_SCENARIO_TRUE_PS="+real)
}

func TestWrappedFolderStartWithEarlyStartTimes(t *testing.T) {
	d, pane := wrappedClaudeDeskWith(t, earlyStartTimes)
	name := startAgentInFolder(d, pane)
	oneWrappedRecord(d, pane, name)
}

func TestAWrappedRelaunchIsArborsOwnByItsMarks(t *testing.T) {
	d, pane := wrappedClaudeDesk(t)
	name := startAgentInFolder(d, pane)
	oneWrappedRecord(d, pane, name)
	old, _, _ := agentIn(d, name)
	line := argsOf(t, old.PID)
	i := strings.Index(line, "claude.real ")
	if i < 0 {
		t.Fatalf("no claude.real in %q", line)
	}
	args := regexp.MustCompile(`--settings (\{.*\}\})`).ReplaceAllStringFunc(line[i+len("claude.real "):], func(m string) string {
		v := strings.TrimPrefix(m, "--settings ")
		return "--settings '" + strings.ReplaceAll(v, "'", `'\''`) + "'"
	})
	if !strings.Contains(args, "--resume") {
		args += " --resume " + old.SessionID
	}
	launch := filepath.Join(d.Root, "relaunch.sh")
	if err := os.WriteFile(launch, []byte("cd '"+old.Cwd+"'\nexec claude "+args+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := d.TmuxErr("kill-session", "-t", "="+name); err != nil && d.HasSession(name) {
		t.Fatalf("kill-session: %v", err)
	}
	d.Wait("the session to end", Timeout, func() bool { return !d.HasSession(name) })
	waitRecordEnded(t, d, name)
	shell := d.Tmux("new-session", "-d", "-s", name, "-c", d.Project, "-P", "-F", "#{pane_id}", "exec bash --norc --noprofile -i")
	d.WaitScreen(shell, "the shell's prompt", func(s string) bool { return strings.Contains(s, "$") })
	d.Type(shell, "PATH="+shQuote(filepath.Join(d.Root, "wrap"))+":$PATH sh "+launch)
	d.Keys(shell, "Enter")
	now := waitSameConversation(d, name, old)
	if a, p, ok := agentIn(d, name); !ok || a.PID == p.PID {
		t.Fatalf("the relaunch is not a claude below a wrapper: %+v %+v\n%s", a, p, d.Dump())
	}
	waitRow(d, pane, name, "idle")
	var s string
	d.Wait("w to ask about "+name+" as Arbor's own", Timeout, func() bool {
		selectRow(d, pane, name)
		d.Keys(pane, "w")
		s = d.WaitScreen(pane, "w's answer", func(s string) bool {
			return strings.Contains(s, "Pause "+name+"?") || strings.Contains(s, "started outside Arbor") || strings.Contains(s, notMapped)
		})
		d.Keys(pane, "n")
		return strings.Contains(s, "Pause "+name+"?")
	})
	if got := originIn(d, name); got != "arbor" {
		t.Errorf("origin of %s's relaunch (pid %d) is %q, want arbor", name, now.PID, got)
	}
	if recs := recordsNamed(t, d, name); len(recs) != 1 || strings.HasPrefix(recs[0], "killed") {
		t.Errorf("records of %s after the relaunch: %q, want its one record, running", name, recs)
	}
}
