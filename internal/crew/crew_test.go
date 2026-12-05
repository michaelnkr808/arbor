package crew

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// These tests build their own tiny files in a temporary HOME, in the shapes
// Claude Code writes. No real transcript text is used.

const sid = "11111111-2222-3333-4444-555555555555"

// lead is a temporary HOME with one session's subagents folder.
type lead struct {
	t     *testing.T
	home  string
	cwd   string
	agent string // the subagents folder
}

func newLead(t *testing.T) *lead {
	t.Helper()
	home := t.TempDir()
	cwd, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	l := &lead{t: t, home: home, cwd: cwd}
	l.agent = filepath.Join(home, ".claude", "projects", Slug(cwd), sid, "subagents")
	if err := os.MkdirAll(l.agent, 0o755); err != nil {
		t.Fatal(err)
	}
	return l
}

func (l *lead) write(name, text string) string {
	l.t.Helper()
	path := filepath.Join(l.agent, name)
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		l.t.Fatal(err)
	}
	return path
}

func (l *lead) read() Lead { return NewReader(l.home).Lead(sid, l.cwd) }

// jsonLine makes one transcript line from a Go value.
func jsonLine(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b) + "\n"
}

// assistantTool is an assistant record with one tool call.
func assistantTool(t *testing.T, id, name string, input map[string]any) string {
	return jsonLine(t, map[string]any{
		"type": "assistant", "sessionId": sid,
		"message": map[string]any{"stop_reason": "tool_use", "content": []any{
			map[string]any{"type": "tool_use", "id": id, "name": name, "input": input},
		}},
	})
}

func assistantText(t *testing.T, text string) string {
	return jsonLine(t, map[string]any{
		"type":    "assistant",
		"message": map[string]any{"stop_reason": "end_turn", "content": []any{map[string]any{"type": "text", "text": text}}},
	})
}

func handback(t *testing.T, id, message string) string {
	return assistantTool(t, id, "SubagentHandback", map[string]any{"message": message})
}

// userRecord is a record the parser must pass over.
func userRecord(t *testing.T) string {
	return jsonLine(t, map[string]any{"type": "user", "message": map[string]any{"content": "do the thing"}})
}

const runningMeta = `{"agentType":"general-purpose","isBuiltIn":true,"description":"count words","toolUseId":"toolu_x","spawnDepth":1,"requestShape":"background"}`

func TestRunningWorkerHasNoReport(t *testing.T) {
	l := newLead(t)
	l.write("agent-aaa.meta.json", runningMeta)
	l.write("agent-aaa.jsonl", userRecord(t)+assistantTool(t, "t1", "Bash", map[string]any{"command": "sleep 20"}))
	got := l.read()
	if got.Err != nil || len(got.Workers) != 1 {
		t.Fatalf("lead = %+v", got)
	}
	w := got.Workers[0]
	if w.ID != "aaa" || w.Description != "count words" || w.AgentType != "general-purpose" || w.SpawnDepth != 1 {
		t.Errorf("worker = %+v", w)
	}
	if w.Finished || w.Report.Status != ReportNone {
		t.Errorf("a running worker has no report and is not finished: %+v", w)
	}
}

func TestFinishedDoneWorker(t *testing.T) {
	l := newLead(t)
	l.write("agent-bbb.meta.json", `{"agentType":"worker","description":"edit a","finished":true,"spawnDepth":1,"worktreePath":"/x/.claude/worktrees/agent-bbb","worktreeBranch":"worktree-agent-bbb"}`)
	l.write("agent-bbb.jsonl", userRecord(t)+handback(t, "toolu_h1", "DONE\nchanged one file"))
	w := l.read().Workers[0]
	if !w.Finished || w.Report.Status != ReportDone || w.Report.ID != "toolu_h1" {
		t.Errorf("worker = %+v", w)
	}
	if w.WorktreePath != "/x/.claude/worktrees/agent-bbb" || w.WorktreeBranch != "worktree-agent-bbb" {
		t.Errorf("worktree fields = %q, %q", w.WorktreePath, w.WorktreeBranch)
	}
}

