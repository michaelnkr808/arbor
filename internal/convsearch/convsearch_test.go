package convsearch

import (
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/crew"
)

var base = time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)

func at(min int) string { return base.Add(time.Duration(min) * time.Minute).Format(time.RFC3339Nano) }

func jsonLine(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func cl(t *testing.T, typ string, min int, cwd string, content any, extra ...string) string {
	t.Helper()
	m := map[string]any{"type": typ, "timestamp": at(min), "cwd": cwd, "sessionId": "x",
		"message": map[string]any{"role": typ, "content": content}}
	for i := 0; i+1 < len(extra); i += 2 {
		m[extra[i]] = extra[i+1] == "true"
	}
	return jsonLine(t, m)
}

func text(s string) map[string]any { return map[string]any{"type": "text", "text": s} }

func writeLines(t *testing.T, path string, min int, lines ...string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	mt := base.Add(time.Duration(min) * time.Minute)
	if err := os.Chtimes(path, mt, mt); err != nil {
		t.Fatal(err)
	}
}

type rig struct {
	claude, codex, proj string
}

func newRig(t *testing.T) rig {
	root := t.TempDir()
	real, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	r := rig{claude: filepath.Join(real, "claude"), codex: filepath.Join(real, "codex"), proj: filepath.Join(real, "code", "app")}
	if err := os.MkdirAll(r.proj, 0o700); err != nil {
		t.Fatal(err)
	}
	return r
}

func (r rig) conv(dir, id string) string {
	return filepath.Join(r.claude, "projects", crew.Slug(dir), id+".jsonl")
}

func (r rig) opts() Options {
	return Options{ClaudeDir: r.claude, CodexDir: r.codex, Folders: []string{r.proj}}
}

func search(t *testing.T, q string, o Options) Result {
	t.Helper()
	query, err := ParseQuery(q)
	if err != nil {
		t.Fatal(err)
	}
	res, err := Scan(context.Background(), query, o)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func texts(res Result) []string {
	var out []string
	for _, h := range res.Hits {
		out = append(out, h.Text)
	}
	return out
}

func TestTypedAndAnsweredCountToolsAndThinkingOnlyWhenAsked(t *testing.T) {
	r := newRig(t)
	writeLines(t, r.conv(r.proj, "c1"), 10,
		cl(t, "user", 1, r.proj, "Why did we drop the queue?"),
		cl(t, "assistant", 2, r.proj, []any{map[string]any{"type": "thinking", "thinking": "the queue was slow to draw"}, text("We dropped the queue view because nobody used it.")}),
		cl(t, "user", 3, r.proj, []any{map[string]any{"type": "tool_result", "tool_use_id": "t", "content": "grep: queue.go: the queue file"}}),
		cl(t, "user", 4, r.proj, "<system-reminder>queue</system-reminder>"),
		cl(t, "user", 5, r.proj, "the queue note", "isMeta", "true"),
		cl(t, "user", 6, r.proj, "summary of the queue", "isCompactSummary", "true"),
	)
	res := search(t, "queue", r.opts())
	if len(res.Hits) != 2 || res.Hits[0].Role != RoleAgent || res.Hits[1].Role != RoleUser {
		t.Fatalf("default: got %q", texts(res))
	}
	for _, h := range res.Hits {
		if h.Kind != KindSaid {
			t.Errorf("default kind %q", h.Kind)
		}
	}
	o := r.opts()
	o.ToolOutput = true
	if res := search(t, "queue file", o); len(res.Hits) != 1 || res.Hits[0].Kind != KindTool {
		t.Errorf("tool output: got %+v", res.Hits)
	}
	if res := search(t, "queue file", r.opts()); len(res.Hits) != 0 {
		t.Errorf("tool output counted when off: %q", texts(res))
	}
	o = r.opts()
	o.Thinking = true
	if res := search(t, "slow", o); len(res.Hits) != 1 || res.Hits[0].Kind != KindThinking {
		t.Errorf("thinking: got %+v", res.Hits)
	}
	if res := search(t, "slow", r.opts()); len(res.Hits) != 0 {
		t.Errorf("thinking counted when off: %q", texts(res))
	}
}

func TestSubagentsOnlyWhenAsked(t *testing.T) {
	r := newRig(t)
	sid := "11111111-2222-3333-4444-555555555555"
	writeLines(t, r.conv(r.proj, sid), 10, cl(t, "user", 1, r.proj, "start"),
		cl(t, "assistant", 2, r.proj, []any{text("sidechain words here")}, "isSidechain", "true"))
	writeLines(t, filepath.Join(filepath.Dir(r.conv(r.proj, sid)), sid, "subagents", "agent-a1b2.jsonl"), 11,
		cl(t, "assistant", 3, r.proj, []any{text("worker found the words")}))
	if res := search(t, "words", r.opts()); len(res.Hits) != 0 {
		t.Fatalf("sub-agents searched when off: %q", texts(res))
	}
	o := r.opts()
	o.Subagents = true
	o.Known = map[string]bool{sid: true}
	res := search(t, "words", o)
	if len(res.Hits) != 2 {
		t.Fatalf("sub-agents on: %q", texts(res))
	}
	for _, h := range res.Hits {
		if !h.Subagent || h.ConversationID != sid || !h.Known {
			t.Errorf("sub-agent hit %+v", h)
		}
	}
	if res.Hits[0].SubagentID != "a1b2" {
		t.Errorf("worker file's id: %q", res.Hits[0].SubagentID)
	}
}

func TestHitSaysConversationFolderAndKnown(t *testing.T) {
	r := newRig(t)
	writeLines(t, r.conv(r.proj, "aaa"), 10, cl(t, "user", 1, r.proj, "deploy on friday"))
	writeLines(t, r.conv(r.proj, "bbb"), 20, cl(t, "user", 2, r.proj, "deploy on monday"))
	o := r.opts()
	o.Known = map[string]bool{"aaa": true}
	res := search(t, "deploy", o)
	if len(res.Hits) != 2 {
		t.Fatalf("got %q", texts(res))
	}
	got := map[string]Hit{}
	for _, h := range res.Hits {
		got[h.ConversationID] = h
	}
	if h := got["aaa"]; !h.Known || h.Folder != r.proj || h.File != r.conv(r.proj, "aaa") || h.Program != ProgramClaude || h.Line != 1 {
		t.Errorf("aaa: %+v", h)
	}
	if h := got["bbb"]; h.Known {
		t.Errorf("bbb is not known: %+v", h)
	}
}

func TestClaudeConfigDirIsTheOnlyClaudeFolder(t *testing.T) {
	home := t.TempDir()
	alt := filepath.Join(t.TempDir(), "alt")
	t.Setenv("CLAUDE_CONFIG_DIR", alt)
	t.Setenv("CODEX_HOME", "")
	claude, codex := Dirs(home)
	if claude != alt || codex != filepath.Join(home, ".codex") {
		t.Fatalf("Dirs = %q, %q", claude, codex)
	}
	proj := filepath.Join(home, "app")
	_ = os.MkdirAll(proj, 0o700)
	writeLines(t, filepath.Join(alt, "projects", crew.Slug(proj), "in-alt.jsonl"), 10, cl(t, "user", 1, proj, "needle in alt"))
	writeLines(t, filepath.Join(home, ".claude", "projects", crew.Slug(proj), "in-home.jsonl"), 10, cl(t, "user", 1, proj, "needle in home"))
	res := search(t, "needle", Options{ClaudeDir: claude, CodexDir: codex, Folders: []string{proj}})
	if len(res.Hits) != 1 || res.Hits[0].ConversationID != "in-alt" {
		t.Errorf("got %q", texts(res))
	}
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("CODEX_HOME", "/x/codex")
	if claude, codex := Dirs(home); claude != filepath.Join(home, ".claude") || codex != "/x/codex" {
		t.Errorf("Dirs without CLAUDE_CONFIG_DIR = %q, %q", claude, codex)
	}
}

func TestFolderIsProvedByTheTranscriptNotTheSlug(t *testing.T) {
	r := newRig(t)
	known := filepath.Join(filepath.Dir(r.proj), "a-b")
	_ = os.MkdirAll(known, 0o700)
	o := r.opts()
	o.Folders = []string{known}
	other := filepath.Join(filepath.Dir(r.proj), "a", "b")
	writeLines(t, r.conv(other, "theirs"), 10, cl(t, "user", 1, other, "secret plan"))
	sibling := known + "-c"
	writeLines(t, r.conv(sibling, "sib"), 10, cl(t, "user", 1, sibling, "secret plan"))
	gone := filepath.Join(known, ".claude", "worktrees", "w1")
	writeLines(t, r.conv(gone, "worker"), 10, cl(t, "user", 1, gone, "secret plan"))
	noCwd := r.conv(known, "nocwd")
	writeLines(t, noCwd, 10, jsonLine(t, map[string]any{"type": "user", "message": map[string]any{"content": "secret plan"}}))
	res := search(t, "secret", o)
	if len(res.Hits) != 1 || res.Hits[0].ConversationID != "worker" || res.Hits[0].Folder != gone {
		t.Errorf("got %+v", res.Hits)
	}
}

func TestSymlinkedFolderAndSymlinkedFilesAndUnsafeNames(t *testing.T) {
	r := newRig(t)
	link := filepath.Join(filepath.Dir(r.proj), "applink")
	if err := os.Symlink(r.proj, link); err != nil {
		t.Fatal(err)
	}
	writeLines(t, r.conv(r.proj, "real"), 10, cl(t, "user", 1, r.proj, "found via link"))
	outside := filepath.Join(t.TempDir(), "outside.jsonl")
	writeLines(t, outside, 10, cl(t, "user", 1, r.proj, "found via link"))
	if err := os.Symlink(outside, r.conv(r.proj, "linked")); err != nil {
		t.Fatal(err)
	}
	writeLines(t, filepath.Join(filepath.Dir(r.conv(r.proj, "x")), "bad name.jsonl"), 10, cl(t, "user", 1, r.proj, "found via link"))
	o := r.opts()
	o.Folders = []string{link}
	o.Conversations = []string{"../../x", "real"}
	res := search(t, "found", o)
	if len(res.Hits) != 1 || res.Hits[0].ConversationID != "real" {
		t.Errorf("got %+v", res.Hits)
	}
}

func TestConversationsByIDOutsideEveryFolder(t *testing.T) {
	r := newRig(t)
	other := filepath.Join(filepath.Dir(r.proj), "scratch")
	writeLines(t, r.conv(other, "otherlive"), 10, cl(t, "user", 1, other, "rename the thing"))
	writeLines(t, r.conv(other, "otherold"), 10, cl(t, "user", 1, other, "rename the thing"))
	o := r.opts()
	o.Conversations = []string{"otherlive"}
	res := search(t, "rename", o)
	if len(res.Hits) != 1 || res.Hits[0].ConversationID != "otherlive" || res.Hits[0].Folder != other {
		t.Errorf("got %+v", res.Hits)
	}
	o.Folders = nil
	if res := search(t, "rename", o); len(res.Hits) != 1 {
		t.Errorf("with no folders: %+v", res.Hits)
	}
}

func codexFile(t *testing.T, r rig, name string, min int, meta map[string]any, lines ...string) string {
	t.Helper()
	p := filepath.Join(r.codex, "sessions", "2026", "11", "20", "rollout-"+name+".jsonl")
	writeLines(t, p, min, append([]string{jsonLine(t, map[string]any{"type": "session_meta", "payload": meta})}, lines...)...)
	return p
}

func cx(t *testing.T, min int, payload map[string]any) string {
	return jsonLine(t, map[string]any{"timestamp": at(min), "type": "response_item", "payload": payload})
}

func cxMsg(t *testing.T, min int, role, kind, s string) string {
	return cx(t, min, map[string]any{"type": "message", "role": role, "content": []any{map[string]any{"type": kind, "text": s}}})
}

func TestCodexThreadsOfTheFoldersOnly(t *testing.T) {
	r := newRig(t)
	codexFile(t, r, "a", 10, map[string]any{"id": "th-a", "cwd": r.proj, "originator": "codex-tui", "source": "cli"},
		cxMsg(t, 1, "user", "input_text", "<environment_context>cwd ladder</environment_context>"),
		cxMsg(t, 2, "user", "input_text", "fix the ladder bug"),
		cxMsg(t, 3, "assistant", "output_text", "The ladder bug is fixed."),
		cx(t, 4, map[string]any{"type": "reasoning", "summary": []any{map[string]any{"type": "summary_text", "text": "ladder thoughts"}}}),
		cx(t, 5, map[string]any{"type": "function_call_output", "call_id": "c", "output": "ladder.go:12"}),
	)
	codexFile(t, r, "b", 11, map[string]any{"id": "th-b", "cwd": "/somewhere/else", "originator": "codex-tui", "source": "cli"},
		cxMsg(t, 2, "user", "input_text", "ladder elsewhere"))
	codexFile(t, r, "c", 12, map[string]any{"id": "th-c", "cwd": r.proj, "originator": "codex_exec", "source": "exec"},
		cxMsg(t, 2, "user", "input_text", "ladder review"))
	codexFile(t, r, "d", 13, map[string]any{"id": "th-d", "cwd": r.proj, "originator": "codex-tui", "parent_thread_id": "th-a",
		"source": map[string]any{"subagent": "x"}}, cxMsg(t, 2, "assistant", "output_text", "ladder from a sub-agent"))
	res := search(t, "ladder", r.opts())
	if len(res.Hits) != 2 {
		t.Fatalf("default: %q", texts(res))
	}
	for _, h := range res.Hits {
		if h.Program != ProgramCodex || h.ConversationID != "th-a" || h.Folder != r.proj || h.Kind != KindSaid {
			t.Errorf("hit %+v", h)
		}
	}
	o := r.opts()
	o.ToolOutput, o.Thinking, o.Subagents = true, true, true
	o.MaxPerConversation = 10
	res = search(t, "ladder", o)
	kinds := map[string]int{}
	for _, h := range res.Hits {
		kinds[h.Kind]++
		if h.Subagent && (h.ConversationID != "th-a" || h.SubagentID != "th-d") {
			t.Errorf("sub-agent hit %+v", h)
		}
	}
	if len(res.Hits) != 5 || kinds[KindTool] != 1 || kinds[KindThinking] != 1 {
		t.Errorf("all on: %q %v", texts(res), kinds)
	}
}

func TestMatchingRules(t *testing.T) {
	r := newRig(t)
	writeLines(t, r.conv(r.proj, "m"), 10,
		cl(t, "user", 1, r.proj, "We DECIDED to drop the\nqueue view."),
		cl(t, "user", 2, r.proj, "queue first, then decided later"),
		cl(t, "user", 3, r.proj, "Le café est fermé"),
		cl(t, "user", 4, r.proj, "path a/b and <tag> & \"quotes\""),
		cl(t, "user", 5, r.proj, "decided"),
		cl(t, "user", 6, r.proj, "queue"),
	)
	o := r.opts()
	o.MaxPerConversation = 10
	cases := []struct {
		q    string
		want int
	}{
		{"decided queue", 2},
		{"Queue DECIDED", 2},
		{"\"drop the queue\"", 1},
		{"\"the drop\"", 0},
		{"\"queue first", 1},
		{"CAFÉ", 1},
		{"a/b", 1},
		{"<tag> \"quotes\"", 1},
		{"decided zebra", 0},
	}
	for _, c := range cases {
		if res := search(t, c.q, o); len(res.Hits) != c.want {
			t.Errorf("%s: %d hits %q, want %d", c.q, len(res.Hits), texts(res), c.want)
		}
	}
	for _, q := range []string{"", "   ", "\"\""} {
		if _, err := ParseQuery(q); err != ErrEmptyQuery {
			t.Errorf("ParseQuery(%q) = %v", q, err)
		}
	}
	if _, err := ParseQuery(strings.Repeat("w ", 17)); err == nil {
		t.Error("17 words were taken")
	}
	if _, err := ParseQuery(strings.Repeat("w", 201)); err == nil {
		t.Error("a 201-character word was taken")
	}
}

func TestTextIsCleanedCutAndMarked(t *testing.T) {
	r := newRig(t)
	long := strings.Repeat("filler ", 60)
	rlo, lri := string(rune(0x202e)), string(rune(0x2066))
	writeLines(t, r.conv(r.proj, "s"), 10,
		cl(t, "user", 1, r.proj, long+"the \x1b]52;c;evil\x07\x1b[31mRED\x1b[0m "+rlo+"flip"+lri+" and the Needle sits here, needle again "+long),
	)
	res := search(t, "needle", r.opts())
	if len(res.Hits) != 1 {
		t.Fatalf("got %q", texts(res))
	}
	h := res.Hits[0]
	for _, bad := range []string{"\x1b", "\x07", rlo, lri} {
		if strings.Contains(h.Text, bad) {
			t.Errorf("text keeps %q: %q", bad, h.Text)
		}
	}
	runes := []rune(h.Text)
	if len(runes) > maxSnippet+2 || !strings.HasPrefix(h.Text, "…") || !strings.HasSuffix(h.Text, "…") {
		t.Errorf("not cut around the match: %q", h.Text)
	}
	if len(h.Marks) != 2 {
		t.Fatalf("marks %+v in %q", h.Marks, h.Text)
	}
	for _, m := range h.Marks {
		if got := strings.ToLower(string(runes[m.Start:m.End])); got != "needle" {
			t.Errorf("mark %+v covers %q", m, got)
		}
	}
}

func TestLongLinesAndJunkAreSkipped(t *testing.T) {
	r := newRig(t)
	huge := cl(t, "user", 2, r.proj, "needle "+strings.Repeat("x", maxLine))
	writeLines(t, r.conv(r.proj, "j"), 10,
		cl(t, "user", 1, r.proj, "first"),
		huge,
		"\x00\x01\xff\xfe needle binary junk {{{",
		cl(t, "user", 3, r.proj, "needle after \xff\xfe bad bytes"),
	)
	res := search(t, "needle", r.opts())
	if len(res.Hits) != 1 || res.Hits[0].Line != 4 {
		t.Fatalf("got %+v", res.Hits)
	}
	if !strings.Contains(res.Hits[0].Text, "needle after") {
		t.Errorf("text %q", res.Hits[0].Text)
	}
}

func TestNewestFirstAndCaps(t *testing.T) {
	r := newRig(t)
	for i, id := range []string{"old", "mid", "new"} {
		var lines []string
		for j := range 5 {
			lines = append(lines, cl(t, "user", i*100+j, r.proj, "word "+id))
		}
		writeLines(t, r.conv(r.proj, id), i*100+10, lines...)
	}
	o := r.opts()
	res := search(t, "word", o)
	if len(res.Hits) != 9 || res.Matches != 15 || !res.Complete || res.Files != 3 {
		t.Fatalf("got %d hits, %d matches, complete %v, files %d", len(res.Hits), res.Matches, res.Complete, res.Files)
	}
	for i := 1; i < len(res.Hits); i++ {
		if res.Hits[i].At.After(res.Hits[i-1].At) {
			t.Errorf("not newest first at %d", i)
		}
	}
	if res.Hits[0].ConversationID != "new" || res.Hits[0].InConversation != 5 || res.Hits[0].Line != 5 {
		t.Errorf("first hit %+v", res.Hits[0])
	}

	o.MaxHits, o.Workers = 4, 1
	var batches int
	o.OnHits = func(h []Hit) { batches++ }
	res = search(t, "word", o)
	if len(res.Hits) != 4 || res.Complete || res.Files == 3 || batches != res.Files {
		t.Errorf("early stop: %d hits, complete %v, files %d, batches %d", len(res.Hits), res.Complete, res.Files, batches)
	}
}

func TestCancelStopsTheSearch(t *testing.T) {
	r := newRig(t)
	writeLines(t, r.conv(r.proj, "c"), 10, cl(t, "user", 1, r.proj, "word"))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	q, _ := ParseQuery("word")
	if _, err := Scan(ctx, q, r.opts()); err != context.Canceled {
		t.Errorf("err = %v", err)
	}
}

func TestOnlyReads(t *testing.T) {
	r := newRig(t)
	writeLines(t, r.conv(r.proj, "c"), 10, cl(t, "user", 1, r.proj, "word"))
	codexFile(t, r, "a", 10, map[string]any{"id": "th", "cwd": r.proj, "originator": "codex-tui", "source": "cli"}, cxMsg(t, 1, "user", "input_text", "word"))
	before := tree(t, filepath.Dir(r.claude))
	o := r.opts()
	o.ToolOutput, o.Thinking, o.Subagents = true, true, true
	if res := search(t, "word", o); len(res.Hits) != 2 {
		t.Fatalf("got %q", texts(res))
	}
	if after := tree(t, filepath.Dir(r.claude)); after != before {
		t.Errorf("files changed:\n%s\n---\n%s", before, after)
	}
}

func tree(t *testing.T, dir string) string {
	t.Helper()
	var b strings.Builder
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		b.WriteString(p + " " + info.Mode().String() + " " + info.ModTime().String())
		if !d.IsDir() {
			b.WriteString(" " + strings.Repeat("#", int(info.Size()%7)))
		}
		b.WriteString("\n")
		return nil
	})
	return b.String()
}
