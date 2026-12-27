package programs

import "testing"

func TestAConversationIsProvenByTheWordsEachProgramResumesItWith(t *testing.T) {
	const id, other = "11111111-2222-7333-8444-555555555555", "99999999-2222-7333-8444-555555555555"
	for _, k := range All() {
		if k.IsClaudeCode() {
			continue
		}
		t.Run(k.Name, func(t *testing.T) {
			resume := k.Launch().Resume
			if len(resume) < 2 || resume[1] != WordID {
				t.Fatalf("it resumes with %q", resume)
			}
			line := func(words ...string) []string { return append([]string{"/opt/bin/" + k.Program}, words...) }
			for name, argv := range map[string][]string{
				"as the table says": line(resume[0], id),
				"under node":        append([]string{"node"}, line(resume[0], id)...),
				"then a message":    line(resume[0], id, "go on"),
			} {
				if !k.Resumes(argv, id) {
					t.Errorf("%s: %q does not prove %s", name, argv, id)
				}
				if k.Resumes(argv, other) || k.Resumes(argv, "") {
					t.Errorf("%s: %q proves another conversation", name, argv)
				}
			}
			for name, argv := range map[string][]string{
				"no conversation":   line(resume[0]),
				"a plain start":     line(),
				"in a message":      line("--", resume[0], id),
				"an unknown flag":   line("--made-up", resume[0], id),
				"another program":   {"/opt/bin/other", resume[0], id},
				"a flag for its id": line(resume[0], "--made-up", id),
			} {
				if k.Resumes(argv, id) {
					t.Errorf("%s: %q proves a conversation", name, argv)
				}
			}
		})
	}
	open, grok := ByID(IDOpenCode), ByID(IDGrok)
	for name, c := range map[string]struct {
		k    Kind
		argv []string
		want bool
	}{
		"joined":         {open, []string{"opencode", "--session=" + id}, true},
		"after a folder": {open, []string{"opencode", "/work", "--standalone", "--session", id}, true},
		"twice":          {open, []string{"opencode", "--session", id, "--session", other}, false},
		"a job":          {open, []string{"opencode", "run", "--session", id}, false},
		"a fork":         {grok, []string{"grok", "--resume", id, "--fork-session"}, false},
		"with a model":   {grok, []string{"grok", "-m", "some-model", "--resume", id}, true},
		"printed":        {grok, []string{"grok", "--resume", id, "-p", "hi"}, false},
		"a model's name": {grok, []string{"grok", "-m", "--resume", id}, false},
	} {
		if got := c.k.Resumes(c.argv, id); got != c.want {
			t.Errorf("%s: %q %v, want %v", name, c.argv, got, c.want)
		}
	}
}
