package tmuxdesk

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestThePageSaysAPersonsOwnAgentFoundThroughTheStartFlags(t *testing.T) {
	md := "---\nname: general-purpose\ndescription: mine\n---\nMine.\n"
	for what, c := range map[string]struct {
		id, at, text string
		flags        func(extra string) []string
	}{
		"claude add-dir":  {"claudecode", ".claude/agents/x.md", md, func(extra string) []string { return []string{"--add-dir", extra} }},
		"claude add-dir=": {"claudecode", ".claude/agents/x.md", md, func(extra string) []string { return []string{"--add-dir=" + extra} }},
		"claude folder":   {"claudecode", "agents/x.md", md, func(extra string) []string { return []string{"CLAUDE_CONFIG_DIR=" + extra} }},
	} {
		t.Run(what, func(t *testing.T) {
			d, _ := placeRig(t, ownFileOf("Mine", ""))
			dir, extra := t.TempDir(), t.TempDir()
			path := filepath.Join(extra, filepath.FromSlash(c.at))
			writeOwn(t, path, c.text)
			page := func() (string, []workspace.HelperLeft) {
				roles, _, err := workspace.Open(filepath.Join(os.Getenv("HOME"), "arbor")).LoadRoles()
				if err != nil {
					t.Fatal(err)
				}
				a := workspace.NewHelperAnswers(roles, d.HelperAnswers(context.Background()))
				r := roles[slices.IndexFunc(roles, func(r workspace.Role) bool { return r.File == "a.md" })]
				return workspace.PlaceLine(a, roles, r, c.id, func(s string) string { return s }), a.On[c.id].Kept
			}
			handedNames(t, d, c.id, StartOptions{Dir: dir, ExtraFlags: c.flags(extra)})
			if notes := strings.Join(TakeHelperNotes(), "\n"); !strings.Contains(notes, path) {
				t.Fatalf("the start says %q", notes)
			}
			line, kept := page()
			if !strings.Contains(line, path) || !strings.Contains(line, "in "+dir) {
				t.Errorf("the page says %q", line)
			}
			if n := len(slices.DeleteFunc(kept, func(l workspace.HelperLeft) bool { return l.Own != path })); n != 1 {
				t.Errorf("%d lines for %s", n, path)
			}
			handedNames(t, d, c.id, StartOptions{Dir: dir})
			if line, _ := page(); strings.Contains(line, path) {
				t.Errorf("after a start without the flags: %q", line)
			}
		})
	}
}
