// Command arbor is the agent desk: a terminal screen that lists and manages
// Claude Code and Codex agents running in tmux.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/app"
	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/hooks"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/llm/opencodep"
	"github.com/michaelnkr808/arbor/internal/machines"
	"github.com/michaelnkr808/arbor/internal/notify"
	"github.com/michaelnkr808/arbor/internal/selfupdate"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func main() {
	// `arbor statusline` is the status line command of the Claude agents
	// Arbor starts: it saves the usage figures. Also checked before the flags.
	exitIfStatusLine(os.Args[1:])
	exitIfCodexTurn(os.Args[1:])
	exitIfAct(os.Args[1:])
	// What a first start outside tmux found about its terminal, for the
	// first-run offer (firstrun.go); nothing Arbor starts inherits it.
	offerFrom := takeOfferEnv()
	updatedFrom := takeUpdatedEnv()
	session := flag.String("session", "", "save this session to an explicit file instead of the project's own")
	configDir := flag.String("config-dir", "", "Arbor's home folder: settings and all saved data (default: your user config folder, under arbor)")
	noTmux := flag.Bool("no-tmux", false, "do not start inside tmux (the live view, which shows agents beside Arbor, needs tmux)")
	showVersion := flag.Bool("version", false, "print the version and exit")
	update := flag.Bool("update", false, "update Arbor to the newest version and exit (the same as arbor update)")
	flag.Parse()
	if *showVersion {
		printVersion(*configDir, isTerminal(os.Stdout) && isTerminal(os.Stderr), os.Stdout, os.Stderr)
		return
	}
	if *update {
		os.Exit(runUpdate(flag.Args(), *configDir, os.Stdout, os.Stderr))
	}

	// The headless subcommands of machines (report.go, attach.go): no TUI, no
	// tmux self-start.
	switch flag.Arg(0) {
	case "update":
		os.Exit(runUpdate(flag.Args()[1:], *configDir, os.Stdout, os.Stderr))
	case "report":
		os.Exit(runReport(flag.Args()[1:], *configDir, os.Stdout, os.Stderr))
	case "attach":
		home, _ := arborHome(*configDir) // "" when not found: no put-back is asked for
		os.Exit(runAttach(flag.Args()[1:], os.Stderr, realAttachOps(home)))
	case "waiting": // one line for a tmux status line (waiting.go)
		os.Exit(runWaiting(flag.Args()[1:], *configDir, time.Now(), os.Stdout, os.Stderr))
	case "next": // go to the next agent that needs you (next.go)
		home, err := arborHome(*configDir)
		if err != nil {
			fmt.Fprintln(os.Stderr, "arbor next:", err)
			os.Exit(1)
		}
		os.Exit(runNext(flag.Args()[1:], os.Stderr, realNextOps(home)))
	case "check": // an outside review of a pull request, posted as a comment (check.go)
		home, err := arborHome(*configDir)
		if err != nil {
			fmt.Fprintln(os.Stderr, "arbor check:", err)
			os.Exit(1)
		}
		os.Exit(runCheck(flag.Args()[1:], os.Stdout, os.Stderr, realCheckOps(home)))
	case "mcp": // the MCP servers Arbor hands to its Claude agents (mcp.go)
		home, err := arborHome(*configDir)
		if err != nil {
			fmt.Fprintln(os.Stderr, "arbor mcp:", err)
			os.Exit(1)
		}
		code := runMCP(flag.Args()[1:], os.Stdout, os.Stderr, realMCPOps(home))
		loginShells.end()
		os.Exit(code)
	case "list": // the agents as lines or JSON, read-only (list.go)
		os.Exit(runList(flag.Args()[1:], *configDir, os.Stdout, os.Stderr))
	case "setup": // the checklist of existing Claude work to bring in (setup.go)
		// The same PATH repair a plain start makes, so the checklist finds
		// what Arbor itself would find.
		_ = repairPath(append(startNeeds(os.Getenv), "claude"))
		sys, err := realSetupSystem(*configDir)
		if err != nil {
			fmt.Fprintln(os.Stderr, "arbor setup:", err)
			os.Exit(1)
		}
		os.Exit(runSetup(flag.Args()[1:], os.Stdout, os.Stderr, sys))
	case "send":
		home, err := arborHome(*configDir)
		if err != nil {
			fmt.Fprintln(os.Stderr, "arbor send:", err)
			os.Exit(1)
		}
		os.Exit(runSend(flag.Args()[1:], os.Stdin, os.Stdout, os.Stderr, realRequestOps(home)))
	case "specialist", "identity", "craft", "worker": // a lead asks the owner for a specialist or a new identity (specialist.go), or a lead or specialist for a worker (worker.go); "craft" is the old spelling of "identity"
		home, err := arborHome(*configDir)
		if err != nil {
			fmt.Fprintln(os.Stderr, "arbor "+flag.Arg(0)+":", err)
			os.Exit(1)
		}
		os.Exit(requestCommand(flag.Arg(0))(flag.Args()[1:], os.Stdout, os.Stderr, realRequestOps(home)))
	}
	selfArgs := os.Args[1:]
	if flag.Arg(0) == "desk" {
		// The desk for another computer (desk.go): this computer's running
		// desk, else plain arbor in the home folder.
		code, fallback := runDesk(flag.Args()[1:], os.Stderr, realDeskOps())
		if !fallback {
			os.Exit(code)
		}
		if home, err := os.UserHomeDir(); err == nil {
			_ = os.Chdir(home)
		}
		selfArgs = withoutDesk(os.Args[1:], flag.NArg())
	}

	// Outside tmux, run again inside a tmux session. The second
	// Arbor gets the same arguments and sees TMUX, so it never nests.
	var tmuxNotice string
	if exe, err := selfPath(); err == nil && onTerminal() {
		// A bare PATH (a shell that was not a login shell) may not have tmux
		// (or, over ssh, claude): ask the login shell for its PATH
		// (pathfix.go). Still missing is not an error here: Arbor then starts
		// without tmux and says so, or says claude is not installed.
		_ = repairPath(startNeeds(os.Getenv))
		tmuxBin := "tmux"
		if found, err := exec.LookPath("tmux"); err == nil {
			tmuxBin = found
		}
		cwd, _ := os.Getwd() // the same folder run uses to pick the project
		start := mainSelfStart(selfArgs, *noTmux, cwd, exe, isTerminal(os.Stdin), isTerminal(os.Stdout))
		start.Tmux = realTmux(tmuxBin)
		asks := wantsOffer(flag.Args(), isTerminal(os.Stdin), isTerminal(os.Stdout))
		plan, notice, refuse := start.planOffering(asks, realTmuxOffer())
		tmuxNotice = notice
		if refuse != "" {
			fmt.Fprintln(os.Stderr, "arbor:", refuse)
			os.Exit(1)
		}
		if plan != nil {
			if old := start.oldTmux(); old != "" {
				fmt.Fprintln(os.Stderr, "arbor:", old)
			}
			os.Exit(runTmux(plan))
		}
		if os.Getenv("TMUX") != "" {
			tmuxNotice = start.oldTmux()
		}
		start.mouseOn()
	}

	// The first time plain "arbor" runs in an unused Arbor home, with a
	// person at the terminal: offer to bring existing Claude Code work in
	// (firstrun.go). Here, in the process that runs the screen, so it is
	// asked once; a first start outside tmux said in OfferEnv whether its
	// own terminal had a person at it.
	seedIfNew := seedIfNewInstall(*configDir)
	if ok, relaunched := offerAllowed(offerFrom, flag.Args(), isTerminal(os.Stdin), isTerminal(os.Stdout)); ok {
		quit, note := offerSetupOnFirstRun(*configDir, relaunched)
		if quit {
			loginShells.end()
			os.Exit(130) // Ctrl-C at the question: nothing was written
		}
		tmuxNotice = strings.Join(slices.DeleteFunc([]string{tmuxNotice, note}, func(s string) bool { return s == "" }), "; ")
	}
	seedIfNew()
	if note := updatedNote(updatedFrom, versionString()); note != "" {
		tmuxNotice = note
	}
	updates := startUpdates(*configDir, flag.Args(), isTerminal(os.Stdin) && isTerminal(os.Stdout))
	again, err := run(*session, *configDir, tmuxNotice, updates)
	loginShells.end()
	if again && err == nil {
		if reopen(updates) != nil {
			fmt.Fprintln(os.Stderr, "arbor: updated, but it could not reopen itself: run arbor again")
			os.Exit(1)
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "arbor:", err)
		os.Exit(1)
	}
}

