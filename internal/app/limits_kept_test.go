package app

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/crew"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
)

const (
	ordinaryFlags = "--disallowedTools 'Bash(rm -rf *)' 'Read(.env)' --chrome"
	secretRule    = "--disallowedTools 'Bash(API_TOKEN=hunter2 deploy:*)' --chrome"
	secretDebug   = "--debug ghp_abcdefghijklmnopqrst1234 --chrome"
	skipsNow      = "{\"type\":\"user\",\"permissionMode\":\"bypassPermissions\"}\n"
)

func startedAgain(t *testing.T, flags, prompt string, paused bool, also ...func(*deskEnv, *tree.Node)) (*deskEnv, *[]tmuxdesk.StartOptions) {
	t.Helper()
	e := ownScene(t)
	path := e.ws.SessionPath(e.b.ID)
	saved, err := tree.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range saved.Nodes {
		if n.ResumeID == "conv-bravo" {
			n.AgentFlags, n.AgentPromptFile, n.SkipPermissions = flags, prompt, true
			n.Paused, n.StoppedByRestart = paused, !paused
			for _, set := range also {
				set(e, n)
			}
		}
	}
	if err := tree.Save(path, saved); err != nil {
		t.Fatal(err)
	}
	tree.ForgetHeldFlags()
	reopen(t, e)
	asked := restoreWorld(t, e.m, map[string]string{"conv-bravo": bravoDir[e]})
	transcript := filepath.Join(e.m.userHome, ".claude", "projects", crew.Slug(realPathOf(t, bravoDir[e])), "conv-bravo.jsonl")
	if err := os.WriteFile(transcript, []byte(skipsNow), 0o600); err != nil {
		t.Fatal(err)
	}
	return e, asked
}

func eachStartAgain(t *testing.T, flags, prompt string, check func(t *testing.T, e *deskEnv, o tmuxdesk.StartOptions, before string), also ...func(*deskEnv, *tree.Node)) {
	for name, c := range map[string]struct {
		paused bool
		start  func(t *testing.T, e *deskEnv) string
	}{
		"R": {false, func(t *testing.T, e *deskEnv) string {
			runFlow(e.m, pressCmd(e.m, "R"))
			asks := e.m.tv.RestorePrompt()
			runFlow(e.m, pressCmd(e.m, "y"))
			return asks
		}},
		"w on a stopped row": {false, func(t *testing.T, e *deskEnv) string {
			cursorOnAgent(t, e, "bravo", e.b)
			cmd := pressCmd(e.m, "w")
			says := e.m.notice
			runFlow(e.m, cmd)
			return says
		}},
		"w on a paused row": {true, func(t *testing.T, e *deskEnv) string {
			cursorOnAgent(t, e, "bravo", e.b)
			cmd := pressCmd(e.m, "w")
			says := e.m.notice
			runFlow(e.m, cmd)
			return says
		}},
	} {
		t.Run(name, func(t *testing.T) {
			e, asked := startedAgain(t, flags, prompt, c.paused, also...)
			before := c.start(t, e)
			if len(*asked) != 1 || (*asked)[0].Resume != "conv-bravo" {
				t.Fatalf("started %+v, notice %q", *asked, e.m.notice)
			}
			check(t, e, (*asked)[0], before)
		})
	}
}

func TestAnAgentThatLostItsDenyRulesAsksForPermissionsAndTheOwnerIsTold(t *testing.T) {
	eachStartAgain(t, secretRule, "", func(t *testing.T, e *deskEnv, o tmuxdesk.StartOptions, before string) {
		if o.SkipPermissions || o.Permission != "default" || !slices.Equal(o.ExtraFlags, []string{"--chrome"}) {
			t.Errorf("started with skip %v, mode %q, flags %q", o.SkipPermissions, o.Permission, o.ExtraFlags)
		}
		log := strings.Join(logLines(t, e.ws, "bravo", "--disallowedTools"), "\n")
		for where, said := range map[string]string{"before": before, "the notice": e.m.notice, "the log": log} {
			if !strings.Contains(said, "--disallowedTools") || !strings.Contains(said, "so it asks for permissions") || strings.Contains(said, "hunter2") {
				t.Errorf("%s: %q", where, said)
			}
		}
		if n := conversationNode(onDisk(t, e.ws, e.b), "conv-bravo"); n == nil || n.SkipPermissions || n.LaunchGone != "--disallowedTools" {
			t.Errorf("its record: %+v", n)
		}
	})
}

func TestAnAgentWithOrdinaryDenyRulesComesBackWithAllOfThemAndItsSkip(t *testing.T) {
	eachStartAgain(t, ordinaryFlags, "", func(t *testing.T, e *deskEnv, o tmuxdesk.StartOptions, before string) {
		if !o.SkipPermissions || tmuxdesk.JoinFlags(o.ExtraFlags) != "--disallowedTools 'Bash(rm -rf *)' --disallowedTools 'Read(.env)' --chrome" && tmuxdesk.JoinFlags(o.ExtraFlags) != ordinaryFlags {
			t.Errorf("started with skip %v, flags %s", o.SkipPermissions, tmuxdesk.JoinFlags(o.ExtraFlags))
		}
		if strings.Contains(before+e.m.notice, "can't bring back") {
			t.Errorf("before %q, after %q", before, e.m.notice)
		}
	})
}

