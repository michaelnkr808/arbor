// Package machines is how one Arbor shows the agents of an Arbor on another
// computer. This file is the wire format between them.
//
// The idea in plain words: on the other computer, `arbor report` runs the
// same Agents poll the TUI runs and prints the list it found as one JSON line,
// again and again. The laptop reads those lines over SSH and draws the rows in
// its own list. Each line is a whole snapshot (never a change against the last
// one), so a line that is lost costs nothing, and a line that keeps coming is
// also the sign that the other side is alive.
//
// One line looks like this (made shorter):
//
//	{"arbor_report":1,"host":"studio","time":"2026-11-18T09:30:00Z","rows":[
//	  {"id":"head:","project":"Personal","heading":true,"header":true,"name":"This project: Personal",...},
//	  {"id":"claude:a1b2","project":"Personal","pane":"%12","runtime":"claude","name":"planner","state":"working",...}]}
//
// This is a contract between two versions of Arbor that may differ: a field is
// never renamed, removed or given a new meaning without bumping Version. A new
// field may be added without a bump, because Decode ignores fields it does not
// know: a newer Arbor on one side still works with an older one on the other
// (the older one just does not show what is new). Everything else Decode
// checks strictly (the version, the limits, the text, the pane ids), because
// what it accepts is drawn on the laptop's screen and its pane ids are handed
// to tmux there.
package machines

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Version is the version of the wire format this Arbor writes and reads.
const Version = 1

// Limits that Decode enforces (and Encode, so a report never prints a line
// the other side would refuse).
const (
	// MaxLine is the most bytes one line may hold, the newline left out.
	MaxLine = 4 << 20
	// MaxRows is the most rows one snapshot may hold.
	MaxRows = 2000
	// MaxString is the most bytes any one text field may hold.
	MaxString = 1024
	// MaxHost is the most bytes the host name may hold.
	MaxHost = 255
)

// paneRE is what a tmux pane id looks like: "%" and a number.
var paneRE = regexp.MustCompile(`^%[0-9]+$`)

// ValidPane reports whether s is a tmux pane id such as "%12".
func ValidPane(s string) bool { return paneRE.MatchString(s) }

// Snapshot is one line of `arbor report`: the whole Agents list of one
// computer at one moment.
type Snapshot struct {
	// Version is the wire format version; always Version when written. Its
	// name on the wire also says what the line is.
	Version int `json:"arbor_report"`
	// Host is the name of the computer the report ran on (os.Hostname).
	Host string `json:"host"`
	// Time is when the poll behind this snapshot finished, on that computer's
	// clock.
	Time time.Time `json:"time"`
	// Rows is the list in the order the Agents view draws it, project heading
	// rows included, with every project and every lead's workers open.
	Rows []Row `json:"rows"`

	AllPanes bool `json:"all_panes,omitempty"`
}

