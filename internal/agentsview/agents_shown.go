package agentsview

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/sqlread"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tokens"
	"github.com/michaelnkr808/arbor/internal/tree"
)

const shownTimeout = 5 * time.Second

type ShownAsk struct {
	Runtime string
	Pane    string
	PID     int
	Dir     string
	Own     string
	Since   time.Time
	Taken   []string
	Past    []string
}

func (m *State) ShownSession(ctx context.Context, a ShownAsk) (id, why string) {
	k := programs.ByRuntime(a.Runtime)
	if m.desk == nil || !k.Learns(programs.ConversationInTitle) && !k.Learns(programs.ConversationInOpenList) {
		return a.Own, ""
	}
	ctx, cancel := context.WithTimeout(ctx, shownTimeout)
	defer cancel()
	if k.Learns(programs.ConversationInOpenList) {
		parents, err := m.desk.ParentTable(ctx)
		if err != nil {
			return "", "the running processes can't be read"
		}
		return tokens.GrokShown(m.host.UserHome(), a.Own, runsIn(a.PID, parents), grokLook(ctx, m.desk, a.Pane))
	}
	titles, err := m.desk.PaneTitles(ctx)
	if err != nil {
		return "", "tmux did not give its pane's title"
	}
	return tokens.OpenCodeShown(tokens.OpenCodeDB(m.host.UserHome()), tokens.OpenCodeScreen{Dir: a.Dir, Own: a.Own, Title: titles[a.Pane], Since: a.Since, Taken: a.Taken, Past: a.Past})
}

type copyHost interface {
	SessionToCopy(projectID string, n *tree.Node, was string) (id, why string, still func() string)
}

func (m *State) sessionToCopy(projectID string, n *tree.Node, was string) (id, why string, still func() string) {
	if h, ok := m.host.(copyHost); ok {
		return h.SessionToCopy(projectID, n, was)
	}
	return n.ResumeID, "", nil
}

func grokLook(ctx context.Context, desk *tmuxdesk.Desk, pane string) func() (tokens.GrokLook, bool) {
	return func() (tokens.GrokLook, bool) {
		screen, title, err := desk.PaneLook(ctx, pane)
		return tokens.GrokLook{Screen: screen, Title: title}, err == nil
	}
}

func runsIn(pane int, parents map[int]int) func(int) bool {
	return func(pid int) bool {
		return pane > 1 && (pid == pane || tmuxdesk.HasAncestor(parents, pid, map[int]bool{pane: true}))
	}
}

func (m *State) tellUnnamedCopiesGone(live map[string]bool, began time.Time) {
	if live == nil {
		return
	}
	for name, st := range m.agents.Started {
		if live[name] || m.agents.startedAfter(name, began) || !m.roles.copyDue(name) {
			continue
		}
		program := programs.ByProgram(st.Program).Name
		m.setRoleNote(common.CleanLine(name, common.MaxTitleRunes) + " ended before " + program + " named its copy of the session, so " + program + " may have refused to copy it. Its worktree and branch are kept, and the agent it was branched from is as it was")
	}
}

type shownMemo struct {
	mu   sync.Mutex
	seen map[string]shownRead
}

type shownRead struct{ stamp, id string }

func (c *shownMemo) read(key, stamp string, read func() string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if had, ok := c.seen[key]; ok && stamp != "" && had.stamp == stamp {
		return had.id
	}
	id := read()
	if c.seen == nil {
		c.seen = map[string]shownRead{}
	}
	c.seen[key] = shownRead{stamp: stamp, id: id}
	return id
}

func markShownSessions(ctx context.Context, desk *tmuxdesk.Desk, memo *shownMemo, home string, openCode, basic []CodexPane, named map[string]string, conversationOf func(string) string, seen *openCodeSeen) {
	if seen != nil {
		db := tokens.OpenCodeDB(home)
		stamp := sqlread.Stamp(db)
		for i, p := range openCode {
			own := named[p.Name]
			if own == "" || p.Path == "" || !tokens.OpenCodeTitled(seen.titles[p.PaneID]) {
				continue
			}
			s := tokens.OpenCodeScreen{Dir: p.Path, Own: own, Title: seen.titles[p.PaneID], Since: p.Created, Taken: seen.takenFrom(p.Name, nil, nil), Past: seen.heldBy(p.Name)}
			at := ""
			if stamp != "" {
				at = strings.Join([]string{stamp, s.Dir, s.Own, s.Title, s.Since.UTC().Format(time.RFC3339Nano), strings.Join(s.Taken, " "), strings.Join(s.Past, " ")}, "\x00")
			}
			openCode[i].shownFrom = own
			openCode[i].shown = memo.read(p.Name, at, func() string {
				id, _ := tokens.OpenCodeShown(db, s)
				return id
			})
		}
	}
	var parents map[int]int
	for i, p := range basic {
		if !programs.ByRuntime(p.Runtime).Learns(programs.ConversationInOpenList) || p.proc <= 1 {
			continue
		}
		own := conversationOf(p.Name)
		if own == "" && !p.copyDue {
			continue
		}
		if parents == nil {
			var err error
			if parents, err = desk.ParentTable(ctx); err != nil {
				return
			}
		}
		basic[i].shownFrom = own
		basic[i].shown, _ = tokens.GrokShown(home, own, runsIn(p.proc, parents), grokLook(ctx, desk, p.PaneID))
	}
}
