package workspace

import (
	"errors"
	"fmt"
	"io/fs"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tree"
)

type MailMessage struct {
	ID      string    `json:"id"`
	Project string    `json:"project"`
	To      string    `json:"to"`
	From    string    `json:"from"`
	Text    string    `json:"text"`
	At      time.Time `json:"at"`
	Pane    string    `json:"pane"`
	PanePID int       `json:"pane_pid"`
}

const (
	MaxMailPerAgent = 10
	maxMail         = 100
	maxMailBytes    = 256 << 10
)

func MailProgram(program string) bool {
	return programs.ByProgram(program).Allows(programs.Reply)
}

func mailWellFormed(m MailMessage) bool {
	plain := func(s string, most int) bool {
		if s == "" || len(s) > most || !utf8.ValidString(s) {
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
		!plain(m.Project, 128), strings.Contains(m.Project, "/"),
		!plain(m.To, 128), strings.Contains(m.To, "/"),
		!plain(m.From, 128), strings.Contains(m.From, "/"),
		strings.TrimSpace(m.Text) == "", len(m.Text) > maxHeldText, !utf8.ValidString(m.Text),
		m.At.IsZero(), m.At.After(time.Now().Add(time.Minute)),
		!heldPaneID.MatchString(m.Pane), m.PanePID <= 1:
		return false
	}
	return true
}

func (w *Workspace) PostMail(m MailMessage) error {
	if !mailWellFormed(m) {
		return errors.New("the message can't be kept: it is empty, too long or names an agent Arbor can't write down")
	}
	var refused error
	_, err := w.ChangeHeldMail(func(_ map[string]HeldMessage, mail *[]MailMessage) {
		n := 0
		for _, x := range *mail {
			if x.Project == m.Project && x.To == m.To {
				n++
			}
		}
		size := 0
		if data, err := marshalHeld(append(append([]MailMessage(nil), *mail...), m)); err == nil {
			size = len(data)
		}
		switch {
		case n >= MaxMailPerAgent:
			refused = fmt.Errorf("%d messages already wait in %s's mailbox; send again once it has read them", n, cleanOneLine(m.To, 40))
		case len(*mail) >= maxMail:
			refused = fmt.Errorf("%d messages already wait in the agents' mailboxes; send again later", len(*mail))
		case size == 0 || size > maxMailBytes:
			refused = fmt.Errorf("the agents' mailboxes are full (their messages would take more than %d KiB); send a shorter message, or again once some were read", maxMailBytes>>10)
		default:
			*mail = append(*mail, m)
		}
	})
	if errors.Is(err, ErrHeldFull) {
		return errors.New("the mailbox is full: " + err.Error() + "; send again once some messages were read")
	}
	if err != nil {
		return err
	}
	return refused
}

type MailMember struct {
	Project Project
	Name    string
	Program string
	Pane    string
	PanePID int
}

func (w *Workspace) MailMembers() ([]MailMember, error) {
	projects, err := w.ListProjects()
	if err != nil {
		return nil, err
	}
	var out []MailMember
	for _, p := range projects {
		if p.IsPersonal() {
			continue
		}
		st, err := tree.Load(w.SessionPath(p.ID))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, &TreeUnreadableError{Path: w.SessionPath(p.ID), Err: err}
		}
		holders := map[string]*tree.Node{}
		for _, n := range st.Nodes {
			if had := holders[n.Process.TmuxSession]; tree.RecordHoldsName(n) && (had == nil || had.Paused || had.StoppedByRestart) {
				holders[n.Process.TmuxSession] = n
			}
		}
		for _, n := range holders {
			out = append(out, MailMember{Project: p, Name: n.Process.TmuxSession, Program: programs.ByRuntime(n.AgentRuntime).Program, Pane: n.Process.TmuxPane, PanePID: n.Process.TmuxPID})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}
