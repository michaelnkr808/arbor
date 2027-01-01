// Package programs is the list of agent programs Arbor knows (Claude Code,
// Codex, OpenCode, Grok Build) and, for each one, what Arbor may do with it.
//
// The idea in plain words: every agent is its own program in a tmux pane, and
// Arbor's keys and commands work above it. Each program is a different animal:
// Arbor can stop and bring back a Claude agent, only pause a Codex agent in a
// worktree of its own, and do almost nothing to an OpenCode agent yet. This
// file is the one place that says so, action by action. A program that is not
// on the list (a typo, a saved word from a newer Arbor, a program Arbor has no
// row for yet such as Antigravity or Ollama) gets the unknown row, which
// refuses everything. Nothing here is read from a file: the list is built into
// Arbor, because any file in Arbor's home is something an agent could edit.
//
// This package imports nothing else in Arbor, so every part of Arbor can read
// it. Each answer in the Claude Code and Codex rows names the code that does
// (or refuses) that action today ("dir/file.go Func, Func; dir/file.go Func",
// from internal/); those rows describe today's behaviour and must not change
// it. The rows can't be changed from outside: every lookup hands out a copy,
// and the parts a copy would share are unexported.
package programs

import (
	"os/exec"
	"regexp"
	"slices"
	"strings"
)

// Action is one thing Arbor might do with an agent of some program.
type Action int

// The actions. A row that does not name an action refuses it.
const (
	// StartPicker is a person starting one with the c picker's plain choice
	// (no identity): the program its Program line names.
	StartPicker Action = iota + 1
	// StartIdentity is any start from an identity (a role file): an identity
	// picked in the c picker counts here, not as StartPicker, and so do a
	// lead's request for a new specialist and a lead's own start. A program
	// a person may start but an identity may not can therefore never come in
	// through an identity picked in the picker.
	StartIdentity
	// Reply is typing into the agent: r, held messages, numbered answers.
	Reply
	// Notify is counting it in "needs you", notifications and the inbox.
	Notify
	// Usage is the context figure on its row.
	Usage
	// Pause is w: stop it and bring the same conversation back later.
	Pause
	// Branch is b: starting a new agent from its conversation in a worktree
	// of its own (a fork).
	Branch
	// Fold is u: folding its branch back into its parent and cleaning up its
	// worktree (agentops/agentfold.go foldKindRefusal).
	Fold
	// Close is :close: /close, then a fresh conversation under the same name.
	Close
	// Restart is :restart: stop it and start it again where it was.
	Restart
	// BringBack is offering it back after a reboot or a lost session (R).
	BringBack
	// Delete is d: end its process and forget it.
	Delete
	// ReviewManual is a review a person asks for (a review role, :review).
	ReviewManual
	// AutoReview is the automatic review of a pull request the autopilot
	// opened, posted with nobody watching. A program whose tools can change
	// files never gets it (the owner's rule): Claude Code's review runs with
	// its tools off (--tools ""), Codex's in a read-only sandbox.
	AutoReview
	// OutsideCheck is "arbor check N": the outside review a lead asks for,
	// posted with nobody watching. The same rule holds.
	OutsideCheck
	// Headless is Arbor's own small jobs (summaries, the usage refresh) and
	// headless roles: the Settings provider.
	Headless
	Drive
	Lead
)

// allActions is every action, in a fixed order.
var allActions = []Action{StartPicker, StartIdentity, Reply, Notify, Usage, Pause, Branch, Fold, Close, Restart, BringBack, Delete, ReviewManual, AutoReview, OutsideCheck, Headless, Drive, Lead}

// Actions is every action, in a fixed order (a new slice each call).
func Actions() []Action { return slices.Clone(allActions) }

// Rule is a row's answer for one action.
type Rule struct {
	// Allowed is true when Arbor may do it.
	Allowed bool
	// Reason is a plain sentence for a person when it is refused, "" when
	// allowed.
	Reason string
	// Note is a condition on an allowed action, in plain words ("only in a
	// worktree of its own"); the code named in Ref enforces it.
	Note string
	// Ref names the code that does or refuses this today (Claude Code and
	// Codex rows only), as "dir/file.go Func, Func; dir/file.go Func".
	Ref string
}

// Tracking says how Arbor follows an agent of this program between polls.
type Tracking int

const (
	// TrackNone: Arbor does not follow it (the unknown row).
	TrackNone Tracking = iota
	// TrackByProcess: the node is bound to the agent's process (Claude).
	TrackByProcess
	// TrackByRowKey: the node follows its row key, the tmux name; no process
	// is ever bound to it.
	TrackByRowKey
)

// FirstPrompt says how an identity's prompt reaches a new agent.
type FirstPrompt int

const (
	// PromptNone: Arbor gives it no prompt.
	PromptNone FirstPrompt = iota
	// PromptFlag: a command-line flag names the prompt file.
	PromptFlag
	// PromptTyped: Arbor types it as the first message once the program's
	// input line shows.
	PromptTyped
	PromptArg
	PromptConfig
)

// StateFrom says where Arbor reads whether the agent is working, idle or
// needs you.
type StateFrom int

const (
	// StateNone: Arbor can't tell; the row says "running".
	StateNone StateFrom = iota
	// StateFromSession: the program's own session files.
	StateFromSession
	// StateFromScreen: the bottom lines of its pane.
	StateFromScreen
)

// Conversation is one way Arbor learns which conversation of its program an
// agent is, so that a later start (w, :restart, R) continues that one. A row
// lists its ways; the code that needs the id asks the record, and the record
// is written by whichever way the row names.
type Conversation int

const (
	// ConversationListed: the program's own list of its sessions names the
	// conversation and the folder it runs in (Claude Code), wherever the
	// agent works.
	ConversationListed Conversation = iota + 1
	// ConversationOwnFolder: the program's own session files of the agent's
	// folder, read only when that folder is a worktree of the agent's own
	// and exactly one conversation of the program ran there (Codex). In a
	// folder other agents may share, it tells nothing.
	ConversationOwnFolder
	// ConversationReported: the agent's own process tells Arbor, after each
	// turn, which conversation it is in (Codex, through Launch.ReportFlag and
	// ReportKey), wherever it works. Only an agent Arbor started with that
	// report has it; the latest one its process sent is its conversation.
	ConversationReported
	ConversationNamed
	ConversationHeld
	ConversationInTitle
	ConversationInOpenList
	ConversationInOpenFile
)

type ScreenModel int

const (
	ScreenModelNone ScreenModel = iota
	ScreenModelAlways
	ScreenModelBeforeFile
	ScreenModelUntilSent
)

type UnusedFrom int

const (
	UnusedUnknown UnusedFrom = iota
	UnusedWithoutTranscript
	UnusedInDatabase
)

type Quit struct {
	ID             string
	Typed          string
	Shows          string
	Picked         string
	PickedByColour bool
	NotYet         string
	OnlyIdle       bool
}

func (q Quit) Set() bool {
	return q.Typed != "" && q.Shows != "" && (q.Picked != "" || q.PickedByColour) && q.NotYet == ""
}

type Support int

const (
	SupportFull Support = iota
	SupportBasic
	SupportScreen
)

// Kind is one program Arbor knows. A Kind is a copy: changing its fields
// changes nothing for the next caller.
type Kind struct {
	// ID is the word roles and settings.json use ("claudecode", "codex",
	// "opencode"); "" for the unknown row.
	ID string
	// Runtime is the word a saved agent carries (tree.Node.AgentRuntime).
	Runtime string
	// Program is the program's file name, looked for on the PATH.
	Program string
	// Name is what a person sees.
	Name string
	// AsksByDefault is true when the program has permission prompts of its own
	// that the person can choose to skip; OwnMode says what it really asks.
	AsksByDefault bool
	OwnMode       string
	OwnModeMore   string
	DefaultMayRun bool
	OwnModeExcept string
	// Warning is the line a start must show, "" when none.
	Warning string
	// Tracking, FirstPrompt and State: see their types.
	Tracking     Tracking
	FirstPrompt  FirstPrompt
	State        StateFrom
	ScreenModel  ScreenModel
	ScreenSize   bool
	Unused       UnusedFrom
	Support      Support
	StartNote    string
	Mark, Letter string
	BriefTool    string

	modelsArgs    []string
	catalog       *ModelCatalog
	noModelList   string
	conversations []Conversation
	shows         bool
	background    bool
	cardOnly      bool
	recordStarts  bool
	skipFlag      string
	promptFlag    string
	process       string
	invocation    invocation
	rules         map[Action]Rule
	features      map[Feature]Rule
	modelCheck    func(name string) string
	launch        Launch
	quit          Quit

	settingsFolder string
	settingsAsSet  bool
	settingsPlain  bool
	settingsFiles  SettingsFiles
	helperDefaults HelperDefaults
	copyWorktree   CopyWorktree
}

type HelperDefaults struct {
	Prompt, Model, Effort, Since string
	RunsModel, RunsEffort        string
	Beyond                       string
}

func (h HelperDefaults) Set() bool { return h.Prompt != "" }

func (h HelperDefaults) Keys() []string { return []string{h.Prompt, h.Model, h.Effort} }

func (h HelperDefaults) Plain(keys []string) (words []string) {
	for _, key := range keys {
		switch key {
		case "":
		case h.Prompt:
			words = append(words, "prompt")
		case h.Model:
			words = append(words, "model")
		case h.Effort:
			words = append(words, "effort")
		}
	}
	return words
}

func (k Kind) HelperDefaults() HelperDefaults { return k.helperDefaults }

// Known reports whether k is a program Arbor has a row for.
func (k Kind) Known() bool { return k.ID != "" && k.rules != nil }

func (k Kind) Basic() bool { return k.Known() && k.Support == SupportBasic }

