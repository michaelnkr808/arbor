package agentsview

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/modellist"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func TestAPickOnTheOpenCodeScreenIsGivenToTheRecordUntilAMessageGoesOut(t *testing.T) {
	s, _, _, _ := newState(t)
	k := programs.ByID(programs.IDOpenCode)
	key := k.RowKey("lit")
	for i, c := range []struct{ conversation, screen, want string }{
		{"opencode/big-pickle", "Big Pickle OpenCode", ""},
		{"opencode/big-pickle", "Small Onion OpenCode", "Small Onion OpenCode"},
		{"opencode/big-pickle", "", "Small Onion OpenCode"},
		{"opencode/small-onion", "", ""},
		{"opencode/small-onion", "Small Onion Mini OpenCode", "Small Onion Mini OpenCode"},
	} {
		s.agents.Models = map[string]string{key: c.conversation}
		s.agents.OpenCodePanes = []CodexPane{{Name: "lit", PaneID: "%7", Runtime: k.Runtime, proc: 70, Model: c.screen}}
		s.followScreenModels(time.Now())
		if name, pid, reads := s.pickedOnScreen(key); name != c.want || pid != 70 || !reads {
			t.Errorf("step %d: %q of process %d, want %q", i, name, pid, c.want)
		}
	}
	res := modellist.Result{Names: []string{"opencode/big-pickle", "opencode/small-onion-4.5", "other/small-onion-4.5", "opencode/small-onion-4.5-mini"}}
	if got := listedAs(k, res, "Small Onion 4.5 OpenCode"); got != "opencode/small-onion-4.5" {
		t.Errorf("listed as %q", got)
	}
	if got := listedAs(k, res, "Small Onion 9 OpenCode"); got != "" {
		t.Errorf("a name the list lacks is %q", got)
	}
	res = modellist.Result{Names: []string{"opencode/glm-5", "opencode-go/glm-5", "opencode-go/other"}}
	for shown, want := range map[string]string{"GLM-5 OpenCode Go": "opencode-go/glm-5", "GLM-5 OpenCode Zen": "opencode/glm-5", "GLM-5 OpenCode": "opencode/glm-5", "GLM-5": ""} {
		if got := listedAs(k, res, shown); got != want {
			t.Errorf("%q is listed as %q, want %q", shown, got, want)
		}
	}
}

func TestAnOpenCodePickOfTheSameModelFromAnotherProviderIsAPick(t *testing.T) {
	s, _, _, _ := newState(t)
	k := programs.ByID(programs.IDOpenCode)
	key := k.RowKey("lit")
	for _, c := range []struct{ conversation, screen, want string }{
		{"opencode/glm-5", "GLM-5 OpenCode Zen", ""},
		{"opencode/glm-5", "GLM-5 OpenCode Go", "GLM-5 OpenCode Go"},
		{"opencode-go/glm-5", "GLM-5 OpenCode Go", ""},
		{"opencode-go/glm-5", "GLM-5 OpenCode Zen", "GLM-5 OpenCode Zen"},
	} {
		s.agents.Models = map[string]string{key: c.conversation}
		s.agents.OpenCodePanes = []CodexPane{{Name: "lit", PaneID: "%7", Runtime: k.Runtime, proc: 70, Model: c.screen}}
		s.followScreenModels(time.Now())
		if name, _, _ := s.pickedOnScreen(key); name != c.want {
			t.Errorf("%s with %q on the screen: picked %q, want %q", c.conversation, c.screen, name, c.want)
		}
	}
}

