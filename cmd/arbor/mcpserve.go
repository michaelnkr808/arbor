package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/michaelnkr808/arbor/internal/arbormcp"
	"github.com/michaelnkr808/arbor/internal/mcprun"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

const mcpServeUsage = "usage: arbor mcp serve (an MCP server on standard input and output, for the agent whose pane it runs in)"

const mcpProofFormat = "#{pane_id}\t#{pane_pid}\t#{start_time}:#{pid}"

const mcpMaxAncestors = 64

var mcpTmuxTimeout = 3 * time.Second

var mcpTmuxPlaces = []string{"/opt/homebrew/bin/tmux", "/usr/local/bin/tmux", "/usr/bin/tmux", "/bin/tmux", "/opt/local/bin/tmux", "/run/current-system/sw/bin/tmux", "/nix/var/nix/profiles/default/bin/tmux", "/home/linuxbrew/.linuxbrew/bin/tmux"}

func mcpTmuxPath(places []string) string {
	for _, p := range places {
		if info, err := os.Stat(p); err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0 {
			return p
		}
	}
	return ""
}

func mcpTmux(ctx context.Context, path string) func(args ...string) (string, error) {
	return func(args ...string) (string, error) {
		if path == "" {
			return "", errors.New("tmux is not installed in a system folder (" + strings.Join(mcpTmuxPlaces, ", ") + ")")
		}
		cctx, cancel := context.WithTimeout(ctx, mcpTmuxTimeout)
		defer cancel()
		cmd := exec.CommandContext(cctx, path, args...)
		cmd.WaitDelay = time.Second
		out, err := cmd.Output()
		if cctx.Err() != nil {
			return "", errors.New("tmux did not answer in time")
		}
		return string(out), err
	}
}

func mcpParents(_ context.Context, pids []int) (map[int]int, error) {
	out := map[int]int{}
	for _, p := range pids {
		pp, err := arbormcp.ParentOf(p)
		if err != nil {
			return nil, err
		}
		out[p] = pp
	}
	return out, nil
}

type mcpServeDeps struct {
	Agents  func(ctx context.Context) ([]arbormcp.Agent, error)
	Parents func(ctx context.Context, pids []int) (map[int]int, error)
	Self    int
}

func runMCPServe(args []string, home string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) != 0 {
		fmt.Fprintln(stderr, mcpServeUsage)
		return 2
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP)
	defer stop()
	deps := mcpServeDeps{
		Agents: func(ctx context.Context) ([]arbormcp.Agent, error) {
			list, err := mcpListAgents(ctx, home)
			if err != nil {
				return nil, err
			}
			return mcpAgents(list), nil
		},
		Parents: mcpParents,
		Self:    os.Getpid(),
	}
	ops := realRequestOps(home)
	ops.Tmux = mcpTmux(ctx, mcpTmuxPath(mcpTmuxPlaces))
	watched, wait := mcpServeOut(stdout, ops)
	defer wait()
	if err := arbormcp.Serve(ctx, stdin, watched, mcpServeConfig(ops, deps)); err != nil {
		fmt.Fprintln(stderr, "arbor mcp serve: "+err.Error())
		return 1
	}
	return 0
}

type mcpInitWatch struct {
	out  io.Writer
	once sync.Once
	wg   sync.WaitGroup
	seen func()
}

func (w *mcpInitWatch) Write(p []byte) (int, error) {
	n, err := w.out.Write(p)
	if err == nil && mcpIsInitializeReply(p) {
		w.once.Do(func() {
			w.wg.Add(1)
			go func() {
				defer w.wg.Done()
				w.seen()
			}()
		})
	}
	return n, err
}

func mcpIsInitializeReply(p []byte) bool {
	var m struct {
		Result struct {
			ProtocolVersion string `json:"protocolVersion"`
			ServerInfo      struct {
				Name string `json:"name"`
			} `json:"serverInfo"`
		} `json:"result"`
		Error json.RawMessage `json:"error"`
	}
	if json.Unmarshal(bytes.TrimSpace(p), &m) != nil || len(m.Error) != 0 {
		return false
	}
	return m.Result.ProtocolVersion != "" && m.Result.ServerInfo.Name == "arbor"
}

