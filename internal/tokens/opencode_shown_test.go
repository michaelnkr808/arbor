package tokens

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestOpenCodeShownNamesOnlyTheSessionOnTheScreen(t *testing.T) {
	const db = "testdata/opencode_resumed.db"
	since := time.UnixMilli(fixtureStart)
	for _, c := range []struct {
		name     string
		s        OpenCodeScreen
		id, says string
	}{
		{"its own", OpenCodeScreen{Dir: "/work/new", Own: ses("C"), Title: "OC | Fix the login page"}, ses("C"), ""},
		{"a new one after /new", OpenCodeScreen{Dir: "/work/new", Own: ses("C"), Title: "OC | Add the missing tests"}, ses("D"), ""},
		{"a new one with no answer yet", OpenCodeScreen{Dir: "/work/new", Own: ses("C"), Title: "OC | Only asked"}, ses("N"), ""},
		{"an older one opened again, its long title cut", OpenCodeScreen{Dir: "/work/older", Own: ses("E"), Title: "OC | Rework the settings page so that ever…"}, ses("F"), ""},
		{"the view of its own subagent", OpenCodeScreen{Dir: "/work/new", Own: ses("C"), Title: "OC | Look around (@explore subagent)"}, ses("C"), ""},
		{"the start screen after /new", OpenCodeScreen{Dir: "/work/new", Own: ses("C"), Title: "OpenCode"}, "", "start screen"},
		{"another agent's", OpenCodeScreen{Dir: "/work/new", Own: ses("C"), Title: "OC | Add the missing tests", Taken: []string{ses("D")}}, "", "another agent's record"},
		{"one of another folder", OpenCodeScreen{Dir: "/work/new", Own: ses("C"), Title: "OC | Write the docs"}, "", "another folder, /work/kept"},
		{"two of one name", OpenCodeScreen{Dir: "/work/twins", Own: ses("H"), Title: "OC | Said twice"}, "", "more than one of that name"},
		{"one :close ended has its name too", OpenCodeScreen{Dir: "/work/twins", Own: ses("I"), Title: "OC | Said twice", Past: []string{ses("H")}}, ses("I"), ""},
		{"a new one after /new, of the name of one it left", OpenCodeScreen{Dir: "/work/twins", Own: ses("G"), Title: "OC | Said twice", Past: []string{ses("G"), ses("H")}}, ses("I"), ""},
		{"an earlier one of its own opened again", OpenCodeScreen{Dir: "/work/new", Own: ses("C"), Title: "OC | Add the missing tests", Past: []string{ses("D")}}, ses("D"), ""},
		{"an archived one", OpenCodeScreen{Dir: "/work/gone", Own: ses("Z"), Title: "OC | Archived"}, "", "no session OpenCode has saved"},
		{"titles turned off", OpenCodeScreen{Dir: "/work/new", Own: ses("C"), Title: "my-mac.local"}, "", "Enable terminal title"},
		{"its own, nothing said in it yet", OpenCodeScreen{Dir: "/work/new", Own: ses("Z"), Title: "OpenCode", Since: since}, ses("Z"), ""},
		{"its own has no title and was used", OpenCodeScreen{Dir: "/work/plain", Own: ses("L"), Title: "OpenCode"}, "", "has no title"},
		{"another with no title began since", OpenCodeScreen{Dir: "/work/plain", Own: ses("Z"), Title: "OpenCode", Since: since}, "", "another session with no title"},
	} {
		id, why := OpenCodeShown(db, c.s)
		if id != c.id || (why == "") != (c.says == "") || !strings.Contains(why, c.says) {
			t.Errorf("%s: %q %q, want %q %q", c.name, id, why, c.id, c.says)
		}
	}
	if id, why := OpenCodeShown(db+".gone", OpenCodeScreen{Dir: "/work/new", Own: ses("C"), Title: "OC | Fix the login page"}); id != "" || !strings.Contains(why, db+".gone") || !strings.Contains(why, "XDG_DATA_HOME") {
		t.Errorf("no database: %q %q", id, why)
	}
}

func TestOpenCodesListIsFoundWhereItsDataFolderIs(t *testing.T) {
	home, data := t.TempDir(), t.TempDir()
	t.Setenv("XDG_DATA_HOME", data)
	own, moved := filepath.Join(home, ".local", "share", "opencode", "opencode.db"), filepath.Join(data, "opencode", "opencode.db")
	if got := OpenCodeDB(home); got != own {
		t.Errorf("with neither there: %s", got)
	}
	for _, path := range []string{moved, own} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if got := OpenCodeDB(home); got != path {
			t.Errorf("found %s, want %s", got, path)
		}
	}
}
