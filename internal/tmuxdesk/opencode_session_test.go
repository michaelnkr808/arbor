package tmuxdesk

import (
	"context"
	"strings"
	"testing"
)

const ocNamed = "ses_0mNAf4wUvYcnSABl0QWj1jFsIh"

func TestArborNamesEachNewOpenCodeSessionInOpenCodesOwnForm(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 50; i++ {
		id, err := NewOpenCodeSessionID()
		if err != nil {
			t.Fatal(err)
		}
		if !OpenCodeSessionID(id) || !strings.HasPrefix(id, "ses_") || len(id) != 30 || seen[id] {
			t.Fatalf("id %q (seen before: %v)", id, seen[id])
		}
		seen[id] = true
	}
	for _, id := range []string{"", "ses_short", "0123abcd-0123-4abc-8abc-0123456789ab", "ses_0mNAf4wUvYcnSABl0QWj1jFsI-", "xes_0mNAf4wUvYcnSABl0QWj1jFsIh"} {
		if OpenCodeSessionID(id) {
			t.Errorf("%q passes as a session id of Arbor's", id)
		}
	}
}

func ocTail(t *testing.T, log string, n int) []string {
	t.Helper()
	args := newSession(t, log)
	return args[len(args)-n:]
}

func TestANewOpenCodeAgentStartsInTheSessionArborNamed(t *testing.T) {
	d, log, stand := openCodeDesk(t)
	st, err := d.StartRecorded(context.Background(), StartOptions{Program: ProgramOpenCode, Name: "oc", Dir: t.TempDir(), SessionID: ocNamed})
	if err != nil {
		t.Fatal(err)
	}
	if tail := ocTail(t, log, 4); strings.Join(tail, " ") != stand+" --standalone --session "+ocNamed {
		t.Errorf("args end %q", tail)
	}
	if st.SessionID != ocNamed {
		t.Errorf("started %+v", st)
	}
}

func TestAPausedOpenCodeAgentContinuesItsSessionWithItsModel(t *testing.T) {
	d, log, stand := openCodeDesk(t)
	st, err := d.StartRecorded(context.Background(), StartOptions{Program: ProgramOpenCode, Name: "oc", Dir: t.TempDir(), Resume: ocNamed, Model: "opencode/big-pickle"})
	if err != nil {
		t.Fatal(err)
	}
	args := newSession(t, log)
	if tail := args[len(args)-4:]; strings.Join(tail, " ") != stand+" --standalone --session "+ocNamed {
		t.Errorf("args end %q", tail)
	}
	if !strings.Contains(strings.Join(args, " "), "OPENCODE_CONFIG=") {
		t.Errorf("no model file: %q", args)
	}
	if st.SessionID != ocNamed {
		t.Errorf("started %+v", st)
	}
}

func TestRAfterARebootBringsBackAnOpenCodeAgentInItsSession(t *testing.T) {
	d, log, stand := openCodeDesk(t)
	st, reused, err := d.RestoreRecorded(context.Background(), StartOptions{Program: ProgramOpenCode, Name: "oc", Dir: t.TempDir(), Resume: ocNamed, NoLeftover: true}, 0)
	if err != nil || reused {
		t.Fatalf("restore %v reused %v", err, reused)
	}
	if tail := ocTail(t, log, 4); strings.Join(tail, " ") != stand+" --standalone --session "+ocNamed {
		t.Errorf("args end %q", tail)
	}
	if st.SessionID != ocNamed {
		t.Errorf("started %+v", st)
	}
}

func TestAnOpenCodeStartRefusesASessionArborDidNotName(t *testing.T) {
	for name, o := range map[string]StartOptions{
		"another program's id":   {SessionID: "0123abcd-0123-4abc-8abc-0123456789ab"},
		"a made-up resume":       {Resume: "conv-a"},
		"a short id":             {Resume: "ses_short"},
		"a new id with a resume": {Resume: ocNamed, SessionID: "ses_4mTvmqGarTGM5ESe6d2SyUdsa2"},
	} {
		d, log, _ := openCodeDesk(t)
		o.Program, o.Name, o.Dir = ProgramOpenCode, "oc", t.TempDir()
		if _, err := d.StartRecorded(context.Background(), o); err == nil {
			t.Errorf("%s: started", name)
		}
		if got := calls(t, log); len(got) != 0 {
			t.Errorf("%s: reached tmux: %q", name, got)
		}
	}
	d, log, _ := openCodeDesk(t)
	if _, _, err := d.RestoreRecorded(context.Background(), StartOptions{Program: ProgramOpenCode, Name: "oc", Dir: t.TempDir()}, 0); err == nil || !strings.Contains(err.Error(), "only into a session it named") || len(calls(t, log)) != 0 {
		t.Errorf("a bring-back with no session: %v", err)
	}
}

func TestTheWrapUpAnswerIsReadFromAboveOpenCodesBox(t *testing.T) {
	look := realOpenCode(t, "session-wrapup-120")
	got := OpenCodeAnswer(look.plain())
	for _, want := range []string{"Memory: a dated entry in NOTES.md", "Git: nothing to commit", "Open loops: none"} {
		if !strings.Contains(got, want) {
			t.Errorf("answer lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "Big Pickle") || strings.HasSuffix(got, "\n") || !strings.HasSuffix(got, "Open loops: none") {
		t.Errorf("answer ends %q", got[max(0, len(got)-80):])
	}
	if OpenCodeAnswer("nothing like OpenCode") != "" {
		t.Error("an answer read from a screen with no box")
	}
	if typed, ok := OpenCodeInputText(look.styled); !ok || typed != "" {
		t.Errorf("box %q %v", typed, ok)
	}
	if typed, ok := OpenCodeInputText(realOpenCode(t, "home-draft-120").styled); !ok || typed == "" {
		t.Errorf("draft %q %v", typed, ok)
	}
}