func mcpServeOut(out io.Writer, ops requestOps) (io.Writer, func()) {
	w := &mcpInitWatch{out: out}
	w.seen = func() {
		name, err := paneAgent(ops)
		if err != nil || !tmuxdesk.ValidName(name) {
			return
		}
		_ = mcprun.WriteServe(ops.Home, name, ops.Now())
	}
	return w, w.wg.Wait
}

func mcpListAgents(ctx context.Context, home string) ([]listAgent, error) {
	if _, err := os.Stat(home); errors.Is(err, os.ErrNotExist) {
		return []listAgent{}, nil
	} else if err != nil {
		return nil, err
	}
	if err := repairPath([]string{"tmux", "claude"}); err != nil {
		return nil, err
	}
	h, err := openListPoll(home, io.Discard)
	if err != nil {
		return nil, err
	}
	defer h.Close()
	defer context.AfterFunc(ctx, h.Close)()
	if !h.Poll() {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("could not list the agents (is claude installed?)")
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(reportSettle):
	}
	h.Poll()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if why := h.PollErr(); why != "" {
		return nil, errors.New("could not list the Claude sessions: " + why)
	}
	rows := h.Rows()
	if !h.TmuxOK() {
		for _, r := range rows {
			if r.Session != nil {
				return nil, errors.New("could not ask tmux, so the agents' states can't be told")
			}
		}
	}
	return listRows(rows), nil
}

func mcpAgents(list []listAgent) []arbormcp.Agent {
	out := make([]arbormcp.Agent, 0, len(list))
	for _, a := range list {
		m := arbormcp.Agent{Name: a.Name, Session: a.TmuxSession, Position: a.Position, Program: a.Program, State: a.State, NeedsYou: a.NeedsYou}
		if a.Project != nil {
			m.ProjectName, m.ProjectFolder = a.Project.Name, a.Project.Folder
		}
		out = append(out, m)
	}
	return out
}

const mcpGivenFile = "(the text given to the tool)"

func mcpServeConfig(ops requestOps, deps mcpServeDeps) arbormcp.Config {
	ws := workspace.Open(ops.Home)
	cli := func(run func(stdout, stderr io.Writer) int) (string, error) {
		var out, errOut bytes.Buffer
		if run(&out, &errOut) != 0 {
			msg := strings.TrimSpace(errOut.String())
			if msg == "" {
				msg = "refused"
			}
			return "", errors.New(msg)
		}
		return strings.TrimSpace(out.String()), nil
	}
	given := func(text string) requestOps {
		o := ops
		o.ReadFile = func(path string) ([]byte, error) {
			if path != mcpGivenFile {
				return nil, errors.New("only the text given to the tool is read")
			}
			return []byte(text), nil
		}
		return o
	}
	return arbormcp.Config{
		Workspace: ws,
		Version:   versionString(),
		Pane:      ops.Pane,
		Backend: arbormcp.Backend{
			Identify: func() (string, error) {
				from, _, err := sendFrom(ops, ws)
				return from, err
			},
			Prove: func(ctx context.Context) (string, error) {
				return mcpProve(ctx, ops, ws, deps)
			},
			Agents: deps.Agents,
			Send: func(to, text string) (string, error) {
				return cli(func(o, e io.Writer) int { return runSend([]string{to, "-"}, strings.NewReader(text), o, e, ops) })
			},
			RequestSpecialistOn: func(identity, why, identityText, program, model string) (string, error) {
				args := []string{"--identity=" + identity, "--why=" + why}
				if identityText != "" {
					args = append(args, "--file="+mcpGivenFile)
				}
				if program != "" {
					args = append(args, "--program="+program)
				}
				if model != "" {
					args = append(args, "--model="+model)
				}
				return cli(func(o, e io.Writer) int { return specialistRequest(args, o, e, given(identityText)) })
			},
			RequestWorker: func(w arbormcp.WorkerAsk) (string, error) {
				proven := ops
				proven.Prove = func() (string, error) { return paneAgent(ops) }
				args := []string{"--name=" + w.Name, "--task=" + w.Task}
				for _, f := range [][2]string{{"program", w.Program}, {"model", w.Model}, {"effort", w.Effort}, {"identity", w.Identity}} {
					if f[1] != "" {
						args = append(args, "--"+f[0]+"="+f[1])
					}
				}
				return cli(func(o, e io.Writer) int { return workerRequest(args, o, e, proven) })
			},
			ProposeIdentity: func(name, text string) (string, error) {
				args := []string{"propose", "--name=" + name, "--file=" + mcpGivenFile}
				return cli(func(o, e io.Writer) int { return runCraft(args, o, e, given(text)) })
			},
		},
	}
}

