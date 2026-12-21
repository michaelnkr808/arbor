package app

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/settingsview"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestASettingsChangeAfterAPickerPickIsWhereTheNextClaudeAgentStarts(t *testing.T) {
	e := settingsEnv(t)
	if err := e.m.ws.SavePickerMemory(workspace.PickerMemory{
		Models:  map[string]string{programs.IDClaudeCode: "haiku"},
		Efforts: map[string]string{programs.IDClaudeCode: "high"},
	}); err != nil {
		t.Fatal(err)
	}
	onRow(e.m, settingsview.RowAgentModel)
	press(e.m, "enter")
	press(e.m, "enter")
	mem := e.m.ws.PickerMemory()
	if _, ok := mem.Models[programs.IDClaudeCode]; ok || mem.Efforts[programs.IDClaudeCode] != "high" {
		t.Fatalf("after the New agent model changed the picker remembers %+v", mem)
	}
	press(e.m, "esc")
	pressC(e.m)
	if got := defaultRow(e.m); !strings.HasPrefix(got, "Claude Code · fable · high") {
		t.Errorf("default row = %q, want the setting's fable and the picked high", got)
	}
}
