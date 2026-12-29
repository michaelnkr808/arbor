package tmuxdesk

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestAWorkerThatMissesItsPlaceIsNotSaidToLeaveItToTheProgram(t *testing.T) {
	for id, native := range nativeOf {
		if len(native) == 0 {
			continue
		}
		name := programs.ByID(id).Name
		made := map[string]string{"no prompt file": ownFileOf("Made", "backend: "+id+"\nprompt_file: ~/gone.md\n"), "no prompt": "---\nname: Made\nkind: worker\nwhen: always\nreplaces: own\nbackend: " + id + "\n---\n"}
		if id == "claudecode" || id == "muse" {
			made["no room"] = ownFileOf("Made", "backend: "+id+"\n") + strings.Repeat("long words. ", 1000)
		}
		for what, text := range made {
			t.Run(id+", "+what, func(t *testing.T) {
				d, _ := placeRig(t, ownFileOf("Any", ""), text)
				handedNames(t, d, id, StartOptions{})
				said := TakeHelperNotes()
				for _, l := range d.HelperAnswers(context.Background())[id].Kept {
					said = append(said, l.Line(id))
				}
				if all := strings.Join(said, "\n"); strings.Contains(all, name+" keeps its own") || !strings.Contains(all, "Made: ") {
					t.Errorf("%q", all)
				}
			})
		}
	}
	d, _ := placeRig(t, ownFileOf("Any", ""), ownFileOf("Made", "backend: codex\nprompt_file: ~/gone.md\n"))
	path := filepath.Join(os.Getenv("HOME"), ".codex", "agents", "x.toml")
	writeOwn(t, path, "name = \"worker\"\n")
	handedNames(t, d, "codex", StartOptions{})
	if all := strings.Join(TakeHelperNotes(), "\n"); strings.Contains(all, "keeps its own") || !strings.Contains(all, path) || !strings.Contains(all, "Made: its prompt file was not found") {
		t.Errorf("one name is the person's: %q", all)
	}
	d, _ = placeRig(t, ownFileOf("Made", "backend: codex\nprompt_file: ~/gone.md\n"))
	handedNames(t, d, "codex", StartOptions{})
	if all := strings.Join(TakeHelperNotes(), "\n"); !strings.Contains(all, "Codex keeps its own default and worker, not your worker Made: its prompt file was not found") {
		t.Errorf("with no other: %q", all)
	}
}
