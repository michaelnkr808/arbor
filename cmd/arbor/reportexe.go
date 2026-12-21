package main

import (
	"os"
	"path/filepath"
	"strings"
)

// reportExePath is the path a Codex agent's notify setting names Arbor's
// program by (arbor codex-turn): the arbor that look finds on PATH, else
// the path Arbor was started by (startedAs, when it names a folder), when
// that is the same file as the running program (running). Such a path is
// the one an install keeps, a link that an upgrade points at the new
// version, while the running program's own path may be a versioned file an
// upgrade removes. The running program's path when neither is the same
// file.
func reportExePath(running string, look func(string) (string, error), startedAs string) string {
	runningInfo, err := os.Stat(running)
	if err != nil {
		return running
	}
	same := func(p string) (string, bool) {
		abs, err := filepath.Abs(p)
		if err != nil {
			return "", false
		}
		info, err := os.Stat(abs)
		return abs, err == nil && os.SameFile(info, runningInfo)
	}
	if p, err := look("arbor"); err == nil {
		if abs, ok := same(p); ok {
			return abs
		}
	}
	if strings.ContainsRune(startedAs, '/') {
		if abs, ok := same(startedAs); ok {
			return abs
		}
	}
	return running
}
