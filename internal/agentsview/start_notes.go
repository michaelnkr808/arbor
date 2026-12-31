package agentsview

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

var (
	startAnswerWait = 30 * time.Second
	lateAnswerWait  = 2 * time.Second
	lateLookWait    = 5 * time.Second
	startLeaveWait  = 3 * time.Second
	startLeaveStep  = 200 * time.Millisecond
	processLines    = readProcessLines
	processWords    = tmuxdesk.ProcessArgv
	processDir      = tmuxdesk.ProcessFolder
	ownStart        = sync.OnceValue(func() string { s, _ := claudecode.PSStart(os.Getpid()); return s })
)

type startAnswer struct {
	at    time.Time
	may   bool
	asked bool
}

type startBook struct {
	mu       sync.Mutex
	open     map[string]bool
	answers  map[string]startAnswer
	waits    map[string]bool
	marked   map[string]tracking.Pane
	running  map[string]workspace.StartNote
	stopping map[string]int
	recorded map[recordedAgent]bool
	before   map[string]recordedAgent
	after    []tea.Cmd
	owed     []workspace.StartNote
	greeted  map[string]time.Time
	chosen   map[string]bool
	left     map[string]bool
	went     map[string]bool
	going    []workspace.StartNote
}

func (b *startBook) markedIn(pane string) tracking.Pane { return b.marked[pane] }

func (b *startBook) choose(name string, skip bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.chosen == nil {
		b.chosen = map[string]bool{}
	}
	b.chosen[name] = skip
}

func (b *startBook) chose(name string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.chosen[name]
}

func (b *startBook) takeChosen(name string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	skip := b.chosen[name]
	delete(b.chosen, name)
	return skip
}

func (b *startBook) leaveFirst(token string, untyped bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.left == nil {
		b.left = map[string]bool{}
	}
	b.left[token] = untyped
}

func (b *startBook) leftFirst(token string) (untyped, left bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	untyped, left = b.left[token]
	return untyped, left
}

func (b *startBook) firstDone(token string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.went == nil {
		b.went = map[string]bool{}
	}
	b.went[token] = true
}

func (b *startBook) isFirstDone(token string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.went[token]
}

func (b *startBook) begin(token string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.open == nil {
		b.open, b.answers = map[string]bool{}, map[string]startAnswer{}
	}
	b.open[token] = true
}

func (b *startBook) end(token string, may bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.open, token)
	b.answers[token] = startAnswer{at: time.Now(), may: may}
}

func (b *startBook) ask(token string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if a, ok := b.answers[token]; ok && a.may {
		a.asked = true
		b.answers[token] = a
	}
}

func (b *startBook) forget(token string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.open, token)
	delete(b.answers, token)
	delete(b.left, token)
	delete(b.went, token)
}

func (b *startBook) of(token string) (open bool, a startAnswer, own bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	a, answered := b.answers[token]
	return b.open[token], a, b.open[token] || answered
}

type newStart struct {
	msg   AgentStartedMsg
	first *FirstMessage
	late  bool
}

type newStartKey struct{}

type startNodeKey struct{}

func withNewStart(ctx context.Context, n *newStart) context.Context {
	return context.WithValue(ctx, newStartKey{}, n)
}

func newStartIn(ctx context.Context) *newStart {
	n, _ := ctx.Value(newStartKey{}).(*newStart)
	return n
}

func (n *newStart) madeIn(path, branch, base string) {
	if n == nil {
		return
	}
	if n.msg.Wt == nil {
		n.msg.Wt = &WorktreeMade{}
	}
	n.msg.Wt.Path, n.msg.Wt.Branch, n.msg.Wt.Base, n.msg.Dir = path, branch, base, path
}

func withStartNode(ctx context.Context, node string) context.Context {
	return context.WithValue(ctx, startNodeKey{}, node)
}

