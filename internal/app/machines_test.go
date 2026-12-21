package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/llm"
	"github.com/michaelnkr808/arbor/internal/machines"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/ui"
)

// The other machines in the list (internal/machines, agentsview/agents_machines.go,
// remote_guard.go). The statuses here are made by hand; the clients that make
// them for real are tested in internal/machines, and the whole path end to end
// in cmd/arbor.

var machinesAt = time.Date(2026, 11, 18, 9, 0, 0, 0, time.UTC)

func snapOf(rows ...machines.Row) *machines.Snapshot {
	return &machines.Snapshot{Version: machines.Version, Host: "h", Time: machinesAt, Rows: rows}
}

func connectedTo(name string, rows ...machines.Row) machines.Status {
	return machines.Status{Machine: machines.Machine{Name: name, Dest: name + ".local"}, Phase: machines.Connected,
		Snap: snapOf(rows...), LastSeen: machinesAt, At: machinesAt.Add(2 * time.Second)}
}

// withStatuses makes the list read these statuses, as it reads a fleet's.
func withStatuses(m *Model, sts ...machines.Status) {
	m.agents.EnableMachines(func() []machines.Status { return sts })
}

// studioRows is a machine's list: a project named like this computer's open
// project, then its agents in an order this computer's sort would change
// (idle before needs-you, z before a), and a lead's worker. The agent that
// needs you has the pane id of this computer's tmux agent (%400).
func studioRows(project string) []machines.Row {
	return []machines.Row{
		{ID: "head:p1", Project: project, Heading: true, Header: true, Name: "This project: " + project, ShortName: project, Fold: "▼", Summary: "3 agents · needs you"},
		{ID: "claude:z", Project: project, Runtime: "claude", Pane: "%402", Name: "zed", State: "idle"},
		{ID: "claude:a", Project: project, Runtime: "claude", Pane: "%400", Name: "alpha", State: "needs you", Warn: true,
			Catch: "← from scout: the tests pass", CatchAge: "2m", Last: "Shall I merge it?"},
		{ID: "claude:m", Project: project, Runtime: "claude", Pane: "%403", Name: "mid", State: "working"},
		{ID: "worker:m/w1", Project: project, CrewWorker: true, Pane: "%403", Indent: "  ↳ ", Name: "fix the tests", State: "working"},
	}
}

func TestMachinesComeAfterEveryLocalRowAsSent(t *testing.T) {
	sc := newKeyScene(t)
	m := sc.m
	goView(m, common.ViewAgents)
	m.agents.Inner().OtherOpen = true
	mini := connectedTo("mini", machines.Row{ID: "claude:q", Project: "Personal", Runtime: "claude", Name: "quiet-one", State: "idle"})
	withStatuses(m, mini, connectedTo("studio", studioRows(sc.a.Name)...))
	m.Update(windowSize(140, 40))

	rows := m.agents.AgentRows()
	first := -1
	for i, r := range rows {
		if r.Remote != nil {
			first = i
			break
		}
	}
	if first < 1 {
		t.Fatalf("no local rows before the machines: %v", rowNames(m))
	}
	for i, r := range rows {
		if (i >= first) != (r.Remote != nil) {
			t.Fatalf("row %d %q: local and remote rows are mixed: %v", i, r.Name, rowNames(m))
		}
		if r.Remote == nil && strings.HasPrefix(r.ProjectID, agentsview.MachinePrefix) {
			t.Fatalf("local row %q is in a machine's block", r.Name)
		}
		if r.Remote != nil && r.ProjectID != agentsview.MachinePrefix+r.Remote.Machine {
			t.Fatalf("remote row %q is filed under %q", r.Name, r.ProjectID)
		}
	}
	var got []string
	for _, r := range rows[first:] {
		got = append(got, r.Key)
	}
	want := []string{"head:machine:mini", "remote:mini:claude:q",
		"head:machine:studio", "remote:studio:head:p1", "remote:studio:claude:z", "remote:studio:claude:a",
		"remote:studio:claude:m", "remotefold:workers:remote:studio:claude:m"} // mid's worker is behind its workers line (closed)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("the machines' rows:\n%s\nwant (saved order, rows as sent, workers folded):\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	// A remote row is its own kind: none of the local fields.
	for _, r := range rows[first:] {
		if r.Session != nil || r.TmuxName != "" || r.NodeID != "" || r.Worktree != "" || r.PaneDir != "" ||
			r.LeadKey != "" || r.LeadID != "" || r.WorkerID != "" || r.Worker || r.Outside != nil || r.Label != "" {
			t.Fatalf("remote row %q carries a local field: %+v", r.Name, r)
		}
	}
	if r := rows[first+5]; r.Remote.Pane != "%400" || r.Remote.ID != "claude:a" || r.Remote.Machine != "studio" {
		t.Fatalf("alpha's reference: %+v", r.Remote)
	}

	// The drawn list: the same order, and nothing of studio's under this
	// computer's project of the same name.
	var drawn []string
	inLocal := false
	for _, l := range m.oneLines() {
		if l.pinned {
			continue
		}
		if l.row.Kind == ui.OneProject {
			inLocal = l.row.Name == sc.a.Name
		}
		if inLocal && (l.row.Name == "zed" || l.row.Name == "alpha" || l.row.Name == "mid") {
			t.Fatalf("studio's %q is drawn under this computer's project %q", l.row.Name, sc.a.Name)
		}
		drawn = append(drawn, l.row.Name)
	}
	at := indexOf(drawn, "studio")
	if at < 0 || at < indexOf(drawn, sc.a.Name) || at < indexOf(drawn, "mini") {
		t.Fatalf("the studio heading is not after the local projects and mini: %q", drawn)
	}
	if strings.Join(drawn[at:], "|") != "studio|"+sc.a.Name+" · 3 agents · needs you|zed|alpha|mid|1 worker · none need you" {
		t.Fatalf("studio is drawn as %q", drawn[at:])
	}
}

