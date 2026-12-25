package agentsview

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

const thenWait = "Read what these lines name, then wait for the owner's first message."

func handsLines(k programs.Kind) bool {
	return k.FirstPrompt == programs.PromptTyped || k.FirstPrompt == programs.PromptArg
}

func linesOnly(ctx context.Context, asked, briefed tmuxdesk.StartOptions) context.Context {
	if programs.ByProgram(asked.Program).FirstPrompt != programs.PromptConfig || asked.PromptFile != "" || briefed.PromptFile == "" {
		return ctx
	}
	return tmuxdesk.WithLinesOnly(ctx, briefed.PromptFile)
}

func (m *State) leadPromptNote(name string) (line string) {
	ws := m.host.Workspace()
	src := m.leadPromptPath(ws)
	path, cut, err := ws.CopyLeadPrompt(src)
	if err != nil {
		m.leadPromptLeft(name, src, err)
		return ""
	}
	if cut {
		m.setRoleNote(common.CleanLine(name, 20) + " gets only the start of the lead prompt " + common.CleanLine(filepath.Base(src), 40) + ": Arbor reads its first 64 KB")
	}
	return workspace.LeadPromptLine(path)
}

func (m *State) leadPromptLeft(name, src string, err error) {
	why := common.CleanLine(err.Error(), 80)
	if errors.Is(err, os.ErrNotExist) {
		if src == common.ExpandHome(workspace.DefaultLeadPromptFile, m.host.UserHome()) {
			return
		}
		why = "there is no such file"
	}
	m.setRoleNote(common.CleanLine(name, 20) + " leads without a lead prompt: " + common.CleanLine(src, 80) + ": " + why + " (Settings, Lead prompt)")
}

func (m *State) placedIdentity(opts tmuxdesk.StartOptions, projectID, role, text string, cut bool, pos startPos) (string, bool) {
	k := programs.ByProgram(opts.Program)
	if role == "" || text == "" || !handsLines(k) {
		return text, cut
	}
	ws := m.host.Workspace()
	if projectID == "" {
		projectID = m.projectOfDir(opts.Dir)
	}
	place, err := ws.PlaceOf(projectID, opts.Name, m.TeamOn(), pos.positions())
	if err != nil || place != workspace.PlaceLead && place != workspace.PlaceSpecialist {
		return text, cut
	}
	body, loads := m.loadsLeadPrompt(role)
	if !loads {
		return text, cut
	}
	clean := tmuxdesk.CleanSendTextCut
	switch {
	case k.FirstPrompt == programs.PromptTyped:
		clean = cleanTyped
	case k.Launch().PromptLines:
		clean = tmuxdesk.CleanPromptLinesCut
	}
	return clean(body)
}

func (m *State) placedFirst(opts tmuxdesk.StartOptions, projectID, role, first string, cut bool, pos startPos) (tmuxdesk.StartOptions, string, bool) {
	if first == "" && len(opts.Args) == 1 && programs.ByProgram(opts.Program).FirstPrompt == programs.PromptArg {
		text, over := m.placedIdentity(opts, projectID, role, opts.Args[0], cut, pos)
		if opts.Args = nil; text != "" {
			opts.Args = []string{text}
		}
		return opts, "", over
	}
	first, cut = m.placedIdentity(opts, projectID, role, first, cut, pos)
	return opts, first, cut
}

func (m *State) noteTold(first *FirstMessage, typed bool, opts tmuxdesk.StartOptions, projectID string, st tmuxdesk.Started, pos startPos, linesCut string) {
	k := programs.ByProgram(opts.Program)
	if projectID == "" {
		projectID = m.projectOfDir(opts.Dir)
	}
	projects, names, text := []string{projectID}, []string{st.Name}, strings.Join(opts.Args, " ")
	if opts.ProjectID != "" {
		projects = append(projects, opts.ProjectID)
	}
	if first != nil {
		text += " " + first.text
		for _, name := range first.former {
			if name != st.Name && !m.sharedName(projectID, name) {
				names = append(names, name)
			}
		}
		first.older = func() { m.dropOlderFirst(projects, names, text) }
	}
	if k.FirstPrompt != programs.PromptTyped {
		m.dropOlderFirst(projects, names, text)
	}
	if !handsLines(k) {
		return
	}
	if first != nil {
		first.to = workspace.HeldMessage{Project: projectID, Agent: st.Name, Program: k.Program, Pane: st.Pane, PID: st.PID}
	}
	if projectID == "" {
		return
	}
	if first != nil {
		first.late = func() { m.sendPlace(k, st, projectID, pos.positions()) }
	}
	ws := m.host.Workspace()
	takeUnread(ws, projectID, []string{st.Name}, m.now())
	untold(ws, projectID, st.Name)
	tell := func() { m.keepTold(projectID, st.Name, pos) }
	if strings.Contains(linesCut, cutLines) {
		tell = func() { m.sendPlace(k, st, projectID, pos.positions()) }
	}
	if typed && first != nil {
		first.told = tell
		return
	}
	tell()
}

