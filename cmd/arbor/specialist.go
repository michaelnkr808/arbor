package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// `arbor specialist` and `arbor craft`: a project's lead asks the owner for a
// specialist, or proposes a new craft. Headless like `arbor next`: no TUI, no
// tmux self-start.
//
// A specialist is always named PROJECT-CRAFT (specialistName), with -2 ... -9
// when that is taken; there is no flag to name it anything else.
//
// The idea in plain words: only the owner starts agents. A lead that needs,
// say, a literature specialist runs this in its own tmux pane. It leaves one
// request file in Arbor's home (internal/workspace/requests.go) and says what
// happens next; the owner answers in Arbor's inbox with y or n. Nothing here
// starts anything, and nothing here can approve anything.
//
//	arbor specialist request --craft NAME --why "one line"
//	arbor specialist status ID
//	arbor craft propose --name NAME --file PATH
//
// Who asks is the agent whose tmux pane this runs in ($TMUX_PANE): the tmux
// session of that pane is the agent's name, and it must be a project's lead.
// The only tmux commands it runs ask about that pane and whether a session
// name is taken.

// requestOps is what the commands need; tests replace the parts.
type requestOps struct {
	Home     string
	Now      func() time.Time
	Pane     string                               // $TMUX_PANE
	Tmux     func(args ...string) (string, error) // one tmux command (the caller's own server)
	ReadFile func(path string) ([]byte, error)    // reads at most limit+1 bytes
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
	}
}

