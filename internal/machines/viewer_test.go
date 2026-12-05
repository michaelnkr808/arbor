package machines

import (
	"slices"
	"testing"
)

// The viewer's ssh (tmuxdesk/viewer.go): a terminal, the same timeouts as the
// report's ssh, no BatchMode (the pane is a terminal where ssh may ask), and
// the remote command after "--" and the destination, as one word.
func TestViewerArgs(t *testing.T) {
	m := Machine{Name: "studio", Dest: "me@studio.local"}
	got := ViewerArgs(m, RemoteCommand(m, "attach", "%12"))
	want := []string{"-t", "-o", "ConnectTimeout=8", "-o", "ServerAliveInterval=15", "-o", "ServerAliveCountMax=3",
		"--", "me@studio.local", "sh -c " + ShellQuote(findArbor()) + " arbor 'attach' '%12'"}
	if !slices.Equal(got, want) {
		t.Fatalf("ViewerArgs =\n%q\nwant\n%q", got, want)
	}
	// With a saved path, and for the machine's own desk.
	m.Arbor = "/opt/my tools/arbor"
	got = ViewerArgs(m, RemoteCommand(m, "desk"))
	if got[len(got)-1] != "'/opt/my tools/arbor' 'desk'" || got[len(got)-2] != "me@studio.local" || got[len(got)-3] != "--" {
		t.Fatalf("the desk's args end %q", got[len(got)-3:])
	}
}

func TestSSHProgram(t *testing.T) {
	t.Setenv("ARBOR_SSH", "")
	if got := SSHProgram(); got != "ssh" {
		t.Fatalf("SSHProgram() = %q, want ssh", got)
	}
	t.Setenv("ARBOR_SSH", "/usr/local/bin/my-ssh")
	if got := SSHProgram(); got != "/usr/local/bin/my-ssh" {
		t.Fatalf("SSHProgram() = %q, want ARBOR_SSH", got)
	}
}
