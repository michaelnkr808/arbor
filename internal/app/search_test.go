package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/convsearch"
	"github.com/michaelnkr808/arbor/internal/crew"
	"github.com/michaelnkr808/arbor/internal/tree"
)

const (
	searchConvBg    = "0b0e0000-0000-4000-8000-0000000000b1"
	searchConvNeedy = "0b0e0000-0000-4000-8000-0000000000b2"
	searchConvOther = "0b0e0000-0000-4000-8000-0000000000b3"
)

type searchScene struct {
	*keyScene
	claude, proj string
	now          time.Time
}

func searchLine(t *testing.T, typ string, at time.Time, cwd string, content any) string {
	t.Helper()
	b, err := json.Marshal(map[string]any{"type": typ, "timestamp": at.UTC().Format(time.RFC3339Nano), "cwd": cwd,
		"message": map[string]any{"role": typ, "content": content}})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func (s *searchScene) conversation(t *testing.T, id string, age time.Duration, lines ...string) {
	t.Helper()
	p := filepath.Join(s.claude, "projects", crew.Slug(s.proj), id+".jsonl")
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	mt := s.now.Add(-age)
	if err := os.Chtimes(p, mt, mt); err != nil {
		t.Fatal(err)
	}
}

func (s *searchScene) record(t *testing.T, name, conv string) {
	t.Helper()
	for _, st := range s.m.usableStores() {
		for _, n := range st.tree.State().Nodes {
			if n.Type == tree.NodeAgent && n.Title == name {
				n.ResumeID = conv
				return
			}
		}
	}
	t.Fatalf("no record of %s", name)
}

func newSearchScene(t *testing.T, w, h int) *searchScene {
	t.Helper()
	sc := oneSceneKeys(t, w, h)
	claude := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", claude)
	t.Setenv("CODEX_HOME", t.TempDir())
	s := &searchScene{keyScene: sc, claude: claude, proj: sc.a.Path, now: time.Now()}
	s.record(t, "bg-one", searchConvBg)
	s.record(t, "needy", searchConvNeedy)
	hour := time.Hour
	s.conversation(t, searchConvBg, 2*hour,
		searchLine(t, "user", s.now.Add(-3*hour), s.proj, "why did we pick the lantern design last week?"),
		searchLine(t, "assistant", s.now.Add(-3*hour+time.Minute), s.proj, []any{map[string]any{"type": "text", "text": "We picked the lantern design because it draws fast."}}),
		searchLine(t, "assistant", s.now.Add(-3*hour+2*time.Minute), s.proj, []any{map[string]any{"type": "thinking", "thinking": "lantern thoughts stay out"}}),
	)
	s.conversation(t, searchConvNeedy, time.Minute,
		searchLine(t, "user", s.now.Add(-5*time.Minute), s.proj, "is the lantern still on?"),
	)
	s.conversation(t, searchConvOther, time.Minute,
		searchLine(t, "user", s.now.Add(-time.Minute), s.proj, "a lantern in a conversation Arbor has no record of"),
	)
	return s
}

func typeWords(m *Model, words string) {
	for _, r := range words {
		if r == ' ' {
			m.Update(tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}})
		} else {
			m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		}
		m.View()
	}
}

func settleSearch(t *testing.T, m *Model, cmd tea.Cmd) {
	t.Helper()
	cmds := []tea.Cmd{cmd}
	for i := 0; i < 200 && len(cmds) > 0; i++ {
		var next []tea.Cmd
		for _, c := range cmds {
			if c == nil {
				continue
			}
			for _, n := range feed(m, c) {
				if n != nil {
					next = append(next, n)
				}
			}
		}
		cmds = next
		m.View()
	}
	if m.search.running {
		t.Fatal("the search did not end")
	}
}

func openSearch(t *testing.T, m *Model) {
	t.Helper()
	command(m, "search")
	if m.one.overlay != ovSearch {
		t.Fatalf(":search did not open the page (notice %q)", m.notice)
	}
}

