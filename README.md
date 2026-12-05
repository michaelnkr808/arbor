# Arbor

Arbor is a desk for the Claude Code agents you run in tmux. It keeps one list of every agent, puts the ones waiting on you at the top, and opens any of them beside the list with one key, so you can run several agents at once without losing track of who is stuck, who is done and who is still working.

Every agent stays the normal `claude` program in its own tmux session. Arbor only watches, starts, stops and types into them when you press a key, so the agents keep working when Arbor is closed, and you can always attach to one yourself.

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
     guide       getting started
     settings    preferences
     identities  agent roles and crafts
     usage       session usage

  ──────────────────────────────────────────────────────────────────────────────
  ↑↓ move   Enter open   Tab inbox   W who needs you   Esc to the list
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

- macOS.
- `tmux`. Arbor runs inside tmux and shows an agent by moving its tmux pane beside the list. It is tested with tmux 3.6b; other recent versions should work, and older ones are untested.
- Go, the version in `go.mod`, to install it.
- Claude Code (`claude`), installed and logged in. Codex (`codex`) is optional.
- `git` (each agent gets its own worktree), and `gh` if you want Arbor to open pull requests.
- A `/close` command in Claude Code, for `:close`. It is a skill (or command) of your own, in `~/.claude` or the project's `.claude` (a plugin's `/<plugin>:close` doesn't count, since `:close` types a plain `/close`); [contrib/skills/close](contrib/skills/close/SKILL.md) is an example to copy (see [contrib](contrib/README.md)):

  ```
  mkdir -p ~/.claude/skills && cp -R contrib/skills/close ~/.claude/skills/
  ```

## Install

```
go install github.com/michaelnkr808/arbor/cmd/arbor@latest
```

Or, from a clone of this repository:

```
go install ./cmd/arbor
```

Either way `arbor` lands in `$(go env GOPATH)/bin`; add that folder to your PATH if your shell can't find it. `arbor --version` prints the version.

Arbor can take its colours from your terminal. That follows kitty's theme file live (`~/.config/kitty/current-theme.conf`); in other terminals Arbor asks the terminal for its colours once at start. The default is Arbor's own colours. See [Settings](docs/reference/settings.md).

## Your first five minutes

1. Go to a git repository and run `arbor`. Outside tmux it starts a tmux session called `arbor` for itself. The folder becomes your first project, and Arbor opens on Home. `Enter` on agents (or `Esc`) goes to the list.
2. Press `c` to start an agent. A picker opens with a suggested identity, model and permissions; `Enter` takes them, then type a name (or keep the one offered) and press `Enter`. The agent starts in its own git worktree, on its own branch. The first time, Claude asks whether you trust the folder: wait until the agent's row says `asks` (it shows `work` for a few seconds first), then press `A` then `1`.
3. Press `Enter` on the agent's row to show it beside the list. Your typing now goes into the agent, like any terminal. Use your tmux key for moving between panes to get back to the list (Arbor names it at the bottom); `Esc` on the list puts the agent back.
4. You don't have to open an agent to talk to it: `r` on its row types a reply for you. When an agent asks something it moves to the top; `W` jumps to it, and `A` then a digit answers a numbered question.
5. When the agent has finished a piece of work, `:close` on its row runs its `/close` (it saves its notes and commits) and starts it again as a fresh conversation with the same name and folder.

If your computer or tmux restarts, the agents stop with it. Open Arbor again: their rows say `restart`, and `R` brings them all back, each continuing its own conversation.

`q` quits Arbor; the agents keep running. `?` lists the keys that work where you are, and `:` opens the command palette.

Arbor writes a few identities into its home folder's `roles` folder. Lead and Worker are the starter crafts: short, general prompts for a project's lead (start one with `c`, Identity: Lead) and for the workers a lead hands tasks to (the Identities page lists it as Crew worker). Reviewer and Fold are Arbor's own built-in jobs (reviews, summaries). A file already in the folder is never changed, but Arbor still adds each built-in it has not offered before, so an existing roles folder gains the ones it lacks. All of them are plain files you can edit on the Identities page (`:identities`). `:lead` makes an agent the lead of its project: it keeps a short brief that every agent Arbor starts there reads.

## Learn more

- [The Guide](docs/guide.md): your first hour, in plain words. It is also built into Arbor: `~`, then guide.
- [docs/reference](docs/reference): every view, key, command and setting. Start with [Views and keys](docs/reference/views-and-keys.md) and [Agents](docs/reference/agents.md).
- [Safety](docs/reference/safety.md): what Arbor writes, and where, and what it does outside your machine.

## Safe by default

Agents start in ask mode: skipping permission prompts is something you turn on yourself. Arbor takes no API keys and strips them from everything it starts. It never merges, pushes or force-pushes on its own: `P` (push and open a pull request) and a fold (merge) happen only after you press `y`.

The autopilot, an agent that works on its own while you are away, is opt-in: nothing starts it but you. When it opens a pull request, Arbor by default has Codex (when it is installed) review it and posts that review as a comment on the pull request; turn that off with "Codex auto review" in Settings. `arbor check N` posts the same kind of comment when you or a lead agent run it. [Safety](docs/reference/safety.md#outward-actions) lists every action that leaves your machine.

## Development

Run `scripts/check.sh` before you push; CI runs it on every pull request. See [CONTRIBUTING.md](CONTRIBUTING.md) and [Development](docs/reference/development.md). To report a security problem, see [SECURITY.md](SECURITY.md).

## License

MIT. See [LICENSE](LICENSE).