func TestRemoteAgentThatNeedsYouIsCountedAndReachedByW(t *testing.T) {
	sc := newKeyScene(t)
	m := sc.m
	goView(m, common.ViewAgents)
	m.agents.Inner().PollEvery = time.Hour
	pinnedNames := func() []string {
		var out []string
		for _, l := range m.oneLines() {
			if l.pinned {
				out = append(out, l.row.Name+"@"+l.row.Where)
			}
		}
		return out
	}
	before := len(pinnedNames())
	withStatuses(m, connectedTo("studio", studioRows(sc.a.Name)...))
	m.Update(windowSize(140, 40))
	pinned := pinnedNames()
	if len(pinned) != before+1 || indexOf(pinned, "alpha@studio") < 0 {
		t.Fatalf("the pinned section is %q (had %d before studio)", pinned, before)
	}
	if line := bottomLine(m); !strings.Contains(line, fmt.Sprint(len(pinned))+" need") {
		t.Fatalf("the bottom line does not count studio's agent: %q", line)
	}
	for _, r := range m.agents.AgentRows() {
		if r.Key == "head:machine:studio" && r.Summary != "3 agents · 1 needs you" {
			t.Fatalf("studio's heading says %q", r.Summary)
		}
	}
	reached := false
	for i := 0; i <= len(pinned) && !reached; i++ {
		press(m, "W")
		row, _ := m.agents.CursorRow()
		reached = row.Key == "remote:studio:claude:a"
	}
	if !reached {
		t.Fatal("W never reached studio's agent that needs you")
	}
	if !strings.Contains(m.notice, "alpha") {
		t.Fatalf("W says %q", m.notice)
	}
	// A machine that is not connected: its rows are faint and need nobody.
	st := connectedTo("studio", studioRows(sc.a.Name)...)
	st.Phase, st.Reason = machines.Unreachable, "Connection refused"
	withStatuses(m, st)
	m.Update(windowSize(140, 40))
	if p := pinnedNames(); len(p) != before {
		t.Fatalf("a faint machine's agent is still pinned: %q", p)
	}
	for _, l := range m.oneLines() {
		if l.row.Kind == ui.OneAgent && (l.row.Name == "zed" || l.row.Name == "alpha") && !l.row.Faint {
			t.Fatalf("%q is not faint while studio can't be reached", l.row.Name)
		}
	}
}

// headingCases is every state a machine's heading can say, with what the
// heading and the note under it must show.
func headingCases(project string) []struct {
	name, words, note string
	st                machines.Status
} {
	base := func(p machines.Phase, snap bool, reason string) machines.Status {
		st := connectedTo("studio", studioRows(project)...)
		st.Phase, st.Reason = p, reason
		if !snap {
			st.Snap, st.LastSeen = nil, time.Time{}
		}
		return st
	}
	stale := base(machines.Stale, true, "")
	stale.At = machinesAt.Add(40 * time.Second)
	return []struct {
		name, words, note string
		st                machines.Status
	}{
		{"connecting", "connecting…", "connecting to studio.local", base(machines.Connecting, false, "")},
		{"reconnecting", "reconnecting…", "connecting to studio.local again", base(machines.Connecting, true, "")},
		{"connected", "1 needs you", "", base(machines.Connected, true, "")},
		{"stale", "no report for 40s", "no report from studio.local for 40s", stale},
		{"can't reach", "can't reach", "can't reach studio.local: ssh: connect to host studio.local port 22: Connection refused · last seen 2s ago",
			base(machines.Unreachable, true, "ssh: connect to host studio.local port 22: Connection refused")},
		{"never reached", "can't reach", "can't reach studio.local: Connection timed out · never reached", base(machines.Unreachable, false, "Connection timed out")},
		{"not installed", "not installed", "Arbor is not installed on studio.local", base(machines.NotInstalled, false, "")},
		{"version", "update Arbor", "the report is format 2 and this Arbor reads format 1", base(machines.VersionMismatch, false, (&machines.VersionError{Got: 2}).Error())},
		{"ssh login", "ssh needs you", "ssh wants a password or a host-key answer: run ssh studio.local once in a terminal", base(machines.NeedsLogin, false, "")},
	}
}

func TestMachineHeadingStatesAreDrawn(t *testing.T) {
	e := newProjectEnv(t)
	m := e.m
	goView(m, common.ViewAgents)
	for _, width := range []int{80, 120} {
		for _, c := range headingCases(e.a.Name) {
			withStatuses(m, c.st)
			m.Update(windowSize(width, 30))
			screen := ansi.Strip(m.View())
			lines := strings.Split(screen, "\n")
			head := -1
			for i, l := range lines {
				if s := strings.TrimLeft(strings.TrimPrefix(l, "│"), " "); strings.HasPrefix(s, "studio ") || strings.HasPrefix(s, "▸ studio ") {
					head = i
					break
				}
			}
			if head < 0 {
				t.Fatalf("%d cols, %s: no studio heading:\n%s", width, c.name, screen)
			}
			for _, l := range lines {
				if ansi.StringWidth(l) > width {
					t.Fatalf("%d cols, %s: a line is %d wide: %q", width, c.name, ansi.StringWidth(l), l)
				}
			}
			list := listColumn(lines[head], width)
			if !strings.Contains(list, "studio") || !strings.Contains(list, c.words) {
				t.Errorf("%d cols, %s: the heading is %q, want it to say %q", width, c.name, list, c.words)
			}
			next := listColumn(lines[head+1], width)
			switch {
			case c.note == "":
				if strings.Contains(next, "studio.local") {
					t.Errorf("%d cols, %s: a trouble note on a connected machine: %q", width, c.name, next)
				}
			case !strings.Contains(c.st.Detail(), c.note):
				t.Fatalf("%s: the detail %q does not hold %q", c.name, c.st.Detail(), c.note)
			default:
				// The note is cut from the middle to fit: its start and end show.
				full := c.st.Detail()
				if !strings.Contains(next, full[:8]) || (!strings.Contains(next, "…") && !strings.Contains(next, full)) {
					t.Errorf("%d cols, %s: the note under the heading is %q, want %q", width, c.name, next, full)
				}
			}
			faint := c.st.Phase != machines.Connected
			for _, l := range m.oneLines() {
				if l.row.Kind == ui.OneAgent && l.row.Name == "zed" && l.row.Faint != faint {
					t.Errorf("%d cols, %s: zed faint %v, want %v", width, c.name, l.row.Faint, faint)
				}
			}
			t.Logf("%d cols, %s:\n%s\n%s", width, c.name, lines[head], lines[head+1])
		}
	}
}

// listColumn is the list box's part of a screen line.
func listColumn(line string, width int) string {
	outer := max(ui.OneMinListWidth, width*keys.DefaultListWidth/100)
	if ansi.StringWidth(line) <= outer {
		return line
	}
	return ansi.Truncate(line, outer, "")
}

func TestFoldingAMachineHeading(t *testing.T) {
	e := newProjectEnv(t)
	m := e.m
	goView(m, common.ViewAgents)
	withStatuses(m, connectedTo("studio", studioRows(e.a.Name)...))
	m.Update(windowSize(120, 30))
	m.agents.SetCursorKey("head:machine:studio")
	press(m, " ")
	for _, r := range m.agents.AgentRows() {
		if r.Remote != nil && !r.Head {
			t.Fatalf("space did not fold studio: %q still listed", r.Name)
		}
	}
	if !strings.Contains(ansi.Strip(m.View()), "▸ studio") {
		t.Fatalf("the folded heading is not drawn folded:\n%s", ansi.Strip(m.View()))
	}
	press(m, " ")
	if n := len(m.agents.AgentRows()); n < 6 {
		t.Fatalf("space did not open studio again: %v", rowNames(m))
	}
}

