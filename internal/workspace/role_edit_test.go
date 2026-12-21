package workspace

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A role with every field set, a comment, a body and Windows-free plain text.
const fullRole = `---
name: Sec
kind: headless
backend: claudecode
# a note the owner wrote
model: sonnet
effort: low
permission: plan
---
Body line one.

Body line two.
`

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func listBackups(t *testing.T, w *Workspace) []string {
	t.Helper()
	entries, err := os.ReadDir(w.BackupsDir())
	if err != nil {
		return nil
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func TestSetRoleFieldChangesOnlyThatLine(t *testing.T) {
	cases := []struct{ key, value, want string }{
		{"name", "Security", "name: Security"},
		{"kind", "review", "kind: review"},
		{"backend", "codex", "backend: codex"},
		{"model", "opus", "model: opus"},
		{"effort", "high", "effort: high"},
		{"permission", "acceptEdits", "permission: acceptEdits"},
	}
	for _, c := range cases {
		t.Run(c.key, func(t *testing.T) {
			w := newWS(t)
			writeRole(t, w, "sec.md", fullRole)
			if err := setField(w, "sec.md", c.key, c.value); err != nil {
				t.Fatal(err)
			}
			got := readFile(t, w.RolePath("sec.md"))
			want := strings.Replace(fullRole, c.key+": "+map[string]string{
				"name": "Sec", "kind": "headless", "backend": "claudecode", "model": "sonnet", "effort": "low", "permission": "plan",
			}[c.key], c.want, 1)
			if got != want {
				t.Errorf("file =\n%s\nwant\n%s", got, want)
			}
		})
	}
}

func TestSetRoleFieldAddsAndRemovesOptionalLines(t *testing.T) {
	w := newWS(t)
	writeRole(t, w, "a.md", "---\nkind: agent\nbackend: claudecode\n---\nHello body.\n")
	if err := setField(w, "a.md", "skip_permissions", "true"); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, w.RolePath("a.md")); got != "---\nkind: agent\nbackend: claudecode\nskip_permissions: true\n---\nHello body.\n" {
		t.Errorf("added line: %q", got)
	}
	if err := setField(w, "a.md", "skip_permissions", ""); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, w.RolePath("a.md")); got != "---\nkind: agent\nbackend: claudecode\n---\nHello body.\n" {
		t.Errorf("removed line: %q", got)
	}
	// Removing a line that is not there changes nothing and makes no backup.
	before := len(listBackups(t, w))
	if err := setField(w, "a.md", "model", ""); err != nil {
		t.Fatal(err)
	}
	if len(listBackups(t, w)) != before {
		t.Error("a no-op save made a backup")
	}
}

func TestSetRoleFieldPromptFileOnARoleWithoutBody(t *testing.T) {
	w := newWS(t)
	writeRole(t, w, "lead.md", "---\nname: Lead\nkind: agent\nbackend: claudecode\nprompt_file: ~/.claude/lead-prompt.md\n---\n")
	if err := setField(w, "lead.md", "prompt_file", "~/other.md"); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, w.RolePath("lead.md")); !strings.Contains(got, "prompt_file: ~/other.md\n") {
		t.Errorf("file = %q", got)
	}
}

func TestHeaderEditKeepsUnknownKeysCommentsAndLineEndings(t *testing.T) {
	// The loader refuses unknown keys, but the text edit must still leave them
	// alone: it is the loader's check that decides, not the editing.
	in := "\xef\xbb\xbf---\r\nname: X\r\nfuture_key: stays\r\n# note\r\nkind: agent\r\n---\r\nbody\r\n"
	out, err := replaceHeaderLine(in, "kind", "review")
	if err != nil {
		t.Fatal(err)
	}
	want := "\xef\xbb\xbf---\r\nname: X\r\nfuture_key: stays\r\n# note\r\nkind: review\r\n---\r\nbody\r\n"
	if out != want {
		t.Errorf("out = %q, want %q", out, want)
	}
	out, err = replaceHeaderLine(in, "model", "opus")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "future_key: stays\r\n# note\r\nkind: agent\r\nmodel: opus\r\n---\r\nbody\r\n") {
		t.Errorf("added line went wrong: %q", out)
	}
}

