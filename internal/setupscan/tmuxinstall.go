package setupscan

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

type TmuxInstall struct {
	Command  []string
	Hint     string
	IfFailed string
}

var tmuxInstallers = []struct {
	goos  string
	words []string
}{
	{"darwin", []string{"brew", "install", "tmux"}},
	{"linux", []string{"apt", "install", "tmux"}},
	{"linux", []string{"dnf", "install", "tmux"}},
	{"linux", []string{"pacman", "-S", "tmux"}},
	{"linux", []string{"zypper", "install", "tmux"}},
	{"linux", []string{"apk", "add", "--update-cache", "tmux"}},
}

func HowToInstallTmux(goos string, root bool, lookPath func(string) (string, error)) TmuxInstall {
	there := func(name string) bool {
		_, err := lookPath(name)
		return err == nil
	}
	for _, by := range tmuxInstallers {
		if by.goos != goos || !there(by.words[0]) {
			continue
		}
		words := slices.Clone(by.words)
		if goos == "linux" && !root {
			if !there("sudo") {
				return TmuxInstall{Hint: "as root, run: " + strings.Join(words, " ")}
			}
			words = append([]string{"sudo"}, words...)
		}
		how := TmuxInstall{Command: words, Hint: strings.Join(words, " ")}
		switch by.words[0] {
		case "apt":
			how.IfFailed = "if the package list is missing or old, try " + strings.TrimSuffix(how.Hint, "install tmux") + "update, then arbor again"
		case "pacman":
			how.IfFailed = "if the package list is missing or old, run " + strings.TrimSuffix(how.Hint, "-S tmux") + "-Syu tmux (it upgrades the whole system too), then arbor again"
		}
		return how
	}
	if goos == "darwin" {
		return TmuxInstall{Hint: "install Homebrew from https://brew.sh, then run: brew install tmux"}
	}
	return TmuxInstall{Hint: "install tmux with your system's package manager"}
}

const (
	tmuxNeedsMajor = 3
	tmuxNeedsMinor = 2
	TmuxNeeds      = "3.2"
)

var tmuxVersion = regexp.MustCompile(`^tmux (?:next-)?(\d+)\.(\d+)`)

func TmuxTooOld(said string) bool {
	m := tmuxVersion.FindStringSubmatch(strings.TrimSpace(said))
	if m == nil {
		return false
	}
	major, err1 := strconv.Atoi(m[1])
	minor, err2 := strconv.Atoi(m[2])
	if err1 != nil || err2 != nil {
		return false
	}
	return major < tmuxNeedsMajor || major == tmuxNeedsMajor && minor < tmuxNeedsMinor
}
