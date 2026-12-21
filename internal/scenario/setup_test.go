package scenario

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// runSetup starts "arbor setup <args>" in a pane of its own on the desk's
// server (a real terminal), in the project folder, and returns the pane. The
// pane stays after setup ends and shows its exit status. The scan sees no
// running programs (ARBOR_SCENARIO_SETUP_NO_PROCS), so the claude sessions
// of whoever runs the suite never reach the checklist.
func runSetup(d *Desk, session string, args ...string) string {
	d.T.Helper()
	// The shell traps Ctrl-C (its child still gets the default), so it
	// outlives an interrupted setup and prints its exit status (dash, on
	// Linux, would end with it).
	line := "trap : INT; /usr/bin/env ARBOR_SCENARIO_SETUP_NO_PROCS=1 " + filepath.Join(d.bins.Dir, "arbor") + " --config-dir " + d.ArborHome + " setup"
	for _, a := range args {
		line += " " + a
	}
	line += "; echo setup-exit=$?; exec sleep 3600"
	return d.Tmux("new-session", "-d", "-s", session, "-x", "200", "-y", "60", "-P", "-F", "#{pane_id}", "-c", d.Project,
		"--", "/bin/sh", "-c", line)
}

// projectPaths is the folders on the desk's project list.
func projectPaths(d *Desk) []string {
	d.T.Helper()
	data, err := os.ReadFile(filepath.Join(d.ArborHome, "projects.json"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		d.T.Fatal(err)
	}
	var file struct {
		Projects []struct {
			Path string `json:"path"`
		} `json:"projects"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		d.T.Fatal(err)
	}
	var out []string
	for _, p := range file.Projects {
		out = append(out, p.Path)
	}
	return out
}

// "arbor setup" in a terminal lists the folder used lately, asks, and only
// adds it after a yes; "arbor setup --undo" takes it off the list again.
func TestSetupAddsAfterYesAndUndoes(t *testing.T) {
	t.Parallel()
	d := New(t, bins)
	transcript := filepath.Join(d.Home, ".claude", "projects", "proj", "a1.jsonl")
	if err := os.MkdirAll(filepath.Dir(transcript), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(transcript, []byte("{\"type\":\"user\",\"cwd\":\""+d.Project+"\"}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// q: nothing is written.
	pane := runSetup(d, "quit")
	d.WaitText(pane, "y to add the ticked folders")
	d.Type(pane, "q")
	d.Keys(pane, "Enter")
	d.WaitText(pane, "Quit: nothing was changed.", "setup-exit=0")
	if paths := projectPaths(d); len(paths) != 0 {
		t.Fatalf("quit added %v", paths)
	}

	// Ctrl-C at the question says the same, and nothing is written.
	pane = runSetup(d, "interrupt")
	d.WaitText(pane, "y to add the ticked folders")
	d.Keys(pane, "C-c")
	d.WaitText(pane, "Quit: nothing was changed.", "setup-exit=130")
	if paths := projectPaths(d); len(paths) != 0 {
		t.Fatalf("Ctrl-C added %v", paths)
	}

	// The desk's folders are temporary ones, so the project is unticked:
	// tick it, then yes.
	pane = runSetup(d, "apply")
	d.WaitText(pane, " 1 [ ] ", "y to add the ticked folders")
	d.Type(pane, "1")
	d.Keys(pane, "Enter")
	d.WaitText(pane, " 1 [x] ")
	d.Type(pane, "y")
	d.Keys(pane, "Enter")
	d.WaitText(pane, "1 project added.", "setup-exit=0")
	if paths := projectPaths(d); len(paths) != 1 || paths[0] != d.Project {
		t.Fatalf("projects after yes: %v, want %s", paths, d.Project)
	}
	if _, err := os.Stat(filepath.Join(d.ArborHome, "setup.json")); err != nil {
		t.Fatalf("no setup.json: %v", err)
	}

	pane = runSetup(d, "undo", "--undo")
	s := d.WaitText(pane, "setup-exit=0")
	if !strings.Contains(s, "removed") || !strings.Contains(s, "is gone: nothing is left to undo") {
		t.Errorf("undo said:\n%s", s)
	}
	if paths := projectPaths(d); len(paths) != 0 {
		t.Errorf("projects after undo: %v", paths)
	}
	if _, err := os.Stat(filepath.Join(d.ArborHome, "setup.json")); !os.IsNotExist(err) {
		t.Errorf("setup.json after a full undo: %v", err)
	}
}
