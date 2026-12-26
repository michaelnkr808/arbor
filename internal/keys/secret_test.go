package keys_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/mcpview"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestEveryKeyPrefixIsCaughtOnImportAndInProgramSettings(t *testing.T) {
	prefixes := keys.KeyPrefixes()
	for _, p := range []string{"sk-", "ghp_", "github_pat_", "xox", "glpat-", "AKIA"} {
		if !slices.Contains(prefixes, p) {
			t.Errorf("the prefix %q is no longer known", p)
		}
	}
	for _, prefix := range prefixes {
		secret := prefix + "abc"
		address := "https://mcp.example.com/" + secret + "/mcp"
		if !keys.KeyLike(secret) {
			t.Errorf("%q is not taken for a key", secret)
		}

		def, err := workspace.ParseMCPDef(json.RawMessage(`{"type":"http","url":"` + address + `"}`))
		if err != nil {
			t.Fatal(err)
		}
		servers := []workspace.MCPServer{{Name: "one", MCPEntry: workspace.MCPEntry{All: true}, Def: def}}
		handoff, err := workspace.MCPHandoffFor(workspace.MCPCodex, servers, "/opt/arbor/bin/arbor", t.TempDir(), "0123456789abcdef")
		if err != nil {
			t.Fatal(err)
		}
		if len(handoff.Skipped) != 1 || !strings.Contains(handoff.Skipped[0].Reason, "looks like a secret") {
			t.Errorf("program settings took an address holding %q: %+v", secret, handoff.Skipped)
		}

		home := t.TempDir()
		if err := os.Mkdir(filepath.Join(home, ".codex"), 0o700); err != nil {
			t.Fatal(err)
		}
		config := "[mcp_servers.one]\nurl = \"" + address + "\"\n"
		if err := os.WriteFile(filepath.Join(home, ".codex", "config.toml"), []byte(config), 0o600); err != nil {
			t.Fatal(err)
		}
		found, problems := mcpview.ImportLookWithin(context.Background(), mcpview.ImportEnv{Home: home}, nil, nil, nil)
		if len(found) != 1 || len(problems) != 0 {
			t.Fatalf("import found %+v, problems %v", found, problems)
		}
		if strings.Contains(string(found[0].Def), secret) || len(found[0].Emptied) == 0 {
			t.Errorf("import kept %q: %s", secret, found[0].Def)
		}
	}
}
