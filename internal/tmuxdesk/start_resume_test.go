package tmuxdesk

import (
	"os"
	"slices"
	"strings"
	"testing"
)

func TestResumeArgsPerRuntime(t *testing.T) {
	t.Setenv("CLAUDECODE", "1")
	dir := t.TempDir() + "/Application Support/wt"

	claude := startArgs("c1", "/bin/claude", StartOptions{Dir: dir, Resume: "child-id-1"})
	tail := claude[slices.Index(claude, "/bin/claude"):]
	if want := []string{"/bin/claude", "--resume", "child-id-1"}; !slices.Equal(tail, want) {
		t.Errorf("claude tail = %q", tail)
	}
	codex := startArgs("c1", "/bin/codex", StartOptions{Program: ProgramCodex, Dir: dir, Resume: "thread-1", Model: "m1"})
	tail = codex[slices.Index(codex, "/bin/codex"):]
	if want := []string{"/bin/codex", "resume", "thread-1", "-C", dir, "--no-daemon", "-m", "m1"}; !slices.Equal(tail, want) {
		t.Errorf("codex tail = %q", tail)
	}
	for _, args := range [][]string{claude, codex} {
		joined := " " + strings.Join(args, " ") + " "
		if strings.Contains(joined, "--fork-session") || strings.Contains(joined, " fork ") {
			t.Errorf("a resume must not fork: %q", joined)
		}
		for _, name := range []string{"CLAUDECODE", "ANTHROPIC_API_KEY"} {
			if !strings.Contains(joined, " -u "+name+" ") {
				t.Errorf("%s is not stripped", name)
			}
		}
	}
}

func TestResumeRefusals(t *testing.T) {
	dir := t.TempDir()
	for name, o := range map[string]StartOptions{
		"flag id":  {Dir: dir, Name: "n1", Resume: "--x"},
		"spaces":   {Dir: dir, Name: "n1", Resume: "a b"},
		"and fork": {Dir: dir, Name: "n1", Resume: "abc", Fork: &ForkOptions{From: "abc", Instruction: "go"}},
	} {
		o := o
		if _, err := checkStartOptions(&o); err == nil {
			t.Errorf("%s: no refusal", name)
		}
	}
	o := StartOptions{Dir: dir, Name: "n1", Resume: "abc-123"}
	if _, err := checkStartOptions(&o); err != nil {
		t.Errorf("good resume refused: %v", err)
	}
}

// A resumed Claude agent may carry a prompt file (the appended prompt is not
// kept in the conversation, so Arbor's brief lines are passed again); a fork
// still may not.
func TestResumeCarriesAPromptFileButAForkDoesNot(t *testing.T) {
	dir := t.TempDir()
	prompt := dir + "/p.md"
	if err := os.WriteFile(prompt, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	o := StartOptions{Dir: dir, Name: "n1", Resume: "abc-123", PromptFile: prompt}
	if _, err := checkStartOptions(&o); err != nil {
		t.Fatalf("a resume with a prompt file was refused: %v", err)
	}
	args := startArgs("c1", "/bin/claude", o)
	if i := slices.Index(args, "--append-system-prompt-file"); i < 0 || args[i+1] != prompt || !slices.Contains(args, "--resume") {
		t.Errorf("args = %q", args)
	}
	f := StartOptions{Dir: dir, Name: "n2", PromptFile: prompt, Fork: &ForkOptions{From: "abc", Instruction: "go"}}
	if _, err := checkStartOptions(&f); err == nil {
		t.Error("a fork with a prompt file was accepted")
	}
}
