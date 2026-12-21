package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The /close lookup (close.go): :close types "/close" when the user's Claude
// Code has a close skill or command. Before anything is typed, :close looks
// for one in ~/.claude, in the agent's project's .claude (or a folder above
// it) and in installed plugins.

// realCloseLook puts HasCloseCommand back for one test (TestMain stands it
// in for the others, which test :close once it may type) and forgets Home's
// cached answer.
func realCloseLook(t *testing.T) {
	t.Helper()
	was := closeCommandFound
	closeCommandFound = HasCloseCommand
	t.Cleanup(func() { closeCommandFound = was })
}

func writeAt(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestHasCloseCommandLooksWhereClaudeCodeDoes(t *testing.T) {
	const skill = "---\nname: close\ndescription: end the session\n---\nSave and commit.\n"
	cases := map[string]struct {
		files map[string]string // relative to a temp root: "home/..." or "proj/..."
		want  bool
	}{
		"nothing":                                  {nil, false},
		"a user skill":                             {map[string]string{"home/.claude/skills/close/SKILL.md": skill}, true},
		"a user command":                           {map[string]string{"home/.claude/commands/close.md": "Save and commit.\n"}, true},
		"a project skill":                          {map[string]string{"proj/sub/.claude/skills/close/SKILL.md": skill}, true},
		"a project command":                        {map[string]string{"proj/sub/.claude/commands/close.md": "x\n"}, true},
		"a skill in a folder above":                {map[string]string{"proj/.claude/skills/close/SKILL.md": skill}, true},
		"a skill named close elsewhere":            {map[string]string{"home/.claude/skills/wrap-up/SKILL.md": skill}, true},
		"a command in a subfolder":                 {map[string]string{"home/.claude/commands/session/close.md": "x\n"}, true},
		"CLAUDE_CONFIG_DIR's skill":                {map[string]string{"conf/skills/close/SKILL.md": skill}, true},
		"another skill only":                       {map[string]string{"home/.claude/skills/closer/SKILL.md": "---\nname: closer\n---\n"}, false},
		"an empty close folder":                    {map[string]string{"home/.claude/skills/close/notes.txt": "x"}, false},
		"a close command in another tool's folder": {map[string]string{"home/.codex/commands/close.md": "x"}, false},
		"a plugin's close skill (it is /<plugin>:close)": {map[string]string{
			"home/.claude/plugins/installed_plugins.json": `{"version":2,"plugins":{"tidy@market":[{"scope":"user","installPath":"PLUGIN"}]}}`,
			"plugin/skills/close/SKILL.md":                skill}, false},
		"a plugin without one": {map[string]string{
			"home/.claude/plugins/installed_plugins.json": `{"version":2,"plugins":{"tidy@market":[{"scope":"user","installPath":"PLUGIN"}]}}`,
			"plugin/skills/other/SKILL.md":                "---\nname: other\n---\n"}, false},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			home, dir := filepath.Join(root, "home"), filepath.Join(root, "proj", "sub")
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			for rel, text := range c.files {
				writeAt(t, filepath.Join(root, rel), strings.ReplaceAll(text, "PLUGIN", filepath.Join(root, "plugin")))
			}
			t.Setenv("CLAUDE_CONFIG_DIR", "")
			if strings.HasPrefix(name, "CLAUDE_CONFIG_DIR") {
				t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(root, "conf"))
			}
			if got := HasCloseCommand(home, dir); got != c.want {
				t.Errorf("HasCloseCommand = %v, want %v", got, c.want)
			}
		})
	}
}

// A close skill in the user's ~/.claude: :close asks its question, and Home
// says nothing about /close.
func TestCloseAsksWithAUserCloseSkill(t *testing.T) {
	realCloseLook(t)
	r := newCloseEnv(t)
	writeAt(t, filepath.Join(r.userHome, ".claude", "skills", "close", "SKILL.md"), "---\nname: close\n---\nSave.\n")
	selectAgent(t, r.m, "solo")
	colon(r.m, "close")
	if r.m.closing.phase != closeConfirm {
		t.Fatalf("no question with a user close skill: %q", r.m.notice)
	}
	if got := r.m.homeView().Notes; strings.Contains(strings.Join(got, "\n"), "/close") {
		t.Errorf("Home's notes %q speak of /close although ~/.claude has it", got)
	}
}

// A close command in the agent's project's .claude only: :close asks too.
func TestCloseAsksWithAProjectCloseCommand(t *testing.T) {
	realCloseLook(t)
	r := newCloseEnv(t)
	writeAt(t, filepath.Join(r.a.Path, ".claude", "commands", "close.md"), "Save and commit.\n")
	selectAgent(t, r.m, "solo")
	colon(r.m, "close")
	if r.m.closing.phase != closeConfirm {
		t.Fatalf("no question with a project close command: %q", r.m.notice)
	}
	// Home does not claim the agents have no /close: the project has one.
	if got := r.m.homeView().Notes; strings.Contains(strings.Join(got, "\n"), "/close") {
		t.Errorf("Home's notes %q speak of /close although the project has it", got)
	}
}
