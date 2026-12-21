//go:build arbor_scenario

package main

import (
	"strings"
	"testing"
)

func TestPathRepairScenarioSwitchIsReadFromTheEnvironment(t *testing.T) {
	env := map[string]string{}
	get := func(k string) string { return env[k] }
	if scenarioNoLoginShell(get) {
		t.Fatal("the switch is on with the variable unset")
	}
	env["ARBOR_SCENARIO_NO_LOGIN_SHELL"] = "1"
	if !scenarioNoLoginShell(get) {
		t.Fatal("the variable did not turn the switch on")
	}
}

func TestPathRepairScenarioSwitchStopsTheLoginShellBeingAsked(t *testing.T) {
	old := loginShellOff
	loginShellOff = scenarioNoLoginShell(func(string) string { return "1" })
	t.Cleanup(func() { loginShellOff = old })
	f := &fakePath{path: "/usr/bin:/bin", found: map[string]string{"tmux": "/opt/homebrew/bin"}}
	f.reply = func(string, string) []byte { t.Fatal("the shell was asked"); return nil }
	err := f.repair().repair([]string{"tmux"})
	if err == nil || strings.Contains(err.Error(), "login shell") {
		t.Fatalf("want the plain not-found error, got %v", err)
	}
	if f.asked != 0 || f.path != "/usr/bin:/bin" {
		t.Fatalf("asked %d, PATH %q", f.asked, f.path)
	}
}
