package llm

import (
	"encoding/json"
	"time"
)

// Role says who wrote a message.
type Role string

// The two roles a conversation can hold. System text is not a role here;
// it is passed separately in Request.System.
const (
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
)

// BlockKind says what a Block holds.
type BlockKind string

// The kinds of content block a message can contain.
const (
	BlockText       BlockKind = "text"
	BlockToolUse    BlockKind = "tool_use"
	BlockToolResult BlockKind = "tool_result"
	// BlockReasoning is the model's hidden reasoning, in a provider-neutral
	// wrapper (see Reasoning and the package doc). It is kept only in memory
	// and never saved.
	BlockReasoning BlockKind = "reasoning"
)

// Block is one piece of a message. Only the fields that match Kind are used.
type Block struct {
	Kind BlockKind
	// Text is used by BlockText, and holds the result text for BlockToolResult.
	Text string
	// ToolID links a tool_use to its tool_result (used by both kinds).
	ToolID string
	// ToolName and Input are used by BlockToolUse. Input is raw JSON.
	ToolName string
	Input    json.RawMessage
	// IsError marks a BlockToolResult that reports a failure.
	IsError bool
	// Reasoning is used by BlockReasoning.
	Reasoning *Reasoning
}

// Reasoning is an opaque, provider-owned reasoning record. Only the translator
// named in Provider knows what Data contains; everyone else just stores it and
// hands it back unchanged.
type Reasoning struct {
	// Provider is the Name() of the translator that produced this record.
	// Any other translator ignores (drops) it.
	Provider string
	// Data is that translator's own JSON encoding of the record.
	Data json.RawMessage
}

// Message is one turn in a conversation: a role and one or more blocks.
type Message struct {
	Role   Role
	Blocks []Block
}

// Conversation is the ordered list of messages sent to the model.
type Conversation []Message

// Turn is a plain text message as Arbor stores it. Role is "user",
// "assistant" or "system".
type Turn struct {
	Role string
	Text string
}

// noteRole is the Turn role for Arbor's own notes to the model.
const noteRole = "system"

// notePrefix marks an Arbor system note once it is sent as user text.
const notePrefix = "[Arbor note] "

// FromHistory converts plain history into a Conversation. System notes become
// user text prefixed "[Arbor note]", and consecutive turns with the same role
// are merged into one message (providers want roles to alternate).
func FromHistory(turns []Turn) Conversation {
	var conv Conversation
	for _, t := range turns {
		role := RoleUser
		text := t.Text
		switch t.Role {
		case noteRole:
			text = notePrefix + text
		case string(RoleAssistant):
			role = RoleAssistant
		}
		conv = conv.appendBlocks(role, Block{Kind: BlockText, Text: text})
	}
	return conv
}

// appendBlocks adds blocks to the last message if it has the same role,
// otherwise starts a new message. It returns the updated conversation.
func (c Conversation) appendBlocks(role Role, blocks ...Block) Conversation {
	// Copy before appending: the receiver (and anything sharing its backing
	// arrays) must stay untouched, so two branches off one conversation
	// cannot overwrite each other.
	n := len(c)
	out := make(Conversation, n, n+1)
	copy(out, c)
	if n > 0 && out[n-1].Role == role {
		merged := make([]Block, 0, len(out[n-1].Blocks)+len(blocks))
		merged = append(merged, out[n-1].Blocks...)
		out[n-1].Blocks = append(merged, blocks...)
		return out
	}
	return append(out, Message{Role: role, Blocks: append([]Block(nil), blocks...)})
}

// AddUserText returns the conversation with a user text turn added.
func (c Conversation) AddUserText(text string) Conversation {
	return c.appendBlocks(RoleUser, Block{Kind: BlockText, Text: text})
}

// AddAssistantText returns the conversation with an assistant text turn added.
func (c Conversation) AddAssistantText(text string) Conversation {
	return c.appendBlocks(RoleAssistant, Block{Kind: BlockText, Text: text})
}

// ToolResult is the outcome of one tool call, as a provider that runs tools
// itself reports it (see EventToolResult).
type ToolResult struct {
	ToolID  string
	Content string
	IsError bool
}

// ToolUse is a finished tool call from the model.
type ToolUse struct {
	ID    string
	Name  string
	Input json.RawMessage
}

// StopReason is why a reply ended, in terms every provider can produce.
type StopReason string

// The neutral stop reasons. Each translator maps its provider's own values
// onto these four; the raw value goes in Event.RawStopReason.
const (
	// StopFinished: the model finished its reply normally.
	StopFinished StopReason = "finished"
	// StopToolUse: the model stopped because it wants its tool calls run.
	StopToolUse StopReason = "wants_tool"
	// StopMaxTokens: the reply was cut off for lack of room (token limit).
	StopMaxTokens StopReason = "max_tokens"
	// StopOther: anything else (refusal, pause, safety stop, unknown).
	StopOther StopReason = "other"
)

