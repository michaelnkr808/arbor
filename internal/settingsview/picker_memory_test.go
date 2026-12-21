package settingsview

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

type memWS struct {
	*fakeWS
	home *workspace.Workspace
}

func (w memWS) ForgetPickerChoice(programID string, model, effort bool) error {
	return w.home.ForgetPickerChoice(programID, model, effort)
}

type memHost struct {
	*fakeHost
	ws Workspace
}

func (h memHost) Workspace() Workspace { return h.ws }

func TestChangingTheNewAgentSettingsForgetsTheClaudePickOnlyForThatField(t *testing.T) {
	home := workspace.Open(t.TempDir())
	if err := home.SavePickerMemory(workspace.PickerMemory{
		Program: programs.IDCodex,
		Models:  map[string]string{programs.IDClaudeCode: "opus", programs.IDCodex: "gpt-x"},
		Efforts: map[string]string{programs.IDClaudeCode: "high", programs.IDCodex: "low"},
	}); err != nil {
		t.Fatal(err)
	}
	fh := &fakeHost{ws: &fakeWS{}}
	h := memHost{fakeHost: fh, ws: memWS{fakeWS: fh.ws, home: home}}
	s := newState(t, fh, nil)
	s.cycleAgentModel(h)
	mem := home.PickerMemory()
	if _, ok := mem.Models[programs.IDClaudeCode]; ok || mem.Models[programs.IDCodex] != "gpt-x" || mem.Efforts[programs.IDClaudeCode] != "high" || mem.Program != programs.IDCodex {
		t.Errorf("after the model setting changed: %+v", mem)
	}
	s.cycleAgentEffort(h)
	mem = home.PickerMemory()
	if _, ok := mem.Efforts[programs.IDClaudeCode]; ok || mem.Efforts[programs.IDCodex] != "low" {
		t.Errorf("after the effort setting changed: %+v", mem)
	}
	if fh.notice != "Saved" {
		t.Errorf("notice %q", fh.notice)
	}
}

func TestChangingASettingWithNoPickerMemoryWritesNone(t *testing.T) {
	dir := t.TempDir()
	home := workspace.Open(dir)
	fh := &fakeHost{ws: &fakeWS{}}
	h := memHost{fakeHost: fh, ws: memWS{fakeWS: fh.ws, home: home}}
	s := newState(t, fh, nil)
	s.cycleAgentModel(h)
	s.cycleAgentEffort(h)
	if _, err := os.Stat(filepath.Join(dir, "picker.json")); !os.IsNotExist(err) {
		t.Errorf("picker.json was written: %v", err)
	}
}