// :machine add and remove save machines.json (0600) and start or stop the
// machine's client; :machines says how each is doing.
func TestMachinePaletteWords(t *testing.T) {
	e := newProjectEnv(t)
	m := e.m
	goView(m, common.ViewAgents)
	command(m, "machines")
	if !strings.Contains(m.notice, "not available") {
		t.Fatalf("with no fleet: %q", m.notice)
	}
	fleet := machines.NewFleet(machines.Config{SSH: "/usr/bin/false"})
	t.Cleanup(fleet.Stop)
	m.EnableMachines(fleet)
	path := filepath.Join(e.ws.Home(), machines.FileName)

	command(m, "machines")
	if m.one.overlay != ovMachines || !strings.Contains(ansi.Strip(m.View()), "No machines saved") {
		t.Fatalf(":machines with none: overlay %q, notice %q", m.one.overlay.name(), m.notice)
	}
	m.closeOverlay()
	command(m, "machine add studio me@studio.local")
	if !strings.HasPrefix(m.notice, "Saved studio") {
		t.Fatalf("add: %q", m.notice)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("machines.json: %v %v", info, err)
	}
	if len(fleet.Statuses()) != 1 || fleet.Client("studio") == nil {
		t.Fatal("studio is not watched")
	}
	command(m, "machine add mini mini /Users/me/my tools/arbor")
	list, err := machines.Load(path)
	if err != nil || len(list) != 2 || list[1].Arbor != "/Users/me/my tools/arbor" {
		t.Fatalf("saved %+v %v", list, err)
	}
	for _, bad := range []string{"machine add studio other", "machine add x -oProxyCommand=y", "machine add Bad host", "machine add y host arbor", "machine add z", "machine frob"} {
		command(m, bad)
		if strings.HasPrefix(m.notice, "Saved") {
			t.Fatalf(":%s was saved", bad)
		}
	}
	if list, _ := machines.Load(path); len(list) != 2 {
		t.Fatalf("a refused add changed the file: %+v", list)
	}
	waitUntil(t, func() bool {
		s := fleet.Statuses()
		return len(s) == 2 && s[0].Phase == machines.Unreachable
	})
	command(m, "machines")
	if page := ansi.Strip(m.View()); m.one.overlay != ovMachines || !strings.Contains(page, "studio") || !strings.Contains(page, "can't reach me@studio.local") || !strings.Contains(page, "mini") {
		t.Fatalf(":machines page says:\n%s", page)
	}
	m.closeOverlay()
	command(m, "machine remove studio")
	if !strings.HasPrefix(m.notice, "Removed studio") || fleet.Client("studio") != nil {
		t.Fatalf("remove: %q", m.notice)
	}
	command(m, "machine remove studio")
	if !strings.Contains(m.notice, "No machine is called studio") {
		t.Fatalf("remove again: %q", m.notice)
	}
	if list, _ := machines.Load(path); len(list) != 1 || list[0].Name != "mini" {
		t.Fatalf("after remove: %+v", list)
	}
}

