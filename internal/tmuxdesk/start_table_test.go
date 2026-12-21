package tmuxdesk

import (
	"slices"
	"strings"
	"testing"
)

func startPinCases() []struct {
	name string
	o    StartOptions
} {
	fork := func() *ForkOptions { return &ForkOptions{From: "parent-1", Instruction: "carry on;"} }
	env := map[string]string{"ARBOR_LEAD": "/p/lead.md", "ARBOR_A": "1"}
	return []struct {
		name string
		o    StartOptions
	}{
		{"claude plain", StartOptions{Dir: "/work/proj"}},
		{"claude named program", StartOptions{Program: ProgramClaude, Dir: "/work/proj"}},
		{"claude model", StartOptions{Dir: "/work/proj", Model: "sonnet"}},
		{"claude permission", StartOptions{Dir: "/work/proj", Permission: "acceptEdits"}},
		{"claude skip", StartOptions{Dir: "/work/proj", SkipPermissions: true}},
		{"claude prompt", StartOptions{Dir: "/work/proj", PromptFile: "/p/role.md"}},
		{"claude args", StartOptions{Dir: "/work/proj", Args: []string{"--effort", "high", "--verbose", "--add-dir", "/x y"}}},
		{"claude name as session", StartOptions{Dir: "/work/proj", NameAsSession: true, Args: []string{"--verbose"}}},
		{"claude extra flags", StartOptions{Dir: "/work/proj", ExtraFlags: []string{"--chrome", "--add-dir", "/a;"}}},
		{"claude everything", StartOptions{Dir: "/work/proj", Model: "opus", Permission: "plan", SkipPermissions: true, PromptFile: "/p/role.md", Args: []string{"--effort", "max"}, ExtraFlags: []string{"--verbose"}, ExtraEnv: env, NameAsSession: true}},
		{"claude resume", StartOptions{Dir: "/work/proj", Resume: "sess-1", Model: "haiku", PromptFile: "/p/role.md"}},
		{"claude session id", StartOptions{Dir: "/work/proj", SessionID: "0b1c2d3e-0000-4000-8000-000000000001", ExtraFlags: []string{"--verbose"}}},
		{"claude fork", StartOptions{Dir: "/work/proj", Model: "haiku", Fork: fork()}},
		{"claude extra env", StartOptions{Dir: "/work/proj", ExtraEnv: env}},
		{"claude unset", StartOptions{Dir: "/work/proj", Resume: "s", unset: []string{"SERVER_ONLY_X", "CLAUDECODE"}}},
		{"codex plain", StartOptions{Program: ProgramCodex, Dir: "/work/proj"}},
		{"codex model", StartOptions{Program: ProgramCodex, Dir: "/work/proj", Model: "gpt-5"}},
		{"codex effort", StartOptions{Program: ProgramCodex, Dir: "/work/proj", Effort: "high"}},
		{"codex sandbox", StartOptions{Program: ProgramCodex, Dir: "/work/proj", Sandbox: "read-only"}},
		{"codex skip", StartOptions{Program: ProgramCodex, Dir: "/work/proj", SkipPermissions: true}},
		{"codex everything", StartOptions{Program: ProgramCodex, Dir: "/work/proj", Model: "m1", Effort: "low", Sandbox: "danger-full-access", SkipPermissions: true, ExtraEnv: env}},
		{"codex resume", StartOptions{Program: ProgramCodex, Dir: "/work/proj", Resume: "thread-1", Model: "m1", Effort: "medium"}},
		{"codex fork", StartOptions{Program: ProgramCodex, Dir: "/work/proj", Model: "m1", Sandbox: "workspace-write", Fork: fork()}},
		{"codex config file ignored", StartOptions{Program: ProgramCodex, Dir: "/work/proj", openCodeConfig: "/h/x.json"}},
		{"opencode plain", StartOptions{Program: ProgramOpenCode, Dir: "/work/proj"}},
		{"opencode model", StartOptions{Program: ProgramOpenCode, Dir: "/work/proj", Model: "opencode/big-pickle", openCodeConfig: "/h/oc.json", ExtraEnv: env}},
		{"grok plain", StartOptions{Program: "grok", Dir: "/work/proj"}},
		{"grok skip prompt", StartOptions{Program: "grok", Dir: "/work/proj", SkipPermissions: true, Args: []string{"do the thing;"}}},
		{"grok prompt env", StartOptions{Program: "grok", Dir: "/work/proj", Args: []string{"hello"}, ExtraEnv: env}},
		{"agy plain", StartOptions{Program: "agy", Dir: "/work/proj"}},
		{"agy skip prompt", StartOptions{Program: "agy", Dir: "/work/proj", SkipPermissions: true, Args: []string{"brief text"}}},
		{"muse plain", StartOptions{Program: "muse", Dir: "/work/proj"}},
		{"muse skip prompt", StartOptions{Program: "muse", Dir: "/work/proj", SkipPermissions: true, Args: []string{"go"}}},
		{"claude env words", StartOptions{Dir: "/work/proj", ExtraFlags: []string{"FOO=1", "CLAUDE_CONFIG_DIR=/other", "--verbose"}}},
		{"claude env words resume", StartOptions{Dir: "/work/proj", NameAsSession: true, Resume: "s2", ExtraFlags: []string{"BAR=x y;"}}},
		{"codex env words", StartOptions{Program: ProgramCodex, Dir: "/work/proj", ExtraFlags: []string{"FOO=1"}}},
		{"opencode env words", StartOptions{Program: ProgramOpenCode, Dir: "/work/proj", ExtraFlags: []string{"FOO=1"}}},
		{"grok env words", StartOptions{Program: "grok", Dir: "/work/proj", Args: []string{"hi"}, ExtraFlags: []string{"FOO=1"}}},
		{"agy env words", StartOptions{Program: "agy", Dir: "/work/proj", ExtraFlags: []string{"FOO=1"}}},
		{"muse env words", StartOptions{Program: "muse", Dir: "/work/proj", ExtraFlags: []string{"FOO=1"}}},
	}
}

