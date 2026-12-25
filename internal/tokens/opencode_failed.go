package tokens

import (
	"encoding/json"
	"strings"

	"github.com/michaelnkr808/arbor/internal/sqlread"
)

func ReadOpenCodeFailed(path string, agents []OpenCodeAgent) (failed map[int]Figure) {
	defer func() {
		if recover() != nil {
			failed = nil
		}
	}()
	err := sqlread.Read(path, func(db *sqlread.DB) error {
		failed = map[int]Figure{}
		found := openCodeSessionsOf(db, agents, true)
		if found == nil {
			found = map[int]openCodeSession{}
		}
		for i, a := range agents {
			if _, known := found[i]; !known && a.Session != "" {
				found[i] = openCodeSession{id: a.Session}
			}
		}
		last := lastOpenCodeTurns(db, found)
		for i, s := range found {
			if last[s.id] {
				failed[i] = Figure{}
			}
		}
		return nil
	})
	if err != nil {
		return nil
	}
	return failed
}

func lastOpenCodeTurns(db *sqlread.DB, sessions map[int]openCodeSession) map[string]bool {
	t, err := db.Table("session_message")
	if err != nil {
		return nil
	}
	sc, tc, dc := t.Col("session_id"), t.Col("type"), t.Col("data")
	if sc < 0 || tc < 0 || dc < 0 {
		return nil
	}
	wanted := map[string]bool{}
	for _, s := range sessions {
		wanted[s.id] = true
	}
	out := map[string]bool{}
	seen := 0
	err = t.Rows(true, func(r *sqlread.Row) bool {
		if seen++; seen > maxOpenCodeMessages {
			return false
		}
		id, _ := r.Text(sc)
		if _, done := out[id]; done || !wanted[id] {
			return true
		}
		typ, _ := r.Text(tc)
		if typ != "assistant" && typ != "user" && typ != "idle" {
			return true
		}
		raw, _ := r.Text(dc)
		var m struct {
			Finish  string `json:"finish"`
			Outcome string `json:"outcome"`
			Error   struct {
				Type string `json:"type"`
			} `json:"error"`
		}
		ok := json.Unmarshal([]byte(raw), &m) == nil && !strings.Contains(m.Error.Type, "abort") && !strings.Contains(m.Error.Type, "interrupt")
		out[id] = ok && (typ == "assistant" && m.Finish == "error" || typ == "idle" && m.Outcome == "failed")
		return len(out) < len(wanted)
	})
	if err != nil {
		return nil
	}
	return out
}
