package scenario

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The event hooks (docs/reference/hooks.md) in the real Arbor: hooks.json in
// the desk's Arbor home names a script that writes one line per run to a
// file, an agent starts needing you, and the line is there, once, though two
// Arbor windows watch the agent.
func TestAHookRunsOnceWhenAnAgentNeedsYou(t *testing.T) {
	t.Parallel()
	d := New(t, bins)
	out := filepath.Join(d.Root, "hook-out")
	prog := filepath.Join(d.Root, "hook.sh")
	script := "#!/bin/sh\nprintf '%s ' \"$ARBOR_EVENT\" >> '" + out + "'\ncat >> '" + out + "'\n"
	if err := os.WriteFile(prog, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(d.ArborHome, 0o700); err != nil {
		t.Fatal(err)
	}
	cfg, _ := json.Marshal(map[string][]string{"needs_you": {prog}})
	if err := os.WriteFile(filepath.Join(d.ArborHome, "hooks.json"), cfg, 0o600); err != nil {
		t.Fatal(err)
	}
	pane := d.StartArbor("main")
	toList(d, pane)
	second := d.StartArborWindow("main")
	toList(d, second)
	started := time.Now()
	name := startAgent(d, pane)
	// No hook in an Arbor's first 10 seconds (the bell's quiet start).
	if wait := 12*time.Second - time.Since(started); wait > 0 {
		time.Sleep(wait)
	}
	tellAgent(d, name, "ask for permission please")
	var line string
	d.Wait("the hook's line in "+out, Budget(60*time.Second), func() bool {
		b, _ := os.ReadFile(out)
		line = strings.TrimSpace(string(b))
		return strings.Contains(line, `"name":"`+name+`"`)
	})
	if !strings.HasPrefix(line, "needs_you {") || !strings.Contains(line, `"event":"needs_you"`) || !strings.Contains(line, `"state":"needs_you"`) {
		t.Errorf("hook line = %q", line)
	}
	// Both windows have polled the change many times by now: still one run.
	time.Sleep(6 * time.Second)
	b, _ := os.ReadFile(out)
	if n := strings.Count(string(b), "needs_you {"); n != 1 {
		t.Errorf("%d runs, want 1:\n%s", n, b)
	}
}
