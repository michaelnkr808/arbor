package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/app"
	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// `arbor list` and `arbor list --json`: the agents Arbor knows, for a person
// or for a script.
//
// The idea in plain words: the Agents view is Arbor's answer to "who is
// running and what are they doing". This asks the same question without the
// screen, so a status bar, a script or a dashboard can use the answer. It runs
// the same read-only poll as `arbor report` (agentsview.Headless), over every
// project's saved records, and prints each agent as one line of text or as one
// JSON object (docs/reference/list-json.md). Nothing here decides who an agent
// is: the name, project, origin and state are what the list holds
// (internal/tracking), only said in stable words.
//
// It writes nothing, starts no tmux and touches no pane, so it is safe beside
// a running Arbor. main.go runs it before the tmux self-start and before a
// project is picked, as it does `arbor setup`.

// listVersion is the "version" of the JSON document. Fields are only ever
// added within a version.
const listVersion = 1

// listDoc is the JSON document of `arbor list --json`.
type listDoc struct {
	Version int          `json:"version"`
	Agents  []listAgent  `json:"agents"`
	Unseen  []listUnseen `json:"unseen,omitempty"`
}

type listUnseen struct {
	Program string `json:"program"`
	Reason  string `json:"reason"`
}

// listAgent and listProject are one agent and its project in the public
// words, built by agentsview (list_agent.go), which the event hooks share.
type (
	listAgent   = agentsview.ListAgent
	listProject = agentsview.ListProject
)

// runList is `arbor list [--json] [--config-dir dir]`. configDir is the
// --config-dir given before "list". It returns the exit status. Errors go to
// stderr and nothing is printed on stdout then.
func runList(args []string, configDir string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("arbor list", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", false, "print the agents as one JSON object (see docs/reference/list-json.md)")
	fs.StringVar(&configDir, "config-dir", configDir, "Arbor's home folder")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintln(stderr, "arbor list: unexpected argument", strconv.Quote(fs.Arg(0)))
		return 2
	}
	agents, unseen, err := listAgents(configDir, stderr)
	if err != nil {
		fmt.Fprintln(stderr, "arbor list:", err)
		return 1
	}
	var out bytes.Buffer // the whole answer first: an error never leaves half a document
	if *asJSON {
		if err := json.NewEncoder(&out).Encode(listDoc{Version: listVersion, Agents: agents, Unseen: unseen}); err != nil {
			fmt.Fprintln(stderr, "arbor list:", err)
			return 1
		}
	} else {
		writeListText(&out, agents)
	}
	if _, err := stdout.Write(out.Bytes()); err != nil {
		return 1
	}
	return 0
}

// listAgents polls the agents once and returns them in the order the list
// draws them. A home that does not exist yet has no agents. The polls are the
// two of `arbor report --once`, so the list is as settled as the Agents view's.
func listAgents(configDir string, stderr io.Writer) ([]listAgent, []listUnseen, error) {
	home, err := arborHome(configDir)
	if err != nil {
		return nil, nil, err
	}
	if _, err := os.Stat(home); errors.Is(err, os.ErrNotExist) {
		return []listAgent{}, nil, nil
	} else if err != nil {
		return nil, nil, err
	}
	if err := findAgentPrograms(home, true); err != nil {
		return nil, nil, err
	}
	h, err := openListPoll(home, stderr)
	if err != nil {
		return nil, nil, err
	}
	defer h.Close()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	go func() {
		<-ctx.Done()
		h.Close() // cancels a claude call in flight
	}()
	rows, why, err := lookAtAgents(ctx, h)
	if err != nil {
		return nil, nil, err
	}
	var unseen []listUnseen
	if why != "" {
		unseen = []listUnseen{{Program: claudeProgramWord, Reason: why}}
		fmt.Fprintln(stderr, "arbor list: "+why+"; the other programs' agents are listed")
	}
	if !h.TmuxOK() {
		// Without tmux's answer every session would read as one in a terminal
		// and none as needing you. (No tmux server running is an answer, not
		// this.) With no session listed there is nothing to get wrong.
		for _, r := range rows {
			if r.Session != nil {
				return nil, nil, errors.New("could not ask tmux, so the agents' states can't be told (is tmux installed and working?)")
			}
		}
	}
	return listRows(rows), unseen, nil
}

