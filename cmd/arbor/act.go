package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"slices"
	"strconv"
	"syscall"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/app"
	"github.com/michaelnkr808/arbor/internal/machines"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

type actAgent struct {
	Row     machines.Row
	Target  tmuxdesk.Target
	Program string
	Why     string
}

type actOps interface {
	Agents(ctx context.Context) ([]actAgent, error)
	Lock(ctx context.Context) (release func(), err error)
	Reply(ctx context.Context, t tmuxdesk.Target, program, text string) (cut bool, err error)
	Screen(ctx context.Context, pane string) (string, error)
	Answer(ctx context.Context, t tmuxdesk.Target, p tmuxdesk.Prompt, n int) (string, error)
	CloseAgent(ctx context.Context, pane, id, name string) (done bool, said string)
	Release()
}

var actLockWait = 5 * time.Second

func exitIfAct(args []string) {
	if len(args) > 0 && args[0] == machines.ActWord {
		os.Exit(runAct(args[1:], os.Stdin, os.Stdout, os.Stderr, openActOps))
	}
}

func runAct(args []string, stdin io.Reader, stdout, stderr io.Writer, open func(configDir string) (actOps, error)) int {
	fs := flag.NewFlagSet("arbor "+machines.ActWord, flag.ContinueOnError)
	fs.SetOutput(stderr)
	configDir := fs.String("config-dir", "", "Arbor's home folder")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintln(stderr, "arbor "+machines.ActWord+": unexpected argument", strconv.Quote(fs.Arg(0)))
		return 2
	}
	answer := func(r machines.ActResult) int {
		if err := machines.EncodeResult(stdout, r); err != nil {
			fmt.Fprintln(stderr, "arbor "+machines.ActWord+":", err)
			return 1
		}
		return 0
	}
	refuse := func(why string) int { return answer(machines.ActResult{Said: why}) }

	line, err := readActLine(stdin)
	if err != nil {
		return refuse("could not read the request: " + err.Error())
	}
	req, err := machines.DecodeRequest(line)
	if err != nil {
		return refuse("could not read the request: " + err.Error())
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	if req.Act == machines.ActChoices || req.Act == machines.ActStart {
		home, err := actStartHome(*configDir)
		if err != nil {
			return refuse(err.Error())
		}
		return answer(startThroughDesk(ctx, home, req, time.Now))
	}
	ops, err := open(*configDir)
	if err != nil {
		return refuse(err.Error())
	}
	defer ops.Release()
	return answer(doAct(ctx, ops, req))
}

func readActLine(r io.Reader) ([]byte, error) {
	br := bufio.NewReaderSize(io.LimitReader(r, machines.MaxActLine+2), 64<<10)
	var line []byte
	for {
		frag, err := br.ReadSlice('\n')
		line = append(line, frag...)
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		if err != nil && !(errors.Is(err, io.EOF) && len(line) > 0) {
			return nil, err
		}
		if len(line) > machines.MaxActLine+1 {
			return nil, errors.New("the request is longer than the limit")
		}
		return line, nil
	}
}

