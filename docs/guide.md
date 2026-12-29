# The Arbor guide

Your first hour with Arbor, in the order you will need it. `j` and `k` scroll, `Space` goes down a page, `Esc` goes back.

## What Arbor is

Arbor is one list of every coding agent you run, so you can keep several going at once and see which one is waiting on you. It works the same way with Claude Code, Codex, OpenCode, Grok Build, Antigravity and Muse Code. Each agent is the program itself, running in its own tmux session, so it keeps working whether Arbor is open or not.

The left side is the list: your projects, and the agents under each one. The right side shows the agent you opened. The line at the bottom names the keys that work on the row you are on.

## Starting your first agent

1. Run `arbor` inside a git repository. That folder becomes your first project. Arbor opens on Home; `Enter` on agents (or `Esc`) goes to the list.
2. Press `c`. A small picker opens with a suggested program, model and permissions. `Enter` takes them.
3. Keep the suggested name, or type your own, and press `Enter`.

The agent starts in its own git worktree: a copy of your repository on a branch of its own, so its edits stay apart from the files you are working on until you bring them back. A worktree keeps the work apart but is not a sandbox: the agent can still do whatever its program's permissions allow. It shows up in the list with a capital letter in front of its name, such as `F`.

## The trust question

The first time an agent starts in a folder, every program except OpenCode asks whether you trust that folder, and the agent waits until you answer.

- Claude Code: wait until its row says "asks" (it shows "work" for a few seconds first), then press `A` then `1` to trust the folder. (`2` says no, and the agent stops.)
- Codex, Grok Build, Antigravity and Muse Code: Arbor never answers this for you. Press `Enter` to show the agent and answer in its own screen.
- OpenCode does not ask. It also does not ask before it edits files or runs commands, unless its settings say so, and the picker says so.

## Sessions you already have

If you already use Claude Code, the very first `arbor` may ask, before its screen opens, whether to bring in the folders and Claude Code sessions you already have. This looks only at Claude Code for now. `n` skips it; "arbor setup" asks again any time.

## Showing an agent and talking to it

`Enter` on an agent's row, or its capital letter, shows the agent beside the list. Your typing then goes straight into it, like any terminal.

To come back to the list, use tmux's key for moving between panes. In plain tmux that is Ctrl-b, then the left arrow; Arbor names yours in the bottom line. `Esc` on the list puts the agent back.

You don't have to open an agent to talk to it. `r` on an agent's row opens a small reply box: type your message, press `Enter`, and Arbor types it into the agent for you.

One surprise to know about: in a Claude Code agent, the left arrow at an empty input box moves the conversation to the background and shows Claude Code's own list of agents. The agent keeps working and keeps its row in Arbor. Press `Esc` in that list to bring the conversation back, or `Enter` on it to open it there. See [A conversation moved to the background](reference/agents.md#a-conversation-moved-to-the-background).

## When an agent asks you something

When an agent asks you something, it moves to the "needs you" part at the top of the list, and `W` jumps to the next one. Then `r` answers in words, and on a Claude Code, Codex or Grok Build agent `A` then a digit picks an option of a numbered question, such as a permission prompt. Some questions Arbor never answers for you: the trust question of every program but Claude Code, and any question an OpenCode, Antigravity or Muse Code agent asks. The right side then says to answer in the agent's own screen, and `Enter` shows it.

