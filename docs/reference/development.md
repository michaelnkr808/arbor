# Development

How to build and test Arbor.

## Build and run

From a clone of the repository, `go install ./cmd/arbor` installs the program, and `go build -o arbor ./cmd/arbor` builds it into the current folder. The README has the one-line install.

## Tests

Run these before you call a change done:

```
gofmt -l .
go vet ./...
go test ./...
```

Run the tests with every AI key variable unset: `ANTHROPIC_API_KEY`, `ANTHROPIC_AUTH_TOKEN`, `OPENAI_API_KEY`, `GEMINI_API_KEY`, `GOOGLE_API_KEY`, `CODEX_API_KEY`, `CLAUDE_CODE_USE_BEDROCK`, `CLAUDE_CODE_USE_VERTEX` and `CLAUDE_CODE_USE_FOUNDRY` (the list Arbor itself strips, `keys.StrippedEnv`). The app code never reads a key from the environment, only test code does.

## Live tests

Tests that talk to a real provider, Codex or tmux are behind the build tag `live`, so a plain `go test ./...` never builds them. Most of them also skip themselves when their setting is missing. For example, the review live test needs `ARBOR_LIVE_REPO` to name a repository (`ARBOR_LIVE_CODEX_BIN` can name a Codex program):

```
ARBOR_LIVE_REPO=/path/to/repo go test ./internal/app -tags live -run ReviewLive -v
```

The tmux desk live tests in `internal/tmuxdesk` use no tag; they run when `ARBOR_LIVE_TMUX=1` is set. So does the live test of opening another computer's agent, which drives Arbor in a private tmux server against a second private server reached through a stand-in ssh (no model, no real claude):

```
ARBOR_LIVE_TMUX=1 go test ./cmd/arbor -run TestViewerLive -count=3 -v
```

Rules for any live run that drives a real Claude Code or Codex agent (tests, spikes, audits):

- Use a private tmux server (`tmux -L <unique name> -f /dev/null`), never the default one, and kill it afterwards.
- Set the model and every other option only with command-line flags when the agent starts (for example `--model haiku`). Never run in-session commands that save settings, such as `/model`, `/config`, `/permissions` or `/login`: they write to your own `~/.claude/settings.json` or Codex config.
- Before the run, copy `~/.claude/settings.json` and `~/.codex/config.toml` to a scratch folder; afterwards, diff them and report any change. (Trust entries the CLIs add to `~/.claude.json` for throwaway folders are expected.)
- Use throwaway repos and a temporary Arbor home (`--config-dir`), never your real sessions or Arbor home.

## The scenario suite

`internal/scenario` replays the everyday flows end to end: the real Arbor, built from this checkout, runs in a tmux server of its own, with a stand-in `claude` (`internal/testkit/fakeagent`) first on its PATH. Each test gets a throwaway world: the server's socket, HOME (so `~/.claude` too), Arbor home and a git repository as the project all live in one folder under `/tmp`, and all of it, every process included, is removed when the test ends, passed or failed. Your own tmux, `~/.claude` and Arbor home are never touched. `scripts/check.sh` runs it as its last step; it needs tmux.

The stand-in draws the screens Arbor reads (the input box, a permission question, the folder-trust question, "esc to interrupt" while it works) and keeps the files Arbor reads: the `claude agents --json` list, the session card and the transcript. A message with the word "permission" in it makes it ask a permission question; `/close` writes a closing summary; `/exit` quits; anything else is answered "ok: <message>". `Desk.AskTrust` makes new agents ask the folder-trust question first. Every desk's HOME has a `close` skill in `.claude/skills`, since `:close` refuses without a `/close` command; `Desk.NoCloseCommand` takes it away.

Run one scenario:

```
go test ./internal/scenario -run TestRestartDrill -count=1 -v
```

Under `-race` (as `scripts/check.sh` runs it) Arbor itself is built with the race detector too. `ARBOR_SCENARIO_ROOT` names the folder the throwaway worlds are made in (default `/tmp`); check.sh points it at a folder of its own, so its trap stops every leftover tmux server even after a hang or a Ctrl-C, and runs the suite with a 15-minute `-timeout`. `ARBOR_SCENARIO_KEEP=1` keeps the test's folder (Arbor home, HOME, the stand-in's call log in `home/.fakeclaude/calls.log`) for a look afterwards; the processes are still stopped. A failed wait prints every pane's screen and the stand-in's last calls.

Add one: write a test in `internal/scenario` (the everyday flows are in `everyday_test.go`, the ones that stop and start agents in `lifecycle_test.go`). Start with `d, pane := open(t)`, which gives a desk with Arbor on its list; `startAgent`, `reply`, `show`, `selectRow`, `command`, `confirm` and `answer` do what a person at the keyboard does, and the `Desk` methods (`Keys`, `Type`, `WaitText`, `Wait`, `Panes`, `Agents`) press keys and read the screen and tmux. Wait on what the screen or tmux shows, never a fixed sleep, and match Arbor's words loosely, so a change of look does not break the test. Assert the end state: the rows on the list, the sessions and panes in tmux, and the agents running (`agentIn` gives the one in a session, with its conversation id). A scenario that exposes a bug on main is kept with `t.Skip("bug on main: ...")`, the bug in one line, until the fix removes the skip.

## Machines and ARBOR_SSH

The laptop side of machines runs `ssh -T -o BatchMode=yes ... -- DEST <remote command>` for every machine in `machines.json` (internal/machines/client.go). The `ARBOR_SSH` environment variable names another program to run in place of `ssh`, with the same arguments. The tests use it for a stand-in ssh that runs the remote command locally, and you can point it at a wrapper of your own, for example one that adds `-F ~/.ssh/arbor_config`:

```
#!/bin/sh
exec ssh -F "$HOME/.ssh/arbor_config" "$@"
```

Whatever it names gets the environment without the AI key variables, like everything else Arbor runs.

## Guidelines for changes

These keep each new feature from bringing new bugs. They apply to every pull request.

1. A fix comes with a test that recreates the bug the way it was hit, and that test fails without the fix.
2. Say in the pull request how the change behaves in five situations, or that it does not apply: after a restart and `R`; with two Arbor windows open; with the agent shown beside Arbor; with an agent of another project; after quitting and reopening Arbor. Say how you tried each.
3. One feature at a time. Try a change to live behaviour by hand in a private tmux server (see the rules for live runs above) before you ask for a merge.
4. Everyday actions must keep working: showing an agent, starting one, `:close`, `R`, and pause and resume. Fix a break in one of them before adding anything new.
5. Fix what you find in your own change in that pull request, or write it down in the pull request as a known problem.
6. When you change something much of the code relies on, list in the pull request every place that relied on it, so a reviewer can check the list. For a large design change, describe the design in an issue before writing the code.
7. Every bug in an everyday flow becomes a scenario in the suite above. `scripts/check.sh` runs the suite, so it keeps passing.

## Other files for developers

- [Agent tracking](agent-tracking.md) is the design of internal/tracking: the one rule that decides which running Claude process is which agent, and whether Arbor started it. Read it before changing how agents are matched to processes.
- `scripts/check.sh` is the one command to run before calling work done. It runs gofmt, `go vet` (also with the `live` tag), the exhaustive analyzer (a pinned release), `go test -race` with the AI key variables unset and then the scenario suite, and says which step failed.
- `contrib/hooks/arbor-lead-prompt.sh` in the repository is the optional Claude Code hook described in [tmux and the desk](tmux-and-desk.md#keeping-the-lead-prompt-after-clear).