func TestBlockedWorkerCarriesItsQuestion(t *testing.T) {
	l := newLead(t)
	l.write("agent-ccc.meta.json", `{"agentType":"general-purpose","description":"pick color","finished":true}`)
	l.write("agent-ccc.jsonl", userRecord(t)+handback(t, "toolu_h2", "BLOCKED\nQuestion: which color should I use?\nmore words"))
	r := l.read().Workers[0].Report
	if r.Status != ReportBlocked || r.Question != "which color should I use?" || r.ID != "toolu_h2" {
		t.Errorf("report = %+v", r)
	}
}

func TestBlockedWithoutAQuestionLineUsesTheWordsAfterBlocked(t *testing.T) {
	cases := map[string]string{
		"BLOCKED. The harness refused it.\nI did not retry.": "The harness refused it.",
		"**BLOCKED** - need a color":                         "need a color",
		"BLOCKED\n\nwhich file should I edit?":               "which file should I edit?",
		"BLOCKED":                                            "",
	}
	for message, want := range cases {
		if got := reportFrom(message, "id", time.Time{}).Question; got != want {
			t.Errorf("question of %q = %q, want %q", message, got, want)
		}
	}
}

func TestTheLastHandbackWins(t *testing.T) {
	l := newLead(t)
	l.write("agent-ddd.meta.json", `{"description":"d","finished":true}`)
	l.write("agent-ddd.jsonl", handback(t, "h-old", "BLOCKED\nQuestion: old?")+handback(t, "h-new", "DONE"))
	if r := l.read().Workers[0].Report; r.Status != ReportDone || r.ID != "h-new" {
		t.Errorf("report = %+v", r)
	}
}

func TestUnknownFieldsAreIgnored(t *testing.T) {
	l := newLead(t)
	l.write("agent-eee.meta.json", `{"description":"x","brandNew":{"deep":[1,2,3]},"finished":true,"future":"yes"}`)
	l.write("agent-eee.jsonl", jsonLine(t, map[string]any{"type": "api-request-shape", "blob": "zzz"})+
		jsonLine(t, map[string]any{"type": "assistant", "novel": 1, "message": map[string]any{"content": []any{
			map[string]any{"type": "tool_use", "id": "h", "name": "SubagentHandback", "extra": true, "input": map[string]any{"message": "DONE", "more": 1}},
		}}}))
	w := l.read().Workers[0]
	if w.Description != "x" || w.Report.Status != ReportDone {
		t.Errorf("worker = %+v", w)
	}
}

func TestTruncatedLastLineIsSkipped(t *testing.T) {
	l := newLead(t)
	l.write("agent-fff.meta.json", `{"description":"f"}`)
	whole := handback(t, "h-cut", "BLOCKED\nQuestion: never seen")
	// An earlier whole report, then a later one cut in half.
	l.write("agent-fff.jsonl", handback(t, "h-ok", "DONE")+whole[:len(whole)/2])
	if r := l.read().Workers[0].Report; r.Status != ReportDone || r.ID != "h-ok" {
		t.Errorf("report = %+v, want the whole one before the cut line", r)
	}
	// Only a cut line: no report, and no error.
	l.write("agent-fff.jsonl", whole[:len(whole)/2])
	got := NewReader(l.home).Lead(sid, l.cwd)
	if got.Err != nil || got.Workers[0].Report.Status != ReportNone {
		t.Errorf("lead = %+v", got)
	}
}

func TestFallbackToTheLastTextOfAFinishedWorker(t *testing.T) {
	l := newLead(t)
	l.write("agent-ggg.meta.json", `{"description":"g","finished":true}`)
	l.write("agent-ggg.jsonl", assistantText(t, "working on it")+assistantText(t, "BLOCKED\nQuestion: which file?"))
	r := l.read().Workers[0].Report
	if r.Status != ReportBlocked || r.Question != "which file?" {
		t.Errorf("report = %+v", r)
	}
	// A worker still running does not report in plain chatter.
	l.write("agent-ggg.meta.json", `{"description":"g"}`)
	if r := NewReader(l.home).Lead(sid, l.cwd).Workers[0].Report; r.Status != ReportNone {
		t.Errorf("running worker report = %+v, want none", r)
	}
}

