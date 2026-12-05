package tmuxdesk

import (
	"context"
	"os"
	"reflect"
	"testing"
)

func TestStartPassesExtraEnvAfterTheUnsets(t *testing.T) {
	d, log := fakeDesk(t, false)
	dir := t.TempDir()
	prompt := writeFile(t, "lead prompt")
	opts := StartOptions{
		Name: "s1", Dir: dir, PromptFile: prompt,
		ExtraEnv: map[string]string{"ARBOR_LEAD_PROMPT": prompt, "ARBOR_A": "x=y z"},
	}
	if _, err := d.Start(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	got := calls(t, log)
	want := append([]string{"new-session", "-d", "-s", "s1", "-c", dir, "--"}, keyArgs...)
	// Sorted by name; a value may hold "=" and spaces (one argument, no shell).
	want = append(want, "ARBOR_A=x=y z", "ARBOR_LEAD_PROMPT="+prompt,
		d.ClaudeBin, "--append-system-prompt-file", prompt)
	if !reflect.DeepEqual(got[len(got)-1], want) {
		t.Errorf("got  %q\nwant %q", got[len(got)-1], want)
	}
}

func TestStartRefusesOtherEnvNamesAndNewlines(t *testing.T) {
	d, log := fakeDesk(t, false)
	dir := t.TempDir()
	bad := []map[string]string{
		{"PATH": "/evil"},
		{"ANTHROPIC_API_KEY": "k"},
		{"LD_PRELOAD": "x"},
		{"arbor_lower": "x"},
		{"ARBOR_": "x"},
		{"ARBOR_OK; rm": "x"},
		{"ARBOR_OK": "line1\nline2"},
		{"ARBOR_OK": "cr\r"},
	}
	for _, env := range bad {
		if _, err := d.Start(context.Background(), StartOptions{Name: "s", Dir: dir, ExtraEnv: env}); err == nil {
			t.Errorf("ExtraEnv %q was accepted", env)
		}
	}
	if _, err := os.Stat(log); err == nil {
		t.Errorf("tmux was called for a refused option: %q", calls(t, log))
	}
}
