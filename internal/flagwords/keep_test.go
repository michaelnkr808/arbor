package flagwords

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestAFlagWhoseMeaningIsKnownIsKeptWhole(t *testing.T) {
	for _, text := range []string{
		"--disallowedTools 'Bash(rm -rf *)' 'Read(.env)' --chrome",
		"--disallowedTools 'Read(./secrets/**)' 'Read(**/*.key)' 'Read(//etc/passwd)' 'Bash(cat token.txt)' 'Bash(printenv SECRET_KEY)'",
		"--disallowed-tools 'Bash(rm:*),Bash(git push:*),WebFetch'",
		"--allowedTools 'Read(src/**)' 'Bash(npm run test:unit)' 'Bash(git log --oneline:*)' 'Bash(terraform plan)' 'Bash(gcloud *)' Skill",
		"--allowedTools 'Bash(git *) Edit Read'",
		"--allowedTools Bash,Read 'WebFetch(domain:docs.example.com)' 'Skill(commit)'",
		"--allowedTools 'Bash(sk-learn train:*)' mcp__context7__resolve_library_id_2_for_docs 'mcp__github__*'",
		"--allowedTools 'Bash(login --token:*)' 'Bash(MAX_TOKENS=1000 run:*)' 'Bash(mysql -p:*)' 'Bash(docker run -u 1000:1000 *)'",
		"--tools Bash,Edit,Skill",
		"--tools default",
		"--add-dir skills sk-learn /data '/my files' ../other ./tokens --ide",
		"--add-dir kill-server --debug 'hooks;'",
		"--mcp-config a.json /etc/b.json --strict-mcp-config",
		"--mcp-config=/a/3f2a9c1b7d4e5f60718293a4b5c6d7e8/mcp.json",
		"--plugin-dir ~/plugins --debug-file /tmp/x.log --plugin-url https://x.dev/p.zip",
		"--debug '!1p,!file' --betas context-1m-2026-08-07 --fallback-model us.anthropic.claude-sonnet-5-20261001-v1:0",
		"--fallback-model 'opus[1m]' --max-budget-usd 5.50 --verbose --new-switch --other=true --path=/x --count=3",
		"EMPTY= A=1 B=true C=false D=5.5 --ide",
		"HERE=./x HOME_OF=~/work DATA=/srv/data --ide",
		"USE_API_KEY=true SSH_KEY_PATH=/home/o/id CLAUDE_CODE_MAX_OUTPUT_TOKENS=1000 --ide",
		"CLAUDE_CODE_EXPERIMENTAL_CODE_MODE=0 ANTHROPIC_MODEL=opus NODE_ENV=test",
	} {
		if kept, dropped := Keep(text); kept != text || dropped != "" {
			t.Errorf("%s: kept %q, dropped %q", text, kept, dropped)
		}
	}
}

