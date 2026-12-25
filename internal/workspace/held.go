package workspace

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/michaelnkr808/arbor/internal/programs"
)

// Held messages: what you wrote to an agent while it was working, kept until
// it is at rest.
//
// The idea in plain words: r on a busy agent opens the reply box as usual,
// and Enter does not type anything; it writes the message here. Any Arbor
// window that sees the agent at rest at its plain input line sends it later
// (internal/agentsview/held.go). The file lives in Arbor's home, not in
// memory, so quitting Arbor does not lose a message and another window can
// send it.
//
// The file is one small JSON object, written whole to a temporary file and
// renamed (mode 0600), every change under held.lock. A hand edit is trusted
// no more than hooks.json: a file that is not a plain file of your own, that
// others can change, or that is too big is refused whole (nothing in it is
// sent), and an entry that does not look like one Arbor writes is left out.
// The text is cleaned again when it is sent (tmuxdesk.ReplyMessage).

// HeldFile is the file's name in Arbor's home; heldLockFile is its lock.
const (
	HeldFile     = "held.json"
	heldLockFile = "held.lock"
)

// Limits of the file. maxHeldText is bytes of one message (the send cuts it
// to tmuxdesk.MaxMessageRunes characters); heldKeep is how long a message
// that was not sent stays (one older than a day is not sent; see
// agentsview's heldMaxAge).
const (
	maxHeldFile  = 1 << 20
	maxHeld      = 100
	maxHeldText  = 64 << 10
	maxHeldField = 300
	heldKeep     = 7 * 24 * time.Hour
)

// HeldMessage is one held message: what it is for (the agent as it was when
// the message was written: its tmux session, pane, process and conversation),
// the text and when it was written.
type HeldMessage struct {
	// ID tells one held message from another (an edit is a new one): every
	// comparison is by ID.
	ID      string `json:"id"`
	Project string `json:"project"` // the project id of the agent's row ("" for Other)
	Agent   string `json:"agent"`   // the agent's tmux session
	Shown   string `json:"shown,omitempty"`
	Program string `json:"program"` // "claude" or "codex"
	Pane    string `json:"pane"`    // its tmux pane, "%12"
	PID     int    `json:"pid,omitempty"`
	// Conversation is the Claude Code conversation id (it follows /clear and
	// /resume); "" for Codex. Process is, for Codex, the pane's process and
	// its foreground process group (tmuxdesk PaneProcess): a Codex started
	// again in the same pane has another.
	Conversation string    `json:"conversation,omitempty"`
	Process      string    `json:"process,omitempty"`
	Text         string    `json:"text"`
	At           time.Time `json:"at"`
	// Stopped says why it is not sent any more (the agent was restarted, is
	// in another conversation, or is gone): it stays, as a draft r brings
	// back, until heldKeep has passed.
	Stopped string `json:"stopped,omitempty"`
	// Gone is true when Stopped is because the agent was missing from the
	// list: it goes back to held when the same agent is listed again.
	Gone bool `json:"gone,omitempty"`
	// State is HeldWaiting, HeldSending (Sender, a window's id, took it at
	// SendingAt, under the typing lock, before the paste) or HeldInBox (the
	// paste was tried and did not end in a send: it may be in the agent's
	// box, and Arbor never sends it again by itself; Why says why).
	State     string    `json:"state"`
	Sender    string    `json:"sender,omitempty"`
	SendingAt time.Time `json:"sending_at,omitempty"`
	// Refused is a fingerprint of the agent's screen when the last try was
	// refused with nothing typed, RefusedAt when, and Why why in words: it is
	// not tried again before the screen has changed.
	Refused   string    `json:"refused,omitempty"`
	RefusedAt time.Time `json:"refused_at,omitempty"`
	Why       string    `json:"why,omitempty"`
	From      string    `json:"from,omitempty"`
	First     bool      `json:"first,omitempty"`
	Edited    bool      `json:"edited,omitempty"`
}

type heldFile struct {
	Held map[string]HeldMessage `json:"held"`
	Mail []MailMessage          `json:"mail,omitempty"`
}

// The states of a held message (HeldMessage.State).
const (
	HeldWaiting = "held"
	HeldSending = "sending"
	HeldInBox   = "unsent"
)

var ErrHeldFull = fmt.Errorf("%s would be larger than %d bytes, so the change was not made", HeldFile, maxHeldFile)

func marshalHeld(v any) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(b.Bytes(), "\n"), nil
}

