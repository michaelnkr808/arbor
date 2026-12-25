package arbormcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

const instructions = "Arbor's own tools for the agent this server runs for: who you are, your project's agents, waiting for one of them, sending one a message, the project's brief and team list, and asking the owner for a specialist, a new identity or a worker. They ask, and the owner answers in Arbor. The one exception: when the owner turned on \"Leads may start workers without asking\", a lead's or specialist's worker request starts that worker with no answer from the owner (never an OpenCode worker). Nothing else starts an agent, and they never stop or change agents, answer anything, or reach another project or machine."

const MaxBrief = 64 << 10

type tool struct {
	Name        string
	Description string
	Schema      map[string]any
	run         func(s *server, ctx context.Context, who caller, args json.RawMessage) (string, error)
	long        bool
}

type caller struct {
	Name    string
	Program string
	Project workspace.Project
	Lead    bool
}

func object(props map[string]any, required ...string) map[string]any {
	o := map[string]any{"type": "object", "properties": props, "additionalProperties": false}
	if len(required) > 0 {
		o["required"] = required
	}
	return o
}

func str(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }

var tools []tool

func init() {
	tools = []tool{
		{"arbor_whoami", "Who you are in Arbor: your name, your project and your position in it.", object(map[string]any{}), (*server).whoami, false},
		{"arbor_agents", "The agents of your own project, each with its position, program and state (working, idle, needs_you, finished, ...).", object(map[string]any{}), (*server).agents, false},
		{"arbor_wait", "Wait until an agent of your project is no longer working (idle, finished, waiting for the owner, paused, or not running), or the time limit passes. It only watches.",
			object(map[string]any{
				"name":            str("the agent's name, as arbor_agents gives it"),
				"timeout_seconds": map[string]any{"type": "integer", "minimum": 1, "description": "how long to wait at most; capped at 300, 60 when left out"},
			}, "name"), (*server).wait, true},
		{"arbor_send", "Send a message to another agent of your project, as arbor send does: Arbor types it into that agent's input box once it is at rest, marked as from you. Sends are limited in number.",
			object(map[string]any{
				"to":      str("the agent's name"),
				"message": str("the message"),
			}, "to", "message"), (*server).send, false},
		{"arbor_brief", "Read your project's brief. The project's lead may also replace it by giving text; nobody else can write it.",
			object(map[string]any{
				"text": str("lead only: the whole new brief, which replaces the old one"),
			}), (*server).brief, false},
		{"arbor_team", "Read your project's team list: who the agents are and what each is for.", object(map[string]any{}), (*server).team, false},
		{"arbor_request_specialist", "Lead only: ask the owner for a specialist of an identity, as arbor specialist request does. Nothing starts until the owner approves it in Arbor.",
			object(map[string]any{
				"identity":      str("the identity the specialist starts as"),
				"why":           str("one line: why the project needs it"),
				"identity_text": str("only for an identity Arbor does not have yet: its whole file"),
				"program":       str("optional: the program it starts on (claudecode, codex, opencode, grok, antigravity or muse); the identity's own when left out"),
				"model":         str("optional: the model it starts on, one that program takes; the identity's line for that program, else the program's own, when left out"),
			}, "identity", "why"), (*server).requestSpecialist, false},
		{"arbor_request_worker", "Lead or specialist: ask for a worker on any agent program to do one task, as arbor worker request does. It only files a request: the owner approves it in Arbor unless the owner lets leads start workers without asking, and an OpenCode worker always waits for the owner. The worker starts in a worktree of its own and reports back to you with arbor send.",
			object(map[string]any{
				"name":     str("the worker's name: letters, digits, - and _"),
				"task":     str("what the worker is to do: its first message"),
				"program":  str("the program it runs on (claudecode, codex, opencode, grok, antigravity or muse); the identity's own when left out, and needed when no identity is given"),
				"model":    str("optional: the model, one that program takes; the program's own when left out"),
				"effort":   str("optional: the effort level, one that program takes"),
				"identity": str("optional: a saved worker or an identity it starts as; arbor_team lists the workers and what each is for"),
			}, "name", "task"), (*server).requestWorker, false},
		{"arbor_propose_identity", "Lead only: propose a new identity, as arbor identity propose does. Nothing is installed until the owner approves it in Arbor.",
			object(map[string]any{
				"name": str("the new identity's name"),
				"text": str("the identity's whole file"),
			}, "name", "text"), (*server).proposeIdentity, false},
		{"arbor_request_status", "Where your project's requests to the owner stand: one by its id, or the latest ones when no id is given.",
			object(map[string]any{
				"id": str("the request id a request gave"),
			}), (*server).requestStatus, false},
	}
}

