package agentsview

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tokens"
)

const failLastAnswer = `
import json, sqlite3, sys
db = sqlite3.connect(sys.argv[1])
row, raw = db.execute("SELECT id, data FROM session_message WHERE session_id = ? AND type = 'assistant' ORDER BY rowid DESC", (sys.argv[2],)).fetchone()
data = json.loads(raw)
data["finish"] = "error"
data["error"] = {"type": "provider.transport", "message": "Unable to connect."}
db.execute("UPDATE session_message SET data = ? WHERE id = ?", (json.dumps(data), row))
db.commit()
`

func TestAFailedTurnShowsInTheSessionTheOpenCodeMovedTo(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 is needed to build the database")
	}
	failedIn := func(session string) string {
		data, err := os.ReadFile("../tokens/testdata/opencode_resumed.db")
		if err != nil {
			t.Fatal(err)
		}
		db := filepath.Join(t.TempDir(), "opencode.db")
		if err := os.WriteFile(db, data, 0o600); err != nil {
			t.Fatal(err)
		}
		if out, err := exec.Command(python, "-I", "-c", failLastAnswer, db, session).CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
		return db
	}
	began, moved := "ses_"+strings.Repeat("C", 26), "ses_"+strings.Repeat("D", 26)
	inNew, inOld := failedIn(moved), failedIn(began)
	for who, named := range map[string]map[string]string{"started by hand": nil, "started by Arbor": {"a": began}} {
		for _, c := range []struct {
			db, title string
			want      bool
		}{
			{inNew, "OC | Add the missing tests", true},
			{inOld, "OC | Add the missing tests", false},
			{inOld, "OC | Fix the login page", true},
			{inNew, "OC | Fix the login page", false},
			{inOld, "", true},
			{inNew, "", false},
		} {
			panes := []CodexPane{{Name: "a", State: CodexIdle, Failed: true}}
			targets := []programTarget{{Key: programs.ByID(programs.IDOpenCode).RowKey("a"), Dir: "/work/new", Since: time.UnixMilli(1800000005000), OpenCode: true, Session: began, Title: c.title}}
			markOpenCodeFailed(&tokens.Cache{}, c.db, panes, named, targets)
			if panes[0].Failed != c.want {
				t.Errorf("%s, title %q, failure in the new session %v: failed %v", who, c.title, c.db == inNew, panes[0].Failed)
			}
		}
	}
}
