package programs

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// Every known row names every action itself: nothing is left to the
// refuse-by-default, so a row is a decision, not an accident. Refusals say
// why; Claude Code's and Codex's answers name today's code.
func TestEveryRowDecidesEveryAction(t *testing.T) {
	for _, k := range All() {
		if len(k.rules) != len(allActions) {
			t.Errorf("%s names %d actions, want %d", k.Name, len(k.rules), len(allActions))
		}
		for _, a := range Actions() {
			r, ok := k.rules[a]
			switch {
			case !ok:
				t.Errorf("%s does not decide action %d", k.Name, a)
			case r.Allowed && r.Reason != "":
				t.Errorf("%s action %d is allowed but has a reason %q", k.Name, a, r.Reason)
			case !r.Allowed && r.Reason == "":
				t.Errorf("%s action %d is refused with no reason", k.Name, a)
			}
			if (k.ID == IDClaudeCode || k.ID == IDCodex) && r.Ref == "" {
				t.Errorf("%s action %d has no code reference", k.Name, a)
			}
		}
	}
}

// source is a file of Arbor's own code, by its path under internal/.
func source(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", filepath.FromSlash(path)))
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}

// funcBody is the declaration of the function (or method) name in src, up to
// the next top-level func; "" when there is none.
func funcBody(src, name string) string {
	loc := regexp.MustCompile(`(?m)^func (\([^)]*\) )?` + regexp.QuoteMeta(name) + `[\[(]`).FindStringIndex(src)
	if loc == nil {
		return ""
	}
	rest := src[loc[0]:]
	if end := strings.Index(rest[1:], "\nfunc "); end >= 0 {
		return rest[:end+1]
	}
	return rest
}

// Every reference in the Claude Code and Codex rows names a real file and,
// in it, a real function: a reference that rots fails here.
func TestReferencesNameRealCode(t *testing.T) {
	for _, k := range []Kind{claudeCode, codex, openCode} {
		for _, a := range Actions() {
			ref := k.Rule(a).Ref
			if ref == "" && k.IsOpenCode() {
				continue
			}
			for _, part := range strings.Split(ref, "; ") {
				path, funcs, ok := strings.Cut(part, " ")
				if !ok || !strings.HasSuffix(path, ".go") {
					t.Errorf("%s action %d: reference %q is not \"dir/file.go Func, Func\"", k.Name, a, part)
					continue
				}
				src := source(t, path)
				for _, fn := range strings.Split(funcs, ", ") {
					if funcBody(src, fn) == "" {
						t.Errorf("%s action %d: %s has no func %s", k.Name, a, path, fn)
					}
				}
			}
		}
	}
}

