package tmuxdesk

import (
	"encoding/json"
	"os"
	"slices"
	"testing"
)

func TestAClaudeStartIsHandedAFileWithArborsOwnTools(t *testing.T) {
	d, _ := fakeDesk(t, false)
	home, _ := arborList(t, d, handedServers)
	_, args := preparedArgs(t, d, StartOptions{Name: "c1", Dir: t.TempDir()})
	var got []string
	for i, a := range args {
		if a != "--mcp-config" {
			continue
		}
		for _, path := range args[i+1:] {
			data, err := os.ReadFile(path)
			if err != nil {
				break
			}
			var doc struct {
				MCPServers map[string]struct {
					Command string   `json:"command"`
					Args    []string `json:"args"`
				} `json:"mcpServers"`
			}
			if err := json.Unmarshal(data, &doc); err != nil {
				t.Fatal(err)
			}
			if tools, ok := doc.MCPServers["arbor"]; ok {
				got = append([]string{tools.Command}, tools.Args...)
			}
		}
	}
	if want := []string{arborExe, "--config-dir", home, "mcp", "serve"}; !slices.Equal(got, want) {
		t.Errorf("handed %q, want %q (args %q)", got, want, args)
	}
}
