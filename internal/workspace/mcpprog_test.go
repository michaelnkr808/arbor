package workspace

import (
	"encoding/json"
	"os/exec"
	"reflect"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"
)

const (
	progArbor  = "/opt/arbor/bin/arbor"
	progPrint  = "0123456789abcdef"
	progSecret = "sk-SECRET-written-9f8e"
	progHome   = "/Users/x/Library/Application Support/arbor"
)

func progServer(t *testing.T, name, def string) MCPServer {
	t.Helper()
	d, err := ParseMCPDef(json.RawMessage(def))
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return MCPServer{Name: name, MCPEntry: MCPEntry{All: true}, Def: d}
}

var progDefs = map[string]string{
	"stdio":   `{"command":"npx","args":["-y","server","--token=` + progSecret + `","${ARG_VAR}"],"env":{"API_KEY":"` + progSecret + `","FROM":"${HOME_VAR}"},"timeout":30000}`,
	"envhdr":  `{"type":"http","url":"https://mcp.example.com/mcp","headers":{"X-Tenant":"${TENANT}"}}`,
	"bearer":  `{"type":"http","url":"https://mcp.example.com/mcp","headers":{"Authorization":"Bearer ${GH_TOKEN}"}}`,
	"written": `{"type":"http","url":"https://mcp.example.com/mcp","headers":{"Authorization":"Bearer ` + progSecret + `"}}`,
	"sse":     `{"type":"sse","url":"https://mcp.example.com/sse"}`,
}

func progAll(t *testing.T) []MCPServer {
	var out []MCPServer
	for name, def := range progDefs {
		out = append(out, progServer(t, name, def))
	}
	return out
}

func launchWant(name string) []any {
	return []any{"mcp", "run", "--home", progHome, progPrint, name}
}

func decodeTOML(t *testing.T, text string) map[string]any {
	t.Helper()
	var m map[string]any
	if _, err := toml.Decode(text, &m); err != nil {
		t.Fatalf("TOML does not parse: %v\n%s", err, text)
	}
	return m
}

func codexServers(t *testing.T, args []string) map[string]any {
	t.Helper()
	if len(args)%2 != 0 {
		t.Fatalf("args not in pairs: %q", args)
	}
	all := map[string]any{}
	for i := 0; i < len(args); i += 2 {
		if args[i] != "-c" || !strings.HasPrefix(args[i+1], "mcp_servers.") {
			t.Fatalf("not a -c mcp_servers pair: %q %q", args[i], args[i+1])
		}
		m := decodeTOML(t, args[i+1])
		for k, v := range m["mcp_servers"].(map[string]any) {
			all[k] = v
		}
	}
	return all
}

func museServers(t *testing.T, args []string) map[string]any {
	t.Helper()
	all := map[string]any{}
	for i := 0; i < len(args); i += 2 {
		if args[i] != "-c" || !strings.HasPrefix(args[i+1], "mcpServers.") {
			t.Fatalf("not a -c mcpServers pair: %q %q", args[i], args[i+1])
		}
		name, body, ok := strings.Cut(strings.TrimPrefix(args[i+1], "mcpServers."), "=")
		if !ok {
			t.Fatalf("no = in %q", args[i+1])
		}
		var v map[string]any
		if err := json.Unmarshal([]byte(body), &v); err != nil {
			t.Fatalf("JSON does not parse: %v\n%s", err, body)
		}
		all[name] = v
	}
	return all
}

func skippedNames(h MCPHandoff) []string {
	var out []string
	for _, s := range h.Skipped {
		out = append(out, s.Name)
	}
	return out
}

