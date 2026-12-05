package machines

import (
	"os"
	"strings"
)

// This file is the one place that builds a command for the other machine.
//
// The idea in plain words: ssh hands the remote command to the other
// machine's login shell as one string, so every word in it must be quoted for
// a POSIX shell. When the owner saved the path of arbor there, that path is
// run. Otherwise a tiny sh script tries the places arbor is usually installed
// (a non-login ssh command gets a bare PATH, so "arbor" alone is often not
// found), and says "arbor is not installed" with exit status 127 when none
// has it, which the client tells apart from a machine it can't reach.

// arborPlaces are the places tried in turn when no path is saved. The first
// is whatever "arbor" is on the PATH ssh gives.
var arborPlaces = []string{"arbor", "$HOME/go/bin/arbor", "$HOME/.local/bin/arbor", "/opt/homebrew/bin/arbor", "/usr/local/bin/arbor"}

// NotInstalledText is what the finder script prints when no place has arbor.
const NotInstalledText = "arbor is not installed"

// findArbor is the finder script. "$@" is the arguments after it; a place
// with a slash must be an executable file, the bare name must be a command.
func findArbor() string {
	var b strings.Builder
	b.WriteString("for a in")
	for _, p := range arborPlaces {
		b.WriteString(" \"" + p + "\"")
	}
	b.WriteString("; do case $a in */*) [ -f \"$a\" ] && [ -x \"$a\" ] && exec \"$a\" \"$@\";; *) command -v \"$a\" >/dev/null 2>&1 && exec \"$a\" \"$@\";; esac; done; ")
	b.WriteString("echo '" + NotInstalledText + "' >&2; exit 127")
	return b.String()
}

// RemoteCommand is the single string given to ssh to run arbor with args on
// machine m: the saved path (quoted) and the args (each quoted), or the
// finder script run by sh with the args after it.
func RemoteCommand(m Machine, args ...string) string {
	var b strings.Builder
	if m.Arbor != "" {
		b.WriteString(ShellQuote(m.Arbor))
	} else {
		b.WriteString("sh -c " + ShellQuote(findArbor()) + " arbor")
	}
	for _, a := range args {
		b.WriteString(" " + ShellQuote(a))
	}
	return b.String()
}

// SSHProgram is the ssh program Arbor runs: the one ARBOR_SSH names, else
// "ssh" (found on the PATH).
func SSHProgram() string {
	if p := os.Getenv("ARBOR_SSH"); p != "" {
		return p
	}
	return "ssh"
}

// ViewerArgs are the arguments ssh gets to show something of m in a terminal
// pane on this computer (a viewer, tmuxdesk/viewer.go): a terminal (-t), a
// short connect timeout, a check that the link is alive every 15 seconds
// (three missed answers end it), then the destination and the remote command.
// There is no BatchMode: the viewer is a real terminal, so a question ssh asks
// is asked there, where the owner can answer it.
func ViewerArgs(m Machine, remote string) []string {
	return []string{"-t", "-o", "ConnectTimeout=8", "-o", "ServerAliveInterval=15", "-o", "ServerAliveCountMax=3", "--", m.Dest, remote}
}

// ShellQuote quotes s as one word for a POSIX shell: inside single quotes
// nothing is special, and a single quote itself is closed, written as "'",
// and opened again.
func ShellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'"'"'`) + "'"
}