func TestALostFlagThatLimitsNothingKeepsTheSkipAndIsNamed(t *testing.T) {
	eachStartAgain(t, secretDebug, "", func(t *testing.T, e *deskEnv, o tmuxdesk.StartOptions, before string) {
		if !o.SkipPermissions || !strings.Contains(before, "--debug") || !strings.Contains(e.m.notice, "--debug") || strings.Contains(before+e.m.notice, "asks for permissions") {
			t.Errorf("skip %v, before %q, after %q", o.SkipPermissions, before, e.m.notice)
		}
	})
}

func TestCloseOfAnAgentThatLostItsDenyRulesStartsItAskingAndSaysSo(t *testing.T) {
	real := closeStart
	r := newCloseEnv(t)
	stub := closeStart
	closeStart = func(m *Model) func(context.Context, string, string, bool, string) (tmuxdesk.Started, error) {
		start := real(m)
		return func(ctx context.Context, dir, name string, skip bool, id string) (tmuxdesk.Started, error) {
			_, _ = start(ctx, dir, name, skip, id)
			return stub(m)(ctx, dir, name, skip, id)
		}
	}
	var asked []tmuxdesk.StartOptions
	r.m.agents.SetRestoreStart(func(_ context.Context, o tmuxdesk.StartOptions, _ int) (tmuxdesk.Started, bool, error) {
		asked = append(asked, o)
		return tmuxdesk.Started{Name: o.Name, Pane: closeNewPane, PID: closeNewPID, SessionID: o.SessionID}, true, nil
	})
	n := r.m.tree.Get(r.nodes["solo"])
	n.AgentFlags, n.LaunchLost, n.SkipPermissions = "--chrome", "--disallowedTools", true
	if err := os.WriteFile(filepath.Join(filepath.Dir(r.transcript), "sess-solo.jsonl"), []byte(skipsNow), 0o600); err != nil {
		t.Fatal(err)
	}
	selectAgent(t, r.m, "solo")
	colon(r.m, "close")
	question := r.m.closePrompt()
	closeStep(r.m, pressCmd(r.m, "y"))
	r.set(t, "solo", "working")
	r.finish(t, "solo")
	if len(r.skips) != 1 || r.skips[0] || n.SkipPermissions || n.LaunchGone != "--disallowedTools" {
		t.Errorf("started with skip %v, its record says skip %v, gone %q", r.skips, n.SkipPermissions, n.LaunchGone)
	}
	if len(asked) != 1 || asked[0].SkipPermissions || asked[0].Permission != "default" || n.AgentPermission != "default" {
		t.Errorf("tmux was asked for %+v", asked)
	}
	for where, said := range map[string]string{"the question": question, "the notice": r.m.notice, "the log": strings.Join(logLines(t, r.m.ws, "solo", "closed: started again"), "\n")} {
		if !strings.Contains(said, "without its --disallowedTools, which Arbor can't bring back, so it asks for permissions") {
			t.Errorf("%s: %q", where, said)
		}
	}
}

func TestAProjectsPanesNameTheFlagsItsAgentsComeBackWithout(t *testing.T) {
	r := newResumeEnv(t)
	r.pauseOf(t, "boss", "spec", "solo")
	n := r.node("solo")
	n.AgentFlags, n.LaunchLost, n.SkipPermissions = "--chrome", "--tools", true
	r.onHeading()
	if text := r.m.pauseAllText(200, 40); !strings.Contains(text, "solo, without its --tools, which Arbor can't bring back, so it asks for permissions") {
		t.Errorf("the pane:\n%s", text)
	}
	r.runAll(t)
	for where, said := range map[string]string{"notice": r.m.notice, "log": closeLogText(r.m)} {
		if !strings.Contains(said, "solo (--tools, so it asks for permissions)") {
			t.Errorf("%s: %q", where, said)
		}
	}
}

func TestAHandStartedAgentThatLosesItsSettingsAsksForPermissionsAndTheOwnerIsTold(t *testing.T) {
	e := handStartedAs(t, "--dangerously-skip-permissions", "--settings", "/home/o/mine.json", "--chrome")
	runFlow(e.m, e.stopsIt(t))
	e.isGone(t)
	e.poll(t)
	reopen(t, e)
	if o := e.wBringsItBack(t, skipsNow); o.SkipPermissions || o.Permission != "default" || !slices.Equal(o.ExtraFlags, []string{"--chrome"}) {
		t.Errorf("started with skip %v, mode %q, flags %q", o.SkipPermissions, o.Permission, o.ExtraFlags)
	}
	for where, said := range map[string]string{"the notice": e.m.notice, "the log": strings.Join(logLines(t, e.ws, "resumed in"), "\n")} {
		if !strings.Contains(said, "without its --settings, which Arbor can't bring back, so it asks for permissions") {
			t.Errorf("%s: %q", where, said)
		}
	}
}