func toolList() []map[string]any {
	out := make([]map[string]any, 0, len(tools))
	for _, t := range tools {
		out = append(out, map[string]any{"name": t.Name, "description": t.Description, "inputSchema": t.Schema})
	}
	return out
}

func toolByName(name string) (tool, bool) {
	for _, t := range tools {
		if t.Name == name {
			return t, true
		}
	}
	return tool{}, false
}

func textResult(text string, isError bool) map[string]any {
	return map[string]any{"content": []map[string]any{{"type": "text", "text": text}}, "isError": isError}
}

func (s *server) run(ctx context.Context, t tool, args json.RawMessage) map[string]any {
	who, err := s.caller()
	if err != nil {
		if s.firstRefusalThisMinute() {
			s.log("Arbor", "MCP: a caller Arbor could not identify was refused "+t.Name)
		}
		return textResult("Arbor can't tell which of its agents is calling, so it did nothing: "+err.Error(), true)
	}
	text, err := t.run(s, ctx, who, args)
	if err != nil {
		s.log(who.Project.Name, "MCP: "+who.Name+" was refused "+t.Name)
		return textResult(err.Error(), true)
	}
	s.log(who.Project.Name, "MCP: "+who.Name+" used "+t.Name)
	return textResult(text, false)
}

func (s *server) log(project, line string) {
	if s.c.Workspace != nil {
		_ = s.c.Workspace.Append(project, line)
	}
}

func (s *server) caller() (caller, error) {
	if s.c.Workspace == nil || s.c.Backend.Identify == nil {
		return caller{}, errors.New("this server was started without Arbor's home")
	}
	name, err := s.c.Backend.Identify()
	if err != nil {
		return caller{}, err
	}
	if !tmuxdesk.ValidName(name) {
		return caller{}, errors.New("the name Arbor found for this agent is not one it starts agents under")
	}
	members, err := s.c.Workspace.MailMembers()
	if err != nil {
		return caller{}, err
	}
	var mine []workspace.MailMember
	for _, m := range members {
		if workspace.SameAgentName(m.Name, name) {
			mine = append(mine, m)
		}
	}
	switch len(mine) {
	case 0:
		return caller{}, fmt.Errorf("%s is not an agent in one of Arbor's projects", name)
	case 1:
	default:
		return caller{}, fmt.Errorf("%s is listed in more than one project, so Arbor can't tell which one this is for", name)
	}
	p := mine[0].Project
	return caller{Name: name, Program: mine[0].Program, Project: p, Lead: p.Lead != "" && workspace.SameAgentName(p.Lead, name)}, nil
}

func decode(args json.RawMessage, v any) error {
	if t := bytes.TrimSpace(args); len(t) == 0 || bytes.Equal(t, []byte("null")) {
		args = []byte("{}")
	}
	d := json.NewDecoder(bytes.NewReader(args))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return errors.New("the arguments don't fit this tool: " + clip(err.Error(), 160))
	}
	if d.More() {
		return errors.New("the arguments don't fit this tool")
	}
	return nil
}

