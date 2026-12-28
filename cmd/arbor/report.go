package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/app"
	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/machines"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// `arbor report`: the remote side of machines (internal/machines).
//
// The idea in plain words: another computer's Arbor runs `ssh this-mac arbor
// report` and reads what it prints. The report runs the same Agents poll the
// TUI runs (agentsview.Headless) and prints the list it found as one JSON line
// per poll, a whole snapshot every time, also when nothing changed, so the
// lines double as a heartbeat. It only reads: it writes nothing to the Arbor
// home or ~/.claude, sends no notification, and
// runs only the tmux commands that read. It is safe beside a running Arbor.

// reportSettle is the pause between the two polls of --once. Some parts of
// the poll run every other poll (the worktrees on odd polls, the quiet check
// on even ones), so the list is as settled as the TUI's after two.
var reportSettle = 500 * time.Millisecond

// runReport is `arbor report [--once] [--config-dir dir]`. configDir is the
// --config-dir given before "report". It returns the exit status.
func runReport(args []string, configDir string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("arbor report", flag.ContinueOnError)
	fs.SetOutput(stderr)
	once := fs.Bool("once", false, "print one snapshot, once the list has settled, and exit")
	fs.StringVar(&configDir, "config-dir", configDir, "Arbor's home folder")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintln(stderr, "arbor report: unexpected argument", strconv.Quote(fs.Arg(0)))
		return 2
	}
	home, err := arborHome(configDir)
	if err == nil {
		err = findReportPrograms(home)
	}
	if err != nil {
		fmt.Fprintln(stderr, "arbor report:", err)
		return 1
	}
	h, err := openHeadless(configDir)
	if err != nil {
		fmt.Fprintln(stderr, "arbor report:", err)
		return 1
	}
	defer h.Close()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	go func() {
		<-ctx.Done()
		h.Close() // cancels a claude call in flight
	}()
	host, _ := os.Hostname()

	if *once {
		rows, why, err := lookAtAgents(ctx, h)
		if ctx.Err() != nil {
			return 0
		}
		if err != nil {
			fmt.Fprintln(stderr, "arbor report:", err)
			return 1
		}
		if why != "" {
			fmt.Fprintln(stderr, "arbor report: "+why+"; the other programs' agents are reported")
		}
		if err := machines.Encode(stdout, reportWithNote(snapshot(host, rows), agentPrograms.lastUnread(time.Now()))); err != nil {
			fmt.Fprintln(stderr, "arbor report:", err)
			return 1
		}
		return 0
	}
	for {
		if !onPath(claudeProgramWord) || agentPrograms.due() {
			if err := findReportPrograms(home); ctx.Err() != nil {
				return 0
			} else if err != nil {
				fmt.Fprintln(stderr, "arbor report:", err)
				return 1
			}
		}
		h.HurryClaude(claudeFirstTry)
		h.Poll() // a failed poll keeps the last list, as the TUI does
		if ctx.Err() != nil {
			return 0
		}
		if err := machines.Encode(stdout, reportWithNote(snapshot(host, h.Rows()), claudeDoubt(h))); err != nil {
			return 1 // the reader went away (or the line was refused): stop
		}
		select {
		case <-ctx.Done():
			return 0
		case <-time.After(h.PollDelay()):
		}
	}
}

// openHeadless sets up the headless poll on the Arbor home, reading only.
// The project the list puts first is the one the TUI would open in this
// folder, except that a folder that is not a project yet stays Personal (the
// TUI would add it, which is a write).
func openHeadless(configDir string) (*agentsview.Headless, error) {
	home, err := arborHome(configDir)
	if err != nil {
		return nil, err
	}
	ws := workspace.Open(home)
	settings, err := keys.LoadSettings(filepath.Join(home, "settings.json"))
	if err != nil {
		return nil, fmt.Errorf("read settings.json: %w", err)
	}
	root, _ := os.Getwd()
	userHome, _ := os.UserHomeDir()
	project := reportProject(ws, root, userHome)
	t, err := app.OpenTree(ws.SessionPath(project.ID)) // reads; a missing file is an empty tree
	if err != nil {
		t = tree.NewManager("Root") // a damaged session file: list without its paused agents
	}
	saved := savedTrees{ws: ws}
	return agentsview.NewHeadless(ws, agentsview.HeadlessConfig{
		Project:    project,
		Tree:       t,
		SkipTrees:  saved.all,
		UserHome:   userHome,
		PollEvery:  settings.PollEvery(),
		QuietAfter: settings.QuietAfter(),
		Claude:     claudecode.New(),
		Desk:       tmuxdesk.New(), // NewHeadless makes it read-only
	}), nil
}

// reportProject is pickProject without the writes: a folder that is already a
// project opens it; anything else is Personal.
func reportProject(ws *workspace.Workspace, root, userHome string) workspace.Project {
	if root == "" || app.IsHomeOrRoot(root, userHome) || app.FolderRefusal(root, userHome) != "" {
		return app.PersonalProject()
	}
	if p, ok, err := ws.FindProject(root); err == nil && ok {
		return p
	}
	return app.PersonalProject()
}

// snapshot puts the rows into the wire format: every text cleaned to the
// limits, every id unique, a pane only when it is a pane id.
func snapshot(host string, rows []agentsview.HeadlessRow) machines.Snapshot {
	s := machines.Snapshot{
		Version: machines.Version,
		Host:    machines.Clean(host, machines.MaxHost),
		Time:    time.Now().UTC(),
		Rows:    make([]machines.Row, 0, min(len(rows), machines.MaxRows)),

		AllPanes: true,
	}
	seen := map[string]int{}
	for _, r := range rows {
		if len(s.Rows) == machines.MaxRows {
			break
		}
		c := func(text string) string { return machines.Clean(text, machines.MaxString) }
		id := r.Key
		if id == "" {
			id = "note:" + r.ProjectID // the faint note under an empty heading
		}
		id = c(id)
		if n := seen[id]; n > 0 {
			seen[id] = n + 1
			id = c(id + "#" + strconv.Itoa(n+1))
		} else {
			seen[id] = 1
		}
		pane := r.Pane
		if !machines.ValidPane(pane) {
			pane = ""
		}
		s.Rows = append(s.Rows, machines.Row{
			ID: id, Ident: c(r.Ident), Project: c(r.ProjectName), Runtime: c(r.Runtime),
			Heading: r.Head, CrewWorker: r.Worker || r.WorkersGroup || r.FinishedGroup, Outside: r.Outside != nil,
			Pane:   pane,
			Header: r.Header, Name: c(r.Name), Indent: c(r.Indent), Fold: c(r.Fold),
			Summary: c(r.Summary), ShortSummary: c(r.ShortSummary), ShortName: c(r.ShortName),
			Title: c(r.Title), State: c(r.State), Age: c(r.Age), Tag: c(r.Tag), Mark: c(r.Mark),
			Warn: r.Warn, Dim: r.Dim, Context: c(r.Context), Compacted: r.Compacted, Cold: r.Cold,
			Asked: r.Asked, Label: c(r.Label),
			Catch: c(r.Catch), CatchAge: c(r.CatchAge), Last: c(r.Last),
		})
	}
	return s
}
