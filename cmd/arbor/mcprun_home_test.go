package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/mcprun"
)

func handedOut(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	dir := filepath.Join(home, "mcp")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(map[string]any{"mcpServers": map[string]any{"ok": map[string]any{"command": "/usr/bin/true"}}})
	if err := os.WriteFile(filepath.Join(dir, "0123456789abcdef.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	return home
}

func TestMCPRunHomeFlagFindsTheHome(t *testing.T) {
	home := handedOut(t)
	for _, args := range [][]string{
		{"--home", home, "0123456789abcdef", "ok"},
		{"--home=" + home, "0123456789abcdef", "ok"},
	} {
		var out, errOut bytes.Buffer
		ops := mcpOps{Home: t.TempDir(), Stdin: strings.NewReader("")}
		if code := runMCP(append([]string{"run"}, args...), &out, &errOut, ops); code != 0 {
			t.Fatalf("%v: exit %d, stderr %q", args, code, errOut.String())
		}
		if rec, ok := mcprun.Lookup(home, "0123456789abcdef", "ok"); !ok || rec.State != mcprun.StateExit {
			t.Fatalf("%v: record %+v", args, rec)
		}
	}
}

func TestMCPRunWithoutHomeFlagUsesTheUsualHome(t *testing.T) {
	home := handedOut(t)
	var out, errOut bytes.Buffer
	ops := mcpOps{Home: home, Stdin: strings.NewReader("")}
	if code := runMCP([]string{"run", "0123456789abcdef", "ok"}, &out, &errOut, ops); code != 0 {
		t.Fatalf("exit %d, stderr %q", code, errOut.String())
	}
}

func TestMCPRunNameFormUsesTheMainList(t *testing.T) {
	home := t.TempDir()
	if code := runMCP([]string{"run", "--home", home, "--name", "nope"}, &bytes.Buffer{}, &bytes.Buffer{}, mcpOps{Home: t.TempDir(), Stdin: strings.NewReader("")}); code != 1 {
		t.Fatalf("exit %d", code)
	}
	if rec, ok := mcprun.Lookup(home, mcprun.CurrentKey, "nope"); !ok || rec.State != mcprun.StateNotFound {
		t.Fatalf("record %+v", rec)
	}
}

func TestMCPRunHomeMustBeAbsolute(t *testing.T) {
	ops := mcpOps{Home: handedOut(t), Stdin: strings.NewReader("")}
	for _, home := range [][]string{{"--home", "relative/home"}, {"--home="}, {"--home", ""}, {"--home=relative"}} {
		var out, errOut bytes.Buffer
		args := append(append([]string{"run"}, home...), "0123456789abcdef", "ok")
		if code := runMCP(args, &out, &errOut, ops); code != 2 {
			t.Fatalf("%v: exit %d, stderr %q", home, code, errOut.String())
		}
	}
}