func doAct(ctx context.Context, ops actOps, req machines.ActRequest) machines.ActResult {
	refused := func(why string) machines.ActResult { return machines.ActResult{Said: why} }
	agents, err := ops.Agents(ctx)
	if err != nil {
		return refused("could not list the agents: " + err.Error())
	}
	var a *actAgent
	paneSeen := false
	for i := range agents {
		if agents[i].Row.Pane != req.Pane {
			continue
		}
		paneSeen = true
		if agents[i].Row.ID == req.ID {
			a = &agents[i]
			break
		}
	}
	switch {
	case a == nil && paneSeen:
		return refused("the agent in pane " + req.Pane + " is not the one you picked any more; look again")
	case a == nil:
		why := "pane " + req.Pane + " is not one of the agents there"
		if u, ok := ops.(interface{ Unseen() string }); ok && u.Unseen() != "" {
			why += " that can be seen: " + u.Unseen()
		}
		return refused(why)
	case a.Why != "":
		return refused(a.Why)
	}
	name := a.Row.Name
	if name == "" {
		name = a.Target.Session
	}
	switch req.Act {
	case machines.ActReply:
		release, err := ops.Lock(ctx)
		if err != nil {
			return refused(lockFailure(err))
		}
		defer release()
		cut, err := ops.Reply(ctx, a.Target, a.Program, req.Text)
		if errors.Is(err, tmuxdesk.ErrPasteTried) {
			return machines.ActResult{Said: "the reply to " + name + " may have arrived: " + err.Error(), Arrived: machines.ActArrivedMaybe}
		}
		if err != nil {
			return machines.ActResult{Said: "nothing sent to " + name + ": " + err.Error(), Arrived: machines.ActArrivedNo}
		}
		said := "sent to " + name
		if cut {
			said += " (cut to fit)"
		}
		return machines.ActResult{Done: true, Said: said}
	case machines.ActPrompt:
		kind := programs.ByProgram(a.Program)
		if why := agentsview.NoDigits(kind); why != "" {
			return refused(why)
		}
		p, err := readPrompt(ctx, ops, a)
		if err != nil {
			return refused("could not read " + name + "'s screen: " + err.Error())
		}
		if !agentsview.TakesDigit(kind, p) {
			if why := agentsview.CardRefusal(kind, p); why != "" {
				return refused(why)
			}
			return refused(name + " is not asking a numbered question")
		}
		above, subject, why := wholeQuestion(req, p)
		if why != "" {
			return refused(why)
		}
		r := machines.ActResult{Done: true, Said: name + " asks", Block: p.Block, Above: above, Subject: subject}
		for _, o := range p.Options {
			if len(r.Options) < machines.MaxActOptions && o.Number >= 1 && o.Number <= 9 {
				r.Options = append(r.Options, machines.ActOption{Number: o.Number, Label: o.Label})
			}
		}
		return r
	case machines.ActAnswer:
		kind := programs.ByProgram(a.Program)
		if why := agentsview.NoDigits(kind); why != "" {
			return refused(why)
		}
		release, err := ops.Lock(ctx)
		if err != nil {
			return refused(lockFailure(err))
		}
		defer release()
		p, err := readPrompt(ctx, ops, a)
		if err != nil {
			return refused("could not read " + name + "'s screen: " + err.Error())
		}
		if !agentsview.TakesDigit(kind, p) || p.Block != req.Block {
			return refused("the question on " + name + "'s screen changed; look again")
		}
		if _, _, why := wholeQuestion(req, p); why != "" {
			return refused(why)
		}
		if p.Label(req.Choice) == "" {
			return refused("the question has no option " + strconv.Itoa(req.Choice))
		}
		label, err := ops.Answer(ctx, a.Target, p, req.Choice)
		if err != nil {
			return refused("nothing chosen for " + name + ": " + err.Error())
		}
		return machines.ActResult{Done: true, Said: "answered " + name + ": " + label}
	case machines.ActClose:
		done, said := ops.CloseAgent(ctx, req.Pane, req.ID, name)
		return machines.ActResult{Done: done, Said: said}
	}
	return refused("that is not an action")
}

func wholeQuestion(req machines.ActRequest, p tmuxdesk.Prompt) (above []string, subject int, why string) {
	above, whole := p.WholeAbove()
	if subject = p.Subject(); subject == 0 {
		subject = len(above)
	}
	changed := func(l string) bool { return machines.Clean(l, machines.MaxString) != l }
	if !whole || len(above) == 0 || len(above) > machines.MaxActAbove || slices.ContainsFunc(above, changed) ||
		slices.ContainsFunc(p.Options, func(o tmuxdesk.Option) bool { return changed(o.Label) }) {
		return nil, 0, "what " + p.Program().Name + " wants to do can't be shown whole on another computer; press Enter on it and answer in its pane"
	}
	if !req.Subject && (p.Subject() > 0 || cutByOlder(above, p.Options)) {
		return nil, 0, "update Arbor on the computer you ask from: its version can't show all of what " + p.Program().Name + " wants to do"
	}
	return above, subject, ""
}

