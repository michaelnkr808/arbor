package agentsview

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/modellist"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func runAll(s *State, cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		for _, c := range batch {
			runAll(s, c)
		}
		return
	}
	if msg != nil {
		s.Update(msg)
	}
}

func nothingLoads(t *testing.T, p *agentPicker) {
	t.Helper()
	if p.models.state == fetchLoading {
		t.Errorf("the current program says loading with nothing loading")
	}
	for program, st := range p.parked {
		if st.state == fetchLoading {
			t.Errorf("%q is parked as loading with nothing loading", program)
		}
	}
}

func TestEveryPathToAListingProgramStartsItsFetch(t *testing.T) {
	calls := codexModelsHook(t, func() (modellist.Result, error) {
		return modellist.Result{Names: []string{"gpt-5.5"}}, nil
	})
	r, _ := codexModelsRig(t, "")
	s := r.s
	p := openPicker(t, r)
	p.Identities = append(p.Identities, roleChoice(workspace.Role{Name: "Cx", Kind: workspace.RoleAgent, Backend: workspace.BackendCodex}))
	pickIdentity := func(name string) tea.Cmd {
		p.Cursor = lineIndex(t, s, "Identity: ")
		s.HandlePickerKey(enterPress)
		mn := p.Menu
		for i, it := range mn.items {
			if strings.HasPrefix(it.name, name) {
				mn.cursor = i
			}
		}
		return s.HandlePickerKey(enterPress)
	}
	runAll(s, toCodex(t, s))
	runAll(s, pickIdentity("Cx"))
	nothingLoads(t, p)
	runAll(s, pickIdentity("none"))
	nothingLoads(t, p)
	if p.Menu != nil {
		t.Fatal("the pop-up stayed open")
	}
	runAll(s, toCodex(t, s))
	if got := modelLineDetail(t, s); strings.Contains(got, "loading") {
		t.Errorf("the Model line says %q", got)
	}
	if *calls == 0 {
		t.Error("nothing was asked")
	}
}

func TestAFailedListIsTriedAgainButAGoodOneIsKept(t *testing.T) {
	answers := []error{errors.New("boom"), nil}
	calls := codexModelsHook(t, func() (modellist.Result, error) {
		err := answers[0]
		if len(answers) > 1 {
			answers = answers[1:]
		}
		return modellist.Result{Names: []string{"gpt-5.5"}}, err
	})
	r, _ := codexModelsRig(t, "")
	s := r.s
	p := openPicker(t, r)
	s.Update(toCodex(t, s)())
	if p.models.state != fetchFailed {
		t.Fatalf("state %v", p.models.state)
	}
	p.Cursor = lineIndex(t, s, "Model: ")
	if first := s.HandlePickerKey(enterPress); first != nil {
		t.Fatal("the first look at a failure started a retry")
	}
	if got := pickerMenuNames(p); strings.Join(got, "|") != "default|could not list models|other…" {
		t.Errorf("the pop-up after the failure %v", got)
	}
	s.HandlePickerKey(tea.KeyMsg{Type: tea.KeyEsc})
	p.Cursor = lineIndex(t, s, "Model: ")
	cmd := s.HandlePickerKey(enterPress)
	if cmd == nil {
		t.Fatal("opening the Model pop-up did not try again")
	}
	if got := pickerMenuNames(p); strings.Join(got, "|") != "default|loading Codex's models…|other…" {
		t.Errorf("the pop-up while it retries %v", got)
	}
	if again := s.HandlePickerKey(tea.KeyMsg{Type: tea.KeyEsc}); again != nil {
		t.Errorf("esc asked again")
	}
	s.Update(cmd())
	if p.models.state != fetchDone || len(p.models.names) != 1 {
		t.Fatalf("after the retry %+v", p.models)
	}
	asked := *calls
	toProgram(t, s, "Claude Code")
	var back tea.Cmd
	for range pickerPrograms {
		if s.agents.Picker.Choices[lineIndex(t, s, "Program: ")].Label() == "Program: Codex" {
			break
		}
		s.agents.Picker.Cursor = lineIndex(t, s, "Program: ")
		back = s.HandlePickerKey(enterPress)
	}
	if back != nil || *calls != asked || p.models.state != fetchDone {
		t.Errorf("a good list was asked for again: %d calls, state %v", *calls-asked, p.models.state)
	}
}