func TestMCPHandoffEveryProgram(t *testing.T) {
	stdioCodex := map[string]any{"command": progArbor, "args": launchWant("stdio"), "env_vars": []any{"ARG_VAR", "HOME_VAR"}, "tool_timeout_sec": int64(30)}
	cases := []struct {
		program string
		handed  []string
		skipped []string
		parsed  func(t *testing.T, h MCPHandoff) map[string]any
		want    map[string]any
	}{
		{
			program: MCPCodex,
			handed:  []string{"bearer", "envhdr", "stdio"},
			skipped: []string{"sse", "written"},
			parsed:  func(t *testing.T, h MCPHandoff) map[string]any { return codexServers(t, h.Args) },
			want: map[string]any{
				"stdio":  stdioCodex,
				"envhdr": map[string]any{"url": "https://mcp.example.com/mcp", "env_http_headers": map[string]any{"X-Tenant": "TENANT"}},
				"bearer": map[string]any{"url": "https://mcp.example.com/mcp", "bearer_token_env_var": "GH_TOKEN"},
			},
		},
		{
			program: MCPOpenCode,
			handed:  []string{"bearer", "envhdr", "sse", "stdio"},
			skipped: []string{"written"},
			parsed: func(t *testing.T, h MCPHandoff) map[string]any {
				var m map[string]any
				if err := json.Unmarshal(h.OpenCode, &m); err != nil {
					t.Fatalf("OpenCode JSON does not parse: %v", err)
				}
				return m
			},
			want: map[string]any{
				"stdio":  map[string]any{"type": "local", "command": append([]any{progArbor}, launchWant("stdio")...), "enabled": true},
				"envhdr": map[string]any{"type": "remote", "url": "https://mcp.example.com/mcp", "enabled": true, "headers": map[string]any{"X-Tenant": "{env:TENANT}"}},
				"bearer": map[string]any{"type": "remote", "url": "https://mcp.example.com/mcp", "enabled": true, "headers": map[string]any{"Authorization": "Bearer {env:GH_TOKEN}"}},
				"sse":    map[string]any{"type": "remote", "url": "https://mcp.example.com/sse", "enabled": true},
			},
		},
		{
			program: MCPMuse,
			handed:  []string{"envhdr", "sse", "stdio"},
			skipped: []string{"bearer", "written"},
			parsed:  func(t *testing.T, h MCPHandoff) map[string]any { return museServers(t, h.Args) },
			want: map[string]any{
				"stdio":  map[string]any{"command": progArbor, "args": launchWant("stdio"), "timeout": float64(30000)},
				"envhdr": map[string]any{"type": "http", "url": "https://mcp.example.com/mcp", "headers": map[string]any{"X-Tenant": "${TENANT}"}},
				"sse":    map[string]any{"type": "sse", "url": "https://mcp.example.com/sse"},
			},
		},
	}
	for _, c := range cases {
		t.Run(c.program, func(t *testing.T) {
			h, err := MCPHandoffFor(c.program, progAll(t), progArbor, progHome, progPrint)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(h.Handed, c.handed) {
				t.Errorf("handed %q, want %q", h.Handed, c.handed)
			}
			if !reflect.DeepEqual(skippedNames(h), c.skipped) {
				t.Errorf("skipped %q, want %q", skippedNames(h), c.skipped)
			}
			for _, s := range h.Skipped {
				if strings.TrimSpace(s.Reason) == "" {
					t.Errorf("%s skipped with no reason", s.Name)
				}
				if s.Name == "written" && !strings.Contains(s.Reason, "write it as ${VAR}") {
					t.Errorf("written header's reason %q does not say how to write it", s.Reason)
				}
			}
			out := strings.Join(h.Args, " ") + string(h.OpenCode) + string(h.ClaudeJSON)
			all := out
			for _, s := range append(h.Skipped, h.Dropped...) {
				all += s.Reason
			}
			for _, banned := range []string{progSecret, "npx", "API_KEY", "--token", "-y"} {
				if strings.Contains(all, banned) {
					t.Errorf("output holds %q:\n%s", banned, all)
				}
			}
			got := c.parsed(t, h)
			if !reflect.DeepEqual(got, c.want) {
				gj, _ := json.MarshalIndent(got, "", " ")
				wj, _ := json.MarshalIndent(c.want, "", " ")
				t.Errorf("parsed back:\n%s\nwant:\n%s", gj, wj)
			}
		})
	}
}

func TestMCPHandoffClaudeUnchanged(t *testing.T) {
	servers := progAll(t)
	h, err := MCPHandoffFor(MCPClaude, servers, progArbor, progHome, progPrint)
	if err != nil {
		t.Fatal(err)
	}
	name, data, ok := mcpContent(servers)
	if !ok || h.ClaudeFile != name || string(h.ClaudeJSON) != string(data) {
		t.Fatalf("Claude's form changed: %s %s, want %s %s", h.ClaudeFile, h.ClaudeJSON, name, data)
	}
	if len(h.Handed) != len(servers) || len(h.Skipped) != 0 || h.Args != nil || h.OpenCode != nil || h.AddLines != nil {
		t.Errorf("Claude got more than its file: %+v", h)
	}
}

func TestMCPHandoffHeaderForms(t *testing.T) {
	cases := []struct {
		header, value string
		handed        map[string]bool
	}{
		{"Authorization", "${TOK}", map[string]bool{MCPCodex: true, MCPOpenCode: true, MCPGrok: true, MCPMuse: true}},
		{"X-Key", "Bearer ${TOK}", map[string]bool{MCPOpenCode: true, MCPGrok: true}},
		{"Authorization", "Bearer ${TOK:-x}", map[string]bool{}},
		{"Authorization", "Token ${TOK}", map[string]bool{}},
		{"Accept", "application/json", map[string]bool{}},
		{"Authorization", "bearer ${TOK}", map[string]bool{}},
	}
	for _, c := range cases {
		hdr, _ := json.Marshal(map[string]string{c.header: c.value})
		s := progServer(t, "srv", `{"type":"http","url":"https://x.example/mcp","headers":`+string(hdr)+`}`)
		for _, p := range []string{MCPCodex, MCPOpenCode, MCPGrok, MCPMuse, MCPAntigravity} {
			h, err := MCPHandoffFor(p, []MCPServer{s}, progArbor, progHome, progPrint)
			if err != nil {
				t.Fatal(err)
			}
			if got := len(h.Handed)+len(h.AddLines) == 1; got != c.handed[p] {
				t.Errorf("%s %s: %q handed %v, want %v (%+v)", p, c.header, c.value, got, c.handed[p], h.Skipped)
			}
		}
	}
}