func waitUntil(t *testing.T, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatal("timed out")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// ---- the guard ----

// recordingSide stands in for the pane swap and writes down every call that
// would change a pane (a show, a hide, a resize ...).
type recordingSide struct {
	fakeShown
	calls  []string
	labels []string // the text of each border label
}

func (r *recordingSide) Toggle(ctx context.Context, t tmuxdesk.Target, p string) (tmuxdesk.Outcome, error) {
	r.calls = append(r.calls, fmt.Sprintf("toggle %+v", t))
	return r.swap(t.PaneID, t.Session), nil
}

// ToggleViewer is the show of another machine's agent (agents_viewer.go).
func (r *recordingSide) ToggleViewer(_ context.Context, v tmuxdesk.Viewer) (tmuxdesk.Outcome, error) {
	r.calls = append(r.calls, "toggle-viewer "+v.Pane)
	return r.swap(v.Pane, v.Session), nil
}

// swap is what the real swap does to what is shown: the pane that was shown
// goes back, and this one is shown, unless it was the one shown.
func (r *recordingSide) swap(pane, session string) tmuxdesk.Outcome {
	if _, shown := r.origins[pane]; shown {
		r.origins = nil
		return tmuxdesk.PutBack
	}
	out := tmuxdesk.Shown
	if len(r.origins) > 0 {
		out = tmuxdesk.Switched
	}
	r.origins = map[string]string{pane: session}
	return out
}

// fakeViewers stands in for the viewers' tmux (tmuxdesk/viewer.go) and writes
// down what was opened and closed.
type fakeViewers struct {
	specs  []tmuxdesk.ViewerSpec
	opened []tmuxdesk.Viewer
	closed []string // the panes closed
	state  tmuxdesk.ViewerState
	refuse map[string]error // a close of this pane is refused with this error
	tries  []string         // every close asked for, refused ones too
}

func (f *fakeViewers) StartViewer(_ context.Context, spec tmuxdesk.ViewerSpec) (tmuxdesk.Viewer, error) {
	f.specs = append(f.specs, spec)
	n := len(f.specs)
	v := tmuxdesk.Viewer{Session: fmt.Sprintf("arbor-viewer-%d", n), Pane: fmt.Sprintf("%%%d", 900+n), PID: 9000 + n,
		Tag: tmuxdesk.ViewerTag(spec.Owner, spec.Machine, spec.ID)}
	f.opened = append(f.opened, v)
	return v, nil
}

func (f *fakeViewers) CloseViewer(_ context.Context, v tmuxdesk.Viewer) (bool, error) {
	f.tries = append(f.tries, v.Pane)
	if err := f.refuse[v.Pane]; err != nil {
		return false, err
	}
	f.closed = append(f.closed, v.Pane)
	return true, nil
}

func (f *fakeViewers) ViewerState(context.Context, tmuxdesk.Viewer) (tmuxdesk.ViewerState, error) {
	return f.state, nil
}
func (r *recordingSide) Focus(ctx context.Context) error {
	r.calls = append(r.calls, "focus")
	return r.fakeShown.Focus(ctx)
}
func (r *recordingSide) SetLabel(ctx context.Context, l string) error {
	r.calls = append(r.calls, "label")
	r.labels = append(r.labels, l)
	return r.fakeShown.SetLabel(ctx, l)
}
func (r *recordingSide) OpenAttach(ctx context.Context, a, b string) (tmuxdesk.Outcome, error) {
	r.calls = append(r.calls, "attach")
	return r.fakeShown.OpenAttach(ctx, a, b)
}
func (r *recordingSide) Hide(ctx context.Context) error {
	r.calls = append(r.calls, "hide")
	return r.fakeShown.Hide(ctx)
}
func (r *recordingSide) RestoreMarked(ctx context.Context) (int, error) {
	r.calls = append(r.calls, "restore-marked")
	return r.fakeShown.RestoreMarked(ctx)
}
func (r *recordingSide) Widen(ctx context.Context) error {
	r.calls = append(r.calls, "widen")
	return r.fakeShown.Widen(ctx)
}
func (r *recordingSide) Size(ctx context.Context, p, c int) error {
	r.calls = append(r.calls, "size")
	return r.fakeShown.Size(ctx, p, c)
}
func (r *recordingSide) RestoreSize(ctx context.Context) error {
	r.calls = append(r.calls, "restore-size")
	return r.fakeShown.RestoreSize(ctx)
}
func (r *recordingSide) Restore(ctx context.Context) error {
	r.calls = append(r.calls, "restore")
	return r.fakeShown.Restore(ctx)
}

// homeState is every file and folder under Arbor's home, with a hash of each
// file, so any write shows.
func homeState(t *testing.T, root string) string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		info, err := d.Info()
		if err != nil {
			return err
		}
		if d.IsDir() {
			out = append(out, rel+" dir "+info.Mode().String())
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		out = append(out, fmt.Sprintf("%s %s %d %s %d", rel, info.Mode(), info.Size(), hex.EncodeToString(sum[:8]), info.ModTime().UnixNano()))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(out)
	return strings.Join(out, "\n")
}

// guardScene is the key scene with a local agent shown beside Arbor (so Esc,
// a letter and Enter have local panes to act on), the pane swap recorded, and
// studio connected, one of whose agents has the shown local agent's pane id.
type guardScene struct {
	*keyScene
	side    *recordingSide
	viewers *fakeViewers
	home    string
	ssh     string // the ssh program the viewers run (ARBOR_SSH)
	// lastHomeChange is what pressOn's keys changed in Arbor's home.
	lastHomeChange []string
}

func newGuardScene(t *testing.T, vim bool) *guardScene {
	t.Helper()
	sc := newKeyScene(t)
	m := sc.m
	if !vim {
		settings := keys.DefaultSettings()
		settings.Vim = false
		m.openSettings(settings, filepath.Join(sc.ws.Home(), "settings.json"))
	}
	side := &recordingSide{fakeShown: fakeShown{origins: map[string]string{"%400": "arbor-live-one"}}}
	m.agents.UseLiveSidebar(side)
	viewers := &fakeViewers{}
	m.agents.UseViewerDesk(viewers)
	sc.env["TMUX"], sc.env["TMUX_PANE"] = "/tmp/fake-tmux,1,0", "%1" // Arbor runs in tmux, in pane %1
	ssh := filepath.Join(t.TempDir(), "ssh")
	if err := os.WriteFile(ssh, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ARBOR_SSH", ssh)
	m.agents.Inner().PollEvery = time.Hour // no poll starts while the keys are pressed
	goView(m, common.ViewAgents)
	m.agents.Inner().OtherOpen = true
	withStatuses(m, connectedTo("studio", studioRows(sc.a.Name)...))
	m.Update(windowSize(140, 40))
	m.View()
	if m.Vim() != vim {
		t.Fatalf("vim mode is %v, want %v", m.Vim(), vim)
	}
	return &guardScene{keyScene: sc, side: side, viewers: viewers, home: sc.ws.Home(), ssh: ssh}
}

// remoteTargets are the two kinds of remote row the cursor can stand on.
var remoteTargets = []string{"remote:studio:claude:a", "head:machine:studio"}

// guardAllowed are the keys that may work on a remote row, with what they
// may do; the guard's own list must say the same (TestGuardListsMatch).
var guardAllowed = func() map[string]bool {
	m := map[string]bool{"j": true, "k": true, "down": true, "up": true, "W": true, " ": true, "z": true,
		"s": true, "enter": true, "esc": true, "<": true, ">": true, ",": true, "?": true, ":": true, "q": true,
		"`":   true, // the flip key shows this computer's agent shown before: it never reads the cursor row
		"tab": true, // Tab switches to the inbox, whose items are all this computer's: it never reads the cursor row
		"~":   true} // Home only lists places; each one it opens is guarded on its own (a palette word goes through runPalette)
	for _, k := range ui.LabelKeys { // a letter shows this computer's agent: it never reads the cursor row
		m[k] = true
	}
	return m
}()

var guardVimAllowed = map[string]bool{"G": true, "g": true, "ctrl+d": true, "ctrl+u": true, "ctrl+f": true, "ctrl+b": true, "{": true, "}": true, "h": true, "l": true,
	"/": true, "n": true, "N": true, "0": true, "1": true, "2": true, "3": true, "4": true, "5": true, "6": true, "7": true, "8": true, "9": true}

// guardSideCalls are the pane-swap calls an allowed key may make on a remote
// row: Enter opens the remote agent (a viewer: never a local pane), Esc puts
// the shown agent back, and < > resize Arbor's own pane.
var guardSideCalls = map[string][]string{
	"enter": {"toggle-viewer %901", "label", "focus", "size"},
	"l":     {"toggle-viewer %901", "label", "focus", "size"}, // vim's l is Enter
	"esc":   {"hide"},
	"<":     {"size", "restore-size", "widen", "restore"},
	">":     {"size", "restore-size", "widen", "restore"},
	",":     {"hide"}, // Settings is a page: the shown agent goes back first (page.go)
	"~":     {"hide"}, // Home is a page too
	"?":     {"hide"}, // and the key list
}

// letterSideCall reports whether an agent letter may ask for this swap call:
// the show of the agent that holds it (never the row under the cursor), its
// label, focus and the list's size. A local agent's show is a Target of this
// computer; another machine's agent's show is only a viewer (remote true).
func letterSideCall(call string, remote bool) bool {
	if call == "label" || call == "focus" || call == "size" {
		return true
	}
	if remote {
		return strings.HasPrefix(call, "toggle-viewer %9")
	}
	return strings.HasPrefix(call, "toggle {")
}

func TestGuardListsMatch(t *testing.T) {
	if len(remoteKeys) != len(guardAllowed) || len(remoteVimKeys) != len(guardVimAllowed) {
		t.Fatalf("the guard lets %d keys and %d vim keys through; the tests expect %d and %d", len(remoteKeys), len(remoteVimKeys), len(guardAllowed), len(guardVimAllowed))
	}
	for k := range remoteKeys {
		if !guardAllowed[k] {
			t.Errorf("the guard lets %q through and no test says it may", k)
		}
	}
	for k := range remoteVimKeys {
		if !guardVimAllowed[k] {
			t.Errorf("the guard lets vim's %q through and no test says it may", k)
		}
	}
}

// everyTableKey is every key of the key table, every view's.
func everyTableKey() []string {
	seen := map[string]bool{}
	var out []string
	for _, k := range ui.KeyTable {
		for _, key := range k.Keys {
			if !seen[key] {
				seen[key] = true
				out = append(out, key)
			}
		}
	}
	return out
}

// pressOn puts the cursor on target, presses the keys (running what they
// return) and reports what changed: new tmux calls, new pane-swap calls, and
// whether Arbor's home changed.
func (g *guardScene) pressOn(t *testing.T, target string, seq ...string) (tmux [][]string, side []string, wrote bool, quit bool) {
	t.Helper()
	m := g.m
	m.agents.SetCursorKey(target)
	m.one.onPinned = false
	if row, ok := m.agents.CursorRow(); !ok || row.Key != target || row.Remote == nil {
		t.Fatalf("the cursor is not on %s", target)
	}
	tmuxBefore, sideBefore, homeBefore := len(g.tmuxCalls(t)), len(g.side.calls), homeState(t, g.home)
	m.notice = ""
	for _, key := range seq {
		_, cmd := m.Update(keyOf(key))
		quit = settleKey(m, cmd, 0) || quit
		m.View()
	}
	after := homeState(t, g.home)
	g.lastHomeChange = changedLines(homeBefore, after)
	return g.tmuxCalls(t)[tmuxBefore:], g.side.calls[sideBefore:], after != homeBefore, quit
}

// changedLines are the lines of after that before does not have.
func changedLines(before, after string) []string {
	old := map[string]bool{}
	for _, l := range strings.Split(before, "\n") {
		old[l] = true
	}
	var out []string
	for _, l := range strings.Split(after, "\n") {
		if !old[l] {
			out = append(out, l)
		}
	}
	return out
}

// touchesLocal reports whether a tmux call or a pane-swap call names the local
// agent's pane, %400, which studio's alpha shares.
func touchesLocal(tmux [][]string, side []string) bool {
	for _, c := range tmux {
		for _, a := range c {
			if strings.Contains(a, "%400") {
				return true
			}
		}
	}
	for _, c := range side {
		if strings.Contains(c, "%400") {
			return true
		}
	}
	return false
}

const refusal = "That works on studio itself."

// Every key of the key table, on a remote agent row and on a machine's
// heading: a key that may not work there runs nothing (no tmux, no pane swap,
// no write) and says so; a key that may work runs no tmux command that is not
// a read, makes only the pane-swap calls it is meant to, and never names the
// local pane that shares the remote row's pane id.
func TestNoLocalActionForARemoteRow(t *testing.T) {
	for _, vim := range []bool{true, false} {
		g := newGuardScene(t, vim)
		allowed := func(key string) bool { return guardAllowed[key] || vim && guardVimAllowed[key] }
		refusedKeys := 0
		for _, key := range everyTableKey() {
			for _, target := range remoteTargets {
				if allowed(key) || target == alphaRow && (key == "r" || key == "A" || key == "c") {
					continue // checked one by one below, each on a fresh scene
				}
				tmux, side, wrote, quit := g.pressOn(t, target, key)
				where := fmt.Sprintf("vim %v, %q on %s", vim, key, target)
				if len(tmux) > 0 || len(side) > 0 || wrote || quit {
					t.Errorf("%s: tmux %q, pane swap %q, home written %v, quit %v", where, tmux, side, wrote, quit)
				}
				if g.m.notice != refusal {
					t.Errorf("%s: the notice is %q, want %q", where, g.m.notice, refusal)
				}
				if row, _ := g.m.agents.CursorRow(); row.Key != target {
					t.Errorf("%s: the cursor moved to %q", where, row.Key)
				}
				refusedKeys++
			}
		}
		if refusedKeys < 20 {
			t.Fatalf("vim %v: only %d key presses were refused; the key table looks empty", vim, refusedKeys)
		}
		for _, key := range []string{"r", "A", "c"} {
			g := newGuardScene(t, vim)
			stub := stubAct(t, func(machines.ActRequest) (machines.ActResult, error) {
				return machines.ActResult{Version: machines.ActVersion, Said: "alpha is not asking a numbered question"}, nil
			})
			tmux, side, wrote, quit := g.pressOn(t, alphaRow, key)
			where := fmt.Sprintf("vim %v, %q on %s", vim, key, alphaRow)
			if len(tmux) > 0 || touchesLocal(tmux, side) || wrote || quit {
				t.Errorf("%s: tmux %q, pane swap %q, home written %v, quit %v", where, tmux, side, wrote, quit)
			}
			for _, c := range side {
				if strings.HasPrefix(c, "toggle") {
					t.Errorf("%s: a show was asked for: %q", where, c)
				}
			}
			if g.m.notice == refusal {
				t.Errorf("%s: refused, want it sent to studio", where)
			}
			for _, c := range stub.sent() {
				if c.machine.Name != "studio" || c.req.ID != "claude:a" || c.req.Pane != "%400" {
					t.Errorf("%s: a request for another agent: %+v", where, c)
				}
			}
		}
		keys := []string{}
		for key := range guardAllowed {
			keys = append(keys, key)
		}
		if vim {
			keys = append(keys, "l")
		}
		for _, key := range keys {
			for _, target := range remoteTargets {
				g := newGuardScene(t, vim)
				letter := ui.IsLabelKey(key)
				// Who holds the letter: a local agent's letter may show it (in
				// %400 too, it is its own letter); studio's agent's letter may
				// only open a viewer, and never names %400.
				remoteLetter := letter && strings.HasPrefix(g.m.agents.KeyOfLabel(key), "remote:")
				tmux, side, wrote, quit := g.pressOn(t, target, key)
				where := fmt.Sprintf("vim %v, %q on %s", vim, key, target)
				for _, call := range tmux {
					if !tmuxdesk.ReadingCommand(call) {
						t.Errorf("%s: tmux %q", where, call)
					}
				}
				if touchesLocal(tmux, side) && (!letter || remoteLetter) {
					t.Errorf("%s: the local pane %%400 was named: tmux %q, pane swap %q", where, tmux, side)
				}
				switch key {
				case "q":
					if !quit {
						t.Errorf("%s: q did not quit", where)
					}
					continue // quitting saves the session and puts the shown agent back
				case "s", "<", ">":
					// s saves hide_summaries, < and > the list's width: writes they may make
				case "enter", "l", "esc", "~", "?", ",", "F", "J", "K", "L", "M", "S", "T", "H", "E", "C", "U", "V", "X", "Z", "I", "O":
					// only a line in the daily log ("live view: showed ...")
					for _, c := range g.lastHomeChange {
						if !strings.HasPrefix(c, "log/") {
							t.Errorf("%s: Arbor's home was written: %q", where, c)
						}
					}
				default:
					if wrote {
						t.Errorf("%s: Arbor's home was written", where)
					}
				}
				for _, call := range side {
					if !slices.Contains(guardSideCalls[key], call) && !(letter && letterSideCall(call, remoteLetter)) {
						t.Errorf("%s: the pane swap was asked for %q", where, call)
					}
				}
				if remoteLetter && (len(g.viewers.specs) != 1 || g.viewers.specs[0].Machine != "studio") {
					t.Errorf("%s: studio's letter opened %d viewers (%+v)", where, len(g.viewers.specs), g.viewers.specs)
				}
				if g.m.notice == refusal {
					t.Errorf("%s: refused, but it may work there", where)
				}
				if key == "enter" || key == "l" {
					if len(g.viewers.specs) != 1 || !slices.Contains(side, "toggle-viewer %901") || !strings.Contains(g.m.notice, "back to the list") {
						t.Errorf("%s: Enter opened %d viewers, swaps %q, says %q", where, len(g.viewers.specs), side, g.m.notice)
					}
				}
			}
		}
	}
}

// Enter on a remote row opens a viewer running exactly this ssh; Enter again
// closes it. Studio's alpha has the pane id of the local agent shown beside
// Arbor (%400), and nothing that happens names that pane: no tmux call, no
// swap. Switching works every way: remote to remote, remote to local, local
// to remote, and Esc closes a remote one.
func TestOpeningARemoteRowNeverTouchesTheLocalPane(t *testing.T) {
	g := newGuardScene(t, false)
	m := g.m
	studio := machines.Machine{Name: "studio", Dest: "studio.local"}
	wantArgv := append([]string{g.ssh}, machines.ViewerArgs(studio, machines.RemoteCommand(studio, "attach", "%400"))...)

	tmux, side, _, _ := g.pressOn(t, "remote:studio:claude:a", "enter")
	if len(g.viewers.specs) != 1 {
		t.Fatalf("Enter opened %d viewers (%q)", len(g.viewers.specs), m.notice)
	}
	spec := g.viewers.specs[0]
	if !slices.Equal(spec.Argv, wantArgv) || spec.Machine != "studio" || spec.ID != "claude:a" || spec.Owner != os.Getpid() {
		t.Fatalf("the viewer runs %q for %+v, want %q", spec.Argv, spec, wantArgv)
	}
	if touchesLocal(tmux, side) || !slices.Contains(side, "toggle-viewer %901") {
		t.Fatalf("open: tmux %q, swaps %q", tmux, side)
	}
	if _, shown := g.side.origins["%901"]; !shown || len(g.viewers.closed) != 0 {
		t.Fatalf("after the open: shown %v, closed %q", g.side.origins, g.viewers.closed)
	}
	// The local agent went back (the swap does that): Esc's hint is there.
	if bar := barLine(t, m); !strings.Contains(bar, "Esc hides") {
		t.Errorf("no Esc hint while studio's alpha is shown: %q", bar)
	}

	// Enter again on the same row: put back and closed.
	tmux, side, _, _ = g.pressOn(t, "remote:studio:claude:a", "enter")
	if touchesLocal(tmux, side) || !slices.Equal(g.viewers.closed, []string{"%901"}) || len(g.side.origins) != 0 {
		t.Fatalf("close: tmux %q, swaps %q, closed %q, shown %v", tmux, side, g.viewers.closed, g.side.origins)
	}
	if !strings.HasPrefix(m.notice, "Closed alpha on studio") {
		t.Errorf("the close says %q", m.notice)
	}

	// Remote to remote: zed, then alpha; zed's viewer closes when alpha shows.
	g.pressOn(t, "remote:studio:claude:z", "enter")
	tmux, side, _, _ = g.pressOn(t, "remote:studio:claude:a", "enter")
	if touchesLocal(tmux, side) || !slices.Equal(g.viewers.closed, []string{"%901", "%902"}) {
		t.Fatalf("remote to remote: closed %q, swaps %q", g.viewers.closed, side)
	}
	if _, shown := g.side.origins["%903"]; !shown {
		t.Fatalf("alpha's viewer is not shown: %v", g.side.origins)
	}
	// The machine's own desk: the same ssh, with arbor desk.
	g.pressOn(t, "head:machine:studio", "enter")
	desk := g.viewers.specs[len(g.viewers.specs)-1]
	if want := append([]string{g.ssh}, machines.ViewerArgs(studio, machines.RemoteCommand(studio, "desk"))...); !slices.Equal(desk.Argv, want) || desk.ID != "" {
		t.Fatalf("the desk runs %q (id %q), want %q", desk.Argv, desk.ID, want)
	}
	if !slices.Equal(g.viewers.closed, []string{"%901", "%902", "%903"}) {
		t.Fatalf("remote to desk: closed %q", g.viewers.closed)
	}

	// Remote to local: Enter on the local agent; the desk's viewer closes.
	m.agents.SetCursorKey(localAgentKey(t, m))
	_, cmd := m.Update(keyOf("enter"))
	settleKey(m, cmd, 0)
	if _, shown := g.side.origins["%400"]; !shown || !slices.Equal(g.viewers.closed, []string{"%901", "%902", "%903", "%904"}) {
		t.Fatalf("remote to local: shown %v, closed %q", g.side.origins, g.viewers.closed)
	}

	// Local to remote, then Esc from the remote row closes it.
	tmux, side, _, _ = g.pressOn(t, "remote:studio:claude:a", "enter")
	if touchesLocal(tmux, side) {
		t.Fatalf("local to remote: tmux %q, swaps %q", tmux, side)
	}
	if _, shown := g.side.origins["%905"]; !shown {
		t.Fatalf("local to remote: shown %v", g.side.origins)
	}
	tmux, side, _, _ = g.pressOn(t, "remote:studio:claude:a", "esc")
	if touchesLocal(tmux, side) || !slices.Equal(side, []string{"hide"}) || g.viewers.closed[len(g.viewers.closed)-1] != "%905" {
		t.Fatalf("Esc: swaps %q, closed %q", side, g.viewers.closed)
	}
	if !strings.HasPrefix(m.notice, "Closed alpha on studio") {
		t.Errorf("Esc says %q", m.notice)
	}
}

// localAgentKey is the key of the local tmux agent (the one in pane %400).
func localAgentKey(t *testing.T, m *Model) string {
	t.Helper()
	for _, r := range m.agents.AgentRows() {
		if r.Remote == nil && r.TmuxName == "arbor-live-one" {
			return r.Key
		}
	}
	t.Fatal("no local agent in arbor-live-one")
	return ""
}

// Enter on a remote row without a pane opens nothing and says why.
func TestRemoteRowWithoutAPane(t *testing.T) {
	g := newGuardScene(t, false)
	rows := append(studioRows(g.a.Name),
		machines.Row{ID: "term:1", Project: g.a.Name, Runtime: "claude", Name: "in-a-terminal", State: "working", Dim: true},
		machines.Row{ID: "rec:1", Project: "Recent", Runtime: "claude", Name: "done-one", State: "finished"},
		machines.Row{ID: "claude:nopane", Project: g.a.Name, Runtime: "claude", Name: "nopane", State: "idle"})
	withStatuses(g.m, connectedTo("studio", rows...))
	g.m.Update(windowSize(140, 40))
	for target, words := range map[string]string{
		"remote:studio:term:1":        "terminal session on studio",
		"remote:studio:rec:1":         "finished on studio",
		"remote:studio:claude:nopane": "no tmux pane on studio",
	} {
		tmux, side, _, _ := g.pressOn(t, target, "enter")
		if len(g.viewers.specs) != 0 || len(side) != 0 || len(tmux) != 0 {
			t.Errorf("%s: opened %d viewers, swaps %q, tmux %q", target, len(g.viewers.specs), side, tmux)
		}
		if !strings.Contains(g.m.notice, words) {
			t.Errorf("%s: Enter says %q, want it to hold %q", target, g.m.notice, words)
		}
	}
	// A machine that is not connected: its rows are old, so they are not opened.
	st := connectedTo("studio", studioRows(g.a.Name)...)
	st.Phase = machines.Unreachable
	withStatuses(g.m, st)
	g.m.Update(windowSize(140, 40))
	g.pressOn(t, "remote:studio:claude:z", "enter")
	if len(g.viewers.specs) != 0 || !strings.Contains(g.m.notice, "not connected") {
		t.Errorf("a stale row: %d viewers, %q", len(g.viewers.specs), g.m.notice)
	}
}

// The hint line on a remote row and on a machine's heading names what works
// there: Enter, s and W (and Esc while something is shown).
func TestRemoteHints(t *testing.T) {
	g := newGuardScene(t, false)
	g.m.Update(windowSize(200, 40))
	for target, want := range map[string][]string{
		"remote:studio:claude:a": {"↵ open", "s dim lines", "W next", "Esc hides"},
		"head:machine:studio":    {"↵ open its desk", "space fold", "s dim lines", "W next", "Esc hides"},
	} {
		g.m.agents.SetCursorKey(target)
		bar := barLine(t, g.m)
		for _, w := range want {
			if !strings.Contains(bar, w) {
				t.Errorf("%s: the hint line %q does not say %q", target, bar, w)
			}
		}
		if strings.Count(bar, "W next") > 1 {
			t.Errorf("%s: W twice: %q", target, bar)
		}
	}
}

// barLine is the one screen's bottom line of keys as it is drawn when no
// notice covers it, with one agent needing you (so W is there).
func barLine(t *testing.T, m *Model) string {
	t.Helper()
	m.View()
	return ansi.Strip(ui.RenderOneBar(m.oneBar(1)))
}

// The second key of a fold chord goes to the chord, which folds or does
// nothing: z then a folds studio; z then d (a delete elsewhere) does nothing.
func TestFoldChordOnARemoteRow(t *testing.T) {
	for _, vim := range []bool{true, false} {
		g := newGuardScene(t, vim)
		tmux, side, wrote, _ := g.pressOn(t, "remote:studio:claude:a", "z", "d")
		if len(tmux) > 0 || len(side) > 0 || wrote {
			t.Fatalf("vim %v: z d did something: %q %q %v", vim, tmux, side, wrote)
		}
		g.pressOn(t, "head:machine:studio", "z", "a")
		for _, r := range g.m.agents.AgentRows() {
			if r.Remote != nil && !r.Head {
				t.Fatalf("vim %v: z a did not fold studio", vim)
			}
		}
	}
}

// typed is the key presses that type a palette line and run it.
func typed(word string) []string {
	seq := []string{":"}
	for _, r := range word {
		seq = append(seq, string(r))
	}
	return append(seq, "enter")
}

// Every palette word is classified (remotePaletteWords). With the cursor on a
// remote row a word that acts on the row under the cursor is refused before it
// runs (with its argument too); a word that does not runs, and names no local
// pane. A word that is not classified is refused.
func TestPaletteWordsOnARemoteRow(t *testing.T) {
	// :usage runs a real `claude -p` turn in the background. Left real, it
	// outlived the key's wait (settleKey gives up after 300ms) on a loaded
	// machine and wrote into the test's home after the test ended ("directory
	// not empty" at TempDir cleanup). This test only checks where the word
	// may run, so the turn answers at once.
	oldProbe := runUsageProbe
	runUsageProbe = func(context.Context) ([]llm.UsageWindow, error) { return nil, nil }
	t.Cleanup(func() { runUsageProbe = oldProbe })
	var words []string
	for _, c := range paletteCmds {
		allowed, classified := remotePaletteWords[c.name]
		if !classified {
			t.Errorf(":%s is not classified in remotePaletteWords", c.name)
		}
		_ = allowed
		words = append(words, c.name)
	}
	if len(remotePaletteWords) != len(paletteCmds) {
		t.Errorf("remotePaletteWords has %d words, the palette %d", len(remotePaletteWords), len(paletteCmds))
	}
	withArgs := map[string]string{"machine remove studio": "machine", "machine add x y": "machine",
		"project add /tmp": "project", "usage refresh": "usage", "q": "quit"}
	for line := range withArgs {
		words = append(words, line)
	}
	for _, vim := range []bool{true, false} {
		refusedScene := newGuardScene(t, vim)
		for _, word := range words {
			name := word
			if n, ok := withArgs[word]; ok {
				name = n
			}
			for _, target := range remoteTargets {
				where := fmt.Sprintf("vim %v, :%s on %s", vim, word, target)
				if !remotePaletteWords[name] {
					tmux, side, wrote, quit := refusedScene.pressOn(t, target, typed(word)...)
					if len(tmux) > 0 || len(side) > 0 || wrote || quit {
						t.Errorf("%s: tmux %q, pane swap %q, home written %v, quit %v", where, tmux, side, wrote, quit)
					}
					if refusedScene.m.notice != refusal {
						t.Errorf("%s: the notice is %q, want %q", where, refusedScene.m.notice, refusal)
					}
					continue
				}
				g := newGuardScene(t, vim)
				tmux, side, _, _ := g.pressOn(t, target, typed(word)...)
				if g.m.notice == refusal {
					t.Errorf("%s: refused, but it acts on no row", where)
				}
				if touchesLocal(tmux, side) && name != "quit" {
					t.Errorf("%s: the local pane %%400 was named: tmux %q, swaps %q", where, tmux, side)
				}
				for _, call := range side {
					if strings.HasPrefix(call, "toggle") {
						t.Errorf("%s: a show was asked for: %q", where, call)
					}
				}
			}
		}
	}
	// A word added to the palette without a class is refused.
	saved := paletteCmds
	t.Cleanup(func() { paletteCmds = saved })
	ran := false
	paletteCmds = append(append([]paletteCmd{}, saved...), paletteCmd{name: "zzznew", help: "new", run: func(*Model, string) tea.Cmd { ran = true; return nil }})
	g := newGuardScene(t, false)
	g.pressOn(t, "remote:studio:claude:a", typed("zzznew")...)
	if ran || g.m.notice != refusal {
		t.Fatalf("an unclassified word: ran %v, notice %q", ran, g.m.notice)
	}
}

// drive runs a command, hands its message to the model, and goes on with the
// command that brings, for steps messages; it returns the command it did not
// run yet (a tick waits its real time).
func drive(m *Model, cmd tea.Cmd, steps int) tea.Cmd {
	if cmd == nil || steps == 0 {
		return cmd
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	var msg tea.Msg
	select {
	case msg = <-done:
	case <-time.After(3 * time.Second):
		return nil
	}
	switch msg := msg.(type) {
	case tea.BatchMsg:
		var left tea.Cmd
		for _, c := range msg {
			if l := drive(m, c, steps); l != nil && left == nil {
				left = l
			}
		}
		return left
	case nil, tea.QuitMsg:
		return nil
	default:
		_, next := m.Update(msg)
		return drive(m, next, steps-1)
	}
}

// When the ssh of a shown viewer ends, the watch puts it back (the layout is
// whole again: nothing is shown, no stand-in left), closes it with its proof,
// and says what happened in words.
func TestShownRemoteAgentThatEnds(t *testing.T) {
	for _, c := range []struct {
		target string
		state  tmuxdesk.ViewerState
		words  string
	}{
		{"remote:studio:claude:a", tmuxdesk.ViewerState{Dead: true, Status: 255}, "Lost the connection to studio. Enter opens it again."},
		{"remote:studio:claude:a", tmuxdesk.ViewerState{Gone: true}, "Lost the connection to studio. Enter opens it again."},
		{"remote:studio:claude:a", tmuxdesk.ViewerState{Dead: true, Status: 1}, "That agent's pane is gone on studio."},
		{"remote:studio:claude:a", tmuxdesk.ViewerState{Dead: true, Status: 0}, "That agent's pane is gone on studio."},
		{"head:machine:studio", tmuxdesk.ViewerState{Dead: true, Status: 0}, "studio's desk closed. Enter on its heading opens it again."},
		{"head:machine:studio", tmuxdesk.ViewerState{Dead: true, Status: 1}, "Couldn't open studio's desk (arbor desk ended with status 1)"},
		{"head:machine:studio", tmuxdesk.ViewerState{Dead: true, Status: 255}, "Lost the connection to studio."},
	} {
		g := newGuardScene(t, false)
		m := g.m
		m.agents.SetCursorKey(c.target)
		_, cmd := m.Update(keyOf("enter"))
		if len(g.viewers.opened) != 1 {
			t.Fatalf("%s: nothing opened: %q", c.target, m.notice)
		}
		pane := g.viewers.opened[0].Pane
		// Still running: the watch looks (a tick, a read) and leaves it.
		hides := g.side.hides
		next := drive(m, cmd, 2)
		if _, shown := g.side.origins[pane]; !shown || g.side.hides != hides || len(g.viewers.closed) != 0 || next == nil {
			t.Fatalf("%s: a live viewer was put back or closed, or the watch stopped (%v)", c.target, next == nil)
		}
		// Now its ssh ends; the next look sees it.
		g.viewers.state = c.state
		m.notice = ""
		drive(m, next, 2)
		if len(g.side.origins) != 0 || g.side.hides != hides+1 || !slices.Equal(g.viewers.closed, []string{pane}) {
			t.Fatalf("%v: shown %v, hides %d, closed %q", c.state, g.side.origins, g.side.hides-hides, g.viewers.closed)
		}
		if !strings.HasPrefix(m.notice, c.words) {
			t.Errorf("%v on %s: the notice is %q, want %q", c.state, c.target, m.notice, c.words)
		}
	}
}

// The guard fails closed: a key that is in no list is refused on a remote
// row, whatever it is (keys outside the key table too); the bare digits stay
// refused, and "c" stays refused on a machine's own heading; an agent letter
// goes through (it shows this computer's agent with that letter, and reads no
// row).
func TestGuardFailsClosedOutsideTheKeyTable(t *testing.T) {
	g := newGuardScene(t, false)
	for _, k := range []tea.KeyMsg{
		{Type: tea.KeyCtrlX}, {Type: tea.KeyF12}, {Type: tea.KeyCtrlBackslash}, {Type: tea.KeyInsert},
		{Type: tea.KeyRunes, Runes: []rune("µ")}, {Type: tea.KeyRunes, Runes: []rune("c")}, {Type: tea.KeyRunes, Runes: []rune("1")},
		{Type: tea.KeyRunes, Runes: []rune("x"), Alt: true},
	} {
		for _, target := range remoteTargets {
			if k.String() == "c" && target == alphaRow {
				continue
			}
			g.m.agents.SetCursorKey(target)
			before, sideBefore, home := len(g.tmuxCalls(t)), len(g.side.calls), homeState(t, g.home)
			g.m.notice = ""
			_, cmd := g.m.Update(k)
			quit := settleKey(g.m, cmd, 0)
			where := fmt.Sprintf("%q on %s", k.String(), target)
			if g.m.notice != refusal || quit || len(g.tmuxCalls(t)) != before || len(g.side.calls) != sideBefore || homeState(t, g.home) != home {
				t.Errorf("%s: notice %q, quit %v, ran something %v", where, g.m.notice, quit, len(g.tmuxCalls(t)) != before || len(g.side.calls) != sideBefore)
			}
		}
	}
	// An agent letter of this computer: not refused, and it shows that agent.
	for _, target := range remoteTargets {
		g := newGuardScene(t, false)
		tmux, side, _, _ := g.pressOn(t, target, "L")
		if g.m.notice == refusal || !slices.ContainsFunc(side, func(c string) bool { return strings.HasPrefix(c, "toggle {PaneID:%800") }) {
			t.Errorf("L on %s: notice %q, swaps %q, tmux %q", target, g.m.notice, side, tmux)
		}
	}
}

// A viewer whose close is refused (its pane is not as recorded) is not
// forgotten: the notice says so once, every later show, put-back and quit
// tries again, and once the close goes through it is gone.
func TestARefusedCloseKeepsTheViewer(t *testing.T) {
	g := newGuardScene(t, false)
	m := g.m
	g.viewers.refuse = map[string]error{"%901": fmt.Errorf("%w: its pane does not carry the viewer tag", tmuxdesk.ErrNotViewer)}
	g.pressOn(t, "remote:studio:claude:a", "enter")
	g.pressOn(t, "remote:studio:claude:a", "enter") // put back; the close is refused
	if !strings.Contains(m.notice, "Left the view of alpha on studio open (tmux session arbor-viewer-1)") || len(g.viewers.closed) != 0 {
		t.Fatalf("notice %q, closed %q", m.notice, g.viewers.closed)
	}
	g.pressOn(t, "remote:studio:claude:z", "enter") // another show: tried again, said no more
	if strings.Contains(m.notice, "Left the view") || !slices.Equal(g.viewers.tries, []string{"%901", "%901"}) {
		t.Fatalf("notice %q, tries %q", m.notice, g.viewers.tries)
	}
	delete(g.viewers.refuse, "%901")
	m.agents.PutBackLive() // quitting: both close now
	if !slices.Equal(g.viewers.closed, []string{"%902", "%901"}) && !slices.Equal(g.viewers.closed, []string{"%901", "%902"}) {
		t.Fatalf("closed %q", g.viewers.closed)
	}
	n := len(g.viewers.tries)
	m.agents.PutBackLive()
	if len(g.viewers.tries) != n {
		t.Fatalf("a closed viewer was tried again: %q", g.viewers.tries)
	}
}
