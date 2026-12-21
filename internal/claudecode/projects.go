package claudecode

import (
	"os"
	"path/filepath"
)

func ProjectsDirs(userHome string) []string {
	var out []string
	if c := ConfigDir(userHome); c != "" {
		out = append(out, filepath.Join(c, "projects"))
	}
	if userHome != "" {
		def := filepath.Join(userHome, ".claude", "projects")
		if len(out) == 0 || filepath.Clean(out[0]) != filepath.Clean(def) {
			out = append(out, def)
		}
	}
	return out
}

func ConfigDirDoubt(userHome string) string {
	d := os.Getenv("CLAUDE_CONFIG_DIR")
	if d == "" {
		return ""
	}
	if c := ConfigDir(userHome); !filepath.IsAbs(c) {
		return "CLAUDE_CONFIG_DIR (" + d + ") is not an absolute path, so Arbor can't tell where Claude Code keeps its conversations"
	}
	return ""
}

func TranscriptPath(userHome, slug, id string) string {
	dirs := ProjectsDirs(userHome)
	for _, d := range dirs {
		p := filepath.Join(d, slug, id+".jsonl")
		if info, err := os.Stat(p); err == nil && info.Mode().IsRegular() {
			return p
		}
	}
	if len(dirs) == 0 {
		return ""
	}
	return filepath.Join(dirs[0], slug, id+".jsonl")
}