func seedIfNewInstall(configDir string) func() {
	home, err := arborHome(configDir)
	if err != nil || !freshHome(home) {
		return func() {}
	}
	return func() { _ = keys.SeedSettings(filepath.Join(home, "settings.json")) }
}

// mainSelfStart is the start inside tmux of plain arbor: its own arguments,
// and, for the first-run offer, whether its input and output are a terminal
// (handed to the Arbor it starts as OfferEnv). The caller adds the tmux.
func mainSelfStart(args []string, noTmux bool, cwd, exe string, stdinTerminal, stdoutTerminal bool) selfStart {
	return selfStart{Args: args, NoTmux: noTmux, Cwd: cwd, Exe: exe, Environ: os.Environ(),
		Offer:    offerHandoff(stdinTerminal, stdoutTerminal),
		LookPath: exec.LookPath}
}

// run builds the tree, runs the interface until the user quits, and reports
// any error from saving.
func run(sessionPath, configDir, startNote string, updates *selfupdate.Updater) (again bool, err error) {
	// The folder Arbor was started in decides which project opens. If it
	// cannot be found, root is "" and Personal opens instead.
	root, _ := os.Getwd()
	userHome, _ := os.UserHomeDir()
	model, err := buildModel(startOptions{
		sessionPath: sessionPath,
		configDir:   configDir,
		root:        root,
		userHome:    userHome,
		startNote:   startNote,
	})
	if err != nil {
		return false, err
	}
	model.EnableUpdates(updates)

	// Shutdown runs on every way out of this function (normal quit, an error,
	// SIGTERM, a panic that gets recovered above us): worker commands run in
	// their own process groups, so nothing else would stop them.
	defer func() {
		model.Shutdown()
		if note := model.QuitNote(); note != "" {
			fmt.Fprintln(os.Stderr, note)
		}
	}()
	// Stop asking Claude Code for its sessions. The sessions themselves keep
	// running after Arbor quits: they belong to Claude Code.
	defer model.StopClaude()
	// Stop the other machines' reports: every ssh Arbor started ends with it.
	defer model.StopMachines()
	go opencodep.CleanLeftovers(context.Background(), "", "opencode")

	// Ask the terminal for its own colours, once, right before bubbletea
	// takes the keyboard (internal/ui/termask.go), and only when the answer
	// will be used: the Theme is the terminal one and there is no kitty theme
	// file. Only here, the interactive desk on a terminal: report, attach,
	// next, waiting and the status line never ask. StartModel gives Arbor the
	// keys typed while it listened before any typed later, and keeps an answer
	// that comes too late from being read as keys.
	var answer ui.TermAnswer
	if model.WantsTerminalColours() {
		answer = ui.AskTerminal(os.Stdin, os.Stdout, os.Getenv("TERM"), ui.TermAskTimeout)
		ui.SetTerminalColours(answer.Colours)
	}

	// WithMouseCellMotion turns on mouse events: the wheel (trackpad
	// scrolling) and clicks.
	// WithAltScreen draws on a separate screen, so the terminal is restored
	// when Arbor exits. ui.Program adds Arbor's keyboard: a sequence Bubble
	// Tea does not know (Shift+Enter as a key of its own, DA1's answer) is
	// copied out of its input buffer, and, when stdin is a terminal, the next
	// keys are not read into that buffer before the copy is made
	// (ui/csimsg.go, ui/gatedinput.go).
	out := ui.NewLockedOutput(os.Stdout)
	model.ShowLogos(out)
	defer model.StopLogos()
	prog := ui.Program(ui.StartModel(model, answer, time.Now), tea.WithAltScreen(), tea.WithMouseCellMotion(), tea.WithOutput(out))

	// Bubbletea already turns SIGINT and SIGTERM into a clean return from Run.
	// SIGHUP (the terminal window closing) is not covered, so forward it.
	hup := make(chan os.Signal, 1) // a buffered channel: Notify never blocks on it
	signal.Notify(hup, syscall.SIGHUP)
	defer signal.Stop(hup)
	go func() {
		if _, ok := <-hup; ok {
			prog.Quit()
		}
	}()

	if _, err := prog.Run(); err != nil {
		return false, err
	}
	model.Shutdown()
	return model.Reopen(), model.SaveErr()
}

