package agentsview

import (
	"encoding/json"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/hooks"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// This file is the event hooks (docs/reference/hooks.md): the person's own
// programs, named in hooks.json, run when an agent needs them, finishes, fails
// or is blocked.
//
// The idea in plain words: the hooks are one more listener on the events the
// bell already hears (the fan-out in notify.go), so they fire on exactly the
// same changes, once each, never in the first seconds after Arbor starts
// (the notifier's quiet start), never for a muted agent or for Arbor's own
// session. Only one Arbor window runs them: the one holding hooks.lock in
// Arbor's home. Each event becomes one run of the program, off the UI
// goroutine, with the facts as one JSON object on its standard input: the
// agent in the words of `arbor list --json` (list_agent.go), never a
// message, a question or anything from a conversation. Names reach the
// program only inside that JSON, never as an argument or through a shell.

// hookInputVersion is the "version" of the hooks' JSON input. Fields and
// event words are only ever added within a version.
const hookInputVersion = 1

// hooksState is what the hooks remember.
type hooksState struct {
	Runner    *hooks.Runner    // nil means no hooks for this run (tests, arbor report)
	Now       func() time.Time // a field so tests can move the clock
	StartedAt time.Time
	// lock is hooks.lock while this window holds it (it runs the hooks).
	lock *workspace.Lock
	// Pending are the runs queued in this Update, started by FlushHooks.
	Pending []hookRun
	// Last is the last result of each event's hook, for Settings; Fails how
	// many runs of it failed in a row.
	Last  map[string]hooks.Result
	Fails map[string]int
	// shown is the hooks.json problems last shown, so each is shown once.
	shown string
}

// hookRun is one queued run, with the agent's name and project for the log.
type hookRun struct {
	Job     hooks.Job
	Name    string
	Project string // the agent's project id, "" when it has none
}

// HookDoneMsg is one hook run that ended (or was dropped).
type HookDoneMsg struct {
	Result  hooks.Result
	Name    string // the agent's name, for the log line
	Project string // the agent's project id: the log line is filed under it
}

// failsBeforeNotice is how many runs of one hook may fail in a row before the
// status bar says so.
const failsBeforeNotice = 3

// hookInput is the JSON object a hook reads on its standard input.
type hookInput struct {
	Version int        `json:"version"`
	Event   string     `json:"event"`
	At      string     `json:"at"`
	Agent   ListAgent  `json:"agent"`
	Worker  *hookAgent `json:"worker,omitempty"`
}

// hookAgent is the blocked worker: its name only.
type hookAgent struct {
	Name string `json:"name"`
}

// EnableHooks turns the event hooks on with this runner. Without it (tests,
// `arbor report`, `arbor list`) no hook ever runs.
func (m *State) EnableHooks(r *hooks.Runner) {
	m.hooks = hooksState{Runner: r, Now: time.Now, StartedAt: time.Now()}
}

// StopHooks stops every hook still running (its whole process group) and
// lets go of hooks.lock. Arbor calls it when it quits.
func (m *State) StopHooks() {
	h := &m.hooks
	if h.Runner != nil {
		h.Runner.Stop()
	}
	if h.lock != nil {
		h.lock.Release()
		h.lock = nil
	}
}

// hookWord is the hooks.json event word of an event kind, "" for a kind no
// hook is run for.
func hookWord(k common.EventKind) string {
	switch k {
	case common.EventNeedsYou:
		return workspace.HookNeedsYou
	case common.EventFinished, common.EventEnded:
		return workspace.HookFinished
	case common.EventBlocked:
		return workspace.HookBlocked
	case common.EventFailed:
		return workspace.HookFailed
	case common.EventQuiet, common.EventOther: // a guess, and nothing: not hook events in version 1
	}
	return ""
}

// hooksListener queues one run per event that passes the rules: hooks on for
// this run, past the quiet start, a usable hook for its word in hooks.json,
// this window holding hooks.lock, and the bell's own rules (heldBack).
func (m *State) hooksListener(events []common.AgentEvent) {
	h := &m.hooks
	if h.Runner == nil || len(events) == 0 || h.Now().Sub(h.StartedAt) < notifyQuiet {
		return
	}
	cfg := m.checkHooks()
	if !cfg.Any() {
		return
	}
	var wanted []common.AgentEvent
	for _, ev := range events {
		if word := hookWord(ev.Kind); word != "" && !ev.Moved && cfg.Has(word) {
			wanted = append(wanted, ev)
		}
	}
	if len(wanted) == 0 || !m.holdHooks() {
		return
	}
	m.reloadNotifyConfig() // the mutes as they are now
	own := m.ownSessionToSkip()
	agents := m.hookAgents()
	for _, ev := range wanted {
		if m.heldBack(ev, own) {
			continue
		}
		word := hookWord(ev.Kind)
		agent, project := agents(ev)
		in := hookInput{Version: hookInputVersion, Event: word, At: h.Now().UTC().Format(time.RFC3339), Agent: agent}
		if ev.Kind == common.EventBlocked {
			in.Worker = &hookAgent{Name: ev.Worker}
		}
		data, err := json.Marshal(in)
		if err != nil {
			continue
		}
		key := ev.Key
		if key == "" {
			key = "name:" + ev.Name
		}
		h.Pending = append(h.Pending, hookRun{Name: in.Agent.Name, Project: project,
			Job: hooks.Job{Event: word, Argv: cfg.Hooks[word], Input: append(data, '\n'), Key: word + " " + key + " " + ev.Worker}})
	}
}

// hookAgents returns the function that says an event's agent in the public
// words. The rows are laid out once, on the first call, as `arbor list`
// lays them out (listedRow); an agent no longer on the list (one whose
// session left it) gets the facts the event still has. The second answer is
// the project id the agent's row sits under ("" for none or not known).
func (m *State) hookAgents() func(common.AgentEvent) (ListAgent, string) {
	type listed struct {
		agent   ListAgent
		project string
	}
	var byKey map[string]listed
	return func(ev common.AgentEvent) (ListAgent, string) {
		if byKey == nil {
			byKey = map[string]listed{}
			rows := m.treeRows()
			names := projectNames(rows)
			f := m.readWhoFacts()
			rec := liveRecords{m: m, f: f}
			for _, r := range rows {
				if r.Worker || !isAgentRow(r) {
					continue
				}
				if _, seen := byKey[r.Key]; seen {
					continue
				}
				if a, ok := m.listedRow(rec, f, names, r).ListAgent(); ok {
					byKey[r.Key] = listed{agent: a, project: r.ProjectID}
				}
			}
		}
		if l, ok := byKey[ev.Key]; ok && ev.Key != "" {
			return l.agent, l.project
		}
		a := ListAgent{Name: ev.Name, Program: runtimeClaude, TmuxSession: ev.Tmux}
		switch k, _, ok := programs.OfKey(ev.Key); {
		case ok && !k.Known():
			a.Program = m.shownWordOf(ev.Key) // a record of a program Arbor does not know: never Claude's word
		case ok:
			a.Program = k.Runtime
		}
		switch hookWord(ev.Kind) {
		case workspace.HookFinished:
			a.State = ListFinished
		case workspace.HookFailed:
			a.State = ListFailed
		default:
			a.State, a.NeedsYou = ListNeedsYou, true
		}
		return a, ""
	}
}

// holdHooks reports whether this window runs the hooks, taking hooks.lock
// when no other window holds it.
func (m *State) holdHooks() bool {
	h := &m.hooks
	if h.lock != nil {
		return true
	}
	lock, ok, err := m.host.Workspace().HoldHooksLock()
	if err != nil {
		m.showHookProblems("hooks.lock can't be taken, so no hook runs: " + err.Error())
		return false
	}
	if ok {
		h.lock = lock
	}
	return ok
}

// checkHooks reads hooks.json and shows its problems once (an unknown event
// word, a refused file). The poll calls it too, so a problem shows without
// waiting for an event.
func (m *State) checkHooks() workspace.HookConfig {
	if m.hooks.Runner == nil {
		return workspace.HookConfig{}
	}
	cfg := m.host.Workspace().LoadHooks()
	m.showHookProblems(strings.Join(cfg.Problems, "; "))
	return cfg
}

// showHookProblems puts the hooks' problems in the status bar, once for each
// new set of them.
func (m *State) showHookProblems(text string) {
	if text == m.hooks.shown {
		return
	}
	m.hooks.shown = text
	if text != "" {
		m.host.SetNotice(common.CleanLine(text, 300) + " (Settings, Notifications)")
	}
}

// FlushHooks starts the queued runs, each on its own goroutine, and empties
// the queue. Update calls it after every message.
func (m *State) FlushHooks() tea.Cmd {
	h := &m.hooks
	if len(h.Pending) == 0 {
		return nil
	}
	var cmds []tea.Cmd
	for _, run := range h.Pending {
		cmds = append(cmds, runHook(h.Runner, run))
	}
	h.Pending = nil
	return tea.Batch(cmds...)
}

// runHook is a tea.Cmd that runs one hook to its end or its time limit.
func runHook(r *hooks.Runner, run hookRun) tea.Cmd {
	return func() tea.Msg {
		return HookDoneMsg{Result: r.Run(run.Job), Name: run.Name, Project: run.Project}
	}
}

// handleHookDone takes in how a run went: a failed or dropped run is one line
// in the daily log, and the third failure in a row of one hook is a notice.
func (m *State) handleHookDone(msg HookDoneMsg) {
	h := &m.hooks
	res := msg.Result
	if h.Last == nil {
		h.Last, h.Fails = map[string]hooks.Result{}, map[string]int{}
	}
	h.Last[res.Event] = res
	who := common.CleanLine(msg.Name, common.MaxTitleRunes)
	switch {
	case res.Dropped:
		_ = m.host.LogEventIn(msg.Project, "Hook "+res.Event+" for "+who+" not run: "+res.Why)
	case res.Err != nil:
		h.Fails[res.Event]++
		line := "Hook " + res.Event + " for " + who + " failed: " + res.Err.Error()
		if res.Output != "" {
			line += ": " + res.Output
		}
		_ = m.host.LogEventIn(msg.Project, line)
		if h.Fails[res.Event] == failsBeforeNotice {
			m.host.SetNotice("The " + res.Event + " hook failed 3 times in a row: see today's log")
		}
	default:
		h.Fails[res.Event] = 0
	}
}

// HookLastWords is the last result of each event's hook in words, for
// Settings: "ok at 14:03", "failed at 14:03: exit status 1", "not run at
// 14:03: ...". An event with no run yet has no entry.
func (m *State) HookLastWords() map[string]string {
	out := map[string]string{}
	for event, res := range m.hooks.Last {
		at := res.At.Format("15:04")
		switch {
		case res.Dropped:
			out[event] = "not run at " + at + ": " + res.Why
		case res.Err != nil:
			out[event] = "failed at " + at + ": " + res.Err.Error()
		default:
			out[event] = "ok at " + at
		}
	}
	return out
}

// shownWordOf is the cleaned saved word (programs.Shown) of the record whose
// row key is key, as list --json shows it; "unknown" when no record has it.
func (m *State) shownWordOf(key string) string {
	if m.host != nil {
		for _, p := range m.host.ProjectTrees() {
			for _, n := range ui.AllNodes(p.Tree) {
				if tracking.RecordKey(n) == key {
					return programs.Shown(n.AgentRuntime)
				}
			}
		}
	}
	return "unknown"
}
