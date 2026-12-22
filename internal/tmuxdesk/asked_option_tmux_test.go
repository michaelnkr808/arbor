package tmuxdesk

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestAStartUnderAClashSuffixKeepsTheAskedNameOnItsSession(t *testing.T) {
	d, run := privateDesk(t)
	run("set-option", "-g", "default-shell", "/bin/sh")
	_, prog := argvRecorder(t)
	d.ClaudeBin = prog
	dir := t.TempDir()
	run("new-session", "-d", "-s", "ask", "-c", dir)
	st, err := d.StartRecorded(context.Background(), StartOptions{Name: "ask", Asked: "ask", Dir: dir, ProjectID: "p1"})
	if err != nil {
		t.Fatal(err)
	}
	if st.Name != "ask-2" {
		t.Fatalf("started as %q, want ask-2", st.Name)
	}
	owners, err := d.PaneOwnerInfo(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, o := range owners {
		switch o.Session {
		case "ask-2":
			found = true
			if o.Asked != "ask" {
				t.Errorf("the pane list gives asked name %q, want ask", o.Asked)
			}
		case "ask":
			if o.Asked != "" {
				t.Errorf("the owner's own session got asked name %q", o.Asked)
			}
		}
	}
	if !found {
		t.Fatal("the started session is not in the pane list")
	}
	plain, err := d.StartRecorded(context.Background(), StartOptions{Name: "plain", Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if v := strings.TrimSpace(run("show-options", "-t", "="+plain.Name+":", "-qv", AskedOption)); v != "" {
		t.Errorf("a start with no asked name set the option: %q", v)
	}
	for _, p := range []string{st.Pane, plain.Pane} {
		waitFor(t, "the stand-in in "+p+" to write its arguments and run sleep", 5*time.Second, func() bool {
			return strings.TrimSpace(run("display-message", "-p", "-t", p, "#{pane_current_command}")) == "sleep"
		})
	}
}
