package tmuxdesk

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func eventsDesk(t *testing.T) (*Desk, string) {
	t.Helper()
	d, log, _ := openCodeDesk(t)
	d.ReportHome = t.TempDir()
	return d, log
}

func variablesOf(args []string) map[string]string {
	out := map[string]string{}
	for _, a := range args {
		if name, value, ok := strings.Cut(a, "="); ok {
			out[name] = value
		}
	}
	return out
}

func pluginsIn(t *testing.T, config string) (plugins []string, model string) {
	t.Helper()
	data := []byte(config)
	if !strings.HasPrefix(config, "{") {
		var err error
		if data, err = os.ReadFile(config); err != nil {
			t.Fatal(err)
		}
	}
	var s struct {
		Plugins []string
		Model   string
	}
	if err := json.Unmarshal(data, &s); err != nil {
		t.Fatalf("%s: %v", data, err)
	}
	return s.Plugins, s.Model
}

func TestAnAgentThatCanReportGetsItsReporterAndAFileOfItsOwn(t *testing.T) {
	ways := map[string]func(*Desk, StartOptions) error{
		"start":    func(d *Desk, o StartOptions) error { _, err := d.Start(context.Background(), o); return err },
		"recorded": func(d *Desk, o StartOptions) error { _, err := d.StartRecorded(context.Background(), o); return err },
	}
	for way, start := range ways {
		for _, c := range []struct {
			name, model, in string
			set             func(t *testing.T, d *Desk)
		}{
			{"plain", "", "OPENCODE_CONFIG", func(*testing.T, *Desk) {}},
			{"with a model", "opencode/big-pickle", "OPENCODE_CONFIG", func(*testing.T, *Desk) {}},
			{"plain beside the owner's file", "", "OPENCODE_CONFIG_CONTENT", func(t *testing.T, d *Desk) { ownersTmux(t, d, false) }},
			{"with a model beside the owner's file", "opencode/big-pickle", "OPENCODE_CONFIG_CONTENT", func(t *testing.T, d *Desk) { ownersTmux(t, d, false) }},
			{"plain on a tmux before 3.2", "", "OPENCODE_CONFIG", oldTmux},
		} {
			t.Run(way+" "+c.name, func(t *testing.T) {
				d, log := eventsDesk(t)
				c.set(t, d)
				ws := workspace.Open(d.ReportHome)
				old := ws.OwnEventsPath("oc")
				if err := os.MkdirAll(filepath.Dir(old), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(old, []byte("an earlier run"), 0o600); err != nil {
					t.Fatal(err)
				}
				if err := start(d, StartOptions{Program: ProgramOpenCode, Name: "oc", Dir: t.TempDir(), Model: c.model}); err != nil {
					t.Fatal(err)
				}
				got := variablesOf(newSession(t, log))
				if got[programs.OwnEventsEnv] != old {
					t.Errorf("events go to %q", got[programs.OwnEventsEnv])
				}
				if _, err := os.Lstat(old); !os.IsNotExist(err) {
					t.Errorf("the earlier run's events are still there: %v", err)
				}
				for _, name := range []string{"OPENCODE_CONFIG", "OPENCODE_CONFIG_CONTENT"} {
					if (got[name] != "") != (name == c.in) {
						t.Errorf("%s is %q", name, got[name])
					}
				}
				plugins, model := pluginsIn(t, got[c.in])
				if len(plugins) != 1 || !strings.HasPrefix(plugins[0], d.ReportHome) || model != c.model {
					t.Fatalf("plugins %q, model %q", plugins, model)
				}
				k := programs.ByProgram(ProgramOpenCode)
				if text, err := os.ReadFile(filepath.Join(plugins[0], k.Reporter().File)); err != nil || string(text) != k.Reporter().Text {
					t.Errorf("the reporter is not there: %v", err)
				}
			})
		}
	}
}

func TestNoReporterIsGivenWhereItCantBeSafe(t *testing.T) {
	for name, set := range map[string]func(t *testing.T, d *Desk){
		"both of the owner's variables":    func(t *testing.T, d *Desk) { ownersTmux(t, d, true) },
		"Arbor's home is not known":        func(_ *testing.T, d *Desk) { d.ReportHome = "" },
		"no folder for settings":           func(_ *testing.T, d *Desk) { d.OpenCodeConfigDir = "" },
		"the home can't take the reporter": func(t *testing.T, d *Desk) { d.ReportHome = writeFile(t, "a file") },
	} {
		d, log := eventsDesk(t)
		set(t, d)
		if _, err := d.StartRecorded(context.Background(), StartOptions{Program: ProgramOpenCode, Name: "oc", Dir: t.TempDir()}); err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if args := strings.Join(newSession(t, log), " "); strings.Contains(args, programs.OwnEventsEnv) || strings.Contains(args, "OPENCODE_CONFIG") {
			t.Errorf("%s: args %q", name, args)
		}
	}
}

func TestAProgramWithNoReporterStartsAsBefore(t *testing.T) {
	d, _ := eventsDesk(t)
	for _, k := range programs.All() {
		o := StartOptions{Program: k.Program, Name: "a", Dir: "/work"}
		if got := d.withOwnEvents(context.Background(), o, "a", "/bin/a"); (len(got.ExtraEnv) > 0) != k.Reporter().Set() {
			t.Errorf("%s: variables %v", k.Name, got.ExtraEnv)
		}
	}
}

func TestAReportingAgentIsStillFoundInItsPane(t *testing.T) {
	d, run := privateDesk(t)
	run("set-option", "-g", "default-shell", "/bin/sh")
	bin, out := t.TempDir(), filepath.Join(t.TempDir(), "got")
	d.OpenCodeBin = filepath.Join(bin, "opencode")
	script := "#!/bin/sh\nprintf '%s\\n%s\\n%s\\n' \"$ARBOR_OWN_EVENTS\" \"$OPENCODE_CONFIG\" \"$OPENCODE_CONFIG_CONTENT\" > '" + out + "'\nsleep 60\n"
	if err := os.WriteFile(d.OpenCodeBin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	d.ReportHome = filepath.Join(t.TempDir(), "Arbor home's \"place\"; $HOME #{x}")
	d.OpenCodeConfigDir = filepath.Join(d.ReportHome, "opencode")
	if err := os.MkdirAll(d.ReportHome, 0o700); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	dir := t.TempDir()
	check := func(when, name string, inline bool) {
		t.Helper()
		_, openCode, _, err := d.AllAgentPanes(ctx)
		if err != nil || !slices.ContainsFunc(openCode, func(p CodexPane) bool { return p.Session == name }) {
			t.Errorf("%s: listed %+v %v", when, openCode, err)
		}
		lines := strings.Split(readArgvFile(t, out), "\n")
		if len(lines) < 3 || lines[0] != workspace.Open(d.ReportHome).OwnEventsPath(name) {
			t.Fatalf("%s: it got %q", when, lines)
		}
		config := lines[1]
		if inline {
			config = lines[2]
		}
		if plugins, _ := pluginsIn(t, config); len(plugins) != 1 {
			t.Errorf("%s: plugins %q", when, plugins)
		}
		_ = os.Remove(out)
	}
	if _, err := d.StartRecorded(ctx, StartOptions{Program: ProgramOpenCode, Name: "oc", Dir: dir}); err != nil {
		t.Fatal(err)
	}
	check("a start", "oc", false)
	bareShellSession(t, run, "back", dir)
	id, err := NewOpenCodeSessionID()
	if err != nil {
		t.Fatal(err)
	}
	if _, reused, err := d.RestoreRecorded(ctx, StartOptions{Program: ProgramOpenCode, Name: "back", Dir: dir, Resume: id, Model: "opencode/big-pickle"}, 0); err != nil || !reused {
		t.Fatalf("%v %v", reused, err)
	}
	check("a start in its old pane", "back", false)
	run("set-environment", "-g", "OPENCODE_CONFIG", "/owner/opencode.json")
	if _, err := d.StartRecorded(ctx, StartOptions{Program: ProgramOpenCode, Name: "beside", Dir: dir}); err != nil {
		t.Fatal(err)
	}
	check("beside the owner's file", "beside", true)
}