func TestSearchFindsWhatWasSaidNewestFirstAndEnterGoesToTheAgent(t *testing.T) {
	s := newSearchScene(t, 120, 34)
	m := s.m
	openSearch(t, m)
	if screen := oneScreenText(m); !strings.Contains(screen, "Search") || !strings.Contains(screen, "↵ search") {
		t.Fatalf("the page does not show:\n%s", screen)
	}
	typeWords(m, "lantern")
	settleSearch(t, m, pressCmd(m, "enter"))
	screen := oneScreenText(m)
	for _, want := range []string{"proj-005 · needy", "proj-005 · bg-one", "is the lantern still on?", "We picked the lantern design", "why did we pick the lantern design", "you", "the agent", "3 places, newest first", "↵ agent"} {
		if !strings.Contains(screen, want) {
			t.Errorf("no %q on the page:\n%s", want, screen)
		}
	}
	for _, not := range []string{"no record of", "lantern thoughts"} {
		if strings.Contains(screen, not) {
			t.Errorf("%q is on the page:\n%s", not, screen)
		}
	}
	if strings.Index(screen, "still on?") > strings.Index(screen, "We picked") || strings.Index(screen, "We picked") > strings.Index(screen, "why did we") {
		t.Errorf("not newest first:\n%s", screen)
	}
	press(m, "j")
	press(m, "enter")
	row, _ := m.agents.CursorRow()
	if m.one.overlay != ovNone || row.Key != "claude:ag000001" {
		t.Errorf("Enter: overlay %q, cursor on %q", m.one.overlay.name(), row.Key)
	}
	if m.agents.IsShown() {
		t.Error("Enter showed the agent beside Arbor")
	}
}

func TestSearchEscGoesBackWhereItCameFrom(t *testing.T) {
	s := newSearchScene(t, 120, 34)
	m := s.m
	openSearch(t, m)
	press(m, "esc")
	if m.one.overlay != ovNone {
		t.Errorf("Esc from the list's :search left %q open", m.one.overlay.name())
	}
	press(m, "~")
	m.View()
	for i, p := range homePlaces() {
		if p.name == "Search" {
			for range i {
				press(m, "j")
			}
		}
	}
	press(m, "enter")
	m.View()
	if m.one.overlay != ovSearch {
		t.Fatalf("Home's Search row opened %q (notice %q)", m.one.overlay.name(), m.notice)
	}
	typeWords(m, "lantern")
	settleSearch(t, m, pressCmd(m, "enter"))
	press(m, "esc")
	m.View()
	if m.one.overlay != ovHome {
		t.Errorf("Esc on the results of a Search opened from Home went to %q", m.one.overlay.name())
	}
}

func TestSearchNewWordsOrLeavingCancelTheScan(t *testing.T) {
	for _, leave := range []string{"type", "esc"} {
		s := newSearchScene(t, 120, 34)
		m := s.m
		started := make(chan struct{})
		stopped := make(chan struct{})
		was := searchScan
		searchScan = func(ctx context.Context, q convsearch.Query, o convsearch.Options) (convsearch.Result, error) {
			close(started)
			<-ctx.Done()
			close(stopped)
			return convsearch.Result{}, ctx.Err()
		}
		openSearch(t, m)
		typeWords(m, "lantern")
		cmd := pressCmd(m, "enter")
		<-started
		if !strings.Contains(oneScreenText(m), "Looking") {
			t.Errorf("%s: the page does not say it is looking:\n%s", leave, oneScreenText(m))
		}
		if leave == "type" {
			press(m, "/")
			typeWords(m, "s")
		} else {
			press(m, "esc")
		}
		select {
		case <-stopped:
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: the scan was not cancelled", leave)
		}
		if msg := cmd(); msg != nil {
			if _, next := m.Update(msg); next != nil {
				t.Errorf("%s: a cancelled search asked for more", leave)
			}
		}
		if leave == "type" && !strings.Contains(oneScreenText(m), "Stopped") {
			t.Errorf("the page does not say the search stopped:\n%s", oneScreenText(m))
		}
		searchScan = was
	}
}

