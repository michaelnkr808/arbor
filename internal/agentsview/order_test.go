package agentsview

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func programRows(project string) []Row {
	var rows []Row
	for _, k := range programs.All() {
		r := Row{Key: "row:" + k.Runtime, TmuxName: "agent-" + k.Runtime, ProjectID: project}
		r.Name, r.Runtime = "agent-"+k.Runtime, k.Runtime
		rows = append(rows, r)
	}
	return rows
}

func namesOf(rows []Row) []string {
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = r.Name
	}
	return out
}

func TestTheSavedOrderHoldsForAgentsOfEveryProgram(t *testing.T) {
	s, h, a, _ := newState(t)
	rows := programRows(a.ID)
	s.sortDesk(rows)
	want := namesOf(rows)
	slices.Reverse(want)
	var keys []string
	for _, n := range want {
		keys = append(keys, orderName(n))
	}
	saved, err := h.ws.UpdatePipelineOrder(a.ID, func([]string) []string { return keys })
	if err != nil {
		t.Fatal(err)
	}
	OrdersOf(s).AgentOrderSaved(a.ID, saved)
	fresh := Row{Key: "new", TmuxName: "a-new-one", ProjectID: a.ID}
	fresh.Name = "a-new-one"
	rows = append([]Row{fresh}, programRows(a.ID)...)
	s.sortDesk(rows)
	if got := namesOf(rows); !slices.Equal(got, append(want, "a-new-one")) {
		t.Errorf("sorted %v, want %v and the new agent last", got, want)
	}
}

func TestAPollStartedBeforeASaveDoesNotBringTheOldOrderBack(t *testing.T) {
	s, h, a, _ := newState(t)
	projects := map[string]workspace.Project{a.ID: a}
	old := readSavedOrders(h.ws, projects, s.agents.order.changes)
	saved, err := h.ws.UpdatePipelineOrder(a.ID, func([]string) []string { return []string{"name:b", "name:a"} })
	if err != nil {
		t.Fatal(err)
	}
	OrdersOf(s).AgentOrderSaved(a.ID, saved)
	OrdersOf(s).takeOrders(old)
	if got := OrdersOf(s).AgentOrder(a.ID); !slices.Equal(got, saved) {
		t.Errorf("the late poll left %v, want %v", got, saved)
	}
	if _, err := h.ws.UpdatePipelineOrder(a.ID, func([]string) []string { return []string{"name:c"} }); err != nil {
		t.Fatal(err)
	}
	if got := OrdersOf(s).AgentOrder(a.ID); !slices.Equal(got, saved) {
		t.Errorf("the order was read again outside a poll: %v", got)
	}
	OrdersOf(s).takeOrders(readSavedOrders(h.ws, projects, s.agents.order.changes))
	if got := OrdersOf(s).AgentOrder(a.ID); !slices.Equal(got, []string{"name:c"}) {
		t.Errorf("the next poll read %v", got)
	}
}

func TestADamagedOrderFileIsSaidOnceAndReadsAsTheAutomaticOrder(t *testing.T) {
	s, h, a, _ := newState(t)
	path := h.ws.PipelineLayoutPath(a.ID)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	projects := map[string]workspace.Project{a.ID: a}
	OrdersOf(s).takeOrders(readSavedOrders(h.ws, projects, 0))
	if !strings.Contains(h.notice, "damaged") || len(OrdersOf(s).AgentOrder(a.ID)) != 0 {
		t.Errorf("notice %q, order %v", h.notice, OrdersOf(s).AgentOrder(a.ID))
	}
	h.notice = ""
	OrdersOf(s).takeOrders(readSavedOrders(h.ws, projects, 0))
	if h.notice != "" {
		t.Errorf("said again: %q", h.notice)
	}
}

func TestARenamedAgentKeepsItsPlaceWhenARestartTakesTheNameBack(t *testing.T) {
	s, _, a, _ := newState(t)
	row := func(name, tmux string) Row {
		r := Row{Key: "row:" + tmux, TmuxName: tmux, ProjectID: a.ID}
		r.Name = name
		return r
	}
	rows := []Row{row("first", "first"), row("owner's word", "planner")}
	names := OrdersOf(s).orderNames(rows)
	OrdersOf(s).AgentOrderSaved(a.ID, []string{names["row:planner"][0], names["row:first"][0]})
	for _, name := range []string{"owner's word", "planner"} {
		rows = []Row{row("first", "first"), row(name, "planner")}
		s.sortDesk(rows)
		if got := namesOf(rows); !slices.Equal(got, []string{name, "first"}) {
			t.Errorf("called %q: %v", name, got)
		}
	}
	shared := []Row{row("one", "same"), row("two", "same")}
	shared[1].Key = "row:other"
	for key, got := range OrdersOf(s).orderNames(shared) {
		if slices.Contains(got, "name:same") || len(got) != 1 {
			t.Errorf("two agents in one tmux session: %s is kept as %v", key, got)
		}
	}
}

func TestAnOrderFileOf017KeepsARenamedAgentInItsPlace(t *testing.T) {
	s, h, a, _ := newState(t)
	path := h.ws.PipelineLayoutPath(a.ID)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	wrote := "{\n  \"order\": [\n    \"name:gone\",\n    \"name:owner's-word\",\n    \"name:first\"\n  ]\n}\n"
	if err := os.WriteFile(path, []byte(wrote), 0o600); err != nil {
		t.Fatal(err)
	}
	OrdersOf(s).takeOrders(readSavedOrders(h.ws, map[string]workspace.Project{a.ID: a}, 0))
	row := func(name, tmux string) Row {
		r := Row{Key: "row:" + tmux, TmuxName: tmux, ProjectID: a.ID}
		r.Name = name
		return r
	}
	rows := []Row{row("first", "first"), row("owner's word", "planner")}
	if got := OrdersOf(s).orderNames(rows)["row:planner"]; !slices.Equal(got, []string{"name:planner", "name:owner's-word"}) {
		t.Fatalf("the renamed agent is known as %v", got)
	}
	s.sortDesk(rows)
	if got := namesOf(rows); !slices.Equal(got, []string{"owner's word", "first"}) {
		t.Errorf("the order of the 0.1.7 file is not followed: %v", got)
	}
	if left, err := os.ReadFile(path); err != nil || string(left) != wrote || h.notice != "" {
		t.Errorf("reading changed the file or complained: %q, %v, notice %q", left, err, h.notice)
	}
}
