package tmuxdesk

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func toolsFlagOf(o StartOptions, args []string) string {
	a := mcpToolsArgs("%7", o, args)
	if len(a) == 0 || a[len(a)-2] != MCPToolsOption {
		return ""
	}
	return a[len(a)-1]
}

func setToolsOff(t *testing.T, home string, off bool) {
	t.Helper()
	doc := `{}`
	if off {
		doc = `{"arbor_tools_off": true}`
	}
	if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(doc), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestTheToolsOptionValueIsOursOnlyForItsOwnPane(t *testing.T) {
	cases := []struct{ v, pane, want string }{
		{"%3:1", "%3", "1"},
		{"%3:0", "%3", "0"},
		{"%3:1", "%4", ""},
		{"%3:2", "%3", ""},
		{"1", "%3", ""},
		{"", "%3", ""},
		{"%3:1", "", ""},
	}
	for _, c := range cases {
		if got := DecodeMCPToolsOption(c.v, c.pane); got != c.want {
			t.Errorf("%q for %q: %q, want %q", c.v, c.pane, got, c.want)
		}
	}
}

func TestThePaneListReadsWhetherTheStartHandedArborsTools(t *testing.T) {
	if !strings.Contains(paneOwnerFormat, "#{"+MCPToolsOption+"}") {
		t.Fatalf("the pane list does not ask for the option: %q", paneOwnerFormat)
	}
	line := func(pid, session, tools, asked string) string {
		return pid + "\t" + session + "\t%5\t/x\tp1\t\t%5:" + printA + ":p1\t" + tools + "\t" + asked
	}
	got := parsePaneOwners(strings.Join([]string{
		line("10", "cx", "%5:1", ""),
		line("11", "off", "%5:0", ""),
		line("12", "none", "", ""),
		line("13", "other", "%6:1", ""),
		line("14", "tab\tname", "%5:1", ""),
		"15\told\t%5\t/x\tp1\t\t%5:" + printA + ":p1\t",
	}, "\n"))
	for pid, want := range map[int]string{10: "1", 11: "0", 12: "", 13: "", 14: "1", 15: ""} {
		if got[pid].MCPTools != want || got[pid].MCP.Print != printA {
			t.Errorf("pid %d: %+v, want tools %q", pid, got[pid], want)
		}
	}
	if got[14].Session != "tab\tname" {
		t.Errorf("a session name with a tab: %q", got[14].Session)
	}
}

func TestACodexStartRecordsWhatItWasHandedAtItsStartNotTheSettingAfter(t *testing.T) {
	d, _ := fakeDesk(t, false)
	standIn(t, "codex")
	privateConfigHomes(t)
	home, _ := arborList(t, d, handedServers)
	start := func() string {
		o, args := preparedArgs(t, d, StartOptions{Program: ProgramCodex, Name: "cx", Dir: t.TempDir()})
		return toolsFlagOf(o, args)
	}

	if got := start(); got != "#{pane_id}:1" {
		t.Errorf("tools on at the start: %q", got)
	}
	setToolsOff(t, home, true)
	if got := start(); got != "#{pane_id}:0" {
		t.Errorf("tools off at the start: %q", got)
	}
	setToolsOff(t, home, false)
	if got := start(); got != "#{pane_id}:1" {
		t.Errorf("tools on again at the start: %q", got)
	}
	if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte("not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := start(); got != "#{pane_id}:1" {
		t.Errorf("a settings file that cannot be read means on: %q", got)
	}
}

func TestAnAgentWithOneOfItsOwnCalledArborIsNotRecordedAsHandedTheTools(t *testing.T) {
	d, _ := fakeDesk(t, false)
	standIn(t, "codex")
	privateConfigHomes(t)
	_, _ = arborList(t, d, map[string]string{"arbor": `{"command":"mine","args":[]}`})
	o, args := preparedArgs(t, d, StartOptions{Program: ProgramCodex, Name: "cx", Dir: t.TempDir()})
	if got := toolsFlagOf(o, args); got != "#{pane_id}:0" {
		t.Errorf("record %q", got)
	}
}

func TestAClaudeStartRecordsWhetherTheToolsFileWentIntoItsCommandLine(t *testing.T) {
	d, _ := fakeDesk(t, false)
	home := t.TempDir()
	withMCP(t, func(string, string) string { return "" })
	MCPConfigDir = filepath.Join(t.TempDir(), "mcp")
	d.ReportExe, d.ReportHome = arborExe, home
	start := func() string {
		o, args := preparedArgs(t, d, StartOptions{Name: "c1", Dir: t.TempDir()})
		return toolsFlagOf(o, args)
	}
	if got := start(); got != "#{pane_id}:1" {
		t.Errorf("tools on: %q", got)
	}
	setToolsOff(t, home, true)
	if got := start(); got != "#{pane_id}:0" {
		t.Errorf("tools off: %q", got)
	}
}

func TestTheToolsOptionIsClearedWhenTheStartKnowsNoList(t *testing.T) {
	a := mcpToolsArgs("%7", StartOptions{Program: ProgramCodex}, []string{"codex"})
	if want := []string{"set-option", "-p", "-u", "-t", "%7", MCPToolsOption}; strings.Join(a, " ") != strings.Join(want, " ") {
		t.Errorf("got %q, want %q", a, want)
	}
}

func TestStartRecordsWhetherItHandedToolsOnItsOwnPaneAndThePaneListReadsIt(t *testing.T) {
	d, run := privateDesk(t)
	home := t.TempDir()
	withMCPHook(t)
	d.ReportExe, d.ReportHome = arborExe, home
	ctx := context.Background()
	toolsOf := func(name string) string {
		t.Helper()
		owners, err := d.PaneOwnerInfo(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, o := range owners {
			if o.Session == name {
				return o.MCPTools
			}
		}
		t.Fatalf("no pane of %s", name)
		return ""
	}

	on, err := d.Start(ctx, StartOptions{Name: "web", Dir: t.TempDir(), ProjectID: "p1"})
	if err != nil {
		t.Fatal(err)
	}
	setToolsOff(t, home, true)
	off, err := d.Start(ctx, StartOptions{Name: "api", Dir: t.TempDir(), ProjectID: "p1"})
	if err != nil {
		t.Fatal(err)
	}
	if got := toolsOf(on); got != "1" {
		t.Errorf("started with the tools on: %q", got)
	}
	if got := toolsOf(off); got != "0" {
		t.Errorf("started with the tools off: %q", got)
	}

	again, err := d.StartRecorded(ctx, StartOptions{Name: "later", Dir: t.TempDir(), ProjectID: "p1"})
	if err != nil || again.Pane == "" {
		t.Fatal(again, err)
	}
	if got := strings.TrimSpace(run("display-message", "-p", "-t", again.Pane, "#{"+MCPToolsOption+"}")); got != again.Pane+":0" {
		t.Errorf("a recorded start with the tools off: %q", got)
	}

	first := strings.TrimSpace(run("display-message", "-p", "-t", "="+off+":", "#{pane_id}"))
	run("set-option", "-p", "-u", "-t", first, MCPToolsOption)
	if got := toolsOf(off); got != "" {
		t.Errorf("an older agent has no option: %q", got)
	}
}