func TestOnlyTheEndOfABigTranscriptIsRead(t *testing.T) {
	l := newLead(t)
	l.write("agent-hhh.meta.json", `{"description":"h","finished":true}`)
	junk := strings.Repeat("x", 700<<10) // a first line bigger than the tail
	l.write("agent-hhh.jsonl", junk+"\n"+handback(t, "h", "DONE"))
	r := NewReader(l.home)
	got := r.Lead(sid, l.cwd)
	if rep := got.Workers[0].Report; rep.Status != ReportDone {
		t.Errorf("report = %+v", rep)
	}
	// The meta file is tiny; the transcript costs at most the tail cap.
	if r.BytesRead() > maxTail+maxMeta {
		t.Errorf("read %d bytes of a 700 KB transcript, want at most the tail cap %d", r.BytesRead(), maxTail)
	}
}

// aged makes a file look like it was written a while ago.
func aged(t *testing.T, path string) {
	t.Helper()
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
}

func TestAResumedWorkerHasNoReport(t *testing.T) {
	l := newLead(t)
	l.write("agent-res.meta.json", `{"description":"r"}`)
	l.write("agent-res.jsonl", handback(t, "h1", "BLOCKED\nQuestion: which?")+
		userRecord(t)+assistantTool(t, "t9", "Bash", map[string]any{"command": "ls"}))
	if r := l.read().Workers[0].Report; r.Status != ReportNone {
		t.Errorf("report = %+v, want none: it went on working after the handback", r)
	}
	// A new handback after that is a new report.
	l.write("agent-res.jsonl", handback(t, "h1", "BLOCKED\nQuestion: which?")+
		assistantTool(t, "t9", "Bash", map[string]any{"command": "ls"})+handback(t, "h2", "DONE"))
	if r := NewReader(l.home).Lead(sid, l.cwd).Workers[0].Report; r.Status != ReportDone || r.ID != "h2" {
		t.Errorf("report = %+v", r)
	}
	// Even a text-only record after the handback means it is running again.
	l.write("agent-res.jsonl", handback(t, "h1", "DONE")+assistantText(t, "one more thing"))
	if r := NewReader(l.home).Lead(sid, l.cwd).Workers[0].Report; r.Status != ReportNone {
		t.Errorf("report = %+v, want none", r)
	}
}

func TestPlainTextFallbackIsIdentifiedByTheRecordAndUsesOnlyTheLastRecord(t *testing.T) {
	l := newLead(t)
	l.write("agent-txt.meta.json", `{"description":"t","finished":true}`)
	rec := func(uuid, text string) string {
		return jsonLine(t, map[string]any{"type": "assistant", "uuid": uuid,
			"message": map[string]any{"content": []any{map[string]any{"type": "text", "text": text}}}})
	}
	l.write("agent-txt.jsonl", rec("u-1", "DONE")+rec("u-2", "BLOCKED\nQuestion: which?"))
	r := l.read().Workers[0].Report
	if r.Status != ReportBlocked || r.ID != "text:u-2" {
		t.Errorf("report = %+v, want the last record's text, identified by its uuid", r)
	}
	// Same length text in a different record is a different report.
	l.write("agent-txt.jsonl", rec("u-1", "DONE")+rec("u-3", "BLOCKED\nQuestion: which?"))
	if r2 := NewReader(l.home).Lead(sid, l.cwd).Workers[0].Report; r2.ID == r.ID || r2.ID != "text:u-3" {
		t.Errorf("report id = %q", r2.ID)
	}
	// The last record has no text (only a tool call): earlier text does not count.
	l.write("agent-txt.jsonl", rec("u-1", "DONE")+assistantTool(t, "t1", "Bash", map[string]any{"command": "ls"}))
	if r3 := NewReader(l.home).Lead(sid, l.cwd).Workers[0].Report; r3.Status != ReportNone {
		t.Errorf("report = %+v, want none", r3)
	}
	// Without a uuid the record's byte offset names it.
	l.write("agent-txt.jsonl", assistantText(t, "DONE"))
	if r4 := NewReader(l.home).Lead(sid, l.cwd).Workers[0].Report; r4.ID != "text:@0" {
		t.Errorf("report id = %q", r4.ID)
	}
}