type startPin struct {
	configDir, name string
	e, env, tail    []string
}

func startPins() []startPin {
	return []startPin{
		{"", "agy env words", nil, []string{"-u", "AGY_ADC_AUTH", "-u", "GOOGLE_APPLICATION_CREDENTIALS", "-u", "GOOGLE_CLOUD_PROJECT", "-u", "GOOGLE_GEMINI_BASE_URL", "-u", "GOOGLE_GENAI_USE_VERTEXAI", "-u", "GOOGLE_GENAI_USE_ENTERPRISE", "FOO=1"}, nil},
		{"/abs/cfg", "agy env words", nil, []string{"-u", "AGY_ADC_AUTH", "-u", "GOOGLE_APPLICATION_CREDENTIALS", "-u", "GOOGLE_CLOUD_PROJECT", "-u", "GOOGLE_GEMINI_BASE_URL", "-u", "GOOGLE_GENAI_USE_VERTEXAI", "-u", "GOOGLE_GENAI_USE_ENTERPRISE", "FOO=1"}, nil},
		{"~", "agy env words", nil, []string{"-u", "AGY_ADC_AUTH", "-u", "GOOGLE_APPLICATION_CREDENTIALS", "-u", "GOOGLE_CLOUD_PROJECT", "-u", "GOOGLE_GEMINI_BASE_URL", "-u", "GOOGLE_GENAI_USE_VERTEXAI", "-u", "GOOGLE_GENAI_USE_ENTERPRISE", "FOO=1"}, nil},
		{"~/cfg", "agy env words", nil, []string{"-u", "AGY_ADC_AUTH", "-u", "GOOGLE_APPLICATION_CREDENTIALS", "-u", "GOOGLE_CLOUD_PROJECT", "-u", "GOOGLE_GEMINI_BASE_URL", "-u", "GOOGLE_GENAI_USE_VERTEXAI", "-u", "GOOGLE_GENAI_USE_ENTERPRISE", "FOO=1"}, nil},
		{"rel/cfg", "agy env words", nil, []string{"-u", "AGY_ADC_AUTH", "-u", "GOOGLE_APPLICATION_CREDENTIALS", "-u", "GOOGLE_CLOUD_PROJECT", "-u", "GOOGLE_GEMINI_BASE_URL", "-u", "GOOGLE_GENAI_USE_VERTEXAI", "-u", "GOOGLE_GENAI_USE_ENTERPRISE", "FOO=1"}, nil},
		{"", "agy plain", nil, []string{"-u", "AGY_ADC_AUTH", "-u", "GOOGLE_APPLICATION_CREDENTIALS", "-u", "GOOGLE_CLOUD_PROJECT", "-u", "GOOGLE_GEMINI_BASE_URL", "-u", "GOOGLE_GENAI_USE_VERTEXAI", "-u", "GOOGLE_GENAI_USE_ENTERPRISE"}, nil},
		{"/abs/cfg", "agy plain", nil, []string{"-u", "AGY_ADC_AUTH", "-u", "GOOGLE_APPLICATION_CREDENTIALS", "-u", "GOOGLE_CLOUD_PROJECT", "-u", "GOOGLE_GEMINI_BASE_URL", "-u", "GOOGLE_GENAI_USE_VERTEXAI", "-u", "GOOGLE_GENAI_USE_ENTERPRISE"}, nil},
		{"~", "agy plain", nil, []string{"-u", "AGY_ADC_AUTH", "-u", "GOOGLE_APPLICATION_CREDENTIALS", "-u", "GOOGLE_CLOUD_PROJECT", "-u", "GOOGLE_GEMINI_BASE_URL", "-u", "GOOGLE_GENAI_USE_VERTEXAI", "-u", "GOOGLE_GENAI_USE_ENTERPRISE"}, nil},
		{"~/cfg", "agy plain", nil, []string{"-u", "AGY_ADC_AUTH", "-u", "GOOGLE_APPLICATION_CREDENTIALS", "-u", "GOOGLE_CLOUD_PROJECT", "-u", "GOOGLE_GEMINI_BASE_URL", "-u", "GOOGLE_GENAI_USE_VERTEXAI", "-u", "GOOGLE_GENAI_USE_ENTERPRISE"}, nil},
		{"rel/cfg", "agy plain", nil, []string{"-u", "AGY_ADC_AUTH", "-u", "GOOGLE_APPLICATION_CREDENTIALS", "-u", "GOOGLE_CLOUD_PROJECT", "-u", "GOOGLE_GEMINI_BASE_URL", "-u", "GOOGLE_GENAI_USE_VERTEXAI", "-u", "GOOGLE_GENAI_USE_ENTERPRISE"}, nil},
		{"", "agy skip prompt", nil, []string{"-u", "AGY_ADC_AUTH", "-u", "GOOGLE_APPLICATION_CREDENTIALS", "-u", "GOOGLE_CLOUD_PROJECT", "-u", "GOOGLE_GEMINI_BASE_URL", "-u", "GOOGLE_GENAI_USE_VERTEXAI", "-u", "GOOGLE_GENAI_USE_ENTERPRISE"}, []string{"--dangerously-skip-permissions", "--prompt-interactive", "brief text"}},
		{"/abs/cfg", "agy skip prompt", nil, []string{"-u", "AGY_ADC_AUTH", "-u", "GOOGLE_APPLICATION_CREDENTIALS", "-u", "GOOGLE_CLOUD_PROJECT", "-u", "GOOGLE_GEMINI_BASE_URL", "-u", "GOOGLE_GENAI_USE_VERTEXAI", "-u", "GOOGLE_GENAI_USE_ENTERPRISE"}, []string{"--dangerously-skip-permissions", "--prompt-interactive", "brief text"}},
		{"~", "agy skip prompt", nil, []string{"-u", "AGY_ADC_AUTH", "-u", "GOOGLE_APPLICATION_CREDENTIALS", "-u", "GOOGLE_CLOUD_PROJECT", "-u", "GOOGLE_GEMINI_BASE_URL", "-u", "GOOGLE_GENAI_USE_VERTEXAI", "-u", "GOOGLE_GENAI_USE_ENTERPRISE"}, []string{"--dangerously-skip-permissions", "--prompt-interactive", "brief text"}},
		{"~/cfg", "agy skip prompt", nil, []string{"-u", "AGY_ADC_AUTH", "-u", "GOOGLE_APPLICATION_CREDENTIALS", "-u", "GOOGLE_CLOUD_PROJECT", "-u", "GOOGLE_GEMINI_BASE_URL", "-u", "GOOGLE_GENAI_USE_VERTEXAI", "-u", "GOOGLE_GENAI_USE_ENTERPRISE"}, []string{"--dangerously-skip-permissions", "--prompt-interactive", "brief text"}},
		{"rel/cfg", "agy skip prompt", nil, []string{"-u", "AGY_ADC_AUTH", "-u", "GOOGLE_APPLICATION_CREDENTIALS", "-u", "GOOGLE_CLOUD_PROJECT", "-u", "GOOGLE_GEMINI_BASE_URL", "-u", "GOOGLE_GENAI_USE_VERTEXAI", "-u", "GOOGLE_GENAI_USE_ENTERPRISE"}, []string{"--dangerously-skip-permissions", "--prompt-interactive", "brief text"}},
		{"", "claude args", nil, nil, []string{"--effort", "high", "--verbose", "--add-dir", "/x y"}},
		{"/abs/cfg", "claude args", nil, []string{"CLAUDE_CONFIG_DIR=/abs/cfg"}, []string{"--effort", "high", "--verbose", "--add-dir", "/x y"}},
		{"~", "claude args", nil, []string{"CLAUDE_CONFIG_DIR=/home/me"}, []string{"--effort", "high", "--verbose", "--add-dir", "/x y"}},
		{"~/cfg", "claude args", nil, []string{"CLAUDE_CONFIG_DIR=/home/me/cfg"}, []string{"--effort", "high", "--verbose", "--add-dir", "/x y"}},
		{"rel/cfg", "claude args", nil, nil, []string{"--effort", "high", "--verbose", "--add-dir", "/x y"}},
		{"", "claude env words", nil, []string{"FOO=1", "CLAUDE_CONFIG_DIR=/other"}, []string{"--settings", "{\"env\":{\"CLAUDE_CONFIG_DIR\":\"/other\",\"FOO\":\"1\"}}", "--verbose"}},
		{"/abs/cfg", "claude env words", nil, []string{"CLAUDE_CONFIG_DIR=/abs/cfg", "FOO=1", "CLAUDE_CONFIG_DIR=/other"}, []string{"--settings", "{\"env\":{\"CLAUDE_CONFIG_DIR\":\"/other\",\"FOO\":\"1\"}}", "--verbose"}},
		{"~", "claude env words", nil, []string{"CLAUDE_CONFIG_DIR=/home/me", "FOO=1", "CLAUDE_CONFIG_DIR=/other"}, []string{"--settings", "{\"env\":{\"CLAUDE_CONFIG_DIR\":\"/other\",\"FOO\":\"1\"}}", "--verbose"}},
		{"~/cfg", "claude env words", nil, []string{"CLAUDE_CONFIG_DIR=/home/me/cfg", "FOO=1", "CLAUDE_CONFIG_DIR=/other"}, []string{"--settings", "{\"env\":{\"CLAUDE_CONFIG_DIR\":\"/other\",\"FOO\":\"1\"}}", "--verbose"}},
		{"rel/cfg", "claude env words", nil, []string{"FOO=1", "CLAUDE_CONFIG_DIR=/other"}, []string{"--settings", "{\"env\":{\"CLAUDE_CONFIG_DIR\":\"/other\",\"FOO\":\"1\"}}", "--verbose"}},
		{"", "claude env words resume", nil, []string{"<child>", "BAR=x y\\;"}, []string{"--settings", "{\"env\":{\"BAR\":\"x y;\"}}", "--name", "agent-1", "--resume", "s2"}},
		{"/abs/cfg", "claude env words resume", nil, []string{"<child>", "CLAUDE_CONFIG_DIR=/abs/cfg", "BAR=x y\\;"}, []string{"--settings", "{\"env\":{\"BAR\":\"x y;\"}}", "--name", "agent-1", "--resume", "s2"}},
		{"~", "claude env words resume", nil, []string{"<child>", "CLAUDE_CONFIG_DIR=/home/me", "BAR=x y\\;"}, []string{"--settings", "{\"env\":{\"BAR\":\"x y;\"}}", "--name", "agent-1", "--resume", "s2"}},
		{"~/cfg", "claude env words resume", nil, []string{"<child>", "CLAUDE_CONFIG_DIR=/home/me/cfg", "BAR=x y\\;"}, []string{"--settings", "{\"env\":{\"BAR\":\"x y;\"}}", "--name", "agent-1", "--resume", "s2"}},
		{"rel/cfg", "claude env words resume", nil, []string{"<child>", "BAR=x y\\;"}, []string{"--settings", "{\"env\":{\"BAR\":\"x y;\"}}", "--name", "agent-1", "--resume", "s2"}},
		{"", "claude everything", nil, []string{"ARBOR_A=1", "ARBOR_LEAD=/p/lead.md"}, []string{"--dangerously-skip-permissions", "--permission-mode", "plan", "--model", "opus", "--append-system-prompt-file", "/p/role.md", "--name", "agent-1", "--effort", "max", "--verbose"}},
		{"/abs/cfg", "claude everything", nil, []string{"CLAUDE_CONFIG_DIR=/abs/cfg", "ARBOR_A=1", "ARBOR_LEAD=/p/lead.md"}, []string{"--dangerously-skip-permissions", "--permission-mode", "plan", "--model", "opus", "--append-system-prompt-file", "/p/role.md", "--name", "agent-1", "--effort", "max", "--verbose"}},
		{"~", "claude everything", nil, []string{"CLAUDE_CONFIG_DIR=/home/me", "ARBOR_A=1", "ARBOR_LEAD=/p/lead.md"}, []string{"--dangerously-skip-permissions", "--permission-mode", "plan", "--model", "opus", "--append-system-prompt-file", "/p/role.md", "--name", "agent-1", "--effort", "max", "--verbose"}},
		{"~/cfg", "claude everything", nil, []string{"CLAUDE_CONFIG_DIR=/home/me/cfg", "ARBOR_A=1", "ARBOR_LEAD=/p/lead.md"}, []string{"--dangerously-skip-permissions", "--permission-mode", "plan", "--model", "opus", "--append-system-prompt-file", "/p/role.md", "--name", "agent-1", "--effort", "max", "--verbose"}},
		{"rel/cfg", "claude everything", nil, []string{"ARBOR_A=1", "ARBOR_LEAD=/p/lead.md"}, []string{"--dangerously-skip-permissions", "--permission-mode", "plan", "--model", "opus", "--append-system-prompt-file", "/p/role.md", "--name", "agent-1", "--effort", "max", "--verbose"}},
		{"", "claude extra env", nil, []string{"ARBOR_A=1", "ARBOR_LEAD=/p/lead.md"}, nil},
		{"/abs/cfg", "claude extra env", nil, []string{"CLAUDE_CONFIG_DIR=/abs/cfg", "ARBOR_A=1", "ARBOR_LEAD=/p/lead.md"}, nil},
		{"~", "claude extra env", nil, []string{"CLAUDE_CONFIG_DIR=/home/me", "ARBOR_A=1", "ARBOR_LEAD=/p/lead.md"}, nil},
		{"~/cfg", "claude extra env", nil, []string{"CLAUDE_CONFIG_DIR=/home/me/cfg", "ARBOR_A=1", "ARBOR_LEAD=/p/lead.md"}, nil},
		{"rel/cfg", "claude extra env", nil, []string{"ARBOR_A=1", "ARBOR_LEAD=/p/lead.md"}, nil},
		{"", "claude extra flags", nil, nil, []string{"--chrome", "--add-dir", "/a\\;"}},
		{"/abs/cfg", "claude extra flags", nil, []string{"CLAUDE_CONFIG_DIR=/abs/cfg"}, []string{"--chrome", "--add-dir", "/a\\;"}},
		{"~", "claude extra flags", nil, []string{"CLAUDE_CONFIG_DIR=/home/me"}, []string{"--chrome", "--add-dir", "/a\\;"}},
		{"~/cfg", "claude extra flags", nil, []string{"CLAUDE_CONFIG_DIR=/home/me/cfg"}, []string{"--chrome", "--add-dir", "/a\\;"}},
		{"rel/cfg", "claude extra flags", nil, nil, []string{"--chrome", "--add-dir", "/a\\;"}},
		{"", "claude fork", nil, []string{"<child>"}, []string{"--model", "haiku", "--resume", "parent-1", "--fork-session", "carry on\\;"}},
		{"/abs/cfg", "claude fork", nil, []string{"<child>", "CLAUDE_CONFIG_DIR=/abs/cfg"}, []string{"--model", "haiku", "--resume", "parent-1", "--fork-session", "carry on\\;"}},
		{"~", "claude fork", nil, []string{"<child>", "CLAUDE_CONFIG_DIR=/home/me"}, []string{"--model", "haiku", "--resume", "parent-1", "--fork-session", "carry on\\;"}},
		{"~/cfg", "claude fork", nil, []string{"<child>", "CLAUDE_CONFIG_DIR=/home/me/cfg"}, []string{"--model", "haiku", "--resume", "parent-1", "--fork-session", "carry on\\;"}},
		{"rel/cfg", "claude fork", nil, []string{"<child>"}, []string{"--model", "haiku", "--resume", "parent-1", "--fork-session", "carry on\\;"}},
		{"", "claude model", nil, nil, []string{"--model", "sonnet"}},
		{"/abs/cfg", "claude model", nil, []string{"CLAUDE_CONFIG_DIR=/abs/cfg"}, []string{"--model", "sonnet"}},
		{"~", "claude model", nil, []string{"CLAUDE_CONFIG_DIR=/home/me"}, []string{"--model", "sonnet"}},
		{"~/cfg", "claude model", nil, []string{"CLAUDE_CONFIG_DIR=/home/me/cfg"}, []string{"--model", "sonnet"}},
		{"rel/cfg", "claude model", nil, nil, []string{"--model", "sonnet"}},
		{"", "claude name as session", nil, nil, []string{"--name", "agent-1", "--verbose"}},
		{"/abs/cfg", "claude name as session", nil, []string{"CLAUDE_CONFIG_DIR=/abs/cfg"}, []string{"--name", "agent-1", "--verbose"}},
		{"~", "claude name as session", nil, []string{"CLAUDE_CONFIG_DIR=/home/me"}, []string{"--name", "agent-1", "--verbose"}},
		{"~/cfg", "claude name as session", nil, []string{"CLAUDE_CONFIG_DIR=/home/me/cfg"}, []string{"--name", "agent-1", "--verbose"}},
		{"rel/cfg", "claude name as session", nil, nil, []string{"--name", "agent-1", "--verbose"}},
		{"", "claude named program", nil, nil, nil},
		{"/abs/cfg", "claude named program", nil, []string{"CLAUDE_CONFIG_DIR=/abs/cfg"}, nil},
		{"~", "claude named program", nil, []string{"CLAUDE_CONFIG_DIR=/home/me"}, nil},
		{"~/cfg", "claude named program", nil, []string{"CLAUDE_CONFIG_DIR=/home/me/cfg"}, nil},
		{"rel/cfg", "claude named program", nil, nil, nil},
		{"", "claude permission", nil, nil, []string{"--permission-mode", "acceptEdits"}},
		{"/abs/cfg", "claude permission", nil, []string{"CLAUDE_CONFIG_DIR=/abs/cfg"}, []string{"--permission-mode", "acceptEdits"}},
		{"~", "claude permission", nil, []string{"CLAUDE_CONFIG_DIR=/home/me"}, []string{"--permission-mode", "acceptEdits"}},
		{"~/cfg", "claude permission", nil, []string{"CLAUDE_CONFIG_DIR=/home/me/cfg"}, []string{"--permission-mode", "acceptEdits"}},
		{"rel/cfg", "claude permission", nil, nil, []string{"--permission-mode", "acceptEdits"}},
		{"", "claude plain", nil, nil, nil},
		{"/abs/cfg", "claude plain", nil, []string{"CLAUDE_CONFIG_DIR=/abs/cfg"}, nil},
		{"~", "claude plain", nil, []string{"CLAUDE_CONFIG_DIR=/home/me"}, nil},
		{"~/cfg", "claude plain", nil, []string{"CLAUDE_CONFIG_DIR=/home/me/cfg"}, nil},
		{"rel/cfg", "claude plain", nil, nil, nil},
		{"", "claude prompt", nil, nil, []string{"--append-system-prompt-file", "/p/role.md"}},
		{"/abs/cfg", "claude prompt", nil, []string{"CLAUDE_CONFIG_DIR=/abs/cfg"}, []string{"--append-system-prompt-file", "/p/role.md"}},
		{"~", "claude prompt", nil, []string{"CLAUDE_CONFIG_DIR=/home/me"}, []string{"--append-system-prompt-file", "/p/role.md"}},
		{"~/cfg", "claude prompt", nil, []string{"CLAUDE_CONFIG_DIR=/home/me/cfg"}, []string{"--append-system-prompt-file", "/p/role.md"}},
		{"rel/cfg", "claude prompt", nil, nil, []string{"--append-system-prompt-file", "/p/role.md"}},
		{"", "claude resume", nil, []string{"<child>"}, []string{"--model", "haiku", "--append-system-prompt-file", "/p/role.md", "--resume", "sess-1"}},
		{"/abs/cfg", "claude resume", nil, []string{"<child>", "CLAUDE_CONFIG_DIR=/abs/cfg"}, []string{"--model", "haiku", "--append-system-prompt-file", "/p/role.md", "--resume", "sess-1"}},
		{"~", "claude resume", nil, []string{"<child>", "CLAUDE_CONFIG_DIR=/home/me"}, []string{"--model", "haiku", "--append-system-prompt-file", "/p/role.md", "--resume", "sess-1"}},
		{"~/cfg", "claude resume", nil, []string{"<child>", "CLAUDE_CONFIG_DIR=/home/me/cfg"}, []string{"--model", "haiku", "--append-system-prompt-file", "/p/role.md", "--resume", "sess-1"}},
		{"rel/cfg", "claude resume", nil, []string{"<child>"}, []string{"--model", "haiku", "--append-system-prompt-file", "/p/role.md", "--resume", "sess-1"}},
		{"", "claude session id", nil, nil, []string{"--verbose", "--session-id", "0b1c2d3e-0000-4000-8000-000000000001"}},
		{"/abs/cfg", "claude session id", nil, []string{"CLAUDE_CONFIG_DIR=/abs/cfg"}, []string{"--verbose", "--session-id", "0b1c2d3e-0000-4000-8000-000000000001"}},
		{"~", "claude session id", nil, []string{"CLAUDE_CONFIG_DIR=/home/me"}, []string{"--verbose", "--session-id", "0b1c2d3e-0000-4000-8000-000000000001"}},
		{"~/cfg", "claude session id", nil, []string{"CLAUDE_CONFIG_DIR=/home/me/cfg"}, []string{"--verbose", "--session-id", "0b1c2d3e-0000-4000-8000-000000000001"}},
		{"rel/cfg", "claude session id", nil, nil, []string{"--verbose", "--session-id", "0b1c2d3e-0000-4000-8000-000000000001"}},
		{"", "claude skip", nil, nil, []string{"--dangerously-skip-permissions"}},
		{"/abs/cfg", "claude skip", nil, []string{"CLAUDE_CONFIG_DIR=/abs/cfg"}, []string{"--dangerously-skip-permissions"}},
		{"~", "claude skip", nil, []string{"CLAUDE_CONFIG_DIR=/home/me"}, []string{"--dangerously-skip-permissions"}},
		{"~/cfg", "claude skip", nil, []string{"CLAUDE_CONFIG_DIR=/home/me/cfg"}, []string{"--dangerously-skip-permissions"}},
		{"rel/cfg", "claude skip", nil, nil, []string{"--dangerously-skip-permissions"}},
		{"", "claude unset", nil, []string{"<child>", "-u", "SERVER_ONLY_X"}, []string{"--resume", "s"}},
		{"/abs/cfg", "claude unset", nil, []string{"<child>", "-u", "SERVER_ONLY_X", "CLAUDE_CONFIG_DIR=/abs/cfg"}, []string{"--resume", "s"}},
		{"~", "claude unset", nil, []string{"<child>", "-u", "SERVER_ONLY_X", "CLAUDE_CONFIG_DIR=/home/me"}, []string{"--resume", "s"}},
		{"~/cfg", "claude unset", nil, []string{"<child>", "-u", "SERVER_ONLY_X", "CLAUDE_CONFIG_DIR=/home/me/cfg"}, []string{"--resume", "s"}},
		{"rel/cfg", "claude unset", nil, []string{"<child>", "-u", "SERVER_ONLY_X"}, []string{"--resume", "s"}},
		{"", "codex config file ignored", nil, nil, nil},
		{"/abs/cfg", "codex config file ignored", nil, nil, nil},
		{"~", "codex config file ignored", nil, nil, nil},
		{"~/cfg", "codex config file ignored", nil, nil, nil},
		{"rel/cfg", "codex config file ignored", nil, nil, nil},
		{"", "codex effort", nil, nil, []string{"-c", "model_reasoning_effort=high"}},
		{"/abs/cfg", "codex effort", nil, nil, []string{"-c", "model_reasoning_effort=high"}},
		{"~", "codex effort", nil, nil, []string{"-c", "model_reasoning_effort=high"}},
		{"~/cfg", "codex effort", nil, nil, []string{"-c", "model_reasoning_effort=high"}},
		{"rel/cfg", "codex effort", nil, nil, []string{"-c", "model_reasoning_effort=high"}},
		{"", "codex env words", nil, nil, nil},
		{"/abs/cfg", "codex env words", nil, nil, nil},
		{"~", "codex env words", nil, nil, nil},
		{"~/cfg", "codex env words", nil, nil, nil},
		{"rel/cfg", "codex env words", nil, nil, nil},
		{"", "codex everything", nil, []string{"ARBOR_A=1", "ARBOR_LEAD=/p/lead.md"}, []string{"-m", "m1", "-c", "model_reasoning_effort=low", "--sandbox", "danger-full-access", "--dangerously-bypass-approvals-and-sandbox"}},
		{"/abs/cfg", "codex everything", nil, []string{"ARBOR_A=1", "ARBOR_LEAD=/p/lead.md"}, []string{"-m", "m1", "-c", "model_reasoning_effort=low", "--sandbox", "danger-full-access", "--dangerously-bypass-approvals-and-sandbox"}},
		{"~", "codex everything", nil, []string{"ARBOR_A=1", "ARBOR_LEAD=/p/lead.md"}, []string{"-m", "m1", "-c", "model_reasoning_effort=low", "--sandbox", "danger-full-access", "--dangerously-bypass-approvals-and-sandbox"}},
		{"~/cfg", "codex everything", nil, []string{"ARBOR_A=1", "ARBOR_LEAD=/p/lead.md"}, []string{"-m", "m1", "-c", "model_reasoning_effort=low", "--sandbox", "danger-full-access", "--dangerously-bypass-approvals-and-sandbox"}},
		{"rel/cfg", "codex everything", nil, []string{"ARBOR_A=1", "ARBOR_LEAD=/p/lead.md"}, []string{"-m", "m1", "-c", "model_reasoning_effort=low", "--sandbox", "danger-full-access", "--dangerously-bypass-approvals-and-sandbox"}},
		{"", "codex fork", nil, []string{"<child>"}, []string{"fork", "parent-1", "-C", "/work/proj", "--no-daemon", "-m", "m1", "--sandbox", "workspace-write", "carry on\\;"}},
		{"/abs/cfg", "codex fork", nil, []string{"<child>"}, []string{"fork", "parent-1", "-C", "/work/proj", "--no-daemon", "-m", "m1", "--sandbox", "workspace-write", "carry on\\;"}},
		{"~", "codex fork", nil, []string{"<child>"}, []string{"fork", "parent-1", "-C", "/work/proj", "--no-daemon", "-m", "m1", "--sandbox", "workspace-write", "carry on\\;"}},
		{"~/cfg", "codex fork", nil, []string{"<child>"}, []string{"fork", "parent-1", "-C", "/work/proj", "--no-daemon", "-m", "m1", "--sandbox", "workspace-write", "carry on\\;"}},
		{"rel/cfg", "codex fork", nil, []string{"<child>"}, []string{"fork", "parent-1", "-C", "/work/proj", "--no-daemon", "-m", "m1", "--sandbox", "workspace-write", "carry on\\;"}},
		{"", "codex model", nil, nil, []string{"-m", "gpt-5"}},
		{"/abs/cfg", "codex model", nil, nil, []string{"-m", "gpt-5"}},
		{"~", "codex model", nil, nil, []string{"-m", "gpt-5"}},
		{"~/cfg", "codex model", nil, nil, []string{"-m", "gpt-5"}},
		{"rel/cfg", "codex model", nil, nil, []string{"-m", "gpt-5"}},
		{"", "codex plain", nil, nil, nil},
		{"/abs/cfg", "codex plain", nil, nil, nil},
		{"~", "codex plain", nil, nil, nil},
		{"~/cfg", "codex plain", nil, nil, nil},
		{"rel/cfg", "codex plain", nil, nil, nil},
		{"", "codex resume", nil, []string{"<child>"}, []string{"resume", "thread-1", "-C", "/work/proj", "--no-daemon", "-m", "m1", "-c", "model_reasoning_effort=medium"}},
		{"/abs/cfg", "codex resume", nil, []string{"<child>"}, []string{"resume", "thread-1", "-C", "/work/proj", "--no-daemon", "-m", "m1", "-c", "model_reasoning_effort=medium"}},
		{"~", "codex resume", nil, []string{"<child>"}, []string{"resume", "thread-1", "-C", "/work/proj", "--no-daemon", "-m", "m1", "-c", "model_reasoning_effort=medium"}},
		{"~/cfg", "codex resume", nil, []string{"<child>"}, []string{"resume", "thread-1", "-C", "/work/proj", "--no-daemon", "-m", "m1", "-c", "model_reasoning_effort=medium"}},
		{"rel/cfg", "codex resume", nil, []string{"<child>"}, []string{"resume", "thread-1", "-C", "/work/proj", "--no-daemon", "-m", "m1", "-c", "model_reasoning_effort=medium"}},
		{"", "codex sandbox", nil, nil, []string{"--sandbox", "read-only"}},
		{"/abs/cfg", "codex sandbox", nil, nil, []string{"--sandbox", "read-only"}},
		{"~", "codex sandbox", nil, nil, []string{"--sandbox", "read-only"}},
		{"~/cfg", "codex sandbox", nil, nil, []string{"--sandbox", "read-only"}},
		{"rel/cfg", "codex sandbox", nil, nil, []string{"--sandbox", "read-only"}},
		{"", "codex skip", nil, nil, []string{"--dangerously-bypass-approvals-and-sandbox"}},
		{"/abs/cfg", "codex skip", nil, nil, []string{"--dangerously-bypass-approvals-and-sandbox"}},
		{"~", "codex skip", nil, nil, []string{"--dangerously-bypass-approvals-and-sandbox"}},
		{"~/cfg", "codex skip", nil, nil, []string{"--dangerously-bypass-approvals-and-sandbox"}},
		{"rel/cfg", "codex skip", nil, nil, []string{"--dangerously-bypass-approvals-and-sandbox"}},
		{"", "grok env words", nil, []string{"-u", "XAI_API_KEY", "-u", "GROK_CODE_XAI_API_KEY", "-u", "CURSOR_API_KEY", "FOO=1"}, []string{"--rules=hi"}},
		{"/abs/cfg", "grok env words", nil, []string{"-u", "XAI_API_KEY", "-u", "GROK_CODE_XAI_API_KEY", "-u", "CURSOR_API_KEY", "FOO=1"}, []string{"--rules=hi"}},
		{"~", "grok env words", nil, []string{"-u", "XAI_API_KEY", "-u", "GROK_CODE_XAI_API_KEY", "-u", "CURSOR_API_KEY", "FOO=1"}, []string{"--rules=hi"}},
		{"~/cfg", "grok env words", nil, []string{"-u", "XAI_API_KEY", "-u", "GROK_CODE_XAI_API_KEY", "-u", "CURSOR_API_KEY", "FOO=1"}, []string{"--rules=hi"}},
		{"rel/cfg", "grok env words", nil, []string{"-u", "XAI_API_KEY", "-u", "GROK_CODE_XAI_API_KEY", "-u", "CURSOR_API_KEY", "FOO=1"}, []string{"--rules=hi"}},
		{"", "grok plain", nil, []string{"-u", "XAI_API_KEY", "-u", "GROK_CODE_XAI_API_KEY", "-u", "CURSOR_API_KEY"}, nil},
		{"/abs/cfg", "grok plain", nil, []string{"-u", "XAI_API_KEY", "-u", "GROK_CODE_XAI_API_KEY", "-u", "CURSOR_API_KEY"}, nil},
		{"~", "grok plain", nil, []string{"-u", "XAI_API_KEY", "-u", "GROK_CODE_XAI_API_KEY", "-u", "CURSOR_API_KEY"}, nil},
		{"~/cfg", "grok plain", nil, []string{"-u", "XAI_API_KEY", "-u", "GROK_CODE_XAI_API_KEY", "-u", "CURSOR_API_KEY"}, nil},
		{"rel/cfg", "grok plain", nil, []string{"-u", "XAI_API_KEY", "-u", "GROK_CODE_XAI_API_KEY", "-u", "CURSOR_API_KEY"}, nil},
		{"", "grok prompt env", nil, []string{"-u", "XAI_API_KEY", "-u", "GROK_CODE_XAI_API_KEY", "-u", "CURSOR_API_KEY", "ARBOR_A=1", "ARBOR_LEAD=/p/lead.md"}, []string{"--rules=hello"}},
		{"/abs/cfg", "grok prompt env", nil, []string{"-u", "XAI_API_KEY", "-u", "GROK_CODE_XAI_API_KEY", "-u", "CURSOR_API_KEY", "ARBOR_A=1", "ARBOR_LEAD=/p/lead.md"}, []string{"--rules=hello"}},
		{"~", "grok prompt env", nil, []string{"-u", "XAI_API_KEY", "-u", "GROK_CODE_XAI_API_KEY", "-u", "CURSOR_API_KEY", "ARBOR_A=1", "ARBOR_LEAD=/p/lead.md"}, []string{"--rules=hello"}},
		{"~/cfg", "grok prompt env", nil, []string{"-u", "XAI_API_KEY", "-u", "GROK_CODE_XAI_API_KEY", "-u", "CURSOR_API_KEY", "ARBOR_A=1", "ARBOR_LEAD=/p/lead.md"}, []string{"--rules=hello"}},
		{"rel/cfg", "grok prompt env", nil, []string{"-u", "XAI_API_KEY", "-u", "GROK_CODE_XAI_API_KEY", "-u", "CURSOR_API_KEY", "ARBOR_A=1", "ARBOR_LEAD=/p/lead.md"}, []string{"--rules=hello"}},
		{"", "grok skip prompt", nil, []string{"-u", "XAI_API_KEY", "-u", "GROK_CODE_XAI_API_KEY", "-u", "CURSOR_API_KEY"}, []string{"--always-approve", "--rules=do the thing\\;"}},
		{"/abs/cfg", "grok skip prompt", nil, []string{"-u", "XAI_API_KEY", "-u", "GROK_CODE_XAI_API_KEY", "-u", "CURSOR_API_KEY"}, []string{"--always-approve", "--rules=do the thing\\;"}},
		{"~", "grok skip prompt", nil, []string{"-u", "XAI_API_KEY", "-u", "GROK_CODE_XAI_API_KEY", "-u", "CURSOR_API_KEY"}, []string{"--always-approve", "--rules=do the thing\\;"}},
		{"~/cfg", "grok skip prompt", nil, []string{"-u", "XAI_API_KEY", "-u", "GROK_CODE_XAI_API_KEY", "-u", "CURSOR_API_KEY"}, []string{"--always-approve", "--rules=do the thing\\;"}},
		{"rel/cfg", "grok skip prompt", nil, []string{"-u", "XAI_API_KEY", "-u", "GROK_CODE_XAI_API_KEY", "-u", "CURSOR_API_KEY"}, []string{"--always-approve", "--rules=do the thing\\;"}},
		{"", "muse env words", nil, []string{"-u", "META_API_KEY", "-u", "LLAMA_API_KEY", "FOO=1"}, nil},
		{"/abs/cfg", "muse env words", nil, []string{"-u", "META_API_KEY", "-u", "LLAMA_API_KEY", "FOO=1"}, nil},
		{"~", "muse env words", nil, []string{"-u", "META_API_KEY", "-u", "LLAMA_API_KEY", "FOO=1"}, nil},
		{"~/cfg", "muse env words", nil, []string{"-u", "META_API_KEY", "-u", "LLAMA_API_KEY", "FOO=1"}, nil},
		{"rel/cfg", "muse env words", nil, []string{"-u", "META_API_KEY", "-u", "LLAMA_API_KEY", "FOO=1"}, nil},
		{"", "muse plain", nil, []string{"-u", "META_API_KEY", "-u", "LLAMA_API_KEY"}, nil},
		{"/abs/cfg", "muse plain", nil, []string{"-u", "META_API_KEY", "-u", "LLAMA_API_KEY"}, nil},
		{"~", "muse plain", nil, []string{"-u", "META_API_KEY", "-u", "LLAMA_API_KEY"}, nil},
		{"~/cfg", "muse plain", nil, []string{"-u", "META_API_KEY", "-u", "LLAMA_API_KEY"}, nil},
		{"rel/cfg", "muse plain", nil, []string{"-u", "META_API_KEY", "-u", "LLAMA_API_KEY"}, nil},
		{"", "muse skip prompt", nil, []string{"-u", "META_API_KEY", "-u", "LLAMA_API_KEY"}, []string{"--disable-approval", "--", "go"}},
		{"/abs/cfg", "muse skip prompt", nil, []string{"-u", "META_API_KEY", "-u", "LLAMA_API_KEY"}, []string{"--disable-approval", "--", "go"}},
		{"~", "muse skip prompt", nil, []string{"-u", "META_API_KEY", "-u", "LLAMA_API_KEY"}, []string{"--disable-approval", "--", "go"}},
		{"~/cfg", "muse skip prompt", nil, []string{"-u", "META_API_KEY", "-u", "LLAMA_API_KEY"}, []string{"--disable-approval", "--", "go"}},
		{"rel/cfg", "muse skip prompt", nil, []string{"-u", "META_API_KEY", "-u", "LLAMA_API_KEY"}, []string{"--disable-approval", "--", "go"}},
		{"", "opencode env words", nil, []string{"FOO=1"}, []string{"--standalone"}},
		{"/abs/cfg", "opencode env words", nil, []string{"FOO=1"}, []string{"--standalone"}},
		{"~", "opencode env words", nil, []string{"FOO=1"}, []string{"--standalone"}},
		{"~/cfg", "opencode env words", nil, []string{"FOO=1"}, []string{"--standalone"}},
		{"rel/cfg", "opencode env words", nil, []string{"FOO=1"}, []string{"--standalone"}},
		{"", "opencode model", []string{"-e", "OPENCODE_CONFIG=/h/oc.json"}, []string{"ARBOR_A=1", "ARBOR_LEAD=/p/lead.md"}, []string{"--standalone"}},
		{"/abs/cfg", "opencode model", []string{"-e", "OPENCODE_CONFIG=/h/oc.json"}, []string{"ARBOR_A=1", "ARBOR_LEAD=/p/lead.md"}, []string{"--standalone"}},
		{"~", "opencode model", []string{"-e", "OPENCODE_CONFIG=/h/oc.json"}, []string{"ARBOR_A=1", "ARBOR_LEAD=/p/lead.md"}, []string{"--standalone"}},
		{"~/cfg", "opencode model", []string{"-e", "OPENCODE_CONFIG=/h/oc.json"}, []string{"ARBOR_A=1", "ARBOR_LEAD=/p/lead.md"}, []string{"--standalone"}},
		{"rel/cfg", "opencode model", []string{"-e", "OPENCODE_CONFIG=/h/oc.json"}, []string{"ARBOR_A=1", "ARBOR_LEAD=/p/lead.md"}, []string{"--standalone"}},
		{"", "opencode plain", nil, nil, []string{"--standalone"}},
		{"/abs/cfg", "opencode plain", nil, nil, []string{"--standalone"}},
		{"~", "opencode plain", nil, nil, []string{"--standalone"}},
		{"~/cfg", "opencode plain", nil, nil, []string{"--standalone"}},
		{"rel/cfg", "opencode plain", nil, nil, []string{"--standalone"}},
	}
}

