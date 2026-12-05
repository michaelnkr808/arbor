package agentsview

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSendToAgentGoesThroughTheAnswerPathWithThePrefix(t *testing.T) {
	r := newAnswerRig(t, idleClaudeScreen)
	r.setScreens(t, "_7", idleClaudeScreen, typedClaude("From a side chat: it fixed the bug"))
	cmd, ok := r.s.SendToAgent("claude:s1", "From a side chat: ", "it fixed the bug")
	if !ok {
		t.Fatalf("refused: %q", r.h.notice)
	}
	r.run(t, cmd)
	got := r.typed()
	if len(got) != 2 || !strings.Contains(got[0], " -- From a side chat: it fixed the bug ; ") {
		t.Errorf("typed %q", got)
	}
	if len(r.h.logs) != 1 || r.h.logs[0] != "replied to ag" {
		t.Errorf("log %q (the text must never be logged)", r.h.logs)
	}
}

func TestSendToAgentRefusesWhatTheAnswerPathRefuses(t *testing.T) {
	r := newAnswerRig(t, idleClaudeScreen)
	if cmd, ok := r.s.SendToAgent("claude:gone", "P: ", "x"); ok || cmd != nil || r.h.notice != "That agent is gone already" {
		t.Errorf("an unknown agent: ok %v notice %q", ok, r.h.notice)
	}
	if _, ok := r.s.SendToAgent("worker:s1:w", "P: ", "x"); ok || r.h.notice == "" {
		t.Errorf("a worker key was typed into: %q", r.h.notice)
	}
	if _, ok := r.s.SendToAgent("claude:s1", "", "/clear"); ok || !strings.Contains(r.h.notice, "starts with /") {
		t.Errorf("a command was sent: %q", r.h.notice)
	}
	if _, ok := r.s.SendToAgent("codex:nope", "P: ", "x"); ok || r.h.notice == "" {
		t.Errorf("a missing codex pane: %q", r.h.notice)
	}
	if len(r.typed()) != 0 {
		t.Errorf("typed %q", r.typed())
	}
	// The screen is checked at send time: an agent mid-prompt is not typed into.
	r.setScreens(t, "_7", permScreen)
	cmd, ok := r.s.SendToAgent("claude:s1", "P: ", "hi")
	if !ok {
		t.Fatalf("refused: %q", r.h.notice)
	}
	r.run(t, cmd)
	for _, c := range r.typed() {
		if strings.Contains(c, "paste-buffer") {
			t.Errorf("pasted into a screen that was not ready: %q", c)
		}
	}
}

