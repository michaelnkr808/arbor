package testkit

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

func HideFromPath(names ...string) func() {
	restoreTraces := keepTracesOut()
	original := os.Getenv("PATH")
	root := ""
	var dirs []string
	for i, dir := range filepath.SplitList(original) {
		if !holdsAny(dir, names) {
			dirs = append(dirs, dir)
			continue
		}
		if root == "" {
			made, err := os.MkdirTemp("", "arbor-hidden-path-")
			if err != nil {
				panic(err)
			}
			root = made
		}
		abs, err := filepath.Abs(dir)
		if err != nil {
			os.RemoveAll(root)
			panic(err)
		}
		entries, err := os.ReadDir(abs)
		if err != nil {
			continue
		}
		mirror := filepath.Join(root, strconv.Itoa(i))
		if err := os.Mkdir(mirror, 0o700); err != nil {
			os.RemoveAll(root)
			panic(err)
		}
		for _, e := range entries {
			if !slices.Contains(names, e.Name()) {
				_ = os.Symlink(filepath.Join(abs, e.Name()), filepath.Join(mirror, e.Name()))
			}
		}
		dirs = append(dirs, mirror)
	}
	os.Setenv("PATH", strings.Join(dirs, string(os.PathListSeparator)))
	return func() {
		os.Setenv("PATH", original)
		if root != "" {
			os.RemoveAll(root)
		}
		restoreTraces()
	}
}

func holdsAny(dir string, names []string) bool {
	for _, n := range names {
		if _, err := os.Lstat(filepath.Join(dir, n)); err == nil {
			return true
		}
	}
	return false
}