func TestSetRoleFieldRefusesBrokenResultsAndWritesNothing(t *testing.T) {
	w := newWS(t)
	writeRole(t, w, "sec.md", fullRole)
	writeRole(t, w, "other.md", "---\nname: Other\nkind: headless\nbackend: claudecode\n---\nx\n")
	writeRole(t, w, "withfile.md", "---\nname: WithFile\nkind: headless\nbackend: claudecode\nprompt_file: missing.md\n---\n")
	cases := []struct{ file, key, value, reason string }{
		{"sec.md", "kind", "chat", "is not agent, headless or review"},
		{"sec.md", "kind", "", "kind is required"},
		{"sec.md", "backend", "bing", "is not one of"},
		{"sec.md", "backend", "", "backend is required"},
		{"sec.md", "permission", "bypassPermissions", "not allowed"},
		{"sec.md", "permission", "sudo", "is not one of"},
		{"sec.md", "skip_permissions", "true", "only applies to kind: agent"},
		{"sec.md", "skip_permissions", "maybe", "must be true or false"},
		{"sec.md", "prompt_file", "nothere.md", "prompt_file nothere.md was not found"},
		{"sec.md", "name", "", "name can't be empty"},
		{"sec.md", "name", "other", "already used by other.md"},
		{"sec.md", "name", "two\nlines", "plain text on one line"},
		{"sec.md", "name", "x\nkind: agent", "plain text on one line"},
		{"sec.md", "colour", "red", "not an identity setting"},
		{"withfile.md", "model", "opus", "prompt_file missing.md was not found"},
		{"../sec.md", "model", "opus", "not an identity file name"},
		{"nosuch.md", "model", "opus", "could not find"},
	}
	before := readFile(t, w.RolePath("sec.md"))
	for _, c := range cases {
		err := setField(w, c.file, c.key, c.value)
		if err == nil || !strings.Contains(err.Error(), c.reason) {
			t.Errorf("%s %s=%q: err = %v, want it to mention %q", c.file, c.key, c.value, err, c.reason)
		}
	}
	if got := readFile(t, w.RolePath("sec.md")); got != before {
		t.Errorf("a refused change altered the file:\n%s", got)
	}
	if backups := listBackups(t, w); len(backups) != 0 {
		t.Errorf("a refused change made backups: %v", backups)
	}
}

// setField is SetRoleField without the notice, for tests that only care
// whether it worked.
func setField(w *Workspace, file, key, value string) error {
	_, err := w.SetRoleField(file, key, value)
	return err
}

func TestSetRoleFieldWritesThroughALinkInsideArborsHomeAndTheLinkSurvives(t *testing.T) {
	w := newWS(t)
	if err := os.MkdirAll(w.RolesDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	inside := filepath.Join(w.Home(), "shared")
	if err := os.MkdirAll(inside, 0o700); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(inside, "real-sec.md")
	if err := os.WriteFile(target, []byte(fullRole), 0o600); err != nil {
		t.Fatal(err)
	}
	link := w.RolePath("sec.md")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if err := setField(w, "sec.md", "model", "opus"); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(link)
	if err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("the link was replaced by a plain file: %v %v", info, err)
	}
	if got := readFile(t, target); !strings.Contains(got, "model: opus") || !strings.Contains(got, "Body line two.") {
		t.Errorf("target not written:\n%s", got)
	}
	if left, _ := filepath.Glob(filepath.Join(inside, "*.tmp")); len(left) != 0 {
		t.Errorf("temp files left behind: %v", left)
	}
}