// readCapped reads a file, at most one byte more than a craft file may be, so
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
	out, err := ops.Tmux("display-message", "-p", "-t", ops.Pane, "#{session_name}\t#{@arbor-origin}")
	name, origin, _ := strings.Cut(strings.TrimRight(out, "\n"), "\t")
	name = strings.TrimSpace(name)
	if s, ok := tmuxdesk.OriginSession(origin); ok {
		name = s
	}
	if err != nil || name == "" || strings.ContainsAny(name, "\n\t") {
		return asker{}, errors.New("tmux could not say which agent this pane is")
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

// nameTaken reports whether an agent name is taken: a tmux session has it, or
// Arbor's files do (a lead, a specialist, an open request).
func nameTaken(ws *workspace.Workspace, ops requestOps, name string) (bool, error) {
	if _, err := ops.Tmux("has-session", "-t", "="+name); err == nil {
		return true, nil
	}
	return ws.AgentNameTaken(name, ops.Now())
}

// maxNameBase is the longest PROJECT-CRAFT name, so that -2 ... -9 still fits
// in the 41 characters of a session name.
const maxNameBase = 36

// cleanNamePart makes a project or craft name usable in a session name: lower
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
// then the craft's name, both lower case and made session names, with -2 ...
// -9 when it is taken. A base longer than maxNameBase is shortened in its
// project part (from the end, never ending in "-"); the craft stays whole.
func specialistName(ws *workspace.Workspace, ops requestOps, project, craft string) (string, error) {
	proj, craft := cleanNamePart(project), cleanNamePart(craft)
	if craft == "" {
		return "", errors.New("the craft's name has no letters or digits to name a specialist with")
	}
	if room := maxNameBase - 1 - len(craft); len(proj) > room {
		if room < 1 {
			return "", errors.New("the craft's name " + cleanArg(craft) + " is too long to name a specialist PROJECT-CRAFT")
		}
		proj = strings.Trim(proj[:room], "-_")
	}
	if proj == "" {
		return "", errors.New("the project's name has no letters or digits to put before the craft in PROJECT-CRAFT")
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
		fmt.Fprintln(stderr, "arbor specialist: request --craft NAME --why \"one line\", or status ID")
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
	craft := fs.String("craft", "", "the craft (an identity in Arbor's roles)")
	fs.String("name", "", "") // refused below: a specialist is always named PROJECT-CRAFT
	why := fs.String("why", "", "one line: why the project needs it")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	named := false
	fs.Visit(func(f *flag.Flag) { named = named || f.Name == "name" })
	if named {
		fmt.Fprintln(stderr, "usage: arbor specialist request --craft NAME --why \"one line\"")
		fmt.Fprintln(stderr, "Specialists are always named PROJECT-CRAFT.")
		return 2
	}
	if fs.NArg() != 0 || strings.TrimSpace(*craft) == "" || strings.TrimSpace(*why) == "" {
		fmt.Fprintln(stderr, "arbor specialist request: --craft NAME and --why \"one line\" are needed")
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
	role, err := ws.RequestCraft(*craft)
	if err != nil {
		return refuse(err)
	}
	agent, err := specialistName(ws, ops, who.Project.Name, role.Name)
	if err != nil {
		return refuse(err)
	}
	r, err := ws.AskSpecialist(workspace.SpecialistAsk{ProjectID: who.Project.ID, Lead: who.Name, Craft: role.Name, Name: agent, Why: *why}, ops.Now())
	if err != nil {
		return refuse(err)
	}
	fmt.Fprintf(stdout, "Asked the owner for a %s specialist named %s in %s (request %s).\n", r.Craft, r.Name, r.Project, r.ID)
	fmt.Fprintln(stdout, "Nothing starts until the owner approves it in Arbor's inbox; it expires in 24 hours if nobody answers.")
	fmt.Fprintln(stdout, "Tell the owner in chat what you asked for and why. Check it with: arbor specialist status "+r.ID)
	return 0
}

func requestStatus(args []string, stdout, stderr io.Writer, ops requestOps) int {
	if len(args) != 1 {
		fmt.Fprintln(stderr, "arbor specialist status: give one request id")
		return 2
	}
	id := strings.TrimSpace(args[0])
	if !workspace.ValidRequestID(id) {
		fmt.Fprintln(stderr, "arbor specialist status: "+cleanArg(id)+" is not a request id")
		return 1
	}
	r, ok, err := workspace.Open(ops.Home).ReadRequest(id)
	if err != nil {
		fmt.Fprintln(stderr, "arbor specialist status: "+err.Error())
		return 1
	}
	if !ok {
		fmt.Fprintln(stderr, "arbor specialist status: no request "+id)
		return 1
	}
	fmt.Fprintln(stdout, r.StatusLine(ops.Now()))
	return 0
}

// runCraft is `arbor craft`. It returns the exit status.
func runCraft(args []string, stdout, stderr io.Writer, ops requestOps) int {
	if len(args) == 0 || args[0] != "propose" {
		fmt.Fprintln(stderr, "arbor craft: propose --name NAME --file PATH")
		return 2
	}
	fs := flag.NewFlagSet("arbor craft propose", flag.ContinueOnError)
	fs.SetOutput(stderr)
	name := fs.String("name", "", "the new craft's name")
	path := fs.String("file", "", "the craft's identity file")
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}
	if fs.NArg() != 0 || strings.TrimSpace(*name) == "" || strings.TrimSpace(*path) == "" {
		fmt.Fprintln(stderr, "arbor craft propose: --name NAME and --file PATH are needed")
		return 2
	}
	refuse := func(err error) int {
		fmt.Fprintln(stderr, "arbor craft propose: "+err.Error())
		return 1
	}
	ws := workspace.Open(ops.Home)
	who, err := whoAsks(ws, ops)
	if err != nil {
		return refuse(err)
	}
	data, err := ops.ReadFile(*path)
	if err != nil {
		return refuse(fmt.Errorf("could not read %s: %w", cleanArg(*path), err))
	}
	r, err := ws.ProposeCraft(workspace.CraftProposal{ProjectID: who.Project.ID, Lead: who.Name, Name: strings.TrimSpace(*name), Data: data}, ops.Now())
	if err != nil {
		return refuse(err)
	}
	fmt.Fprintf(stdout, "Proposed the new craft %s for %s (request %s). Arbor keeps a copy; editing your file now changes nothing.\n", r.Craft, r.Project, r.ID)
	fmt.Fprintln(stdout, "Nothing goes into Arbor's identities until the owner approves it in Arbor's inbox; it expires in 24 hours if nobody answers.")
	fmt.Fprintln(stdout, "Tell the owner in chat what the craft is for. Check it with: arbor specialist status "+r.ID)
	return 0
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