func (k Kind) Limited() bool { return k.Known() && k.Support != SupportFull }

func (k Kind) AnswersCardOnly() bool { return k.Known() && k.cardOnly }

func (k Kind) ShowsBeside() bool { return k.Known() && k.shows }

func (k Kind) MovesToBackground() bool { return k.Known() && k.background }

func (k Kind) RecordShowsStart() bool { return k.Known() && k.recordStarts }

func (k Kind) SkipFlag() string { return k.skipFlag }

func (k Kind) Quit() Quit {
	if !k.Known() || k.quit.Typed == "" {
		return Quit{}
	}
	q := k.quit
	q.ID = k.ID
	return q
}

func (k Kind) PromptFlag() string { return k.promptFlag }

func (k Kind) FirstPromptIsTurn() bool {
	return k.FirstPrompt == PromptTyped || k.FirstPrompt == PromptArg && k.launch.PromptFlag == ""
}

func (k Kind) Article() string {
	if k.Name != "" && strings.ContainsRune("AEIOU", rune(k.Name[0])) {
		return "An"
	}
	return "A"
}

func (k Kind) Process() string {
	if k.process != "" {
		return k.process
	}
	return k.Program
}

func (k Kind) SupportNote() string {
	switch {
	case k.Basic():
		return "Arbor has basic support for " + k.Name + ": it starts it and lists it, but can't tell whether it is working or needs you"
	case k.Limited() && k.Allows(Notify):
		return "Arbor has partial support for " + k.Name + ": it starts it, lists it and reads working, idle or needs you from its screen; " + k.worksToo() + k.answered()
	case k.Limited():
		return "Arbor has partial support for " + k.Name + ": it starts it, lists it and reads working or idle from its screen, but can't tell whether it needs you"
	}
	return ""
}

func (k Kind) answered() string {
	if k.AnswersCardOnly() {
		return "you answer its approval card with A and a number, and its other questions in its pane"
	}
	return "you answer its questions in its pane"
}

func (k Kind) worksToo() string {
	var words []string
	for _, w := range []struct {
		does Action
		word string
	}{{Reply, "reply"}, {Pause, "pause"}, {Restart, "restart"}, {Close, "close"}} {
		if k.Allows(w.does) {
			words = append(words, w.word)
		}
	}
	if len(words) == 0 {
		return ""
	}
	return JoinNames(words, "and") + " work on it, and "
}

// Learns reports whether Arbor learns an agent's conversation the way c says.
func (k Kind) Learns(c Conversation) bool { return k.Known() && slices.Contains(k.conversations, c) }

// SharedFolderReason is why Arbor can't continue the conversation of an agent
// of k that works in a folder other agents may share (the project folder,
// not a worktree of its own), "" when one of its row's ways of learning the
// conversation works there.
func (k Kind) SharedFolderReason() string {
	if k.Learns(ConversationListed) || k.Learns(ConversationNamed) || k.Learns(ConversationHeld) {
		return ""
	}
	if !k.Learns(ConversationOwnFolder) {
		return k.refusal()
	}
	return "Arbor can't yet tell which " + k.Name + " conversation is this agent's when the folder is shared"
}

// OwnReportReason is why Arbor can't continue the conversation of an agent of
// k in a folder other agents may share when it was started without Arbor's
// report (ConversationReported) because Arbor could not be certain which
// setting under the row's ReportKey the program would use: one of the
// person's own that Arbor can't pass on exactly as the program would run
// it, which Arbor then leaves as it is.
func (k Kind) OwnReportReason() string {
	return "Arbor can't tell which " + k.Name + " conversation is this agent's when the folder is shared: Arbor added no " + k.launch.ReportKey + " of its own to this start because it could not be certain which " + k.Name + " " + k.launch.ReportKey + " setting of yours " + k.Name + " would use (one in a profile, in a managed, system or project config file, a value Arbor can't pass on exactly, or the Computer Use line with a " + k.Name + " version Arbor can't tell), so yours runs as it is"
}

// ModelsArgs are the words after Program that print the models the person's
// own login offers, one per line (see ParseModels); nil when Arbor does not
// ask the program. A new slice each call.
func (k Kind) ModelsArgs() []string { return slices.Clone(k.modelsArgs) }

// Rule is k's answer for an action. An action the row does not name is
// refused, so a forgotten line can only ever refuse.
func (k Kind) Rule(a Action) Rule {
	if r, ok := k.rules[a]; ok {
		if !r.Allowed && r.Reason == "" {
			r.Reason = k.Name + ": Arbor can't do that"
		}
		return r
	}
	return Rule{Reason: k.refusal()}
}

// May reports whether Arbor may do a with an agent of k, and why not.
func (k Kind) May(a Action) (bool, string) {
	r := k.Rule(a)
	if r.Allowed {
		return true, ""
	}
	return false, r.Reason
}

// Allows is May without the reason.
func (k Kind) Allows(a Action) bool { ok, _ := k.May(a); return ok }

func (k Kind) refusal() string {
	if !k.Known() {
		return "Arbor doesn't know this program, so it does nothing with it"
	}
	return "Arbor can't do that with " + k.Name + " agents yet"
}

// OnPath reports whether k's program is on the PATH, using lookPath
// (exec.LookPath when nil). The unknown row is never available. A start
// should run the full path the lookup found, not the bare name: the pane's
// shell may have another PATH.
func (k Kind) OnPath(lookPath func(string) (string, error)) bool {
	if !k.Known() || k.Program == "" {
		return false
	}
	if lookPath == nil {
		lookPath = exec.LookPath
	}
	_, err := lookPath(k.Program)
	return err == nil
}

// The program IDs.
const (
	IDClaudeCode  = "claudecode"
	IDCodex       = "codex"
	IDOpenCode    = "opencode"
	IDGrok        = "grok"
	IDAntigravity = "antigravity"
	IDMuse        = "muse"
)

func yes(ref string) Rule         { return Rule{Allowed: true, Ref: ref} }
func yesIf(note, ref string) Rule { return Rule{Allowed: true, Note: note, Ref: ref} }
func no(reason, ref string) Rule  { return Rule{Reason: reason, Ref: ref} }
func notYet(name, what string) Rule {
	return Rule{Reason: "Arbor can't " + what + " " + name + " agents yet"}
}

const leadNote = "the stale-brief nudge is typed only into one Arbor started, whose record knows the process in its pane, through the reply check, and only while it is idle at an empty input box"

// claudeCode is Claude Code. Its row is what Arbor does today.
var claudeCode = Kind{
	ID: IDClaudeCode, Runtime: "claude", Program: "claude", Name: "Claude Code",
	Mark: "✻", Letter: "C", shows: true, background: true,
	OwnMode:       AsksFirst,
	AsksByDefault: true,           // tmuxdesk/start.go claudeFlags: --dangerously-skip-permissions only when chosen
	Tracking:      TrackByProcess, // tracking/kinds.go BindsByProcess: the rule binds Claude records by process
	FirstPrompt:   PromptFlag,     // tmuxdesk/start.go claudeFlags: --append-system-prompt-file
	State:         StateFromSession,
	Unused:        UnusedWithoutTranscript,
	conversations: []Conversation{ConversationListed},
	features:      claudeCodeFeatures,
	rules: map[Action]Rule{
		StartPicker:   yes("agentsview/agents_picker.go agentOptions"),
		StartIdentity: yes("app/agentstart.go applyRole; agentsview/agents_specialists.go StartSpecialist"),
		Reply:         yes("agentsview/answer.go answerTargetOf; agentsview/held.go sendHeld"),
		Notify:        yes("agentsview/notify.go DiffAgents"),
		Usage:         yes("agentsview/agents_tokens.go tokenTargets"),
		Pause:         yes("agentops/ship.go planFolder, startPause"),
		Branch:        yes("agentsview/agents_branch.go BranchSource"),
		Fold:          yes("agentops/agentfold.go foldKindRefusal, startFoldSummary"),
		Close:         yes("app/close.go closeCheck; agentops/refresh_check.go RestartRefusal"),
		Restart:       yes("agentops/restartall.go planRestart"),
		BringBack:     yes("agentops/restore.go restartCandidate; agentsview/agents_repair.go staleNodes"),
		Delete: yesIf("one Arbor started only in the pane it recorded; one started outside Arbor only through its recorded Claude process, never its pane; a paused or restart-stopped one is only forgotten",
			"agentops/deleteagent.go planDelete, planDeleteStarted, planDeleteOutside, planDeleteUnrecorded"),
		ReviewManual: yes("review/review.go Refusal"),
		AutoReview: yesIf("only as the fallback when Codex or your own checker can't be used or fails; it runs with its tools off",
			"outsidecheck/outsidecheck.go run, Review; llm/headless/args.go buildArgs"),
		OutsideCheck: no("arbor check never uses Claude Code: its point is a second opinion that is not Claude", "outsidecheck/check.go CheckPR"),
		Headless:     yes("keys/providers.go Providers; agentops/roleprovider.go ProviderForRole"),
		Drive:        yes("app/autopilot.go autopilotUsable, autopilotAgents, autopilotTarget; app/close.go closeCheck, closeAfterPollOne"),
		Lead:         yes("agentsview/agents_lead.go SetProjectLead; app/leadkeep.go leadRows, leadUsable; app/autopilot.go Send"),
	},
	launch: Launch{
		Order: []Part{PartSkip, PartPermission, PartModel, PartPromptFile},
		Helpers: HelperGive{Way: HelpersPlugin, Flag: "--plugin-dir", Prefix: "arbor:",
			Native: []string{"general-purpose"}, NativeFlag: "--agents",
			Advice: "Set on Arbor's Identities page.",
			Copies: "a fork stays a full copy of the agent that starts it",
			Own: OwnHelpers{Folders: []string{"agents"}, Projects: []string{".claude/agents"}, Above: AboveToRepo, Checkout: true, Managed: ".claude/agents", DirFlag: "--add-dir",
				DirFiles: []string{".claude/settings.local.json"}, DirKeys: []string{"permissions", "additionalDirectories"}}},
		SkipFlag:        "--dangerously-skip-permissions",
		PermissionFlag:  "--permission-mode",
		Permissions:     []string{"default", "manual", "acceptEdits", "auto", "dontAsk", "plan"},
		ModelFlag:       "--model",
		EffortFlag:      "--effort",
		Efforts:         []string{"low", "medium", "high", "xhigh", "max"},
		PromptFlag:      "--append-system-prompt-file",
		ExtraFlags:      true,
		OwnEnv:          true,
		ConfigDirEnv:    "CLAUDE_CONFIG_DIR",
		PassConfigDir:   true,
		StripOnlyShared: true,
		Models:          Models{Fixed: []string{"sonnet", "opus", "fable", "haiku"}, Default: "sonnet", Family: []string{"claude-"}},
	},
	settingsFolder: ".claude",
}

