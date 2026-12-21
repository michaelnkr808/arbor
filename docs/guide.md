# The Arbor guide

A short guide for your first hour with Arbor, in plain words. `j` and `k` scroll, `Space` goes down a page, `Esc` goes back.

## What Arbor is

Arbor is a desk for the coding agents you run in tmux, such as Claude Code and Codex. Each agent is the normal program, running in its own tmux session, so it keeps working whether Arbor is open or not. Arbor watches all of them, puts the ones that need you at the top, and opens any of them beside its list with one key.

The screen is one list on the left: your projects, and the agents under each one. The right side shows the agent you opened. The line at the bottom names the keys that work on the row you are standing on. On the list it ends with `?` for every key, `~` for Home and `:` for more, as far as the window has room.

## Starting your first agent

If you already use Claude Code, the very first `arbor` may ask something first, in the terminal before Arbor's screen: it names the folders you worked in lately and the Claude sessions running now, and asks whether to bring them in. `y` shows a checklist where you tick what to bring in (nothing changes until you say yes there); `n` or `Enter` means not now. It asks only once; running "arbor setup" shows the same checklist any time.

1. Run `arbor` inside a git repository. That folder becomes your first project. Arbor opens on Home; `Enter` on Agents (or `Esc`) goes to the list.
2. Move onto the project's heading with `j` and `k`, then press `c`.
3. A small picker opens, where you can choose an identity, a model, an effort and the permissions. `Enter` takes the choices it suggests.
4. Type a name for the agent, or keep the suggested one, and press `Enter`.

The agent starts in its own git worktree, on its own branch, so its edits stay apart from the files you are working on until you bring them back. A worktree keeps the work apart but is not a sandbox: the agent can still do whatever its program's permissions allow. It shows up in the list with a capital letter in front of it, such as `F`.

The first time an agent starts in a folder, Claude asks whether you trust it. The agent's row says it needs you and the right side shows the question: press `A` then `1` to trust the folder. (`2` says no, and the agent stops.) A Codex agent's trust screen is answered in its own pane: `Enter` shows it beside Arbor.

## Showing an agent and talking to it

`Enter` on an agent's row, or its capital letter from anywhere in the list, puts the agent's own terminal beside Arbor. Your typing then goes straight into it, like any terminal. To come back to the list, use your tmux key for moving between panes (in plain tmux that is the prefix, then the left arrow); Arbor names it in the bottom line. `Esc` on the list puts the agent back where it was.

`Esc` is Arbor's way back. It first does whatever there is to undo: it closes a panel, ends a search, cancels a question or puts the shown agent back. A place you opened from Home goes back to Home. When there is nothing left to undo, `Esc` on the list opens Home.

You don't have to open an agent to talk to it. `r` on its row opens a small reply box: type your message, press `Enter`, and Arbor types it into the agent for you.

## When an agent asks you something

An agent that waits on you moves to the "needs you" section at the top of the list, and the bottom line starts with how many need you. `W` jumps to the next one. Then:

- `r` answers in words.
- `A`, then a digit, picks an option of a numbered question, such as a permission prompt or Claude Code's "Turn on the plugin?" question. When other agents show the very same plugin question or multiple-choice question, Arbor offers the same answer to them too: `y` answers them all, any other key leaves them waiting. Permission prompts are never offered that way: each is answered on its own.
- `Enter` opens the agent if you want to look first.

