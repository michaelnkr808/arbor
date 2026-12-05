# Contributing

Thanks for helping with Arbor. It is a Go program, so you need Go (the version in `go.mod`), `tmux` and `git`. The tests start their own private tmux servers; they never touch yours.

Before you open a pull request, run:

```
scripts/check.sh
```

It runs gofmt, `go vet`, the exhaustive analyzer, the race tests with every AI key variable unset, and the scenario suite (the real Arbor in a private tmux with a stand-in for `claude`). CI runs the same script on every pull request. No test talks to a real model.

What a good pull request has:

- One change at a time, with a short description of what it does and why.
- For a bug fix, a test that fails without the fix.
- For a change to live behaviour, a note on how you tried it: after a restart and `R`, with two Arbor windows open, with an agent shown beside Arbor, with an agent of another project, and after quitting and reopening Arbor. Say which apply.
- For a bug in an everyday flow, a scenario in `internal/scenario`.

The full guidelines, how to run one test, the live tests, and how to add a scenario are in [Development](docs/reference/development.md). For a large change, open an issue first so we can agree on the shape before you write the code.

Never run tests or experiments against your real tmux sessions, `~/.claude` or Arbor home. Use a private tmux server (`tmux -L <name>`) and a throwaway Arbor home (`--config-dir`).

By contributing you agree that your work is released under the [MIT license](LICENSE).
