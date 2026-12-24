package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// `arbor specialist` and `arbor identity`: a project's lead asks the owner for a
// specialist, or proposes a new identity. Headless like `arbor next`: no TUI, no
// tmux self-start.
//
// A specialist is always named PROJECT-IDENTITY (specialistName), with -2 ... -9
// when that is taken; there is no flag to name it anything else.
//
// The idea in plain words: only the owner starts agents. A lead that needs,
// say, a literature specialist runs this in its own tmux pane. It leaves one
// request file in Arbor's home (internal/workspace/requests.go) and says what
// happens next; the owner answers in Arbor's inbox with y or n. Nothing here
// starts anything, and nothing here can approve anything.
//
//	arbor specialist request --identity NAME --why "one line" [--file PATH]
//	arbor specialist status ID
//	arbor identity propose --name NAME --file PATH
//
// Who asks is the agent whose tmux pane this runs in ($TMUX_PANE): the tmux
// session of that pane is the agent's name, and it must be a project's lead.
// The only tmux commands it runs ask about that pane and whether a session
// name is taken.
//
// With --file, for an identity name that roles/ does not have yet, the request is for
// a new specialist of a new identity: the file is checked as "arbor identity
// propose" checks it and copied into craft-drafts/, and the owner's one y
// installs the identity and starts the specialist.

// requestOps is what the commands need; tests replace the parts.
type requestOps struct {
	Home     string
	Now      func() time.Time
	Pane     string                               // $TMUX_PANE
	Tmux     func(args ...string) (string, error) // one tmux command (the caller's own server)
	ReadFile func(path string) ([]byte, error)    // reads at most limit+1 bytes
	Getenv   func(string) string
	Prove    func() (string, error)
	Unseen   func(program string) string
}

func realRequestOps(home string) requestOps {
	return requestOps{
		Home: home,
		Now:  time.Now,
		Pane: os.Getenv("TMUX_PANE"),
		Tmux: func(args ...string) (string, error) {
			out, err := exec.Command("tmux", args...).Output()
			return string(out), err
		},
		ReadFile: readCapped,
		Getenv:   os.Getenv,
		Prove:    func() (string, error) { return proveOwnPane(home) },
		Unseen:   lookForUnseen(home),
	}
}

// readCapped reads a file, at most one byte more than an identity file may be, so
// an oversize file is refused without reading all of it.
func readCapped(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("not a regular file")
	}
	return io.ReadAll(io.LimitReader(f, workspace.MaxCraftFile+1))
}

// asker is the lead running the command and its project.
type asker struct {
	Name    string
	Project workspace.Project
}

// whoAsks finds the lead from the pane: the pane's tmux session is the agent,
// and that agent must lead exactly one project. While Arbor shows an agent
// beside itself, the pane sits in Arbor's own session, so the session it came
// from (its @arbor-origin mark) names the agent instead; a missing or
// malformed mark falls back to the pane's session.
func whoAsks(ws *workspace.Workspace, ops requestOps) (asker, error) {
	if !validPaneID(ops.Pane) {
		return asker{}, errors.New("run this from your own tmux pane (TMUX_PANE is not set): only a project's lead can ask, from its pane")
	}
	name, err := paneAgent(ops)
	if err != nil {
		return asker{}, err
	}
	projects, err := ws.LeadProjects(name)
	if err != nil {
		return asker{}, err
	}
	switch len(projects) {
	case 0:
		return asker{}, fmt.Errorf("%s is not a project's lead; only a project's lead can ask the owner for this", name)
	case 1:
		return asker{Name: name, Project: projects[0]}, nil
	}
	return asker{}, fmt.Errorf("%s leads more than one project, so Arbor can't tell which one this is for", name)
}

// nameTaken reports whether an agent name is taken, by the one rule
// workspace.NameTaken that y in the inbox applies too: a tmux session has it,
// or Arbor's files do (a lead, a specialist, a paused or stopped record, an
// open request).
func nameTaken(ws *workspace.Workspace, ops requestOps, name string) (bool, error) {
	live := func(n string) (bool, error) {
		_, err := ops.Tmux("has-session", "-t", "="+n)
		return err == nil, nil
	}
	return ws.NameTaken(name, ops.Now(), "", live)
}