func TestOnlyWhatIsSentCountsAsAsked(t *testing.T) {
	at := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	for content, asks := range map[string]bool{
		"go on": true,
		"<command-message>tidy</command-message>\\n<command-name>/tidy</command-name>":                                                           true,
		"<command-name>/model</command-name>\\n            <command-message>model</command-message>\\n            <command-args></command-args>": false,
		"<local-command-caveat>Caveat: a command</local-command-caveat>":                                                                         false,
		"<local-command-stdout>Set model to Opus 5.6</local-command-stdout>":                                                                     false,
		"<local-command-stderr>no</local-command-stderr>":                                                                                        false,
	} {
		got := askedAt([]byte(`{"type":"user","timestamp":"2026-12-20T10:00:00.000Z","message":{"role":"user","content":"` + content + `"}}`))
		if got.Equal(at) != asks || got.IsZero() == asks {
			t.Errorf("%s: asked at %v, want asked %v", content, got, asks)
		}
	}
}

func TestOnlyTheProgramsOwnModelLineIsRead(t *testing.T) {
	for screen, want := range map[string]string{
		codexFooter: "gpt-6-luna",
		"  gpt-6-luna low · ~/work\n\n› Ask Codex to do anything\n\n  ? for shortcuts\n": "",
		"› gpt-6-luna low · ~/work\n\n  ? for shortcuts\n":                               "",
		"the gpt-6-luna low · ~/work\n":                                                  "",
	} {
		if got := codexScreenModel(screen); got != want {
			t.Errorf("Codex %q: %q, want %q", screen, got, want)
		}
	}
	rule := "  ╹" + strings.Repeat("▀", 30) + "\n  /work  ctrl+p commands\n"
	for screen, want := range map[string]string{
		"  ┃  Build · Big Pickle OpenCode\n" + rule:             "Big Pickle OpenCode",
		"  ┃  Build · Big Pickle OpenCode\n  ┃  typed\n" + rule: "",
		"  ┃  Build · Big      Select model\n" + rule:           "",
		"  Build · Big Pickle · 3.3s\n":                         "",
	} {
		if got := openCodeScreenModel(screen); got != want {
			t.Errorf("OpenCode %q: %q, want %q", screen, got, want)
		}
	}
}

func TestTheSetModelLineIsReadInEveryFormClaudeCodeWrites(t *testing.T) {
	user := func(text string) string {
		return `{"type":"user","timestamp":"2026-12-20T10:00:00.000Z","message":{"role":"user","content":"` + text + `"}}`
	}
	const out = "<local-command-stdout>"
	const end = "</local-command-stdout>"
	const ticked = out + "Set model to `Opus 5.6`" + end
	esc := "\\" + "u001b"
	for line, want := range map[string]string{
		user(out + "Set model to `Opus 5.6` and saved as your default for new sessions" + end):                                             "Opus 5.6",
		user(out + "Set model to Sonnet 4.5" + end):                                                                                        "Sonnet 4.5",
		user(out + "Set model to Sonnet 4.5 and saved as your default for new sessions" + end):                                             "Sonnet 4.5",
		user(out + "Set model to " + esc + "[1mFable 5.2" + esc + "[22m" + end):                                                            "Fable 5.2",
		user(out + "Set model to sonnet (claude-sonnet-4-5)" + end):                                                                        "claude-sonnet-4-5",
		user(out + "Set model to Default (recommended)" + end):                                                                             "Default (recommended)",
		user(out + "Kept model as `Opus 5.6`" + end):                                                                                       "",
		user("I read Set model to `Opus 5.6` somewhere"):                                                                                   "",
		`{"type":"system","subtype":"local_command","timestamp":"2026-12-20T10:00:00.000Z","content":"` + ticked + `"}`:                    "Opus 5.6",
		`{"type":"assistant","timestamp":"2026-12-20T10:00:00.000Z","message":{"content":"` + ticked + `"}}`:                               "",
		`{"type":"user","isSidechain":true,"timestamp":"2026-12-20T10:00:00.000Z","message":{"content":"` + ticked + `"}}`:                 "",
		`{"type":"user","timestamp":"2026-12-20T10:00:00.000Z","message":{"content":[{"type":"tool_result","content":"` + ticked + `"}]}}`: "",
	} {
		path := filepath.Join(t.TempDir(), "c.jsonl")
		writeModelLines(t, path, line)
		if got := transcriptSetModel(path).name; got != want {
			t.Errorf("%s: %q, want %q", line, got, want)
		}
	}
}