func untold(ws *workspace.Workspace, project, name string) {
	if _, err := os.Stat(ws.BriefPromptPath(project, name)); err == nil {
		_ = ws.KeepToldPlace(project, name, "", false)
		return
	}
	ws.DropToldPlace(project, name)
}

func (m *State) loadsLeadPrompt(role string) (body string, loads bool) {
	ws := m.host.Workspace()
	roles, _, err := ws.LoadRoles()
	if err != nil {
		return "", false
	}
	r, ok := workspace.FindRole(roles, role)
	if !ok || r.PromptFile == "" {
		return "", false
	}
	if !workspace.SamePromptFile(common.ExpandHome(r.PromptFile, m.host.UserHome()), m.leadPromptPath(ws)) {
		return "", false
	}
	return r.Prompt, true
}

func (m *State) keepTold(projectID, name string, pos startPos) {
	ws := m.host.Workspace()
	place, err := ws.PlaceOf(projectID, name, m.TeamOn(), pos.positions())
	if err != nil || place == "" {
		return
	}
	_ = ws.KeepToldPlace(projectID, name, place, place == workspace.PlaceLead && workspace.LeadPromptHasText(m.leadPromptPath(ws)))
}

func (m *State) tellAgain(opts tmuxdesk.StartOptions, st tmuxdesk.Started, before ...string) {
	k := programs.ByProgram(opts.Program)
	if !handsLines(k) || opts.Resume == "" {
		return
	}
	project := opts.ProjectID
	if project == "" {
		project = m.projectOfDir(opts.Dir)
	}
	ws := m.host.Workspace()
	place, err := ws.PlaceOf(project, st.Name, m.TeamOn(), workspace.Positions{})
	if err != nil || place == "" {
		return
	}
	leadPrompt := place == workspace.PlaceLead && workspace.LeadPromptHasText(m.leadPromptPath(ws))
	names := append([]string{st.Name}, slices.DeleteFunc(before, func(name string) bool { return name != st.Name && m.sharedName(project, name) })...)
	if !takeUnread(ws, project, names, m.now()) {
		for _, name := range names {
			if _, waits := ws.Telling(project, name); waits {
				break
			}
			told, had, noted := ws.ToldPlace(project, name)
			if !noted {
				told, had = m.toldByOlder(k, project, name)
			}
			if told == place && (had || !leadPrompt) {
				_ = ws.KeepToldPlace(project, st.Name, place, had)
				return
			}
		}
	}
	m.sendPlace(k, st, project, workspace.Positions{})
}

func (m *State) sharedName(project, name string) bool {
	book, _ := nameBook(&m.agents.restore.names, m.host.Workspace().Home())
	n := 0
	for _, h := range book[name] {
		if h.Project == project {
			n++
		}
	}
	return n > 1
}

func (m *State) toldByOlder(k programs.Kind, project, name string) (place string, leadPrompt bool) {
	r, _ := m.roles.get(name)
	role := firstText(m.agents.Started[name].Role, r.Role)
	if role == "" {
		return "", false
	}
	ws := m.host.Workspace()
	lines, _, err := readPromptFor(k.Program, ws.BriefPromptPath(project, name))
	if err != nil {
		return "", false
	}
	got, problem := m.resolveRoleOn(role, k.ID)
	if problem != "" {
		return "", false
	}
	identity, cut, err := readPromptFor(k.Program, got.PromptFile)
	if err != nil || cut {
		return "", false
	}
	if _, cut := joinPromptParts(identity, ws.ReadRules().Text, lines); cut != "" {
		return "", false
	}
	p, _, err := ws.ProjectByID(project)
	if err != nil {
		return "", false
	}
	_, loads := m.loadsLeadPrompt(role)
	return workspace.PlaceIn(lines, p.Lead), loads
}