func (m *State) noted(ctx context.Context, n workspace.StartNote, first *FirstMessage, brings string) (context.Context, func(error) (error, bool), error) {
	token, err := tmuxdesk.NewAttemptToken()
	if err != nil {
		return ctx, nil, tmuxdesk.NothingStarted(err)
	}
	ws, book, taken := m.host.Workspace(), &m.starts, false
	n.Token, n.Writer, n.WriterStart, n.First = token, os.Getpid(), ownStart(), first.note()
	asked := ctx
	ctx = tmuxdesk.WithMark(ctx, tmuxdesk.NewMark(token, func(session string, r tmuxdesk.Report) error {
		n.Session, n.At = session, time.Now()
		n.Report = workspace.StartReport{Name: r.Name, Own: r.Own, Missing: r.Missing, Unread: r.Unread}
		taken = true
		book.begin(token)
		if err := ws.PutStartNote(n); err != nil {
			return err
		}
		if first.note() != nil {
			first.book = book
		}
		first.noted(ws, token)
		return nil
	}))
	return ctx, func(err error) (error, bool) {
		switch {
		case !taken:
			return err, false
		case tmuxdesk.StartedNothing(err):
			if refused := copyRefusedIn(err); refused != nil {
				refused.token = token
				book.end(token, false)
				return err, false
			}
			if ws.DropStartNote(token) == nil {
				book.forget(token)
				return err, false
			}
			book.end(token, false)
			return err, false
		case err == nil:
			book.end(token, false)
			if len(n.New) == 0 {
				book.startsAgain(n.Session, n.Greets)
				_ = ws.MoveOwedFirsts(n.Project, n.Name, n.Session)
			}
			switch {
			case n.First != nil && first.keeps:
				_ = ws.DropOwedFirst(n.Project, n.Session, n.First.Text)
			case len(n.New) > 0 || n.First != nil:
				_ = ws.DropOlderFirsts(n.Project, n.Session, brings)
			}
			return nil, false
		}
		err = m.lateLook(asked, token, err)
		late := tmuxdesk.StartMayHaveRun(err)
		if late && len(n.New) == 0 {
			book.startsAgain(n.Session, n.Greets)
		}
		book.end(token, late)
		return err, late
	}, nil
}

func (m *State) lateLook(ctx context.Context, token string, err error) error {
	if m.desk == nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), lateLookWait)
	defer cancel()
	lines, lerr := processLines(ctx)
	panes, perr := m.desk.MarkedPanes(ctx)
	if p, runs := panes.Panes[token]; perr == nil && runs {
		return tmuxdesk.LateStartIn(err, p)
	}
	if lerr != nil || perr != nil {
		return tmuxdesk.LateStart(err, "")
	}
	for _, l := range lines {
		if tmuxdesk.TokenIn(l.args) == token && l.pid != panes.ServerPID {
			return tmuxdesk.LateStart(err, "")
		}
	}
	return err
}

func (m *State) canNoteStart() error {
	if err := m.host.Workspace().CanNoteStart(); err != nil {
		return tmuxdesk.NothingStarted(fmt.Errorf("%w, so nothing was started", err))
	}
	return nil
}

func (m *State) notedNew(start starter) starter {
	return func(ctx context.Context, o tmuxdesk.StartOptions) (tmuxdesk.Started, error) {
		ns := newStartIn(ctx)
		if ns == nil || m.host.Workspace() == nil {
			return start(ctx, o)
		}
		if err := m.canNoteStart(); err != nil {
			return tmuxdesk.Started{}, err
		}
		msg := ns.msg
		if msg.Wt != nil {
			wt := *msg.Wt
			msg.Wt = &wt
		}
		msg.Conv, msg.FirstMessage, msg.Err, msg.SkipChosen = o.SessionID, "", nil, m.starts.chose(msg.Requested)
		data, err := json.Marshal(msg)
		if err != nil {
			return tmuxdesk.Started{}, tmuxdesk.NothingStarted(err)
		}
		ctx, done, err := m.noted(ctx, workspace.StartNote{Project: msg.ProjectID, Program: programOf(o.Program), Name: firstText(msg.Requested, o.Name),
			Dir: o.Dir, NewConv: o.SessionID, New: data}, ns.first, ns.first.brings(o))
		if err != nil {
			return tmuxdesk.Started{}, err
		}
		st, err := start(ctx, o)
		err, ns.late = done(err)
		return st, err
	}
}

