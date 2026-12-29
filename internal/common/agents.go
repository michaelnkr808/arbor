package common

import (
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
)

// EventKind says what happened to an agent.
type EventKind int

const (
	EventOther    EventKind = iota // not about one agent's state (a worker waiting)
	EventNeedsYou                  // the agent started waiting for you
	EventFinished                  // it went from working to idle, or to done
	EventEnded                     // its session was stopped, or left the list
	EventQuiet                     // its screen stopped changing (agents_quiet.go)
	// EventBlocked is a lead's worker that reported BLOCKED: the lead is the
	// agent, and its bell is a needs-you one (the notifier treats the two
	// alike; the event hooks tell them apart).
	EventBlocked
	// EventFailed is an agent in tmux whose session ended with an error.
	EventFailed
)

// AgentEvent is one thing that happened to an agent. The notifications turn
// it into a bell; later listeners (see onAgentEvents) do their own thing.
type AgentEvent struct {
	Kind EventKind
	Text string // the whole notification text
	Name string // the agent's name, for mutes; "" for a worker
	Tmux string // the agent's tmux session, to skip the one Arbor is in
	// Key is the agent's row key in the Agents list ("claude:<id>",
	// "codex:<tmux name>"), for the event hooks' facts; "" when not known.
	Key string
	// Worker is the blocked worker's name, for EventBlocked only.
	Worker string
	Moved  bool
	Ended  time.Time
}

// AgentListener is a function that wants to know what happened to the agents.
type AgentListener func(events []AgentEvent)

// AgentSnap is what one poll saw of one session.
type AgentSnap struct {
	Name  string
	Tmux  string // hosting tmux session, "" when not in tmux
	State claudecode.State
	// Codex is true for an agent of any program but Claude Code. Its state
	// (working, idle, needs you) is worked out from its screen, or reported by
	// the agent itself (Told), and it has no "done": it finishes when it goes
	// from working to idle, or when its session ends.
	Codex    bool
	Failed   bool
	Question string
	Waiting  string
	Another  bool
	Unread   bool
	Told     bool
	Looked   time.Time
	Ends     []TurnEnd
	Heard    time.Time
	Unseen   time.Time
}

type TurnEnd struct {
	At          time.Time
	Failed      bool
	Stopped     bool
	HelperWorks bool
}

// AgentSet maps a session id to what was seen of it.
type AgentSet map[string]AgentSnap
