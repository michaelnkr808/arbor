package scenario

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The Settings page's MCP tab (docs/reference/mcp.md): :mcp opens it; a
// server turned off there is gone from the next start while a running agent
// keeps what it has; a server moved to one project; and one of Claude Code's
// own servers, from the desk's own Claude config (never the owner's), taken
// over into Arbor's list, saved off.

// openMCPTab runs :mcp and waits for the tab.
func openMCPTab(d *Desk, pane string) string {
	d.T.Helper()
	command(d, pane, "mcp")
	return d.WaitScreen(pane, "the MCP tab", func(s string) bool { return strings.Contains(s, "‹ MCP ›") })
}

// mcpEntry is one server of mcp.json as Arbor keeps it.
func mcpEntry(d *Desk, name string) (all bool, projects map[string]bool, ok bool) {
	all, projects, _, ok = mcpEntryOff(d, name)
	return all, projects, ok
}

// mcpEntryOff is mcpEntry with its "off".
func mcpEntryOff(d *Desk, name string) (all bool, projects map[string]bool, off, ok bool) {
	d.T.Helper()
	data, err := os.ReadFile(filepath.Join(d.ArborHome, "mcp.json"))
	if err != nil {
		return false, nil, false, false
	}
	var doc struct {
		Servers map[string]struct {
			All      bool            `json:"all"`
			Projects map[string]bool `json:"projects"`
			Off      bool            `json:"off"`
		} `json:"servers"`
	}
	if json.Unmarshal(data, &doc) != nil {
		return false, nil, false, false
	}
	e, ok := doc.Servers[name]
	return e.All, e.Projects, e.Off, ok
}

func TestMCPTabTurnsAServerOffForNewStartsOnly(t *testing.T) {
	d, pane := open(t)
	arborToolsOff(d)
	writeMCPList(d, mcpProbe)
	first := startAgent(d, pane)
	file := waitStarts(d, "the first start", 1)
	if file == "" || mcpServerNames(d, file) != "probe" {
		t.Fatalf("the first start got %q", file)
	}
	s := openMCPTab(d, pane)
	if !strings.Contains(s, "probe: on for all projects") {
		t.Fatalf("the tab does not list probe:\n%s", s)
	}
	if strings.Contains(s, "s3cret") {
		t.Fatalf("the tab shows a secret:\n%s", s)
	}
	d.Keys(pane, "Space")
	d.WaitText(pane, "probe: off", "probe is now off")
	if all, _, off, ok := mcpEntryOff(d, "probe"); !ok || !off || !all {
		t.Fatalf("mcp.json does not have probe off, kept on for all to come back to")
	}
	d.Keys(pane, "Escape")
	d.WaitScreen(pane, "the list", onList)
	startAgent(d, pane)
	if got := waitStarts(d, "a start after turning it off", 2); got != "" {
		t.Fatalf("a server turned off was still passed: %q", got)
	}
	// The running agent keeps what it was started with: it was not
	// restarted, and its file is still there.
	if _, _, ok := agentIn(d, first); !ok {
		t.Fatalf("%s stopped", first)
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatalf("the running agent's file went: %v", err)
	}
}

func TestMCPTabMovesAServerToOneProject(t *testing.T) {
	d, pane := open(t)
	writeMCPList(d, mcpProbe)
	openMCPTab(d, pane)
	d.Keys(pane, "w")
	d.WaitText(pane, "Where should probe go?")
	d.Keys(pane, "j")
	d.WaitText(pane, "› Agents of ")
	d.Keys(pane, "Enter")
	d.WaitText(pane, "Turn probe on for ")
	answerY(d, pane)
	s := d.WaitScreen(pane, "probe on for one project", func(s string) bool { return strings.Contains(s, "probe is now on for ") })
	all, projects, ok := mcpEntry(d, "probe")
	if !ok || all || len(projects) != 1 {
		t.Fatalf("mcp.json: all %v projects %v\n%s", all, projects, s)
	}
	for _, on := range projects {
		if !on {
			t.Fatalf("projects %v", projects)
		}
	}
	// An agent of that project (the desk's folder) still gets it.
	d.Keys(pane, "Escape")
	d.WaitScreen(pane, "the list", onList)
	startAgent(d, pane)
	if got := waitStarts(d, "a start in the project", 1); got == "" || mcpServerNames(d, got) != "probe" {
		t.Fatalf("the project's agent got %q", got)
	}
}