const (
	olderColumns = 78
	olderRows    = 20
)

func cutByOlder(above []string, options []tmuxdesk.Option) bool {
	rows := slices.Clone(above)
	for _, o := range options {
		rows = append(rows, "  "+strconv.Itoa(o.Number)+". "+o.Label)
	}
	return len(rows) > olderRows || slices.ContainsFunc(rows, func(l string) bool { return ansi.StringWidth(l) > olderColumns })
}

func readPrompt(ctx context.Context, ops actOps, a *actAgent) (tmuxdesk.Prompt, error) {
	screen, err := ops.Screen(ctx, a.Target.PaneID)
	if err != nil {
		return tmuxdesk.Prompt{}, err
	}
	p := tmuxdesk.ParsePromptFor(a.Program, screen)
	p.PaneID = a.Target.PaneID
	return p, nil
}

func lockFailure(err error) string {
	if workspace.IsTypingBusy(err) {
		return "another Arbor window there is typing into an agent; try again in a moment"
	}
	return "could not take the typing lock: " + err.Error()
}

func actTarget(r agentsview.HeadlessRow, pane string) (tmuxdesk.Target, string, string) {
	kind := programs.ByRuntime(r.Runtime)
	if r.NodeID != "" {
		kind = programs.ByRuntime(r.RecordRuntime)
	}
	switch {
	case r.Head || r.Header || r.Worker || r.WorkersGroup || r.FinishedGroup:
		return tmuxdesk.Target{}, "", "that row is not an agent of its own; act on its lead"
	case r.NodeID != "" && !kind.Allows(programs.Reply):
		return tmuxdesk.Target{}, "", kind.Rule(programs.Reply).Reason
	case r.Worktree != "" || r.NodeID != "" || r.ProjectID == agentsview.RecentKey:
		return tmuxdesk.Target{}, "", "that agent is not running in a tmux session"
	case !kind.Allows(programs.Reply):
		return tmuxdesk.Target{}, "", kind.Rule(programs.Reply).Reason
	case !machines.ValidPane(pane) || r.TmuxName == "":
		return tmuxdesk.Target{}, "", "Arbor can't tell which pane that agent is in"
	case !kind.IsClaudeCode():
		return tmuxdesk.Target{PaneID: pane, Session: r.TmuxName, RecordPID: r.RecordPID, RecordStart: r.RecordStart}, kind.Program, ""
	case r.Session == nil || r.Session.PID <= 1:
		return tmuxdesk.Target{}, "", "that's one of the terminals there; Arbor only answers agents it found in tmux"
	}
	return tmuxdesk.Target{PaneID: pane, Session: r.TmuxName, PID: r.Session.PID}, kind.Program, ""
}

type realActOps struct {
	h    *agentsview.Headless
	desk *tmuxdesk.Desk
	ws   *workspace.Workspace
	home string
}

func openActOps(configDir string) (actOps, error) {
	home, err := arborHome(configDir)
	if err != nil {
		return nil, err
	}
	if err := findAgentPrograms(home, false); err != nil {
		return nil, err
	}
	h, err := openHeadless(configDir)
	if err != nil {
		return nil, err
	}
	desk := tmuxdesk.New()
	h.GuardParked(desk)
	return &realActOps{h: h, desk: desk, ws: workspace.Open(home), home: home}, nil
}

func (o *realActOps) Agents(ctx context.Context) ([]actAgent, error) {
	rows, unseen, err := lookAtAgents(ctx, o.h)
	if err != nil {
		return nil, err
	}
	host, _ := os.Hostname()
	snap := snapshot(host, rows)
	out := make([]actAgent, 0, len(snap.Rows))
	for i, sr := range snap.Rows {
		t, program, why := actTarget(rows[i], sr.Pane)
		if why == "" && unseen != "" && !notClaudeCode(programs.ByProgram(program)) {
			why = unseen
		}
		out = append(out, actAgent{Row: sr, Target: t, Program: program, Why: why})
	}
	return out, nil
}