// Row is one row of the list: the display fields of the Agents view's row
// (ui.AgentRow), what identifies it, and the tmux pane that opens it.
type Row struct {
	// ID identifies the row from one snapshot to the next and is unique within
	// a snapshot: "claude:<session id>", "codex:<tmux session>",
	// "head:<project id>" for a heading, and so on. Treat it as opaque.
	ID string `json:"id"`
	// Ident is the agent's identity when ID is not stable enough to keep
	// things by: an agent that computer's Arbor did not start changes its ID
	// with /clear and /resume, and Ident stays (its process there). "" means
	// ID is stable. The viewer keeps the agent's label by it. Opaque, and not
	// unique (a row of no agent has none). Added after version 1 went out: an
	// older Arbor sends none, and the viewer then keeps the label by ID.
	Ident string `json:"ident,omitempty"`
	// Project is the name of the project the row is listed under ("Other" for
	// agents in no project, "Recent" for today's finished agents). A heading
	// carries its own project's name.
	Project string `json:"project"`
	// Runtime is the program behind the agent, by its runtime word in the
	// programs table ("claude", "codex", "opencode"), or "" (an Arbor node, a
	// heading).
	Runtime string `json:"runtime"`
	// Heading is true on a project's heading row (and on the Recent heading).
	Heading bool `json:"heading"`
	// CrewWorker is true on a row that stands for a lead's worker (a worker,
	// or the lead's "N workers" and "N finished" lines). Its Pane is its lead's.
	CrewWorker bool `json:"crew_worker"`
	// Outside is true on a session Arbor did not start (found running in tmux,
	// or in one of the owner's own terminals).
	Outside bool `json:"outside"`
	// Pane is the tmux pane to open for this row on that computer ("%12"): the
	// agent's own pane, its lead's pane for a crew worker row, "" when the row
	// is not in tmux (a heading, a terminal session, a finished agent).
	Pane string `json:"pane"`

	// The display fields, as the Agents view draws them.

	// Header is true on a heading or on the faint note under an empty one.
	Header bool `json:"header"`
	// Name is the heading text or the agent's name.
	Name string `json:"name"`
	// Indent is drawn before the name of a nested row (a lead's worker).
	Indent string `json:"indent"`
	// Fold is the marker before a heading's name: "▼" open, "▸" folded, "".
	Fold string `json:"fold"`
	// Summary is the text after a heading's name ("3 agents · needs you");
	// ShortSummary is the form used when the full one would not fit.
	Summary      string `json:"summary"`
	ShortSummary string `json:"short_summary"`
	// ShortName is the short form of a long heading ("alpha" for "This
	// project: alpha").
	ShortName string `json:"short_name"`
	// Title is the Claude Code session title, shown after the name.
	Title string `json:"title"`
	// State is the state in words ("working", "needs you", "idle"); "" on a
	// heading.
	State string `json:"state"`
	// Age is how long the agent has run, such as "5m".
	Age string `json:"age"`
	// Tag is a short red tag after the name, such as "skip".
	Tag string `json:"tag"`
	// Mark is a short faint word after the name, such as "outside".
	Mark string `json:"mark"`
	// Warn draws the state in amber (the agent needs you).
	Warn bool `json:"warn"`
	// Dim draws the whole row faint (nothing can be done with it).
	Dim bool `json:"dim"`
	// Context is the agent's context size ("38k" or "6%").
	Context string `json:"context"`
	// Compacted says Context is the size right after a /compact.
	Compacted bool `json:"compacted"`
	// Cold says the agent's prompt cache has probably gone cold.
	Cold bool `json:"cold"`
	// Asked marks an idle agent whose last message ended in a question.
	Asked bool `json:"asked"`
	// Label is the agent letter that computer's Arbor shows the agent under.
	Label string `json:"label"`

	// The dim lines the list draws under an agent (the Summaries setting hides them).

	// Catch is the agent's catch-up line: its recap, or its latest handoff
	// ("← from planner: summary"); CatchAge is how long ago ("5m").
	Catch    string `json:"catch"`
	CatchAge string `json:"catch_age"`
	// Last is the first line of the last thing the agent said.
	Last string `json:"last"`
}

// VersionError is what Decode returns for a line of another wire format
// version: the other computer runs an older or newer Arbor.
type VersionError struct {
	Got int // the version the line carries
}

// Error says what to do about it.
func (e *VersionError) Error() string {
	return fmt.Sprintf("the report is format %d and this Arbor reads format %d: update Arbor on both machines to the same version", e.Got, Version)
}

// Encode writes the snapshot as one line (with its newline) to w. It refuses a
// snapshot that Decode would refuse, and writes nothing then.
func Encode(w io.Writer, s Snapshot) error {
	s.Version = Version
	if s.Rows == nil {
		s.Rows = []Row{}
	}
	if err := s.check(); err != nil {
		return err
	}
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	if len(data) > MaxLine {
		return fmt.Errorf("the report line is %d bytes, more than %d", len(data), MaxLine)
	}
	_, err = w.Write(append(data, '\n'))
	return err
}

