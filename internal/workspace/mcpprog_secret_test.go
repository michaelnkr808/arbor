package workspace

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestAnAddressHoldingASecretGoesOnNoCommandLineOrSetting(t *testing.T) {
	secret := map[string]string{
		"login": "https://ann:hunter2@mcp.example.invalid/mcp",
		"query": "https://mcp.example.invalid/mcp?api_key=abc",
		"path":  "https://mcp.example.invalid/ghp_abcdefghijklmnop/mcp",
		"long":  "https://mcp.example.invalid/mcp?x=Zq8vN2kLp4Rt7Yw1Bx9Cm3Hd6Fg0Js5QaE7uI2oP",
	}
	plain := "https://mcp.example.invalid/v1/mcp?region=eu&page=2"
	var servers []MCPServer
	for name, url := range secret {
		def, err := ParseMCPDef(json.RawMessage(`{"type":"http","url":"` + url + `"}`))
		if err != nil {
			t.Fatal(err)
		}
		servers = append(servers, MCPServer{Name: name, Def: def})
	}
	def, err := ParseMCPDef(json.RawMessage(`{"type":"http","url":"` + plain + `"}`))
	if err != nil {
		t.Fatal(err)
	}
	servers = append(servers, MCPServer{Name: "plain", Def: def})
	for _, program := range []string{MCPCodex, MCPOpenCode, MCPMuse, MCPGrok, MCPAntigravity} {
		h, err := MCPHandoffFor(program, servers, "/opt/arbor/bin/arbor", "/home/a/.arbor", "0123456789abcdef")
		if err != nil {
			t.Fatalf("%s: %v", program, err)
		}
		skipped := map[string]string{}
		for _, s := range h.Skipped {
			skipped[s.Name] = s.Reason
		}
		for name := range secret {
			if !strings.HasSuffix(skipped[name], "put the token in a header as ${VAR}") {
				t.Errorf("%s: %s skipped for %q", program, name, skipped[name])
			}
		}
		if _, ok := skipped["plain"]; ok {
			t.Errorf("%s: plain skipped: %q", program, skipped["plain"])
		}
		all := strings.Join(h.Args, " ") + string(h.OpenCode)
		for _, l := range h.AddLines {
			all += l.Line
		}
		for _, url := range secret {
			if strings.Contains(all, url) {
				t.Errorf("%s: %s given: %s", program, url, all)
			}
		}
		if !strings.Contains(all, "region=eu") {
			t.Errorf("%s: plain not given: %s", program, all)
		}
	}
}