// Usage counts tokens for one request.
type Usage struct {
	InputTokens  int64
	OutputTokens int64
}

// Request is everything needed for one streamed model call.
type Request struct {
	// System is the system prompt.
	System       string
	Conversation Conversation

	// The three fields below are for providers that keep the conversation
	// themselves (Claude Code stores the history and Arbor only holds an
	// opaque session id).

	// Session is an opaque session id from an earlier Event.Session. When set,
	// the provider resumes that session and sends only the newest user
	// message, not the whole Conversation.
	Session string
	// ForkFrom is a session to branch from on a new node's first turn: the
	// provider continues a copy of it and the original stays untouched. It is
	// ignored when Session is set.
	ForkFrom string
	// OneShot asks for a single call that leaves no session behind (a fold or
	// a worker reply). The whole Conversation is flattened into the prompt.
	OneShot bool
	// ChildEnv asks a provider that starts a program to give it the child-session
	// environment (keys.ChildEnviron): the key variables are stripped as always,
	// and so are the variables that tie a program to another Claude Code or Codex
	// session. An agent fold sets it, because it forks an agent's session.
	ChildEnv bool
	// CodeMode is the agent's own CLAUDE_CODE_EXPERIMENTAL_CODE_MODE value,
	// from the environment settings it was started with (its extra flags),
	// "" when it has none. A Claude Code fork of its session uses it over
	// Arbor's environment and the owner's settings.
	CodeMode string
	// Dir is the folder a forked Codex thread should run in (codex exec -C, which
	// must come before "fork"), so the new thread is not recorded under Arbor's
	// own folder. Only the Codex translator reads it, and only for a fork.
	Dir      string
	Progress func(string)
}

// MCPServerName is the name of an MCP server Arbor once started for Claude
// Code. A tool of that server shows up as "mcp__arbor__<tool>", and the
// claudecode parser takes the prefix off.
const MCPServerName = "arbor"

// EventKind says which field of an Event is meaningful.
type EventKind int

// The kinds of Event a stream produces.
const (
	// EventText carries a piece of reply text in Event.Text.
	EventText EventKind = iota
	// EventToolUse carries a finished tool call in Event.ToolUse. A translator
	// only emits it when the reply ends with StopToolUse (see Provider.Stream).
	EventToolUse
	// EventDone is the last normal event: Event.Usage, Event.StopReason and
	// Event.Message (the whole assistant reply, blocks in original order).
	EventDone
	// EventError is the last event on failure: Event.Err.
	EventError
	// EventUsage reports how much of a subscription usage window is used, in
	// Event.Window. Only providers that run on a subscription send it.
	EventUsage
	// EventThinking means "the model is thinking" and carries no text. Some
	// providers (claudecode) hide the reasoning text, so the UI can only show
	// an indicator. It may arrive several times in one reply.
	EventThinking
	// EventToolResult is informational and only sent by providers that run
	// tools themselves (claudecode): the tool call reported by an earlier
	// EventToolUse has finished. Event.ToolResult holds its ID, the start of
	// its text and whether it was an error. Nothing needs to be done with it.
	EventToolResult
)

// UsageWindow is how much of one subscription usage window (for example the
// weekly one) has been used.
type UsageWindow struct {
	// Key is the provider's own name for the window ("five_hour",
	// "seven_day"). Arbor keeps one figure per Key.
	Key string
	// Label names the window in words for display: "week", "5 hours".
	Label string
	// Used is the fraction used so far, 0 to 1 (0.25 means a quarter).
	Used float64
	// ResetsAt is when the window resets. Zero if the provider did not say.
	ResetsAt time.Time
	// SeenAt is when Arbor saw the figure. Arbor sets it (a provider's event
	// does not carry it); it is how old the figure is.
	SeenAt time.Time
}

// Event is one item delivered on the channel returned by Stream.
type Event struct {
	Kind    EventKind
	Text    string
	ToolUse ToolUse
	Usage   Usage
	// StopReason is the neutral reason the reply ended (set on EventDone).
	StopReason StopReason
	// RawStopReason is the provider's own string, for display and debugging
	// only. Never branch on it.
	RawStopReason string
	// Message is set on EventDone: the full assistant content, including any
	// reasoning blocks. Never save reasoning blocks to disk.
	Message Message
	// Session is set on EventDone by providers that keep the conversation
	// themselves: the session id to pass as Request.Session next turn. It is
	// empty for a one-shot request.
	Session string
	// Window is set on EventUsage.
	Window UsageWindow
	// ToolResult is set on EventToolResult.
	ToolResult ToolResult
	Err        error
}