// The cells this package can check against the code itself, read from the
// source the reference names. (The rest are pinned from the calling packages
// in step 2: see worker-programs-list.md.)
func TestCellsMatchTheCode(t *testing.T) {
	has := func(path, fn, text string) bool {
		t.Helper()
		body := funcBody(source(t, path), fn)
		if body == "" {
			t.Fatalf("%s: no func %s", path, fn)
		}
		return strings.Contains(body, text)
	}
	// The automatic review falls back to a Claude reviewer, run with its
	// tools off.
	if has("outsidecheck/outsidecheck.go", "run", "e.ClaudeRole()") != claudeCode.Allows(AutoReview) {
		t.Error("Claude Code's AutoReview cell disagrees with outsidecheck run")
	}
	// The automatic review (Codex or the Claude fallback) runs only when the
	// auto review is on: claim refuses otherwise, and Codex's note says so.
	if !has("outsidecheck/outsidecheck.go", "claim", "!e.cfg().AutoReview") || !strings.Contains(codex.Rule(AutoReview).Note, "automatic review is on") {
		t.Error("the automatic review's setting is not in Codex's AutoReview condition")
	}
	for _, cond := range []string{"limit <= 0", "c.Available()", "lim.Near(NearLimit)", "TakeOutsideCheck"} {
		if !has("outsidecheck/outsidecheck.go", "Choose", cond) {
			t.Errorf("Choose no longer checks %q; Codex's review conditions need a new look", cond)
		}
	}
	for _, a := range []Action{AutoReview, OutsideCheck} {
		for _, said := range []string{"above 0", "installed", "near its plan limit", "not used up"} {
			if !strings.Contains(codex.Rule(a).Note, said) {
				t.Errorf("Codex action %d does not say %q", a, said)
			}
		}
	}
	if !has("llm/headless/args.go", "buildArgs", `"--tools", ""`) {
		t.Error("Claude Code's headless reviews no longer turn its tools off; AutoReview needs a new decision")
	}
	// arbor check has no Claude fallback: CheckPR picks with Choose, stops
	// unless an outside checker was chosen, runs only that checker, and never
	// reaches the reviewer that falls back to Claude (run, Once).
	check := funcBody(source(t, "outsidecheck/check.go"), "CheckPR")
	noClaude := strings.Contains(check, "e.Choose(ctx)") && strings.Contains(check, "if !choice.Outside() {") &&
		strings.Contains(check, "e.runChecker(ctx, choice,") &&
		!strings.Contains(check, "e.run(") && !strings.Contains(check, "e.Once(") && !strings.Contains(check, "ClaudeRole")
	if noClaude == claudeCode.Allows(OutsideCheck) {
		t.Error("Claude Code's OutsideCheck cell disagrees with outsidecheck CheckPR")
	}
	// :restart (and :close, through RestartRefusal) ask the table: a listed
	// agent of a program that can't be restarted is skipped as "a <Name>
	// agent".
	if !has("agentops/restartall.go", "planRestart", "case !r.NodeRow && !k.Allows(programs.Restart):") || !codex.Allows(Restart) || !claudeCode.Allows(Restart) {
		t.Error("Codex's Restart cell disagrees with planRestart")
	}
	if !has("agentops/refresh_check.go", "RestartRefusal", "planRestart") || !has("app/close.go", "closeCheck", "RestartRefusal") {
		t.Error(":close no longer goes through planRestart; Close needs its own check")
	}
	if !codex.Allows(Close) || !claudeCode.Allows(Close) {
		t.Error("Close must follow Restart for Codex and Claude Code")
	}
	// Bringing back asks the table.
	if !has("agentops/restore.go", "restartCandidate", "Allows(programs.BringBack)") || !codex.Allows(BringBack) {
		t.Error("Codex's BringBack cell disagrees with restartCandidate")
	}
	// The pause asks the table, and a Codex pause has its own rule (a
	// worktree of its own).
	if !has("agentops/ship.go", "planFolder", "Allows(programs.Pause)") || !has("agentops/ship.go", "planFolder", "SharedFolderReason()") ||
		!has("agentops/ship.go", "planOwn", "Allows(programs.Pause)") || codex.Rule(Pause).Note == "" {
		t.Error("Codex's Pause condition disagrees with planFolder")
	}
	// Deleting asks the table; one Arbor has no record of starting is ended
	// through a listing the rule binds by its process, or, for a program
	// followed by its row key, through the process proved in its own pane.
	if !has("agentops/deleteagent.go", "planDelete", "Allows(programs.Delete)") ||
		!has("agentops/deleteagent.go", "planDeleteUnrecorded", "!tracking.ListsByProcess(e.Runtime)") || codex.Tracking == TrackByProcess ||
		!has("agentops/deleteagent.go", "planDeleteFound", "tracking.ListsByProcess(n.AgentRuntime)") ||
		!strings.Contains(codex.Rule(Delete).Note, "no record of starting") {
		t.Error("Codex's Delete condition disagrees with planDeleteUnrecorded")
	}
	// The picker's plain choice names no program for Claude Code. Any other
	// program's word gets in only through startProgram, and only once the
	// table's StartPicker rule allows that program.
	plain := funcBody(source(t, "agentsview/agents_picker.go"), "agentOptions")
	role := strings.Index(plain, "ResolveAgentStart")
	gate := strings.Index(plain, "if c.Kind != choiceRole && c.startProgram != \"\" {")
	asked := strings.Index(plain, "if ok, why := programs.ByProgram(c.startProgram).May(programs.StartPicker); !ok {")
	claude := strings.Index(plain, "if c.Kind != choiceRole {")
	if gate < 0 || asked < gate || claude < asked || role < claude || strings.Contains(plain[:gate], "Program") ||
		strings.Count(plain[gate:claude], "Program:") != 1 || strings.Index(plain, "Program: c.startProgram") < asked || strings.Contains(plain[claude:role], "Program") ||
		!codex.Allows(StartPicker) || !claudeCode.Allows(StartPicker) {
		t.Error("the picker's plain choice no longer starts a program only through its StartPicker gate; StartPicker needs a new decision")
	}
	if openCode.Rule(StartPicker).Ref == "" || !has("agentsview/agents_picker_program.go", "programProblem", "k.May(programs.StartPicker)") ||
		!has("agentsview/agents_picker_program.go", "programProblem", "k.Rule(programs.StartIdentity).Reason") || !openCode.Allows(StartPicker) || !openCode.Allows(StartIdentity) {
		t.Error("OpenCode's StartPicker cell disagrees with the picker's Program line")
	}
}