// codex is the Codex CLI. Its row is what Arbor does today.
var codex = Kind{
	ID: IDCodex, Runtime: "codex", Program: "codex", Name: "Codex",
	Mark: "⬡", Letter: "X", shows: true,
	catalog:       &codexCatalog,
	OwnMode:       "asks outside its sandbox",
	AsksByDefault: true,            // tmuxdesk/start.go launchFlags: the bypass flag only when chosen
	Tracking:      TrackByRowKey,   // tracking/kinds.go ListsByProcess: a Codex row is matched by its key
	FirstPrompt:   PromptTyped,     // tmuxdesk/start.go checkCodexFields; agentsview/agents_codex.go takeCodexPrompt
	State:         StateFromScreen, // agentsview/agents_codex.go
	ScreenModel:   ScreenModelBeforeFile,
	conversations: []Conversation{ConversationReported, ConversationOwnFolder},
	invocation:    codexInvocation,
	features:      codexFeatures,
	rules: map[Action]Rule{
		StartPicker:   yes("agentsview/agents_picker.go agentOptions; agentsview/agents_picker_program.go programProblem, cycleProgram"),
		StartIdentity: yes("app/agentstart.go applyRole; agentsview/agents_specialists.go StartSpecialist"),
		Reply:         yes("agentsview/answer.go answerTargetOf; agentsview/held.go sendHeld"),
		Notify:        yes("agentsview/notify.go codexSeen, diffCodex"),
		Usage:         yes("agentsview/agents_tokens.go tokenTargets"),
		Pause:         yesIf("in the conversation the agent reported to Arbor; an agent started without that report (by an older Arbor, or while Arbor could not be certain which of your Codex notify settings Codex would use) only in a worktree of its own, in the conversation its record learned there. After /new or /resume inside it, the conversation is the one its own process has open (Codex's lock files); while Codex has both open, about a minute, and in a new one with no message yet it is left running with the reason", "agentops/ship.go planFolder, startPause; agentops/conversation.go conversationOf, reportedConversation; agentops/shown_session.go codexOnScreen; codexcli/writerlocks.go OpenThreads, OnScreen; agentsview/agents_resume.go resumeConversation"),
		Branch:        yes("agentsview/agents_branch.go BranchSource, programOf"),
		Fold:          yes("agentops/agentfold.go foldKindRefusal, startFoldSummary"),
		Close: yesIf("only one Arbor started, in the conversation its record knows (the one the agent reported to Arbor, or the one learned in a worktree of its own); one whose conversation Arbor does not know is refused with the reason. Arbor types its own wrap-up (Codex has no /close of yours), and a Codex lead's first message goes with its new start",
			"app/close.go closeCheck; app/close_codex.go closeUsable, closeStartedCodex; app/close_message.go closeRitualFor; agentops/rowconversation.go RowConversation; agentops/refresh_check.go RestartRefusal; agentops/restartall.go planRestart"),
		Restart:   yesIf("in the conversation the agent reported to Arbor; an agent started without that report (by an older Arbor, or while Arbor could not be certain which of your Codex notify settings Codex would use) only in a worktree of its own, in the conversation its record learned there", "agentops/restartall.go planRestart, restartConversation"),
		BringBack: yesIf("in the conversation the agent reported to Arbor; an agent started without that report (by an older Arbor, or while Arbor could not be certain which of your Codex notify settings Codex would use) only in a worktree of its own, in the conversation its record learned there", "agentops/restore.go restartCandidate, restoreItemFor; agentsview/agents_restore.go RestoreAgent"),
		Delete: yesIf("one Arbor started only in the pane it recorded; a paused or restart-stopped one is only forgotten; one Arbor has no record of starting (its record was lost, or another Arbor started it) only when the Agents view lists it in a pane of a tmux session of its own, not the one Arbor is in, in the folder its record names, and the program itself is proved there when d is pressed and again at y (its command line, pid and start time): as the pane's own process it is ended the same way, by its pane; below a shell only its own process ends, by SIGTERM, and the shell and pane stay; with no such proof it is refused",
			"agentops/deleteagent.go planDelete, planDeleteStarted, planDeleteFound, findProcess, deleteStartedRun; tmuxdesk/foundagent.go FindAgent, EndFound"),
		ReviewManual: yes("review/review.go Refusal"),
		AutoReview: yesIf("when the automatic review is on and Settings' outside checker is Codex, its checks per day are above 0, Codex is installed and not near its plan limit, and today's checks are not used up",
			"outsidecheck/outsidecheck.go claim, Choose, run, Review"),
		OutsideCheck: yesIf("when Settings' outside checker is Codex, its checks per day are above 0, Codex is installed and not near its plan limit, and today's checks are not used up",
			"outsidecheck/check.go CheckPR; outsidecheck/outsidecheck.go Choose"),
		Headless: yes("keys/providers.go Providers; agentops/roleprovider.go ProviderForRole"),
		Drive: yesIf("only one Arbor started, whose record knows the process in its pane: it can run under autopilot; every message Arbor types on its own goes through the reply check, only while it is idle at an empty input box, and one over 1000 characters is saved in Arbor's home and the one line typed points to it; its done marker is read from its own conversation file, and the autopilot's hard stop is Codex's weekly plan limit, where it is paused",
			"app/autopilot.go autopilotUsable, autopilotAgents, autopilotTarget, Send, codexText; app/close.go closeCheck, closeAfterPollOne; autopilot/runner.go limit, codexStop"),
		Lead: yesIf(leadNote, "agentsview/agents_lead.go SetProjectLead; app/leadkeep.go leadRows, leadUsable; app/autopilot.go Send, codexText"),
	},
	launch: Launch{
		Order: []Part{PartModel, PartEffort, PartSandbox, PartSkip},
		Helpers: HelperGive{Way: HelpersFiles, Flag: "-c", Key: "agents", Prefix: "arbor-",
			Native: []string{"default", "worker"},
			Advice: "Give each one files of its own. Leave fork_turns at \"none\" unless the work needs this whole conversation.",
			Copies: "a helper that is given the whole conversation (fork_turns \"all\") gets what Arbor hands over of this worker's prompt, model and effort, from Codex 0.175.0 on; on an older one it stays a full copy of the agent that starts it. On a model that uses Codex's first helper system it keeps that agent's prompt: that is every model that does not ask for the second one (gpt-5.5 and gpt-5.6-luna, for example, and those of a provider of your own), unless multi_agent_v2 is on in your Codex settings",
			Own:    OwnHelpers{Folders: []string{"agents"}, Projects: []string{".codex/agents"}, Above: AboveToRepo, Keys: []string{"agents"}, FileKey: "config_file"}},
		SkipFlag:        "--dangerously-bypass-approvals-and-sandbox",
		SandboxFlag:     "--sandbox",
		Sandboxes:       []string{"read-only", "workspace-write", "danger-full-access"},
		AskSandbox:      "workspace-write",
		ModelFlag:       "-m",
		EffortFlag:      "-c",
		EffortPrefix:    "model_reasoning_effort=",
		Efforts:         []string{"none", "minimal", "low", "medium", "high", "xhigh", "max", "ultra"},
		ConfigDirEnv:    "CODEX_HOME",
		StripOnlyShared: true,
		Resume:          []string{"resume", WordID, "-C", WordDir, "--no-daemon"},
		Fork:            []string{"fork", WordID, "-C", WordDir, "--no-daemon"},
		ReportFlag:      "-c",
		ReportKey:       "notify",
		Models:          Models{Family: []string{"gpt-", "codex-"}},
	},
	settingsFolder: ".codex",
	settingsAsSet:  true,
	settingsFiles: SettingsFiles{Own: []string{"config.toml", "managed_config.toml"}, Managed: []string{"managed_config.toml"}, Project: []string{".codex/config.toml"}, Above: AboveToRepo, RootKey: "project_root_markers",
		System: SystemFolder{Mac: "/etc/codex", Linux: "/etc/codex"}, Preferences: Preferences{Domain: "com.openai.codex", Base64Key: "config_toml_base64"},
		Delivered: Delivered{Files: []string{"cloud-config-bundle-cache.json", "managed-config-*.json"}, At: []string{"signed_payload", "bundle", "config_toml", "enterprise_managed"}, Text: "contents"}},
	helperDefaults: HelperDefaults{
		Prompt: "features.multi_agent_v2.subagent_developer_instructions",
		Model:  "agents.default_subagent_model",
		Effort: "agents.default_subagent_reasoning_effort",
		Since:  "0.175.0",

		RunsModel:  "model",
		RunsEffort: "model_reasoning_effort",
		Beyond:     "full copies of the lead, Codex's own explorer and your own helpers",
	},
}