func (m *State) notedAgain(start restorer) restorer {
	return func(ctx context.Context, o tmuxdesk.StartOptions, oldPID int) (tmuxdesk.Started, bool, error) {
		given := modelGiven(ctx, o)
		if m.host.Workspace() == nil {
			st, reused, err := start(ctx, o, oldPID)
			if err == nil {
				m.roles.give(st, given)
			}
			return st, reused, err
		}
		if err := m.canNoteStart(); err != nil {
			return tmuxdesk.Started{}, false, err
		}
		n := workspace.StartNote{Project: o.ProjectID, Program: programOf(o.Program), Name: firstText(o.Again, o.Name), Dir: o.Dir,
			Conv: o.Resume, NewConv: o.SessionID, Skip: given.skip, SkipChosen: given.chosen, Permission: given.mode, Model: given.model, ModelFrom: given.from}
		if n.Node, _ = ctx.Value(startNodeKey{}).(string); n.Node == "" {
			for _, name := range []string{o.Again, o.Name} {
				if _, self := m.ownRecord(o.ProjectID, name); name != "" && self.Node != "" {
					n.Node, n.Name = self.Node, name
					break
				}
			}
		}
		if err := m.earlierStartRuns(ctx, n); err != nil {
			return tmuxdesk.Started{}, false, tmuxdesk.NothingStarted(err)
		}
		st, runs, err := m.conversationHeld(ctx, o, tracking.NameHolder{Project: n.Project, Node: n.Node})
		if err != nil {
			return tmuxdesk.Started{}, false, tmuxdesk.NothingStarted(err)
		}
		if runs {
			st.Running = true
			return st, true, nil
		}
		first := firstMessageIn(ctx)
		n.Greets = first.note() != nil || programs.ByProgram(o.Program).FirstPromptIsTurn() && len(o.Args) > 0
		ctx, done, err := m.noted(ctx, n, first, first.brings(o))
		if err != nil {
			return tmuxdesk.Started{}, false, err
		}
		st, reused, err := start(ctx, o, oldPID)
		if err, _ = done(err); err == nil && !st.Running {
			m.roles.give(st, given)
		}
		return st, reused, err
	}
}

type processLine struct {
	pid  int
	args string
}

func readProcessLines(ctx context.Context) ([]processLine, error) {
	ps := "ps"
	for _, p := range []string{"/bin/ps", "/usr/bin/ps"} {
		if _, err := os.Stat(p); err == nil {
			ps = p
			break
		}
	}
	cmd := exec.CommandContext(ctx, ps, "-ww", "-A", "-o", "pid=,args=")
	cmd.Env = []string{"LC_ALL=C", "PATH=/bin:/usr/bin"}
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	var lines []processLine
	for _, l := range strings.Split(string(out), "\n") {
		pid, args, _ := strings.Cut(strings.TrimSpace(l), " ")
		if n, err := strconv.Atoi(pid); err == nil && n > 1 {
			lines = append(lines, processLine{n, strings.TrimSpace(args)})
		}
	}
	return lines, nil
}

type startsLook struct {
	read    bool
	why     string
	notes   []workspace.StartNote
	gone    map[string]bool
	leaving map[string]bool
	panes   tmuxdesk.MarkedPanes
	starts  map[int]string
	owed    []workspace.StartNote
}