func TestMCPTabTakesOverAClaudeServerSavedOff(t *testing.T) {
	d, pane := open(t)
	// The desk's own Claude config: HOME is the desk's home.
	claude := `{"mcpServers": {"theirs": {"command": "/bin/echo", "args": ["--api-key", "sekret-four"]}}}`
	if err := os.WriteFile(filepath.Join(d.Home, ".claude.json"), []byte(claude), 0o600); err != nil {
		t.Fatal(err)
	}
	openMCPTab(d, pane)
	// Claude's files are read in the background: wait for the row.
	s := d.WaitText(pane, "theirs (your settings, every folder)")
	d.Press(pane, "j", "Claude's server selected", func(s string) bool { return strings.Contains(s, "theirs (Claude Code's)") })
	d.Keys(pane, "t")
	s = d.WaitText(pane, "s to see everything first")
	if strings.Contains(s, "sekret-four") {
		t.Fatalf("the question shows the secret:\n%s", s)
	}
	d.Keys(pane, "s")
	d.WaitText(pane, "sekret-four")
	answerY(d, pane)
	d.WaitText(pane, "Took over theirs")
	all, projects, off, ok := mcpEntryOff(d, "theirs")
	if !ok || !off || !all || len(projects) != 0 {
		t.Fatalf("mcp.json: ok %v off %v all %v projects %v", ok, off, all, projects)
	}
	d.WaitText(pane, "theirs: off", "also in Claude Code")
	// Claude's own file is as it was.
	if data, _ := os.ReadFile(filepath.Join(d.Home, ".claude.json")); string(data) != claude {
		t.Fatalf("Claude's file changed:\n%s", data)
	}
}

// screenHas reports whether the right pane of the screen holds text, however
// the pane wrapped it.
func screenHas(s, text string) bool {
	var right []string
	for _, line := range strings.Split(s, "\n") {
		if parts := strings.Split(line, "│"); len(parts) >= 4 {
			right = append(right, parts[2])
		}
	}
	return strings.Contains(strings.Join(strings.Fields(strings.Join(right, " ")), " "), text)
}

// In an 80x24 window every question of the tab is on screen before it is
// answered: the take-over's y/n with the count and the s offer, the whole
// definition after s with marks to scroll it, and the warning with the y/n
// before turning on a name Claude Code uses too. The list keeps the mark.
func TestMCPTabQuestionsFitAnEightyByTwentyFourWindow(t *testing.T) {
	d, pane := open(t)
	args := `"--api-key", "sekret-four"`
	for i := 0; i < 12; i++ {
		args += `, "--a-rather-long-flag-` + strings.Repeat("x", i) + `"`
	}
	claude := `{"mcpServers": {"theirs": {"command": "/bin/echo", "args": [` + args + `], "env": {"K": "sekret-five"}}, "web": {"command": "/bin/echo"}}}`
	if err := os.WriteFile(filepath.Join(d.Home, ".claude.json"), []byte(claude), 0o600); err != nil {
		t.Fatal(err)
	}
	writeMCPList(d, `{"version": 1, "servers": {"web": {"all": true, "off": true, "server": {"command": "/bin/echo"}}}}`)
	d.Tmux("resize-window", "-t", pane, "-x", "80", "-y", "24")
	openMCPTab(d, pane)
	d.WaitScreen(pane, "the clash mark on a narrow list", func(s string) bool { return strings.Contains(s, "web: off") && strings.Contains(s, "Claude") })

	// The clash warning and its y/n.
	d.Keys(pane, "Space")
	s := d.WaitScreen(pane, "the turn-on question", func(s string) bool { return screenHas(s, "Turn web on for all projects? y/n") })
	if !screenHas(s, "which one is not known") && !screenHas(s, "more below") {
		t.Fatalf("the warning is neither shown nor marked:\n%s", s)
	}
	answerAlone(d, pane, "n", "the turn-on question answered", func(s string) bool { return strings.Contains(s, "Nothing changed") })

	// The take-over: the question, then everything after s, scrolled.
	d.Press(pane, "j", "Claude's server selected", func(s string) bool { return strings.Contains(s, "theirs (Claude Code's)") })
	d.Keys(pane, "t")
	s = d.WaitScreen(pane, "the take-over question", func(s string) bool {
		return screenHas(s, "values are hidden above. y/n, or s to see everything first")
	})
	if strings.Contains(s, "sekret") || !screenHas(s, "more below") {
		t.Fatalf("the question:\n%s", s)
	}
	d.Keys(pane, "s")
	s = d.WaitScreen(pane, "everything, scrolled", func(s string) bool { return screenHas(s, "saved off? y/n") && screenHas(s, "more below") })
	for i := 0; i < 40 && !strings.Contains(s, "sekret-five"); i++ {
		prev := s
		s = d.Press(pane, "j", "a scroll", func(s string) bool { return s != prev && screenHas(s, "more above") })
	}
	if !strings.Contains(s, "sekret-five") || !screenHas(s, "saved off? y/n") {
		t.Fatalf("the end of the definition, with the question:\n%s", s)
	}
	answerY(d, pane)
	d.WaitText(pane, "Took over theirs")
	if _, _, off, ok := mcpEntryOff(d, "theirs"); !ok || !off {
		t.Fatal("not saved off")
	}
}

// answerY says y to the question on screen, after the moment a question must
// have been on screen before a y counts (settingsview's mcpAnswerHold).
func answerY(d *Desk, pane string) {
	d.T.Helper()
	time.Sleep(600 * time.Millisecond)
	d.Keys(pane, "y")
}