// maxNameBase is the longest PROJECT-IDENTITY name, so that -2 ... -9 still fits
// in the 41 characters of a session name.
const maxNameBase = 36

// cleanNamePart makes a project or identity name usable in a session name: lower
// case, dots, colons and spaces as "-", everything else that is not a letter,
// digit, "-" or "_" dropped, runs of "-" made one, "-" and "_" trimmed from both
// ends ("My Project (v2)" gives "my-project-v2").
func cleanNamePart(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(tmuxdesk.SanitizeName(s)) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '_':
			b.WriteRune(r)
		case r == '-':
			if !strings.HasSuffix(b.String(), "-") {
				b.WriteRune(r)
			}
		}
	}
	return strings.Trim(b.String(), "-_")
}

// specialistName is the name a specialist gets: the project's name, a "-",
// then the identity's name, both lower case and made session names, with -2 ...
// -9 when it is taken. A base longer than maxNameBase is shortened in its
// project part (from the end, never ending in "-"); the identity stays whole.
func specialistName(ws *workspace.Workspace, ops requestOps, project, craft string) (string, error) {
	proj, craft := cleanNamePart(project), cleanNamePart(craft)
	if craft == "" {
		return "", errors.New("the identity's name has no letters or digits to name a specialist with")
	}
	if room := maxNameBase - 1 - len(craft); len(proj) > room {
		if room < 1 {
			return "", errors.New("the identity's name " + cleanArg(craft) + " is too long to name a specialist PROJECT-IDENTITY")
		}
		proj = strings.Trim(proj[:room], "-_")
	}
	if proj == "" {
		return "", errors.New("the project's name has no letters or digits to put before the identity in PROJECT-IDENTITY")
	}
	base := proj + "-" + craft
	if !tmuxdesk.ValidName(base) {
		return "", errors.New(cleanArg(base) + " is not a name Arbor can start an agent under: letters, digits, - and _, starting with a letter or digit")
	}
	for i := 1; i <= 9; i++ {
		name := base
		if i > 1 {
			name = fmt.Sprintf("%s-%d", base, i)
		}
		taken, err := nameTaken(ws, ops, name)
		if err != nil {
			return "", err
		}
		if !taken {
			return name, nil
		}
	}
	return "", errors.New("every name like " + base + " is taken")
}

// runSpecialist is `arbor specialist`. It returns the exit status.
func runSpecialist(args []string, stdout, stderr io.Writer, ops requestOps) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "arbor specialist: request --identity NAME --why \"one line\" [--program NAME] [--model NAME] [--file PATH], or status ID")
		return 2
	}
	switch args[0] {
	case "request":
		return specialistRequest(args[1:], stdout, stderr, ops)
	case "status":
		return requestStatus(args[1:], stdout, stderr, ops)
	}
	fmt.Fprintln(stderr, "arbor specialist: request or status, not "+cleanArg(args[0]))
	return 2
}

