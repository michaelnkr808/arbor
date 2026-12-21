package workspace

import (
	"os"
	"path/filepath"
	"strings"
)

// Which folders can be projects. The desk's project switcher, a plain start
// and arbor setup all ask these, so they agree.

// IsHomeOrRoot reports whether path is the user's home folder or the root
// folder "/". Arbor opens Personal there instead of a project. Folders are
// compared with os.SameFile, not by spelling, because the same folder can be
// written several ways (on macOS /users/me and /Users/me are one folder).
func IsHomeOrRoot(path, userHome string) bool {
	return sameFile(path, userHome) || sameFile(path, "/")
}

// sameFile reports whether two paths are the same existing folder or file.
func sameFile(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	infoA, errA := os.Stat(a)
	infoB, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(infoA, infoB)
}

// insideGitDir reports whether any part of the path is a ".git" folder. The
// path is resolved first, so a link into a .git folder is caught too.
func insideGitDir(path string) bool {
	if resolved, err := CanonicalPath(path); err == nil {
		path = resolved
	}
	for _, part := range strings.Split(filepath.ToSlash(path), "/") {
		if part == ".git" {
			return true
		}
	}
	return false
}

// FolderRefusal explains, in plain words, why a folder can't be a project, or
// returns "" when it can. Home and "/" are refused (Personal is for those),
// and so is anything inside a .git folder.
func FolderRefusal(path, userHome string) string {
	switch {
	case sameFile(path, userHome):
		return "That is your home folder. Use Personal for things that are not about one folder."
	case sameFile(path, "/"):
		return "That is the top-level folder of the computer, which is too big to be a project."
	case insideGitDir(path):
		return "That is inside a .git folder, which is git's own data, not a project."
	}
	return ""
}