func TestAMetaFileBeingWrittenOrGoneIsSkippedNotAnError(t *testing.T) {
	l := newLead(t)
	l.write("agent-ok.meta.json", `{"description":"fine"}`)
	l.write("agent-half.meta.json", `{"description": "wr`) // just written, not complete
	got := l.read()
	if got.Err != nil || len(got.Workers) != 1 || got.Workers[0].ID != "ok" {
		t.Errorf("lead = %+v, want the finished meta only and no error", got)
	}
	// The same broken file, long after: that is a real problem.
	aged(t, filepath.Join(l.agent, "agent-half.meta.json"))
	if got := l.read(); got.Err == nil {
		t.Errorf("lead = %+v, want an error", got)
	}
}

func TestATranscriptWithNoReadableLineIsAnError(t *testing.T) {
	l := newLead(t)
	l.write("agent-bad.meta.json", `{"description":"b"}`)
	path := l.write("agent-bad.jsonl", "this is not json at all\nnor is this\n")
	if got := l.read(); got.Err != nil {
		t.Errorf("a file just written may be incomplete: %+v", got)
	}
	aged(t, path)
	if got := l.read(); got.Err == nil {
		t.Errorf("lead = %+v, want an error", got)
	}
	// An empty transcript is fine.
	l.write("agent-bad.jsonl", "")
	aged(t, filepath.Join(l.agent, "agent-bad.jsonl"))
	if got := l.read(); got.Err != nil {
		t.Errorf("empty transcript: %+v", got)
	}
}

func TestOnlyTheNewestWorkersAreKept(t *testing.T) {
	l := newLead(t)
	base := time.Now().Add(-10 * time.Hour)
	for i := 0; i < maxWorkers+5; i++ {
		name := fmt.Sprintf("agent-w%03d.meta.json", i)
		path := l.write(name, `{"description":"w"}`)
		mt := base.Add(time.Duration(i) * time.Minute)
		if err := os.Chtimes(path, mt, mt); err != nil {
			t.Fatal(err)
		}
	}
	got := l.read()
	if len(got.Workers) != maxWorkers {
		t.Fatalf("workers = %d, want %d", len(got.Workers), maxWorkers)
	}
	for _, w := range got.Workers {
		if w.ID < "w005" {
			t.Errorf("an old worker %s was kept over a newer one", w.ID)
		}
	}
}

func TestSweepForgetsLeadsThatAreGone(t *testing.T) {
	l := newLead(t)
	l.write("agent-aaa.meta.json", `{"description":"a"}`)
	l.write("agent-aaa.jsonl", userRecord(t))
	r := NewReader(l.home)
	r.Lead(sid, l.cwd)
	r.Sweep() // that round used them
	if len(r.metas) != 1 || len(r.tails) != 1 {
		t.Fatalf("caches = %d, %d", len(r.metas), len(r.tails))
	}
	r.Sweep() // a round that read nothing
	if len(r.metas) != 0 || len(r.tails) != 0 {
		t.Errorf("caches after an idle round = %d, %d", len(r.metas), len(r.tails))
	}
}

func TestUnparsableMetaMakesTheLeadUnreadable(t *testing.T) {
	l := newLead(t)
	l.write("agent-iii.meta.json", `{"description":"ok"}`)
	aged(t, l.write("agent-jjj.meta.json", `{"description": `))
	got := l.read()
	if got.Err == nil || len(got.Workers) != 0 || !got.IsLead() {
		t.Errorf("lead = %+v, want an error and no guessed workers", got)
	}
}

func TestOversizedMetaMakesTheLeadUnreadable(t *testing.T) {
	l := newLead(t)
	l.write("agent-kkk.meta.json", `{"description":"`+strings.Repeat("a", maxMeta)+`"}`)
	if got := l.read(); got.Err == nil {
		t.Errorf("lead = %+v, want an error", got)
	}
}

func TestUnreadableTranscriptMakesTheLeadUnreadable(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can read anything")
	}
	l := newLead(t)
	l.write("agent-lll.meta.json", `{"description":"l"}`)
	path := l.write("agent-lll.jsonl", userRecord(t))
	if err := os.Chmod(path, 0); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(path, 0o644)
	if got := l.read(); got.Err == nil || len(got.Workers) != 0 {
		t.Errorf("lead = %+v, want an error", got)
	}
}