func specialistRequest(args []string, stdout, stderr io.Writer, ops requestOps) int {
	fs := flag.NewFlagSet("arbor specialist request", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var craft string // --identity, or its old spelling --craft: the same value
	fs.StringVar(&craft, "identity", "", "the identity (a file in Arbor's identities) the specialist starts as")
	fs.StringVar(&craft, "craft", "", "the old name of --identity")
	fs.String("name", "", "") // refused below: a specialist is always named PROJECT-IDENTITY
	why := fs.String("why", "", "one line: why the project needs it")
	path := fs.String("file", "", "the file of a new identity, for an identity not in Arbor's identities yet")
	program := fs.String("program", "", "the program it starts on (claudecode, codex, opencode, grok, antigravity or muse); the identity's own when left out")
	model := fs.String("model", "", "the model it starts on, one that program takes; the identity's line for that program, else the program's own, when left out")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	withFile := false
	fs.Visit(func(f *flag.Flag) { withFile = withFile || f.Name == "file" })
	named := false
	fs.Visit(func(f *flag.Flag) { named = named || f.Name == "name" })
	if named {
		fmt.Fprintln(stderr, "usage: arbor specialist request --identity NAME --why \"one line\" [--program NAME] [--model NAME] [--file PATH]")
		fmt.Fprintln(stderr, "Specialists are always named PROJECT-IDENTITY.")
		return 2
	}
	if fs.NArg() != 0 || strings.TrimSpace(craft) == "" || strings.TrimSpace(*why) == "" {
		fmt.Fprintln(stderr, "arbor specialist request: --identity NAME and --why \"one line\" are needed")
		return 2
	}
	if withFile && strings.TrimSpace(*path) == "" {
		fmt.Fprintln(stderr, "arbor specialist request: --file needs the path of the new identity's file")
		return 2
	}
	refuse := func(err error) int {
		fmt.Fprintln(stderr, "arbor specialist request: "+err.Error())
		return 1
	}
	ws := workspace.Open(ops.Home)
	who, err := whoAsks(ws, ops)
	if err != nil {
		return refuse(err)
	}
	on := specialistOn{program: strings.TrimSpace(*program), model: strings.TrimSpace(*model)}
	if withFile {
		return newSpecialistRequest(ws, who, strings.TrimSpace(craft), *why, *path, on, stdout, refuse, ops)
	}
	role, err := ws.RequestCraft(craft)
	if err != nil {
		return refuse(err)
	}
	agent, err := specialistName(ws, ops, who.Project.Name, role.Name)
	if err != nil {
		return refuse(err)
	}
	r, err := ws.AskSpecialist(workspace.SpecialistAsk{ProjectID: who.Project.ID, Lead: who.Name, Craft: role.Name, Name: agent, Why: *why, Program: on.program, Model: on.model}, ops.Now())
	if err != nil {
		return refuse(err)
	}
	fmt.Fprintf(stdout, "Asked the owner for a specialist of the identity %s, named %s, in %s%s (request %s).\n", r.Craft, r.Name, r.Project, on.words(), r.ID)
	fmt.Fprintln(stdout, "Nothing starts until the owner approves it in Arbor's inbox; it expires in 24 hours if nobody answers.")
	fmt.Fprintln(stdout, "Tell the owner in chat what you asked for and why. Check it with: arbor specialist status "+r.ID)
	return 0
}

// newSpecialistRequest is "arbor specialist request --file": one request for
// a specialist of an identity that roles/ does not have yet, with its file. A
// identity that roles/ has already is refused: that is a plain request.
func newSpecialistRequest(ws *workspace.Workspace, who asker, craft, why, path string, on specialistOn, stdout io.Writer, refuse func(error) int, ops requestOps) int {
	roles, _, err := ws.LoadRoles()
	if err != nil {
		return refuse(err)
	}
	if r, ok := workspace.FindRole(roles, craft); ok {
		return refuse(fmt.Errorf("an identity called %s is already in Arbor's identities; drop --file to ask for a specialist of it", cleanArg(r.Name)))
	}
	data, err := ops.ReadFile(path)
	if err != nil {
		return refuse(readError(path, err))
	}
	agent, err := specialistName(ws, ops, who.Project.Name, craft)
	if err != nil {
		return refuse(err)
	}
	r, err := ws.AskNewSpecialist(workspace.SpecialistAsk{ProjectID: who.Project.ID, Lead: who.Name, Craft: craft, Name: agent, Why: why, Program: on.program, Model: on.model}, data, ops.Now())
	if err != nil {
		return refuse(err)
	}
	fmt.Fprintf(stdout, "Asked the owner for a new specialist named %s in %s%s, with the new identity %s (request %s). Arbor keeps a copy of your file; editing it now changes nothing.\n", r.Name, r.Project, on.words(), r.Craft, r.ID)
	fmt.Fprintln(stdout, "Nothing is installed or started until the owner approves it in Arbor's inbox (one answer for both); it expires in 24 hours if nobody answers.")
	fmt.Fprintln(stdout, "Tell the owner in chat what you asked for and why. Check it with: arbor specialist status "+r.ID)
	return 0
}

type specialistOn struct{ program, model string }

func (o specialistOn) words() string {
	out := ""
	if o.program != "" {
		out += " on " + cleanArg(o.program)
	}
	if o.model != "" {
		out += " with the model " + cleanArg(o.model)
	}
	return out
}

func requestStatus(args []string, stdout, stderr io.Writer, ops requestOps) int {
	return requestStatusAs("arbor specialist status", args, stdout, stderr, ops)
}

func requestStatusAs(command string, args []string, stdout, stderr io.Writer, ops requestOps) int {
	if len(args) != 1 {
		fmt.Fprintln(stderr, command+": give one request id")
		return 2
	}
	id := strings.TrimSpace(args[0])
	if !workspace.ValidRequestID(id) {
		fmt.Fprintln(stderr, command+": "+cleanArg(id)+" is not a request id")
		return 1
	}
	r, ok, err := workspace.Open(ops.Home).ReadRequest(id)
	if err != nil {
		fmt.Fprintln(stderr, command+": "+err.Error())
		return 1
	}
	if !ok {
		fmt.Fprintln(stderr, command+": no request "+id)
		return 1
	}
	fmt.Fprintln(stdout, r.StatusLine(ops.Now()))
	return 0
}

// requestCommand is the function behind `arbor specialist`, `arbor identity`
// and `arbor craft` (the old spelling of identity): the last two are one
// command.
func requestCommand(word string) func(args []string, stdout, stderr io.Writer, ops requestOps) int {
	if word == "identity" || word == "craft" {
		return runCraft
	}
	if word == "worker" {
		return runWorker
	}
	return runSpecialist
}

// runCraft is `arbor identity` (and its old spelling `arbor craft`). It returns the exit status.
func runCraft(args []string, stdout, stderr io.Writer, ops requestOps) int {
	if len(args) == 0 || args[0] != "propose" {
		fmt.Fprintln(stderr, "arbor identity: propose --name NAME --file PATH (arbor craft is the old name of arbor identity)")
		return 2
	}
	fs := flag.NewFlagSet("arbor identity propose", flag.ContinueOnError)
	fs.SetOutput(stderr)
	name := fs.String("name", "", "the new identity's name")
	path := fs.String("file", "", "the file of the new identity")
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}
	if fs.NArg() != 0 || strings.TrimSpace(*name) == "" || strings.TrimSpace(*path) == "" {
		fmt.Fprintln(stderr, "arbor identity propose: --name NAME and --file PATH are needed")
		return 2
	}
	refuse := func(err error) int {
		fmt.Fprintln(stderr, "arbor identity propose: "+err.Error())
		return 1
	}
	ws := workspace.Open(ops.Home)
	who, err := whoAsks(ws, ops)
	if err != nil {
		return refuse(err)
	}
	data, err := ops.ReadFile(*path)
	if err != nil {
		return refuse(readError(*path, err))
	}
	r, err := ws.ProposeCraft(workspace.CraftProposal{ProjectID: who.Project.ID, Lead: who.Name, Name: strings.TrimSpace(*name), Data: data}, ops.Now())
	if err != nil {
		return refuse(err)
	}
	fmt.Fprintf(stdout, "Proposed the new identity %s for %s (request %s). Arbor keeps a copy; editing your file now changes nothing.\n", r.Craft, r.Project, r.ID)
	fmt.Fprintln(stdout, "Nothing goes into Arbor's identities until the owner approves it in Arbor's inbox; it expires in 24 hours if nobody answers.")
	fmt.Fprintln(stdout, "Tell the owner in chat what the identity is for. Check it with: arbor specialist status "+r.ID)
	return 0
}

// readError says a file could not be read, naming its path once (an
// *fs.PathError names it again).
func readError(path string, err error) error {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		err = pe.Err
	}
	return fmt.Errorf("could not read %s: %w", cleanArg(path), err)
}

// cleanArg keeps a typed argument to one short printable line.
func cleanArg(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, s)
	if len(s) > 80 {
		s = s[:80]
	}
	return s
}