// openListPoll sets up the read-only poll over every project's saved records.
func openListPoll(home string, stderr io.Writer) (*agentsview.Headless, error) {
	ws := workspace.Open(home)
	settings, err := keys.LoadSettings(filepath.Join(home, "settings.json"))
	if err != nil {
		return nil, fmt.Errorf("read settings.json: %w", err)
	}
	projects, err := ws.ListProjects()
	if err != nil {
		return nil, err
	}
	root, _ := os.Getwd()
	userHome, _ := os.UserHomeDir()
	open := reportProject(ws, root, userHome) // only which tree is the open one; the output order does not depend on it (sortListed)
	var trees []agentsview.ProjectTree
	for _, p := range projects {
		t, err := app.OpenTree(ws.SessionPath(p.ID)) // reads; a missing file is an empty tree
		if err != nil {
			fmt.Fprintf(stderr, "arbor list: left out the paused agents of %s: its saved session can't be read\n", p.Name)
			continue
		}
		pt := agentsview.ProjectTree{ID: p.ID, Name: p.Name, Tree: t}
		if p.ID == open.ID {
			trees = append([]agentsview.ProjectTree{pt}, trees...) // the open project's first, as the Agents view has it
		} else {
			trees = append(trees, pt)
		}
	}
	tree0 := tree.NewManager("Root") // the open project's own, when its saved session can't be read
	if len(trees) > 0 && trees[0].ID == open.ID {
		tree0 = trees[0].Tree
	}
	return agentsview.NewHeadless(ws, agentsview.HeadlessConfig{
		Project:    open,
		Tree:       tree0,
		Trees:      trees,
		UserHome:   userHome,
		PollEvery:  settings.PollEvery(),
		QuietAfter: settings.QuietAfter(),
		Claude:     claudecode.New(),
		Desk:       tmuxdesk.New(), // NewHeadless makes it read-only
	}), nil
}

// listRows keeps the rows that are one agent and puts them in the wire form.
func listRows(rows []agentsview.HeadlessRow) []listAgent {
	out := []listAgent{}
	for _, r := range rows {
		if a, ok := r.ListAgent(); ok {
			out = append(out, a)
		}
	}
	sortListed(out)
	return out
}

// sortListed puts the agents in the one order the output promises, whatever
// folder it runs in: by project name (agents in no project last), within a
// project the lead first, then by name; ties by tmux session, then position.
func sortListed(agents []listAgent) {
	slices.SortStableFunc(agents, func(a, b listAgent) int {
		if (a.Project == nil) != (b.Project == nil) {
			if a.Project == nil {
				return 1
			}
			return -1
		}
		if a.Project != nil {
			if c := cmp.Compare(strings.ToLower(a.Project.Name), strings.ToLower(b.Project.Name)); c != 0 {
				return c
			}
			if c := cmp.Compare(a.Project.Name, b.Project.Name); c != 0 {
				return c
			}
		}
		if (a.Position == "lead") != (b.Position == "lead") {
			if a.Position == "lead" {
				return -1
			}
			return 1
		}
		if c := cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)); c != 0 {
			return c
		}
		if c := cmp.Compare(a.Name, b.Name); c != 0 {
			return c
		}
		return cmp.Compare(a.TmuxSession, b.TmuxSession)
	})
}

// writeListText prints one line per agent: its project ("Other" for an agent in
// no project), its name and its state in words. No colours and no
// escape codes, so it reads the same on a terminal and in a pipe.
func writeListText(w io.Writer, agents []listAgent) {
	if len(agents) == 0 {
		fmt.Fprintln(w, "No agents.")
		return
	}
	project := func(a listAgent) string {
		if a.Project == nil {
			return "Other"
		}
		return a.Project.Name
	}
	pw, nw := 0, 0
	for _, a := range agents {
		pw, nw = max(pw, len([]rune(project(a)))), max(nw, len([]rune(a.Name)))
	}
	need := 0
	for _, a := range agents {
		role := ""
		if a.Position == "lead" || a.Position == "specialist" {
			role = "  (" + a.Position + ")"
		}
		fmt.Fprintf(w, "%s  %s  %s%s\n", pad(project(a), pw), pad(a.Name, nw), strings.ReplaceAll(a.State, "_", " "), role)
		if a.NeedsYou {
			need++
		}
	}
	needs := strconv.Itoa(need) + " need you"
	if need == 1 {
		needs = "1 needs you"
	}
	fmt.Fprintf(w, "%s, %s\n", plural(len(agents), "agent"), needs)
}

// plural is "1 agent", "7 agents".
func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return strconv.Itoa(n) + " " + word + "s"
}

// pad fills s with spaces on the right up to width runes.
func pad(s string, width int) string {
	if n := width - len([]rune(s)); n > 0 {
		return s + strings.Repeat(" ", n)
	}
	return s
}