// startOptions is everything buildModel needs to know about how Arbor was
// started. Grouping it in a struct keeps the call readable and lets tests set
// only the fields they care about.
type startOptions struct {
	sessionPath string // explicit --session file; "" means the project's own session
	configDir   string // Arbor's home folder; "" means the default one
	root        string // the folder Arbor was started in; "" if unknown
	userHome    string // the user's own home folder
	startNote   string // a one-line notice for the status bar, "" for none (such as "tmux isn't installed")
}

// buildModel makes the app model. It opens the project for the starting
// folder, loads that project's tree, and loads the saved settings.
func buildModel(opts startOptions) (*app.Model, error) {
	home, err := arborHome(opts.configDir)
	if err != nil {
		return nil, err
	}
	ws := workspace.Open(home)
	project, note := pickProject(ws, opts.root, opts.userHome)

	// Other Arbor windows may have the same project open: no lock is taken
	// here. Each change is made and saved under the project's lock, for one
	// message at a time (internal/app/projectlock.go).

	// An explicit --session file replaces the project's own session file for
	// this run. The project is still opened, so the file tools still work.
	sessionPath := opts.sessionPath
	if sessionPath == "" {
		sessionPath = ws.SessionPath(project.ID)
	}
	manager, err := app.OpenTree(sessionPath)
	if err != nil {
		return nil, err
	}
	settingsPath := filepath.Join(home, "settings.json")
	settings, err := keys.LoadSettings(settingsPath)
	if err != nil {
		return nil, err
	}
	model := app.New(manager, sessionPath, app.Home{Workspace: ws, Project: project, UserHome: opts.userHome}, settings, settingsPath)
	// The built-in roles (Lead, Worker, Reviewer, Fold), each
	// written once. The Lead names the lead prompt file when there is one; a
	// new user has none, and gets the starter Lead whose prompt is its body.
	if _, err := ws.WriteRoleExamples(workspace.StarterLeadPromptFile(settings.LeadPrompt(), opts.userHome)); err != nil {
		model.AddNotice("Could not write the example identities: " + err.Error())
	}
	model.CheckRoles()
	if opts.sessionPath != "" {
		model.SetSessionOverride()
	}
	if note != "" {
		model.AddNotice(note)
	}
	if opts.startNote != "" {
		model.AddNotice(opts.startNote)
	}

	// Claude Code support: the client finds the claude program on PATH and
	// removes the AI key variables from everything it runs.
	model.EnableClaude(claudecode.New())
	// The desk: finds which tmux session hosts each agent, starts agents in
	// named tmux sessions and jumps into them. It removes the AI key
	// variables from everything it runs.
	desk := tmuxdesk.New()
	desk.OpenCodeConfigDir = filepath.Join(ws.Home(), "opencode")
	if exe, err := selfPath(); err == nil {
		if abs, err := filepath.Abs(ws.Home()); err == nil {
			desk.ReportExe, desk.ReportHome = reportExePath(exe, exec.LookPath, os.Args[0]), abs
			tmuxdesk.MailRoot = filepath.Join(abs, workspace.MailDropDir)
		}
	}
	model.EnableDesk(desk)
	// Claude agents report the usage figures back through `arbor statusline`
	// (internal/usagehook), writing to this same home.
	if exe, err := selfPath(); err == nil {
		tmuxdesk.StatusLineExe = exe
		tmuxdesk.StatusLineConfigDir = ""
		if opts.configDir != "" {
			if abs, err := filepath.Abs(opts.configDir); err == nil {
				tmuxdesk.StatusLineConfigDir = abs
			}
		}
	}
	// Arbor's MCP servers (mcp.json in its home) go to every Claude agent it
	// starts, by file (internal/tmuxdesk mcp.go, docs/reference/mcp.md).
	enableMCP(ws)
	agentsview.EnableHelpers(context.Background(), ws, opts.userHome)
	go desk.FinishHelperWatches(tmuxdesk.HelpersDir)
	// The bell and macOS notifications for agents that need you.
	model.EnableNotify(notify.New())
	// The person's event hooks: the programs hooks.json in Arbor's home names
	// (docs/reference/hooks.md). With no hooks.json nothing ever runs.
	hookDir := ws.Home()
	if abs, err := filepath.Abs(hookDir); err == nil {
		hookDir = abs
	}
	model.EnableHooks(hooks.New(hookDir, hooks.CleanEnv()))
	// The other computers saved in machines.json: one ssh each runs their
	// `arbor report`, and the list shows their agents at its end.
	model.EnableMachines(machines.NewFleet(machines.Config{}))
	return model, nil
}