func TestMCPHandoffOtherSkips(t *testing.T) {
	cases := []struct {
		name, def string
		program   string
		reason    string
	}{
		{"helper", `{"type":"http","url":"https://x.example/mcp","headersHelper":"/bin/print-headers"}`, MCPCodex, "Codex has a headers helper of its own"},
		{"helper", `{"type":"http","url":"https://x.example/mcp","headersHelper":"/bin/print-headers"}`, MCPOpenCode, "OpenCode has no way"},
		{"helper", `{"type":"http","url":"https://x.example/mcp","headersHelper":"/bin/print-headers"}`, MCPMuse, "Muse"},
		{"helper", `{"type":"http","url":"https://x.example/mcp","headersHelper":"/bin/print-headers"}`, MCPGrok, "add the server in Grok yourself"},
		{"helper", `{"type":"http","url":"https://x.example/mcp","headersHelper":"/bin/print-headers"}`, MCPAntigravity, "add the server in Antigravity yourself"},
		{"addr", `{"type":"http","url":"https://x.example/mcp?key=${KEY}"}`, MCPOpenCode, "address"},
		{"9lives", `{"command":"srv"}`, MCPGrok, "starts with a letter"},
	}
	for _, c := range cases {
		h, err := MCPHandoffFor(c.program, []MCPServer{progServer(t, c.name, c.def)}, progArbor, progHome, progPrint)
		if err != nil {
			t.Fatal(err)
		}
		if len(h.Skipped) != 1 || !strings.Contains(h.Skipped[0].Reason, c.reason) {
			t.Errorf("%s for %s: skipped %+v, want a reason naming %q", c.name, c.program, h.Skipped, c.reason)
		}
		if strings.Contains(h.Skipped[0].Reason, "/bin/print-headers") {
			t.Errorf("reason holds the helper command: %q", h.Skipped[0].Reason)
		}
	}
}

func shellWords(t *testing.T, line string) []string {
	t.Helper()
	out, err := exec.Command("/bin/sh", "-c", "set -- "+line+"; for a; do printf '%s\\0' \"$a\"; done").Output()
	if err != nil {
		t.Fatalf("sh can't read %s: %v", line, err)
	}
	return strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
}

func addLineWords(t *testing.T, h MCPHandoff) map[string][]string {
	t.Helper()
	out := map[string][]string{}
	for _, l := range h.AddLines {
		out[l.Name] = shellWords(t, l.Line)
	}
	return out
}

func TestMCPHandoffAddLines(t *testing.T) {
	named := func(name string) []string {
		return []string{progArbor, "mcp", "run", "--home", progHome, "--name", name}
	}
	cases := []struct {
		program string
		skipped []string
		want    map[string][]string
	}{
		{
			program: MCPGrok,
			skipped: []string{"written"},
			want: map[string][]string{
				"stdio":  append([]string{"grok", "mcp", "add", "stdio", "--"}, named("stdio")...),
				"envhdr": {"grok", "mcp", "add", "--transport", "http", "--header", "X-Tenant: ${TENANT}", "envhdr", "https://mcp.example.com/mcp"},
				"bearer": {"grok", "mcp", "add", "--transport", "http", "--header", "Authorization: Bearer ${GH_TOKEN}", "bearer", "https://mcp.example.com/mcp"},
				"sse":    {"grok", "mcp", "add", "--transport", "sse", "sse", "https://mcp.example.com/sse"},
			},
		},
		{
			program: MCPAntigravity,
			skipped: []string{"bearer", "envhdr", "sse", "written"},
			want: map[string][]string{
				"stdio": append([]string{"agy", "mcp", "add", "stdio", "--"}, named("stdio")...),
			},
		},
	}
	for _, c := range cases {
		t.Run(c.program, func(t *testing.T) {
			h, err := MCPHandoffFor(c.program, progAll(t), progArbor, progHome, "")
			if err != nil {
				t.Fatal(err)
			}
			if h.Handed != nil || h.Args != nil || h.OpenCode != nil || h.ClaudeJSON != nil {
				t.Errorf("%s was handed something: %+v", c.program, h)
			}
			if !reflect.DeepEqual(skippedNames(h), c.skipped) {
				t.Errorf("skipped %q, want %q", skippedNames(h), c.skipped)
			}
			all := ""
			for _, l := range h.AddLines {
				all += l.Line
			}
			for _, s := range append(h.Skipped, h.Dropped...) {
				if strings.TrimSpace(s.Reason) == "" {
					t.Errorf("%s with no reason", s.Name)
				}
				all += s.Reason
			}
			for _, banned := range []string{progSecret, "npx", "API_KEY", "--token", "-y"} {
				if strings.Contains(all, banned) {
					t.Errorf("output holds %q:\n%s", banned, all)
				}
			}
			if got := addLineWords(t, h); !reflect.DeepEqual(got, c.want) {
				t.Errorf("lines read back as\n%q\nwant\n%q", got, c.want)
			}
		})
	}
}