// Decode reads one line (a trailing newline is allowed). Fields it does not
// know are ignored (a newer Arbor may send more). It refuses anything else
// that is not a snapshot of this version within the limits: a line too long,
// another version (a *VersionError), a known field of the wrong type, too many
// rows, a text field too long or holding control characters, an empty or
// repeated row id, a pane that is not a tmux pane id, a second value.
func Decode(line []byte) (Snapshot, error) {
	line = bytes.TrimSuffix(line, []byte("\n"))
	line = bytes.TrimSuffix(line, []byte("\r"))
	if len(line) > MaxLine {
		return Snapshot{}, fmt.Errorf("the report line is %d bytes, more than %d", len(line), MaxLine)
	}
	var head struct {
		Version *int `json:"arbor_report"`
	}
	if err := json.Unmarshal(line, &head); err != nil {
		return Snapshot{}, fmt.Errorf("not an Arbor report line: %w", err)
	}
	if head.Version == nil {
		return Snapshot{}, errors.New("not an Arbor report line: no arbor_report version")
	}
	if *head.Version != Version {
		return Snapshot{}, &VersionError{Got: *head.Version}
	}
	dec := json.NewDecoder(bytes.NewReader(line))
	var s Snapshot
	if err := dec.Decode(&s); err != nil {
		return Snapshot{}, fmt.Errorf("bad Arbor report line: %w", err)
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return Snapshot{}, errors.New("bad Arbor report line: more than one value")
	}
	if err := s.check(); err != nil {
		return Snapshot{}, err
	}
	return s, nil
}

// check applies the limits to a snapshot.
func (s Snapshot) check() error {
	if s.Version != Version {
		return &VersionError{Got: s.Version}
	}
	if err := checkText("host", s.Host, MaxHost); err != nil {
		return err
	}
	if s.Rows == nil {
		return errors.New("bad Arbor report line: no rows list")
	}
	if len(s.Rows) > MaxRows {
		return fmt.Errorf("bad Arbor report line: %d rows, more than %d", len(s.Rows), MaxRows)
	}
	seen := make(map[string]bool, len(s.Rows))
	for i, r := range s.Rows {
		if r.ID == "" {
			return fmt.Errorf("bad Arbor report line: row %d has no id", i)
		}
		if seen[r.ID] {
			return fmt.Errorf("bad Arbor report line: row id %q is repeated", r.ID)
		}
		seen[r.ID] = true
		if r.Pane != "" && !ValidPane(r.Pane) {
			return fmt.Errorf("bad Arbor report line: row %d has pane %q, not a tmux pane id", i, r.Pane)
		}
		for _, f := range r.texts() {
			if err := checkText(f.name, f.value, MaxString); err != nil {
				return fmt.Errorf("row %d: %w", i, err)
			}
		}
	}
	return nil
}

type namedText struct{ name, value string }

// texts is every text field of a row, with its wire name.
func (r Row) texts() []namedText {
	return []namedText{
		{"id", r.ID}, {"ident", r.Ident}, {"project", r.Project}, {"runtime", r.Runtime}, {"pane", r.Pane},
		{"name", r.Name}, {"indent", r.Indent}, {"fold", r.Fold}, {"summary", r.Summary},
		{"short_summary", r.ShortSummary}, {"short_name", r.ShortName}, {"title", r.Title},
		{"state", r.State}, {"age", r.Age}, {"tag", r.Tag}, {"mark", r.Mark},
		{"context", r.Context}, {"label", r.Label},
		{"catch", r.Catch}, {"catch_age", r.CatchAge}, {"last", r.Last},
	}
}

// checkText refuses a text that is too long, not UTF-8, or holds a control
// character (which could move the cursor or change colours on the screen it
// is drawn on) or a Unicode format character (a right-to-left override, a
// zero-width joiner and the like, which can make the text drawn differ from
// the text sent, such as a name that reads backwards).
func checkText(name, s string, max int) error {
	if len(s) > max {
		return fmt.Errorf("bad Arbor report line: %s is %d bytes, more than %d", name, len(s), max)
	}
	if !utf8.ValidString(s) {
		return fmt.Errorf("bad Arbor report line: %s is not UTF-8", name)
	}
	if strings.IndexFunc(s, unicode.IsControl) >= 0 {
		return fmt.Errorf("bad Arbor report line: %s holds a control character", name)
	}
	if strings.IndexFunc(s, isFormat) >= 0 {
		return fmt.Errorf("bad Arbor report line: %s holds a Unicode format character", name)
	}
	return nil
}

// isFormat reports whether r is a Unicode format character (category Cf):
// invisible, but it changes how the text around it is drawn.
func isFormat(r rune) bool { return unicode.Is(unicode.Cf, r) }

// Clean makes a text fit the limits: control characters and Unicode format
// characters become spaces and an over-long text is cut (at a character
// boundary) to max bytes.
func Clean(s string, max int) string {
	s = strings.ToValidUTF8(s, "")
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || isFormat(r) {
			return ' '
		}
		return r
	}, s)
	if len(s) <= max {
		return s
	}
	cut := max
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}