func position(who caller) string {
	switch {
	case who.Lead:
		return "the lead"
	case workspaceIsSpecialist(who):
		return "a specialist"
	}
	return "an agent"
}

func workspaceIsSpecialist(who caller) bool {
	if who.Project.Lead == "" {
		return false
	}
	for _, n := range who.Project.Specialists {
		if workspace.SameAgentName(n, who.Name) {
			return true
		}
	}
	return false
}

func (s *server) whoami(_ context.Context, who caller, args json.RawMessage) (string, error) {
	if err := decode(args, &struct{}{}); err != nil {
		return "", err
	}
	line := fmt.Sprintf("You are %s, %s of the project %s", who.Name, position(who), who.Project.Name)
	if k := programs.ByProgram(who.Program); k.Known() {
		line += ", running " + k.Name
	}
	line += "."
	if who.Project.Lead != "" && !who.Lead {
		line += " The project's lead is " + who.Project.Lead + "."
	}
	return line, nil
}

func (s *server) projectAgents(ctx context.Context, who caller) ([]Agent, error) {
	if s.c.Backend.Agents == nil {
		return nil, errors.New("Arbor's agent list is not available here")
	}
	all, err := s.c.Backend.Agents(ctx)
	if err != nil {
		return nil, err
	}
	var out []Agent
	for _, a := range all {
		if a.ProjectName == who.Project.Name && a.ProjectFolder == who.Project.Path {
			out = append(out, a)
		}
	}
	return out, nil
}

func (a Agent) is(name string) bool {
	if a.Session != "" {
		return workspace.SameAgentName(a.Session, name)
	}
	return a.Name == name
}

func (s *server) agents(ctx context.Context, who caller, args json.RawMessage) (string, error) {
	if err := decode(args, &struct{}{}); err != nil {
		return "", err
	}
	list, err := s.projectAgents(ctx, who)
	if err != nil {
		return "", err
	}
	unseen, err := s.unseen(who, list)
	if err != nil {
		return "", err
	}
	if len(list) == 0 {
		return strings.TrimRight("No agents are listed in "+who.Project.Name+".\n"+unseen, "\n"), nil
	}
	var b strings.Builder
	fmt.Fprintf(&b, "The agents of %s:\n", who.Project.Name)
	for _, a := range list {
		name := a.Name
		if a.Session != "" {
			name = a.Session
		}
		line := name
		if a.Position != "" {
			line += " (" + a.Position + ")"
		}
		line += joined(", ", a.Program) + ": " + a.State
		if a.is(who.Name) {
			line += " (you)"
		}
		b.WriteString(line + "\n")
	}
	b.WriteString(unseen)
	return strings.TrimRight(b.String(), "\n"), nil
}

func (s *server) unseenWhy(program string) string {
	if s.c.Backend.Unseen == nil {
		return ""
	}
	return s.c.Backend.Unseen(program)
}

func (s *server) unseen(who caller, listed []Agent) (string, error) {
	members, err := s.c.Workspace.MailMembers()
	if err != nil {
		return "", err
	}
	var b strings.Builder
	named := map[string]bool{}
	for _, m := range members {
		why := s.unseenWhy(m.Program)
		if why == "" || m.Project.ID != who.Project.ID || slices.ContainsFunc(listed, func(a Agent) bool { return a.is(m.Name) }) {
			continue
		}
		b.WriteString(m.Name + joined(", ", m.Program) + ": not known (" + why + ")\n")
		named[m.Program] = true
	}
	for _, k := range programs.All() {
		if why := s.unseenWhy(k.Program); why != "" && !named[k.Program] && k.OnPath(nil) {
			b.WriteString("This list may not be whole: " + why + ".\n")
		}
	}
	return b.String(), nil
}

