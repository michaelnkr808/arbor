package workspace

import (
	"encoding/json"
	"errors"
	"path/filepath"

	"github.com/michaelnkr808/arbor/internal/filelock"
)

// PickerMemory is what the c picker keeps between runs of Arbor: the program
// the person last started a plain agent of, and the model and effort they
// picked for each program, by program ID. A program with no entry has none
// remembered. The file is in Arbor's home, which an agent could edit, so the
// picker checks every value before it uses it.
type PickerMemory struct {
	Program string            `json:"program,omitempty"`
	Models  map[string]string `json:"models,omitempty"`
	Efforts map[string]string `json:"efforts,omitempty"`
}

func (w *Workspace) pickerMemoryPath() string { return filepath.Join(w.home, "picker.json") }

// PickerMemory reads the picker's memory; a missing or damaged file is an
// empty memory.
func (w *Workspace) PickerMemory() PickerMemory {
	var mem PickerMemory
	if ok, err := readJSON(w.pickerMemoryPath(), &mem); !ok || err != nil {
		return PickerMemory{}
	}
	return mem
}

// ForgetPickerChoice drops the model the person picked for one program, the
// effort, or both, so the picker starts from that program's defaults again.
// With nothing to drop it writes nothing.
func (w *Workspace) ForgetPickerChoice(programID string, model, effort bool) error {
	mem := w.PickerMemory()
	_, hasModel := mem.Models[programID]
	_, hasEffort := mem.Efforts[programID]
	if !(model && hasModel || effort && hasEffort) {
		return nil
	}
	return w.ChangePickerMemory(func(mem *PickerMemory) {
		if model {
			delete(mem.Models, programID)
		}
		if effort {
			delete(mem.Efforts, programID)
		}
	})
}

var errPickerBusy = errors.New("another Arbor window is saving picker.json, try again")

func (w *Workspace) ChangePickerMemory(change func(*PickerMemory)) error {
	path := w.pickerMemoryPath()
	return filelock.Update(path, errPickerBusy, func(now []byte) ([]byte, error) {
		var mem PickerMemory
		if now != nil {
			if err := json.Unmarshal(now, &mem); err != nil {
				return nil, filelock.Unreadable(path, err)
			}
		}
		change(&mem)
		return json.MarshalIndent(mem, "", "  ")
	})
}

// SavePickerMemory writes the picker's memory.
func (w *Workspace) SavePickerMemory(mem PickerMemory) error {
	return w.ChangePickerMemory(func(now *PickerMemory) { *now = mem })
}