// openCode is the OpenCode CLI. It always runs with --standalone (a bare
// command starts a shared background service that outlives the pane), and it
// does not ask before it acts.
var openCode = Kind{
	ID: IDOpenCode, Runtime: "opencode", Program: "opencode", Name: "OpenCode",
	Mark: "▢", Letter: "O", shows: true, recordStarts: true,
	AsksByDefault: false,
	OwnMode:       "does not ask",
	Warning:       "OpenCode does not ask before it edits files or runs commands",
	Tracking:      TrackByRowKey,
	FirstPrompt:   PromptConfig,
	State:         StateFromScreen,
	ScreenModel:   ScreenModelUntilSent,
	Unused:        UnusedInDatabase,
	modelsArgs:    []string{"models", "--standalone"},
	conversations: []Conversation{ConversationNamed, ConversationInTitle},
	invocation:    openCodeInvocation,
	features:      openCodeFeatures,
	rules: map[Action]Rule{
		StartPicker:   {Allowed: true, Note: "a person starts it, with the warning shown; it gets your API key variables, as it runs on your own keys, and the picker's Program line says so", Ref: "agentsview/agents_picker.go agentOptions, programKeysDetail; agentsview/agents_picker_program.go programProblem, cycleProgram"},
		StartIdentity: {Allowed: true, Note: "the identity's prompt file is named in the instructions of the OpenCode settings file Arbor writes for that start (OPENCODE_CONFIG), on every start: w, :restart, R and :close's new session too; the identity may name a model, never an effort, a permission mode or skip_permissions; a person starts it from the picker with the warning shown; a lead's request for an OpenCode specialist is refused, and a request for an OpenCode worker always waits for the owner's y", Ref: "app/agentstart.go agentRole, applyRole; agentsview/agents_specialists.go StartSpecialist; agentsview/agents_lead.go composed, openCodeIdentityBack; tmuxdesk/start.go writeOpenCodeConfig"},
		Reply:         yesIf("typed only while it is idle at an empty input box, with its cursor there and no list, dialog or half-pressed key over it: line breaks stay, and Enter goes only once the pasted text, or OpenCode's own \"[Pasted ~N lines]\" for a paste of three or more lines or over 150 characters, shows in its box; a reply OpenCode would not send to its model (its quit words, a last word that starts with @, only picture or PDF file names) is refused before anything is typed; while it works the message is held, as for Claude Code, and goes in through the same check once it is idle; a question it asks is answered in its pane", "tmuxdesk/ocinput.go OpenCodeReadiness, openCodeReady, openCodePasted, openCodeStandIn, OpenCodeReplyProblem; tmuxdesk/answer.go pasteReply, ReplyMessage; agentsview/answer.go answerTargetOf; agentsview/held.go heldAgent, heldByProcess, sendHeld"),
		Notify:        {Allowed: true, Note: "an agent Arbor started reports working, asking, answered, finished and failed itself, through a plugin of Arbor's named in its settings file; with no such report they are read from its screen, and finished is said after two idle reads in a row; a screen that shows none of them reads running", Ref: "programs/reporter.go Reporter; ownevents/decide.go Decide; tmuxdesk/ownevents.go withOwnEvents; agentsview/agents_own_events.go takeOwnEvents; agentsview/agents_opencode.go OpenCodeScreen, countsScreen; agentsview/notify.go codexSeen, settleScreens, diffCodex"},
		Usage: yesIf("the row shows the size of the session's last answer as OpenCode counts it (input, output, reasoning and cache tokens) and its model, and the right pane what the session used, read from OpenCode's own database for the session the agent was started with, or the one it moved to when its pane's title names it; for one started with no session id and no title to go by, the newest that began in its folder since, or none while another OpenCode works there",
			"agentsview/agents_program_tokens.go programTargets, readPrograms; agentsview/agents_opencode_procs.go lookOpenCode, openCodeProcesses; tokens/programs.go ReadOpenCode, openCodeSessionsOf, lastOpenCodeAnswers"),
		Pause: yesIf("only one Arbor started with a session id of Arbor's own (its --session), in its own worktree or the project folder: Arbor types /exit, its own quit, only while it is idle at an empty input box with nothing open over it, and ends its pane if it can't; w starts it again with --session and that id, on the same model. The session brought back is the one on its screen, also after /new or its session list: Arbor finds it by the title OpenCode gives its pane, and leaves the agent running with the reason when no title, or more than one session, fits",
			"agentops/ship.go planPause, startPause, pauseWork, stopOwnAgent; agentops/conversation.go conversationOf; agentsview/agents_resume.go resumeConversation; tmuxdesk/start.go NewOpenCodeSessionID, checkOpenCodeFields"),
		Branch: yesIf("only one Arbor started with a session id of Arbor's own (its --session), and while its pane is listed: OpenCode forks that session (its own session.fork, run with --standalone), Arbor exports the fork with opencode session export, deletes the fork with opencode session delete and imports the export under a new session id of Arbor's into the new worktree with opencode session import --directory; the copy starts with --session and that id, on the parent's model and identity, and --prompt with the instruction. The parent's session is never written. Only while the parent's screen shows it idle at its box (at b, at Enter and right before the copy); the copy is made after every check that can stop the start, a fork OpenCode made but did not name is looked for in its own list, and a start that fails after the copy deletes the copy with opencode session delete",
			"agentsview/agents_branch.go BranchSource, BeginAgentBranch, startBranch, branchBusy; tmuxdesk/session_copy.go copyForFork, parentBusy; tmuxdesk/opencode_fork.go copyOpenCodeSession, lostFork, dropCopy"),
		Fold: yesIf("its summary comes from a copy of its session only when Arbor started it with a session id of its own: OpenCode forks that session (opencode run --session with --fork, run with --standalone in the agent's folder, on the agent's model or the Fold identity's when that is on OpenCode, with every permission of OpenCode's tools denied and its plugins and MCP servers turned off unless your own OpenCode settings allow them by policy), Arbor reads the copy's answer and deletes the copy with opencode session delete; the agent's own session is never written. The copy reads the agent's folder's OpenCode settings and instruction files. A copy left by an Arbor that quit or died during the job is deleted at Arbor's next start. With no such session there is no summary and the fold stops",
			"agentops/agentfold.go foldKindRefusal, startFoldSummary, foldSummaryProvider, openCodeSession; llm/opencodep/opencodep.go forkOf, jobConfig, cleanJob; llm/opencodep/leftover.go CleanLeftovers, findCopies"),
		Close: yesIf("only one Arbor started with a session id of Arbor's own. Arbor types its own one-line wrap-up through the reply check, waits until it is idle with the wrap-up's labelled last lines on screen, quits it with /exit (or ends its pane), and starts it again in a new session of a new id of Arbor's, on the same model; a lead's first message goes with that start, as its --prompt",
			"app/close.go closeCheck; app/close_opencode.go SendOpenCode, closeOpenCodeSummaryCmd, closeStartOpenCodeCmd, closeStartedOpenCode; agentsview/agents_opencode_fresh.go StartOpenCodeFresh; tmuxdesk/ocinput.go OpenCodeAnswer"),
		Restart: yesIf("only one Arbor started with a session id of Arbor's own: stopped with /exit as for w, and started again with --session and that id, on the same model",
			"agentops/restartall.go planRestart, restartConversation, restartStop"),
		BringBack: yesIf("only one Arbor started with a session id of Arbor's own: started again with --session and that id, on the same model",
			"agentops/restore.go restartCandidate, restoreItemFor; agentsview/agents_restore.go RestoreAgent; tmuxdesk/restore.go RestoreRecorded"),
		Delete: yesIf("one Arbor started only in the pane it recorded: Arbor types /exit, its own quit, only while it is idle at an empty input box with nothing open over it and its pane is in no tmux mode, presses Enter only when its own list of commands has /exit picked, waits for it to end, and ends the pane if it does not; a paused or restart-stopped one is only forgotten; one Arbor has no record of starting (its record was lost, or another Arbor started it) only when the Agents view lists it in a pane of a tmux session of its own, not the one Arbor is in, in the folder its record names, and the program itself is proved there when d is pressed and again at y (its command line, pid and start time): as the pane's own process it is quit the same way, with /exit first; below a shell only its own process ends, by /exit or else SIGTERM, and the shell and pane stay; with no such proof it is refused",
			"agentops/deleteagent.go planDelete, planDeleteStarted, planDeleteFound, findProcess, deleteStartedRun; tmuxdesk/foundagent.go FindAgent, EndFound; tmuxdesk/quit.go QuitStarted, quitCheck, quitShowsPicked; tmuxdesk/ocinput.go openCodeQuitReady, openCodeQuitPicked"),
		ReviewManual: yesIf("the diff goes in as one message to opencode run, run with --standalone in an empty folder of its own, as an agent of Arbor's own whose prompt is the identity's and whose every permission of OpenCode's tools is denied, so it can't read, run or change anything through them; your OpenCode plugins and MCP servers are turned off for it unless your own OpenCode settings allow them by policy, and your OpenCode instruction files still reach its model. The session it leaves is deleted with opencode session delete, or at Arbor's next start when Arbor quit or died during it. It stops after the review's time limit, and OpenCode's retries show while it runs. It keeps your API keys, as an OpenCode start does",
			"review/review.go Refusal, providerID, provider, runHeadless; llm/opencodep/opencodep.go args, prepare, environ, jobConfig, cleanJob; llm/opencodep/leftover.go CleanLeftovers"),
		AutoReview:   {Reason: "OpenCode's tools can change files, so it never posts a review with nobody watching"},
		OutsideCheck: {Reason: "OpenCode's tools can change files, so it never posts a review with nobody watching"},
		Headless: yesIf("a headless identity on OpenCode (the Fold identity) runs as a review does: opencode run with --standalone, every permission of OpenCode's tools denied, plugins and MCP servers turned off unless your own OpenCode settings allow them by policy, its session deleted after (or at Arbor's next start); on the identity's model, else OpenCode's own choice",
			"agentops/roleprovider.go ProviderForRole; agentops/provider.go NewProvider; agentops/provider_pick.go buildProvider; llm/opencodep/opencodep.go args, prepare, environ, jobConfig, cleanJob"),
		Drive: yesIf("only one Arbor started, whose record knows the process in its pane: it can run under autopilot; every message Arbor types on its own goes through the reply check, only while it is idle at an empty input box, and one OpenCode would not send to its model is refused; its done marker is read from OpenCode's own database, and the autopilot stops and pauses it at the nightly spending cap (Settings), counted from OpenCode's own costs over the last 24 hours, where a model OpenCode gives no cost for counts as nothing only when OpenCode's own model list shows it free or local",
			"app/autopilot.go autopilotUsable, autopilotAgents, autopilotTarget, Send; app/close.go closeCheck, closeAfterPollOne; autopilot/runner.go limit, spent; tokens/opencode_spend.go OpenCodeSpend"),
		Lead: yesIf(leadNote, "agentsview/agents_lead.go SetProjectLead; app/leadkeep.go leadRows, leadUsable; app/autopilot.go Send"),
	},
	modelCheck: openCodeModelProblem,
	launch: Launch{
		Fixed: []string{"--standalone"},
		Helpers: HelperGive{Way: HelpersSettings, Key: "agents", Prefix: "arbor-",
			Native: []string{"general"},
			Own: OwnHelpers{Folders: []string{"agents", "agent", "modes", "mode"}, Projects: []string{".opencode/agents", ".opencode/agent", ".opencode/modes", ".opencode/mode"},
				Above: AboveToRoot, Keys: []string{"agents", "agent", "mode"}, FileNames: true}},
		ModelConfigEnv:   "OPENCODE_CONFIG",
		PromptConfigKey:  "instructions",
		ConfigContentEnv: "OPENCODE_CONFIG_CONTENT",
		OwnEnv:           true,
		KeepsKeys:        true,
		Resume:           []string{"--session", WordID},
		Fork:             []string{"--session", WordID, "--prompt"},
		FirstTurn:        []string{"--prompt"},
		Export:           []string{"session", "export", "--standalone", WordID},
	},
	quit:           Quit{Typed: "/exit", Shows: "Exit the app", PickedByColour: true},
	settingsFolder: ".config/opencode",
	settingsFiles: SettingsFiles{Own: []string{"config.json", "opencode.json", "opencode.jsonc"}, Project: []string{"opencode.json", "opencode.jsonc", ".opencode/opencode.json", ".opencode/opencode.jsonc"}, Above: AboveToRoot,
		FolderEnv: "OPENCODE_CONFIG_DIR", Overlays: "project", System: SystemFolder{Mac: "/Library/Application Support/opencode", Linux: "/etc/opencode"},
		Preferences: Preferences{Domain: "ai.opencode.managed"}, Delivered: Delivered{Stored: "wellknown:", StoredKey: "config"}},
}