func TestTheOnlySettingsWhoseWordIsKept(t *testing.T) {
	kept := map[string]string{
		"AWS_PROFILE": "dev", "AWS_REGION": "eu-west-1", "AWS_DEFAULT_REGION": "us-east-1", "CLOUD_ML_REGION": "us-east5",
		"NODE_ENV": "production", "RAILS_ENV": "test", "LOG_LEVEL": "debug", "TZ": "Europe/Oslo", "LANG": "en_US.UTF-8", "LC_ALL": "C", "TERM": "xterm-256color",
		"ANTHROPIC_MODEL": "us.anthropic.claude-sonnet-5-20261001-v1:0", "ANTHROPIC_SMALL_FAST_MODEL": "haiku", "ANTHROPIC_DEFAULT_OPUS_MODEL": "opus",
		"ANTHROPIC_DEFAULT_SONNET_MODEL": "sonnet", "ANTHROPIC_DEFAULT_HAIKU_MODEL": "haiku", "CLAUDE_CODE_SUBAGENT_MODEL": "sonnet",
		"PYTHONPATH": "src:lib", "NODE_PATH": "lib", "ANTHROPIC_BASE_URL": "http://localhost:8080", "NODE_OPTIONS": "--max-old-space-size=4096", "GOOGLE_APPLICATION_CREDENTIALS": "/home/o/k.json",
		"HTTP_PROXY": "http://localhost:3128", "HTTPS_PROXY": "proxy.x.dev:3128", "NO_PROXY": "localhost,127.0.0.1,.x.dev,10.0.0.0/8", "DEBUG": "app:*,-express:*",
	}
	for name, v := range kept {
		if got, dropped := Keep(name + "=" + v); got != name+"="+v || dropped != "" {
			t.Errorf("%s=%s: kept %q, dropped %q", name, v, got, dropped)
		}
	}
	for name := range settings {
		if kept[name] == "" {
			t.Errorf("%s is kept and not in this list", name)
		}
	}
	for _, word := range []string{
		"MINE=hunter2", "KEYBOARD=us", "BASIC_AUTH=me:hunter2", "NPM_AUTH=dXNlcjpwYXNz", "GH_AUTH=abc123", "DB_PW=hunter2", "DB_PWD=1234", "DB_PASS=1234", "MY_CRED=abc",
		"'ANTHROPIC_CUSTOM_HEADERS=X-Auth: hunter2'", "SLACK_WEBHOOK=https://hooks.slack.com/services/T0/B0/abc", "SLACK_WEBHOOK=/services/abc", "COOKIE=a1", "SESSION=99", "SENTRY_DSN=https://abc@o1.x.dev/2",
		"REPO=https://abc123def@git.x.dev/r", "ANTHROPIC_BASE_URL=https://abc123def@x.dev", "ANTHROPIC_BASE_URL=https://x.dev/v1?k=abc", "ANTHROPIC_BASE_URL=https://hooks.x.dev/abc",
		"AWS_PROFILE=me:hunter2", "AWS_PROFILE=ghp_abcdef123456", "NODE_OPTIONS=--require=hunter2", "WHO=me:hunter2", "WHERE=/me:hunter2", "URL=http://localhost:8080", "WORD=dev",
	} {
		name, _, _ := strings.Cut(strings.Trim(word, "'"), "=")
		if got, dropped := Keep(word + " --ide"); got != "--ide" || dropped != name {
			t.Errorf("%s: kept %q, dropped %q", word, got, dropped)
		}
		if shown := Shown(word + " --ide"); shown != name+" (not shown) --ide" {
			t.Errorf("%s is shown as %q", word, shown)
		}
	}
}

