package agentops

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/michaelnkr808/arbor/internal/agycli"
	"github.com/michaelnkr808/arbor/internal/codexcli"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/openfiles"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
)

const notInTmux = "Arbor didn't start this agent in tmux, so it can't "

type SessionShower interface {
	ShownSession(ctx context.Context, n *tree.Node, dir string, taken, past []string) (id, why string)
}

func (m *State) conversationOnScreen(n *tree.Node, own string) (id, why string) {
	k := programs.ByRuntime(n.AgentRuntime)
	switch {
	case k.Learns(programs.ConversationNamed):
		return m.shownSession(n, own)
	case k.Learns(programs.ConversationHeld):
		return m.museOnScreen(n, own)
	case k.Learns(programs.ConversationReported):
		return m.codexOnScreen(n, own)
	case k.Learns(programs.ConversationInOpenFile):
		if why = agyElsewhere(n, own); why != "" {
			return "", cantTell(k, why)
		}
	}
	return own, ""
}

func (m *State) museOnScreen(n *tree.Node, own string) (id, why string) {
	pid := n.Process.TmuxPID
	locks := readMuseLocks(pid)
	switch open := locks.OpenBy(pid); {
	case open == 0, open == 1 && museNames(own, pid):
		return own, ""
	case open > 1 && ownWorktree(n):
		return "", cantTell(programs.ByRuntime(n.AgentRuntime), "its process has "+strconv.Itoa(open)+" sessions open (try again in a moment; if it stays so, quit it with /exit and open the one you want with muse resume)")
	}
	id, why = locks.Held(agentFolder(n), pid, n.PrevResumeIDs)
	if why == "" && slices.Contains(m.conversationsOfOthers(n), id) {
		why = "another agent's record has session " + id + " too"
	}
	if why != "" {
		return "", cantTell(programs.ByRuntime(n.AgentRuntime), why)
	}
	return id, ""
}

var codexProcesses = func() ([]openfiles.Proc, error) {
	return codexcli.Processes(context.Background())
}

func (m *State) codexOnScreen(n *tree.Node, own string) (id, why string) {
	procs, err := codexProcesses()
	if err != nil {
		return own, ""
	}
	open := codexcli.OpenThreads(procs, codexHomeNow(), n.Process.TmuxPID, n.Process.AgentPID)
	if len(open) == 0 {
		return own, ""
	}
	id, why = codexcli.OnScreen(codexHomeNow(), agentFolder(n), own, open)
	switch {
	case why != "" || id == own:
		return id, why
	case !reports(n):
		return "", "it is in Codex conversation " + id + ", and its record names " + own + ": open that one again with /resume, then try again"
	case slices.Contains(m.conversationsOfOthers(n), id):
		return "", "it is in Codex conversation " + id + ", which another agent's record has too: open its own again with /resume (" + own + "), then try again"
	}
	return id, ""
}

const agyWayOut = " (open the old conversation again in Antigravity with /resume and send it a message, then try again)"

func agyElsewhere(n *tree.Node, own string) string {
	procs, err := agyProcesses()
	if err != nil {
		return "Antigravity's running processes can't be read (try again in a moment)"
	}
	open, ok := agycli.OpenIn(procs, agyHomeNow(), agentFolder(n), n.Process.TmuxPID)
	if !ok || len(open) == 0 || slices.Contains(open, own) {
		return ""
	}
	return "its own process has conversation " + strings.Join(open, ", ") + " open, and its record names " + own + agyWayOut
}

func (m *State) shownSession(n *tree.Node, own string) (id, why string) {
	return m.shownLook(n, own)()
}

func (m *State) shownLook(n *tree.Node, own string) func() (id, why string) {
	h, ok := m.host.(SessionShower)
	if !ok || n.Process.TmuxPane == "" {
		return func() (string, string) { return own, "" }
	}
	at := *n
	k, dir := programs.ByRuntime(n.AgentRuntime), agentFolder(n)
	others, past := m.conversationsOfOthers(n), m.pastConversations(n)
	return func() (id, why string) {
		id, why = h.ShownSession(context.Background(), &at, dir, others, past)
		switch {
		case why != "":
		case id == own:
			return own, ""
		case !tmuxdesk.NamedSessionID(k, id):
			why = "its screen shows session " + common.CleanLine(id, 60) + ", whose id Arbor can't start it again with"
		case slices.Contains(others, id):
			why = "its screen shows session " + id + ", which another agent's record has too"
		default:
			return id, ""
		}
		return "", cantTell(k, why)
	}
}

func (m *State) SessionToCopy(n *tree.Node, was string) (id, why string, still func() string) {
	k := programs.ByRuntime(n.AgentRuntime)
	switch {
	case n.Paused || n.StoppedByRestart:
		return "", "it is not running; bring it back first", nil
	case n.Process.TmuxPane == "" || n.Process.TmuxPID <= 1:
		return "", notInTmux + "tell which session is on its screen; start a new agent with c and branch that one", nil
	}
	if id, why = m.conversationNow(n); why == "" {
		why = movedOn(k, was, id)
	}
	if why != "" {
		return "", why, nil
	}
	look := m.shownLook(n, n.ResumeID)
	return id, "", func() string {
		now, why := look()
		if why != "" {
			return why
		}
		return movedOn(k, id, now)
	}
}

func movedOn(k programs.Kind, was, now string) string {
	if was == "" || was == now {
		return ""
	}
	return cantTell(k, "its screen showed session "+was+" when you pressed b and shows "+now+" now (press b again to branch that one)")
}

func (m *State) pastConversations(n *tree.Node) []string {
	return slices.DeleteFunc(m.knownConversations(), func(id string) bool { return slices.Contains(n.LeftResumeIDs, id) })
}

func (m *State) followShown(n *tree.Node, e AgentEntry) bool {
	k := programs.ByRuntime(n.AgentRuntime)
	if e.ShownConv == "" || e.ShownConv == n.ResumeID || e.ShownConvFrom != n.ResumeID || e.ShownConvPID != n.Process.TmuxPID ||
		n.Type != tree.NodeAgent || n.Outside || !runsNow(n) || n.Process.TmuxSession != e.TmuxName ||
		!k.Learns(programs.ConversationNamed) || !tmuxdesk.NamedSessionID(k, e.ShownConv) || slices.Contains(m.conversationsOfOthers(n), e.ShownConv) {
		return false
	}
	if n.ResumeID == "" && (!tracking.CopyUnproven(n) || slices.Contains(m.knownConversations(), e.ShownConv)) {
		return false
	}
	moveTo(n, e.ShownConv)
	m.host.LogEvent("Agent " + common.Quoted(agentName(n)) + ": its " + k.Name + " session is " + n.ResumeID + " now (it is the one on its screen)")
	return true
}

func moveTo(n *tree.Node, id string) {
	if n.ResumeID == id {
		return
	}
	if !programs.ByRuntime(n.AgentRuntime).Learns(programs.ConversationNamed) {
		n.ResumeID = id
		if reports(n) {
			n.ResumeReported, n.ResumeSince = true, time.Now().UTC().Format(time.RFC3339Nano)
		}
		return
	}
	for _, ids := range []*[]string{&n.PrevResumeIDs, &n.LeftResumeIDs} {
		*ids = slices.DeleteFunc(*ids, func(old string) bool { return old == id || old == n.ResumeID })
		if n.ResumeID != "" {
			*ids = append(*ids, n.ResumeID)
		}
	}
	n.ResumeID, n.ResumeSince = id, ""
}
