package common

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"
)

// Tab completion for the folder prompts (Home's a, ":project add", the project
// switcher's a). The idea is the same as in a shell: Tab finishes as much of
// the path as is certain, and a second Tab shows what the choices are.

// folderReadChunk is how many entries one read asks the OS for. A folder is
// read to the end in chunks of this size, so no entry is skipped.
const folderReadChunk = 512

// maxShownMatches is how many matches the second Tab lists.
const maxShownMatches = 8

// CompleteFolder completes the typed path. It returns the text to show now
// and the names of every folder that matches the last segment (sorted, each
// without a trailing slash). "~" is expanded only for looking: the text keeps
// what the person typed. Hidden folders only match when the segment starts
// with a dot. It reads every entry of one directory.
func CompleteFolder(typed, userHome string) (text string, names []string) {
	if typed == "~" {
		return "~/", nil
	}
	cut := strings.LastIndex(typed, "/") + 1
	dirPart, segment := typed[:cut], typed[cut:]
	dir := ExpandHome(dirPart, userHome)
	if dir == "" {
		dir = "."
	}
	names = matchingFolders(dir, segment)
	switch len(names) {
	case 0:
		return typed, nil
	case 1:
		return dirPart + names[0] + "/", names
	}
	return dirPart + commonPrefix(names), names
}

// matchingFolders lists the folders in dir whose name starts with prefix.
func matchingFolders(dir, prefix string) []string {
	f, err := os.Open(dir)
	if err != nil {
		return nil
	}
	defer f.Close()
	showHidden := strings.HasPrefix(prefix, ".")
	var out []string
	for {
		// Read a chunk at a time and keep only the matches, so a folder with
		// thousands of entries is read in full without holding them all.
		entries, err := f.ReadDir(folderReadChunk)
		for _, e := range entries {
			name := e.Name()
			if !strings.HasPrefix(name, prefix) || (!showHidden && strings.HasPrefix(name, ".")) {
				continue
			}
			isDir := e.IsDir()
			if e.Type()&os.ModeSymlink != 0 {
				// a link to a folder counts as a folder
				if info, err := os.Stat(filepath.Join(dir, name)); err == nil {
					isDir = info.IsDir()
				}
			}
			if isDir {
				out = append(out, name)
			}
		}
		if err != nil { // io.EOF at the end of the folder, or a read error
			break
		}
	}
	sort.Strings(out)
	return out
}

// commonPrefix is the longest start every name shares. It backs off one whole
// character at a time, so it never ends in the middle of a multi-byte letter.
func commonPrefix(names []string) string {
	prefix := names[0]
	for _, n := range names[1:] {
		for !strings.HasPrefix(n, prefix) {
			_, size := utf8.DecodeLastRuneInString(prefix)
			prefix = prefix[:len(prefix)-size]
		}
	}
	return prefix
}

// FolderTab remembers what the last Tab found, so the second Tab can list the
// matches. Matches is what the prompt draws under its input.
type FolderTab struct {
	Matches []string
}

// Press is one Tab on the typed text. It returns the text to show. When the
// Tab changes nothing and there is more than one choice, the choices are
// listed in Matches (up to eight, then "N more").
func (t *FolderTab) Press(typed, userHome string) string {
	text, names := CompleteFolder(typed, userHome)
	t.Matches = nil
	if text != typed || len(names) < 2 {
		return text
	}
	for i, n := range names {
		if i == maxShownMatches {
			t.Matches = append(t.Matches, fmt.Sprintf("… and %d more", len(names)-maxShownMatches))
			break
		}
		t.Matches = append(t.Matches, n+"/")
	}
	return text
}

// Clear forgets the list; any key but Tab does this.
func (t *FolderTab) Clear() { t.Matches = nil }