func TestNoSubagentsFolderIsNotALead(t *testing.T) {
	l := newLead(t)
	if err := os.RemoveAll(l.agent); err != nil {
		t.Fatal(err)
	}
	if got := l.read(); got.IsLead() {
		t.Errorf("lead = %+v, want none", got)
	}
	// A session whose folder doesn't exist at all is not a lead either.
	if got := NewReader(l.home).Lead("other-session", l.cwd); got.IsLead() {
		t.Errorf("lead = %+v, want none", got)
	}
	// Nor is anything without a home.
	if got := NewReader("").Lead(sid, l.cwd); got.IsLead() {
		t.Errorf("lead = %+v, want none", got)
	}
}

func TestSlugRule(t *testing.T) {
	cases := map[string]string{
		"/private/var/T/a.b":   "-private-var-T-a-b",
		"/x/c d":               "-x-c-d",
		"/x/e_f":               "-x-e-f",
		"/x/é.ü":               "-x----",
		"/Mixed/Case9":         "-Mixed-Case9",
		"/x/\U0001F600":        "-x---", // outside the basic plane: two dashes
		"/Users/me/Desktop/A1": "-Users-me-Desktop-A1",
	}
	for in, want := range cases {
		if got := Slug(in); got != want {
			t.Errorf("Slug(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSymlinkedFolderUsesTheRealPath(t *testing.T) {
	l := newLead(t)
	l.write("agent-mmm.meta.json", `{"description":"m"}`)
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(l.cwd, link); err != nil {
		t.Fatal(err)
	}
	if got := NewReader(l.home).Lead(sid, link); len(got.Workers) != 1 {
		t.Errorf("lead via symlink = %+v", got)
	}
}

func TestLongSlugFolderIsFoundByScanning(t *testing.T) {
	home := t.TempDir()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cwd := filepath.Join(base, strings.Repeat("x", 120), strings.Repeat("y", 120))
	if err := os.MkdirAll(cwd, 0o755); err != nil {
		t.Fatal(err)
	}
	slug := Slug(cwd)
	if len(slug) <= longSlug {
		t.Fatalf("test path too short: %d", len(slug))
	}
	// Claude Code's folder: the first 200 characters, a dash and a hash.
	folder := filepath.Join(home, ".claude", "projects", slug[:200]+"-wi26z1")
	sub := filepath.Join(folder, sid, "subagents")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, sid+".jsonl"), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "agent-nnn.meta.json"), []byte(`{"description":"long"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	// Another project's folder must not be picked.
	if err := os.MkdirAll(filepath.Join(home, ".claude", "projects", "-other"), 0o755); err != nil {
		t.Fatal(err)
	}
	r := NewReader(home)
	got := r.Lead(sid, cwd)
	if len(got.Workers) != 1 || got.Workers[0].Description != "long" {
		t.Fatalf("lead = %+v", got)
	}
	if r.dirs[sid] == "" {
		t.Error("the found folder should be remembered")
	}
	// A second look reuses the folder: the projects folder is not listed again.
	scans := r.scans
	if got := r.Lead(sid, cwd); len(got.Workers) != 1 || r.scans != scans {
		t.Errorf("second look: workers %d, scans %d -> %d", len(got.Workers), scans, r.scans)
	}
	// A session that is nowhere: found nothing, and not searched for again.
	for i := 0; i < 3; i++ {
		if got := r.Lead("nowhere", cwd); got.IsLead() {
			t.Fatalf("lead = %+v", got)
		}
	}
	if r.scans != scans {
		t.Errorf("a miss was searched for again: scans %d -> %d", scans, r.scans)
	}
	// Only folders whose names start the same way are looked in.
	if err := os.WriteFile(filepath.Join(home, ".claude", "projects", "-other", "elsewhere.jsonl"), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, ok := r.sessionDir("elsewhere", cwd); ok {
		t.Error("a folder with another name was searched")
	}
	// The remembered folder is returned even before <sessionId>/ exists: the
	// session's own file is there first.
	if err := os.WriteFile(filepath.Join(folder, "later.jsonl"), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := r.Lead("later", cwd); got.IsLead() {
		t.Fatalf("lead = %+v", got)
	}
	if r.dirs["later"] == "" {
		t.Fatal("the folder should be remembered while the session has no folder yet")
	}
	later := filepath.Join(folder, "later", "subagents")
	if err := os.MkdirAll(later, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(later, "agent-q.meta.json"), []byte(`{"description":"q"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := r.Lead("later", cwd); len(got.Workers) != 1 {
		t.Errorf("lead = %+v, want the worker once the folder exists", got)
	}
}

func TestUnchangedFilesAreNotReadAgainButChangedOnesAre(t *testing.T) {
	l := newLead(t)
	meta := l.write("agent-ooo.meta.json", `{"description":"o"}`)
	jsonl := l.write("agent-ooo.jsonl", userRecord(t))
	r := NewReader(l.home)
	r.Lead(sid, l.cwd)
	first := r.Reads()
	if first != 2 {
		t.Fatalf("first look opened %d files, want 2", first)
	}
	r.Lead(sid, l.cwd)
	if r.Reads() != first {
		t.Errorf("an unchanged crew was read again (%d reads)", r.Reads())
	}
	// Same size, new modified time: only that file is read again.
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(meta, later, later); err != nil {
		t.Fatal(err)
	}
	r.Lead(sid, l.cwd)
	if r.Reads() != first+1 {
		t.Errorf("mtime-only change: reads = %d, want %d", r.Reads(), first+1)
	}
	// Same modified time restored, new size: read again.
	info, _ := os.Stat(jsonl)
	if err := os.WriteFile(jsonl, []byte(userRecord(t)+handback(t, "h", "DONE")), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(jsonl, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	before := r.Reads()
	got := r.Lead(sid, l.cwd)
	if r.Reads() != before+1 || got.Workers[0].Report.Status != ReportDone {
		t.Errorf("size change: reads %d -> %d, report %+v", before, r.Reads(), got.Workers[0].Report)
	}
}

func TestDescriptionsAreCleaned(t *testing.T) {
	l := newLead(t)
	l.write("agent-ppp.meta.json", `{"description":"two\nlines \u001b[31mred"}`)
	d := l.read().Workers[0].Description
	if strings.ContainsAny(d, "\n\x1b") {
		t.Errorf("description %q still has control characters", d)
	}
}

func TestDoesNotWriteAnything(t *testing.T) {
	l := newLead(t)
	l.write("agent-qqq.meta.json", `{"description":"q"}`)
	l.write("agent-qqq.jsonl", userRecord(t))
	before := listing(t, l.home)
	l.read()
	if after := listing(t, l.home); before != after {
		t.Errorf("files changed:\n%s\nvs\n%s", before, after)
	}
}

func listing(t *testing.T, root string) string {
	t.Helper()
	var out []string
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		out = append(out, path+" "+info.ModTime().String()+" "+string(rune('0'+info.Size()%10)))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return strings.Join(out, "\n")
}

// ---- has the lead answered a BLOCKED report? ----

// t0 is a fixed time the lead-transcript tests count from.
var t0 = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

func stamp(sec int) string { return t0.Add(time.Duration(sec) * time.Second).Format(time.RFC3339Nano) }

// handbackAt is a SubagentHandback record written at t0+sec.
func handbackAt(t *testing.T, id, message string, sec int) string {
	return jsonLine(t, map[string]any{
		"type": "assistant", "timestamp": stamp(sec),
		"message": map[string]any{"stop_reason": "tool_use", "content": []any{
			map[string]any{"type": "tool_use", "id": id, "name": "SubagentHandback", "input": map[string]any{"message": message}},
		}},
	})
}

func agentMessage(agent string) string {
	return "<agent-message from=\"" + agent + "\">\n[Subagent hand-back] The text below is the final report.\n\n  BLOCKED\n  Question: which?\n</agent-message>"
}

// delivered is the user record that brings a worker's report to an idle lead.
func delivered(t *testing.T, agent string, sec int) string {
	return jsonLine(t, map[string]any{"type": "user", "isSidechain": false, "timestamp": stamp(sec),
		"message": map[string]any{"role": "user", "content": "Another Claude session sent a message:\n" + agentMessage(agent)}})
}

// deliveredMidTurn is the attachment that brings it to a busy lead.
func deliveredMidTurn(t *testing.T, agent string, sec int) string {
	return jsonLine(t, map[string]any{"type": "attachment", "timestamp": stamp(sec),
		"attachment": map[string]any{"type": "queued_command", "prompt": agentMessage(agent)}})
}

// enqueued is the queue line written before the delivery; it is not one.
func enqueued(t *testing.T, agent string, sec int) string {
	return jsonLine(t, map[string]any{"type": "queue-operation", "operation": "enqueue", "timestamp": stamp(sec), "content": agentMessage(agent)})
}

// leadTool is a lead step that is not the end of its turn.
func leadTool(t *testing.T, sec int) string {
	return jsonLine(t, map[string]any{"type": "assistant", "timestamp": stamp(sec),
		"message": map[string]any{"stop_reason": "tool_use", "content": []any{map[string]any{"type": "tool_use", "id": "x", "name": "Bash", "input": map[string]any{}}}}})
}

// leadReply is the lead's reply that ends its turn.
func leadReply(t *testing.T, sec int) string {
	return jsonLine(t, map[string]any{"type": "assistant", "timestamp": stamp(sec),
		"message": map[string]any{"stop_reason": "end_turn", "content": []any{map[string]any{"type": "text", "text": "noted"}}}})
}

// leadPath is the lead's own transcript, next to its folder.
func (l *lead) leadPath() string { return filepath.Dir(l.agent) + ".jsonl" }

func (l *lead) writeLead(text string) {
	l.t.Helper()
	if err := os.WriteFile(l.leadPath(), []byte(text), 0o644); err != nil {
		l.t.Fatal(err)
	}
}

func (l *lead) appendLead(text string) {
	l.t.Helper()
	f, err := os.OpenFile(l.leadPath(), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		l.t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(text); err != nil {
		l.t.Fatal(err)
	}
}

// blockedWorker writes worker "w1" whose report is BLOCKED, written at t0+sec.
func (l *lead) blockedWorker(sec int) {
	l.write("agent-w1.meta.json", `{"description":"pick","finished":true,"spawnDepth":1}`)
	l.write("agent-w1.jsonl", userRecord(l.t)+handbackAt(l.t, "toolu_b", "BLOCKED\nQuestion: which?", sec))
}

func handledOf(t *testing.T, got Lead) bool {
	t.Helper()
	if got.Err != nil || len(got.Workers) != 1 || got.Workers[0].Report.Status != ReportBlocked {
		t.Fatalf("lead = %+v", got)
	}
	return got.Workers[0].Handled
}

func TestABlockedReportWithNoLeadReplyAfterItIsNotHandled(t *testing.T) {
	l := newLead(t)
	l.blockedWorker(10)
	// An older reply, the queue line and the delivery, then the lead is
	// still working on it (no end of turn yet).
	l.writeLead(leadReply(t, 5) + enqueued(t, "w1", 10) + delivered(t, "w1", 10) + leadTool(t, 12))
	if handledOf(t, l.read()) {
		t.Error("a report the lead has not replied after counts as handled")
	}
}

func TestALeadReplyAfterTheReportMarksItHandled(t *testing.T) {
	l := newLead(t)
	l.blockedWorker(10)
	l.writeLead(leadReply(t, 5) + delivered(t, "w1", 10) + leadTool(t, 12))
	r := NewReader(l.home)
	if handledOf(t, r.Lead(sid, l.cwd)) {
		t.Fatal("handled before the lead replied")
	}
	before := r.BytesRead()
	reply := leadReply(t, 15)
	l.appendLead(reply)
	if !handledOf(t, r.Lead(sid, l.cwd)) {
		t.Error("the lead replied after the report, but it is not handled")
	}
	if got := r.BytesRead() - before; got != int64(len(reply)) {
		t.Errorf("read %d bytes for an append of %d: only what was added should be read", got, len(reply))
	}
}

func TestAReportAlreadyAnsweredWhenArborStartsIsHandled(t *testing.T) {
	l := newLead(t)
	l.blockedWorker(10)
	// The worker's report arrived while the lead was busy, and the lead has
	// long since replied and moved on. A fresh reader sees it all at once.
	l.writeLead(leadTool(t, 9) + enqueued(t, "w1", 10) + deliveredMidTurn(t, "w1", 10) + leadTool(t, 11) + leadReply(t, 20) + userRecord(t) + leadReply(t, 300))
	if !handledOf(t, l.read()) {
		t.Error("a report the lead answered before Arbor started still counts")
	}
}

func TestAnOldReportInABigLeadTranscriptIsHandled(t *testing.T) {
	l := newLead(t)
	l.blockedWorker(10)
	// The delivery is far back, past what is read of the lead's file.
	filler := jsonLine(t, map[string]any{"type": "progress", "timestamp": stamp(100), "data": strings.Repeat("x", 4000)})
	var b strings.Builder
	b.WriteString(delivered(t, "w1", 10) + leadReply(t, 11))
	for b.Len() < maxLeadScan+len(filler) {
		b.WriteString(filler)
	}
	b.WriteString(leadReply(t, 200))
	l.writeLead(b.String())
	r := NewReader(l.home)
	if !handledOf(t, r.Lead(sid, l.cwd)) {
		t.Error("a report older than all of the read part, with a reply since, is not handled")
	}
	if r.BytesRead() > maxLeadScan+64<<10 {
		t.Errorf("read %d bytes, want at most about %d", r.BytesRead(), maxLeadScan)
	}
}

func TestANewReportIsNotHandledByTheReplyToAnOlderOne(t *testing.T) {
	l := newLead(t)
	// The lead answered the worker's first report; the worker went on and
	// blocked again, and that report has not reached the lead yet.
	l.blockedWorker(50)
	l.writeLead(delivered(t, "w1", 10) + leadReply(t, 11))
	if handledOf(t, l.read()) {
		t.Error("the reply to an older report cleared a newer one")
	}
}

func TestOnlyARealDeliveryCounts(t *testing.T) {
	l := newLead(t)
	l.blockedWorker(10)
	// A queue line, a tool result that quotes the words, and another
	// worker's message are not this report reaching the lead.
	quoted := jsonLine(t, map[string]any{"type": "user", "timestamp": stamp(11),
		"message": map[string]any{"content": []any{map[string]any{"type": "tool_result", "content": agentMessage("w1")}}}})
	l.writeLead(enqueued(t, "w1", 10) + quoted + delivered(t, "w2", 12) + leadReply(t, 13))
	if handledOf(t, l.read()) {
		t.Error("something other than the delivery of this report counted")
	}
}

func TestNoLeadTranscriptMeansNotHandled(t *testing.T) {
	l := newLead(t)
	l.blockedWorker(10)
	if handledOf(t, l.read()) {
		t.Error("handled with no lead transcript")
	}
}

func TestAReportWithNoTimeIsNeverHandled(t *testing.T) {
	l := newLead(t)
	l.write("agent-w1.meta.json", `{"description":"pick","finished":true}`)
	l.write("agent-w1.jsonl", userRecord(t)+handback(t, "toolu_b", "BLOCKED\nQuestion: which?"))
	l.writeLead(delivered(t, "w1", 10) + leadReply(t, 11))
	if handledOf(t, l.read()) {
		t.Error("a report with no time can't be placed, so it must not count as handled")
	}
}

func TestAReplacedLeadTranscriptIsReadAgain(t *testing.T) {
	l := newLead(t)
	l.blockedWorker(10)
	l.writeLead(delivered(t, "w1", 10) + leadReply(t, 11))
	r := NewReader(l.home)
	if !handledOf(t, r.Lead(sid, l.cwd)) {
		t.Fatal("not handled")
	}
	if err := os.Remove(l.leadPath()); err != nil {
		t.Fatal(err)
	}
	l.writeLead(delivered(t, "w1", 10)) // shorter, with no reply
	if handledOf(t, r.Lead(sid, l.cwd)) {
		t.Error("what was learned from the old file was kept")
	}
}
