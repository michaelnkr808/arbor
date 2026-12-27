package app

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func limitedNote(k programs.Kind, identity string) string {
	note := k.Article() + " " + k.Name + " agent. "
	if identity != "" {
		note = k.Article() + " " + k.Name + " agent, started as the identity " + identity + ". "
	}
	return strings.TrimSpace(note + k.SupportNote() + ". " + k.StartNote)
}

func modelOnly(row agentsview.Row) *ui.OneDetail {
	if row.ShownModel == "" {
		return nil
	}
	return &ui.OneDetail{Name: row.Name, Model: row.ShownModel}
}

// oneDetail is the right pane's catch-up of the agent under the cursor: only for
// a Claude agent row that has a recap or a handoff, and only while no agent is
// shown beside Arbor. Otherwise nil, and the welcome stays. It reuses what the
// poll already read; nothing new is read here.
func (m *Model) oneDetail() *ui.OneDetail {
	d := m.oneDetailNoHeld()
	row, ok := m.agents.CursorRow()
	if !ok || m.agents.IsShown() || row.Remote != nil || !oneIsAgent(row) {
		return d
	}
	if line := m.agents.HeldLine(row); line != "" {
		if d == nil {
			d = &ui.OneDetail{Name: row.Name, Model: row.ShownModel, Program: oneProgramOf(row).ID}
		}
		d.Held = line
	}
	return d
}

func (m *Model) oneDetailNoHeld() *ui.OneDetail {
	d := m.oneDetailRaw()
	row, ok := m.agents.CursorRow()
	if !ok || m.agents.IsShown() || row.Remote != nil || !oneIsAgent(row) || row.NodeID != "" {
		if ok && d != nil {
			d.Program = oneProgramOf(row).ID
		}
		return d
	}
	if lines := m.agents.MCPLinesOf(row); len(lines) > 0 {
		if d == nil {
			d = &ui.OneDetail{Model: row.ShownModel}
		}
		d.MCP = lines
	}
	if d != nil {
		d.Program = oneProgramOf(row).ID
	}
	return d
}

func (m *Model) oneDetailRaw() *ui.OneDetail {
	if m.agents.IsShown() {
		return nil
	}
	row, ok := m.agents.CursorRow()
	if ok && row.Remote == nil && oneIsAgent(row) && row.NodeID == "" && programs.ByRuntime(row.Runtime).IsOpenCode() {
		k := programs.ByRuntime(row.Runtime)
		note := "An " + k.Name + " agent: " + k.Warning + "."
		if row.NeedsYou() {
			note += " It is asking for a permission or an answer; answer it in its pane."
		}
		return &ui.OneDetail{Name: row.Name, Model: row.ShownModel, Usage: m.agents.UsageOf(row.Key), Note: note}
	}
	if ok && row.Remote == nil && oneIsAgent(row) && row.NodeID == "" && programs.ByRuntime(row.Runtime).IsCodex() && row.Asks != "" {
		k := programs.ByRuntime(row.Runtime)
		return &ui.OneDetail{Name: row.Name, Model: row.ShownModel, Usage: m.agents.UsageOf(row.Key), Note: k.Article() + " " + k.Name + " agent. " + row.Asks + ". Answer it in its pane."}
	}
	if ok && row.Remote == nil && oneIsAgent(row) && row.NodeID == "" && programs.ByRuntime(row.Runtime).Limited() {
		note := limitedNote(programs.ByRuntime(row.Runtime), m.agents.IdentityOf(row))
		if row.CopyDue() {
			note = tracking.CopyUnprovenReason(programs.ByRuntime(row.Runtime)) + ". " + note
		}
		if row.NeedsYou() && row.Asks != "" {
			note += " It asks \"" + row.Asks + "\". Answer it in its pane."
		}
		return &ui.OneDetail{Name: row.Name, Model: row.ShownModel, Usage: m.agents.UsageOf(row.Key), Note: note}
	}
	if !ok || row.Remote != nil || !oneIsAgent(row) {
		return nil
	}
	if !programs.IsClaudeKey(row.Key) {
		return modelOnly(row)
	}
	c, ok := m.agents.CatchDetailOf(row.Key)
	flags := m.agents.ExtraFlagsOf(row)
	if !ok && flags == "" {
		return modelOnly(row)
	}
	conv := func(ls []agentsview.CatchLine) []ui.OneDetailLine {
		var out []ui.OneDetailLine
		for _, l := range ls {
			out = append(out, ui.OneDetailLine{Text: l.Text, Age: l.Age})
		}
		return out
	}
	return &ui.OneDetail{Name: row.Name, Model: row.ShownModel, ExtraFlags: flags, Recap: c.Recap, RecapAge: c.RecapAge, Stale: c.Stale, In: conv(c.In), Out: conv(c.Out)}
}