func TestFacts(t *testing.T) {
	c, x := claudeCode, codex
	if c.Runtime != "claude" || c.Program != "claude" || c.Tracking != TrackByProcess || c.FirstPrompt != PromptFlag || c.State != StateFromSession || !c.AsksByDefault || c.Warning != "" || c.ModelsArgs() != nil {
		t.Errorf("Claude Code's facts: %+v", c)
	}
	if x.Runtime != "codex" || x.Program != "codex" || x.Tracking != TrackByRowKey || x.FirstPrompt != PromptTyped || x.State != StateFromScreen || !x.AsksByDefault || x.Warning != "" || x.ModelsArgs() != nil {
		t.Errorf("Codex's facts: %+v", x)
	}
	for _, a := range []Action{Pause, Delete, AutoReview, OutsideCheck} {
		if x.Rule(a).Note == "" {
			t.Errorf("Codex action %d lost its condition", a)
		}
	}
	for _, a := range []Action{Delete, AutoReview} {
		if c.Rule(a).Note == "" {
			t.Errorf("Claude Code action %d lost its condition", a)
		}
	}
	if !strings.Contains(c.Rule(AutoReview).Note, "tools off") {
		t.Error("Claude Code's automatic review must say its tools are off")
	}
}

// OpenCode: a person may start one with the picker, with the warning, plain
// or from an identity; every other action is refused, each with its own
// plain reason.
func TestOpenCodeRefusals(t *testing.T) {
	k := ByID(IDOpenCode)
	if !k.Known() || k.Runtime != "opencode" || k.Program != "opencode" || ByRuntime("opencode").ID != IDOpenCode {
		t.Fatalf("OpenCode row: %+v", k)
	}
	if ok, why := k.May(StartPicker); !ok || why != "" || k.Rule(StartPicker).Note == "" {
		t.Errorf("the picker start: %v %q", ok, why)
	}
	want := map[Action]string{
		AutoReview:   "never posts a review with nobody watching",
		OutsideCheck: "never posts a review with nobody watching",
	}
	for _, a := range Actions() {
		if a == StartPicker || a == Notify || a == Delete || a == Reply || a == Usage {
			continue
		}
		if a == StartIdentity || a == Pause || a == Branch || a == Close || a == Restart || a == BringBack || a == Fold || a == ReviewManual || a == Headless || a == Drive || a == Lead {
			if ok, why := k.May(a); !ok || why != "" || k.Rule(a).Note == "" {
				t.Errorf("action %d: allowed %v, reason %q", a, ok, why)
			}
			continue
		}
		ok, why := k.May(a)
		if ok || want[a] == "" || !strings.Contains(why, want[a]) {
			t.Errorf("action %d: allowed %v, reason %q, want refused with %q", a, ok, why, want[a])
		}
	}
	if k.AsksByDefault || !strings.Contains(k.Warning, "does not ask") {
		t.Errorf("OpenCode must carry its no-ask warning: %v %q", k.AsksByDefault, k.Warning)
	}
	if !k.Allows(Notify) {
		t.Errorf("OpenCode must count in needs you: %q", k.Rule(Notify).Reason)
	}
	if k.Tracking != TrackByRowKey || k.State != StateFromScreen || k.FirstPrompt != PromptConfig {
		t.Errorf("OpenCode facts: %+v", k)
	}
	if !slices.Equal(k.ModelsArgs(), []string{"models", "--standalone"}) {
		t.Errorf("OpenCode must list models with --standalone: %v", k.ModelsArgs())
	}
}

