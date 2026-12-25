package workspace

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

func TestTheStartJournalNamesAFlagAndNotItsSecret(t *testing.T) {
	ws := Open(t.TempDir())
	const flags = "--chrome --mcp-config '{\"token\":\"hunter2\"}'"
	started, err := json.Marshal(map[string]any{"Flags": flags, "Name": "kit"})
	if err != nil {
		t.Fatal(err)
	}
	record, err := json.Marshal(map[string]any{"id": "1.1", "agent_flags": flags})
	if err != nil {
		t.Fatal(err)
	}
	if err := ws.PutStartNote(StartNote{Token: "abc123", Project: "p1", Node: "1.1", Name: "kit", New: started, Writer: 1, At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := ws.PutStopNote(StopNote{Token: "def456", Project: "p1", Node: "1.1", Flags: flags, Record: record, Writer: 1, At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(ws.startJournalPath())
	if err != nil || strings.Contains(string(data), "hunter2") {
		t.Errorf("the file holds %s, %v", data, err)
	}
	starts, err := ws.StartNotes()
	if err != nil || len(starts) != 1 || !strings.Contains(string(starts["abc123"].New), "--mcp-config") {
		t.Errorf("start notes %+v, %v", starts, err)
	}
	stops, err := ws.StopNotes()
	if n := stops["def456"]; err != nil || n.Flags != "--chrome" || n.Lost != "--mcp-config" || !strings.Contains(string(n.Record), "launch_lost") {
		t.Errorf("stop note %+v, %v", n, err)
	}
}
