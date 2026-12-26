package claudecode

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"time"
)

// State is what a session is doing, in Arbor's own neutral words.
type State string

// The states a session can be in.
const (
	StateWorking  State = "working"   // busy with a turn
	StateNeedsYou State = "needs-you" // waiting for the user; see Session.Reason
	StateIdle     State = "idle"      // alive, waiting for the next message
	StateDone     State = "done"      // finished its work
	StateFailed   State = "failed"    // ended with an error
	StateStopped  State = "stopped"   // stopped by the user
	StateUnknown  State = "unknown"   // claude reported something we do not know
)

// SessionKind is how a Claude Code session was started. Claude may report
// kinds newer than these, so it is an open set: unknown ones are kept as
// they came.
type SessionKind string

// kindBackground is what claude calls a session it runs in the background.
// List leaves those out; ListWithBackground gives them apart.
const kindBackground = "background"

// The kinds Arbor knows.
const (
	KindInteractive SessionKind = "interactive"
)

// Session is one Claude Code session as shown by "claude agents".
type Session struct {
	ID         string      // short id, the one stop / rm / logs / attach take
	SessionID  string      // the long conversation id
	Name       string      // the name given with --name, may be empty
	Cwd        string      // folder the session runs in
	Kind       SessionKind // KindInteractive, or anything newer
	Started    time.Time   // zero if claude did not say
	State      State
	Reason     string // only for StateNeedsYou: why, in words
	PID        int    // 0 when the session has no live process
	NameByUser bool   // Name was given by the owner (/rename or --name), not an automatic title; known only from the session card
	Parked     Parked
	AlsoRuns   string
}

// worktreeMarker is the folder Claude Code puts session worktrees under.
var worktreeMarker = filepath.Join(".claude", "worktrees")

// WorktreeDir returns the session's worktree folder, given the name that was
// passed to Start as Worktree. While a session is alive its Cwd already is
// the worktree, so Cwd is returned when it ends in .claude/worktrees/<name>.
// Otherwise (a stopped session reports the repository root) the worktree is
// <Cwd>/.claude/worktrees/<name>. The check is on the end of the path because
// the project folder may itself live inside a .claude/worktrees folder.
func (s Session) WorktreeDir(worktreeName string) string {
	if worktreeName == "" || s.Cwd == "" {
		return ""
	}
	cwd := filepath.Clean(s.Cwd)
	tail := string(filepath.Separator) + filepath.Join(worktreeMarker, worktreeName)
	if strings.HasSuffix(cwd, tail) {
		return cwd
	}
	return filepath.Join(cwd, worktreeMarker, worktreeName)
}

// parseSessions reads the JSON array printed by "claude agents --json".
// It is lenient: unknown fields are ignored, wrong types make a field empty,
// and an entry that is not an object is skipped. Only a reply that is not a
// JSON array at all is an error.
func parseSessions(data string) ([]Session, error) {
	sessions, _, err := parseListed(data)
	return sessions, err
}

func parseListed(data string) (sessions, background []Session, err error) {
	// A Decoder reads the first JSON value and ignores any text after it.
	var entries []json.RawMessage
	if err := json.NewDecoder(strings.NewReader(data)).Decode(&entries); err != nil {
		return nil, nil, fmt.Errorf("claude agents did not print a JSON list: %w", err)
	}
	for _, raw := range entries {
		var fields map[string]any
		if json.Unmarshal(raw, &fields) != nil || fields == nil {
			continue // not an object, or a JSON null
		}
		if textField(fields, "kind") == kindBackground {
			b := sessionFromFields(fields)
			b.State, b.Reason = backgroundState(textField(fields, "state"), textField(fields, "status"), textField(fields, "waitingFor"))
			background = append(background, b)
			continue
		}
		sessions = append(sessions, sessionFromFields(fields))
	}
	return sessions, background, nil
}

// sessionFromFields builds a Session from one decoded JSON object.
func sessionFromFields(f map[string]any) Session {
	s := Session{
		ID:        cleanLine(textField(f, "id")),
		SessionID: cleanLine(textField(f, "sessionId")),
		Name:      cleanLine(textField(f, "name")),
		Cwd:       cleanLine(textField(f, "cwd")),
		Kind:      SessionKind(cleanLine(textField(f, "kind"))),
		PID:       int(numberField(f, "pid")),
	}
	if ms := numberField(f, "startedAt"); ms > 0 {
		s.Started = time.UnixMilli(int64(ms))
	}
	s.State, s.Reason = neutralState(textField(f, "state"), textField(f, "status"), textField(f, "waitingFor"))
	return s
}

// textField returns f[key] if it is a string, otherwise "".
func textField(f map[string]any, key string) string {
	s, _ := f[key].(string) // the comma-ok form gives "" when the type is wrong
	return s
}

// numberField returns f[key] if it is a number, otherwise 0. JSON numbers
// decode into float64.
func numberField(f map[string]any, key string) float64 {
	n, _ := f[key].(float64)
	return n
}

// cleanLine removes control characters so a name or folder is safe to draw.
func cleanLine(s string) string {
	return strings.TrimSpace(strings.ReplaceAll(stripEscapes(s), "\n", " "))
}

// neutralState turns Claude's state / status / waitingFor words into a State
// and, for StateNeedsYou, a reason. Observed combinations are listed in the
// package doc; anything else falls back on status.
func neutralState(state, status, waitingFor string) (State, string) {
	switch state {
	case "blocked":
		return StateNeedsYou, reasonInWords(waitingFor)
	case "done":
		return StateDone, ""
	case "failed":
		return StateFailed, ""
	case "stopped":
		return StateStopped, ""
	}
	// "working", an empty state or a state we have never seen: status decides.
	switch status {
	case "waiting":
		return StateNeedsYou, reasonInWords(waitingFor)
	case "idle":
		return StateIdle, ""
	case "busy":
		return StateWorking, ""
	}
	if state == "working" {
		return StateWorking, ""
	}
	return StateUnknown, ""
}

func OnlyWaits(reason string) bool {
	switch reason {
	case "", "needs you", reasonInWords("permission prompt"), reasonInWords("input needed"), reasonInWords("dialog open"):
		return true
	}
	return false
}

// reasonInWords says why a session needs the user.
func reasonInWords(waitingFor string) string {
	switch cleanLine(waitingFor) {
	case "":
		return "needs you"
	case "permission prompt":
		return "waiting for your permission"
	case "input needed":
		return "waiting for your answer"
	case "sandbox request":
		return "asking to leave its sandbox"
	case "worker request":
		return "a helper agent is asking"
	case "dialog open":
		return "a dialog is open"
	default:
		return "waiting: " + cleanLine(waitingFor) // an unknown reason, shown as given
	}
}