The backtick key, `` ` ``, flips back to the agent you had open before.

## The inbox

`Tab` switches the left side to the inbox: everything that waits on you, across every project, in one list. That is agents that need you, requests from a project's lead, open pull requests, and flags such as an autopilot run that stopped. `Enter` shows the item's agent, `r` and `A` answer as on the list, `o` opens a pull request in your browser and `x` puts an item away. `Tab` again goes back to the list.

## Ending a stretch of work

When an agent has finished a piece of work, or its conversation has grown long, `:close` on its row ends that stretch cleanly. Arbor asks the agent to save its notes and commit its work, waits until it has, and starts it again as a new conversation with the same name, identity and folder, and tells it where it left off. The old conversation stays on disk.

It works for every program. Claude Code runs your own /close command if you have one, and Arbor's own wrap-up otherwise; the others always get Arbor's wrap-up. It works on an agent Arbor started. Antigravity can be closed only when Arbor started it in a worktree of its own, and Codex only once Arbor knows its conversation, which is after its first answer.

## Surviving a restart

When your computer or tmux restarts, the agents stop with it. Open Arbor again: their rows say they were stopped by a restart, and `R` brings them all back after one question, each carrying on with its own conversation (an Antigravity agent only when it ran in a worktree of its own). `w` on a single row brings back just that agent.

## Settings

`,` opens Settings. It has six tabs:

- Agents: what a new agent gets, such as its model and permissions.
- Theme: how Arbor looks.
- Alerts: when Arbor gets your attention.
- Autopilot: what agents working on their own may do.
- MCP: the extra tools your agents get.
- Advanced: plumbing most people never touch.

`[` and `]` switch tabs, `j` and `k` move, and `Enter` or `Space` changes the row you are on. `/` searches every setting by name. Every change is saved at once, and the right side explains each row. `Esc` closes Settings.

## Seeing what each turn changed

`D` on an agent's row shows what it changed. Press `D` again until the pane shows its turns, one for each time the agent worked. `Tab` puts your keys in that pane, `[` and `]` move between turns, and `u` undoes the turn shown after a preview, writing nothing until you press `y`. `Esc` gives your keys back to the list.

## MCP servers

MCP servers are extra tools an agent can use, such as one for GitHub or a database. Arbor keeps one list and hands it to every Claude Code, Codex, OpenCode and Muse Code agent it starts. Grok Build and Antigravity keep their own list, and the tab shows the line that adds a server there. `:mcp` opens the MCP tab of Settings.

## Projects, worktrees and branches

A project is a folder Arbor knows about, usually a git repository, and every project is on the list at once. `:project` opens the Projects page, where you can add, rename or remove one. An agent you started yourself, outside Arbor, shows up under Other, and `a` on its row adds its folder as a project.

Three keys move an agent's work along:

- `b` branches an agent: a second agent, in a second worktree, tries another way.
- `u` folds a branch back into the agent it came from, after you confirm.
- `P` ships an agent's work: it commits, pushes and opens a pull request.

`w` pauses an agent and later brings it back. Branching works on Claude Code, Codex, OpenCode and Grok Build agents for now, and folding on Claude Code, Codex and OpenCode agents; Arbor says so on the others.

## Quitting and coming back

`q` quits Arbor. Your agents keep running in tmux; open Arbor again and they are all back on the list.

## Words Arbor uses

- Project folder: the repository you ran `arbor` in. Your own files live there.
- Worktree: a second copy of the same repository, in its own folder and on its own branch, where an agent works. When you name a new agent, `Enter` starts it in a new worktree and `Ctrl+F` starts it in the project folder itself, on your files.
- Lead: the one agent of a project you mainly talk to. `:lead` on an agent's row makes it the lead, whichever of the six programs it runs.
- Brief: a short file per project, kept by the lead. Agents Arbor starts there are told to read it, on any of the six programs. `:brief` shows it.
- Identity: a job you write down once, in a small file: its prompt, its model and which program runs it. `:identities` lists them, and `n` there makes one.
- Worker: an agent that does one task and reports back to the agent that asked for it. Save one on the Identities page (`n`, then `4`) with a line on when to use it, for one program or for any. Your lead then sees it in the team file and can ask for it by name, and you say yes to each start unless you changed that in Settings. Claude Code, Codex, OpenCode and Muse Code agents also get it as a subagent of their own from their next start. Arbor hasn't built that part for Grok Build and Antigravity yet; asking for the worker works there too. One worker is there from the start, called Worker: open it on the Identities page to let it take the place of the helper each program brings along, with a model and effort for each program. It is off until you say yes.
- Team: a file per project listing who works there and what each agent is for. `:team` shows it.

## Finding your way

- `~` opens Home: what needs you, and every place to go.
- `?` lists every key that works where you are.
- `:` opens the palette. Type a few letters, such as `:search` or `:pipeline`, and `Enter` runs the best match.
- `:search` finds where something was said, in your Claude Code and Codex agents' conversations (other programs' are not searched yet).
- `:pipeline` draws a project's agents and their work as a diagram.

## Hotkeys

<!-- hotkeys -->

## The full reference

This guide covers the basics. Every key, command and setting is described in the reference pages in Arbor's source code, in its `docs/reference` folder: agents.md for agents and each program, settings.md for Settings, views-and-keys.md for every key, and mcp.md for MCP servers.
