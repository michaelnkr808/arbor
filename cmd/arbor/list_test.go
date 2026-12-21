package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/machines"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// standIn is one running stand-in agent: a tmux session with a sleeping
// process, and the card the fake claude prints for it.
type standIn struct {
	name  string
	state string // the state and status words of claude agents --json
}

const (
	stWorking = `"state":"working","status":"busy"`
	stIdle    = `"state":"working","status":"idle"`
	stNeeds   = `"state":"blocked","status":"waiting","waitingFor":"approve a tool"`
)

type listRig struct {
	arborHome, userHome, project string
	panes                        map[string]string // by name
	tmuxLog                      string
	projectID                    string
}

// newListRig starts a private tmux server with one session per stand-in, a
// fake claude that lists them, a tmux that logs each command, and an Arbor
// home with one project (whose lead is "boss" and specialist "spec") and one
// paused agent "sleeper" in it.
func newListRig(t *testing.T, agents []standIn, paused bool) *listRig {
	t.Helper()
	realTmux, err := exec.LookPath("tmux")
	if err != nil {
		t.Skip("tmux is not installed")
	}
	sockDir, err := os.MkdirTemp("/tmp", "arblt")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(sockDir) })
	t.Setenv("TMUX_TMPDIR", sockDir)
	t.Setenv("TMUX", "")
	os.Unsetenv("TMUX")
	t.Setenv("TMUX_PANE", "")
	os.Unsetenv("TMUX_PANE")

	r := &listRig{arborHome: t.TempDir(), userHome: t.TempDir(), project: t.TempDir(), panes: map[string]string{}}
	r.project, _ = filepath.EvalSymlinks(r.project)
	bin := t.TempDir()
	r.tmuxLog = filepath.Join(t.TempDir(), "tmux.log")
	tm := func(args ...string) string {
		t.Helper()
		out, err := exec.Command(realTmux, append([]string{"-u"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("tmux %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	var cards []string
	for i, a := range agents {
		tm("-f", "/dev/null", "new-session", "-d", "-s", a.name, "-c", r.project, "sleep", "600")
		f := strings.Fields(tm("list-panes", "-t", "="+a.name+":", "-F", "#{pane_id} #{pane_pid}"))
		if len(f) != 2 {
			t.Fatalf("list-panes said %q", f)
		}
		r.panes[a.name] = f[0]
		cards = append(cards, fmt.Sprintf(`{"id":"ab%02d","sessionId":"00000000-%04d","name":%q,"cwd":%q,"kind":"interactive","pid":%s,%s,"startedAt":%d}`,
			i, i, a.name, r.project, f[1], a.state, time.Now().Add(-5*time.Minute).UnixMilli()))
	}
	t.Cleanup(func() { exec.Command(realTmux, "kill-server").Run() })
	wrapper := "#!/bin/sh\n" +
		"for a in \"$@\"; do printf '%s\\037' \"$a\" >> '" + r.tmuxLog + "'; done; printf '\\n' >> '" + r.tmuxLog + "'\n" +
		"exec '" + realTmux + "' \"$@\"\n"
	writeScript(t, filepath.Join(bin, "tmux"), wrapper)
	claude := "#!/bin/sh\ncase \"$1\" in\nagents) cat <<'EOF'\n[" + strings.Join(cards, ",") + "]\nEOF\n;;\n--version) echo '2.0.0 (Claude Code)';;\n*) exit 1;;\nesac\n"
	writeScript(t, filepath.Join(bin, "claude"), claude)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv("HOME", r.userHome)
	t.Chdir(r.userHome) // a folder that is no project: the list must not depend on where it runs

	ws := workspace.Open(r.arborHome)
	p, err := ws.AddProject(r.project)
	if err != nil {
		t.Fatal(err)
	}
	r.projectID = p.ID
	if err := ws.SetProjectLead(p.ID, "boss"); err != nil {
		t.Fatal(err)
	}
	if err := ws.AddSpecialist(p.ID, "spec"); err != nil {
		t.Fatal(err)
	}
	if paused {
		m := tree.NewManager("Root")
		n, err := m.AddAgentNode(tree.RootID, "sleeper", tree.NodeAgent, "")
		if err != nil {
			t.Fatal(err)
		}
		n.ClaudeID, n.Kept, n.Paused, n.AgentModel, n.ClaudeCwd = "old-session", true, true, "opus", r.project
		if err := tree.Save(ws.SessionPath(p.ID), m.State()); err != nil {
			t.Fatal(err)
		}
	}
	for name, body := range map[string]string{".claude/settings.json": "{}", ".claude/sessions/123.json": "{}"} {
		path := filepath.Join(r.userHome, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return r
}

func listJSON(t *testing.T, home string) (listDoc, string) {
	t.Helper()
	var out, errOut bytes.Buffer
	if code := runList([]string{"--json"}, home, &out, &errOut); code != 0 {
		t.Fatalf("exit %d: %s", code, errOut.String())
	}
	if errOut.Len() > 0 {
		t.Logf("stderr: %s", errOut.String())
	}
	var doc listDoc
	dec := json.NewDecoder(bytes.NewReader(out.Bytes()))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&doc); err != nil {
		t.Fatalf("not one JSON object: %v\n%s", err, out.String())
	}
	if bytes.Count(out.Bytes(), []byte("\n")) != 1 {
		t.Fatalf("want one line, got %q", out.String())
	}
	return doc, out.String()
}

func byName(doc listDoc) map[string]listAgent {
	m := map[string]listAgent{}
	for _, a := range doc.Agents {
		m[a.Name] = a
	}
	return m
}

// A desk with a lead, a specialist, an agent that needs you, a plain working
// one and a paused one: each is listed with its position, state and facts.
func TestListJSONHasEachAgentWithItsFacts(t *testing.T) {
	r := newListRig(t, []standIn{{"boss", stWorking}, {"spec", stIdle}, {"asker", stNeeds}, {"plain", stWorking}}, true)
	doc, raw := listJSON(t, r.arborHome)
	if doc.Version != 1 || len(doc.Agents) != 5 {
		t.Fatalf("version %d, %d agents: %s", doc.Version, len(doc.Agents), raw)
	}
	got := byName(doc)
	project := &listProject{Name: filepath.Base(r.project), Folder: r.project}
	for name, want := range map[string]struct{ position, state string }{
		"boss": {"lead", "working"}, "spec": {"specialist", "idle"},
		"asker": {"", "needs_you"}, "plain": {"", "working"}, "sleeper": {"", "paused"},
	} {
		a, ok := got[name]
		if !ok {
			t.Errorf("no agent %s in %s", name, raw)
			continue
		}
		if a.Position != want.position || a.State != want.state || a.NeedsYou != (want.state == "needs_you") || a.Program != "claude" {
			t.Errorf("%s: position %q state %q needs_you %v program %q, want %+v", name, a.Position, a.State, a.NeedsYou, a.Program, want)
		}
		if a.Project == nil || *a.Project != *project {
			t.Errorf("%s: project %+v, want %+v", name, a.Project, project)
		}
		if name != "sleeper" {
			if a.TmuxSession != name || a.TmuxPane != r.panes[name] || a.Folder != r.project || a.Origin != "outside" || a.StartedAt == "" {
				t.Errorf("%s: tmux %q pane %q folder %q origin %q started %q", name, a.TmuxSession, a.TmuxPane, a.Folder, a.Origin, a.StartedAt)
			}
			if a.Model != "" {
				t.Errorf("%s: a model %q Arbor never recorded", name, a.Model)
			}
		}
	}
	s := got["sleeper"]
	if s.Origin != "arbor" || s.Model != "opus" || s.Folder != r.project || s.TmuxSession != "" || s.TmuxPane != "" || s.StartedAt != "" {
		t.Errorf("sleeper: %+v", s)
	}
}

// The list and the JSON name the same states: every agent's state is the
// state `arbor report` (the list's own rows) draws, in the fixed words.
// A paused Codex agent's record is listed with no origin: the doc promises
// origin is absent for a Codex agent, whatever its state.
func TestListJSONPausedCodexHasNoOrigin(t *testing.T) {
	r := newListRig(t, nil, false)
	m := tree.NewManager("Root")
	n, err := m.AddAgentNode(tree.RootID, "cx-sleeper", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	n.ClaudeID, n.Kept, n.Paused, n.ClaudeCwd, n.AgentRuntime = "cx-old", true, true, r.project, tree.RuntimeCodex
	if err := tree.Save(workspace.Open(r.arborHome).SessionPath(r.projectID), m.State()); err != nil {
		t.Fatal(err)
	}
	doc, raw := listJSON(t, r.arborHome)
	a, ok := byName(doc)["cx-sleeper"]
	if !ok || a.Program != "codex" || a.State != "paused" || a.Origin != "" || strings.Contains(raw, `"origin"`) {
		t.Errorf("paused Codex agent: %+v\n%s", a, raw)
	}
}

func TestListJSONStatesMatchWhatTheListShows(t *testing.T) {
	r := newListRig(t, []standIn{{"boss", stWorking}, {"spec", stIdle}, {"asker", stNeeds}}, true)
	doc, _ := listJSON(t, r.arborHome)
	var out, errOut bytes.Buffer
	t.Chdir(r.project) // the report lists the paused agents of the project it is run in
	if code := runReport([]string{"--once"}, r.arborHome, &out, &errOut); code != 0 {
		t.Fatalf("report exit %d: %s", code, errOut.String())
	}
	snap, err := machines.Decode(out.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	shown := map[string]string{}
	for _, row := range snap.Rows {
		if !row.Heading && row.Name != "" {
			shown[row.Name] = row.State
		}
	}
	for _, a := range doc.Agents {
		if want := strings.ReplaceAll(shown[a.Name], " ", "_"); a.State != want {
			t.Errorf("%s: JSON says %q, the list shows %q", a.Name, a.State, shown[a.Name])
		}
	}
	if len(doc.Agents) != 4 {
		t.Errorf("%d agents, want 4", len(doc.Agents))
	}
}

func TestListTextIsPlainLines(t *testing.T) {
	r := newListRig(t, []standIn{{"boss", stWorking}, {"asker", stNeeds}}, true)
	var out, errOut bytes.Buffer
	if code := runList(nil, r.arborHome, &out, &errOut); code != 0 {
		t.Fatalf("exit %d: %s", code, errOut.String())
	}
	if strings.Contains(out.String(), "\x1b") || strings.Contains(out.String(), "{") {
		t.Fatalf("not plain text: %q", out.String())
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 4 || lines[3] != "3 agents, 1 needs you" {
		t.Fatalf("want 3 agent lines and a count, got %q", out.String())
	}
	if !strings.Contains(strings.Join(strings.Fields(out.String()), " "), "boss working (lead)") {
		t.Errorf("the lead is not marked: %q", out.String())
	}
	project := filepath.Base(r.project)
	for _, want := range []string{"boss working", "asker needs you", "sleeper paused"} {
		found := false
		for _, l := range lines {
			found = found || (strings.HasPrefix(l, project) && strings.Contains(strings.Join(strings.Fields(l), " "), want))
		}
		if !found {
			t.Errorf("no line for %q in %q", want, out.String())
		}
	}
}

func TestListEmptyCases(t *testing.T) {
	t.Run("no home", func(t *testing.T) {
		home := filepath.Join(t.TempDir(), "never-made")
		var out, errOut bytes.Buffer
		if code := runList([]string{"--json"}, home, &out, &errOut); code != 0 || strings.TrimSpace(out.String()) != `{"version":1,"agents":[]}` {
			t.Fatalf("exit %d, out %q, err %q", code, out.String(), errOut.String())
		}
		if _, err := os.Stat(home); !os.IsNotExist(err) {
			t.Fatalf("the home was created: %v", err)
		}
		out.Reset()
		if code := runList(nil, home, &out, &errOut); code != 0 || strings.TrimSpace(out.String()) != "No agents." {
			t.Fatalf("text: exit %d, out %q", code, out.String())
		}
	})
	t.Run("no agents", func(t *testing.T) {
		r := newListRig(t, nil, false)
		doc, raw := listJSON(t, r.arborHome)
		if doc.Version != 1 || doc.Agents == nil || len(doc.Agents) != 0 || !strings.Contains(raw, `"agents":[]`) {
			t.Fatalf("want an empty list, got %s", raw)
		}
	})
}

func TestListErrorsLeaveStdoutEmpty(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := runList([]string{"now"}, t.TempDir(), &out, &errOut); code != 2 || out.Len() != 0 {
		t.Fatalf("exit %d, out %q", code, out.String())
	}
	// A damaged projects list: an error, and not a word on stdout.
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, "projects.json"), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errOut.Reset()
	if code := runList([]string{"--json"}, home, &out, &errOut); code != 1 || out.Len() != 0 || !strings.HasPrefix(errOut.String(), "arbor list:") {
		t.Fatalf("exit %d, out %q, err %q", code, out.String(), errOut.String())
	}
}

// The field names are a promise (docs/reference/list-json.md): renaming one
// fails here.
func TestListJSONFieldNamesAreFixed(t *testing.T) {
	keys := func(v any) []string {
		data, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]json.RawMessage
		if err := json.Unmarshal(data, &m); err != nil {
			t.Fatal(err)
		}
		var out []string
		for k := range m {
			out = append(out, k)
		}
		sort.Strings(out)
		return out
	}
	full := listAgent{Name: "n", Project: &listProject{Name: "p", Folder: "/f"}, Position: "lead", Program: "claude", Model: "m", State: "idle",
		NeedsYou: true, Folder: "/f", Origin: "arbor", TmuxSession: "s", TmuxPane: "%1", StartedAt: "t"}
	for what, c := range map[string]struct{ got, want []string }{
		"document": {keys(listDoc{Version: 1}), []string{"agents", "version"}},
		"agent": {keys(full), []string{"folder", "model", "name", "needs_you", "origin", "position", "program", "project",
			"started_at", "state", "tmux_pane", "tmux_session"}},
		"project": {keys(listProject{Name: "p", Folder: "/f"}), []string{"folder", "name"}},
	} {
		if !reflect.DeepEqual(c.got, c.want) {
			t.Errorf("%s fields are %v, want %v", what, c.got, c.want)
		}
	}
	// What Arbor does not know is left out: only these are always there.
	if got := keys(listAgent{}); !reflect.DeepEqual(got, []string{"name", "needs_you", "position", "program", "state"}) {
		t.Errorf("an agent with nothing known has %v", got)
	}
	if listVersion != 1 {
		t.Errorf("version %d: the doc promises 1", listVersion)
	}
}

// Read only: nothing in the home or ~/.claude changes or appears, and tmux is
// only ever asked questions.
func TestListWritesNothing(t *testing.T) {
	r := newListRig(t, []standIn{{"boss", stWorking}, {"asker", stNeeds}}, true)
	homeBefore, userBefore := treeOf(t, r.arborHome), treeOf(t, r.userHome)
	doc, _ := listJSON(t, r.arborHome)
	if len(doc.Agents) != 3 {
		t.Fatalf("%d agents", len(doc.Agents))
	}
	var out, errOut bytes.Buffer
	if code := runList(nil, r.arborHome, &out, &errOut); code != 0 {
		t.Fatalf("exit %d: %s", code, errOut.String())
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
	for _, line := range strings.Split(strings.TrimSpace(string(log)), "\n") {
		args := strings.Split(strings.TrimSuffix(line, "\x1f"), "\x1f")
		if len(args) > 0 && args[0] == "-u" {
			args = args[1:]
		}
		if !tmuxdesk.ReadingCommand(args) {
			t.Errorf("arbor list ran tmux %q, which is not a read", args)
		}
	}
}

// One fixed order, whatever folder it runs in: by project name, agents in no
// project last, the lead first inside a project, then by name.
func TestListOrderIsFixed(t *testing.T) {
	p := func(n string) *listProject { return &listProject{Name: n} }
	agents := []listAgent{
		{Name: "zed"}, {Name: "b", Project: p("Zeta")}, {Name: "b", Project: p("alpha")},
		{Name: "a", Project: p("alpha")}, {Name: "lead2", Project: p("alpha"), Position: "lead"}, {Name: "A", Project: p("alpha")},
	}
	sortListed(agents)
	var got []string
	for _, a := range agents {
		pn := "-"
		if a.Project != nil {
			pn = a.Project.Name
		}
		got = append(got, pn+"/"+a.Name)
	}
	want := []string{"alpha/lead2", "alpha/A", "alpha/a", "alpha/b", "Zeta/b", "-/zed"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("order %v, want %v", got, want)
	}
}

// The doc names every state word the code can emit, and every origin word, as
// the first cell of a table row.
func TestListDocNamesEveryStateWord(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "docs", "reference", "list-json.md"))
	if err != nil {
		t.Fatal(err)
	}
	doc := string(data)
	words := append([]string{}, agentsview.ListStates...)
	words = append(words, "arbor", "adopted", "outside", "terminal")
	for _, w := range words {
		if !strings.Contains(doc, "| `"+w+"` |") {
			t.Errorf("list-json.md has no table row for `%s`", w)
		}
	}
}

// A claude session whose process is not in tmux, and tmux either with no
// server running (a true answer: it is a terminal session) or failing (an
// error: nothing on stdout, exit 1).
func listTerminalRig(t *testing.T, tmux string) string {
	t.Helper()
	sleeper := exec.Command("sleep", "600")
	if err := sleeper.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sleeper.Process.Kill(); sleeper.Wait() })
	bin := t.TempDir()
	card := fmt.Sprintf(`[{"id":"ab01","sessionId":"00000000-0001","name":"loner","cwd":%q,"kind":"interactive","pid":%d,"state":"blocked","status":"waiting"}]`, t.TempDir(), sleeper.Process.Pid)
	writeScript(t, filepath.Join(bin, "claude"), "#!/bin/sh\ncase \"$1\" in\nagents) printf '%s\\n' '"+card+"';;\n--version) echo '2.0.0 (Claude Code)';;\n*) exit 1;;\nesac\n")
	if tmux != "" {
		writeScript(t, filepath.Join(bin, "tmux"), tmux)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv("HOME", t.TempDir())
	t.Setenv("TMUX", "")
	os.Unsetenv("TMUX")
	return t.TempDir()
}

func TestListNoTmuxServerMeansTerminalSessions(t *testing.T) {
	realTmux, err := exec.LookPath("tmux")
	if err != nil {
		t.Skip("tmux is not installed")
	}
	sockDir, _ := os.MkdirTemp("/tmp", "arblt")
	t.Cleanup(func() { os.RemoveAll(sockDir) })
	t.Setenv("TMUX_TMPDIR", sockDir) // no server runs on it
	home := listTerminalRig(t, "#!/bin/sh\nexec '"+realTmux+"' \"$@\"\n")
	doc, raw := listJSON(t, home)
	if len(doc.Agents) != 1 || doc.Agents[0].State != "terminal" || doc.Agents[0].Origin != "terminal" {
		t.Fatalf("want one terminal session, got %s", raw)
	}
}

func TestListTmuxFailingIsAnError(t *testing.T) {
	home := listTerminalRig(t, "#!/bin/sh\necho 'tmux: something is badly wrong' >&2\nexit 1\n")
	var out, errOut bytes.Buffer
	if code := runList([]string{"--json"}, home, &out, &errOut); code != 1 || out.Len() != 0 || !strings.HasPrefix(errOut.String(), "arbor list: could not ask tmux") {
		t.Fatalf("exit %d, out %q, err %q", code, out.String(), errOut.String())
	}
	if strings.Count(errOut.String(), "\n") != 1 {
		t.Errorf("want one line on stderr: %q", errOut.String())
	}
}

// With no tmux server at all the command starts none and still answers.
func TestListWorksWithNoTmuxServer(t *testing.T) {
	r := newListRig(t, nil, true)
	doc, _ := listJSON(t, r.arborHome)
	if len(doc.Agents) != 1 || doc.Agents[0].State != "paused" {
		t.Fatalf("want the paused agent, got %+v", doc.Agents)
	}
}