func (s *server) notRunning(who caller, name string) string {
	members, err := s.c.Workspace.MailMembers()
	if err == nil {
		for _, m := range members {
			if why := s.unseenWhy(m.Program); why != "" && m.Project.ID == who.Project.ID && workspace.SameAgentName(m.Name, name) {
				if strings.HasPrefix(why, "Arbor can't tell") {
					return name + " may or may not be running: " + why + "."
				}
				return "Arbor can't tell whether " + name + " is running: " + why + "."
			}
		}
	}
	return name + " is not running now."
}

func joined(sep, word string) string {
	if word == "" {
		return ""
	}
	return sep + word
}

func busy(state string) bool {
	return state == "working" || state == "quiet" || state == "starting"
}

func (s *server) member(who caller, name string) error {
	if !tmuxdesk.ValidName(name) {
		return fmt.Errorf("%q is not an agent's name: an agent of your own project on this computer is named with letters, digits, - and _", clip(name, 60))
	}
	if workspace.SameAgentName(name, who.Name) {
		return errors.New("that is your own name")
	}
	members, err := s.c.Workspace.MailMembers()
	if err != nil {
		return err
	}
	for _, m := range members {
		if m.Project.ID == who.Project.ID && workspace.SameAgentName(m.Name, name) {
			return nil
		}
	}
	return fmt.Errorf("%s is not an agent of %s", name, who.Project.Name)
}

func (s *server) wait(ctx context.Context, who caller, args json.RawMessage) (string, error) {
	var a struct {
		Name    string `json:"name"`
		Timeout *int   `json:"timeout_seconds"`
	}
	if err := decode(args, &a); err != nil {
		return "", err
	}
	name := strings.TrimSpace(a.Name)
	if err := s.member(who, name); err != nil {
		return "", err
	}
	limit := time.Minute
	if a.Timeout != nil {
		if *a.Timeout < 1 {
			return "", errors.New("timeout_seconds must be at least 1")
		}
		limit = time.Duration(*a.Timeout) * time.Second
	}
	limit = min(limit, s.c.MaxWait)
	deadline := s.c.Now().Add(limit)
	for {
		list, err := s.projectAgents(ctx, who)
		if ctx.Err() != nil {
			return "", errors.New("the wait was stopped")
		}
		if err != nil {
			return "", err
		}
		state := ""
		for _, ag := range list {
			if ag.is(name) {
				state = ag.State
			}
		}
		switch {
		case state == "":
			return s.notRunning(who, name), nil
		case !busy(state):
			return name + " is " + state + ".", nil
		}
		left := deadline.Sub(s.c.Now())
		if left <= 0 {
			return fmt.Sprintf("%s is still %s after %s; nothing else was done.", name, state, limit.Round(time.Second)), nil
		}
		t := time.NewTimer(min(left, s.c.WaitEvery))
		select {
		case <-ctx.Done():
			t.Stop()
			return "", errors.New("the wait was stopped")
		case <-t.C:
		}
	}
}

func (s *server) proven(ctx context.Context, who caller, what string) error {
	if s.c.Backend.Prove == nil {
		return errors.New("Arbor can't prove this call comes from " + who.Name + "'s own pane, so it " + what)
	}
	name, err := s.c.Backend.Prove(ctx)
	if err != nil {
		return errors.New("Arbor can't prove this call comes from " + who.Name + "'s own pane, so it " + what + ": " + err.Error())
	}
	if !workspace.SameAgentName(name, who.Name) {
		return errors.New("this call comes from " + name + "'s pane, not " + who.Name + "'s, so Arbor " + what)
	}
	return nil
}