func writeLines(t *testing.T, path string, lines ...string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestTranscriptTailKeepsSpeechOnlyAndStaysBounded(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.jsonl")
	var lines []string
	for i := 0; i < 200; i++ {
		lines = append(lines,
			`{"type":"user","message":{"role":"user","content":"question number `+strings.Repeat("x", 5)+`"}}`,
			`{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","name":"Bash"},{"type":"text","text":"answer `+strings.Repeat("y", 5)+`"}]}}`,
			`{"type":"user","message":{"role":"user","content":[{"type":"tool_result","content":"secret tool output"}]}}`)
	}
	writeLines(t, path, lines...)
	tail := TranscriptTail(path, 300)
	if len([]rune(tail)) > 300 || !strings.Contains(tail, "Agent: answer yyyyy") || !strings.Contains(tail, "User: question number") {
		t.Errorf("tail = %q", tail)
	}
	if strings.Contains(tail, "secret tool output") || strings.Contains(tail, "Bash") {
		t.Errorf("tool traffic leaked into the tail: %q", tail)
	}
	for _, l := range strings.Split(tail, "\n") {
		if !strings.HasPrefix(l, "User: ") && !strings.HasPrefix(l, "Agent: ") {
			t.Errorf("a cut line: %q", l)
		}
	}
	if TranscriptTail(filepath.Join(t.TempDir(), "none"), 300) != "" || TranscriptTail(path, 0) != "" || TranscriptTail("", 300) != "" {
		t.Error("a missing file or zero bound gave text")
	}
	// A huge file: only the end is read.
	big := filepath.Join(t.TempDir(), "big.jsonl")
	f, _ := os.Create(big)
	for i := 0; i < 20000; i++ {
		f.WriteString(`{"type":"user","message":{"role":"user","content":"` + strings.Repeat("z", 100) + `"}}` + "\n")
	}
	f.WriteString(`{"type":"assistant","message":{"content":"the last words"}}` + "\n")
	f.Close()
	if got := TranscriptTail(big, 2000); !strings.HasSuffix(got, "Agent: the last words") || len([]rune(got)) > 2000 {
		t.Errorf("big tail ends %q", got[max(0, len(got)-40):])
	}
}

func TestTranscriptTailReadsCodexRolloutsAndFindsTheThread(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(t.TempDir(), "proj")
	other := filepath.Join(t.TempDir(), "other")
	day := filepath.Join(home, "sessions", "2026", "11", "11")
	meta := func(id, cwd string) string {
		return metaLine(id, cwd, `"originator":"codex-tui","source":"cli"`)
	}
	msg := func(role, kind, text string) string {
		return `{"type":"response_item","payload":{"type":"message","role":"` + role + `","content":[{"type":"` + kind + `","text":"` + text + `"}]}}`
	}
	older := filepath.Join(day, "rollout-2026-11-11T09-00-00-aaa.jsonl")
	newer := filepath.Join(day, "rollout-2026-11-11T10-00-00-bbb.jsonl")
	elsewhere := filepath.Join(day, "rollout-2026-11-11T11-00-00-ccc.jsonl")
	writeLines(t, older, meta("aaa", dir), msg("user", "input_text", "old question"))
	writeLines(t, newer, meta("bbb", dir), msg("user", "input_text", "what did you do"), msg("assistant", "output_text", "I added the flag"))
	writeLines(t, elsewhere, meta("ccc", other))
	id, path := CodexThread(home, dir)
	if id != "bbb" || path != newer {
		t.Fatalf("thread = %q %q, want the newest in the folder", id, path)
	}
	if got := TranscriptTail(path, 500); got != "User: what did you do\nAgent: I added the flag" {
		t.Errorf("codex tail = %q", got)
	}
	if id, _ := CodexThread(home, filepath.Join(t.TempDir(), "nothing")); id != "" {
		t.Errorf("found a thread for a folder with none: %q", id)
	}
	if id, _ := CodexThread("", dir); id != "" {
		t.Error("no home still found a thread")
	}
}

// metaLine is the first line of a Codex thread file with extra payload fields.
func metaLine(id, cwd, extra string) string {
	return `{"type":"session_meta","payload":{"id":"` + id + `","cwd":"` + cwd + `",` + extra + `}}`
}

// Only an interactive agent's own thread may be forked. Each kind of other
// thread in the same folder is skipped even when it is the newest.
func TestCodexThreadSkipsHeadlessForkedAndSubThreads(t *testing.T) {
	skips := map[string]string{
		"exec thread (a review or an earlier side chat)": `"originator":"codex_exec","source":"exec"`,
		"sub-agent thread":     `"originator":"codex-tui","source":{"subagent":"review"}`,
		"forked thread":        `"originator":"codex-tui","source":"cli","forked_from_id":"zzz"`,
		"child thread":         `"originator":"codex-tui","source":"cli","parent_thread_id":"zzz"`,
		"desktop app thread":   `"originator":"Codex Desktop","source":"vscode"`,
		"no originator at all": `"source":"cli"`,
	}
	for name, extra := range skips {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			dir := filepath.Join(t.TempDir(), "proj")
			day := filepath.Join(home, "sessions", "2026", "11", "11")
			good := filepath.Join(day, "rollout-2026-11-11T09-00-00-good.jsonl")
			writeLines(t, good, metaLine("good", dir, `"originator":"codex-tui","source":"cli"`))
			writeLines(t, filepath.Join(day, "rollout-2026-11-11T10-00-00-bad.jsonl"), metaLine("bad", dir, extra))
			if id, path := CodexThread(home, dir); id != "good" || path != good {
				t.Errorf("found %q %q, want the older interactive thread", id, path)
			}
			// With only the skipped kind there, nothing is guessed.
			if err := os.Remove(good); err != nil {
				t.Fatal(err)
			}
			if id, path := CodexThread(home, dir); id != "" || path != "" {
				t.Errorf("guessed %q %q from a thread that is not the agent's own", id, path)
			}
		})
	}
}