func TestAValueThatMayHoldASecretIsNotKept(t *testing.T) {
	for text, want := range map[string][2]string{
		"--mcp-config '{\"mcpServers\":{}}' --chrome":                         {"--chrome", "--mcp-config"},
		"--mcp-config=/a.json --mcp-config '{\"a\":1}'":                       {"--mcp-config=/a.json", "--mcp-config"},
		"--mcp-config https://x.dev/mcp?key=abc --chrome":                     {"--chrome", "--mcp-config"},
		"--agents '{\"a\":{\"prompt\":\"x\"}}' --json-schema '{}' --brief":    {"--brief", "--agents --json-schema"},
		"--plugin-url https://x.dev/p.zip?token=abc":                          {"", "--plugin-url"},
		"--plugin-url https://me:pw@x.dev/p.zip":                              {"", "--plugin-url"},
		"--debug ghp_abcdefghijklmnopqrst1234":                                {"", "--debug"},
		"--debug 'fix the login page' --chrome":                               {"--chrome", "--debug"},
		"--allowedTools Bash 'fix the login page' --chrome":                   {"--chrome", "--allowedTools"},
		"--allowedTools 'Bash(mysql -phunter2)' --chrome":                     {"--chrome", "--allowedTools"},
		"--allowedTools 'Bash(curl -u me:hunter2 *)' --chrome":                {"--chrome", "--allowedTools"},
		"--allowedTools 'Bash(login --token hunter2)' --chrome":               {"--chrome", "--allowedTools"},
		"--allowedTools 'Bash(API_KEY=hunter2 run:*)' --chrome":               {"--chrome", "--allowedTools"},
		"--allowedTools 'Bash(run --db-password=hunter2:*)' --chrome":         {"--chrome", "--allowedTools"},
		"--allowedTools 'Bash(curl -H \"Authorization: Bearer abcdef\" *)'":   {"", "--allowedTools"},
		"--allowedTools 'Bash(curl -H \"x-api-key: hunter2\" *)'":             {"", "--allowedTools"},
		"--allowedTools 'Bash(curl -d {\"password\":\"hunter2\"} *)'":         {"", "--allowedTools"},
		"--disallowedTools 'Bash(use sk-ant-api03-abcdef)' --ide":             {"--ide", "--disallowedTools"},
		"--disallowedTools 'Bash(use sk-abc123def)' 'Read(.env)' --ide":       {"--ide", "--disallowedTools"},
		"--disallowedTools 'Bash(use AKIAIOSFODNN7EXAMPLE)' --ide":            {"--ide", "--disallowedTools"},
		"--disallowedTools 'Bash(use wJalrXUtnFEMIK7MDENGbPxRfiCY)' --ide":    {"--ide", "--disallowedTools"},
		"--frobnicate=hunter2 --other=true":                                   {"--other=true", "--frobnicate"},
		"DB=postgres://u:p@h/x HOOK=ghp_abcdef123456 --ide":                   {"--ide", "DB HOOK"},
		"CONF='{\"a\":\"hunter2\"}' MYAPP_PASS=hunter2 AWS_PROFILE=dev --ide": {"AWS_PROFILE=dev --ide", "CONF MYAPP_PASS"},
		"'HEADERS=x-api-key: hunter2' 'ARGS=--token hunter2 run' --ide":       {"--ide", "HEADERS ARGS"},
		"-dhunter2 --chrome":                                                       {"--chrome", "-d"},
		"--chrome '--- Be bold' --ide":                                             {"--chrome", Unread},
		"--allowedTools 'Bash(GH_AUTH=abc123 gh *)' --ide":                         {"--ide", "--allowedTools"},
		"--allowedTools 'Bash(curl -H \"X-Custom: hunter2\" *)' --ide":             {"--ide", "--allowedTools"},
		"--allowedTools 'Bash(git clone https://abc123def@git.x.dev/r)' --ide":     {"--ide", "--allowedTools"},
		"--allowedTools 'Bash(curl https://hooks.slack.com/services/T/B/c)' --ide": {"--ide", "--allowedTools"},
		"--allowedTools 'Bash(curl https://x.dev/a?k=abc)' --ide":                  {"--ide", "--allowedTools"},
		"--allowedTools 'Bash(run --auth hunter2)' --ide":                          {"--ide", "--allowedTools"},
		"--plugin-url https://abc123def@x.dev/p.zip --ide":                         {"--ide", "--plugin-url"},
		"--debug me:hunter2 --ide":                                                 {"--ide", "--debug"},
		"--db-pass=1234 --auth=test --ide":                                         {"--ide", "--db-pass --auth"},
		"API_KEY=12345678 DB_PASSWORD=test --ide":                                  {"--ide", "API_KEY DB_PASSWORD"},
		"--allowedTools 'Bash(curl -H x-api-key:hunter2 *)' --ide":                 {"--ide", "--allowedTools"},
		"'{\"k\":\"hunter2=\"}' --chrome":                                          {"", Unread},
		"--chrome 'not closed":                                                     {"", Unread},
	} {
		if kept, dropped := Keep(text); kept != want[0] || dropped != want[1] {
			t.Errorf("%s: kept %q, dropped %q, want %q", text, kept, dropped, want)
		}
	}
}

func TestOnlyALostFlagThatCanLimitTheAgentCounts(t *testing.T) {
	for lost, want := range map[string]bool{
		"": false, "--debug": false, "--model --add-dir": false,
		"--append-system-prompt": true, "--append-system-prompt-file": true, "--system-prompt": true, "--system-prompt-file": true,
		"--disallowedTools": true, "--debug --tools": true, "--permission-mode": true, "--settings": true, "--mcp-config": true, "MINE": true, "--frobnicate": true, Unread: true,
	} {
		if got := Limits(lost); got != want {
			t.Errorf("%q: %v", lost, got)
		}
	}
}

func TestWhatIsShownNamesAFlagAndNotItsValue(t *testing.T) {
	if got := Shown("API_TOKEN=hunter2 --mcp-config '{\"k\":\"hunter2\"}' --add-dir /data"); got != "API_TOKEN (not shown) --mcp-config (not shown) --add-dir /data" {
		t.Error(got)
	}
}

func TestARecordIsCleanedAndKeepsItsOtherFields(t *testing.T) {
	out := KeepIn(json.RawMessage("{\"id\":\"1.1\",\"new\":[1],\"agent_flags\":\"--agents '{\\\"p\\\":\\\"hunter2\\\"}' --ide\",\"launch_lost\":\"--settings\"}"), "agent_flags", "launch_lost")
	if s := string(out); strings.Contains(s, "hunter2") || !strings.Contains(s, "\"new\":[1]") || !strings.Contains(s, "\"agent_flags\":\"--ide\"") || !strings.Contains(s, "\"--settings --agents\"") {
		t.Error(s)
	}
}
