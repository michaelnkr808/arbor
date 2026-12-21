package tmuxdesk

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The record of which list of Arbor's MCP servers an agent was started with
// (MCPOption; docs/reference/mcp.md, "Agents with an old list"): a pane
// option whose value names the pane it was written for.

// withMCPHook hands every Claude start of project p1 the file
// <Arbor's MCP folder>/printA.json until the test ends, and nothing to others.
func withMCPHook(t *testing.T) string {
	t.Helper()
	wasFor, wasDir := MCPConfigFor, MCPConfigDir
	t.Cleanup(func() { MCPConfigFor, MCPConfigDir = wasFor, wasDir })
	MCPConfigDir = t.TempDir()
	file := filepath.Join(MCPConfigDir, printA+".json")
	if err := os.WriteFile(file, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	MCPConfigFor = func(projectID, _ string) string {
		if projectID == "p1" {
			return file
		}
		return ""
	}
	return MCPConfigDir
}

const printA, printB = "0123456789abcdef", "fedcba9876543210"

func TestStartMCPPrintIsTheHandedFilesHash(t *testing.T) {
	dir := withMCPHook(t)
	arbor := filepath.Join(dir, printA+".json")
	cases := []struct {
		name string
		o    StartOptions
		args []string
		want string
	}{
		{"Arbor's file", StartOptions{}, []string{"claude", "--mcp-config", arbor, "--model", "x"}, printA},
		{"none handed", StartOptions{}, []string{"claude"}, MCPNone},
		{"the owner's own file", StartOptions{}, []string{"claude", "--mcp-config", "/elsewhere/" + printA + ".json"}, MCPNone},
		{"a file of Arbor's folder with another name", StartOptions{}, []string{"claude", "--mcp-config", filepath.Join(dir, "mine.json")}, MCPNone},
		{"a Codex agent", StartOptions{Program: ProgramCodex}, []string{"codex", "--mcp-config", arbor}, ""},
	}
	for _, c := range cases {
		if got := startMCPPrint(c.o, c.args); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	MCPConfigFor = nil // tests and the read-only commands hand nothing: not known
	if got := startMCPPrint(StartOptions{}, []string{"claude"}); got != "" {
		t.Errorf("no hook: %q", got)
	}
}

func TestMCPOptionIsBoundToItsPane(t *testing.T) {
	rec := MCPRecord{Print: printA, Project: "p1"}
	v := EncodeMCPOption("%3", rec)
	if got := DecodeMCPOption(v, "%3"); got != rec {
		t.Fatalf("round trip %+v", got)
	}
	if got := DecodeMCPOption(EncodeMCPOption("%3", MCPRecord{Print: MCPNone}), "%3"); got.Print != MCPNone || got.Project != "" {
		t.Fatalf("none %+v", got)
	}
	// tmux gives a pane with no record of its own the window's, the
	// session's or the global one: a value written for another pane is not
	// this one's.
	if got := DecodeMCPOption(v, "%4"); got != (MCPRecord{}) {
		t.Errorf("another pane's value was taken: %+v", got)
	}
	for name, bad := range map[string]string{
		"empty":          "",
		"no pane":        ":" + printA + ":",
		"no fingerprint": EncodeMCPOption("%3", MCPRecord{}),
		"not a hash":     EncodeMCPOption("%3", MCPRecord{Print: "../../x"}),
		"bad project":    EncodeMCPOption("%3", MCPRecord{Print: printA, Project: "a b"}),
		"extra parts":    "%3:" + printA + ":p1:x",
	} {
		if got := DecodeMCPOption(bad, "%3"); got != (MCPRecord{}) {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

func TestParsePaneOwnersReadsTheMCPOptionOfItsOwnPane(t *testing.T) {
	v := EncodeMCPOption("%3", MCPRecord{Print: printB, Project: "p1"})
	got := parsePaneOwners("100\tours\t%3\t/work\tp1\t\t" + v + "\n200\tours\t%4\t/work\tp1\t\t" + v + "\n300\tolder\t%5\t/w\tp1\t")
	if o := got[100]; o.Session != "ours" || o.PaneID != "%3" || o.Project != "p1" || o.MCP != (MCPRecord{Print: printB, Project: "p1"}) {
		t.Errorf("its own pane: %+v", o)
	}
	if o := got[200]; o.PaneID != "%4" || o.MCP != (MCPRecord{}) {
		t.Errorf("a second pane of the session (it read the first one's value): %+v", o)
	}
	if o := got[300]; o.Session != "older" || o.MCP != (MCPRecord{}) {
		t.Errorf("without it: %+v", o)
	}
}

// The command that records it: on the pane, with #{pane_id} for tmux to fill
// in; an unknown start clears an old record instead.
func TestMCPOptionArgs(t *testing.T) {
	dir := withMCPHook(t)
	args := []string{"claude", "--mcp-config", filepath.Join(dir, printA+".json")}
	got := mcpOptionArgs("%7", StartOptions{ProjectID: "p1"}, args)
	want := []string{"set-option", "-p", "-F", "-t", "%7", MCPOption, "#{pane_id}:" + printA + ":p1"}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("got %q, want %q", got, want)
	}
	got = mcpOptionArgs("%7", StartOptions{Program: ProgramCodex}, args)
	if want := []string{"set-option", "-p", "-u", "-t", "%7", MCPOption}; strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("a Codex start: %q, want %q", got, want)
	}
}

// Real tmux (a private server): Start records the list on the pane it made.
// A claude run by hand in a second pane of that session has no record, not
// even when a value sits on the session: it is unknown.
func TestStartRecordsTheMCPListOnItsOwnPane(t *testing.T) {
	d, run := privateDesk(t)
	withMCPHook(t)
	ctx := context.Background()
	name, err := d.Start(ctx, StartOptions{Name: "web", Dir: t.TempDir(), ProjectID: "p1"})
	if err != nil {
		t.Fatal(err)
	}
	first := strings.TrimSpace(run("display-message", "-p", "-t", "="+name+":", "#{pane_id}"))
	run("split-window", "-d", "-t", "="+name+":", "sleep", "600")
	run("set-option", "-t", "="+name+":", MCPOption, EncodeMCPOption(first, MCPRecord{Print: printB})) // a session value
	owners, err := d.PaneOwnerInfo(ctx)
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, o := range owners {
		if o.Session != name {
			continue
		}
		seen++
		want := MCPRecord{}
		if o.PaneID == first {
			want = MCPRecord{Print: printA, Project: "p1"}
		}
		if o.MCP != want {
			t.Errorf("pane %s: %+v, want %+v", o.PaneID, o.MCP, want)
		}
	}
	if seen != 2 {
		t.Fatalf("%d panes of %s", seen, name)
	}
}

// StartRecorded (restart, resume, a branch) records on the pane it made.
func TestStartRecordedRecordsTheMCPListOnItsPane(t *testing.T) {
	d, run := privateDesk(t)
	withMCPHook(t)
	st, err := d.StartRecorded(context.Background(), StartOptions{Name: "again", Dir: t.TempDir(), ProjectID: "p1"})
	if err != nil || st.Pane == "" {
		t.Fatal(st, err)
	}
	if got := strings.TrimSpace(run("display-message", "-p", "-t", st.Pane, "#{"+MCPOption+"}")); got != st.Pane+":"+printA+":p1" {
		t.Fatalf("record %q", got)
	}
}

// A restore in the same pane (respawn) replaces the last agent's record in
// the guarded step itself: right after it, before any later call, the pane
// holds the new record. One that can't be named (no hook here) clears it.
func TestRespawnReplacesTheMCPRecordInTheGuardedStep(t *testing.T) {
	for _, hooked := range []bool{true, false} {
		t.Run(map[bool]string{true: "hooked", false: "no hook"}[hooked], func(t *testing.T) { respawnRecord(t, hooked) })
	}
}

func respawnRecord(t *testing.T, hooked bool) {
	d, run := privateDesk(t)
	run("set-option", "-g", "default-shell", "/bin/sh")
	run("set-environment", "-g", "ENV", "")
	if hooked {
		withMCPHook(t)
	}
	dir := t.TempDir()
	pane := bareShellSession(t, run, "rs", dir)
	run("set-option", "-p", "-t", pane, MCPOption, EncodeMCPOption(pane, MCPRecord{Print: printB})) // the last agent's
	var right string
	restoreAfterRespawn = func() { right = strings.TrimSpace(run("display-message", "-p", "-t", pane, "#{"+MCPOption+"}")) }
	t.Cleanup(func() { restoreAfterRespawn = nil })
	st, reused, err := d.RestoreRecorded(context.Background(), StartOptions{Name: "rs", Dir: dir, Resume: "conv-1", ProjectID: "p1"}, 0)
	if err != nil || !reused || st.Pane != pane {
		t.Fatalf("hooked %v: restore = %+v reused %v err %v", hooked, st, reused, err)
	}
	want := ""
	if hooked {
		want = pane + ":" + printA + ":p1"
	}
	if right != want {
		t.Errorf("hooked %v: right after the respawn the record was %q, want %q", hooked, right, want)
	}
}

// mcpRecords is every pane's record on the server, by pane id (panes with
// none left out).
func mcpRecords(t *testing.T, d *Desk) map[string]MCPRecord {
	t.Helper()
	owners, err := d.PaneOwnerInfo(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]MCPRecord{}
	for _, o := range owners {
		if o.MCP != (MCPRecord{}) {
			out[o.PaneID] = o.MCP
		}
	}
	return out
}

// A hook in the owner's tmux.conf may split every new window, leaving the
// split pane active: the record still goes on the pane the start made, and
// the split shell (where a claude may be run by hand) has none.
func TestStartRecordsOnThePaneItMadeWhenAHookSplitsTheWindow(t *testing.T) {
	d, run := privateDesk(t)
	withMCPHook(t)
	run("set-hook", "-g", "after-new-session", "split-window 'sleep 600'")
	name, err := d.Start(context.Background(), StartOptions{Name: "web", Dir: t.TempDir(), ProjectID: "p1"})
	if err != nil {
		t.Fatal(err)
	}
	var made, split string
	for _, l := range strings.Split(strings.TrimSpace(run("list-panes", "-t", "="+name+":", "-F", "#{pane_index} #{pane_id} #{pane_active}")), "\n") {
		f := strings.Fields(l)
		switch {
		case len(f) == 3 && f[0] == "0":
			made = f[1]
		case len(f) == 3 && f[2] == "1":
			split = f[1]
		}
	}
	if made == "" || split == "" {
		t.Fatalf("the hook did not split the new window:\n%s", run("list-panes", "-t", "="+name+":"))
	}
	if got, want := mcpRecords(t, d), map[string]MCPRecord{made: {Print: printA, Project: "p1"}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("records %v, want %v (the split is %s)", got, want, split)
	}
}

// Shown beside an Arbor window (the pane is swapped into that window, a
// holder takes its place) and put back, the record stays with the agent's
// pane: the holder and the Arbor window never get one.
func TestTheMCPRecordStaysWithThePaneShownBesideArbor(t *testing.T) {
	d, run := privateDesk(t)
	withMCPHook(t)
	ctx := context.Background()
	st, err := d.StartRecorded(ctx, StartOptions{Name: "wm", Dir: t.TempDir(), ProjectID: "p1"})
	if err != nil || st.Pane == "" {
		t.Fatal(st, err)
	}
	for i := 0; i < 250 && strings.TrimSpace(run("display-message", "-p", "-t", st.Pane, "#{pane_current_command}")) != "sleep"; i++ {
		time.Sleep(20 * time.Millisecond)
	}
	paneA := strings.TrimSpace(run("new-session", "-d", "-s", "winA", "-x", "200", "-y", "50", "-P", "-F", "#{pane_id}", "sleep", "600"))
	sb := NewSidebar(armIn(d, paneA))
	pidA, _ := strconv.Atoi(strings.TrimSpace(run("display-message", "-p", "-t", paneA, "#{pane_pid}")))
	sb.OwnPID = func() int { return pidA }
	want := map[string]MCPRecord{st.Pane: {Print: printA, Project: "p1"}}
	if _, err := sb.Toggle(ctx, Target{PaneID: st.Pane, Session: "wm", PID: st.PID}, ProgramClaude); err != nil {
		t.Fatalf("show: %v", err)
	}
	if got := strings.TrimSpace(run("display-message", "-p", "-t", st.Pane, "#{session_name}")); got != "winA" {
		t.Fatalf("the shown pane is in %q, want winA", got)
	}
	if n := strings.Count(run("list-panes", "-t", "=wm:"), "\n"); n != 1 {
		t.Fatalf("wm holds %d panes while shown, want the holder", n)
	}
	if got := mcpRecords(t, d); !reflect.DeepEqual(got, want) {
		t.Fatalf("while shown: records %v, want %v", got, want)
	}
	if err := sb.Hide(ctx); err != nil {
		t.Fatalf("put back: %v", err)
	}
	if got := strings.TrimSpace(run("display-message", "-p", "-t", st.Pane, "#{session_name}")); got != "wm" {
		t.Fatalf("the pane is in %q after the put-back, want wm", got)
	}
	if got := mcpRecords(t, d); !reflect.DeepEqual(got, want) {
		t.Fatalf("after the put-back: records %v, want %v", got, want)
	}
}