var grok = Kind{
	ID: IDGrok, Runtime: "grok", Program: "grok", Name: "Grok Build",
	Mark: "✕", Letter: "G", shows: true, cardOnly: true, recordStarts: true,
	AsksByDefault: true,
	OwnMode:       "its own mode (auto-review)",
	DefaultMayRun: true,
	OwnModeExcept: "Claude Code's own settings count for Grok Build too: bypassPermissions there means it asks nothing.",
	Tracking:      TrackByRowKey,
	FirstPrompt:   PromptArg,
	State:         StateFromScreen,
	ScreenModel:   ScreenModelAlways,
	ScreenSize:    true,
	Support:       SupportScreen,
	skipFlag:      "--always-approve",
	promptFlag:    "--rules",
	invocation:    grokInvocation,
	conversations: []Conversation{ConversationNamed, ConversationInOpenList},
	catalog:       &grokCatalog,
	features:      grokFeatures,
	rules: map[Action]Rule{
		StartPicker:   {Allowed: true, Note: "a person starts it from the picker", Ref: "agentsview/agents_picker.go agentOptions; agentsview/agents_picker_program.go programProblem, cycleProgram"},
		StartIdentity: {Allowed: true, Note: "the identity's prompt goes in with Grok Build's own --rules, joined to it in one word (--rules=text) so a prompt that starts with - is never read as a flag, which it appends to its own system prompt in a block of its own and keeps with the session, so a resume keeps it", Ref: "app/agentstart.go applyRole; agentsview/agents_specialists.go StartSpecialist; agentsview/agents_codex.go takeCodexPrompt; tmuxdesk/start.go launchFlags"},
		Reply: yesIf("typed only while it is idle at an empty input box that has the focus, with no list over it and nothing in its footer but its own idle hints: line breaks stay, and Enter goes only once the pasted text, or Grok Build's own \"[Pasted: N lines]\" for a paste of four lines or more, shows in its box; a reply Grok Build would not send to its model as it is (a first & sends it to a cloud agent, a last word that starts with @ opens its list of files) is refused before anything is typed; while it works the message is held, as for Claude Code, and goes in through the same check once it is idle; its approval card takes A and a number, never a message, and its folder trust question is answered in its pane",
			"tmuxdesk/grokanswer.go parseGrokApproval; tmuxdesk/answer.go AnswerChoice; tmuxdesk/grokinput.go GrokReadiness, grokAtBox, grokPasted, grokStandIn, GrokReplyProblem; tmuxdesk/answer.go pasteReply, ReplyMessage; agentsview/answer.go answerTargetOf; agentsview/held.go heldAgent, heldByProcess, heldWorking"),
		Notify: {Allowed: true, Note: "working, asking and idle are read from its screen, and finished is said after two idle reads in a row: working is a turn's status row ending in [stop], its waiting row or a footer that queues the message, asking is its folder trust question, its approval prompt (the card at the bottom with its rows to allow and to reject) or its usage limit card, idle is its input box at the bottom with only its own idle hints under it; a screen that shows none of them reads running", Ref: "agentsview/agents_grok.go GrokScreen, GrokAsks; tmuxdesk/grokinput.go GrokNotIdle, grokAtBox; tmuxdesk/grokapproval.go readGrokApproval; tmuxdesk/grokinput.go readGrokLimitCard; agentsview/notify.go codexSeen, settleScreens, diffCodex"},
		Usage: yesIf("any Grok Build row shows the context size from the figure on the top line of its screen, and while that line is hidden keeps the last one seen until Arbor reads a newer finished turn of the session. Only one Arbor started with a session id of Arbor's own also shows in the right pane what the session used (input, output, reasoning and cache tokens), read from the session's own usage.json, the file grok usage prints, and with no figure to show or keep takes the size from that file: the last turn's tokens per model call",
			"agentsview/agents_program_tokens.go programTargets, readPrograms; agentsview/agents_lead.go programConversation; tokens/programs.go ReadGrok, GrokUsageFile; tokens/grok_shown.go GrokContextShown"),
		Pause: yesIf("only one Arbor started with a session id of Arbor's own (its --session-id), in its own worktree or the project folder: Arbor types /exit, its own quit, only while its screen is seen idle at an empty input box that has the focus, checked when w asks, again at y and at the stop; otherwise the pause is refused with the reason and the agent is left as it was, never ended; w starts it again with --resume and that id, on the same model and effort. After /new or /resume the id is that of the session Grok Build's own list of open sessions names for its process; when it names more than one, the one its screen's top line or its pane's title names; when neither names exactly one the agent is left running with what to do",
			"agentops/ship.go planPause, startPause, pauseIdleWhy, pauseWork, stopOwnAgent; agentops/conversation.go conversationOf; agentops/shown_session.go shownSession; tokens/grok_shown.go GrokShown; agentsview/agents_resume.go resumeConversation; tmuxdesk/start.go NewNamedSessionID, NamedSessionID, checkBasicFields"),
		Branch: yesIf("only one Arbor started with a session id of Arbor's own (its --session-id) or branched, and while its pane is listed: Grok Build keeps a copied session in its parent's folder unless it makes the copy's worktree itself, so Arbor starts it in the parent's folder with --worktree and the new name, --worktree-ref and the snapshot's commit, --resume and the parent's id, on the parent's model and effort, with no message. Arbor then takes the copy's session id and folder from Grok Build's own list of open sessions, by the process it started; checks that the folder is in Grok Build's worktrees folder (in GROK_HOME, else ~/.grok), a linked worktree of the project's repository, not the parent's, at the snapshot's commit; makes the arbor/ branch there; and only then types the instruction, as it types any reply. When a check fails, or the list names no copy in time, nothing is typed, only the process just started is stopped, and Arbor says where a worktree is left. Only while the parent's screen shows it idle at its box (at b, at Enter and right before the start)",
			"agentsview/agents_branch.go BranchSource, BeginAgentBranch, startBranch, branchBusy; agentsview/branch_made.go provenCopy; gitwork/made.go TakeMade, CheckMade; tmuxdesk/session_copy.go copyForFork, parentBusy; tmuxdesk/start.go checkBasicFields, startArgs; tokens/grok_shown.go GrokOpenIn"),
		Fold: notYet("Grok Build", "fold"),
		Close: yesIf("only one Arbor started with a session id of Arbor's own (its --session-id). Arbor types its own one-line wrap-up through the reply check, waits until its screen is idle at an empty box with the wrap-up's labelled last lines above it, quits it with /exit as w does (or leaves it as it was when its screen is not seen idle), and starts it again in a new session of a new id of Arbor's, on the same model, effort and identity; a lead's first message would go with that start, as Grok Build's own first prompt",
			"app/close.go closeCheck; app/close_grok.go SendGrok, closeGrokSummaryCmd, closeStartGrokCmd, closeStartedGrok; agentsview/agents_grok_fresh.go StartGrokFresh; tmuxdesk/grokinput.go GrokAnswer, GrokInputText"),
		Restart: yesIf("only one Arbor started with a session id of Arbor's own: stopped with /exit as for w, and started again with --resume and that id, on the same model and effort",
			"agentops/restartall.go planRestart, restartConversation, restartStop; agentsview/agents_background.go grokHelpers"),
		BringBack: yesIf("only one Arbor started with a session id of Arbor's own: started again with --resume and that id, on the same model and effort",
			"agentops/restore.go restartCandidate, restoreItemFor; agentsview/agents_restore.go RestoreAgent; tmuxdesk/restore.go RestoreRecorded"),
		Delete: yesIf("one Arbor started only in the pane it recorded: Arbor types /exit, its own quit, only while it is idle at an empty input box that has the focus, with no list over it, and its pane is in no tmux mode, presses Enter only when its own list of commands has /exit picked, waits for it to end, and ends the pane if it does not; a paused or restart-stopped one is only forgotten; one Arbor has no record of starting (its record was lost, or another Arbor started it) only when the Agents view lists it in a pane of a tmux session of its own, not the one Arbor is in, in the folder its record names, and the program itself is proved there when d is pressed and again at y (its command line, pid and start time): as the pane's own process it is quit the same way, with /exit first; below a shell only its own process ends, by /exit or else SIGTERM, and the shell and pane stay; with no such proof it is refused",
			"agentops/deleteagent.go planDelete, planDeleteStarted, planDeleteFound, findProcess, deleteStartedRun; tmuxdesk/foundagent.go FindAgent, EndFound; tmuxdesk/quit.go QuitStarted, quitReady, quitPicked; tmuxdesk/grokinput.go grokQuitReady"),
		ReviewManual: {Reason: "Reviews on Grok Build come later"},
		AutoReview:   {Reason: "Grok Build's tools can change files, so it never posts a review with nobody watching"},
		OutsideCheck: {Reason: "Grok Build's tools can change files, so it never posts a review with nobody watching"},
		Headless:     {Reason: "Arbor's own small jobs run on Claude Code, Codex or OpenCode, not Grok Build yet"},
		Drive:        {Reason: "Arbor hasn't built autopilot's done check and usage limit for Grok Build yet"},
		Lead:         yesIf(leadNote, "agentsview/agents_lead.go SetProjectLead; app/leadkeep.go leadRows, leadUsable; app/close_grok.go SendGrok"),
	},
	launch: Launch{
		Order: []Part{PartSkip, PartModel, PartEffort, PartPromptArg},
		Helpers: HelperGive{Keeps: "it reads agents only from ~/.grok/agents and a project's .grok/agents, which are not Arbor's to write in, and takes none on the command line of a start you can type in",
			KeepsBrief: "it reads agents only from folders Arbor never writes in"},
		PermissionFlag: "--permission-mode",
		Permissions:    []string{"default", "acceptEdits", "auto", "dontAsk", "plan"},
		ModelFlag:      "--model",
		EffortFlag:     "--reasoning-effort",
		Efforts:        []string{"none", "minimal", "low", "medium", "high", "xhigh", "max"},
		EffortNote:     "A Grok model takes only some of these levels, and Grok Build decides",
		PromptFlag:     "--rules",
		PromptJoined:   true,
		PromptLines:    true,
		StripEnv:       []string{"XAI_API_KEY", "GROK_CODE_XAI_API_KEY", "CURSOR_API_KEY"},
		OwnEnv:         true,
		ConfigDirEnv:   "GROK_HOME",
		PassConfigDir:  true,
		Resume:         []string{"--resume", WordID},
		NewSession:     []string{"--session-id", WordID},
		FirstTurn:      []string{"--"},
		Export:         []string{"export", WordID},
	},
	quit:           Quit{Typed: "/exit", Shows: "Quit the application", Picked: "❯ ", OnlyIdle: true},
	settingsFolder: ".grok",
	copyWorktree: CopyWorktree{
		Start:  []string{"--worktree=" + WordName, "--worktree-ref=" + WordRef, "--resume", WordID},
		Remove: []string{"worktree", "rm", WordName},
		Folder: "worktrees",
	},
}