func lookAtStarts(ctx context.Context, desk *tmuxdesk.Desk, ws *workspace.Workspace, ps claudecode.ProcStartFunc) startsLook {
	if ws == nil || !ws.HasStartJournal() {
		return startsLook{read: true, owed: []workspace.StartNote{}}
	}
	notes, err := ws.StartNotes()
	if err != nil {
		return startsLook{why: "Arbor can't read its start journal (" + common.CleanLine(err.Error(), 160) + ")"}
	}
	look := startsLook{gone: map[string]bool{}, leaving: map[string]bool{}, owed: []workspace.StartNote{}}
	for _, n := range notes {
		if n.Taken && n.First != nil {
			look.owed = append(look.owed, n)
			continue
		}
		look.notes = append(look.notes, n)
		look.gone[n.Token] = writerGone(n.Writer, n.WriterStart, ps)
	}
	slices.SortFunc(look.notes, func(a, b workspace.StartNote) int { return a.At.Compare(b.At) })
	if len(look.notes) == 0 || desk == nil || !desk.Available() {
		look.read = true
		return look
	}
	lines, err := processLines(ctx)
	if err != nil {
		look.why = "Arbor could not read which processes run"
		return look
	}
	if look.panes, err = desk.MarkedPanes(ctx); err != nil {
		look.why = "tmux did not answer (" + common.CleanLine(err.Error(), 100) + ")"
		return look
	}
	for _, l := range lines {
		if token := tmuxdesk.TokenIn(l.args); token != "" && l.pid != look.panes.ServerPID {
			look.leaving[token] = true
		}
	}
	var pids []int
	for _, p := range look.panes.Panes {
		pids = append(pids, p.PID)
	}
	if len(pids) > 0 {
		look.starts, _ = processStarts(ps, pids)
	}
	look.read = true
	return look
}

func writerGone(pid int, start string, ps claudecode.ProcStartFunc) bool {
	if pid == os.Getpid() {
		return start != ownStart()
	}
	if claudecode.PIDGone(pid) {
		return true
	}
	starts, asked := processStarts(ps, []int{pid})
	return asked[pid] && start != "" && starts[pid] != "" && starts[pid] != start
}

func stopsUnderWay(ws *workspace.Workspace, ps claudecode.ProcStartFunc) map[string]int {
	stopping := map[string]int{}
	if ws == nil || !ws.HasStartJournal() {
		return stopping
	}
	stops, err := ws.StopNotes()
	if err != nil {
		return nil
	}
	for _, n := range stops {
		if n.PID > 1 && !claudecode.PIDGone(n.PID) && !writerGone(n.Writer, n.WriterStart, ps) {
			stopping[NodeRowKey(n.Project, n.Node)] = n.PID
		}
	}
	return stopping
}

func (m *State) earlierStartRuns(ctx context.Context, n workspace.StartNote) error {
	ws := m.host.Workspace()
	_, ps := m.cardOps()
	for until := time.Now().Add(startLeaveWait); ; {
		look := lookAtStarts(ctx, m.desk, ws, ps)
		if !look.read {
			return errors.New(look.why + ", so Arbor can't tell whether this agent was already started; nothing was started")
		}
		leaving := false
		for _, e := range look.notes {
			if !sameAgentStart(e, n) {
				continue
			}
			open, answer, own := m.starts.of(e.Token)
			p, runs := look.panes.Panes[e.Token]
			runs = runs && !claudecode.PIDGone(p.PID)
			switch {
			case open, !own && !look.gone[e.Token] && !runs:
				return errors.New("another start of this agent is under way in an Arbor window; try again in a moment")
			case look.leaving[e.Token] && !runs:
				leaving = true
			case runs:
				m.starts.ask(e.Token)
				return tmuxdesk.AlreadyRuns(p.Session, whyRunsAlready(own, answer.may, look.gone[e.Token]))
			default:
				if err := ws.DropStartNote(e.Token); err != nil {
					return errors.New("Arbor could not clear the note of an earlier start: " + common.CleanLine(err.Error(), 100))
				}
				m.starts.forget(e.Token)
			}
		}
		if !leaving {
			return nil
		}
		if time.Now().After(until) || ctx.Err() != nil {
			return errors.New("tmux is still working on an earlier start of this agent; try again in a moment")
		}
		time.Sleep(startLeaveStep)
	}
}

func whyRunsAlready(own, late, gone bool) string {
	switch {
	case own && late:
		return "tmux had not said in time that it started, and its row takes it back in a moment"
	case own:
		return "Arbor has just started it"
	case !gone:
		return "another Arbor window has just started it"
	}
	return "Arbor stopped while it was starting it, and its row takes it back in a moment"
}