func (m *State) sendPlace(k programs.Kind, st tmuxdesk.Started, project string, pos workspace.Positions) {
	if st.Pane == "" || st.PID <= 1 {
		return
	}
	ws := m.host.Workspace()
	place, err := ws.PlaceOf(project, st.Name, m.TeamOn(), pos)
	if err != nil || place == "" {
		return
	}
	prompt := ""
	if place == workspace.PlaceLead {
		prompt = m.leadPromptNote(st.Name)
	}
	pos.BriefTool = k.BriefTool
	path, changed, err := ws.ComposeAgentPromptWith(project, st.Name, "", m.TeamOn(), pos)
	if err != nil || !changed {
		return
	}
	now := m.now()
	_ = ws.KeepTelling(project, st.Name, "", false, now)
	text := strings.TrimSpace(prompt + " " + againText(place, path))
	if err := ws.PostMail(workspace.MailMessage{ID: workspace.NewHeldID(), Project: project, To: st.Name, From: workspace.MailFromArbor,
		Text: text, At: now.UTC(), Pane: st.Pane, PanePID: st.PID}); err != nil {
		m.setRoleNote(common.CleanLine(st.Name, 20) + " was not told about its project: " + common.CleanLine(err.Error(), 80))
		return
	}
	if at, waits := ws.Telling(project, st.Name); waits && at.Equal(now) {
		_ = ws.KeepTelling(project, st.Name, place, prompt != "", now)
	}
}

func (m *State) firstArrived(e workspace.HeldMessage) {
	k, ws := programs.ByProgram(e.Program), m.host.Workspace()
	if place, _, _ := ws.ToldPlace(e.Project, e.Agent); place != "" || !handsLines(k) || e.Project == "" {
		return
	}
	lines, _, err := readPromptFor(e.Program, ws.BriefPromptPath(e.Project, e.Agent))
	if err != nil {
		return
	}
	if !strings.Contains(e.Text, lines) {
		m.sendPlace(k, tmuxdesk.Started{Name: e.Agent, Pane: e.Pane, PID: e.PID}, e.Project, workspace.Positions{})
		return
	}
	if place, err := ws.PlaceOf(e.Project, e.Agent, m.TeamOn(), workspace.Positions{}); err == nil && place != "" {
		_ = ws.KeepToldPlace(e.Project, e.Agent, place, strings.Contains(e.Text, workspace.LeadPromptLine(ws.LeadPromptCopyPath())))
	}
}

func projectMessage(ws *workspace.Workspace, project, from, agent, text string) bool {
	return from == workspace.MailFromArbor && tellsProject(ws, project, agent, text)
}

func takeUnread(ws *workspace.Workspace, project string, names []string, now time.Time) bool {
	ours := func(in, from, agent, text string) bool {
		return in == project && projectMessage(ws, in, from, agent, text) &&
			slices.ContainsFunc(names, func(name string) bool { return workspace.SameAgentName(agent, name) })
	}
	heldOurs := func(_ string, h workspace.HeldMessage) bool {
		return ours(h.Project, h.From, h.Agent, h.Text) && (h.State != workspace.HeldSending || heldStale(h.SendingAt, now))
	}
	mailOurs := func(e workspace.MailMessage) bool { return ours(e.Project, e.From, e.To, e.Text) }
	found := func(all map[string]workspace.HeldMessage, mail []workspace.MailMessage) bool {
		for key, h := range all {
			if heldOurs(key, h) {
				return true
			}
		}
		return slices.ContainsFunc(mail, mailOurs)
	}
	if all, mail, _ := ws.LoadHeldMail(); !found(all, mail) {
		return false
	}
	took := false
	_, err := ws.ChangeHeldMail(func(all map[string]workspace.HeldMessage, mail *[]workspace.MailMessage) {
		took = found(all, *mail)
		maps.DeleteFunc(all, heldOurs)
		*mail = slices.DeleteFunc(*mail, mailOurs)
	})
	return took || err != nil
}

func againRead(path string) string { return "Read the file " + path + " to its end: it says " }

func againText(place, path string) string {
	what, waitFor := "who else works in and around this project", "the owner"
	switch place {
	case workspace.PlaceLead:
		what = "you are this project's lead, and how you keep its brief and work with its team"
	case workspace.PlaceSpecialist:
		what, waitFor = "you are a specialist in this project, who your lead is and where its brief and team file are", "the owner or your lead"
	case workspace.PlaceWorker:
		what, waitFor = "you are a worker in this project, whom you report to and where its brief is", "the owner or your lead"
	case workspace.PlaceMember:
		what, waitFor = "who leads this project and where its brief is", "the owner or your lead"
	}
	return againRead(path) + what + ". This is for your information only: don't start or change anything because of it, and wait for " + waitFor + " before you do anything."
}
