package app

import (
	"bufio"
	"context"
	"io"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
)

const closeEndingMax = 1000

func CloseHandoverText(ending, old string) string {
	said := "You were closed by Arbor, and this is a new conversation of yours. "
	if ending, short := closeEndingShort(ending); ending != "" {
		said += "Your previous one ended with this note of your own, which says where you left off and gives you nothing to do: \"" + ending + "\" "
		if short && old != "" {
			said += "It is shortened here (…): the whole note is the last message of your previous conversation. "
		}
	}
	if old != "" {
		said += "Your previous conversation is at " + old + " if you need a detail. "
	}
	return tmuxdesk.CleanSendTextWhole(said + "Start nothing by yourself: wait for the next message.")
}

func closeEndingShort(ending string) (string, bool) {
	ending = tmuxdesk.CleanSendTextWhole(ending)
	if utf8.RuneCountInString(ending) <= closeEndingMax {
		return ending, false
	}
	head, loops := ending, ""
	if at := strings.LastIndex(ending, "Open loops:"); at >= 0 {
		head, loops = ending[:at], ending[at:]
	} else {
		runes := []rune(ending)
		at := len(runes) - closeEndingMax*2/3
		head, loops = string(runes[:at]), "…"+string(runes[at:])
	}
	loops = runesCut(loops, closeEndingMax*3/4)
	return runesCut(head, closeEndingMax-utf8.RuneCountInString(loops)) + " " + loops, true
}

func runesCut(s string, most int) string {
	s = strings.TrimSpace(s)
	if runes := []rune(s); len(runes) > most {
		return strings.TrimSpace(string(runes[:max(0, most-1)])) + "…"
	}
	return s
}

func (m *Model) closeHandover(r *closeState, old string) func() string {
	if r.lead {
		return func() string { return "" }
	}
	ending, path, offset, screen := r.ending, r.transcript, r.offset, closeReadsScreen(r.ritual)
	return func() string {
		if ending == "" && !screen {
			ending = closeEndingIn(path, offset)
		}
		return CloseHandoverText(ending, old)
	}
}

func closeReadsScreen(c closeRitual) bool { return c.agy || c.muse || c.oc || c.gk }

func closeEndingIn(path string, offset int64) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.Size() <= offset {
		return ""
	}
	from := max(offset, info.Size()-closeSummaryMax)
	rd := bufio.NewReader(io.NewSectionReader(f, from, info.Size()-from))
	ending, whole := "", from == offset
	for {
		line, err := rd.ReadBytes('\n')
		if text, ok := assistantText(line); ok && whole && closeSummary(text) {
			ending = text
		}
		whole = true
		if err != nil {
			return ending
		}
	}
}

func (m *Model) closeLeftNow(r *closeState, n *tree.Node, name string, mode func(bool, string) (bool, string)) tracking.Left {
	as := *n
	if r.role != "" {
		as.AgentRole = r.role
	}
	return tracking.LeftOut(&as, name, tracking.Again{IdentityGone: m.identityGone, IdentityMode: m.identityMode, Fresh: true, Mode: mode,
		ModeAt: func() time.Time { return m.agents.RecordedModeAt(r.oldID, r.dir) }})
}

func (m *Model) closeModeOf(id, dir string) func(bool, string) (bool, string) {
	return func(skip bool, permission string) (bool, string) {
		return agentsview.ModeFlags(m.agents.RecordedMode(id, dir), skip, permission)
	}
}

func (m *Model) closeTakeIdentity(r *closeState, n *tree.Node) {
	switch {
	case r.role != "":
		n.AgentRole = r.role
	case n.AgentRole != "":
		if role, problem := m.agentRole(n.AgentRole, programs.ByRuntime(n.AgentRuntime).ID); problem == "" {
			n.AgentRole = role.Name
		}
	}
}

func closeIdentityContext(r *closeState) context.Context {
	if r.left.Identity == "" {
		return context.Background()
	}
	return agentsview.WithIdentityLost(context.Background())
}

func (m *Model) closeIdentitySaid(r *closeState, n *tree.Node) string {
	n.SkipPermissions = n.SkipPermissions && !r.left.Barred
	if r.left.Identity == "" {
		if it := m.closeItemOf(r); it != nil {
			it.left.Identity = ""
		}
		return tracking.Left{Mode: r.left.Mode, ModeOf: r.left.ModeOf}.Words()
	}
	left := tracking.Left{Identity: r.left.Identity, Asks: r.left.Asks, MayRun: r.left.MayRun}
	if it := m.closeItemOf(r); it != nil {
		it.left.Identity, it.left.Asks = left.Identity, left.Asks
	}
	return left.Words()
}

func closeAtRestWhy(state string) string {
	switch state {
	case "paused":
		return "it is paused; w on its row brings it back, then :close closes it"
	case agentsview.StoppedByRestartWords:
		return "a restart stopped it; w on its row brings it back, then :close closes it"
	}
	return state
}

func closeRecordAtRest(n *tree.Node) string {
	switch {
	case n == nil:
		return ""
	case n.Paused:
		return closeAtRestWhy("paused")
	case n.StoppedByRestart:
		return closeAtRestWhy(agentsview.StoppedByRestartWords)
	}
	return ""
}

func closeToldWords(r *closeState) string {
	if r.lead {
		return ""
	}
	return "; it was told where its last conversation left off"
}

type identityPick struct {
	names []string
	at    int
}

func (m *Model) closePickIdentity(r *closeState) {
	n := m.closeNode(r)
	if n == nil {
		m.notice = "Arbor has no record of " + r.shown() + " to give an identity to"
		return
	}
	k := programs.ByRuntime(n.AgentRuntime)
	roles, _, err := m.ws.LoadRoles()
	if err != nil {
		m.notice = "Could not read the identities: " + common.CleanLine(err.Error(), 100)
		return
	}
	p := &identityPick{}
	for _, role := range roles {
		if !role.CanDoKind() || m.identityGone(role.Name, k) {
			continue
		}
		if role.Name == r.role || r.role == "" && strings.EqualFold(role.Name, n.AgentRole) {
			p.at = len(p.names)
		}
		p.names = append(p.names, role.Name)
	}
	if len(p.names) == 0 {
		m.notice = "No identity here can start on " + k.Name + ": make one on the Identities page (:identities), then :close again"
		return
	}
	m.notice = ""
	r.picking = p
}

func (m *Model) closeNode(r *closeState) *tree.Node {
	var n *tree.Node
	m.keysLook(r.projectID, func() { n = m.keyStore().tree.Get(r.node) })
	return n
}

func (p *identityPick) move(key string) {
	switch key {
	case "j", "down", "i":
		p.at = (p.at + 1) % len(p.names)
	case "k", "up":
		p.at = (p.at + len(p.names) - 1) % len(p.names)
	}
}

func (m *Model) closePicked(r *closeState) {
	r.role, r.picking = r.picking.names[r.picking.at], nil
	if n := m.closeNode(r); n != nil && r.outside == nil {
		r.left = m.closeLeftNow(r, n, r.shown(), m.closeModeOf(r.oldID, r.dir))
	}
}