func sameAgentStart(a, b workspace.StartNote) bool {
	switch {
	case a.Project != b.Project:
		return false
	case b.Conv != "" && (a.Conv == b.Conv || a.NewConv == b.Conv):
		return true
	case a.Node != "" && b.Node != "":
		return a.Node == b.Node
	}
	name := a.Name
	if len(a.New) > 0 {
		name = a.Session
	}
	return name == b.Name && samePath(a.Dir, b.Dir)
}

type convHolder struct {
	pid   int
	exact bool
	argv  []string
}

func holdersOf(k programs.Kind, conv string, lines []processLine) []convHolder {
	var out []convHolder
	for _, l := range lines {
		if l.pid == os.Getpid() || !strings.Contains(l.args, conv) {
			continue
		}
		argv, err := processWords(l.pid)
		exact := err == nil && len(argv) > 0
		if !exact {
			argv = strings.Fields(l.args)
		}
		if holdsConversation(k, argv, conv, exact) {
			out = append(out, convHolder{pid: l.pid, exact: exact, argv: argv})
		}
	}
	return out
}

func holdsConversation(k programs.Kind, argv []string, conv string, exact bool) bool {
	if k.Learns(programs.ConversationReported) {
		if exact {
			return k.Resumes(argv, conv)
		}
		return k.MayResume(argv, conv)
	}
	at := slices.IndexFunc(argv[:min(len(argv), 3)], func(w string) bool {
		return slices.Contains([]string{k.Program, k.Process()}, filepath.Base(w))
	})
	if at < 0 || k.OneShot(argv[at:]) || k.StartsACopy(argv[at:]) {
		return false
	}
	holds := false
	for _, w := range argv[at+1:] {
		if w == "fork" || strings.HasPrefix(w, "--fork") {
			return false
		}
		_, value, _ := strings.Cut(w, "=")
		holds = holds || w == conv || strings.HasPrefix(w, "-") && value == conv
	}
	return holds
}

func (m *State) conversationHeld(ctx context.Context, o tmuxdesk.StartOptions, self tracking.NameHolder) (tmuxdesk.Started, bool, error) {
	k := programs.ByProgram(programOf(o.Program))
	if o.Resume == "" || k.Learns(programs.ConversationListed) || m.desk == nil {
		return tmuxdesk.Started{}, false, nil
	}
	for until := time.Now().Add(startLeaveWait); ; time.Sleep(startLeaveStep) {
		lines, err := processLines(ctx)
		if err != nil {
			return tmuxdesk.Started{}, false, errors.New("Arbor could not read which processes run, so it can't tell whether this conversation is open already; nothing was started")
		}
		holders := holdersOf(k, o.Resume, lines)
		if len(holders) == 0 {
			return tmuxdesk.Started{}, false, nil
		}
		panes, err := m.desk.MarkedPanes(ctx)
		if err != nil {
			return tmuxdesk.Started{}, false, errors.New("that conversation is open already (" + k.Name + " process " + strconv.Itoa(holders[0].pid) + "); nothing was started")
		}
		waits := time.Now().Before(until) && ctx.Err() == nil
		for _, h := range holders {
			p, in := panes.Sessions[h.pid]
			if !in {
				continue
			}
			if (p.Session == o.Name || p.Session == o.Again) && !m.nameClaimed(p.Session, self) {
				if h.exact && samePath(processDir(ctx, h.pid), o.Dir) {
					return tmuxdesk.Started{Name: p.Session, Pane: p.Pane, PID: p.PID}, true, nil
				}
				if waits {
					break
				}
			}
			return tmuxdesk.Started{}, false, errors.New("that conversation is open already in tmux session " + p.Session + " (" + k.Name + " process " + strconv.Itoa(h.pid) + "); nothing was started")
		}
		if !waits {
			return tmuxdesk.Started{}, false, errors.New("that conversation is open already (" + k.Name + " process " + strconv.Itoa(holders[0].pid) + "); quit that one first. Nothing was started")
		}
	}
}

func samePath(a, b string) bool { return a != "" && b != "" && realOr(a) == realOr(b) }