// Anything that is not exactly a known word is the unknown row, which
// refuses everything and is never available.
func TestUnknownRefusesEverything(t *testing.T) {
	check := func(how, word string, k Kind) {
		t.Helper()
		if k.Known() {
			t.Errorf("%s(%q) is %q, want unknown", how, word, k.ID)
		}
		for _, a := range append(Actions(), Action(0), Action(999)) {
			if ok, why := k.May(a); ok || !strings.Contains(why, "doesn't know this program") {
				t.Errorf("unknown %q action %d: %v %q", word, a, ok, why)
			}
		}
		if k.OnPath(func(string) (string, error) { return "/bin/x", nil }) {
			t.Errorf("unknown %q is available", word)
		}
		if k.CheckModel("opencode/big-pickle") == "" {
			t.Errorf("unknown %q took a model", word)
		}
		if names, _ := k.ParseModels("opencode/big-pickle\n"); names != nil {
			t.Errorf("unknown %q listed models", word)
		}
		if k.Tracking != TrackNone || k.FirstPrompt != PromptNone || k.State != StateNone || k.AsksByDefault || k.ModelsArgs() != nil {
			t.Errorf("unknown %q has facts: %+v", word, k)
		}
	}
	for _, id := range []string{"", "claude", "Claude", "CLAUDECODE", "claudecode ", " codex", "Codex", "OpenCode", "opencode\n", "gemini", "ollama", "custom", "off", "command"} {
		check("ByID", id, ByID(id))
	}
	for _, rt := range []string{"claudecode", "Claude", " claude", "ollama", "gemini"} {
		check("ByRuntime", rt, ByRuntime(rt))
	}
	check("zero", "", Kind{})
	check("a lone ID", "x", Kind{ID: "x", Program: "sh"})
}

// The saved-agent word: exact, except that "" is Claude Code (agents saved
// before the word existed, and Arbor's own in-memory starts). The role and
// settings word keeps "" unknown.
func TestRuntimeWords(t *testing.T) {
	for rt, id := range map[string]string{"": IDClaudeCode, "claude": IDClaudeCode, "codex": IDCodex, "opencode": IDOpenCode} {
		if got := ByRuntime(rt).ID; got != id {
			t.Errorf("ByRuntime(%q) = %q, want %q", rt, got, id)
		}
	}
	if ByID("").Known() {
		t.Error("ByID of the empty word must stay unknown")
	}
}

