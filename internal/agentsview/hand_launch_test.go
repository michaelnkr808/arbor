package agentsview

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func TestLaunchOfKeepsWhatItCanAndNamesTheRest(t *testing.T) {
	r, _ := resumeRig(t)
	for name, c := range map[string]struct {
		argv              []string
		flags, args, lost []string
		model             string
		refused           bool
	}{
		"folders after one --add-dir":    {[]string{"--add-dir", "/a", "/b", "--model", "opus"}, []string{"--add-dir", "/a", "--add-dir", "/b"}, nil, nil, "opus", false},
		"a switch, then its first words": {[]string{"--chrome", "fix it"}, []string{"--chrome"}, nil, nil, "", false},
		"first words after --":           {[]string{"--model", "opus", "--", "--agent"}, nil, nil, nil, "opus", false},
		"-n is its name":                 {[]string{"-n", "Kit"}, nil, []string{"--name", "Kit"}, nil, "", false},
		"its own settings file":          {[]string{"--settings", "/s.json", "--model", "opus", "--chrome"}, []string{"--chrome"}, nil, []string{"--settings"}, "opus", true},
		"two settings":                   {[]string{"--settings", "{\"env\":{\"A\":\"1\"}}", "--settings", "{}", "--effort", "low"}, nil, []string{"--effort", "low"}, []string{"--settings"}, "", true},
		"an agent and a value cut off":   {[]string{"--agent=x", "--effort", "low", "--model"}, nil, []string{"--effort", "low"}, []string{"--agent", "--model"}, "", true},
		"a word tmux would eat":          {[]string{"--frobnicate=a\\;", "--chrome"}, []string{"--chrome"}, nil, []string{"--frobnicate"}, "", true},
	} {
		t.Run(name, func(t *testing.T) {
			r.s.agents.launchArgv = func(int) ([]string, error) { return append([]string{"claude"}, c.argv...), nil }
			l, why := r.s.LaunchOf(4242, "")
			if (why != "") != c.refused || !slices.Equal(l.Flags, c.flags) || !slices.Equal(l.Args, c.args) || !slices.Equal(l.Lost, c.lost) || l.Model != c.model {
				t.Errorf("%+v, reason %q", l, why)
			}
		})
	}
}

func TestAHandStartedAgentsOwnPromptFileComesBackOnEveryLaterStart(t *testing.T) {
	r, calls := resumeRig(t)
	if err := os.WriteFile(filepath.Join(r.alpha.Path, "role.md"), []byte("You are Kit."), 0o600); err != nil {
		t.Fatal(err)
	}
	said := func(o int) string {
		data, _ := os.ReadFile((*calls)[o].PromptFile)
		return string(data)
	}
	n := askedRecord(t, r, "tmux-7", "tmux-7")
	tracking.KeepLaunched(n, tracking.Launched{Model: "opus", PromptFile: "role.md", Name: "Kit"})
	n.ResumeID, n.ClaudeCwd = "sess-1", r.alpha.Path
	r.s.syncRoles()
	ctx := tracking.WithLaunched(context.Background(), tracking.LaunchedOf(n))
	if _, err := r.s.ResumeAgent(ctx, tree.RuntimeClaude, "sess-1", r.alpha.Path, "Kit", false); err != nil {
		t.Fatal(err)
	}
	if _, err := r.s.ResumeAgent(context.Background(), tree.RuntimeClaude, "sess-1", r.alpha.Path, "tmux-7", false); err != nil {
		t.Fatal(err)
	}
	spec := RestoreSpec{Runtime: tree.RuntimeClaude, ID: "sess-1", Dir: r.alpha.Path, Name: "tmux-7", Model: "opus", PromptFile: n.AgentPromptFile, OwnerName: "Kit"}
	if _, err := r.s.RestoreAgent(context.Background(), spec); err != nil {
		t.Fatal(err)
	}
	for i, road := range []string{"w", ":restart", "R"} {
		if o := (*calls)[i]; o.Model != "opus" || !strings.Contains(strings.Join(o.Args, " "), "--name Kit") || !strings.Contains(said(i), "You are Kit.") {
			t.Errorf("%s: started with %+v, its prompt %q", road, o, said(i))
		}
	}
	if err := os.Remove(filepath.Join(r.alpha.Path, "role.md")); err != nil {
		t.Fatal(err)
	}
	if _, err := r.s.ResumeAgent(ctx, tree.RuntimeClaude, "sess-1", r.alpha.Path, "Kit", false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(said(3), "You are Kit.") || strings.Contains(r.s.roles.note, "started without its own prompt file") {
		t.Errorf("Arbor kept the text it ran with, and its prompt is %q, told %q", said(3), r.s.roles.note)
	}
}

func TestAHandStartedAgentWhosePromptFileIsGoneStartsWithoutItAndSaysSo(t *testing.T) {
	r, calls := resumeRig(t)
	ctx := tracking.WithLaunched(context.Background(), tracking.Launched{Model: "opus", PromptFile: "/nowhere/role.md"})
	if _, err := r.s.ResumeAgent(ctx, tree.RuntimeClaude, "sess-1", r.alpha.Path, "Kit", false); err != nil {
		t.Fatal(err)
	}
	if o := (*calls)[0]; o.Model != "opus" || !strings.Contains(r.s.roles.note, "Kit started without its own prompt file: Arbor can't find /nowhere/role.md") {
		t.Errorf("started with %+v, told %q", o, r.s.roles.note)
	}
}
