package selfupdate

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

const Mark = "download"

type Kind int

const (
	Source Kind = iota
	Download
	Homebrew
	GoInstall
	Other
)

type Install struct {
	Kind    Kind
	Version string
	Path    string
	file    os.FileInfo
}

func Detect(built, mark, shown string, cloned bool, exe string) Install {
	n, ok := parse(shown)
	if !ok || cloned && strings.TrimSpace(built) == "" {
		return Install{Kind: Source}
	}
	in := Install{Kind: Other, Version: n.String(), Path: exe}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		in.Path = real
	}
	switch {
	case strings.Contains(in.Path, "/Cellar/"):
		in.Kind = Homebrew
	case strings.TrimSpace(built) == "":
		in.Kind = GoInstall
	case mark == Mark:
		if info, err := os.Lstat(in.Path); err == nil && info.Mode().IsRegular() && mine(info) {
			in.Kind, in.file = Download, info
		}
	}
	return in
}

func (in Install) Command() string {
	switch in.Kind {
	case Homebrew:
		return "brew upgrade arbor"
	case GoInstall:
		return "go install github.com/michaelnkr808/arbor/cmd/arbor@latest"
	case Source, Download, Other:
	}
	return ""
}

func mine(info os.FileInfo) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == os.Getuid()
}

func unchanged(was, now os.FileInfo) bool {
	return was != nil && now != nil && os.SameFile(was, now) && was.Size() == now.Size() && was.ModTime().Equal(now.ModTime())
}