// What a caller is handed is its own: changing it changes nothing for the
// next caller.
func TestCallersCanNotChangeTheRows(t *testing.T) {
	k := ByID(IDOpenCode)
	args := k.ModelsArgs()
	args[0] = "rm"
	k.ID, k.Program, k.Name, k.Warning = "x", "sh", "X", ""
	all := All()
	all[0].Program = "sh"
	all[1] = Kind{}
	acts := Actions()
	acts[0] = Action(999)
	again := ByID(IDOpenCode)
	if !slices.Equal(again.ModelsArgs(), []string{"models", "--standalone"}) || again.Program != "opencode" || again.Warning == "" {
		t.Errorf("a caller changed the OpenCode row: %+v %v", again, again.ModelsArgs())
	}
	if All()[0].Program != "claude" || All()[1].ID != IDCodex || ByRuntime("").Program != "claude" {
		t.Error("a caller changed the list")
	}
	if Actions()[0] != StartPicker {
		t.Error("a caller changed the actions")
	}
}

// A row that forgets an action refuses it, and a refusal with no reason of
// its own still gets one.
func TestForgottenActionRefuses(t *testing.T) {
	k := Kind{ID: "x", Name: "X", rules: map[Action]Rule{Reply: {Allowed: true}, Close: {}}}
	if !k.Allows(Reply) {
		t.Error("the named action was refused")
	}
	if ok, why := k.May(Restart); ok || !strings.Contains(why, "X agents yet") {
		t.Errorf("forgotten action: %v %q", ok, why)
	}
	if ok, why := k.May(Close); ok || why == "" {
		t.Errorf("refusal with no reason: %v %q", ok, why)
	}
}

func TestOnPath(t *testing.T) {
	var asked []string
	look := func(name string) (string, error) {
		asked = append(asked, name)
		if name == "opencode" {
			return "/usr/local/bin/opencode", nil
		}
		return "", errors.New("not found")
	}
	if !openCode.OnPath(look) || codex.OnPath(look) {
		t.Error("OnPath disagrees with the lookup")
	}
	if !slices.Equal(asked, []string{"opencode", "codex"}) {
		t.Errorf("looked for %v", asked)
	}
}

func TestOpenCodeModelRule(t *testing.T) {
	good := []string{
		"opencode/big-pickle", "opencode/deepseek-v4.1-flash-free", "openrouter/qwen/qwen3-coder",
		"ollama/gpt-oss:20b", "ollama/gemma3:4b", "opencode/hy4-flash-free#high", "google/gemini-3-pro",
		"x/y", "A1/B_2.c@d+e", "openrouter/openaicompat-model", "my-anthropics/model",
		"opencode/" + strings.Repeat("m", MaxModelName-len("opencode/")),
	}
	for _, name := range good {
		if why := openCode.CheckModel(name); why != "" {
			t.Errorf("%q refused: %s", name, why)
		}
	}
	makers := []string{
		"anthropic/claude-sonnet-4", "ANTHROPIC/claude", "Anthropic/x", "openai/gpt-5", "OpenAI/gpt-4o",
		"openrouter/anthropic/claude-3.5", "openrouter/OPENAI/gpt-5", "amazon-bedrock/anthropic.claude-sonnet",
		"google-vertex-anthropic/claude-x", "azure-openai/gpt-5", "x/y#openai", "x/anthropic:latest", "x/y@anthropic",
	}
	for _, name := range makers {
		if why := openCode.CheckModel(name); why != RefusedMakerReason {
			t.Errorf("%q: %q, want the makers' refusal", name, why)
		}
	}
	if !strings.Contains(RefusedMakerReason, "Claude Code and Codex") || !strings.Contains(RefusedMakerReason, "starts those directly") {
		t.Errorf("the makers' refusal must say why: %q", RefusedMakerReason)
	}
	bad := []string{
		"", "big-pickle", "-m/x", "--model", "x/-y", "/x", "x/", "x//y", "x/y#", "x/y#-high", "x/y#a#b",
		"x /y", "x/y z", " x/y", "x/y\n", "x/y\x1b[0m", "x/y;rm", "x/\"y\"", "x/y$(z)", "x/y`z`",
		"x/y'z", "x/y\\z", "x/модель", "x/y\x00", "x/y,z", "#high", "x#y/z",
		"opencode/" + strings.Repeat("m", MaxModelName),
	}
	for _, name := range bad {
		if why := openCode.CheckModel(name); why == "" || why == RefusedMakerReason {
			t.Errorf("%q was not refused as a bad name (%q)", name, why)
		}
	}
	for _, k := range []Kind{claudeCode, codex, unknown} {
		if k.CheckModel("sonnet") == "" {
			t.Errorf("%s has no model rule here, yet took a name", k.Name)
		}
	}
}