var antigravity = Kind{
	ID: IDAntigravity, Runtime: "agy", Program: "agy", Name: "Antigravity",
	Mark: "✦", Letter: "A", shows: true, recordStarts: true,
	AsksByDefault: true,
	OwnMode:       "edits without asking",
	OwnModeMore:   "and may run commands it considers safe",
	Tracking:      TrackByRowKey,
	FirstPrompt:   PromptArg,
	State:         StateFromScreen,
	ScreenModel:   ScreenModelAlways,
	Support:       SupportScreen,
	skipFlag:      "--dangerously-skip-permissions",
	promptFlag:    "--prompt-interactive",
	process:       "antigravity",
	catalog:       &antigravityCatalog,
	conversations: []Conversation{ConversationOwnFolder, ConversationInOpenFile},
	StartNote:     "On its first start in a folder it asks whether you trust that folder; Arbor never answers that for you. ",
	invocation:    antigravityInvocation,
	features:      antigravityFeatures,
	rules: map[Action]Rule{
		StartPicker:   {Allowed: true, Note: "a person starts it from the picker; partial support", Ref: "agentsview/agents_picker.go agentOptions; agentsview/agents_picker_program.go programProblem, cycleProgram"},
		StartIdentity: {Allowed: true, Note: "the identity's prompt is its --prompt-interactive argument; partial support", Ref: "app/agentstart.go applyRole; agentsview/agents_specialists.go StartSpecialist"},
		Reply:         yesIf("only while it is idle at its input box: Enter goes only once the pasted text shows in its box; a question it asks is answered in its pane, and what you type with r, or another agent sends with arbor send, is held while it works and sent once it shows idle at its box", "tmuxdesk/agyinput.go AntigravityReadiness, antigravityPasted; tmuxdesk/answer.go pasteReply; agentsview/answer.go answerTargetOf"),
		Notify:        {Allowed: true, Note: "working, asking and idle are read from its screen, and finished is said after two idle reads in a row; a screen that shows none of them reads running", Ref: "agentsview/agents_antigravity.go AntigravityScreen, AntigravityAsks, countsScreen; agentsview/notify.go codexSeen, settleScreens, diffCodex"},
		Usage: yesIf("only one Arbor started in a worktree of its own, in the conversation its record learned there: the row shows the share of the context window Antigravity estimated for its last turn and its model, and the right pane what the conversation used, read from that conversation's own file; none once Antigravity's own list names another conversation for the folder",
			"agentsview/agents_program_tokens.go programTargets, readPrograms; agentsview/agents_lead.go agyConversation; agycli/conversations.go StandingOf; tokens/programs.go ReadAntigravity, antigravityContext, antigravitySpent"),
		Pause:  yesIf("only one Arbor started in a worktree of its own, in the conversation its record learned there from Antigravity's own list of each folder's last conversation; when its own process has another one open instead, it is left running with the reason", "agentops/ship.go planFolder, startPause; agentops/conversation.go conversationOf, learnConversations; agentsview/agents_resume.go resumeConversation; agycli/conversations.go Learned, StandingOf"),
		Branch: Rule{Reason: "Arbor can't branch Antigravity agents yet: Antigravity can copy a conversation, but Arbor hasn't built that yet"},
		Fold:   notYet("Antigravity", "fold"),
		Close: yesIf("only one Arbor started in a worktree of its own, in the conversation its record learned there. Arbor types its own one-line wrap-up, waits until it is idle with its last lines on screen, and starts it again in a new conversation with the same model and permission choice",
			"app/close.go closeCheck; app/close_agy.go closeStartAgyCmd, closeStartedAgy; agentsview/agents_agy_fresh.go StartAntigravityFresh; agentops/conversation.go learnConversations"),
		Restart:   yesIf("only one Arbor started in a worktree of its own, in the conversation its record learned there from Antigravity's own list of each folder's last conversation", "agentops/restartall.go planRestart, restartConversation"),
		BringBack: yesIf("only one Arbor started in a worktree of its own, in the conversation its record learned there from Antigravity's own list of each folder's last conversation", "agentops/restore.go restartCandidate, restoreItemFor; agentsview/agents_restore.go RestoreAgent"),
		Delete: yesIf("one Arbor started only in the pane it recorded: Arbor types /exit, its own quit, only while it is idle at an empty input box and its pane is in no tmux mode, presses Enter only when its own list of commands has /exit picked, waits for it to end, and ends the pane if it does not; a paused or restart-stopped one is only forgotten; one Arbor has no record of starting (its record was lost, or another Arbor started it) only when the Agents view lists it in a pane of a tmux session of its own, not the one Arbor is in, in the folder its record names, and the program itself is proved there when d is pressed and again at y (its command line, pid and start time): as the pane's own process it is quit the same way, with /exit first; below a shell only its own process ends, by /exit or else SIGTERM, and the shell and pane stay; with no such proof it is refused",
			"agentops/deleteagent.go planDelete, planDeleteStarted, planDeleteFound, findProcess, deleteStartedRun; tmuxdesk/foundagent.go FindAgent, EndFound; tmuxdesk/quit.go QuitStarted, quitReady, quitPicked"),
		ReviewManual: {Reason: "Reviews on Antigravity come later"},
		AutoReview:   {Reason: "Antigravity's tools can change files, so it never posts a review with nobody watching"},
		OutsideCheck: {Reason: "Antigravity's tools can change files, so it never posts a review with nobody watching"},
		Headless:     {Reason: "Arbor's own small jobs run on Claude Code, Codex or OpenCode, not Antigravity yet"},
		Drive:        {Reason: "Arbor hasn't built autopilot's done check and usage limit for Antigravity yet"},
		Lead:         yesIf(leadNote, "agentsview/agents_lead.go SetProjectLead; app/leadkeep.go leadRows, leadUsable; app/close_agy.go SendAntigravity"),
	},
	launch: Launch{
		Helpers: HelperGive{Keeps: "it reads agents from ~/.gemini/config/agents and a project's .agents/agents, which are not Arbor's to write in, and Arbor hasn't found another way to hand one over yet",
			KeepsBrief: "Arbor hasn't found a way to hand it one yet"},
		Order:          []Part{PartSkip, PartModel, PartEffort, PartPromptArg},
		PermissionFlag: "--mode",
		Permissions:    []string{"accept-edits", "auto", "plan"},
		ModelFlag:      "--model",
		EffortFlag:     "--effort",
		ListedEfforts:  true,
		HelpEfforts:    []string{"none", "low", "medium", "high", "xhigh", "max"},
		OwnEnv:         true,
		Resume:         []string{"--conversation", WordID},
		StripEnv:       []string{"AGY_ADC_AUTH", "GOOGLE_APPLICATION_CREDENTIALS", "GOOGLE_CLOUD_PROJECT", "GOOGLE_GEMINI_BASE_URL", "GOOGLE_GENAI_USE_VERTEXAI", "GOOGLE_GENAI_USE_ENTERPRISE"},
	},
	quit: Quit{Typed: "/exit", Shows: "Exit the CLI", Picked: "> "},
}

