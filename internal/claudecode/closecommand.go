package claudecode

import (
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Where Claude Code finds a plain /close command. Arbor's :close types the
// person's own "/close" when this finds one, and its own wrap-up message
// otherwise. It only reads.

// ConfigDir is the user's Claude Code folder: $CLAUDE_CONFIG_DIR when set
// (the agents Arbor starts inherit it; a leading ~ is userHome), else
// ~/.claude. "" when neither is known.
func ConfigDir(userHome string) string {
	if d := os.Getenv("CLAUDE_CONFIG_DIR"); d != "" {
		return expandHome(d, userHome)
	}
	if userHome == "" {
		return ""
	}
	return filepath.Join(userHome, ".claude")
}

// HasCloseCommand reports whether Claude Code, run in dir by the user whose
// home is userHome, has a plain /close command: a skill named close
// (skills/close/SKILL.md, or a skill whose header says name: close) or a
// command file close.md under commands/ (in a subfolder too), in the user's
// Claude Code folder or in the .claude folder of dir or a folder above it.
func HasCloseCommand(userHome, dir string) bool {
	var roots []string
	if c := ConfigDir(userHome); c != "" {
		roots = append(roots, c)
	}
	if dir != "" {
		for d := filepath.Clean(dir); ; d = filepath.Dir(d) {
			roots = append(roots, filepath.Join(d, ".claude"))
			if filepath.Dir(d) == d {
				break
			}
		}
	}
	for _, root := range roots {
		if closeCommandIn(root) {
			return true
		}
	}
	return false
}

// closeCommandIn reports whether root (a .claude folder) holds a close skill
// or command.
func closeCommandIn(root string) bool {
	if isFile(filepath.Join(root, "skills", "close", "SKILL.md")) || closeCommandFile(filepath.Join(root, "commands")) {
		return true
	}
	skills, _ := filepath.Glob(filepath.Join(root, "skills", "*", "SKILL.md"))
	for _, s := range skills {
		if skillName(s) == "close" {
			return true
		}
	}
	return false
}

// closeCommandFile reports whether a commands folder holds close.md, at its
// top or in a subfolder (Claude Code names a command by its file, whatever
// folder it sits in). The walk stops after a few hundred entries.
func closeCommandFile(dir string) bool {
	if isFile(filepath.Join(dir, "close.md")) {
		return true
	}
	seen, found := 0, false
	_ = filepath.WalkDir(dir, func(path string, e fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if seen++; seen > 500 {
			return fs.SkipAll
		}
		if !e.IsDir() && e.Name() == "close.md" && isFile(path) {
			found = true
			return fs.SkipAll
		}
		return nil
	})
	return found
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// skillName is the name: line of a SKILL.md header (only its first 4 KiB
// are read), "" when it has none.
func skillName(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	data, _ := io.ReadAll(io.LimitReader(f, 4<<10))
	lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return ""
	}
	for _, l := range lines[1:] {
		if strings.TrimSpace(l) == "---" {
			break
		}
		if k, v, ok := strings.Cut(l, ":"); ok && strings.TrimSpace(k) == "name" {
			return strings.Trim(strings.TrimSpace(v), "\"'")
		}
	}
	return ""
}

// expandHome is common.ExpandHome (common imports this package): a leading
// ~ is home.
func expandHome(path, home string) string {
	switch {
	case home == "":
		return path
	case path == "~":
		return home
	case strings.HasPrefix(path, "~/"):
		return filepath.Join(home, path[2:])
	}
	return path
}
