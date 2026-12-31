package main

import (
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

const sendUsage = "usage: arbor send NAME MESSAGE (or arbor send NAME - to read the message from stdin)"

func paneAgent(ops requestOps) (string, error) {
	out, err := ops.Tmux("display-message", "-p", "-t", ops.Pane, "#{session_name}\t#{@arbor-origin}")
	name, origin, _ := strings.Cut(strings.TrimRight(out, "\n"), "\t")
	name = strings.TrimSpace(name)
	if s, ok := tmuxdesk.OriginSession(origin); ok {
		name = s
	}
	if err != nil || name == "" || strings.ContainsAny(name, "\n\t") {
		return "", errors.New("tmux could not say which agent this pane is")
	}
	return name, nil
}

func sendFrom(ops requestOps, ws *workspace.Workspace) (from, dropDir string, err error) {
	if ops.Getenv != nil {
		if dir, name := ops.Getenv(tmuxdesk.MailDirEnv), ops.Getenv(tmuxdesk.MailAgentEnv); dir != "" || name != "" {
			root, aerr := filepath.Abs(ws.MailDropRoot())
			if !tmuxdesk.ValidName(name) || aerr != nil || filepath.Clean(dir) != tmuxdesk.MailDir(root, name) {
				return "", "", errors.New("the mail folder Arbor gave this agent does not match its name or this Arbor home, so it can't send")
			}
			return name, filepath.Clean(dir), nil
		}
	}
	if !validPaneID(ops.Pane) {
		return "", "", errors.New("run this from your own tmux pane (TMUX_PANE is not set): only an agent Arbor lists can send, from its pane")
	}
	from, err = paneAgent(ops)
	return from, "", err
}

func runSend(args []string, stdin io.Reader, stdout, stderr io.Writer, ops requestOps) int {
	if len(args) < 2 {
		fmt.Fprintln(stderr, sendUsage)
		return 2
	}
	to := strings.TrimSpace(args[0])
	var text string
	if len(args) == 2 && args[1] == "-" {
		data, err := io.ReadAll(io.LimitReader(stdin, int64(4*tmuxdesk.MaxMessageRunes)+1))
		if err != nil {
			fmt.Fprintln(stderr, "arbor send: can't read the message: "+err.Error())
			return 1
		}
		text = string(data)
	} else {
		text = strings.Join(args[1:], " ")
	}
	text = strings.TrimSpace(text)
	if text == "" || !tmuxdesk.ValidName(to) {
		fmt.Fprintln(stderr, sendUsage)
		return 2
	}
	refuse := func(err error) int {
		fmt.Fprintln(stderr, "arbor send: "+err.Error())
		return 1
	}
	ws := workspace.Open(ops.Home)
	from, dropDir, err := sendFrom(ops, ws)
	if err != nil {
		return refuse(err)
	}
	members, err := ws.MailMembers()
	if err != nil {
		return refuse(err)
	}
	var mine []workspace.Project
	for _, m := range members {
		if workspace.SameAgentName(m.Name, from) {
			mine = append(mine, m.Project)
		}
	}
	switch len(mine) {
	case 0:
		return refuse(fmt.Errorf("%s is not an agent in one of Arbor's projects, so it can't send", cleanArg(from)))
	case 1:
	default:
		return refuse(fmt.Errorf("%s is listed in more than one project, so Arbor can't tell which team this is for", cleanArg(from)))
	}
	project := mine[0]
	var target *workspace.MailMember
	var reach []string
	for i, m := range members {
		if m.Project.ID != project.ID || workspace.SameAgentName(m.Name, from) || !workspace.MailProgram(m.Program) {
			continue
		}
		reach = append(reach, m.Name)
		if m.Name == to {
			target = &members[i]
		}
	}
	if workspace.SameAgentName(to, from) {
		return refuse(errors.New("that is your own name"))
	}
	if target == nil {
		others := "none"
		if len(reach) > 0 {
			others = strings.Join(reach, ", ")
		}
		return refuse(fmt.Errorf("%s is not an agent arbor send reaches in %s; the ones it reaches are: %s", cleanArg(to), project.Name, others))
	}
	if why := agentsview.MailProblem(from, text, target.Program); why != "" {
		return refuse(errors.New("the message " + why))
	}
	behind := func() string {
		if ws.FirstAhead(project.ID, target.Name, text) {
			return " " + target.Name + "'s own first message goes in before it."
		}
		return ""
	}
	unseen := func(to *workspace.MailMember) bool {
		if ops.Unseen == nil {
			return false
		}
		why := ops.Unseen(to.Program)
		if why != "" {
			fmt.Fprintf(stdout, "Left in %s's mailbox, but it may never arrive: %s. An Arbor window types it in only if it can see %s at rest; a message not typed in within a day is dropped.\n", to.Name, why, to.Name)
		}
		return why != ""
	}
	if dropDir != "" {
		d := workspace.MailDrop{Project: project.ID, To: target.Name, Text: text, At: ops.Now().UTC()}
		if _, err := workspace.LeaveMailDrop(dropDir, d); err != nil {
			return refuse(fmt.Errorf("can't write to your mail folder %s (%v): this agent's sandbox does not let it write there (a read-only Codex sandbox, or a sandbox of the person's own that Arbor leaves alone), so it can't send", dropDir, err))
		}
		if unseen(target) {
			return 0
		}
		fmt.Fprintf(stdout, "Left for Arbor to put in %s's mailbox. Arbor types it into %s's input box, marked as from %s, once %s is at rest; it waits while %s works.%s\n", target.Name, target.Name, from, target.Name, target.Name, behind())
		fmt.Fprintf(stdout, "It needs an Arbor window open. A message not typed in within a day, or before %s ends for good, is dropped, and Arbor tells you if you still run. %s answers with arbor send %s.\n", target.Name, target.Name, from)
		return 0
	}
	pane, err := sendPane(ops, target)
	if err != nil {
		return refuse(fmt.Errorf("%s is not running now (paused, closed or ended), so nothing was sent", target.Name))
	}
	err = ws.PostMail(workspace.MailMessage{ID: workspace.NewHeldID(), Project: project.ID, To: target.Name, From: from, Text: text, At: ops.Now().UTC(), Pane: pane.ID, PanePID: pane.PID})
	if err != nil {
		return refuse(err)
	}
	if unseen(target) {
		return 0
	}
	fmt.Fprintf(stdout, "Sent to %s's mailbox. Arbor types it into %s's input box, marked as from %s, once %s is at rest; it waits while %s works.%s\n", target.Name, target.Name, from, target.Name, target.Name, behind())
	fmt.Fprintf(stdout, "It needs an Arbor window open. A message not typed in within a day, or before %s ends for good, is dropped, and Arbor tells you if you still run. %s answers with arbor send %s.\n", target.Name, target.Name, from)
	return 0
}

func sendPane(ops requestOps, to *workspace.MailMember) (tmuxdesk.KnownPane, error) {
	out, err := ops.Tmux("display-message", "-p", "-t", "="+to.Name+":", "#{pane_id}\t#{pane_pid}"+tmuxdesk.EveryPaneFormat)
	if err != nil {
		return tmuxdesk.KnownPane{}, err
	}
	active, list, _ := strings.Cut(out, "\n")
	if own, ok := tmuxdesk.AgentPane(list, to.Name, to.Program, tmuxdesk.KnownPane{ID: to.Pane, PID: to.PanePID}); ok {
		return own, nil
	}
	id, _, _ := strings.Cut(strings.TrimSpace(active), "\t")
	pid, err := tmuxdesk.ParsePanePID(active, "")
	return tmuxdesk.KnownPane{ID: id, PID: pid}, err
}