func TestMCPHandoffOddHome(t *testing.T) {
	home := "/srv/o'brien/My \"Arbor\" \\ home/$HOME `x`"
	s := progServer(t, "srv", `{"command":"x"}`)
	for _, p := range []string{MCPGrok, MCPAntigravity} {
		h, err := MCPHandoffFor(p, []MCPServer{s}, progArbor, home, "")
		if err != nil {
			t.Fatal(err)
		}
		words := addLineWords(t, h)["srv"]
		want := []string{p, "mcp", "add", "srv", "--", progArbor, "mcp", "run", "--home", home, "--name", "srv"}
		if p == MCPAntigravity {
			want[0] = "agy"
		}
		if !reflect.DeepEqual(words, want) {
			t.Errorf("%s line %s read back as %q, want %q", p, h.AddLines[0].Line, words, want)
		}
	}
	h, err := MCPHandoffFor(MCPCodex, []MCPServer{s}, progArbor, home, progPrint)
	if err != nil {
		t.Fatal(err)
	}
	args := codexServers(t, h.Args)["srv"].(map[string]any)["args"]
	if want := []any{"mcp", "run", "--home", home, progPrint, "srv"}; !reflect.DeepEqual(args, want) {
		t.Errorf("codex args read back %q, want %q", args, want)
	}
}

func TestMCPHandoffDropped(t *testing.T) {
	s := progServer(t, "remote", `{"type":"http","url":"https://x.example/mcp","oauth":{"clientId":"abc"},"alwaysLoad":true,"timeout":5000}`)
	h, err := MCPHandoffFor(MCPOpenCode, []MCPServer{s}, progArbor, progHome, progPrint)
	if err != nil {
		t.Fatal(err)
	}
	if len(h.Handed) != 1 || len(h.Dropped) != 3 {
		t.Fatalf("handed %q dropped %+v, want it handed with oauth, alwaysLoad and timeout named", h.Handed, h.Dropped)
	}
	if strings.Contains(string(h.OpenCode), "abc") || strings.Contains(string(h.OpenCode), "5000") {
		t.Errorf("dropped settings reached OpenCode: %s", h.OpenCode)
	}
}

func TestMCPHandoffOddText(t *testing.T) {
	odd := "/Apps/My \"Arbor\"\\bin\t/arbor"
	s := progServer(t, "srv", `{"command":"x"}`)
	h, err := MCPHandoffFor(MCPCodex, []MCPServer{s}, odd, progHome, progPrint)
	if err != nil {
		t.Fatal(err)
	}
	if got := codexServers(t, h.Args)["srv"].(map[string]any)["command"]; got != odd {
		t.Errorf("command read back %q, want %q", got, odd)
	}
	h, err = MCPHandoffFor(MCPGrok, []MCPServer{s}, odd, progHome, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := addLineWords(t, h)["srv"][5]; got != odd {
		t.Errorf("grok command read back %q, want %q", got, odd)
	}
}

func TestMCPHandoffRefusals(t *testing.T) {
	s := []MCPServer{progServer(t, "srv", `{"command":"x"}`)}
	if _, err := MCPHandoffFor("cursor", s, progArbor, progHome, progPrint); err == nil {
		t.Error("an unknown program was taken")
	}
	if _, err := MCPHandoffFor(MCPCodex, s, "arbor", progHome, progPrint); err == nil {
		t.Error("a relative arbor path was taken")
	}
	if _, err := MCPHandoffFor(MCPCodex, s, progArbor, "arbor-home", progPrint); err == nil {
		t.Error("a relative home was taken")
	}
	if _, err := MCPHandoffFor(MCPCodex, s, progArbor, progHome, "none"); err == nil {
		t.Error("a fingerprint of the wrong form was taken")
	}
	h, err := MCPHandoffFor(MCPOpenCode, nil, "", "", "")
	if err != nil || string(h.OpenCode) != "{}" || h.Handed != nil {
		t.Errorf("an empty list for OpenCode: %+v %v, want an empty mcp object", h, err)
	}
}
