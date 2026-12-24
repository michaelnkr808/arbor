package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func whoAsksForWorker(ws *workspace.Workspace, ops requestOps) (asker, error) {
	if !validPaneID(ops.Pane) {
		return asker{}, errors.New("run this from your own tmux pane (TMUX_PANE is not set): only a project's lead or one of its specialists can ask for a worker, from its pane")
	}
	name, err := paneAgent(ops)
	if err != nil {
		return asker{}, err
	}
	projects, err := ws.WorkerAskers(name)
	if err != nil {
		return asker{}, err
	}
	switch len(projects) {
	case 0:
		return asker{}, fmt.Errorf("%s is not a project's lead or specialist; only they can ask for a worker", name)
	case 1:
		return asker{Name: name, Project: projects[0]}, nil
	}
	return asker{}, fmt.Errorf("%s is the lead or a specialist of more than one project, so Arbor can't tell which one this is for", name)
}

func runWorker(args []string, stdout, stderr io.Writer, ops requestOps) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, workerUsage)
		return 2
	}
	switch args[0] {
	case "request":
		return workerRequest(args[1:], stdout, stderr, ops)
	case "status":
		return requestStatusAs("arbor worker status", args[1:], stdout, stderr, ops)
	}
	fmt.Fprintln(stderr, "arbor worker: request or status, not "+cleanArg(args[0]))
	return 2
}

const workerUsage = "arbor worker: request --program NAME --name NAME --task \"what to do\" [--model NAME] [--effort LEVEL] [--identity NAME], or status ID"

func workerRequest(args []string, stdout, stderr io.Writer, ops requestOps) int {
	fs := flag.NewFlagSet("arbor worker request", flag.ContinueOnError)
	fs.SetOutput(stderr)
	program := fs.String("program", "", "the program it runs on: "+strings.Join(workspace.RoleBackends(), ", ")+"; the identity's own when left out")
	model := fs.String("model", "", "the model, one that program takes; the program's own when left out")
	effort := fs.String("effort", "", "the effort level, one that program takes")
	craft := fs.String("identity", "", "an identity (a file in Arbor's identities) it starts as; none when left out")
	name := fs.String("name", "", "the worker's name: letters, digits, - and _")
	task := fs.String("task", "", "what the worker is to do: its first message")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 0 || strings.TrimSpace(*name) == "" || strings.TrimSpace(*task) == "" {
		fmt.Fprintln(stderr, "arbor worker request: --name NAME and --task \"what to do\" are needed")
		return 2
	}
	refuse := func(err error) int {
		fmt.Fprintln(stderr, "arbor worker request: "+err.Error())
		return 1
	}
	ws := workspace.Open(ops.Home)
	who, err := whoAsksForWorker(ws, ops)
	if err != nil {
		return refuse(err)
	}
	agent := strings.TrimSpace(*name)
	if taken, err := nameTaken(ws, ops, agent); err != nil {
		return refuse(err)
	} else if taken {
		return refuse(fmt.Errorf("the name %s is taken; pick another", cleanArg(agent)))
	}
	proven, why := proveWorkerAsker(ops, who.Name)
	r, err := ws.AskWorker(workspace.WorkerAsk{
		ProjectID: who.Project.ID, Asker: who.Name, Craft: strings.TrimSpace(*craft), Name: agent,
		Program: strings.TrimSpace(*program), Model: strings.TrimSpace(*model), Effort: strings.TrimSpace(*effort), Task: *task,
		Proven: proven,
	}, ops.Now())
	if err != nil {
		return refuse(err)
	}
	settings, _ := keys.LoadSettings(filepath.Join(ops.Home, "settings.json"))
	for _, line := range workerRequestLines(r, settings.WorkersStartAlone(), why) {
		fmt.Fprintln(stdout, line)
	}
	return 0
}

func proveWorkerAsker(ops requestOps, asker string) (bool, string) {
	if ops.Prove == nil {
		return false, "this command can't check which pane runs it"
	}
	name, err := ops.Prove()
	switch {
	case err != nil:
		return false, err.Error()
	case !workspace.SameAgentName(name, asker):
		return false, "the pane proved is " + cleanArg(name) + "'s, not " + cleanArg(asker) + "'s"
	}
	return true, ""
}

func workerRequestLines(r workspace.Request, alone bool, unproven string) []string {
	k := programs.ByID(r.Program)
	on := k.Name
	if r.Model != "" {
		on += " with the model " + cleanArg(r.Model)
	}
	if r.Effort != "" {
		on += " at effort " + cleanArg(r.Effort)
	}
	if r.Craft != "" {
		on += " as the identity " + cleanArg(r.Craft)
	}
	out := []string{fmt.Sprintf("Asked for a worker named %s in %s, on %s, in a worktree of its own (request %s).", r.Name, r.Project, on, r.ID)}
	switch {
	case k.IsOpenCode():
		out = append(out, "An OpenCode worker always waits for the owner's yes in Arbor's inbox, since "+k.Warning+"; it expires in 24 hours if nobody answers. Tell the owner in chat what you asked for and why.")
	case workspace.WorkerAutoStarts(alone, r):
		out = append(out, "Leads may start workers without asking (the owner's setting), so Arbor starts it as soon as its window reads the request; if no Arbor window is open, it waits for one.")
	default:
		out = append(out, "Nothing starts until the owner approves it in Arbor's inbox; it expires in 24 hours if nobody answers. Tell the owner in chat what you asked for and why.")
	}
	if !r.Proven {
		out = append(out, "Arbor could not prove this request came from "+cleanArg(r.Lead)+"'s own pane ("+cleanArg(unproven)+"), so it never starts by itself, whatever the owner's setting, and the inbox marks it unproven. Ask from your own pane.")
	}
	out = append(out, "Its task goes in as its first message. It reports back to you with arbor send.")
	if !k.Has(programs.ArborTools) {
		out = append(out, k.Name+" gets no arbor MCP tools, so it reports with the arbor send command from its own shell. "+k.Lacks(programs.ArborTools)+".")
	}
	if !workspace.MailProgram(k.Program) {
		out = append(out, "arbor send can't reach "+k.Article()+" "+k.Name+" agent yet, so after its task you can't send it more; read its pane instead.")
	}
	out = append(out, "Check it with: arbor worker status "+r.ID)
	return out
}
