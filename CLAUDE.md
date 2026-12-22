# Working on Arbor

## Every program is first class

Arbor is a desk for coding agents, not a Claude Code tool with extras. Claude Code, Codex, OpenCode, Grok Build, Antigravity and Muse Code are equals. Design every feature, setting, message, doc line and test for "an agent program" first, then let the programs table (internal/programs) say what each one can do. When a program can't do something, say plainly what is missing, and read that program's own docs or --help before calling it a limit: usually it means Arbor hasn't built it yet. No Claude-only defaults, labels or wording unless the feature truly depends on Claude Code, and then the plan says so. A change is reviewed and tested on every program it touches, not only on Claude Code.
