package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/machines"
	"github.com/michaelnkr808/arbor/internal/procgroup"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// reportRig is a private tmux server (its own TMUX_TMPDIR) with one stand-in
// agent, a fake claude that lists it, a tmux on PATH that logs every command
// before running the real one, and temp folders for the Arbor home and the
// user's home.
type reportRig struct {
	arborHome, userHome, project string
	pane                         string
	tmuxLog                      string
}

func newReportRig(t *testing.T) *reportRig { return newReportRigNamed(t, "standin") }

// newReportRigNamed is newReportRig with the stand-in's tmux session name.
func newReportRigNamed(t *testing.T, name string) *reportRig {
	t.Helper()
	procgroup.ReopenForTest()
	realTmux, err := exec.LookPath("tmux")
	if err != nil {
		t.Skip("tmux is not installed")
	}
	// A short folder of its own for the tmux socket (a socket path has a
	// small size limit), so nothing here can reach the owner's tmux.
	// The test temp folder is too deep for one, so it goes under /tmp.
	sockDir, err := os.MkdirTemp("/tmp", "arbrt")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(sockDir) })
	t.Setenv("TMUX_TMPDIR", sockDir)
	t.Setenv("TMUX", "")
	os.Unsetenv("TMUX")
	t.Setenv("TMUX_PANE", "")
	os.Unsetenv("TMUX_PANE")

	r := &reportRig{arborHome: t.TempDir(), userHome: t.TempDir(), project: t.TempDir()}
	r.project, _ = filepath.EvalSymlinks(r.project)
	bin := t.TempDir()
	r.tmuxLog = filepath.Join(t.TempDir(), "tmux.log")

	setup := func(args ...string) string {
		t.Helper()
		// -u: the session name is kept as given whatever the test's locale.
		out, err := exec.Command(realTmux, append([]string{"-u"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("tmux %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	setup("-f", "/dev/null", "new-session", "-d", "-s", name, "-c", r.project, "sleep", "600")
	t.Cleanup(func() { exec.Command(realTmux, "kill-server").Run() })
	paneAndPID := strings.Fields(setup("list-panes", "-t", "="+name+":", "-F", "#{pane_id} #{pane_pid}"))
	if len(paneAndPID) != 2 {
		t.Fatalf("list-panes said %q", paneAndPID)
	}
	r.pane = paneAndPID[0]

	wrapper := "#!/bin/sh\n" +
		"for a in \"$@\"; do printf '%s\\037' \"$a\" >> '" + r.tmuxLog + "'; done; printf '\\n' >> '" + r.tmuxLog + "'\n" +
		"exec '" + realTmux + "' \"$@\"\n"
	writeScript(t, filepath.Join(bin, "tmux"), wrapper)
	sessions := fmt.Sprintf(`[{"id":"ab12","sessionId":"00000000-1111","name":%q,"cwd":%q,"kind":"interactive","pid":%s,"state":"working","status":"busy","startedAt":%d}]`,
		name, r.project, paneAndPID[1], time.Now().Add(-5*time.Minute).UnixMilli())
	claude := "#!/bin/sh\n" +
		"case \"$1\" in\n" +
		"agents) cat <<'EOF'\n" + sessions + "\nEOF\n;;\n" +
		"--version) echo '2.0.0 (Claude Code)';;\n" +
		"*) exit 1;;\n" +
		"esac\n"
	writeScript(t, filepath.Join(bin, "claude"), claude)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv("HOME", r.userHome)

	// Things a poll could write to: a filing for a project that is gone
	// (the TUI prunes it), the notify settings, today's history, the project
	// list; and a ~/.claude with a session card folder and a transcript.
	ws := workspace.Open(r.arborHome)
	if _, err := ws.AddProject(r.project); err != nil {
		t.Fatal(err)
	}
	if err := ws.SetAgentFiling("ghost", "gone-project"); err != nil {
		t.Fatal(err)
	}
	if err := ws.SaveNotify(workspace.DefaultNotifyConfig()); err != nil {
		t.Fatal(err)
	}
	if err := ws.AppendHistory(workspace.HistoryRecord{Name: "finished-one", Ended: time.Now(), HowItEnded: workspace.EndedFinished}); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		".claude/settings.json":                  "{}",
		".claude/sessions/123.json":              "{}",
		".claude/projects/x/00000000-1111.jsonl": "{}\n",
		".claude/usage-cache.json":               "{}",
	} {
		p := filepath.Join(r.userHome, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return r
}

func writeScript(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
}

// treeOf is every file and folder under root: its kind, size and a hash of
// its contents.
func treeOf(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		info, err := d.Info()
		if err != nil {
			return err
		}
		if d.IsDir() {
			out[rel] = "dir " + info.Mode().String()
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		out[rel] = fmt.Sprintf("file %s %d %s", info.Mode(), info.Size(), hex.EncodeToString(sum[:]))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestReportOnceListsTheAgentWithItsPane(t *testing.T) {
	r := newReportRig(t)
	var out, errOut bytes.Buffer
	if code := runReport([]string{"--once"}, r.arborHome, &out, &errOut); code != 0 {
		t.Fatalf("exit %d: %s", code, errOut.String())
	}
	if bytes.Count(out.Bytes(), []byte("\n")) != 1 {
		t.Fatalf("want one line, got %q", out.String())
	}
	snap, err := machines.Decode(out.Bytes())
	if err != nil {
		t.Fatalf("Decode refused the line: %v\n%s", err, out.String())
	}
	var agent *machines.Row
	for i, row := range snap.Rows {
		if row.Name == "standin" && !row.Heading {
			agent = &snap.Rows[i]
		}
	}
	if agent == nil {
		t.Fatalf("no row for the stand-in agent: %+v", snap.Rows)
	}
	if agent.Pane != r.pane || agent.Runtime != "claude" || agent.State != "working" || agent.ID != "claude:ab12" {
		t.Fatalf("the agent's row is %+v, want pane %s", *agent, r.pane)
	}
	if agent.Project != filepath.Base(r.project) {
		t.Fatalf("the agent is under %q, want its project %q", agent.Project, filepath.Base(r.project))
	}
	if !snap.Rows[0].Heading {
		t.Fatalf("the list must start with a project's heading: %+v", snap.Rows[0])
	}
	for _, row := range snap.Rows {
		if row.Heading && strings.HasPrefix(row.Name, "This project") {
			t.Errorf("a heading still says This project: %+v", row)
		}
	}
}

// An agent the Arbor here shows beside itself sits in that Arbor's tmux
// session, and its pane carries Arbor's mark (tmuxdesk sidebar.go). The
// report still names it after its own session, as the TUI's list does.
func TestReportNamesAnAgentShownBesideArborAfterItsOwnSession(t *testing.T) {
	r := newReportRig(t)
	tm := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("tmux", append([]string{"-u"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("tmux %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	where := strings.Split(tm("display-message", "-p", "-t", r.pane, "#{session_id}\t#{window_id}\t#{window_layout}\t#{window_name}"), "\t")
	if len(where) != 4 {
		t.Fatalf("display-message said %q", where)
	}
	// Arbor's session, whose one pane stands in for the agent once swapped.
	holder := tm("new-session", "-d", "-s", "arbor", "-P", "-F", "#{pane_id}", "sleep", "600")
	tm("swap-pane", "-d", "-s", r.pane, "-t", holder)
	mark := strings.Join([]string{"4242", holder, where[0], "standin", where[1], "0", "0", where[2], where[3]}, "|")
	tm("set-option", "-p", "-t", r.pane, "@arbor-origin", mark)
	if got := tm("display-message", "-p", "-t", r.pane, "#{session_name}"); got != "arbor" {
		t.Fatalf("the agent's pane is in %q, want Arbor's session", got)
	}

	var out, errOut bytes.Buffer
	if code := runReport([]string{"--once"}, r.arborHome, &out, &errOut); code != 0 {
		t.Fatalf("exit %d: %s", code, errOut.String())
	}
	snap, err := machines.Decode(out.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	found := false
	for _, row := range snap.Rows {
		names = append(names, row.Name)
		if row.Pane == r.pane {
			found = true
			if row.Name != "standin" {
				t.Errorf("the shown agent is named %q, want its own session's name standin", row.Name)
			}
		}
	}
	if !found {
		t.Fatalf("no row for the shown agent: %q", names)
	}
}

func TestReportIsReadOnly(t *testing.T) {
	r := newReportRig(t)
	homeBefore, userBefore := treeOf(t, r.arborHome), treeOf(t, r.userHome)
	var out, errOut bytes.Buffer
	if code := runReport([]string{"--once"}, r.arborHome, &out, &errOut); code != 0 {
		t.Fatalf("exit %d: %s", code, errOut.String())
	}
	snap, err := machines.Decode(out.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, row := range snap.Rows {
		found = found || row.Pane == r.pane
	}
	if !found {
		t.Fatalf("the poll did not get as far as the agent: %+v", snap.Rows)
	}
	for name, pair := range map[string][2]map[string]string{
		"Arbor home": {homeBefore, treeOf(t, r.arborHome)},
		"~/.claude":  {userBefore, treeOf(t, r.userHome)},
	} {
		before, after := pair[0], pair[1]
		for path, was := range before {
			if now, ok := after[path]; !ok || now != was {
				t.Errorf("%s: %s changed: %q -> %q", name, path, was, now)
			}
		}
		for path := range after {
			if _, ok := before[path]; !ok {
				t.Errorf("%s: %s appeared", name, path)
			}
		}
	}
	log, err := os.ReadFile(r.tmuxLog)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(log)), "\n")
	if len(lines) == 0 || lines[0] == "" {
		t.Fatal("the report ran no tmux command at all")
	}
	for _, line := range lines {
		args := strings.Split(strings.TrimSuffix(line, "\x1f"), "\x1f")
		if len(args) > 0 && args[0] == "-u" { // UTF-8 output, not a command
			args = args[1:]
		}
		if !tmuxdesk.ReadingCommand(args) {
			t.Errorf("the report ran tmux %q, which is not a read", args)
		}
	}
}

func TestReportRefusesStrayArguments(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := runReport([]string{"now"}, t.TempDir(), &out, &errOut); code != 2 || out.Len() != 0 {
		t.Fatalf("exit %d, out %q", code, out.String())
	}
}

// cLocale is a plain ssh session's locale: no UTF-8 anywhere.
func cLocale(t *testing.T) {
	t.Setenv("LC_ALL", "C")
	t.Setenv("LANG", "")
	t.Setenv("LC_CTYPE", "")
}

// TestReportInACLocale: with no UTF-8 locale tmux turns tabs and accents into
// "_" unless asked for UTF-8; the agent must still be found, with its pane
// and its name as tmux has it.
func TestReportInACLocale(t *testing.T) {
	cLocale(t)
	r := newReportRigNamed(t, "ständ-in")
	var out, errOut bytes.Buffer
	if code := runReport([]string{"--once"}, r.arborHome, &out, &errOut); code != 0 {
		t.Fatalf("exit %d: %s", code, errOut.String())
	}
	snap, err := machines.Decode(out.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range snap.Rows {
		if row.ID == "claude:ab12" {
			if row.Pane != r.pane || row.Name != "ständ-in" {
				t.Fatalf("the agent's row is %+v, want pane %s and name ständ-in", row, r.pane)
			}
			return
		}
	}
	t.Fatalf("no row for the agent: %+v", snap.Rows)
}

// A viewer (tmuxdesk/viewer.go) is never listed: the report of a computer
// whose Arbor shows a third computer's agent does not list that viewer's pane
// as an agent, whatever runs in it. Here the stand-in's own pane carries the
// viewer tag, and the report no longer finds an agent in it.
func TestReportLeavesViewersOut(t *testing.T) {
	r := newReportRig(t)
	if out, err := exec.Command("tmux", "set-option", "-p", "-t", r.pane, tmuxdesk.ViewerOption, tmuxdesk.ViewerTag(1, "studio", "claude:x")).CombinedOutput(); err != nil {
		t.Fatalf("tag: %v %s", err, out)
	}
	var out, errOut bytes.Buffer
	if code := runReport([]string{"--once"}, r.arborHome, &out, &errOut); code != 0 {
		t.Fatalf("exit %d: %s", code, errOut.String())
	}
	snap, err := machines.Decode(out.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range snap.Rows {
		if row.Pane == r.pane {
			t.Fatalf("the viewer's pane is listed: %+v", row)
		}
	}
}