func TestAFailedListIsTriedAgainWhenTheProgramIsLandedOnAgain(t *testing.T) {
	answers := []error{errors.New("boom"), nil}
	codexModelsHook(t, func() (modellist.Result, error) {
		err := answers[0]
		if len(answers) > 1 {
			answers = answers[1:]
		}
		return modellist.Result{Names: []string{"gpt-5.5"}}, err
	})
	r, _ := codexModelsRig(t, "")
	s := r.s
	p := openPicker(t, r)
	s.Update(toCodex(t, s)())
	var back tea.Cmd
	for range pickerPrograms {
		s.agents.Picker.Cursor = lineIndex(t, s, "Program: ")
		back = s.HandlePickerKey(enterPress)
		if s.agents.Picker.Choices[lineIndex(t, s, "Program: ")].Label() == "Program: Codex" {
			break
		}
	}
	if back == nil {
		t.Fatal("landing on Codex again did not try again")
	}
	s.Update(back())
	if p.models.state != fetchDone {
		t.Errorf("state %v", p.models.state)
	}
}

func pickerMenuNames(p *agentPicker) []string {
	var out []string
	for _, it := range p.Menu.items {
		out = append(out, it.name)
	}
	return out
}

func TestClosingThePickerCancelsTheListAtOnce(t *testing.T) {
	entered := make(chan context.Context, 1)
	blockingList := func() {
		old := listModels
		listModels = func(ctx context.Context, _ programs.Kind) (modellist.Result, error) {
			entered <- ctx
			<-ctx.Done()
			return modellist.Result{}, ctx.Err()
		}
		t.Cleanup(func() { listModels = old })
	}
	blockingList()
	r, _ := codexModelsRig(t, "")
	s := r.s
	openPicker(t, r)
	cmd := toCodex(t, s)
	done := make(chan struct{})
	go func() {
		cmd()
		close(done)
	}()
	ctx := <-entered
	if ctx.Err() != nil {
		t.Fatal("canceled too early")
	}
	press(s, "esc")
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("closing the picker left the list running")
	}
}

func cancelAwareList(t *testing.T) {
	t.Helper()
	first := true
	old := listModels
	listModels = func(ctx context.Context, _ programs.Kind) (modellist.Result, error) {
		if first {
			first = false
			<-ctx.Done()
			return modellist.Result{}, ctx.Err()
		}
		return modellist.Result{Names: []string{"gpt-5.5"}}, nil
	}
	t.Cleanup(func() { listModels = old })
}

func noFalseFailure(t *testing.T, s *State) {
	t.Helper()
	p := s.agents.Picker
	if p == nil {
		t.Fatal("the picker is not open")
	}
	if p.models.state != fetchDone || len(p.models.names) != 1 {
		t.Errorf("the list after coming back: %+v", p.models)
	}
	if d := modelLineDetail(t, s); strings.Contains(d, "canceled") || strings.Contains(d, "could not") {
		t.Errorf("the Model line says %q", d)
	}
}

func TestARefusedStartBringsBackACodexListThatWasNeverAFailure(t *testing.T) {
	cancelAwareList(t)
	r, _ := codexModelsRig(t, "")
	r.failStarts("a refusal")
	s := r.s
	openPicker(t, r)
	fetch := toCodex(t, s)
	got := make(chan tea.Msg, 1)
	go func() { got <- fetch() }()
	start := r.nameAndStart(t, "cx")
	s.Update(<-got)
	cmd, _ := s.Update(start())
	if s.agents.Picker == nil {
		t.Fatal("the picker did not come back")
	}
	if d := modelLineDetail(t, s); d != "loading Codex's models…" {
		t.Errorf("right after coming back: %q", d)
	}
	runAll(s, cmd)
	noFalseFailure(t, s)
}

func TestTheNewIdentityRoundTripBringsBackACodexListThatWasNeverAFailure(t *testing.T) {
	cancelAwareList(t)
	r, _ := codexModelsRig(t, "")
	s := r.s
	p := openPicker(t, r)
	fetch := toCodex(t, s)
	got := make(chan tea.Msg, 1)
	go func() { got <- fetch() }()
	s.askNewIdentityName(p)
	s.Update(<-got)
	cmd := s.handleNewAgentEdited(NewAgentEditedMsg{Err: errors.New("editor stopped")})
	if s.agents.Picker != p {
		t.Fatal("the picker did not come back")
	}
	runAll(s, cmd)
	noFalseFailure(t, s)
}