// realModels is what "opencode models --standalone" printed in the tester's
// look at OpenCode v2.4.6 (opencode-look-report.md, part 2).
var realModels = []string{
	"opencode/big-pickle", "opencode/deepseek-v4.1-flash-free", "opencode/flint-40b-free",
	"opencode/hy4-flash-free", "opencode/iceman-free", "opencode/mimo-v2.6-flash-free",
	"opencode/muse-ember-1.1-free", "opencode/nemotron-3.5-lightning-free",
	"opencode/nemotron-3.5-super-vl-free", "opencode/seaglass-alpha-free",
	"opencode/subq-savant-1.4-free", "opencode/tidepool-alpha-free", "opencode/tinsel-alpha-free",
}

func TestParseModels(t *testing.T) {
	names, refused := openCode.ParseModels(strings.Join(realModels, "\n") + "\n")
	if !slices.Equal(names, realModels) || refused != 0 {
		t.Errorf("real list: %v (refused %d)", names, refused)
	}
	out := "\x1b[0m\n" +
		"  opencode/big-pickle  \r\n" +
		"\x1b[32mollama/gpt-oss:20b\x1b[0m\n" +
		"opencode/big-pickle\n" + // twice
		"anthropic/claude-sonnet-4\n" +
		"openrouter/openai/gpt-5\n" +
		"anthropic/claude-sonnet-4\n" + // a refused name twice counts once
		"op\x1b[0men\x1b[1mai/gpt-5\n" + // colour codes can't hide a maker
		"Error: something went wrong\n" +
		"--help\n" +
		"\x1b]0;title\x07openrouter/qwen/qwen3-coder\n" +
		"x/y; rm -rf ~\n" +
		"\n"
	names, refused = openCode.ParseModels(out)
	want := []string{"opencode/big-pickle", "ollama/gpt-oss:20b", "openrouter/qwen/qwen3-coder"}
	if !slices.Equal(names, want) || refused != 3 {
		t.Errorf("got %v refused %d, want %v refused 3", names, refused, want)
	}
	if names, refused := openCode.ParseModels(""); names != nil || refused != 0 {
		t.Errorf("empty output: %v %d", names, refused)
	}
	for _, k := range []Kind{claudeCode, codex} {
		if names, _ := k.ParseModels("sonnet\nopus\n"); names != nil {
			t.Errorf("%s listed models: %v", k.Name, names)
		}
	}
}

// A title code with no end swallows only its own line.
func TestParseModelsUnfinishedTitle(t *testing.T) {
	names, _ := openCode.ParseModels("\x1b]0;a title that never ends\nopencode/big-pickle\nopencode/iceman-free\n")
	if !slices.Equal(names, []string{"opencode/big-pickle", "opencode/iceman-free"}) {
		t.Errorf("got %v", names)
	}
}

