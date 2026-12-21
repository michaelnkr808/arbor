package codexcli

import (
	"os"
	"path/filepath"
	"testing"
)

// threadFile writes a Codex thread file whose first line is meta, for id,
// in the day folder of 2026-12-13.
func threadFile(t *testing.T, home, id, meta string) {
	t.Helper()
	day := filepath.Join(home, "sessions", "2026", "12", "13")
	if err := os.MkdirAll(day, 0o755); err != nil {
		t.Fatal(err)
	}
	line := `{"type":"session_meta","payload":{"id":"` + id + `",` + meta + `}}` + "\n"
	if err := os.WriteFile(filepath.Join(day, "rollout-2026-12-13T16-49-31-"+id+".jsonl"), []byte(line), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestOnlyThePersonsOwnTerminalConversationCountsAsTheAgents(t *testing.T) {
	home, dir := t.TempDir(), "/w/proj"
	plain := `"cwd":"/w/proj","originator":"codex-tui","source":"cli","timestamp":"2026-12-13T16:49:31Z"`
	threadFile(t, home, "main", plain)
	threadFile(t, home, "user-source", plain+`,"thread_source":"user"`)
	threadFile(t, home, "fork", plain+`,"forked_from_id":"main"`)
	threadFile(t, home, "sub", `"cwd":"/w/proj","originator":"codex-tui","parent_thread_id":"main","source":{"subagent":{"thread_spawn":{"parent_thread_id":"main","depth":1}}},"timestamp":"2026-12-13T16:49:40Z"`)
	threadFile(t, home, "sub-plain", plain+`,"parent_thread_id":"main"`)
	threadFile(t, home, "review", `"cwd":"/w/proj","originator":"codex-tui","source":{"subagent":"review"},"timestamp":"2026-12-13T16:49:40Z"`)
	threadFile(t, home, "side", plain+`,"forked_from_id":"main","attached_thread":true,"thread_source":"tui_side_chat"`)
	threadFile(t, home, "feature", plain+`,"thread_source":"thread_title"`)
	threadFile(t, home, "exec", `"cwd":"/w/proj","originator":"codex_exec","source":"exec","timestamp":"2026-12-13T16:49:31Z"`)
	threadFile(t, home, "elsewhere", `"cwd":"/w/other","originator":"codex-tui","source":"cli","timestamp":"2026-12-13T16:49:31Z"`)
	for id, want := range map[string]bool{
		"main": true, "user-source": true, "fork": true,
		"sub": false, "sub-plain": false, "review": false, "side": false, "feature": false, "exec": false, "elsewhere": false,
		"title-no-file": false,
	} {
		if got := Kept(home, id, dir); got != want {
			t.Errorf("%s: kept %v, want %v", id, got, want)
		}
	}
}

func TestTheNewestOfTheAgentsOwnConversationsIsTaken(t *testing.T) {
	home, dir := t.TempDir(), "/w/proj"
	plain := `"cwd":"/w/proj","originator":"codex-tui","source":"cli","timestamp":"2026-12-13T16:49:31Z"`
	threadFile(t, home, "main-1", plain)
	threadFile(t, home, "main-2", plain)
	threadFile(t, home, "sub", `"cwd":"/w/proj","originator":"codex-tui","parent_thread_id":"main-2","source":{"subagent":{"thread_spawn":{"parent_thread_id":"main-2","depth":1}}},"timestamp":"2026-12-13T16:50:00Z"`)
	for _, c := range []struct {
		ids  []string
		want string
	}{
		{[]string{"title", "sub", "main-2", "main-1"}, "main-2"},
		{[]string{"main-1", "main-2"}, "main-1"},
		{[]string{"title", "sub"}, ""},
		{nil, ""},
		{[]string{"../main-1", "main-1"}, "main-1"},
	} {
		var reports []Reported
		for _, id := range c.ids {
			reports = append(reports, Reported{ID: id})
		}
		if got := AgentConversation(home, dir, reports); got != c.want {
			t.Errorf("%v: %q, want %q", c.ids, got, c.want)
		}
	}
	if got := AgentConversation(home, "/w/other", []Reported{{ID: "main-1"}}); got != "" {
		t.Errorf("another folder: %q", got)
	}
}