func TestTheRowNamesAFlagAt80ColumnsWhenTheFirstOneIsTooLong(t *testing.T) {
	e := handStartedAs(t, "--exclude-dynamic-system-prompt-sections=hunter2", "--append-system-prompt", "---\nname: Acme", "--settings", "/home/o/mine.json")
	e.pausedHand(t)
	oneOnAt(e.m, 80, 40)
	e.m.View()
	if _, under := rowOf(screenOf(e.m), "out-agent"); !strings.Contains(under, "--settings") || !strings.Contains(under, "2 more") {
		t.Errorf("under it %q", under)
	}
}

func TestAnAgentWhosePromptFileIsGoneAsksForPermissionsAndTheOwnerIsTold(t *testing.T) {
	eachStartAgain(t, "--chrome", "/nowhere/role.md", func(t *testing.T, e *deskEnv, o tmuxdesk.StartOptions, before string) {
		if o.SkipPermissions || o.Permission != "default" || o.PromptFile != "" && strings.Contains(o.PromptFile, "nowhere") {
			t.Errorf("started with skip %v, mode %q, prompt %q", o.SkipPermissions, o.Permission, o.PromptFile)
		}
		log := strings.Join(logLines(t, e.ws, "bravo", "--append-system-prompt-file"), "\n")
		for where, said := range map[string]string{"before": before, "the notice": e.m.notice, "the log": log} {
			if !strings.Contains(said, "--append-system-prompt-file") && !strings.Contains(said, "without its own prompt file") || !strings.Contains(said, "so it asks for permissions") {
				t.Errorf("%s: %q", where, said)
			}
		}
		if n := conversationNode(onDisk(t, e.ws, e.b), "conv-bravo"); n == nil || n.SkipPermissions {
			t.Errorf("its record: %+v", n)
		}
	})
}

func TestALostPromptTextCountsAsALimit(t *testing.T) {
	e := handStartedAs(t, "--dangerously-skip-permissions", "--append-system-prompt", "never push to main", "--chrome")
	runFlow(e.m, e.stopsIt(t))
	e.isGone(t)
	e.poll(t)
	reopen(t, e)
	if o := e.wBringsItBack(t, skipsNow); o.SkipPermissions || o.Permission != "default" {
		t.Errorf("started with skip %v, mode %q", o.SkipPermissions, o.Permission)
	}
	if !strings.Contains(e.m.notice, "without its --append-system-prompt, which Arbor can't bring back, so it asks for permissions") {
		t.Errorf("notice %q", e.m.notice)
	}
}

func TestAnAgentThatLostALimitInAnotherModeKeepsThatModeAndIsNotSaidToAsk(t *testing.T) {
	e := handStartedAs(t, "--dangerously-skip-permissions", "--settings", "/home/o/mine.json")
	runFlow(e.m, e.stopsIt(t))
	e.isGone(t)
	e.poll(t)
	reopen(t, e)
	if o := e.wBringsItBack(t, strings.ReplaceAll(skipsNow, "bypassPermissions", "plan")); o.SkipPermissions || o.Permission != "plan" {
		t.Errorf("started with skip %v, mode %q", o.SkipPermissions, o.Permission)
	}
	if !strings.Contains(e.m.notice, "without its --settings") || strings.Contains(e.m.notice, "asks for permissions") {
		t.Errorf("notice %q", e.m.notice)
	}
}

func TestAnAgentThatSkipsAgainAfterALossIsToldWhyItAsks(t *testing.T) {
	e, asked := startedAgain(t, "--chrome", "", true)
	for _, n := range e.m.stores[e.b.ID].tree.State().Nodes {
		if n.ResumeID == "conv-bravo" {
			n.LaunchGone = "--tools"
		}
	}
	cursorOnAgent(t, e, "bravo", e.b)
	runFlow(e.m, pressCmd(e.m, "w"))
	if len(*asked) != 1 || (*asked)[0].SkipPermissions || (*asked)[0].Permission != "default" || !strings.Contains(e.m.notice, "asking for permissions since an earlier start left out its --tools") {
		t.Errorf("started %+v, notice %q", *asked, e.m.notice)
	}
}

func TestCloseOfAnAgentWhosePromptFileIsGoneSaysSoAndAsks(t *testing.T) {
	r := newCloseEnv(t)
	n := r.m.tree.Get(r.nodes["solo"])
	n.AgentPromptFile, n.SkipPermissions = "/nowhere/role.md", true
	selectAgent(t, r.m, "solo")
	colon(r.m, "close")
	question := r.m.closePrompt()
	closeStep(r.m, pressCmd(r.m, "y"))
	r.set(t, "solo", "working")
	r.finish(t, "solo")
	if len(r.skips) != 1 || r.skips[0] || n.SkipPermissions || n.AgentPermission != "default" {
		t.Errorf("started with skip %v, its record says skip %v, mode %q", r.skips, n.SkipPermissions, n.AgentPermission)
	}
	for where, said := range map[string]string{"the question": question, "the notice": r.m.notice} {
		if !strings.Contains(said, "without its --append-system-prompt-file, which Arbor can't bring back, so it asks for permissions") {
			t.Errorf("%s: %q", where, said)
		}
	}
}