func TestParseModelsCaps(t *testing.T) {
	// The name cap: the first MaxModels, in order.
	var many strings.Builder
	for i := range MaxModels + 50 {
		fmt.Fprintf(&many, "p/m%d\n", i)
	}
	if names, _ := openCode.ParseModels(many.String()); len(names) != MaxModels || names[0] != "p/m0" || names[MaxModels-1] != fmt.Sprintf("p/m%d", MaxModels-1) {
		t.Errorf("kept %d names, want the first %d", len(names), MaxModels)
	}
	// The line cap: a name after maxModelLines different junk lines is not read.
	var junk strings.Builder
	junk.WriteString("p/first\n")
	for i := range maxModelLines {
		fmt.Fprintf(&junk, "junk %d\n", i)
	}
	junk.WriteString("p/after\n")
	if names, _ := openCode.ParseModels(junk.String()); !slices.Equal(names, []string{"p/first"}) {
		t.Errorf("past the line cap: %v", names)
	}
	// The size cap: nothing past MaxModelsOutput bytes is read, and the line
	// cut there is dropped, so a cut name never comes back shortened.
	body := "p/first\n"
	for len(body)+901 < MaxModelsOutput-100 {
		body += strings.Repeat("y", 900) + "\n"
	}
	cut := body + strings.Repeat("z", MaxModelsOutput-len(body)-3) + "\np/cut-name\np/after\n"
	if len(body) > MaxModelsOutput || len(cut) <= MaxModelsOutput || strings.Index(cut, "p/cut-name") > MaxModelsOutput {
		t.Fatalf("the test input is wrong: %d %d", len(body), len(cut))
	}
	if names, _ := openCode.ParseModels(cut); !slices.Equal(names, []string{"p/first"}) {
		t.Errorf("past the size cap: %v", names)
	}
	// A name that straddles the cap is dropped, not shortened.
	straddle := strings.Repeat("\n", MaxModelsOutput-4) + "p/abcdef\n"
	if names, _ := openCode.ParseModels(straddle); names != nil {
		t.Errorf("a name cut at the cap came back: %v", names)
	}
	// One huge line with no newline inside the cap gives nothing.
	if names, _ := openCode.ParseModels(strings.Repeat("a", MaxModelsOutput+10) + "\np/x\n"); names != nil {
		t.Errorf("one huge line: %v", names)
	}
	// A long line inside the cap is skipped, the names around it are kept.
	if names, _ := openCode.ParseModels("p/a\n" + strings.Repeat("q", maxModelLine+1) + "\np/b\n"); !slices.Equal(names, []string{"p/a", "p/b"}) {
		t.Errorf("long line: %v", names)
	}
}

// The IDs are the words roles and settings.json already use, and the
// runtimes the words saved agents already carry: changing one would orphan
// saved files.
func TestWordsMatchSavedFiles(t *testing.T) {
	if claudeCode.ID != "claudecode" || codex.ID != "codex" || openCode.ID != "opencode" {
		t.Error("an ID changed")
	}
	seen := map[string]bool{}
	for _, k := range All() {
		for _, w := range []string{"id:" + k.ID, "rt:" + k.Runtime, "prog:" + k.Program} {
			if seen[w] {
				t.Errorf("%s used twice", w)
			}
			seen[w] = true
		}
	}
}

func TestOnlyClaudeCodeCodexAndOpenCodeAreDriven(t *testing.T) {
	for _, k := range append(All(), ByID(""), ByRuntime("zzz")) {
		if ok, why := k.May(Drive); ok != (k.IsClaudeCode() || k.IsCodex() || k.IsOpenCode()) || ok == (why != "") {
			t.Errorf("%s: drive %v %q", k.Name, ok, why)
		}
	}
	if !ByRuntime("").Allows(Drive) || !ByRuntime("codex").Allows(Drive) || !ByRuntime("opencode").Allows(Drive) || ByRuntime("grok").Allows(Drive) || ByRuntime("zzz").Allows(Drive) {
		t.Error("drive by saved word")
	}
}

func TestByProgramIsExact(t *testing.T) {
	for program, id := range map[string]string{"claude": IDClaudeCode, "codex": IDCodex, "opencode": IDOpenCode, "": "", "Claude": "", " claude": "", "zzz": ""} {
		if k := ByProgram(program); k.ID != id || k.Known() != (id != "") {
			t.Errorf("ByProgram(%q) = %q, want %q", program, k.ID, id)
		}
	}
}
