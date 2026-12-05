package agentsview

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"
)

func TestParseLaunchKeepsEveryFlagExceptResumeAndThePrompt(t *testing.T) {
	argv := []string{"claude", "--dangerously-skip-permissions", "--permission-mode", "auto", "--model", "fable",
		"--append-system-prompt-file", "/roles/lead.md", "--effort", "high", "--settings", `{"statusLine":{"type":"command","command":"arbor statusline"}}`, "--resume", "abc-123", "do the thing"}
	got, why := ParseLaunch(argv)
	want := RestartLaunch{Model: "fable", PromptFile: "/roles/lead.md", Permission: "auto", Skip: true, Args: []string{"--effort", "high"}}
	if why != "" || !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v (%q), want %+v", got, why, want)
	}
}

func TestParseLaunchDropsEveryResumeSpelling(t *testing.T) {
	for _, argv := range [][]string{
		{"claude", "--model", "haiku", "-r", "id1"},
		{"claude", "--model", "haiku", "--resume=id1"},
		{"claude", "--model", "haiku", "--continue"},
		{"claude", "-c", "--model", "haiku"},
		{"node", "/x/claude/cli.js", "--model=haiku", "--resume", "id1"},
	} {
		got, why := ParseLaunch(argv)
		if why != "" || !reflect.DeepEqual(got, RestartLaunch{Model: "haiku"}) {
			t.Errorf("%v: got %+v (%q)", argv, got, why)
		}
	}
}

func TestParseLaunchRefusesWhatItCannotKeepOrRead(t *testing.T) {
	for name, argv := range map[string][]string{
		"a flag Arbor controls":     {"claude", "--model", "haiku", "--agent", "x"},
		"unknown flag, then a word": {"claude", "--model", "haiku", "--frobnicate", "x.json"},
		"print mode":                {"claude", "-p", "hi"},
		"value cut off":             {"claude", "--model"},
		"not claude":                {"vim", "file.txt"},
		"empty":                     {},
		"bad permission":            {"claude", "--permission-mode", "weird"},
		"flag as the value":         {"claude", "--model", "--effort", "low"},
	} {
		if _, why := ParseLaunch(argv); why == "" {
			t.Errorf("%s: accepted %v", name, argv)
		}
	}
}

func TestLaunchOfReadsThroughTheArgvReader(t *testing.T) {
	s, _, _, _ := newState(t)
	s.agents.launchArgv = func(pid int) ([]string, error) {
		if pid == 7 {
			return []string{"claude", "--model", "haiku", "--effort", "low", "--resume", "x"}, nil
		}
		return nil, errors.New("gone")
	}
	if l, why := s.LaunchOf(7, ""); why != "" || l.Model != "haiku" || !reflect.DeepEqual(l.Args, []string{"--effort", "low"}) {
		t.Errorf("got %+v %q", l, why)
	}
	if _, why := s.LaunchOf(8, ""); why != "can't read how it was started" {
		t.Errorf("unreadable: %q", why)
	}
}

func TestLaunchOptionsCarryTheFlagsAndTheResume(t *testing.T) {
	o := launchOptions("sid", "/work", "my agent", RestartLaunch{Model: "haiku", Args: []string{"--effort", "low"}, Skip: true})
	if o.Resume != "sid" || o.Model != "haiku" || !o.SkipPermissions || o.Dir != "/work" || !reflect.DeepEqual(o.Args, []string{"--effort", "low"}) {
		t.Errorf("options = %+v", o)
	}
}

func TestWaitNameFreeReusesTheNameOnceItIsFreedAndGivesUpIfNot(t *testing.T) {
	calls := 0
	freed := func(context.Context) ([]string, error) {
		calls++
		if calls < 3 {
			return []string{"agent", "other"}, nil
		}
		return []string{"other"}, nil
	}
	if !waitNameFree(context.Background(), "agent", freed, time.Millisecond, time.Second) || calls != 3 {
		t.Errorf("did not wait for the name to be freed (calls %d)", calls)
	}
	stays := func(context.Context) ([]string, error) { return []string{"agent"}, nil }
	if waitNameFree(context.Background(), "agent", stays, time.Millisecond, 20*time.Millisecond) {
		t.Error("said the name was free while a session still had it (the start then takes name-2)")
	}
}