func TestLinksToOutsideArborsHomeAreRefusedForEditsAndDeletes(t *testing.T) {
	for name, outside := range map[string]string{
		"a pretend ~/.claude": filepath.Join(t.TempDir(), ".claude"),
		"another folder":      filepath.Join(t.TempDir(), "dotfiles"),
	} {
		t.Run(name, func(t *testing.T) {
			w := newWS(t)
			if err := os.MkdirAll(w.RolesDir(), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(outside, 0o755); err != nil {
				t.Fatal(err)
			}
			target := filepath.Join(outside, "sec.md")
			if err := os.WriteFile(target, []byte(fullRole), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target, w.RolePath("sec.md")); err != nil {
				t.Fatal(err)
			}
			beforeFile := readFile(t, target)
			beforeDir, _ := os.ReadDir(outside)
			err := setField(w, "sec.md", "model", "opus")
			if err == nil || !strings.Contains(err.Error(), "is a link to") || !strings.Contains(err.Error(), "outside Arbor's home; press e to edit it in your editor") {
				t.Errorf("edit err = %v", err)
			}
			if err := w.DeleteRole("sec.md"); err == nil || !strings.Contains(err.Error(), "outside Arbor's home") {
				t.Errorf("delete err = %v", err)
			}
			if _, err := os.Lstat(w.RolePath("sec.md")); err != nil {
				t.Error("the link was removed")
			}
			if readFile(t, target) != beforeFile {
				t.Error("the target file changed")
			}
			if afterDir, _ := os.ReadDir(outside); len(afterDir) != len(beforeDir) {
				t.Error("the target's folder changed")
			}
			if _, err := os.Stat(w.BackupsDir()); err == nil {
				t.Error("a backup folder was made")
			}
		})
	}
}

func TestSaveKeepsThePermissionBitsOfTheFile(t *testing.T) {
	w := newWS(t)
	writeRole(t, w, "sec.md", fullRole)
	if err := os.Chmod(w.RolePath("sec.md"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := setField(w, "sec.md", "model", "opus"); err != nil {
		t.Fatal(err)
	}
	if info, _ := os.Stat(w.RolePath("sec.md")); info.Mode().Perm() != 0o644 {
		t.Errorf("mode = %v, want 0644", info.Mode().Perm())
	}
}

func TestAFailedWriteLeavesTheOldBackupsAlone(t *testing.T) {
	w := newWS(t)
	writeRole(t, w, "sec.md", fullRole)
	tick := time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC)
	backupClock = func() time.Time { tick = tick.Add(time.Second); return tick }
	t.Cleanup(func() { backupClock = time.Now })
	for i := 0; i < backupsKept; i++ {
		if err := setField(w, "sec.md", "model", fmt.Sprintf("m%d", i)); err != nil {
			t.Fatal(err)
		}
	}
	before := listBackups(t, w)
	// Make the write fail: the roles folder cannot take a new temp file.
	if err := os.Chmod(w.RolesDir(), 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(w.RolesDir(), 0o700) })
	if err := setField(w, "sec.md", "model", "fails"); err == nil {
		t.Skip("this system let the write through (running as root?)")
	}
	after := listBackups(t, w)
	if len(after) < len(before) {
		t.Errorf("a failed write pruned backups: %d -> %d", len(before), len(after))
	}
	if !strings.Contains(readFile(t, w.RolePath("sec.md")), "model: m9") {
		t.Error("the file changed")
	}
}

func TestBackupsHoldThePreviousVersionAndOnlyTheLastTen(t *testing.T) {
	w := newWS(t)
	writeRole(t, w, "sec.md", "---\nname: Sec\nkind: headless\nbackend: claudecode\nmodel: m0\n---\nbody\n")
	writeRole(t, w, "sec-extra.md", "---\nname: SecExtra\nkind: headless\nbackend: claudecode\n---\nbody\n")
	tick := time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC)
	backupClock = func() time.Time { tick = tick.Add(time.Second); return tick }
	t.Cleanup(func() { backupClock = time.Now })

	// A neighbour whose name starts the same must not be pruned with sec.md.
	if err := setField(w, "sec-extra.md", "model", "x"); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 12; i++ {
		if err := setField(w, "sec.md", "model", fmt.Sprintf("m%d", i)); err != nil {
			t.Fatal(err)
		}
	}
	names := listBackups(t, w)
	var mine []string
	for _, n := range names {
		if strings.HasPrefix(n, "sec-2026") {
			mine = append(mine, n)
		}
	}
	if len(mine) != 10 {
		t.Fatalf("sec.md backups = %d (%v), want 10", len(mine), names)
	}
	if len(names) != 11 {
		t.Errorf("all backups = %v, want 10 for sec.md and 1 for sec-extra.md", names)
	}
	// The oldest kept copy is the version before save 3 (m2); the newest is m11.
	if got := readFile(t, filepath.Join(w.BackupsDir(), mine[0])); !strings.Contains(got, "model: m2\n") {
		t.Errorf("oldest kept backup = %q", got)
	}
	if got := readFile(t, filepath.Join(w.BackupsDir(), mine[len(mine)-1])); !strings.Contains(got, "model: m11\n") {
		t.Errorf("newest backup = %q", got)
	}
	if got := readFile(t, w.RolePath("sec.md")); !strings.Contains(got, "model: m12\n") {
		t.Errorf("file = %q", got)
	}
}