func TestSearchResultsAppearWhileTheScanRuns(t *testing.T) {
	s := newSearchScene(t, 120, 34)
	m := s.m
	release := make(chan struct{})
	was := searchScan
	defer func() { searchScan = was }()
	now := m.oneNow()
	searchScan = func(ctx context.Context, q convsearch.Query, o convsearch.Options) (convsearch.Result, error) {
		o.OnHits([]convsearch.Hit{{ConversationID: searchConvNeedy, Role: convsearch.RoleUser, At: now.Add(-time.Hour), Text: "an early lantern", Marks: []convsearch.Mark{{Start: 9, End: 16}}, File: "f", Line: 1}})
		o.OnRead(now.Add(-50 * time.Hour))
		select {
		case <-release:
		case <-ctx.Done():
		}
		return convsearch.Result{}, ctx.Err()
	}
	openSearch(t, m)
	typeWords(m, "lantern")
	cmd := pressCmd(m, "enter")
	for i := 0; i < 2 && cmd != nil; i++ {
		_, cmd = m.Update(cmd())
		m.View()
		if strings.Contains(oneScreenText(m), "back to 2 days ago") {
			break
		}
	}
	screen := oneScreenText(m)
	if !strings.Contains(screen, "an early lantern") || !strings.Contains(screen, "Looking… back to 2 days ago · 1 place so far") {
		t.Errorf("no result while the scan runs:\n%s", screen)
	}
	press(m, "esc")
	close(release)
}

func TestSearchSaysWhenTheAgentIsNoLongerOnTheList(t *testing.T) {
	s := newSearchScene(t, 120, 34)
	m := s.m
	openSearch(t, m)
	typeWords(m, "lantern")
	settleSearch(t, m, pressCmd(m, "enter"))
	a := m.search.agents[searchConvNeedy]
	a.liveKey, a.nodeID = "claude:gone00000", "no-such-record"
	m.search.agents[searchConvNeedy] = a
	press(m, "enter")
	if m.one.overlay != ovSearch || !strings.Contains(m.notice, "needy in proj-005 has ended") {
		t.Errorf("Enter on an agent that is gone: overlay %q, notice %q", m.one.overlay.name(), m.notice)
	}
	if !strings.Contains(oneScreenText(m), "has ended") {
		t.Errorf("the bottom line does not say so:\n%s", oneScreenText(m))
	}
}

func TestSearchShowsHostileTranscriptTextAsPlainText(t *testing.T) {
	s := newSearchScene(t, 100, 30)
	m := s.m
	s.conversation(t, searchConvNeedy, time.Minute,
		searchLine(t, "user", s.now.Add(-2*time.Minute), s.proj, "lantern \x1b]52;c;cGF5bG9hZA==\x07 \x1b[2J\u202eevil\u202c \x9b31m next\nline \x00 \u200b end"),
	)
	openSearch(t, m)
	typeWords(m, "lantern")
	settleSearch(t, m, pressCmd(m, "enter"))
	screen := m.View()
	for _, bad := range []string{"\x1b]52", "\x07", "\x1b[2J", "\u202e", "\u202c", "\x9b", "\x00", "\u200b"} {
		if strings.Contains(screen, bad) {
			t.Errorf("the page drew %q", bad)
		}
	}
	if !strings.Contains(oneScreenText(m), "evil") || !strings.Contains(oneScreenText(m), "next line") {
		t.Errorf("the text is not shown on one line:\n%s", oneScreenText(m))
	}
}

func TestSearchKeepsTheListPollingDuringASlowScan(t *testing.T) {
	s := newSearchScene(t, 120, 34)
	m := s.m
	started := make(chan struct{})
	release := make(chan struct{})
	was := searchScan
	defer func() { searchScan = was }()
	searchScan = func(ctx context.Context, q convsearch.Query, o convsearch.Options) (convsearch.Result, error) {
		close(started)
		select {
		case <-release:
		case <-ctx.Done():
		}
		return convsearch.Result{}, ctx.Err()
	}
	openSearch(t, m)
	typeWords(m, "lantern")
	cmd := pressCmd(m, "enter")
	<-started
	s.listing(
		interactive("i0000001", "one", s.a.Path, 500, "working", "busy"),
		working("ag000001", "bg-one", s.a.Path),
		blocked("ag000002", "needy", s.a.Path),
		working("ag000003", "late-comer", s.a.Path),
	)
	s.poll(t)
	found := false
	for _, r := range m.agents.AgentRows() {
		found = found || r.Name == "late-comer"
	}
	if !found {
		t.Errorf("the poll during the search did not list the new agent: %v", rowNames(m))
	}
	if !m.search.running || m.one.overlay != ovSearch {
		t.Errorf("the search stopped or the page closed while the list polled")
	}
	close(release)
	settleSearch(t, m, cmd)
}
