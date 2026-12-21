package scenario

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Arbor hands its terminal to the owner's editor (e on a project's heading
// edits the project's brief) and takes it back when the editor ends: the
// list is drawn again and the next key acts. The stand-in editor writes its
// arguments to "started", reads one line from the terminal when asked to
// (so it must have the terminal itself), and ends when the test lets it.
// (On the first version of the keyboard gate Arbor never came back: the
// editor's stdin was the gate, not the terminal.)
func TestArborComesBackAfterTheEditor(t *testing.T) {
	editorRoundTrip(t, false)
}

// The same with an arrow key pressed just before e, and an arrow key typed
// into the editor while it runs: the editor's own read holds an ESC sequence
// (which, read through Arbor's gate, left the gate waiting for good on a
// program busy running the editor), the editor gets it, and Arbor still
// comes back and takes the next key.
func TestArborComesBackAfterTheEditorWithAnArrowJustBefore(t *testing.T) {
	editorRoundTrip(t, true)
}

func editorRoundTrip(t *testing.T, arrow bool) {
	t.Parallel()
	d := New(t, bins)
	dir := filepath.Join(d.Root, "editor")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	read := ""
	if arrow {
		read = "head -n 1 > \"" + dir + "/key\"\n"
	}
	editor := filepath.Join(dir, "edit")
	script := "#!/bin/sh\necho \"$@\" > \"" + dir + "/started.tmp\"\nmv \"" + dir + "/started.tmp\" \"" + dir + "/started\"\n" + read +
		"while [ ! -e \"" + dir + "/go\" ]; do sleep 0.05; done\n"
	if err := os.WriteFile(editor, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	d.env = append(d.env, "EDITOR="+editor) // before the desk's tmux server starts, so Arbor has it
	pane := d.StartArbor("main")
	toList(d, pane)
	name := startAgent(d, pane)
	project := filepath.Base(d.Project)
	selectHeading(d, pane, project, name)
	if arrow {
		d.Keys(pane, "Down")
		d.WaitScreen(pane, "the cursor off the heading", func(s string) bool { return strings.Contains(bottomAndCursor(s), " "+name+" ") })
		d.Keys(pane, "Up")
	}
	d.Keys(pane, "e")
	started := filepath.Join(dir, "started")
	d.Wait("the editor to start", Timeout, func() bool { _, err := os.Stat(started); return err == nil })
	if b, _ := os.ReadFile(started); !strings.Contains(string(b), "brief") {
		t.Errorf("the editor was opened on %q, want the project's brief", b)
	}
	if arrow {
		d.Keys(pane, "Down", "x", "Enter") // a line with an arrow key in it, typed into the editor
		d.Wait("the editor to read the line typed into it, arrow key and all", Timeout, func() bool {
			b, _ := os.ReadFile(filepath.Join(dir, "key"))
			return strings.Contains(string(b), "\x1b") && strings.Contains(string(b), "x")
		})
	}
	if err := os.WriteFile(filepath.Join(dir, "go"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	d.WaitScreen(pane, "Arbor's list back after the editor", onList)
	before := bottomAndCursor(d.Screen(pane))
	d.Keys(pane, "j")
	d.WaitScreen(pane, "j after the editor to move the cursor", func(s string) bool {
		return onList(s) && bottomAndCursor(s) != before && strings.Contains(bottomAndCursor(s), " "+name+" ")
	})
}
