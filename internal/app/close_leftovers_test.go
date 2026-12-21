package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

func writeCloseTranscript(t *testing.T, lines ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "conv.jsonl")
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func userLine(text string) string {
	b, _ := json.Marshal(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": text}})
	return string(b)
}

func assistantLine(text string) string {
	b, _ := json.Marshal(map[string]any{"type": "assistant", "message": map[string]any{"role": "assistant", "content": []map[string]any{{"type": "text", "text": text}}}})
	return string(b)
}

func TestACloseClaimOfADeadWindowRunsOutWithinTwoMinutes(t *testing.T) {
	if got := closeClaimFor(); got > 2*time.Minute {
		t.Errorf("a claim holds an agent for %v, want at most 2 minutes", got)
	}
	if closeKeepEvery*2 >= closeClaimFor() {
		t.Errorf("the keeper renews every %v, too slow for a claim of %v", closeKeepEvery, closeClaimFor())
	}
}

func TestAHugeConversationAfterTheCloseCountsAsWorkedSince(t *testing.T) {
	was := closeReadCap
	closeReadCap = 4096
	t.Cleanup(func() { closeReadCap = was })
	filler := `{"type":"system","note":"` + strings.Repeat("x", 600) + `"}`
	lines := []string{userLine(closeLine)}
	for range 20 {
		lines = append(lines, filler)
	}
	lines = append(lines, assistantLine(closeSummaryText))
	path := writeCloseTranscript(t, lines...)
	e := workspace.CloseJournalEntry{OldID: "sess", Transcript: path}
	if pick, _ := closePickOf(e, "sess"); pick != pickStale {
		t.Errorf("a conversation grown past the read cap since /close: pick %v, want pickStale", pick)
	}
}

func TestACloseLineFarBeyondTheReadCapIsNotFound(t *testing.T) {
	was := closeReadCap
	closeReadCap = 4096
	t.Cleanup(func() { closeReadCap = was })
	filler := `{"type":"system","note":"` + strings.Repeat("x", 600) + `"}`
	var lines []string
	for range 20 {
		lines = append(lines, filler)
	}
	lines = append(lines, userLine(closeLine))
	path := writeCloseTranscript(t, lines...)
	if _, ok := closeLineAfter(path, 0); ok {
		t.Error("found a /close line beyond the read cap")
	}
}

func TestAQuitGivesUpGivingClaimsBackAfterABudget(t *testing.T) {
	r := newCloseEnv(t)
	wasBudget, wasPause := closeGiveBackBudget, closeReleasePause
	closeGiveBackBudget, closeReleasePause = 300*time.Millisecond, 400*time.Millisecond
	t.Cleanup(func() { closeGiveBackBudget, closeReleasePause = wasBudget, wasPause })
	path := r.m.ws.CloseClaimPath()
	if err := os.MkdirAll(path, 0o700); err != nil {
		t.Fatal(err)
	}
	l := closeLetGo{claims: []closeHeld{{"k1", "t1"}, {"k2", "t2"}, {"k3", "t3"}, {"k4", "t4"}}}
	began := time.Now()
	l.giveBack(r.m, true)
	if took := time.Since(began); took > 2*time.Second {
		t.Errorf("giving four claims back took %v, want about one claim's tries", took)
	}
}
