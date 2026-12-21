// Package autopilot hands one Claude agent the open project (or a goal) for
// the night and keeps it going while the owner is away.
//
// The idea in plain words: before bed the owner types :autopilot. Arbor types
// an ownership brief into one agent's pane: the owner is away until a time,
// you own this goal, decide things yourself, write each decision down, never
// merge or push to main. Then, on every agents poll, Arbor looks at that one
// agent. When it sits idle at its input line (it asked a question, or stopped
// short), Arbor types a short nudge: decide it yourself, log it, keep going.
// Nudges are spaced out and capped. At the stop time, at the weekly usage hard
// stop, or on ":autopilot off", Arbor types one wrap-up message (commit the
// work in progress, write the morning summary) and stops; at the hard stop it
// also pauses the agent (its conversation is kept, so w resumes it). Arbor never stops or restarts
// the agent for being idle and never types into any other agent.
//
// The state lives in one file under Arbor's home (autopilot.json), so it
// survives closing Arbor. Two locks next to it keep Arbor windows apart: the
// change lock (autopilot.lock) is held for one read, change and write; the
// runner lock (autopilot-runner.lock) is held by the one window that watches
// and nudges, so two windows never nudge the same agent.
//
// Nothing here draws or talks to tmux itself: the panes, the typing, the pause
// and the usage figures come in through Deps, so every rule can be tested.
package autopilot

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/michaelnkr808/arbor/internal/programs"
)

// The rules' defaults.
const (
	// IdleFor is how long the agent must sit idle at its input line before a
	// nudge (a short pause between two steps is not "waiting").
	IdleFor = 3 * time.Minute
	// NudgeEvery is the least time between two nudges.
	NudgeEvery = 10 * time.Minute
	// PRCheckEvery is the least time between two looks at the run's pull
	// requests while it goes (there is one more when it ends).
	PRCheckEvery = 30 * time.Minute
	// NudgeCap is the most nudges in one autopilot run (one night).
	NudgeCap = 12
	// RetryAfter is how long Arbor waits after a message could not be typed
	// (the agent was busy or showed a question) before it tries again.
	RetryAfter = time.Minute
	// WrapWait is, after a stop, how long Arbor keeps trying to type the
	// wrap-up message, and at the hard stop how long the agent gets to finish
	// its wrap-up before the pause.
	WrapWait = 10 * time.Minute
	// BusyWait is how long the brief and the wrap-up wait for a command the
	// agent runs in the background (a dev server never ends) before they go
	// in anyway, once the agent sits idle at an empty input line.
	BusyWait = 10 * time.Minute
	// PauseTries is how many rounds a failed pause is tried before Arbor gives
	// up and says so.
	PauseTries = 3
	// MaxGoal is the longest goal text, in characters (the brief must stay
	// within tmuxdesk.MaxReplyRunes).
	MaxGoal = 300
	// DoneMarker is the line the agent ends its message with when the goal is
	// finished, or nothing more can be done without the owner. Arbor stops
	// nudging once it reads it.
	DoneMarker = "AUTOPILOT DONE"
	// LogDir is the folder, inside the agent's own working folder, the
	// decisions log goes in. The agent writes it (Arbor never does); inside
	// its folder it needs no permission prompt in auto or accept-edits mode.
	// The brief has the agent list it in the repository's local exclude file
	// first, so it is never committed.
	LogDir = ".arbor-autopilot"
)

// Phase is where an autopilot run is.
type Phase string

const (
	// PhaseNone is no autopilot (no file, or a zero state).
	PhaseNone Phase = ""
	// PhaseBriefing: started; the brief waits for the agent's input line.
	PhaseBriefing Phase = "briefing"
	// PhaseOn: the agent has its brief; Arbor watches and nudges.
	PhaseOn Phase = "on"
	// PhaseStopping: a stop was decided; the wrap-up (and at the hard stop
	// the pause) is still to do. No more nudges.
	PhaseStopping Phase = "stopping"
	// PhaseEnded: over; the file stays for the panel and the morning.
	PhaseEnded Phase = "ended"
)

// Target is the agent the autopilot owns: exactly this tmux pane, running
// exactly this process. Nothing else is ever typed into or paused.
type Target struct {
	Name      string `json:"name"`       // as the list shows it
	Session   string `json:"session"`    // its tmux session
	Pane      string `json:"pane"`       // its tmux pane id ("%12")
	PanePID   int    `json:"pane_pid"`   // the pane's first process, as tmux said at the start
	ClaudePID int    `json:"claude_pid"` // the Claude process in the pane at the start
	SessionID string `json:"session_id"` // the conversation id (claude --resume)
	Cwd       string `json:"cwd"`        // the folder it works in
	ProjectID string `json:"project_id"` // the project it is listed in
	// Outside is set on an agent Arbor did not start (found running in
	// tmux): it is briefed and nudged like any other, but never paused.
	Outside bool   `json:"outside,omitempty"`
	Runtime string `json:"runtime,omitempty"`
}

type Spend struct {
	At      time.Time `json:"at"`
	Dollars float64   `json:"dollars"`
}

const SpendWindow = 24 * time.Hour

