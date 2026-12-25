package tokens

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestOpenCodesLastWordsSkipAnswersThatOnlyCallTools(t *testing.T) {
	fig, ok := readOne("testdata/opencode_said.db", "/work/a", time.UnixMilli(fixtureStart))
	if !ok || fig.Last != "The form saves now." {
		t.Fatalf("last words %q, ok %v", fig.Last, ok)
	}
	if want := time.UnixMilli(fixtureStart + 9000); !fig.LastAt.Equal(want) {
		t.Errorf("said at %v, want %v", fig.LastAt, want)
	}
	if fig.Tokens != 1100+210+20+11000+30 {
		t.Errorf("the figure is not the newest answer's: %d", fig.Tokens)
	}
}

func TestAntigravitysLastWordsSkipThoughtsAndToolCalls(t *testing.T) {
	fig, ok := ReadAntigravity("testdata/antigravity_said.db")
	if !ok || fig.Last != "I renamed the setting. The tests pass." {
		t.Fatalf("last words %q, ok %v", fig.Last, ok)
	}
	if want := time.Unix(1800000004, 500000000); !fig.LastAt.Equal(want) {
		t.Errorf("said at %v, want %v", fig.LastAt, want)
	}
	if fig, _ := ReadAntigravity("testdata/antigravity.db"); fig.Last != "" || !fig.LastAt.IsZero() {
		t.Errorf("a conversation with no words gave %q at %v", fig.Last, fig.LastAt)
	}
}

func TestGroksLastWordsComeFromTheSessionAsItStands(t *testing.T) {
	dir := t.TempDir()
	usage := filepath.Join(dir, "usage.json")
	if _, ok := ReadGrokSession(usage); ok {
		t.Fatal("no files, yet a figure")
	}
	raw, err := os.ReadFile("testdata/grok-session.sqlite")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(GrokSessionFile(usage), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	const want = "The basket page adds up again. Next I test the discount."
	if fig, ok := ReadGrokSession(usage); !ok || fig.Last != want || fig.Tokens != 0 {
		t.Errorf("before the first turn ended: %+v %v", fig, ok)
	}
	used, err := os.ReadFile("testdata/grok-usage.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(usage, used, 0o600); err != nil {
		t.Fatal(err)
	}
	if fig, ok := ReadGrokSession(usage); !ok || fig.Last != want || fig.Tokens != 14355 {
		t.Errorf("with its usage: %+v %v", fig, ok)
	}
	if err := os.WriteFile(GrokSessionFile(usage), []byte("not a database"), 0o600); err != nil {
		t.Fatal(err)
	}
	if fig, ok := ReadGrokSession(usage); !ok || fig.Last != "" || fig.Tokens != 14355 {
		t.Errorf("a damaged session: %+v %v", fig, ok)
	}
}

func TestLastWordsCarryTheirTime(t *testing.T) {
	at := time.Now().Add(-3 * time.Hour).UTC().Truncate(time.Millisecond)
	stamp := at.Format("2006-01-02T15:04:05.000Z")
	later := at.Add(time.Hour).Format("2006-01-02T15:04:05.000Z")
	claude := write(t, `{"type":"assistant","timestamp":"`+stamp+`","message":{"id":"a","content":[{"type":"text","text":"Reading the config."}]}}`+"\n"+
		`{"type":"assistant","timestamp":"`+later+`","message":{"id":"b","content":[{"type":"tool_use","name":"Bash"}]}}`+"\n")
	if text, when, ok := LastClaudeSaid(claude); !ok || text != "Reading the config." || !when.Equal(at) {
		t.Errorf("Claude Code: %q at %v, %v", text, when, ok)
	}
	codex := write(t, `{"timestamp":"`+stamp+`","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Done with the form."}]}}`+"\n"+
		`{"timestamp":"`+later+`","type":"response_item","payload":{"type":"function_call","name":"shell"}}`+"\n")
	cache := &Cache{}
	if text, when, ok := cache.Said(codex, LastCodexSaid); !ok || text != "Done with the form." || !when.Equal(at) {
		t.Errorf("Codex: %q at %v, %v", text, when, ok)
	}
	if when := cache.LastSaidAt(codex); !when.Equal(at) {
		t.Errorf("remembered %v", when)
	}
}