var muse = Kind{
	ID: IDMuse, Runtime: "muse", Program: "muse", Name: "Muse Code",
	Mark: "❖", Letter: "M", shows: true, recordStarts: true,
	BriefTool:     "arbor_brief",
	AsksByDefault: true,
	OwnMode:       "its own mode (auto-review)",
	Tracking:      TrackByRowKey,
	FirstPrompt:   PromptArg,
	State:         StateFromScreen,
	ScreenModel:   ScreenModelAlways,
	Support:       SupportScreen,
	skipFlag:      "--disable-approval",
	invocation:    museInvocation,
	conversations: []Conversation{ConversationOwnFolder, ConversationHeld},
	catalog:       &museCatalog,
	features:      museFeatures,
	rules: map[Action]Rule{
		StartPicker:   {Allowed: true, Note: "a person starts it from the picker; partial support", Ref: "agentsview/agents_picker.go agentOptions; agentsview/agents_picker_program.go programProblem, cycleProgram"},
		StartIdentity: {Allowed: true, Note: "the identity's prompt is its launch argument; partial support", Ref: "app/agentstart.go applyRole; agentsview/agents_specialists.go StartSpecialist"},
		Reply: yesIf("typed as one line only while it is idle at an empty input box with no turn running, no question, approval or list of commands over it: Enter goes only once the pasted text, or Muse Code's own \"[Pasted Content N chars]\" for a long paste, shows in its box; text already in its box is never joined; while it works the message is held, as for Claude Code, and goes in through the same check once it is idle; a question it asks is answered in its pane",
			"tmuxdesk/museinput.go MuseReadiness, MuseInputText, musePasted; tmuxdesk/answer.go pasteReply; agentsview/answer.go answerTargetOf; agentsview/held.go heldAgent, heldByProcess, sendHeld"),
		Notify: {Allowed: true, Note: "working, asking and idle are read from the current turn on its screen, from the last message or the header of a fresh start down to its box, so a trust question answered earlier stays out; idle is an empty box (its dim hint counts as empty) with its status row under it and no working or asking line in the turn; finished is said after two idle reads in a row; a screen that shows none of them reads unknown, and r, d and w type nothing into it", Ref: "agentsview/agents_muse.go MuseScreen, MuseAsks; tmuxdesk/museinput.go MuseScreen; agentsview/notify.go codexSeen, settleScreens, diffCodex"},
		Usage:  {Reason: "Arbor shows no usage for Muse Code yet (needs a Meta account)"},
		Pause: yesIf("only one Arbor started, in a worktree of its own or in the project folder, in the session whose lock file in Muse Code's own folder names the agent's own process on this computer, with the agent's folder as its workspace; in a folder others share Arbor reads that lock again at every use, and when it is missing, older than the process or another process's, or two sessions fit, it says it can't tell and does nothing; Arbor types /exit, its own quit, only while it is idle at an empty input box, leaves it running and says why when it is not, ends its pane if it does not quit after /exit, and w starts it again with muse resume and that session's id, on the same model and effort",
			"agentops/ship.go planFolder, startPause; agentops/conversation.go conversationOf, heldConversation, learnConversations; agentsview/agents_resume.go resumeConversation; musecli/sessions.go Learned, ReadLocks, Refusal"),
		Branch: {Reason: "Arbor can't branch Muse Code agents yet: Muse Code can copy a session (its own /fork makes one), but Arbor hasn't built that yet"},
		Fold:   notYet("Muse Code", "fold"),
		Close: yesIf("only one Arbor started, in a worktree of its own or in the project folder, in the session its own process has open, as for w. Arbor types its own one-line wrap-up through the reply check, waits until it is idle with the wrap-up's labelled last lines on screen, quits it with /exit (or ends its pane), and starts it again in a new session, on the same model and effort; the new session is learned the same way, never the old one",
			"app/close.go closeCheck; app/close_agy.go closeStartedFresh; app/close_muse.go SendMuse, closeMuseSummaryCmd, closeStartMuseCmd; agentsview/agents_agy_fresh.go StartScreenFresh; tmuxdesk/museinput.go MuseAnswer"),
		Restart: yesIf("only one Arbor started, in a worktree of its own or in the project folder, in the session its own process has open: stopped with /exit as for w, and started again with muse resume and that session's id, on the same model and effort",
			"agentops/restartall.go planRestart, restartConversation; musecli/sessions.go ReadLocks, Refusal"),
		BringBack: yesIf("only one Arbor started, in a worktree of its own or in the project folder, in the session its record learned while it ran, when no other Muse Code has that session open and, in the project folder, no other agent's record has it and its last process left no lock on another one: started again with muse resume and that session's id, on the same model and effort; one in the project folder whose session Arbor had not learned when the computer restarted ends",
			"agentops/restore.go restartCandidate, restoreItemFor; agentsview/agents_restore.go RestoreAgent; tmuxdesk/restore.go RestoreRecorded; musecli/sessions.go Refusal"),
		Delete: yesIf("one Arbor started only in the pane it recorded: Arbor types /exit, its own quit, only while it is idle at an empty input box and its pane is in no tmux mode, presses Enter only when its list of commands shows /exit alone, waits for it to end, and ends the pane if it does not; a paused or restart-stopped one is only forgotten; one Arbor has no record of starting (its record was lost, or another Arbor started it) only when the Agents view lists it in a pane of a tmux session of its own, not the one Arbor is in, in the folder its record names, and the program itself is proved there when d is pressed and again at y (its command line, pid and start time): as the pane's own process it is quit the same way, with /exit first; below a shell only its own process ends, by /exit or else SIGTERM, and the shell and pane stay; with no such proof it is refused",
			"agentops/deleteagent.go planDelete, planDeleteStarted, planDeleteFound, findProcess, deleteStartedRun; tmuxdesk/foundagent.go FindAgent, EndFound; tmuxdesk/quit.go QuitStarted, quitCheck, quitShowsPicked; tmuxdesk/museinput.go museQuitReady, museQuitPicked"),
		ReviewManual: {Reason: "Reviews on Muse Code come later"},
		AutoReview:   {Reason: "Muse Code's tools can change files, so it never posts a review with nobody watching"},
		OutsideCheck: {Reason: "Muse Code's tools can change files, so it never posts a review with nobody watching"},
		Headless:     {Reason: "Arbor's own small jobs run on Claude Code, Codex or OpenCode, not Muse Code yet"},
		Drive:        {Reason: "Arbor hasn't built autopilot's done check and usage limit for Muse Code yet"},
		Lead:         yesIf(leadNote, "agentsview/agents_lead.go SetProjectLead; app/leadkeep.go leadRows, leadUsable; app/close_muse.go SendMuse"),
	},
	launch: Launch{
		Order: []Part{PartSkip, PartModel, PartEffort, PartPromptArg},
		Helpers: HelperGive{Way: HelpersJSON, Flag: "--agents", Prefix: "arbor-", LettersOnly: true,
			Native: []string{"general-purpose", "workflow-subagent"},
			Own:    OwnHelpers{Folders: []string{"agents"}, Projects: []string{".agents/agents"}}},
		PermissionFlag: "--approval-mode",
		Permissions:    []string{"untrusted", "on-request"},
		ModelFlag:      "--model",
		EffortFlag:     "--reasoning-effort",
		Efforts:        []string{"none", "minimal", "low", "medium", "high", "xhigh", "max", "ultra"},
		StripEnv:       []string{"META_API_KEY", "LLAMA_API_KEY"},
		OwnEnv:         true,
		PromptLines:    true,
		Resume:         []string{"resume", WordID},
	},
	quit:           Quit{Typed: "/exit", Shows: "Quit when idle", PickedByColour: true, OnlyIdle: true},
	settingsFolder: ".config/muse",
	settingsPlain:  true,
	settingsFiles:  SettingsFiles{Own: []string{"settings.json"}, Project: []string{".mcp.json"}, Above: AboveToRepo},
}

func (k Kind) IsMuse() bool { return k.ID == IDMuse }

