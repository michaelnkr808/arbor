package tmuxdesk

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func longWorker(name string, words int) string {
	return "---\nname: " + name + "\nkind: worker\nwhen: x\n---\n" + strings.Repeat("it's long. ", words) + "\n"
}

func TestTheAnswersAreWhatAStartHandsOver(t *testing.T) {
	gone := "---\nname: Gone\nkind: worker\nwhen: x\nprompt_file: /nowhere/x.md\n---\n"
	for what, set := range map[string]func(t *testing.T, d *Desk){
		"all is well": func(*testing.T, *Desk) {},
		"an older Claude Code": func(t *testing.T, _ *Desk) {
			helpText(t, "Options:\n", nil)
		},
		"the ban": func(t *testing.T, _ *Desk) {
			writeOwn(t, filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), "remote-settings.json"), "{\"disableSideloadFlags\": true}")
		},
		"the owner's OpenCode settings": func(t *testing.T, d *Desk) { ownersTmux(t, d, false) },
		"both OpenCode variables":       func(t *testing.T, d *Desk) { ownersTmux(t, d, true) },
	} {
		for _, id := range workspace.RoleBackends() {
			t.Run(what+" "+id, func(t *testing.T) {
				d, log := helpersRig(t, longWorker("Big one", 900), gone, litFile("Lit search"))
				set(t, d)
				k := programs.ByID(id)
				a := d.HelperAnswers(context.Background())[id]
				if _, err := os.Stat(HelpersDir); err == nil {
					t.Error("looking wrote files")
				}
				if notes := TakeHelperNotes(); len(notes) != 0 {
					t.Errorf("looking left notes: %q", notes)
				}
				if _, err := d.Start(context.Background(), StartOptions{Program: k.Program, Name: "x", Dir: t.TempDir()}); err != nil {
					t.Fatal(err)
				}
				line, notes := strings.Join(newSession(t, log), " "), strings.Join(TakeHelperNotes(), "\n")
				handed := startedWith(t, line)
				for file, name := range map[string]string{"a.md": "big-one", "b.md": "gone", "c.md": "lit-search"} {
					if named := a.Calls[file] != ""; named != strings.Contains(handed, name) {
						t.Errorf("%s is named: %v; handed over: %.300s", name, named, handed)
					}
					if !k.Has(programs.WorkerHelpers) || a.Calls[file] != "" {
						continue
					}
					why := a.Left[file].Why
					if why == "" {
						why = a.None
					}
					if why == "" || !strings.Contains(notes, why) {
						t.Errorf("%s: the page says %q, the start %q", name, why, notes)
					}
				}
			})
		}
	}
}

func startedWith(t *testing.T, line string) string {
	t.Helper()
	var out strings.Builder
	words := strings.Fields(line)
	for i, word := range words {
		path := ""
		switch {
		case word == "--plugin-dir":
			names, err := os.ReadDir(filepath.Join(words[i+1], "agents"))
			if err != nil {
				t.Fatal(err)
			}
			for _, n := range names {
				out.WriteString(n.Name() + " ")
			}
		case strings.HasPrefix(word, "OPENCODE_CONFIG="):
			path = strings.TrimPrefix(word, "OPENCODE_CONFIG=")
		case strings.Contains(word, "arbor-"):
			out.WriteString(word + " ")
		}
		if path != "" {
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			out.Write(data)
		}
	}
	return out.String()
}

func TestAWorkerTheLastStartHadNoRoomForIsNotNamed(t *testing.T) {
	d, _ := helpersRig(t, longWorker("Middle one", 400))
	k := programs.ByID("muse")
	if a := d.HelperAnswers(context.Background())["muse"]; a.Calls["a.md"] == "" {
		t.Fatalf("a plain start has room for it: %+v", a)
	}
	if _, err := d.Start(context.Background(), StartOptions{Program: k.Program, Name: "x", Dir: t.TempDir(), Args: []string{strings.Repeat("told. ", 600)}}); err != nil {
		t.Fatal(err)
	}
	if a := d.HelperAnswers(context.Background())["muse"]; a.Calls["a.md"] != "" || !strings.Contains(a.Left["a.md"].Why, "does not fit") {
		t.Errorf("%+v", a)
	}
	if _, err := d.Start(context.Background(), StartOptions{Program: k.Program, Name: "x", Dir: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	if a := d.HelperAnswers(context.Background())["muse"]; a.Calls["a.md"] == "" {
		t.Errorf("a start with room did not bring it back: %+v", a)
	}
}

func TestAskingIsOnlySaidToWorkWhereTheWholePromptArrives(t *testing.T) {
	d, _ := helpersRig(t, longWorker("Middle one", 400), longWorker("Big one", 900), litFile("Lit search"))
	left := d.HelperAnswers(context.Background())["muse"].Left
	if why := left["b.md"].Why; strings.Contains(why, "still works") || !strings.Contains(why, "make the prompt shorter") {
		t.Errorf("%q", why)
	}
}

func TestOpenCodesRoomIsTheWholeLines(t *testing.T) {
	for what, c := range map[string]struct{ first, second string }{
		"the short one stays when the long one goes": {longWorker("Big one", 900), litFile("Lit search")},
		"quotes count for what tmux makes of them":   {"---\nname: Big one\nkind: worker\nwhen: x\n---\n" + strings.Repeat("it's 'so' ", 480) + "\n", litFile("Lit search")},
	} {
		t.Run(what, func(t *testing.T) {
			d, log := helpersRig(t, c.first, c.second)
			ownersTmux(t, d, false)
			extra := map[string]string{"ARBOR_LONG": strings.Repeat("x", 1500)}
			if _, err := d.Start(context.Background(), StartOptions{Program: ProgramOpenCode, Name: "x", Dir: t.TempDir(), Model: "acme/m1", ExtraEnv: extra}); err != nil {
				t.Fatal(err)
			}
			args := newSession(t, log)
			line := strings.Join(args, " ")
			if n := len(tmuxCommand(args)); n > MaxSendBytes || !strings.Contains(line, "arbor-lit-search") || strings.Contains(line, "arbor-big-one") || !strings.Contains(line, "acme/m1") {
				t.Errorf("%d bytes: %.400s", n, line)
			}
			if notes := strings.Join(TakeHelperNotes(), "\n"); !strings.Contains(notes, "Big one") || strings.Contains(notes, "Lit search") {
				t.Errorf("notes %q", notes)
			}
		})
	}
}
