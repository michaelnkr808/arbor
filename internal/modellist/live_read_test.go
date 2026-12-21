package modellist

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func liveOnlyCodex(t *testing.T) (bin, seen string) {
	t.Helper()
	dir := t.TempDir()
	seen = filepath.Join(dir, "seen")
	data, _ := filepath.Abs("testdata")
	codexStandIn(t, "[ \"$*\" = \"debug models\" ] || exit 9\n"+
		"echo \"home=$CODEX_HOME key=${CODEX_API_KEY-unset}\" > '"+seen+"'\n"+
		"cat '"+filepath.Join(data, "codex-live-0.166.0-trimmed.json")+"'")
	path := strings.Split(os.Getenv("PATH"), ":")[0]
	return filepath.Join(path, "codex"), seen
}

func TestTheLiveReadAloneGivesCodexsList(t *testing.T) {
	bin, _ := liveOnlyCodex(t)
	for name, read := range map[string]func() (Result, error){
		"Fresh":   func() (Result, error) { return Fresh(context.Background(), codex()) },
		"FreshAt": func() (Result, error) { return FreshAt(context.Background(), codex(), bin) },
	} {
		res, err := read()
		if err != nil || res.Builtin || len(res.Names) != 8 || res.Names[0] != "gpt-6.2-sol" || res.Models[6].Name != "gpt-6-luna" || slices.Contains(res.Models[6].Efforts, "ultra") {
			t.Errorf("%s: err %v builtin %v names %q", name, err, res.Builtin, res.Names)
		}
	}
}

func TestTheReadKeepsTheRowsConfigFolderAndDropsKeys(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	t.Setenv("CODEX_API_KEY", "not-a-real-key")
	t.Setenv("OPENAI_API_KEY", "not-a-real-key")
	bin, seen := liveOnlyCodex(t)
	if _, err := FreshAt(context.Background(), codex(), bin); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(seen)
	if got := strings.TrimSpace(string(data)); got != "home="+home+" key=unset" {
		t.Errorf("the read saw %q", got)
	}
}