var everyStartKeyVariable = []string{"ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "OPENAI_API_KEY", "GEMINI_API_KEY", "GOOGLE_API_KEY", "CODEX_API_KEY", "CLAUDE_CODE_USE_BEDROCK", "CLAUDE_CODE_USE_VERTEX", "CLAUDE_CODE_USE_FOUNDRY"}

func (p startPin) want() []string {
	args := append([]string{"new-session", "-d", "-s", "agent-1"}, p.e...)
	args = append(args, "-c", "/work/proj", "--", "/usr/bin/env")
	for _, key := range everyStartKeyVariable {
		if !strings.HasPrefix(p.name, "opencode") {
			args = append(args, "-u", key)
		}
	}
	for _, w := range p.env {
		if w == "<child>" {
			for _, key := range childEnvNames() {
				args = append(args, "-u", key)
			}
			continue
		}
		args = append(args, w)
	}
	args = append(args, "/bin/prog")
	return append(args, p.tail...)
}

func TestEveryProgramsStartIsBuiltFromItsRowAsBefore(t *testing.T) {
	t.Setenv("HOME", "/home/me")
	pins := map[string]startPin{}
	for _, p := range startPins() {
		pins[p.configDir+"|"+p.name] = p
	}
	seen := 0
	for _, configDir := range []string{"", "~/cfg", "/abs/cfg", "~", "rel/cfg"} {
		t.Setenv("CLAUDE_CONFIG_DIR", configDir)
		for _, c := range startPinCases() {
			p, ok := pins[configDir+"|"+c.name]
			if !ok {
				t.Fatalf("no pin for %q with CLAUDE_CONFIG_DIR %q", c.name, configDir)
			}
			seen++
			got, want := startArgs("agent-1", "/bin/prog", c.o), p.want()
			if !slices.Equal(got, want) {
				t.Errorf("%s (CLAUDE_CONFIG_DIR %q):\n got %s\nwant %s", c.name, configDir, strings.Join(got, " "), strings.Join(want, " "))
			}
		}
	}
	if seen != len(pins) {
		t.Errorf("%d pins, %d checked", len(pins), seen)
	}
}