The backtick key, `` ` ``, flips back to the agent you had open before this one.

## Projects, worktrees and branches

A project is a folder Arbor knows about, usually a git repository. Every project and its agents are on the list at once. Every project shows on the list, by name; none is "open". `:project` opens the Projects page, where `Enter` goes to a project on the list, `c` starts an agent in it, and you can add a folder, rename a project or remove one; `:project add <path>` adds a folder straight away. An agent you started yourself, outside Arbor, shows up under Other; `a` on its row adds its folder as a project.

Every agent Arbor starts gets its own worktree: a separate copy of the repository, on its own branch. That is what lets several agents work at once without stepping on each other. Three keys deal with that work:

- `b` branches an agent: a second agent, in a second worktree, tries another way.
- `u` folds a branch back into the agent it came from, after you confirm.
- `P` ships an agent's work: it commits, pushes and opens a pull request.

`D` shows what an agent has changed, and `w` pauses an agent and later resumes it. On a project's heading, `w` pauses or brings back the whole project. When an agent ends (you type /exit in it, or it crashes), it leaves the project's rows and a line about it goes into Recent, a folded group at the end of the list that keeps today's lines like a logbook: its name, how it ended (finished, stopped, failed or vanished) and when. Open it with `Enter` on its heading. A line there is only a record, so its row says "term" (Arbor has no live agent behind it), `d` says there is nothing to delete and `w` says it has ended; `c` starts a new agent. Only when the agent's pane or its record outlived it does an "ended" row stay under the project, and there `d` forgets it and `w` starts it again.

## The inbox

`Tab` switches the left side to the inbox: everything that waits on you, across every project, in one list. It has up to four parts: agents that need you, requests from a project's lead, open pull requests, and flags (an autopilot run that stopped, for example). `Enter` shows the item's agent, `r` and `A` answer as they do on the list, `o` opens a pull request in your browser and `x` puts an item away. `Tab` again goes back to the list.

`:pipeline` draws one project's agents as a diagram: you, the lead, every specialist and each worker under whoever started it, with each pull request or branch riding the arrow it travels on to review, check, your word and merged. Colour says who needs you, who works and who is idle, and the panel under it lists what got done since you last looked. `j` `k` move between the boxes, `Tab` follows an arrow to the box at its other end, and the list's keys (`Enter`, `r`, `A` and the rest) act on the selected agent with the page still open. `[` `]` change the project, `d` lists everything done, and `e` writes a picture of every project's diagram as SVG and text files in the exports folder under Arbor's home.

`:search` finds where something was said, in the conversations of every agent Arbor knows, newest first: type a few words and press `Enter`, and `Enter` on a result takes you to that agent on the list. What you typed and what the agents answered count; tool output and thinking do not.

## Seeing what each turn changed

Each time an agent starts and stops working, Arbor takes a snapshot of the folder it works in, so you can see what changed during one turn. `D` on an agent's row shows its diff; press `D` again to step through the views until the pane shows the turns. `Tab` puts your keys in the diff, and there `[` and `]` go to the turn before or after the one shown.

`u` undoes the turn shown, and `b` rolls the folder back to before it. Either shows a preview of exactly which files would change, and nothing is written until you press `y`. Arbor refuses when it can't be sure the turn was the agent's alone, while an agent in that folder is working, or when a file has changed since. It never touches your git history, and the undo is itself a turn you can undo. `Esc` gives your keys back to the list. The Branches page of the reference has the details.

## Ending a stretch of work

When an agent has finished a piece of work, or its conversation has grown long, `:close` on its row ends that stretch cleanly. Arbor tells the agent to wrap up, waits until it has saved its notes and committed its work, and then starts it again as a new conversation with the same name, folder and identity. The old conversation stays on disk. On a project's heading, `:close` does this for every agent of the project after one question, a few at a time and the lead last, and `:restart` there restarts only that project's agents.

`:close` works out of the box: Arbor types its own wrap-up message into the agent. If you have your own /close command in Claude Code, Arbor uses yours instead.

## Surviving a restart

When your computer or tmux restarts, the agents stop with it. The next time Arbor opens it marks them "stopped by a restart". `R` brings them all back after one question, and each one carries on with its own conversation. `w` on a single row brings back just that agent.

## Settings

`,` opens Settings. It has five tabs: General, Backends, Notifications, Theme (the look: Arbor's colours or your terminal's, and the accent colour) and MCP. `[` and `]` switch tabs, `j` and `k` move, and `Enter` or `Space` changes the row you are on. `/` searches every setting by name or explanation: type a few letters and `Enter` goes to the one you pick. Every change is saved at once, and the right side explains each row. `Esc` closes Settings (or goes back to Home, when you opened Settings from there). Home has a row for it too.

## MCP servers

MCP servers are extra tools an agent can use, such as one for GitHub or for a database. Arbor keeps one list of them and hands it to each agent when the agent starts. `:mcp` opens Settings on the MCP tab, where `Space` turns a server off or on, `w` chooses which projects get it, and `a` adds one by pasting its definition. Claude Code, Codex, OpenCode and Muse Code agents get the list. Grok Build and Antigravity keep their own, and the tab shows the one line to run to add a server there yourself.

An agent keeps the list it started with. A dim mark after its name on the list says it is out of date, and `R` on the MCP tab restarts those agents after one question, each keeping its conversation. The agent's right pane, when it is not open, says what became of each server it was handed.

Arbor also hands agents a small set of its own tools: they can look at their project, message each other, and ask you for a specialist. They can only ask, and you decide in Arbor. The "Arbor's tools" row in Settings turns them off. The MCP page of the reference has the rest.

## Quitting and coming back

`q` quits Arbor. Your agents keep running in tmux; open Arbor again and they are all back on the list. While a `:close` is under way, or diff notes are not sent, `q` asks first: an agent whose /close already ran is not started again once Arbor is gone, and unsent notes are lost. The terminal's interrupt quits at once, without asking.

## Words Arbor uses

- Project folder: the folder of a project, the repository you ran `arbor` in. Your own files live there.
- Worktree: a second copy of the same repository, in a folder of its own and on a branch of its own. An agent in a worktree can change files without touching your project folder; `u` folds its branch back, `P` ships it.
- New worktree or project folder: when you name a new agent, `Enter` starts it in a new worktree, and `Ctrl+F` starts it in the project folder itself, where it works on your files directly. Outside a git repository the project folder is the only choice.
- Lead: the one agent of a project you mainly talk to. `:lead` on an agent's row makes it the lead. It keeps the brief, and the agents Arbor starts in the project from then on are told to read it.
- Brief: a short file per project, kept by the lead: the goal, what is decided, what is in flight, open questions. `:brief` shows it and `e` edits it.
- Team: a file per project that lists who works there and what each agent is for, so agents hand each other work instead of doing it all themselves. `:team` shows it.

## Finding your way

- `~` opens Home, Arbor's menu over the whole window: what needs you, and the places to go (agents, inbox, projects, pipeline, search, guide, settings, identities, usage), each opened as a page of its own. Arbor opens on Home; `Enter` on agents or `Esc` goes to the list.
- Some places are not on Home's menu and open by their word: `:brief`, `:team` and `:machines`.
- `?` lists every key that works where you are. The Hotkeys section below has them all, by place.
- `:` opens the palette. Type a few letters, such as `:usage`, `:brief` or `:guide`, and `Enter` runs the best match.
- The bottom line names the keys for the row you are on.

## Hotkeys

<!-- hotkeys -->

## The full reference

This guide covers the basics only. Inside Arbor, `?` lists every key that works where you are, and `:` lists every command as you type. Every key, command and setting is described in the reference pages that come with Arbor's source code, in its `docs/reference` folder.