// oneWaiting is the question the agent under the cursor waits on (a
// permission prompt Arbor can answer), for the right pane while nothing is
// shown beside Arbor: the owner sees what A and a digit would answer. nil
// otherwise, and the catch-up or the welcome stays.
func (m *Model) oneWaiting() func(width, height int) []string {
	if m.agents.IsShown() {
		return nil
	}
	return m.agents.WaitingPrompt
}

// oneWaitingTitle is the right pane's title over the waiting question.
func (m *Model) oneWaitingTitle() string {
	if row, ok := m.agents.CursorRow(); ok {
		return "asks · " + common.CleanLine(row.Name, 30)
	}
	return "asks"
}

// oneBrief is the right pane's brief of the project under the cursor: only on
// a real project's heading, and only while no agent is shown beside Arbor.
// Otherwise nil, and the welcome stays. It reads one small file in Arbor's home.
func (m *Model) oneBrief() *ui.OneBrief {
	if m.agents.IsShown() {
		return nil
	}
	row, ok := m.agents.CursorRow()
	if !ok || !row.Head || row.Remote != nil { // a machine's heading has no brief here
		return nil
	}
	return m.briefOf(row.ProjectID, false)
}

// briefOf is the brief of a project as the screen draws it. nil for a project
// that has none (Other, Recent, Personal).
func (m *Model) briefOf(projectID string, panel bool) *ui.OneBrief {
	info, ok := m.agents.BriefOf(projectID)
	if !ok {
		return nil
	}
	return &ui.OneBrief{Project: info.Project, Lead: info.Lead, Exists: !info.Mod.IsZero(), Written: info.Written, Text: info.Text, Age: info.Age, Panel: panel, Group: info.Group}
}

// briefProjectID is the project :brief and :team are about: the one
// the cursor is in (its heading or any row under it). With the cursor in no
// project, or in Personal (no folder, so no brief or team), it is ""
// and why says so in words, naming what (a brief, a team file).
func (m *Model) briefProjectID(what string) (id, why string) {
	p, ok := m.cursorProject()
	switch {
	case !ok:
		return "", agentsview.NoProjectUnderCursor
	case p.ID == workspace.PersonalID:
		return "", "Personal has no folder, so no " + what + ": put the cursor on a project with a folder"
	}
	return p.ID, ""
}

// briefEditedMsg arrives when the editor opened on a brief has closed. The
// panel reads the file when it draws, so nothing is reloaded here.
type briefEditedMsg struct{ Err error }

// editBrief (e) opens the project's brief.md in the editor, making it from the
// template first when it does not exist. It uses the editor hand-off the new
// agent prompt uses (agentsHost.EditFile).
func (m *Model) editBrief(projectID string) tea.Cmd {
	if projectID == "" {
		m.notice = "This project has no brief"
		return nil
	}
	if err := m.ws.EnsureBrief(projectID); err != nil {
		m.notice = "Could not make the brief: " + common.CleanLine(err.Error(), 80)
		return nil
	}
	return agentsHost{m}.EditFile(m.ws.BriefPath(projectID), func(err error) tea.Msg { return briefEditedMsg{Err: err} })
}

// handleBriefEdited says so when the editor stopped with an error.
func (m *Model) handleBriefEdited(msg briefEditedMsg) {
	if msg.Err != nil {
		m.notice = "The editor stopped with an error: " + common.CleanLine(msg.Err.Error(), 80)
	}
}
