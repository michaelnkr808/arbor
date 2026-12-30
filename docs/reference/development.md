# Development

How to build and test Arbor.

## Build and run

From a clone of the repository, `go install ./cmd/arbor` installs the program, and `go build -o arbor ./cmd/arbor` builds it into the current folder. `arbor --version` says `dev` for such a build (or the release's number, when the clone sits on a clean checkout of its tag) and the release's number for a downloaded one. A build from a clone never looks for new versions. The README has the one-line install, which needs no Go.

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

The stand-in draws the screens Arbor reads (the input box, a permission question, the folder-trust question, "esc to interrupt" while it works) and keeps the files Arbor reads: the `claude agents --json` list, the session card and the transcript. A message with the word "permission" in it makes it ask a permission question; one with the word "choose" makes it ask Claude Code's plain choice question (the plugin question, "1. Not now 2. Turn it on 3. Chat about this"; a digit chooses and it answers "Chose: ..."), the kind Arbor offers to answer in several agents at once; `/close` writes a closing summary; `/exit` quits; the left arrow at an empty box moves the conversation to a background session with a process of its own (`Enter` opens it in the pane, `Esc` brings it back, `claude stop ID` ends it; one background service, a child of the first agent that moved, runs them all; `/clear`, `/compact` and `/resume ID` put the terminal in another conversation; the files `stop-refuses`, `parked-listed`, `parked-id-stays` and `copy-stays` in `.fakeclaude` change how it behaves); anything else is answered "ok: <message>". `Desk.AskTrust` makes new agents ask the folder-trust question first. Every desk's HOME has a `close` skill in `.claude/skills`, so `:close` types `/close`; `Desk.NoCloseCommand` takes it away, and `:close` then pastes Arbor's own wrap-up (the stand-in answers it "ok: ...").

Run one scenario:

```
go test ./internal/scenario -run TestRestartDrill -count=1 -v
```

Under `-race` (as `scripts/check.sh` runs it) Arbor itself is built with the race detector too. `ARBOR_SCENARIO_ROOT` names the folder the throwaway worlds are made in (default `/tmp`); check.sh points it at a folder of its own, so its trap stops every leftover tmux server even after a hang or a Ctrl-C, and runs the suite with a 25-minute `-timeout`. `ARBOR_SCENARIO_KEEP=1` keeps the test's folder (Arbor home, HOME, the stand-in's call log in `home/.fakeclaude/calls.log`) for a look afterwards; the processes are still stopped. A failed wait prints every pane's screen and the stand-in's last calls.

Nothing a scenario starts outlives the test binary. Each desk has a watchdog, a second copy of the test binary that holds one end of a pipe while the test binary holds the other. When the test binary ends for any reason (its own cleanup, a SIGKILL of it, a timeout panic, Ctrl-C), the pipe closes. A SIGKILL of `go test` alone does not end the test binary: it runs on until its tests finish or its own `-timeout` hits, and the pipe closes then. Once it closes, the watchdog stops the tmux servers whose sockets are in that desk's folder, every process below them and every process in their process groups (a process that left its pane keeps its group), each one checked again by its start time right before the kill, and removes the folder. It touches nothing else: a server only by its socket path in the desk's folder, a process only through that desk's servers, never by its command line. `TestNothingOutlivesAKilledTestBinary` proves it by killing a child test binary with one desk and waiting until none of the desk's processes is left.

Waits scale with how busy the machine is. Before the first scenario, the suite times the process list Arbor reads (`ps -axww` with start times and command lines), one tmux round trip, and reads the load average, and prints one line such as `scenario waits x2.40: ps of 812 processes took 600ms, a tmux round trip 2.1ms, load 18.3 on 12 cores; a wait lasts up to 1m12s`. A wait lasts 30 seconds times that factor (`Timeout`; `Budget` scales any other wait), the factor at most 4 and never so large that a wait would come near a quarter of `go test`'s own `-timeout`. A wait that runs out still fails with what it waited for and every pane's screen. A test that needs an agent at work for a while types `WORK-UNTIL-<word>` to the stand-in and releases it when it is ready (`keepBusy`), never a number of seconds of work.

`scripts/check.sh` runs at most 6 scenarios at once with a 25-minute `-timeout`. When the machine was already busy as the script started (a load average above half the cores, read before the first step, since by the scenario step the load is mostly the script's own race tests), it runs no more than the cores the load leaves idle, at least 2, and raises `-timeout` to match (75 minutes at 2 at once), and says on one line what it chose and why, such as `scenarios: -parallel 2 -timeout 75m (load 21.27 on 12 cores; -parallel 6 -timeout 25m on a quiet machine)`.

Its unit step (`go test -race` of every other package) runs with a 25-minute `-timeout` rather than go test's default 10 minutes, since `internal/app` alone takes close to 10 minutes with `-race` on a calm Mac and about 20 on a GitHub runner. When the machine was busy as the script started (the same load reading, above half the cores), the limit is 25 minutes times the load over half the cores, at most 60, said on one line such as `unit tests: -timeout 53m (load 12.60 on 12 cores; -timeout 25m on a quiet machine)`.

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
- `scripts/check.sh` is the one command to run before calling work done. It runs gofmt, `go vet` (also with the `live` tag), the exhaustive analyzer (a pinned release), `go test -race` with the AI key variables unset and then the scenario suite, and says which step failed. GitHub runs the checks on every pull request that is not a draft, and on main; on main it also runs the unit parts on macOS. It runs the script in parts side by side: `--only rest` (everything above the scenarios for every other package, then a share of `internal/app`'s tests in a `go test` run of its own), `--only app-1`, `--only app-2` and `--only app-3` (the other three shares of those tests) and `--only scenarios`. `rest` runs with `-run` the tests whose name starts with C, D or E. `app-1` runs with `-run` the others whose name ends in a, b, c, e or f, `app-2` with `-run` the others whose name ends in r, s or t, and `app-3` runs everything else with `-skip` on all three patterns, so a new test is always in exactly one and the tests of one feature, which start with the same words, are spread over the shares. `--only unit` is `rest`, `app-1`, `app-2` and `app-3` in one run.
- `scripts/release-check.sh VERSION --out FOLDER` builds what a release offers for download: one archive each for macOS and Linux, on Intel/AMD and ARM, and `SHA256SUMS`. The same commit gives the same bytes. `scripts/install.sh` is the installer the README names; its tests run it against a local server with made-up archives, and the `downloads` job of the checks installs the real ones in containers without Go. [Releasing Arbor](../releasing.md) has the steps of a release.
- `scripts/break-check.sh` breaks Arbor on purpose. Each file in `scripts/breaks` is a small patch that breaks one promise, such as never typing into the wrong agent, and names the tests that must notice. The script works in a scratch copy of the last commit: the tests must pass there, then fail with the break in. A break whose tests stay green needs a new test; a break that no longer applies is an error, so write it again for the new code. `scripts/break-check.sh NAME` runs one. Run it by hand before a release; pull requests don't run it.
- `contrib/hooks/arbor-lead-prompt.sh` in the repository is the optional Claude Code hook described in [tmux and the desk](tmux-and-desk.md#keeping-the-lead-prompt-after-clear).
