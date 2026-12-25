package programs

import "testing"

func TestACodexResumeLineGivesItsIDWhateverFlagsItHas(t *testing.T) {
	const id = "0199aaaa-0000-7000-8000-000000000002"
	for _, c := range []struct {
		line    []string
		id      string
		resumes bool
	}{
		{[]string{"codex", "--yolo", "resume", id}, id, true},
		{[]string{"codex", "resume", "--yolo", id}, id, true},
		{[]string{"codex", "resume", "--all", id}, id, true},
		{[]string{"codex", "resume", "--include-non-interactive", id, "go on"}, id, true},
		{[]string{"codex", "--cloud", "--env", "e1", "resume", id}, id, true},
		{[]string{"node", "/opt/codex.js", "--yolo", "-m", "gpt-5.5", "resume", id}, id, true},
		{[]string{"codex", "--yolo", "resume"}, "", true},
		{[]string{"codex", "resume", "--last", id}, "", true},
		{[]string{"codex", "resume", "--not-known", id}, "", true},
		{[]string{"codex", "--yolo", "fix resume"}, "", false},
		{[]string{"codex", "--env", "resume"}, "", true},
		{[]string{"codex", "--yolo"}, "", false},
	} {
		if got, resumes := ByID(IDCodex).ResumeLine(c.line); got != c.id || resumes != c.resumes {
			t.Errorf("%q: %q %v, want %q %v", c.line, got, resumes, c.id, c.resumes)
		}
	}
	if k := ByID(IDCodex); !k.OneShot([]string{"codex", "--yolo", "exec", "x"}) || k.OneShot([]string{"codex", "--yolo", "exec x"}) {
		t.Error("a job after --yolo is a one-shot run, a prompt is not")
	}
}