// ErrHeldBusy means another window held the file's lock too long.
var ErrHeldBusy = errors.New(HeldFile + " is being changed by another Arbor window; try again in a moment")

// HeldKey is a message's key in the file: the project and the agent's tmux
// session.
func HeldKey(project, agent string) string { return project + "/" + agent }

// HeldPath is where held.json lives.
func (w *Workspace) HeldPath() string { return filepath.Join(w.home, HeldFile) }

// LoadHeld reads held.json. A missing file is none and no problem. problem
// is set, and all is empty, when the file is refused or can't be read; an
// entry that does not look like one Arbor writes is left out without one.
// It never writes anything.
func (w *Workspace) LoadHeld() (all map[string]HeldMessage, problem string) {
	all, _, problem, _ = w.loadHeld()
	return all, problem
}

func (w *Workspace) LoadHeldMail() (all map[string]HeldMessage, mail []MailMessage, problem string) {
	all, mail, problem, _ = w.loadHeld()
	return all, mail, problem
}

// loadHeld is LoadHeld; damaged is true when the file is only damaged
// (not JSON), which a change may replace, as opposed to one refused for
// who may change it.
func (w *Workspace) loadHeld() (all map[string]HeldMessage, mail []MailMessage, problem string, damaged bool) {
	all = map[string]HeldMessage{}
	path := w.HeldPath()
	// One open file is checked and read. O_NOFOLLOW: a link is never
	// followed (it is refused); O_NONBLOCK: a named pipe put there must not
	// hang the open.
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if errors.Is(err, os.ErrNotExist) {
		return all, nil, "", false
	}
	if errors.Is(err, syscall.ELOOP) {
		return all, nil, HeldFile + " is a link, not a plain file, so no held message is sent", false
	}
	if err != nil {
		return all, nil, HeldFile + " can't be read: " + err.Error(), false
	}
	defer f.Close()
	fi, err := f.Stat()
	switch {
	case err != nil:
		return all, nil, HeldFile + " can't be read: " + err.Error(), false
	case !fi.Mode().IsRegular():
		return all, nil, HeldFile + " is not a plain file, so no held message is sent", false
	}
	if uid, ok := fileOwner(fi); !ok || uid != currentUser() {
		return all, nil, HeldFile + " is not your own file, so no held message is sent", false
	}
	if fi.Mode().Perm()&0o022 != 0 {
		return all, nil, fmt.Sprintf("%s can be changed by others (mode %04o), so no held message is sent: chmod go-w it", HeldFile, fi.Mode().Perm()), false
	}
	data, err := io.ReadAll(io.LimitReader(f, maxHeldFile+1))
	if err == nil && len(data) > maxHeldFile {
		return all, nil, fmt.Sprintf("%s is larger than %d bytes, so no held message is sent", HeldFile, maxHeldFile), false
	}
	if err != nil {
		return all, nil, HeldFile + " can't be read: " + err.Error(), false
	}
	var raw heldFile
	if err := json.NewDecoder(bytes.NewReader(data)).Decode(&raw); err != nil {
		return all, nil, HeldFile + " is damaged, so no held message is sent (it is replaced at the next hold): " + err.Error(), true
	}
	for key, m := range raw.Held {
		if heldWellFormed(key, m) {
			all[key] = m
		}
	}
	for _, m := range raw.Mail {
		if mailWellFormed(m) {
			mail = append(mail, m)
		}
	}
	return all, mail, "", false
}

var (
	heldPaneID = regexp.MustCompile(`^%[0-9]+$`)
	heldIDForm = regexp.MustCompile(`^[0-9a-f]{16}$`)
)

// heldWellFormed reports whether an entry looks like one Arbor writes.
func heldWellFormed(key string, m HeldMessage) bool {
	plain := func(s string, most int) bool {
		if len(s) > most || !utf8.ValidString(s) {
			return false
		}
		for _, r := range s {
			if unicode.IsControl(r) {
				return false
			}
		}
		return true
	}
	switch {
	case !heldIDForm.MatchString(m.ID),
		m.State != HeldWaiting && m.State != HeldSending && m.State != HeldInBox,
		m.State == HeldSending && (m.SendingAt.IsZero() || m.Sender == ""), !plain(m.Sender, 64),
		key != HeldKey(m.Project, m.Agent),
		m.Agent == "", !plain(m.Agent, 128), strings.Contains(m.Agent, "/"),
		!plain(m.Project, 128), strings.Contains(m.Project, "/"),
		!programs.ByProgram(m.Program).Allows(programs.Reply),
		!heldPaneID.MatchString(m.Pane), m.PID < 0,
		!plain(m.Conversation, 128), !plain(m.Process, 64), !plain(m.Shown, maxHeldField),
		(programs.ByProgram(m.Program).IsCodex() || programs.ByProgram(m.Program).IsOpenCode() || programs.ByProgram(m.Program).IsGrok() || programs.ByProgram(m.Program).IsMuse() || programs.ByProgram(m.Program).IsAntigravity()) && m.Process == "",
		strings.TrimSpace(m.Text) == "", len(m.Text) > maxHeldText, !utf8.ValidString(m.Text),
		m.At.IsZero(), m.At.After(time.Now().Add(time.Minute)),
		!plain(m.Stopped, maxHeldField), !plain(m.Refused, 128), !plain(m.Why, maxHeldField),
		!plain(m.From, 128), strings.Contains(m.From, "/"):
		return false
	}
	return true
}