func (o *realActOps) Lock(ctx context.Context) (func(), error) {
	l, err := o.ws.TypingLockCtx(ctx, actLockWait)
	if err != nil {
		return nil, err
	}
	return func() { l.Release() }, nil
}

func (o *realActOps) Reply(ctx context.Context, t tmuxdesk.Target, program, text string) (bool, error) {
	return o.desk.ReplyMessage(ctx, t, program, text)
}

func (o *realActOps) Screen(ctx context.Context, pane string) (string, error) {
	return o.desk.CapturePaneByID(ctx, pane, actScreenLines)
}

func (o *realActOps) Answer(ctx context.Context, t tmuxdesk.Target, p tmuxdesk.Prompt, n int) (string, error) {
	return o.desk.AnswerChoice(ctx, t, p, n)
}

func (o *realActOps) Unseen() string { return programUnseen(claudeProgramWord) }

func (o *realActOps) Release() { o.h.Close() }

var (
	actCloseWait = app.RemoteCloseWait
	actCloseLook = 100 * time.Millisecond
)

func (o *realActOps) CloseAgent(ctx context.Context, pane, id, name string) (bool, string) {
	return closeThroughDesk(ctx, o.home, pane, id, name, time.Now)
}

func closeThroughDesk(ctx context.Context, home, pane, id, name string, now func() time.Time) (bool, string) {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		return false, "could not make the close request: " + err.Error()
	}
	token := hex.EncodeToString(b[:])
	if err := app.RequestRemoteClose(home, pane, id, token, now()); err != nil {
		return false, "could not leave the close request: " + err.Error()
	}
	defer app.DropRemoteClose(home, pane, token)
	deadline := time.After(actCloseWait)
	for {
		if said, done, ok := app.RemoteCloseAnswer(home, pane, token); ok {
			return done, said
		}
		select {
		case <-ctx.Done():
			return false, "stopped before the Arbor there answered; " + name + " may still be closed"
		case <-deadline:
			return false, "no Arbor is running there to close " + name + " (or it did not answer): open it first with Enter on that computer's heading in your list, then :close again"
		case <-time.After(actCloseLook):
		}
	}
}

const actScreenLines = 60

var (
	actStartHome   = arborHome
	actStartPickup = app.RemoteStartPickup
	actStartWait   = app.RemoteStartWait
)

func startThroughDesk(ctx context.Context, home string, req machines.ActRequest, now func() time.Time) machines.ActResult {
	refused := func(why string) machines.ActResult { return machines.ActResult{Said: why} }
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		return refused("could not make the start request: " + err.Error())
	}
	token := hex.EncodeToString(b[:])
	if err := app.RequestRemoteStart(home, req, token, now()); err != nil {
		return refused("could not leave the start request: " + err.Error())
	}
	defer app.DropRemoteStart(home, token)
	noDesk := "no Arbor is running there to start an agent (or it did not answer): open it first with Enter on that computer's heading in your list, then c again"
	pickup, deadline := time.After(actStartPickup), time.After(actStartWait)
	var last *machines.ActResult
	for {
		if res, final, ok := app.RemoteStartAnswer(home, token); ok {
			if final {
				return res
			}
			last = &res
		}
		select {
		case <-ctx.Done():
			if req.Act == machines.ActStart {
				return refused("stopped before the Arbor there answered; the agent may still start")
			}
			return refused("stopped before the Arbor there answered")
		case <-pickup:
			pickup = nil
			if last == nil {
				return refused(noDesk)
			}
		case <-deadline:
			switch {
			case last == nil:
				return refused(noDesk)
			case req.Act == machines.ActChoices:
				return refused("the Arbor there did not finish reading what can start; try c again")
			}
			return *last
		case <-time.After(actCloseLook):
		}
	}
}
