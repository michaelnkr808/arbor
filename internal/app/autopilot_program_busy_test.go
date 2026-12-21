package app

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/claudecode"
)

func TestTheAutopilotSeesABackgroundCommandUnderACodexOrOpenCodeAgentButNotItsHelpers(t *testing.T) {
	type scene struct {
		m      *Model
		pid    string
		agent  string
		helper string
	}
	for what, build := range map[string]func(t *testing.T) scene{
		"codex": func(t *testing.T) scene {
			c := newCodexCloseEnv(t)
			useRealBackground(t)
			program, _ := codexStandIn(t, true)
			host := filepath.Join(filepath.Dir(program), "codex-code-mode-host")
			if err := os.WriteFile(host, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
				t.Fatal(err)
			}
			return scene{c.m, "71000", program + " --model gpt-x", host + " --stdio"}
		},
		"opencode": func(t *testing.T) scene {
			c := newOCCloseEnv(t)
			useRealBackground(t)
			program := filepath.Join(t.TempDir(), "opencode")
			if err := os.WriteFile(program, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
				t.Fatal(err)
			}
			return scene{c.m, "72000", program + " --standalone --session " + ocOldID, program + " serve --stdio --port 0"}
		},
	} {
		for _, withSleep := range []bool{false, true} {
			sc := build(t)
			table := "    1     0     1 10-00:00:00 /sbin/launchd\n" + sc.pid + "     1 " + sc.pid + " 01:00:00 " + sc.agent + "\n" +
				"73100 " + sc.pid + " 73100 12:00 " + sc.helper + "\n"
			if withSleep {
				table += "73200 " + sc.pid + " 73200 11:00 sleep 600\n"
			}
			restore := claudecode.SetProcessTable(func() (string, error) { return table, nil })
			sc.m.autopilot.last.Active = true
			ag, ok := sc.m.autopilotAgents()["%1"]
			if !ok || ag.Busy == nil || ag.PID != 0 {
				t.Fatalf("%s: agent %+v %v", what, ag, ok)
			}
			got := ag.Busy()
			want := []string{}
			if withSleep {
				want = []string{"sleep"}
			}
			if !slices.Equal(append([]string{}, got...), want) {
				t.Errorf("%s, sleep %v: busy with %q, want %q", what, withSleep, strings.Join(got, ","), strings.Join(want, ","))
			}
			restore()
		}
	}
}
