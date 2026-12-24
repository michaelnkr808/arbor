package app

import (
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/pipeline"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tokens"
	"github.com/michaelnkr808/arbor/internal/ui"
)

func TestThePipelineSaysTheListsWordsForQuietAndAskedOnEveryProgram(t *testing.T) {
	d := newQuietDesk(t)
	d.quietPoll(t, 0)
	m := d.m
	in := m.agents.Inner()
	names := map[string]string{programs.IDClaudeCode: "arbor-live-one"}
	show := func(state agentsview.CodexState) {
		in.CodexPanes, in.OpenCodePanes, in.BasicPanes = nil, nil, nil
		for i, k := range programs.All() {
			if k.IsClaudeCode() {
				continue
			}
			names[k.ID] = "pane-" + k.ID
			p := agentsview.CodexPane{Name: names[k.ID], State: state, PaneID: "%9" + string(rune('0'+i)), Path: d.a.Path, Runtime: k.Runtime, Created: d.now}
			p.ProjectID, p.ProjectName, p.Found = d.a.ID, d.a.Name, true
			switch {
			case k.IsOpenCode():
				in.OpenCodePanes = append(in.OpenCodePanes, p)
			case k.Limited():
				in.BasicPanes = append(in.BasicPanes, p)
			default:
				in.CodexPanes = append(in.CodexPanes, p)
			}
		}
	}
	check := func(want string, state pipeline.AgentState) {
		t.Helper()
		m.pipe.project = d.a.ID
		pageWords := map[string]string{}
		boards, facts := m.pipelineBoards()
		for _, b := range boards {
			for _, n := range pipeline.BuildTeam(m.pipelineTeamFacts(b, facts)).Nodes {
				pageWords[n.Name] = n.Words
			}
		}
		rowWords := map[string]string{}
		for _, r := range m.pipelineStatus().Rows {
			rowWords[r.Agent.Name] = r.Agent.Word
		}
		states := map[string]pipeline.AgentState{}
		for _, a := range facts.Agents {
			states[a.Name] = a.State
		}
		list := map[string]string{}
		for _, r := range m.agents.AgentRows() {
			word, class := oneStateOf(r)
			list[r.Name] = oneTrueState(r, ui.OneRow{State: word, Class: class}).State
		}
		for _, k := range programs.All() {
			n := names[k.ID]
			if list[n] != want || pageWords[n] != want || rowWords[n] != want || states[n] != state {
				t.Errorf("%s: list %q, page %q, row %q, state %v; want %q", k.Name, list[n], pageWords[n], rowWords[n], states[n], want)
			}
		}
	}
	show(agentsview.CodexWorking)
	res := agentsview.QuietResult{Ran: true, Prints: map[string]string{}}
	for _, n := range names {
		res.Prints[n] = "same"
	}
	m.agents.ApplyQuiet(res, d.now)
	d.now = d.now.Add(23 * time.Minute)
	m.agents.ApplyQuiet(res, d.now)
	check("quiet 23m", pipeline.StateWorking)

	show(agentsview.CodexIdle)
	for i := range in.Sessions {
		in.Sessions[i].State = claudecode.StateIdle
	}
	in.Tokens = map[string]tokens.Figure{}
	for _, r := range m.agents.AgentRows() {
		in.Tokens[r.Key] = tokens.Figure{Tokens: 1000, Asked: true}
	}
	check("asked?", pipeline.StateIdle)
}
