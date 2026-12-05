package common

import (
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
)

// AgentEvent is one thing that happened to an agent. The notifications turn
// it into a bell; later listeners (see onAgentEvents) do their own thing.
type AgentEvent struct {
	Kind EventKind
	Text string // the whole notification text
	Name string // the agent's name, for mutes; "" for a worker
	Tmux string // the agent's tmux session, to skip the one Arbor is in
}

// AgentListener is a function that wants to know what happened to the agents.
type AgentListener func(events []AgentEvent)

// AgentSnap is what one poll saw of one session.
type AgentSnap struct {
	Name  string
	Tmux  string // hosting tmux session, "" when not in tmux
	State claudecode.State
	// Codex is true for a Codex agent. Its state is worked out from its
	// screen (working, idle, needs you) and it has no "done": it finishes
	// when it goes from working to idle, or when its session ends.
	Codex bool
}

// AgentSet maps a session id to what was seen of it.
type AgentSet map[string]AgentSnap