func proveOwnPane(home string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ops := realRequestOps(home)
	ops.Tmux = mcpTmux(ctx, mcpTmuxPath(mcpTmuxPlaces))
	return mcpProve(ctx, ops, workspace.Open(home), mcpServeDeps{Parents: mcpParents, Self: os.Getpid()})
}

func mcpProve(ctx context.Context, ops requestOps, ws *workspace.Workspace, deps mcpServeDeps) (string, error) {
	if !validPaneID(ops.Pane) {
		return "", errors.New("this server has no tmux pane of its own (TMUX_PANE is not set)")
	}
	name, err := paneAgent(ops)
	if err != nil {
		return "", err
	}
	out, err := ops.Tmux("display-message", "-p", "-t", ops.Pane, mcpProofFormat)
	f := strings.Split(strings.TrimSpace(out), "\t")
	if err != nil || len(f) != 3 {
		return "", errors.New("tmux could not say which pane and server this is")
	}
	panePID, perr := strconv.Atoi(f[1])
	if perr != nil || panePID <= 1 || !validPaneID(f[0]) {
		return "", errors.New("tmux could not say which process runs this pane")
	}
	rec, err := mcpRecord(ws, name)
	if err != nil {
		return "", err
	}
	switch {
	case rec.ProcServer == "":
		return "", errors.New("Arbor's record of " + name + " does not say which tmux server it runs on")
	case rec.ProcServer != f[2]:
		return "", errors.New("this pane is on another tmux server than the one Arbor started " + name + " on")
	case rec.TmuxPane != f[0]:
		return "", errors.New("this pane is not the one Arbor started " + name + " in")
	case rec.TmuxPID != panePID:
		return "", errors.New("this pane does not run the process Arbor started " + name + " with")
	}
	if deps.Parents == nil || deps.Self <= 1 {
		return "", errors.New("this server can't read its own parent processes")
	}
	cur := deps.Self
	for range mcpMaxAncestors {
		parents, err := deps.Parents(ctx, []int{cur})
		if err != nil {
			return "", errors.New("can't read this server's parent processes: " + err.Error())
		}
		p, ok := parents[cur]
		if !ok {
			return "", fmt.Errorf("can't read the parent of process %d", cur)
		}
		if p == panePID {
			return name, nil
		}
		if p <= 1 || p == cur {
			break
		}
		cur = p
	}
	return "", errors.New("this server was not started from " + name + "'s pane")
}

func mcpRecord(ws *workspace.Workspace, name string) (tree.Process, error) {
	projects, err := ws.ListProjects()
	if err != nil {
		return tree.Process{}, err
	}
	var found []tree.Process
	for _, p := range projects {
		if p.IsPersonal() {
			continue
		}
		st, err := tree.Load(ws.SessionPath(p.ID))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return tree.Process{}, err
		}
		for _, n := range st.Nodes {
			if tree.RecordHoldsName(n) && workspace.SameAgentName(n.Process.TmuxSession, name) {
				found = append(found, n.Process)
			}
		}
	}
	if len(found) != 1 {
		return tree.Process{}, errors.New("Arbor does not hold exactly one record of " + name)
	}
	return found[0], nil
}
