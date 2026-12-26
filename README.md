# Arbor

![A list of five coding agents working in Arbor. One gets stuck on a question and comes to the top of the list, it is answered with a few keys without being opened, and it goes back to work.](docs/reference/arbor-demo.gif)

The demo is an animation: Arbor's screens are captured from the real program, the agents' screens are redrawn, and it's sped up with the waiting cut out.

Arbor is a desk for the coding agents you run in tmux (Claude Code, Codex, OpenCode, Grok Build, Antigravity and Muse Code). It keeps one list of every agent, puts the ones waiting on you at the top, and opens any of them beside the list with one key, so you can run several agents at once without losing track of who is stuck, who is done and who is still working.

Every agent stays its own normal program (`claude`, `codex`, `opencode` and so on) in its own tmux session. The agents keep working when Arbor is closed, and you can always attach to one yourself. Arbor watches them, and starts, stops or types into one when you press a key. It also types without a key press in a few cases, such as passing on a message one agent sent another; [Safety](docs/reference/safety.md#other-sessions-and-other-programs) lists them all. An agent of any of the six programs can be a project's lead and gets a reminder when its brief goes stale (outside Claude Code, only when Arbor started it). Autopilot works with Claude Code, Codex and OpenCode so far.

Home, the first screen (`~` brings it back):

```
      ▄█▄                     ██
      ▀█▀       ▀▀▀▀██ ██▄▀██ ██▀▀██ ██▀▀██ ██▄▀██
    ╱  │  ╲     ██▀▀██ ██     ██  ██ ██  ██ ██
  ▄█▄ ▄█▄ ▄█▄   ██▄▄██ ██     ██▄▄██ ██▄▄██ ██

  ● 1 agent needs you: fix-login

   > agents      all sessions by project
     inbox       requests, pull requests, and flags
     projects    project workspaces
     pipeline    work in flight, step by step
     search      find what was said, in every conversation
     guide       getting started
     settings    preferences
     identities  agent identities
     usage       session usage

  ──────────────────────────────────────────────────────────────────────────────
  ↑↓ move   Enter open   Tab inbox   W who needs you   ? keys   Esc to the list
```

The list, with three agents in one project. `fix-login` is asking a question, so it is also pinned under "needs you":

```
╭ arbor · 3 agents · inbox 1 ────────────╮╭ welcome ───────────────────────────────────────────────────────────────────╮
│ needs you · 1                          ││                                                                            │
│ J ◐ fix-login                  web-app ││ Nothing open yet.                                                          │
│                                        ││                                                                            │
│ web-app                                ││ ↵   open the agent under the cursor                                        │
│ J ◐ fix-login                     asks ││ W   jump to the next agent that needs you                                  │
│ F ○ add-search                    idle ││ c   start a new agent                                                      │
│▎K ○ update-docs                   idle ││                                                                            │
│     “ok: update the docs”              ││ The agent opens here, in its own terminal.                                 │
│                                        ││ New here? ~ opens Home, with a guide.                                      │
│                                        ││                                                                            │
╰────────────────────────────────────────╯╰────────────────────────────────────────────────────────────────────────────╯
 Replied to update-docs
```

(Both captured from Arbor itself in a throwaway tmux server, with a sample project and the test suite's stand-in for `claude`, which answers "ok: ...".)

## Requirements

- macOS or Linux.
- `tmux`. Arbor needs tmux 3.2 or later; it is tested with 3.6b. Arbor runs inside tmux and shows an agent by moving its tmux pane beside the list. Started without tmux, Arbor offers to install it.
- At least one supported agent program, installed and signed in: Claude Code (`claude`), Codex (`codex`), OpenCode (`opencode`), Grok Build, Antigravity or Muse Code. Arbor does not need Claude Code. With only another program installed, Arbor starts as usual and `c` starts the programs you have.
- `git` (each agent gets its own worktree), and `gh` if you want Arbor to open pull requests.

A few things depend on a program: Arbor's own short jobs (fold, ship and finish summaries, reviews) run on Claude Code, Codex or OpenCode, whichever you pick in Settings; Claude Code agents are listed only while `claude` is on your PATH; and `:close` works on all six programs, with your own `/close` for Claude Code and Arbor's own wrap-up for the others (some of them only on an agent Arbor started in its own worktree). If you have your own `/close` command in Claude Code, Arbor uses yours ([contrib/skills/close](contrib/skills/close/SKILL.md) is an example).

## Install

Mac with Apple silicon, with Homebrew (it brings tmux; update with `brew upgrade arbor`):

```
brew install michaelnkr808/tap/arbor
```

or, on any Mac and on Linux:

```
curl -fsSL https://arborcli.dev/install.sh | sh
```

That address redirects to `scripts/install.sh` in this repository. The script downloads the newest release for your computer (macOS or Linux, Intel/AMD or ARM), checks it against the release's checksums and puts `arbor` in `~/.local/bin`. It never uses `sudo` and never edits your shell's files: if that folder isn't on your PATH, it prints the one line to add. To update, run `arbor --update` (or the same line again). For another folder, end the line with `| sh -s -- /path/to/folder` instead of `| sh`. Without curl, start it with `wget -qO-` instead of `curl -fsSL`. To remove Arbor, delete the `arbor` file.

With Go (the version in `go.mod` or newer), you can build it instead:

```
go install github.com/michaelnkr808/arbor/cmd/arbor@latest
```

This puts `arbor` in `$(go env GOPATH)/bin`. If your shell can't find `arbor` afterwards, add that folder to your PATH. Keep only one copy of Arbor.

## Your first five minutes

1. Open a terminal in a git repository and run `arbor`. If you are not in tmux, Arbor starts tmux for you. Arbor opens on Home: press `Enter` on agents to go to the list. (If you already use Claude Code, the very first start may ask whether to bring in your existing sessions. `n` skips it.)
2. Press `c` to start an agent. Press `Enter` to take the suggested settings, then `Enter` again to keep the suggested name. The agent works in its own copy of your repository, on its own branch, so its edits stay apart from your own checkout until you bring them back. That keeps the work apart but is not a sandbox: the agent can still do whatever its program's permissions allow.
3. Press `Enter` on the agent's row to open it beside the list. Your typing now goes into the agent. To get back to the list, use tmux's key for moving between panes (in plain tmux, `Ctrl-b` and then the left arrow). Arbor shows yours at the bottom of the screen.
4. To send an agent a message without opening it, press `r` on its row, type, and press `Enter`.
5. When an agent asks you something, it moves to the top of the list, and `W` jumps to it. Press `Enter` to open it and answer there; a numbered question of Claude Code, Codex or Grok Build you can also answer from the list with `A` and then the number. The first question is often whether the program trusts the folder. For Claude Code, wait until the agent's row says `asks` (it shows `work` for a few seconds first), then press `A` then `1`. Codex, Grok Build, Antigravity and Muse Code you answer in the agent's own screen, and OpenCode doesn't ask.
6. `q` quits Arbor. Your agents keep running, and they are all back on the list when you open Arbor again. If your computer restarts, the agents stop with it: open Arbor and press `R` to bring them back.

If you get lost, `?` lists the keys that work where you are, and `~` opens Home, which has the guide.

## Learn more

- [The Guide](docs/guide.md): your first hour, in plain words: trusting a folder, the inbox, ending a stretch of work with `:close`, and what to do after your computer restarts. It is also built into Arbor: `~`, then guide.
- [docs/reference](docs/reference): every view, key, command and setting. Start with [Views and keys](docs/reference/views-and-keys.md) and [Agents](docs/reference/agents.md).
- [MCP servers](docs/reference/mcp.md): one list of MCP servers for Claude Code, Codex, OpenCode and Muse Code agents (Grok Build and Antigravity keep their own), and Arbor's own tools for agents. `arbor mcp` and the MCP tab in Settings manage it.
- [What each turn changed, and undo](docs/reference/branches.md#turns): `D` on an agent shows its folder turn by turn, and `u` undoes a turn after a preview and your `y`.
- [What each program can do](docs/reference/programs.md): what differs between the six programs, and what is not built yet.
- [Safety](docs/reference/safety.md): what Arbor writes, and where, and what it does outside your machine.
- [Identities](docs/reference/roles.md): the Lead, Worker and other identities Arbor writes for you, and how to edit them.
- [Your own commands](docs/reference/your-commands.md): palette words of your own that run your scripts on the agent under the cursor.

## Safe by default

Claude Code, Codex, Grok Build, Antigravity and Muse Code agents start in their program's own permission mode: skipping its permission prompts is something you turn on yourself. That is not always asking first: Codex edits files and runs commands inside its sandbox without asking, and asks to go outside it. Grok Build starts in auto-review, where it checks each call itself and much routine work runs without a question (`Shift+Tab` inside it switches); it reads your Claude Code settings too, and `bypassPermissions` there means it asks nothing. Muse Code starts in its Auto-review mode. Antigravity makes file edits, and may run commands it considers safe, without asking. OpenCode does not ask before it edits files or runs commands unless its own settings say so, and Arbor tells you that when you start one. Arbor takes no API keys and strips them from everything it starts, except OpenCode: it runs on your own login and keys, so it keeps them and can bill those accounts. It never merges, pushes or force-pushes on its own: `P` (push and open a pull request) and a fold (merge) happen only after you press `y`.

The autopilot, an agent that works on its own while you are away, is opt-in: nothing starts it but you. When it opens a pull request, Arbor can have Codex (when it is installed) review it and post that review as a comment on the pull request; it is off for a new install, and you turn it on with "Review autopilot PRs" in Settings. `arbor check N` posts the same kind of comment when you or a lead agent run it. [Safety](docs/reference/safety.md#outward-actions) lists every action that leaves your machine.

## Development

Run `scripts/check.sh` before you push; CI runs it on every pull request that is not a draft. See [CONTRIBUTING.md](CONTRIBUTING.md) and [Development](docs/reference/development.md). To report a security problem, see [SECURITY.md](SECURITY.md).

## License

MIT. See [LICENSE](LICENSE).
