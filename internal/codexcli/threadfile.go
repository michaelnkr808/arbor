package codexcli

import "time"

// ThreadFile is the file Codex in home keeps thread id in, when that thread
// is a terminal thread of dir (Thread.In), "" otherwise: a conversation's
// own file, which :close reads to see what the agent said last. The file is
// found (compressed files are not returned, they cannot be read as they are) by the id at the end of its name (threadOf), else among the newest
// few by its first line.
func ThreadFile(home, id, dir string) string {
	if home == "" || id == "" || dir == "" {
		return ""
	}
	if t, ok := threadOf(home, id, time.Time{}, time.Now()); ok && t.In(dir) && !compressed(t.Path) {
		return t.Path
	}
	for _, t := range Newest(home) {
		if t.ID == id && t.In(dir) && !compressed(t.Path) {
			return t.Path
		}
	}
	return ""
}