func (s *server) send(ctx context.Context, who caller, args json.RawMessage) (string, error) {
	var a struct {
		To      string `json:"to"`
		Message string `json:"message"`
	}
	if err := decode(args, &a); err != nil {
		return "", err
	}
	if s.c.Backend.Send == nil {
		return "", errors.New("sending is not available here")
	}
	to := strings.TrimSpace(a.To)
	if err := s.member(who, to); err != nil {
		return "", err
	}
	if strings.TrimSpace(a.Message) == "" {
		return "", errors.New("the message is empty")
	}
	if err := s.proven(ctx, who, "sent nothing"); err != nil {
		return "", err
	}
	at, err := s.takeSend(who)
	if err != nil {
		return "", err
	}
	out, err := s.c.Backend.Send(to, a.Message)
	if err != nil {
		s.giveBackSend(who, at)
		return "", err
	}
	return out, nil
}

func (s *server) brief(ctx context.Context, who caller, args json.RawMessage) (string, error) {
	var a struct {
		Text *string `json:"text"`
	}
	if err := decode(args, &a); err != nil {
		return "", err
	}
	ws := s.c.Workspace
	if a.Text == nil {
		b, err := ws.ReadBrief(who.Project.ID)
		if err != nil {
			return "", err
		}
		if !b.Written {
			return "The brief of " + who.Project.Name + " has nothing written in it yet.", nil
		}
		return b.Text, nil
	}
	if !who.Lead {
		lead := who.Project.Lead
		if lead == "" {
			return "", errors.New("only a project's lead writes its brief, and " + who.Project.Name + " has no lead; the brief was not changed")
		}
		return "", errors.New("only the project's lead (" + lead + ") writes the brief; send what should change to the lead. The brief was not changed")
	}
	text := *a.Text
	switch {
	case strings.TrimSpace(text) == "":
		return "", errors.New("the new brief is empty; the brief was not changed")
	case len(text) > MaxBrief:
		return "", fmt.Errorf("the new brief is %d bytes; a brief may be at most %d. The brief was not changed", len(text), MaxBrief)
	case !utf8.ValidString(text):
		return "", errors.New("the new brief is not UTF-8 text; the brief was not changed")
	}
	if err := s.proven(ctx, who, "did not change the brief"); err != nil {
		return "", err
	}
	if !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	if err := ws.EnsureBrief(who.Project.ID); err != nil {
		return "", err
	}
	if err := writeAtomic(ws.BriefPath(who.Project.ID), []byte(text)); err != nil {
		return "", err
	}
	return "Wrote the brief of " + who.Project.Name + ".", nil
}

func writeAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "write-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func (s *server) team(_ context.Context, who caller, args json.RawMessage) (string, error) {
	if err := decode(args, &struct{}{}); err != nil {
		return "", err
	}
	text, _, err := s.c.Workspace.ReadTeam(who.Project.ID)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(text) == "" {
		return "Arbor has no team list for " + who.Project.Name + " yet.", nil
	}
	return text, nil
}

func leadOnly(who caller) error {
	if who.Lead {
		return nil
	}
	return fmt.Errorf("%s is not the lead of %s; only a project's lead can ask the owner for this", who.Name, who.Project.Name)
}

func (s *server) requestSpecialist(ctx context.Context, who caller, args json.RawMessage) (string, error) {
	var a struct {
		Identity     string `json:"identity"`
		Why          string `json:"why"`
		IdentityText string `json:"identity_text"`
		Program      string `json:"program"`
		Model        string `json:"model"`
	}
	if err := decode(args, &a); err != nil {
		return "", err
	}
	if err := leadOnly(who); err != nil {
		return "", err
	}
	on := s.c.Backend.RequestSpecialistOn
	if asked := strings.TrimSpace(a.Program + a.Model); on == nil && s.c.Backend.RequestSpecialist != nil && asked == "" {
		on = func(identity, why, text, _, _ string) (string, error) {
			return s.c.Backend.RequestSpecialist(identity, why, text)
		}
	}
	if on == nil {
		return "", errors.New("asking for a specialist is not available here")
	}
	if strings.TrimSpace(a.Identity) == "" || strings.TrimSpace(a.Why) == "" {
		return "", errors.New("identity and why are needed")
	}
	if err := s.proven(ctx, who, "asked the owner nothing"); err != nil {
		return "", err
	}
	return on(a.Identity, a.Why, a.IdentityText, strings.TrimSpace(a.Program), strings.TrimSpace(a.Model))
}

