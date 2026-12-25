package tokens

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

const switchOpenCode = `
import json, sqlite3, sys
db = sqlite3.connect(sys.argv[1])
row = dict(zip([c[1] for c in db.execute("PRAGMA table_info(session_message)")], db.execute("SELECT * FROM session_message WHERE id = 'm9'").fetchone()))
row.update(id="m11", session_id=sys.argv[2], type="model-switched", seq=99, data=json.dumps({"time": {"created": 1800000090000}, "model": {"id": "small-onion", "providerID": "opencode"}}))
db.execute("INSERT INTO session_message (%s) VALUES (%s)" % (",".join(row), ",".join("?" * len(row))), list(row.values()))
db.commit()
`

func TestAnOpenCodeSwitchIsReadBeforeItsAnswer(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 is needed to build the database")
	}
	for session, want := range map[string]string{"ses_mine": "opencode/small-onion", "ses_other": "opencode/big-pickle"} {
		data, err := os.ReadFile("testdata/opencode.db")
		if err != nil {
			t.Fatal(err)
		}
		db := filepath.Join(t.TempDir(), "opencode.db")
		if err := os.WriteFile(db, data, 0o600); err != nil {
			t.Fatal(err)
		}
		if out, err := exec.Command(python, "-I", "-c", switchOpenCode, db, session).CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
		if fig, ok := readOne(db, "/work/a", time.UnixMilli(fixtureStart)); !ok || fig.Model != want {
			t.Errorf("switched in %s: %q", session, fig.Model)
		}
	}
}