// ChangeHeld reads held.json fresh under its lock, lets change edit the
// messages, and writes them back whole (a temporary file renamed over it,
// mode 0600); the file goes when nothing is left. Messages older than
// heldKeep go, and at most maxHeld (the newest) stay: dropped is how many
// went so, for the caller to tell. A file LoadHeld refuses is not changed
// (the error says why); a damaged one is replaced.
func (w *Workspace) ChangeHeld(change func(map[string]HeldMessage)) (dropped int, err error) {
	return w.ChangeHeldMail(func(all map[string]HeldMessage, _ *[]MailMessage) { change(all) })
}

func (w *Workspace) ChangeHeldMail(change func(all map[string]HeldMessage, mail *[]MailMessage)) (dropped int, err error) {
	if err := w.checkDirInsideHome(w.home); err != nil {
		return 0, err
	}
	if err := os.MkdirAll(w.home, dirMode); err != nil {
		return 0, err
	}
	lock, err := heldLock(filepath.Join(w.home, heldLockFile), 2*time.Second)
	if err != nil {
		return 0, err
	}
	defer lock.Release()
	all, mail, problem, damaged := w.loadHeld()
	if problem != "" && !damaged {
		return 0, errors.New(problem)
	}
	change(all, &mail)
	cut := time.Now().Add(-heldKeep)
	for k, m := range all {
		if m.At.Before(cut) {
			delete(all, k)
			dropped++
		}
	}
	kept := mail[:0]
	for _, m := range mail {
		if m.At.Before(cut) {
			dropped++
			continue
		}
		kept = append(kept, m)
	}
	mail = kept
	if len(all) > maxHeld {
		keys := make([]string, 0, len(all))
		for k := range all {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool { return all[keys[i]].At.After(all[keys[j]].At) })
		for _, k := range keys[maxHeld:] {
			delete(all, k)
			dropped++
		}
	}
	if len(all) == 0 && len(mail) == 0 {
		if err := os.Remove(w.HeldPath()); err != nil && !errors.Is(err, os.ErrNotExist) {
			return dropped, err
		}
		return dropped, nil
	}
	data, err := marshalHeld(heldFile{Held: all, Mail: mail})
	if err != nil {
		return dropped, err
	}
	if len(data) > maxHeldFile {
		return dropped, ErrHeldFull
	}
	return dropped, writeFileAtomic(w.HeldPath(), data)
}

// heldLock takes held.lock (flockFor's wait and ErrHeldBusy), but opens it
// without following a link and takes only a plain file of the person's own.
func heldLock(path string, wait time.Duration) (*Lock, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, fileMode)
	if errors.Is(err, syscall.ELOOP) {
		return nil, errors.New(heldLockFile + " is a link, not a plain file, so nothing can be held")
	}
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	fi, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	if !fi.Mode().IsRegular() {
		f.Close()
		return nil, errors.New(heldLockFile + " is not a plain file, so nothing can be held")
	}
	if uid, ok := fileOwner(fi); !ok || uid != currentUser() {
		f.Close()
		return nil, errors.New(heldLockFile + " is not your own file, so nothing can be held")
	}
	deadline := time.Now().Add(wait)
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return &Lock{file: f}, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) {
			f.Close()
			return nil, fmt.Errorf("lock %s: %w", path, err)
		}
		if time.Now().After(deadline) {
			f.Close()
			return nil, ErrHeldBusy
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// NewHeldID is a new held message's id: 16 hex digits.
func NewHeldID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("%016x", uint64(time.Now().UnixNano()))
	}
	return hex.EncodeToString(b[:])
}
