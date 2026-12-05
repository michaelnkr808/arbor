package gitwork

import (
	"context"
	"os"
	"path/filepath"
	"strings"
)

// ignoredInTheWay returns the paths the merge would add or change where
// something exists on disk that HEAD does not track at that exact path: an
// ignored local file (a config file, say) or a name that differs only by case
// on a case-insensitive disk. git would replace such a file silently, and the
// "clean" status check never sees it.
//
// It asks the disk, not a list of ignored files: for each path in
// "diff-tree HEAD <merged tree>" (relative to the repository's top folder,
// which is not necessarily the folder the project was opened in) it checks the
// path and its parent folders (a parent that is a file is in the way too), so the filesystem decides what counts as
// the same name.
func (s *session) ignoredInTheWay(ctx context.Context, mergedTree string) ([]string, error) {
	top, err := s.text(ctx, "rev-parse", "--show-toplevel")
	if err != nil {
		return nil, err
	}
	in, err := s.must(ctx, nil, "diff-tree", "-r", "--name-only", "--no-renames", "-z", "HEAD", mergedTree)
	if err != nil {
		return nil, err
	}
	// Every path or parent folder that exists on disk, once.
	existing := []string{}
	seen := map[string]bool{}
	for _, p := range strings.Split(string(in), "\x00") {
		if p == "" {
			continue
		}
		parts := strings.Split(p, "/")
		for i := range parts {
			prefix := strings.Join(parts[:i+1], "/")
			if seen[prefix] {
				continue
			}
			seen[prefix] = true
			info, err := os.Lstat(filepath.Join(top, filepath.FromSlash(prefix)))
			if err != nil {
				continue
			}
			// A parent folder that exists is fine (the merge adds files
			// into it); a parent that is a file, or the path itself, is in the way.
			if i < len(parts)-1 && info.IsDir() {
				continue
			}
			existing = append(existing, prefix)
		}
	}
	// Which of those does HEAD track at exactly that path (file or folder)?
	tracked := map[string]bool{}
	const chunk = 200
	for i := 0; i < len(existing); i += chunk {
		end := min(i+chunk, len(existing))
		args := append([]string{"ls-tree", "--full-tree", "--name-only", "-z", "HEAD", "--"}, existing[i:end]...)
		out, err := s.must(ctx, nil, args...)
		if err != nil {
			return nil, err
		}
		for _, name := range strings.Split(string(out), "\x00") {
			if name != "" {
				tracked[name] = true
			}
		}
	}
	var hits []string
	for _, p := range existing {
		if !tracked[p] {
			hits = append(hits, p)
		}
	}
	return hits, nil
}
