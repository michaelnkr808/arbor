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

func TestAnOpenCodeAnswerThatQuotesAnErrorIsNotAFailedTurn(t *testing.T) {
	failed := stuckScreen(t, "failed-error-44.txt")
	quoted := strings.Replace(failed, "computer able to access the url?", "computer able to access the url?\n\n     The test stops there; I fixed the import.", 1)
	state, _ := OpenCodeScreen(quoted)
	if state != CodexIdle || screenFailed("opencode", state, quoted) {
		t.Errorf("%q, read as failed: %v", state, screenFailed("opencode", state, quoted))
	}
	if !screenFailed("opencode", CodexIdle, failed) {
		t.Error("the wrapped error no longer reads as failed")
	}
}

func TestAFailedOpenCodeTurnNeedsOpenCodesOwnRecord(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 is needed to build the database")
	}
	dir := t.TempDir()
	if out, err := exec.Command(python, "-I", "../tokens/testdata/make_failed.py", dir).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	db := filepath.Join(dir, "opencode_failed.db")
	if _, err := os.Stat(db); err != nil {
		t.Fatal(err)
	}
	panes := []CodexPane{{Name: "failed", State: CodexIdle, Failed: true}, {Name: "quoted", State: CodexIdle, Failed: true}, {Name: "unknown", State: CodexIdle, Failed: true}, {Name: "alone", State: CodexIdle, Failed: true}}
	sessions := map[string]string{"failed": "ses_mine", "quoted": "ses_old"}
	alone := []programTarget{{Key: programs.ByID(programs.IDOpenCode).RowKey("alone"), Dir: "/work/b", Since: time.UnixMilli(1800000005000), OpenCode: true}}
	markOpenCodeFailed(&tokens.Cache{}, db, panes, sessions, alone)
	for i, want := range []bool{true, false, false, true} {
		if panes[i].Failed != want {
			t.Errorf("%s: failed %v, want %v", panes[i].Name, panes[i].Failed, want)
		}
	}
}