// arborHome is the Arbor home folder: configDir if given, else the default
// folder under the user's config folder.
func arborHome(configDir string) (string, error) {
	if configDir != "" {
		return configDir, nil
	}
	return workspace.DefaultHome()
}

// pickProject chooses the project to open for the folder Arbor started in.
// Started in the user's home folder, in "/" or when the folder is unknown it
// is Personal; started inside a .git folder it is Personal with a note;
// otherwise it is the folder's project, added to the list if new. The
// returned text is a note for the status line, empty when all went well.
func pickProject(ws *workspace.Workspace, root, userHome string) (workspace.Project, string) {
	if root == "" {
		return app.PersonalProject(), "Could not find the current folder, so Personal is open."
	}
	if app.IsHomeOrRoot(root, userHome) {
		return app.PersonalProject(), ""
	}
	if reason := app.FolderRefusal(root, userHome); reason != "" {
		return app.PersonalProject(), "Started in a folder that can't be a project, so Personal is open. " + reason
	}
	project, err := ws.AddProject(root)
	if err == nil {
		return project, ""
	}
	// AddProject can fail after the project was added (copying an old
	// .arbor/session.json went wrong). Then the project is still listed, so
	// open it and show the reason.
	if found, ok, _ := ws.FindProject(root); ok {
		return found, err.Error()
	}
	return app.PersonalProject(), "Could not open this folder as a project (" + err.Error() + "), so Personal is open."
}
