# Contributing

Thanks for helping with Arbor. It is a Go program, so you need Go (the version in `go.mod`), `tmux` and `git`. The tests start their own private tmux servers; they never touch yours.

## Every program is first class

Arbor is a desk for coding agents, not a Claude Code tool with extras. Claude Code, Codex, OpenCode, Grok Build, Antigravity and Muse Code are equals. Design every feature, setting, message, doc line and test for "an agent program" first, then let the programs table (internal/programs) say what each one can do. When a program can't do something, say plainly what is missing, and read that program's own docs or --help before calling it a limit: usually it means Arbor hasn't built it yet. No Claude-only defaults, labels or wording unless the feature truly depends on Claude Code, and then the plan says so. A change is reviewed and tested on every program it touches, not only on Claude Code.

Before you open a pull request, run:

```
scripts/check.sh
```

It runs gofmt, `go vet`, the exhaustive analyzer, the race tests with every AI key variable unset, and the scenario suite (the real Arbor in a private tmux with a stand-in for `claude`). Open the pull request as a draft while it is being reviewed and fixed, and run `scripts/check.sh` locally in that time. Mark it ready for review when it is finished. The checks run on GitHub on every pull request that is not a draft, and on main: the same script, in parts side by side. No test talks to a real model.

What a good pull request has:

- One change at a time, with a short description of what it does and why.
- For a bug fix, a test that fails without the fix.
- For a change to live behaviour, a note on how you tried it: after a restart and `R`, with two Arbor windows open, with an agent shown beside Arbor, with an agent of another project, and after quitting and reopening Arbor. Say which apply.
- For a bug in an everyday flow, a scenario in `internal/scenario`.

The full guidelines, how to run one test, the live tests, and how to add a scenario are in [Development](docs/reference/development.md). How a release is made is in [Releasing Arbor](docs/releasing.md). For a large change, open an issue first so we can agree on the shape before you write the code.

Never run tests or experiments against your real tmux sessions, `~/.claude` or Arbor home. Use a private tmux server (`tmux -L <name>`) and a throwaway Arbor home (`--config-dir`).

A new, empty Arbor home meets the first-run offer: before its screen starts, plain `arbor` asks whether to bring in the Claude Code work it found, and that question would swallow scripted keys. Write the "no" answer into the throwaway home before the first start:

```
mkdir -p "$HOME_DIR" && printf '{"answer": "no", "at": "2026-01-01T00:00:00Z"}\n' > "$HOME_DIR/setup-offer.json"
```

(`$HOME_DIR` is what you pass to `--config-dir`.) Never answer `y` in a test home whose scan can see your real Claude folder or your real claude processes: the checklist would offer your real sessions, and ticking one can make that test Arbor take it over or resume its conversation.

By contributing you agree that your work is released under the [MIT license](LICENSE).