func (s *server) requestWorker(ctx context.Context, who caller, args json.RawMessage) (string, error) {
	var a struct {
		Name     string `json:"name"`
		Task     string `json:"task"`
		Program  string `json:"program"`
		Model    string `json:"model"`
		Effort   string `json:"effort"`
		Identity string `json:"identity"`
	}
	if err := decode(args, &a); err != nil {
		return "", err
	}
	if !who.Lead && !workspaceIsSpecialist(who) {
		return "", fmt.Errorf("%s is not the lead or a specialist of %s; only they can ask for a worker", who.Name, who.Project.Name)
	}
	if s.c.Backend.RequestWorker == nil {
		return "", errors.New("asking for a worker is not available here")
	}
	if strings.TrimSpace(a.Name) == "" || strings.TrimSpace(a.Task) == "" {
		return "", errors.New("name and task are needed")
	}
	if err := s.proven(ctx, who, "asked for no worker"); err != nil {
		return "", err
	}
	return s.c.Backend.RequestWorker(WorkerAsk{
		Name: strings.TrimSpace(a.Name), Task: a.Task, Program: strings.TrimSpace(a.Program),
		Model: strings.TrimSpace(a.Model), Effort: strings.TrimSpace(a.Effort), Identity: strings.TrimSpace(a.Identity),
	})
}

func (s *server) proposeIdentity(ctx context.Context, who caller, args json.RawMessage) (string, error) {
	var a struct {
		Name string `json:"name"`
		Text string `json:"text"`
	}
	if err := decode(args, &a); err != nil {
		return "", err
	}
	if err := leadOnly(who); err != nil {
		return "", err
	}
	if s.c.Backend.ProposeIdentity == nil {
		return "", errors.New("proposing an identity is not available here")
	}
	if strings.TrimSpace(a.Name) == "" || strings.TrimSpace(a.Text) == "" {
		return "", errors.New("name and text are needed")
	}
	if err := s.proven(ctx, who, "proposed nothing"); err != nil {
		return "", err
	}
	return s.c.Backend.ProposeIdentity(a.Name, a.Text)
}

func requestLine(r workspace.Request, now time.Time) string {
	what := string(r.Kind) + " " + r.Craft
	if r.Name != "" {
		what += " as " + r.Name
	}
	return r.ID + " (" + what + "): " + r.StatusLine(now)
}

func (s *server) requestStatus(_ context.Context, who caller, args json.RawMessage) (string, error) {
	var a struct {
		ID string `json:"id"`
	}
	if err := decode(args, &a); err != nil {
		return "", err
	}
	ws := s.c.Workspace
	now := s.c.Now()
	if id := strings.TrimSpace(a.ID); id != "" {
		r, ok, err := ws.ReadRequest(id)
		if err != nil {
			return "", err
		}
		if !ok || r.ProjectID != who.Project.ID {
			return "", fmt.Errorf("%s has no request %s", who.Project.Name, clip(id, 40))
		}
		return requestLine(r, now), nil
	}
	all, _, err := ws.ListRequests()
	if err != nil {
		return "", err
	}
	var mine []workspace.Request
	for _, r := range all {
		if r.ProjectID == who.Project.ID {
			mine = append(mine, r)
		}
	}
	if len(mine) == 0 {
		return who.Project.Name + " has no requests to the owner.", nil
	}
	sort.SliceStable(mine, func(i, j int) bool { return mine[i].Created.After(mine[j].Created) })
	if len(mine) > 10 {
		mine = mine[:10]
	}
	lines := make([]string, 0, len(mine))
	for _, r := range mine {
		lines = append(lines, requestLine(r, now))
	}
	return strings.Join(lines, "\n"), nil
}