func SpentSince(log []Spend, now time.Time) float64 {
	total := 0.0
	for _, e := range log {
		if now.Sub(e.At) < SpendWindow && !e.At.After(now.Add(time.Minute)) {
			total += e.Dollars
		}
	}
	return total
}

func recentSpends(log []Spend, now time.Time) []Spend {
	var keep []Spend
	for _, e := range log {
		if now.Sub(e.At) < SpendWindow && !e.At.After(now.Add(time.Minute)) {
			keep = append(keep, e)
		}
	}
	return keep
}

func (t Target) Kind() programs.Kind {
	return programs.ByRuntime(t.Runtime)
}

// State is one autopilot run, as saved in autopilot.json.
type State struct {
	Run       string    `json:"run"` // this run's id; a new :autopilot is a new run
	Phase     Phase     `json:"phase"`
	Target    Target    `json:"target"`
	ProjectID string    `json:"project_id"`
	Project   string    `json:"project"`        // the open project's name
	Goal      string    `json:"goal,omitempty"` // "" is the project's current work
	Until     time.Time `json:"until,omitempty"`
	Log       string    `json:"log"` // the decisions log the agent writes
	Started   time.Time `json:"started"`
	Briefed   time.Time `json:"briefed,omitempty"`
	// LastAtBrief is a hash of the agent's last message when the brief was
	// typed, so an old "AUTOPILOT DONE" from before it is not taken as new.
	LastAtBrief string    `json:"last_at_brief,omitempty"`
	Nudges      int       `json:"nudges"`
	LastNudge   time.Time `json:"last_nudge,omitempty"`
	CapSaid     bool      `json:"cap_said,omitempty"`
	// The stop.
	StopWhy    string             `json:"stop_why,omitempty"`
	StopAt     time.Time          `json:"stop_at,omitempty"`
	Pause      bool               `json:"pause,omitempty"`    // the usage hard stop: pause after the wrap-up
	PauseAt    time.Time          `json:"pause_at,omitempty"` // when the pause became due
	WrapSent   time.Time          `json:"wrap_sent,omitempty"`
	Ended      time.Time          `json:"ended,omitempty"`
	EndWhy     string             `json:"end_why,omitempty"`
	Resume     string             `json:"resume,omitempty"` // the conversation a paused agent resumes
	SpendLog   []Spend            `json:"spend_log,omitempty"`
	SpendSeen  map[string]float64 `json:"spend_seen,omitempty"`
	SpendBased bool               `json:"spend_based,omitempty"`
}

// Active reports whether the run still needs watching.
func (s State) Active() bool {
	switch s.Phase {
	case PhaseBriefing, PhaseOn, PhaseStopping:
		return true
	case PhaseNone, PhaseEnded:
		return false
	}
	return false
}

// GoalText is the goal in words: the owner's text, or the project's current
// work.
func (s State) GoalText() string {
	if s.Goal != "" {
		return s.Goal
	}
	return "the current work of the project " + s.Project + ": what you were working on and its next steps"
}

// UntilText is the stop time in words, "" when there is none.
func (s State) UntilText() string {
	if s.Until.IsZero() {
		return ""
	}
	return s.Until.Local().Format("Mon 15:04")
}

// LogPath is where the agent writes its decisions: a dated file in LogDir
// inside its own folder. "" when the folder is not known.
func LogPath(cwd string, at time.Time) string {
	if cwd == "" || !filepath.IsAbs(cwd) {
		return ""
	}
	return filepath.Join(cwd, LogDir, at.Local().Format("2006-01-02")+"-decisions.md")
}

// ---- what Arbor types ----

// Brief is the ownership brief typed into the agent once, at the start.
func Brief(s State) string {
	away := "The owner is away and will not answer questions."
	if t := s.UntilText(); t != "" {
		away = "The owner is away until " + t + " and will not answer questions."
	}
	return "[Autopilot, typed by Arbor for the owner] " + away +
		" You own this goal: " + s.GoalText() + "." +
		" Make every decision yourself with your best judgment; never stop to wait for an answer." +
		" Before you write anything, add the line " + LogDir + "/ to the file that git rev-parse --git-path info/exclude names (local, never committed); then write each real decision and its reason to the decisions log " + s.Log + " (never commit or push it)." +
		" For each pull request you open, write one line to the decisions log that starts with PR: and the pull request's full address (PR: https://github.com/OWNER/REPO/pull/N); Arbor reviews only the pull requests named that way." +
		" You may commit to your own branches and open pull requests, but never merge, never force-push, never push to main or master, never delete data, and do nothing outward-facing beyond opening a pull request." +
		" Stay inside the goal." +
		" When the goal is finished, or nothing more can be done without the owner, write a short morning summary at the end of the log (what got done, the pull requests, what you decided, what is left or blocked), then end your message with a line that says only " + DoneMarker + "." +
		" If you sit idle Arbor will nudge you, and at the stop time it sends one wrap-up message."
}

