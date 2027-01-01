package app

import (
	"github.com/michaelnkr808/arbor/internal/agentops"
	"github.com/michaelnkr808/arbor/internal/agentsview"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/llm"
	"github.com/michaelnkr808/arbor/internal/settingsview"
	"github.com/michaelnkr808/arbor/internal/testkit"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// These tests cover roles driving Codex agents, and the desk treating Codex
// agents like Claude ones. tmux, claude, codex and every model are fakes.

// updateNotice is a screen Codex shows before its input line: its menu also
// marks the choice with "›".
const updateNotice = "✨ Update available! 0.166 -> 0.170\n\n› 1. Update now\n  2. Skip\n\nPress enter to continue\n"

// ---- resolving Codex roles ----

// codexRoleEnv is a desk environment with a codex program and the built-in roles.
func codexRoleEnv(t *testing.T) *deskEnv {
	t.Helper()
	e, _ := roleEnv(t)
	e.desk.CodexBin = e.bin // any executable will do; tmux is a fake too
	e.desk.SettleDelay, e.desk.PollEvery, e.desk.EnterDelay = 0, 5*time.Millisecond, 0
	// The fake pane identifies as codex in session cx-one (checkTarget asks).
	t.Setenv("FAKE_TMUX_PANEINFO", "cx-one\tcodex\t100\tcodex")
	return e
}

func TestCodexRoleResolvesToCodexOptions(t *testing.T) {
	e := codexRoleEnv(t)
	e.writeRole(t, "cx.md", "---\nname: Cx\nkind: agent\nbackend: codex\nmodel: gpt-6-luna\neffort: low\n---\nYou are Cx.\n")
	got, problem := e.m.resolveAgentStart("Cx")
	if problem != "" {
		t.Fatal(problem)
	}
	promptCopy := e.ws.RolePath(".prompts/cx.md")
	want := tmuxdesk.StartOptions{
		Program: tmuxdesk.ProgramCodex, Model: "gpt-6-luna", Effort: "low",
		Sandbox: "workspace-write", PromptFile: promptCopy,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("\n got %+v\nwant %+v", got, want)
	}
}

func TestCodexRoleWithSkipUsesTheBypassFlagAndNoSandbox(t *testing.T) {
	e := codexRoleEnv(t)
	e.writeRole(t, "cx.md", "---\nname: Cx\nkind: agent\nbackend: codex\nskip_permissions: true\n---\n")
	got, problem := e.m.resolveAgentStart("Cx")
	if problem != "" || !got.SkipPermissions || got.Sandbox != "" {
		t.Errorf("problem %q, options %+v", problem, got)
	}
	// Without the skip line the sandbox comes back.
	e.writeRole(t, "cx.md", "---\nname: Cx\nkind: agent\nbackend: codex\nskip_permissions: false\n---\n")
	got, problem = e.m.resolveAgentStart("Cx")
	if problem != "" || got.SkipPermissions || got.Sandbox != "workspace-write" {
		t.Errorf("problem %q, options %+v", problem, got)
	}
}

func TestCodexRolePermissionIsRefusedNotIgnored(t *testing.T) {
	e := codexRoleEnv(t)
	e.writeRole(t, "cx.md", "---\nname: Cx\nkind: agent\nbackend: codex\npermission: plan\n---\n")
	_, problem := e.m.resolveAgentStart("Cx")
	if !strings.Contains(problem, "permission is a Claude Code setting") {
		t.Errorf("role permission: problem = %q", problem)
	}
}

func TestClaudeRolesAreUnchangedByTheCodexBranch(t *testing.T) {
	e := codexRoleEnv(t)
	got, problem := e.m.resolveAgentStart("Lead")
	if problem != "" || got.Program != "" || got.Sandbox != "" || got.Effort != "" {
		t.Errorf("problem %q, options %+v", problem, got)
	}
}

// ---- starting a Codex role from the picker ----

// startCodexRole picks "Start <label>" in the picker, names the session and
// runs the start. It returns the start's message.
func startCodexRole(t *testing.T, e *deskEnv, label, session string) agentsview.AgentStartedMsg {
	t.Helper()
	pickAgent(t, e.m, label)
	started := only[agentsview.AgentStartedMsg](t, nameAndStart(t, e.m, session))
	if started.Err != nil {
		t.Fatal(started.Err)
	}
	return started
}

func TestPickerStartsACodexRoleWithItsFlagsAndTypesThePromptAfterStart(t *testing.T) {
	e := codexRoleEnv(t)
	e.writeRole(t, "cx.md", "---\nname: Cx\nkind: agent\nbackend: codex\nmodel: gpt-6-luna\neffort: low\n---\nYou are Cx.\nBe brief.\n")
	e.setSessions("cx-one")
	e.setPanes(codexPaneLine("cx-one", e.a.Path))
	setCapture(t, idleScreen)
	t.Setenv("FAKE_TMUX_SHOWS_PASTE", "1")

	started := startCodexRole(t, e, "Start Cx", "cx-one")
	if started.FirstMessage != "You are Cx. Be brief." {
		t.Fatalf("first message = %q", started.FirstMessage)
	}
	news := e.tmuxCallsNamed(t, "new-session")
	if len(news) != 1 {
		t.Fatalf("new-session calls = %v", news)
	}
	args := strings.Join(news[0], " ")
	for _, want := range []string{"-m gpt-6-luna", "-c model_reasoning_effort=low", "--sandbox workspace-write"} {
		if !strings.Contains(args, want) {
			t.Errorf("tmux args lack %q:\n%s", want, args)
		}
	}
	for _, bad := range []string{"append-system-prompt", "dangerously", "--permission-mode", "ARBOR_LEAD_PROMPT"} {
		if strings.Contains(args, bad) {
			t.Errorf("tmux args hold %q:\n%s", bad, args)
		}
	}
	if len(e.tmuxCallsNamed(t, "send-keys")) != 0 {
		t.Fatal("the prompt was typed before the start was taken in")
	}

	// The model takes the start in; the batch it returns types the prompt.
	_, next := e.m.Update(started)
	done := only[agentsview.PromptSentMsg](t, next)
	if done.Err != nil {
		t.Fatalf("prompt message = %+v", done)
	}
	pasted, sent := e.tmuxCallsNamed(t, "set-buffer"), e.tmuxCallsNamed(t, "send-keys")
	if len(pasted) != 1 || len(sent) != 1 {
		t.Fatalf("set-buffer calls = %v, send-keys calls = %v", pasted, sent)
	}
	if want := []string{"set-buffer", "-b", pasted[0][2], "--", "You are Cx. Be brief.", ";", "if-shell"}; !reflect.DeepEqual(pasted[0][:7], want) || !strings.Contains(strings.Join(pasted[0], " "), "paste-buffer -p -d -b "+pasted[0][2]+" -t %1") {
		t.Errorf("typed call = %q, want %q and a paste into %%1", pasted[0], want)
	}
	if want := []string{"send-keys", "-t", "%1", "Enter"}; !reflect.DeepEqual(sent[0], want) {
		t.Errorf("enter call = %q, want %q", sent[0], want)
	}
	e.m.agents.HandlePromptSent(done)
	if !strings.Contains(e.m.notice, "Sent the identity prompt to cx-one") {
		t.Errorf("notice = %q", e.m.notice)
	}
}

func TestThePromptIsNotTypedOverAnotherScreen(t *testing.T) {
	old := agentsview.CodexComposerWait
	agentsview.CodexComposerWait = 80 * time.Millisecond
	t.Cleanup(func() { agentsview.CodexComposerWait = old })

	e := codexRoleEnv(t)
	e.writeRole(t, "cx.md", "---\nname: Cx\nkind: agent\nbackend: codex\n---\nYou are Cx.\n")
	e.setSessions("cx-one")
	e.setPanes(codexPaneLine("cx-one", e.a.Path))
	setCapture(t, updateNotice)

	started := startCodexRole(t, e, "Start Cx", "cx-one")
	_, next := e.m.Update(started)
	done := only[agentsview.PromptSentMsg](t, next)
	if done.Err == nil {
		t.Fatalf("prompt message = %+v, want an error", done)
	}
	if n := len(e.tmuxCallsNamed(t, "send-keys")); n != 0 {
		t.Errorf("typed %d times into a screen that was not the input line", n)
	}
	e.m.agents.HandlePromptSent(done)
	if want := "Codex is showing a prompt; show it with Enter to answer it, then paste the identity prompt yourself"; e.m.notice != want {
		t.Errorf("notice = %q, want %q", e.m.notice, want)
	}
}

func TestACodexRoleWithNoPromptTypesNothing(t *testing.T) {
	e := codexRoleEnv(t)
	e.writeRole(t, "cx.md", "---\nname: Cx\nkind: agent\nbackend: codex\n---\n")
	e.setSessions("cx-one")
	e.setPanes(codexPaneLine("cx-one", e.a.Path))
	setCapture(t, idleScreen)
	started := startCodexRole(t, e, "Start Cx", "cx-one")
	if started.FirstMessage != "" {
		t.Errorf("first message = %q", started.FirstMessage)
	}
	e.m.Update(started)
	if n := len(e.tmuxCallsNamed(t, "send-keys")); n != 0 {
		t.Errorf("typed %d times with no prompt", n)
	}
}

func TestACodexSkipRoleStartsWithTheBypassFlagAndTheRedTag(t *testing.T) {
	e := codexRoleEnv(t)
	e.writeRole(t, "cx.md", "---\nname: Cx\nkind: agent\nbackend: codex\nskip_permissions: true\n---\n")
	e.setSessions("cx-one")
	e.setPanes(codexPaneLine("cx-one", e.a.Path))
	setCapture(t, idleScreen)

	pressC(e.m)
	for _, c := range e.m.agents.PickerView().Choices {
		if c.Name == "Start Cx" && !c.Skip {
			t.Error("the picker line has no skip tag")
		}
	}
	e.m.agents.Inner().Picker = nil
	started := startCodexRole(t, e, "Start Cx", "cx-one")
	args := strings.Join(e.tmuxCallsNamed(t, "new-session")[0], " ")
	if !strings.Contains(args, "--dangerously-bypass-approvals-and-sandbox") || strings.Contains(args, "--sandbox") {
		t.Errorf("tmux args:\n%s", args)
	}
	_, next := e.m.Update(started)
	for _, msg := range messages(next) { // the poll and the prompt typing
		e.m.Update(msg)
	}
	if row := codexRowNamed(t, e.m, "cx-one"); row.Tag != "skip" {
		t.Errorf("row tag = %q, want skip", row.Tag)
	}
}

func TestACodexRoleChecksForCodexNotClaude(t *testing.T) {
	e := codexRoleEnv(t)
	e.writeRole(t, "cx.md", "---\nname: Cx\nkind: agent\nbackend: codex\n---\n")
	refusal := func() string {
		opts, problem := e.m.checkAgentStart("Cx")
		if problem != "" {
			return problem
		}
		return e.m.tmuxRefusalFor(opts.Program)
	}
	e.desk.ClaudeBin = "/no/such/claude" // only claude is missing
	if reason := refusal(); reason != "" {
		t.Errorf("a Codex role was refused for a missing claude: %q", reason)
	}
	e.desk.CodexBin = "/no/such/codex"
	if reason := refusal(); !strings.Contains(reason, "Codex wasn't found") {
		t.Errorf("reason = %q", reason)
	}
}

// ---- the desk: notifications for Codex agents ----

// codexDesk is a notify desk with one Codex pane called "cx-one".
func codexNotifyDesk(t *testing.T) *notifyDesk {
	t.Helper()
	d := newNotifyDesk(t)
	d.setSessions("cx-one")
	d.setPanes(codexPaneLine("cx-one", d.a.Path))
	d.listing()
	return d
}

func TestCodexNeedsYouNotifiesOnceAndNamesOnly(t *testing.T) {
	d := codexNotifyDesk(t)
	setCapture(t, workingScreen)
	d.pollAndSend(t) // the first poll: nothing to compare with
	if len(d.alerts(t)) != 0 {
		t.Fatalf("the first poll made noise: %v", d.alerts(t))
	}
	setCapture(t, approvalScreen)
	d.pollAndSend(t)
	if got := d.alerts(t); !reflect.DeepEqual(got, []string{script("cx-one needs you")}) {
		t.Fatalf("notifications = %v", got)
	}
	if strings.Contains(strings.Join(d.alerts(t), " "), "curl") {
		t.Error("screen text reached a notification")
	}
	d.pollAndSend(t) // still asking: no repeat
	if len(d.alerts(t)) != 1 || strings.Count(d.bell.String(), "\a") != 1 {
		t.Errorf("repeated: %v", d.alerts(t))
	}
}

func TestCodexFinishedWhenItGoesFromWorkingToIdle(t *testing.T) {
	d := codexNotifyDesk(t)
	setCapture(t, workingScreen)
	d.pollAndSend(t)
	setCapture(t, finishedScreen)
	d.pollAndSend(t)
	if got := d.alerts(t); !reflect.DeepEqual(got, []string{script("cx-one finished")}) {
		t.Fatalf("notifications = %v", got)
	}
	d.pollAndSend(t) // idle stays idle
	if len(d.alerts(t)) != 1 {
		t.Errorf("repeated: %v", d.alerts(t))
	}
}

func TestCodexIdleToWorkingAndStartingIdleAreQuiet(t *testing.T) {
	d := codexNotifyDesk(t)
	setCapture(t, idleScreen)
	d.pollAndSend(t)
	setCapture(t, workingScreen)
	d.pollAndSend(t)
	if len(d.alerts(t)) != 0 {
		t.Errorf("notifications = %v", d.alerts(t))
	}
}

func TestACodexSessionThatEndsNotifiesFinished(t *testing.T) {
	d := codexNotifyDesk(t)
	setCapture(t, workingScreen)
	d.pollAndSend(t)
	d.setPanes() // the session is gone
	d.pollAndSend(t)
	if got := d.alerts(t); !reflect.DeepEqual(got, []string{script("cx-one finished")}) {
		t.Fatalf("notifications = %v", got)
	}
}

func TestCodexNotificationsHonourMutesAndTheOwnSession(t *testing.T) {
	d := codexNotifyDesk(t)
	setCapture(t, workingScreen)
	d.pollAndSend(t)
	if _, err := d.ws.SetMuted("cx-one", true); err != nil {
		t.Fatal(err)
	}
	setCapture(t, approvalScreen)
	d.pollAndSend(t)
	if len(d.alerts(t)) != 0 {
		t.Fatalf("a muted Codex agent notified: %v", d.alerts(t))
	}
	// Arbor running inside the agent's own tmux session hears nothing either.
	if _, err := d.ws.SetMuted("cx-one", false); err != nil {
		t.Fatal(err)
	}
	d.m.agents.Inner().OwnSession = "cx-one"
	setCapture(t, finishedScreen)
	d.pollAndSend(t)
	setCapture(t, workingScreen)
	d.pollAndSend(t)
	setCapture(t, approvalScreen)
	d.pollAndSend(t)
	if len(d.alerts(t)) != 0 {
		t.Errorf("notified about the session Arbor is in: %v", d.alerts(t))
	}
}

func TestMKeyMutesACodexRow(t *testing.T) {
	d := codexNotifyDesk(t)
	setCapture(t, idleScreen)
	d.pollAndSend(t)
	selectAgent(t, d.m, "cx-one")
	command(d.m, "mute")
	if !strings.Contains(d.m.notice, "Muted cx-one") {
		t.Errorf("notice = %q", d.m.notice)
	}
	if cfg, _ := d.ws.LoadNotify(); !cfg.IsMuted("cx-one") {
		t.Error("the mute was not saved")
	}
}

func TestDiffAgentsCodexCases(t *testing.T) {
	snap := func(state agentsview.CodexState) common.AgentSet {
		return common.AgentSet{"codex:a": {Name: "a", Tmux: "a", State: agentsview.CodexAsState(state), Codex: true}}
	}
	cases := []struct {
		name       string
		prev, next common.AgentSet
		want       []string
	}{
		{"working to needs you", snap("working"), snap("needs you"), []string{"a needs you"}},
		{"idle to needs you", snap("idle"), snap("needs you"), []string{"a needs you"}},
		{"working to idle", snap("working"), snap("idle"), []string{"a finished"}},
		{"needs you to idle is not a finish", snap("needs you"), snap("idle"), nil},
		{"idle to working", snap("idle"), snap("working"), nil},
		{"gone", snap("working"), common.AgentSet{}, []string{"a finished"}},
		{"new", common.AgentSet{}, snap("needs you"), nil},
	}
	for _, c := range cases {
		var got []string
		for _, ev := range agentsview.DiffAgents(c.prev, c.next) {
			got = append(got, ev.Text)
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

// ---- Home and the count ----

// wireEnv is a notify desk with the settings, for tests that need both.
type wireEnv struct {
	*notifyDesk
	settingsPath string
	built        []string // "id|model|effort" of every provider built
}

func newWireEnv(t *testing.T) *wireEnv {
	t.Helper()
	setClaudeAvailable(t, true)
	setCodexStatus(t, "")
	e := &wireEnv{notifyDesk: newNotifyDesk(t)}
	e.setSessions("cx-one")
	e.setPanes(codexPaneLine("cx-one", e.a.Path))
	e.listing()
	e.settingsPath = filepath.Join(t.TempDir(), "settings.json")
	e.m.openSettings(keys.DefaultSettings(), e.settingsPath)
	e.m.keys.Settings.Provider = keys.ClaudeCode
	e.m.tv.Factory = func(id, model, effort string) (llm.Provider, error) {
		e.built = append(e.built, id+"|"+model+"|"+effort)
		return &testkit.FakeProvider{Chunks: []string{"ok"}}, nil
	}
	return e
}

// codexReady pretends the Codex login check answered "logged in".
func (e *wireEnv) codexReady(why string) {
	e.m.keys.HandleCodexStatus(settingsview.CodexStatusMsg{Why: why})
}

// ---- the s cycle ----

// ---- the Fold role ----

func TestProviderForRoleBuildsFromTheRolesBackendModelAndEffort(t *testing.T) {
	e := newWireEnv(t)
	e.codexReady("")
	e.writeRole(t, "fold.md", "---\nname: Fold\nkind: headless\nbackend: codex\nmodel: gpt-6-luna\neffort: low\n---\n")
	if _, err := e.m.tv.ProviderForRole("fold"); err != nil { // the name is matched ignoring case
		t.Fatal(err)
	}
	if want := []string{"codex|gpt-6-luna|low"}; !reflect.DeepEqual(e.built, want) {
		t.Errorf("built = %v, want %v", e.built, want)
	}
	// A role that leaves model and effort out gets the provider's own.
	e.built = nil
	e.writeRole(t, "fold.md", "---\nname: Fold\nkind: headless\nbackend: claudecode\n---\n")
	e.m.keys.Settings.Efforts[keys.ClaudeCode] = "high"
	if _, err := e.m.tv.ProviderForRole("Fold"); err != nil {
		t.Fatal(err)
	}
	if want := []string{"claudecode|sonnet|high"}; !reflect.DeepEqual(e.built, want) {
		t.Errorf("built = %v, want %v", e.built, want)
	}
}

func TestProviderForRoleRefusals(t *testing.T) {
	e := newWireEnv(t)
	cases := []struct {
		name, file, text, want string
		errNo                  bool
	}{
		{"no such role", "", "", "", true},
		{"codex not logged in", "a.md", "---\nname: A\nkind: headless\nbackend: codex\n---\n", "isn't ready (not logged in)", false},
		{"an agent role", "b.md", "---\nname: B\nkind: agent\nbackend: claudecode\n---\n", "not a headless one", false},
	}
	e.codexReady("not logged in")
	for _, c := range cases {
		name := "Nobody"
		if c.file != "" {
			e.writeRole(t, c.file, c.text)
			name = strings.TrimSuffix(strings.ToUpper(c.file), ".MD")
		}
		_, err := e.m.tv.ProviderForRole(name)
		switch {
		case err == nil:
			t.Errorf("%s: no error", c.name)
		case c.errNo && err != agentops.ErrNoRole:
			t.Errorf("%s: err = %v, want errNoRole", c.name, err)
		case !c.errNo && !strings.Contains(err.Error(), c.want):
			t.Errorf("%s: err = %q, want it to contain %q", c.name, err, c.want)
		}
	}
	if len(e.built) != 0 {
		t.Errorf("a provider was built for an unusable role: %v", e.built)
	}
}

// ---- the Backends tab ----

func TestBackendsTabShowsTheSharedCodexLoginStatus(t *testing.T) {
	e := newWireEnv(t)
	e.codexReady("")
	if short, _ := e.m.keys.BackendStatus(workspace.BackendCodex); short != "logged in" {
		t.Errorf("codex short status = %q", short)
	}
	e.codexReady("not logged in")
	if short, long := e.m.keys.BackendStatus(workspace.BackendCodex); short != "not logged in" || !strings.Contains(long, "not logged in") {
		t.Errorf("codex status = %q / %q", short, long)
	}
	// A backend Arbor does not have has no row, and asking for one says it is not there.
	for _, id := range []string{"anthropic", "gemini"} {
		if short, _ := e.m.keys.BackendStatus(id); short != "not available" {
			t.Errorf("%s status = %q", id, short)
		}
	}
}

// ---- the prompt file ----

func TestReadPromptTextReportsACutAndErrors(t *testing.T) {
	dir := t.TempDir()
	small := filepath.Join(dir, "small.md")
	if err := os.WriteFile(small, []byte("Be brief.\nBe kind.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	text, cut, err := agentsview.ReadPromptText(small)
	if err != nil || cut || text != "Be brief. Be kind." {
		t.Errorf("small: %q cut %v err %v", text, cut, err)
	}

	big := filepath.Join(dir, "big.md")
	if err := os.WriteFile(big, []byte(strings.Repeat("word ", 5000)), 0o644); err != nil {
		t.Fatal(err)
	}
	text, cut, err = agentsview.ReadPromptText(big)
	if err != nil || !cut || len(text) > tmuxdesk.MaxSendBytes {
		t.Errorf("big: %d bytes cut %v err %v", len(text), cut, err)
	}

	huge := filepath.Join(dir, "huge.md")
	if err := os.WriteFile(huge, []byte(strings.Repeat("x", agentsview.MaxPromptFile+10)), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, cut, err = agentsview.ReadPromptText(huge); err != nil || !cut {
		t.Errorf("a file over the read limit: cut %v err %v", cut, err)
	}

	empty := filepath.Join(dir, "empty.md")
	if err := os.WriteFile(empty, []byte("\n\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err = agentsview.ReadPromptText(empty); err == nil {
		t.Error("an empty file should be an error")
	}
	// A directory opens but cannot be read: that is an error, not an empty prompt.
	if _, _, err = agentsview.ReadPromptText(dir); err == nil {
		t.Error("a read error was swallowed")
	}
}

func TestACutPromptIsSaidInTheNotice(t *testing.T) {
	e := codexRoleEnv(t)
	e.m.agents.HandlePromptSent(agentsview.PromptSentMsg{Name: "cx-one", Cut: true})
	if !strings.Contains(e.m.notice, "cut at 8000 characters") {
		t.Errorf("notice = %q", e.m.notice)
	}
}

// ---- no false "finished" on a fresh start ----

func TestCodexStartingScreensNeverMakeAFinish(t *testing.T) {
	for name, screen := range map[string]string{
		"blank":       "\n\n",
		"update menu": "Update available\n› 1. Update now\n  2. Skip\nenter continue · esc skip\n",
	} {
		d := codexNotifyDesk(t)
		setCapture(t, screen)
		d.pollAndSend(t)
		setCapture(t, idleScreen)
		d.pollAndSend(t)
		if len(d.alerts(t)) != 0 {
			t.Errorf("%s then idle notified: %v", name, d.alerts(t))
		}
		if row := codexRowNamed(t, d.m, "cx-one"); row.State != "idle" {
			t.Errorf("%s: row state %q", name, row.State)
		}
	}
	d := codexNotifyDesk(t)
	setCapture(t, "\n\n")
	d.pollAndSend(t)
	if row := codexRowNamed(t, d.m, "cx-one"); row.State != "working" {
		t.Errorf("a screen with no evidence is shown as %q, want working", row.State)
	}
}
