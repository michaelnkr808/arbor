package settingsview

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/michaelnkr808/arbor/internal/mcpview"
)

func TestTheImportReadsGrokBuildsOwnFolder(t *testing.T) {
	home := t.TempDir()
	t.Setenv("GROK_HOME", "~/mine")
	if err := os.MkdirAll(filepath.Join(home, "mine"), 0o700); err != nil {
		t.Fatal(err)
	}
	at := filepath.Join(home, "mine", "config.toml")
	if err := os.WriteFile(at, []byte("[mcp_servers.moved]\ncommand = \"x\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	env := programsImportEnv(home)
	env.CodexHome, env.OpenCodeConfig, env.XDGConfigHome = "", "", ""
	servers, problems := mcpview.ImportLookWithin(context.Background(), env, nil, nil, nil)
	if len(problems) != 0 || len(servers) != 1 || servers[0].Name != "moved" || servers[0].Places[0].Path != at {
		t.Errorf("%+v %v", servers, problems)
	}
}