// Nudge is the short message typed when the agent sits idle.
func Nudge(s State) string {
	return "[Autopilot, typed by Arbor] The owner is still away and will not answer." +
		" Don't wait: decide it yourself with your best judgment, write the decision and why in " + s.Log + ", and keep going on the goal." +
		" If the goal is finished or nothing more can be done, write the morning summary in the log and end with a line that says only " + DoneMarker + "."
}

// WrapUp is the one message typed when the run stops.
func WrapUp(s State) string {
	text := "[Autopilot, typed by Arbor] Time to stop: " + s.StopWhy + ". Start nothing new." +
		" Commit your work in progress to its branch (never main or master, never force, and never the decisions log), write the morning summary at the end of " + s.Log +
		" (what got done, the pull requests, what you decided, what is left), then end your message with a line that says only " + DoneMarker + "."
	if s.Pause {
		switch k := s.Target.Kind(); {
		case k.IsCodex():
			text += " Codex's weekly usage is nearly used up, so Arbor pauses you when you finish this message; the owner resumes you later."
		case k.IsOpenCode():
			text += " Tonight's OpenCode spending cap is reached, so Arbor pauses you when you finish this message; the owner resumes you later."
		default:
			text += " The week's usage is nearly used up, so Arbor pauses you when you finish this message; the owner resumes you later."
		}
	}
	return text
}

// SaidDone reports whether a message has a line that says only DoneMarker
// (markdown marks and a final full stop around it are allowed).
func SaidDone(last string) bool {
	for _, line := range strings.Split(last, "\n") {
		if strings.Trim(strings.TrimSpace(line), "*_`#.! ") == DoneMarker {
			return true
		}
	}
	return false
}

// Fingerprint is a short hash of a message, to tell a new one from an old one.
func Fingerprint(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:8])
}

// ---- the command's words ----

// ErrNoTime means a word looked like a time but is not one.
var ErrNoTime = errors.New("not a time")

var ErrMaybeSent = errors.New("the typing failed after the paste, so the message may have been sent")

var (
	clock12   = regexp.MustCompile(`^(\d{1,2})(?::(\d{2}))?(am|pm)$`)
	clock24   = regexp.MustCompile(`^(\d{1,2}):(\d{2})$`)
	bareClock = regexp.MustCompile(`^\d{1,2}(:\d{2})?$`)
)

// ParseStop reads one word as a clock time ("8am", "7:30pm", "08:00",
// "23:15") and gives the next time the clock shows it after now. ok is false
// for a word that is not a clock time at all; err is set for one that looks
// like a time but can't be ("13pm", "25:00").
func ParseStop(word string, now time.Time) (at time.Time, ok bool, err error) {
	w := strings.ToLower(strings.TrimSpace(word))
	var hour, minute int
	if m := clock12.FindStringSubmatch(w); m != nil {
		hour, _ = strconv.Atoi(m[1])
		if m[2] != "" {
			minute, _ = strconv.Atoi(m[2])
		}
		if hour < 1 || hour > 12 || minute > 59 {
			return time.Time{}, true, fmt.Errorf("%w: %s", ErrNoTime, word)
		}
		hour %= 12
		if m[3] == "pm" {
			hour += 12
		}
	} else if m := clock24.FindStringSubmatch(w); m != nil {
		hour, _ = strconv.Atoi(m[1])
		minute, _ = strconv.Atoi(m[2])
		if hour > 23 || minute > 59 {
			return time.Time{}, true, fmt.Errorf("%w: %s", ErrNoTime, word)
		}
	} else {
		return time.Time{}, false, nil
	}
	at = time.Date(now.Year(), now.Month(), now.Day(), hour, minute, 0, 0, now.Location())
	if !at.After(now) {
		at = time.Date(now.Year(), now.Month(), now.Day()+1, hour, minute, 0, 0, now.Location())
	}
	return at, true, nil
}

// ParseArgs reads what follows ":autopilot": an optional stop time first,
// then an optional goal. The goal is made one clean line of at most MaxGoal
// characters.
func ParseArgs(arg string, now time.Time) (until time.Time, goal string, err error) {
	arg = strings.TrimSpace(arg)
	first, rest, _ := strings.Cut(arg, " ")
	// "8 am", "7:30 PM": the clock and its am or pm as two words.
	if bareClock.MatchString(first) {
		if next, after, _ := strings.Cut(strings.TrimSpace(rest), " "); strings.EqualFold(next, "am") || strings.EqualFold(next, "pm") {
			first, rest = first+next, after
		}
	}
	if at, ok, err := ParseStop(first, now); err != nil {
		return time.Time{}, "", err
	} else if ok {
		until, arg = at, rest
	}
	return until, cleanGoal(arg), nil
}

// cleanGoal makes the goal one line without control characters, at most
// MaxGoal characters.
func cleanGoal(text string) string {
	var b strings.Builder
	space := true
	n := 0
	for _, r := range text {
		if unicode.IsSpace(r) {
			r = ' '
		}
		if !unicode.IsPrint(r) && r != ' ' {
			continue
		}
		if r == ' ' {
			if space {
				continue
			}
			space = true
		} else {
			space = false
		}
		if n >= MaxGoal {
			break
		}
		b.WriteRune(r)
		n++
	}
	return strings.TrimRight(b.String(), " ")
}