// unknown is the row of every program Arbor does not know: it refuses all.
var unknown = Kind{Name: "unknown program", noModelList: "Arbor doesn't know this program, so it asks it for no models"}

// ---- row keys ----

// The Agents view's row key of an agent of some program is "<word>:<id>":
// "claude:<list id>" for Claude Code, "codex:<tmux name>" for Codex, the
// program's runtime word for every other known program, and "unknown:<id>"
// for a record of a program Arbor does not know. These are the only
// encoder and decoder of that shape (docs/reference/agent-tracking.md, "Row
// keys"): a key of no program ("tmux:", "node:", "worker:", ...) is read by
// none of them, and a record of an unknown program can never get a Claude
// key, or the "tmux:" key a started Claude agent waits under, so it can't
// be taken for one. Keys live in memory only (tree.Node.LiveKey is not
// saved), so a change of shape needs no migration.

// unknownKeyWord is the key word of the unknown row.
const unknownKeyWord = "unknown"

func (k Kind) keyWord() string {
	if !k.Known() {
		return unknownKeyWord
	}
	return k.Runtime
}

// RowKey is the row key of an agent of k known by id.
func (k Kind) RowKey(id string) string { return k.keyWord() + ":" + id }

// KeyID is the id in key when key is a row key of k.
func (k Kind) KeyID(key string) (string, bool) { return strings.CutPrefix(key, k.keyWord()+":") }

// OfKey is the program a row key names, and the id in it; ok is false for
// a key of no program.
func OfKey(key string) (k Kind, id string, ok bool) {
	for _, k := range append(All(), unknown) {
		if id, ok := k.KeyID(key); ok {
			return k, id, true
		}
	}
	return unknown, "", false
}

// ClaudeKey is the row key of the Claude Code session listed as id, and
// ClaudeKeyID the list id in a Claude Code row key.
func ClaudeKey(id string) string            { return claudeCode.RowKey(id) }
func ClaudeKeyID(key string) (string, bool) { return claudeCode.KeyID(key) }

// CodexKey is the row key of the Codex agent in tmux session name, and
// CodexKeyID the tmux name in a Codex row key.
func CodexKey(name string) string          { return codex.RowKey(name) }
func CodexKeyID(key string) (string, bool) { return codex.KeyID(key) }

// ClaudeKeyIDOf and CodexKeyIDOf are the id in key, or key itself when it is
// not a row key of that program (as strings.TrimPrefix).
func ClaudeKeyIDOf(key string) string { id, _ := ClaudeKeyID(key); return id }
func CodexKeyIDOf(key string) string  { id, _ := CodexKeyID(key); return id }

// IsClaudeKey and IsCodexKey report whether key is a row key of that program.
func IsClaudeKey(key string) bool { _, ok := ClaudeKeyID(key); return ok }
func IsCodexKey(key string) bool  { _, ok := CodexKeyID(key); return ok }

// IsClaudeCode and IsCodex name the two programs whose agents Arbor has run
// from the start, for the code that still treats them one by one.
func (k Kind) IsClaudeCode() bool { return k.ID == IDClaudeCode }
func (k Kind) IsCodex() bool      { return k.ID == IDCodex }
func (k Kind) IsOpenCode() bool   { return k.ID == IDOpenCode }

// IsAntigravity names Antigravity, whose conversation Arbor learns from its
// own list of each folder's last conversation.
func (k Kind) IsAntigravity() bool { return k.ID == IDAntigravity }

func (k Kind) IsGrok() bool { return k.ID == IDGrok }

// kinds is every known program, in the order a list shows them.
var kinds = []Kind{claudeCode, codex, openCode, grok, antigravity, muse}

// All is every known program, in the order a list shows them (copies).
func All() []Kind { return slices.Clone(kinds) }

// ByID is the program with this ID (as roles and settings write it), or the
// unknown row. The match is exact: "" is unknown here.
func ByID(id string) Kind {
	for _, k := range kinds {
		if k.ID == id {
			return k
		}
	}
	return unknown
}

func ByProgram(program string) Kind {
	for _, k := range kinds {
		if program != "" && k.Program == program {
			return k
		}
	}
	return unknown
}

// ByRuntime is the program a saved agent's runtime word names, or the
// unknown row. The match is exact, with one rule: "" is Claude Code. An
// agent saved before the word existed has none (tree's loader fills in
// "claude"), and Arbor treats "" as Claude in memory too
// (agentops/ship.go startResume, agentsview/agents_branch.go where a started
// agent is added), so every runtime check today reads "" as Claude.
func ByRuntime(runtime string) Kind {
	if runtime == "" {
		return claudeCode
	}
	for _, k := range kinds {
		if k.Runtime == runtime {
			return k
		}
	}
	return unknown
}

// ---- models ----

// MaxModelName is the longest model name Arbor accepts.
const MaxModelName = 120

// MaxModels is the most names ParseModels keeps.
const MaxModels = 500

// MaxModelsOutput is the most of a models command's output ParseModels
// reads; the rest is ignored without being copied.
const MaxModelsOutput = 1 << 20

// maxModelLines is the most different lines ParseModels looks at.
const maxModelLines = 10 * MaxModels

// maxModelLine is the longest line ParseModels cleans; a longer one can't be
// a name, even with colour codes around it.
const maxModelLine = 1024

// CheckModel says why name can't be used as a model of k, "" when it can. A
// program with no model rule here refuses every name: Claude Code and Codex
// model names are checked where they are used (keys.ValidAgentModelName,
// the Codex start).
func (k Kind) CheckModel(name string) string {
	if k.modelCheck == nil {
		return "Arbor has no model rule for " + k.Name + " here"
	}
	return k.modelCheck(name)
}

// openCodeModel is OpenCode's "provider/model" name, with an optional
// "#variant" (an effort level such as #high). The provider is one word; the
// model may have more parts ("openrouter/qwen/qwen3-coder") and the marks
// Ollama names use ("ollama/gpt-oss:20b"). Every part starts with a letter or
// digit, so no part can read as a flag. ASCII only.
var openCodeModel = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*(/[A-Za-z0-9][A-Za-z0-9._:@+-]*)+(#[A-Za-z0-9][A-Za-z0-9._-]*)?$`)

// otherMakers are the makers whose models run on their own programs (Claude
// Code, Codex), which Arbor starts directly.
var otherMakers = []string{"anthropic", "openai"}

// RefusedMakerReason is the reason a Claude or OpenAI model is refused inside
// OpenCode.
const RefusedMakerReason = "Anthropic and OpenAI models have their own programs (Claude Code and Codex), and Arbor starts those directly, so it won't run them inside OpenCode"

// openCodeModelProblem is OpenCode's model rule.
func openCodeModelProblem(name string) string {
	switch {
	case name == "":
		return "No model name"
	case len(name) > MaxModelName:
		return "That model name is too long"
	case !openCodeModel.MatchString(name):
		return "An OpenCode model is written provider/model, such as opencode/big-pickle (letters, digits and . _ - : @ + only, with #variant at the end)"
	case refusedMaker(name):
		return RefusedMakerReason
	}
	return ""
}

// refusedMaker reports whether any part of name, split at every mark that is
// not a letter or digit, is "anthropic" or "openai" in any case: so
// openrouter/anthropic/..., amazon-bedrock/anthropic.claude-... and
// azure-openai/... are refused, and no guess is made from words like "claude".
func refusedMaker(name string) bool {
	parts := strings.FieldsFunc(strings.ToLower(name), func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9')
	})
	for _, p := range parts {
		if slices.Contains(otherMakers, p) {
			return true
		}
	}
	return false
}

// ansiCode is a terminal colour or control sequence (CSI, or OSC such as a
// title, which ends at BEL, ESC \ or the end of its line).
var ansiCode = regexp.MustCompile(`\x1b(\[[0-9;?]*[ -/]*[@-~]|\][^\x07\x1b\n]*(\x07|\x1b\\)?)`)

// ParseModels reads what k's models command printed (ModelsArgs): one name
// per line. Only the first MaxModelsOutput bytes are read (a line cut there
// is dropped), and at most maxModelLines different lines. Colour codes and
// spaces around a line are dropped; a line that is not a usable name is
// skipped, and a name the rule refuses for its maker is counted in refused
// instead of listed. Names come back in the program's order, each once, at
// most MaxModels.
func (k Kind) ParseModels(output string) (names []string, refused int) {
	if k.modelCheck == nil {
		return nil, 0
	}
	if len(output) > MaxModelsOutput {
		output = output[:MaxModelsOutput] // no copy
		if i := strings.LastIndexByte(output, '\n'); i >= 0 {
			output = output[:i]
		} else {
			output = ""
		}
	}
	seen := map[string]bool{}
	for output != "" && len(seen) < maxModelLines {
		var line string
		line, output, _ = strings.Cut(output, "\n")
		if len(line) > maxModelLine {
			continue
		}
		name := strings.TrimSpace(ansiCode.ReplaceAllString(line, ""))
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		switch why := k.CheckModel(name); {
		case why == RefusedMakerReason:
			refused++
		case why != "":
		case len(names) < MaxModels:
			names = append(names, name)
		}
	}
	return names, refused
}

// Shown is a saved runtime word as Arbor shows it or hands it out (a row's
// mark, list --json, the hook payload): a known program's own word ("" is
// Claude Code's "claude"); another word as saved when it is only letters,
// digits, dashes and underscores, cut to 20 characters; "unknown" for
// anything else. The word comes from a file a person or an agent could edit,
// so it is never shown as written.
func Shown(saved string) string {
	if k := ByRuntime(saved); k.Known() {
		return k.Runtime
	}
	for _, r := range saved {
		ok := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_'
		if !ok {
			return "unknown"
		}
	}
	if len(saved) > 20 {
		return saved[:20]
	}
	return saved
}