func TestTheNewestWordOnAClaudeModelWins(t *testing.T) {
	at := func(sec int) time.Time { return time.Date(2026, 12, 20, 10, 0, sec, 0, time.UTC) }
	fable, opus, sonnet := "claude-fable-5-2", "claude-opus-5-6", "claude-sonnet-5-6"
	for name, c := range map[string]struct {
		answer     modelAnswer
		set, told  setModel
		want, said string
		wantAt     time.Time
	}{
		"no switch":                         {modelAnswer{fable, at(10), at(5)}, setModel{}, setModel{fable, at(1)}, fable, "", at(10)},
		"a switch, no status line":          {modelAnswer{fable, at(10), at(5)}, setModel{"Opus 5.6", at(20)}, setModel{}, fable, "Opus 5.6", at(5)},
		"a switch, status line not yet run": {modelAnswer{fable, at(10), at(5)}, setModel{"Opus 5.6", at(20)}, setModel{fable, at(1)}, fable, "Opus 5.6", at(5)},
		"a switch, status line run":         {modelAnswer{fable, at(10), at(5)}, setModel{"Opus 5.6", at(20)}, setModel{opus, at(21)}, opus, "", at(21)},
		"the old request answers late":      {modelAnswer{fable, at(25), at(5)}, setModel{"Opus 5.6", at(20)}, setModel{opus, at(21)}, opus, "", at(21)},
		"late, no status line":              {modelAnswer{fable, at(25), at(5)}, setModel{"Opus 5.6", at(20)}, setModel{}, fable, "Opus 5.6", at(5)},
		"the program went on by itself":     {modelAnswer{sonnet, at(35), at(30)}, setModel{"Opus 5.6", at(20)}, setModel{opus, at(21)}, sonnet, "", at(35)},
		"the same model again":              {modelAnswer{opus, at(10), at(5)}, setModel{"Opus 5.6", at(20)}, setModel{opus, at(1)}, opus, "", at(10)},
		"another version":                   {modelAnswer{"claude-opus-5-5", at(10), at(5)}, setModel{"Opus 5.6", at(20)}, setModel{}, "claude-opus-5-5", "Opus 5.6", at(5)},
		"a new conversation":                {modelAnswer{}, setModel{}, setModel{opus, at(21)}, opus, "", at(21)},
		"back to the default":               {modelAnswer{fable, at(10), at(5)}, setModel{"Default (recommended)", at(20)}, setModel{}, fable, "Default (recommended)", at(5)},
	} {
		got, when, said := modelNowOf(c.answer, c.set, c.told)
		if got != c.want || said != c.said || !when.Equal(c.wantAt) {
			t.Errorf("%s: %q at %v, said %q", name, got, when, said)
		}
	}
}

func TestAnUnsentOpenCodePickIsWhatItStartsAgainOn(t *testing.T) {
	s, _, _, _ := newState(t)
	k := programs.ByID(programs.IDOpenCode)
	t.Cleanup(SetListModels(func(context.Context, programs.Kind) (modellist.Result, error) {
		return modellist.Result{Names: []string{"opencode/big-pickle", "opencode/small-onion"}}, nil
	}))
	for shown, want := range map[string]string{"": "opencode/big-pickle", "Small Onion OpenCode": "opencode/small-onion", "Own Name OpenCode": "opencode/big-pickle"} {
		opts := tmuxdesk.StartOptions{Program: k.Program, Model: "opencode/big-pickle"}
		ctx := s.modelNow(context.Background(), &opts, "", tree.ModelPicked, shownModel{now: shown})
		was, _ := ctx.Value(wasOnKey{}).(string)
		if opts.Model != want || (was != "") != (shown == "Own Name OpenCode") {
			t.Errorf("shown %q: starts on %q, says %q", shown, opts.Model, was)
		}
	}
}
