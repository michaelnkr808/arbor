# Projects and Personal

How Arbor holds many projects, what Personal is, and the Projects page with its keys and refusals. Where the saved files live is on the [data files](data-files.md) page.

## Projects, Personal and the Projects page

One Arbor holds many projects, and none of them is "open": every project in
the list behaves the same, and the list shows them all at once, by name. A
project is a folder: start Arbor in a folder and it adds that folder's project
to the list the first time. Each
project has its own list of agents and its own saved state. There is also a
built-in project called Personal, which has no folder. It is what opens when
you start Arbor in your home folder. Agents cannot be started in Personal,
since there is no folder to start them in.

**The list.** Every listed project has a heading on the list, with agents or
without, in one order: by name (capitals aside), or the order you gave them
with `s` on a heading (see [The order of the list](agents.md#the-agents-list-and-claude-code-sessions)),
a project inside another one's folder right under it. An empty project is just its heading. Personal
shows only while it has agents, since nothing can be started in it. Before you
move, the cursor starts on the first agent that needs you, in any project;
with none, on the first agent; with no agents at all, on the first project's
heading. After `c` starts an agent the cursor goes to the new agent's row and
stays on it once the agent is listed.

**The Projects page.** Type `:project` (a few letters, then Enter), or pick
Projects on Home, to open it: every project in the same order as the list, each
with its folder (your home folder is shown as `~`). No project is marked.

| Key | Action |
| --- | --- |
| `Enter` | Go to the project on the list: the page closes and the cursor is on its heading (a folded project opens) |
| `c` | Start an agent in the project: the page closes and the picker opens for it |
| `a` | Add a folder (type a path; `~` works; it must be an existing folder). It is on the list at once. |
| `r` | Rename the project |
| `d` | Remove the project from the list, after a y/n (not Personal). The question says what happens: its running agents move to Other, and its paused and stopped agents leave the list (R can't restore them) until the folder is added again. Nothing is deleted. |
| `Esc` | Close the page |

`:project NAME` goes straight to that project on the list, and `:project add
PATH` adds a folder and goes to it.

Every key and command on an agent acts in that agent's own project: a fold, a
ship, a pause or a resume, a pause with `p`, a delete, the stop or resume of an
agent Arbor did not start, each step of a `:restart` run, a `:close`, a
restore and a review each record their answers (and their daily-log lines) in
their own agent's project, whatever you do meanwhile.

**The window's own project.** Behind the screen a window still starts from the
project of the folder it was started in: its saved agents are read first, and
a command with no row to go by (`c` with the cursor on nothing, say) uses it.
Nothing on screen shows it. Removing it from the list is allowed like any
other project: the window then uses Personal for that, quietly (if saving its
records first fails, nothing is removed and the page says why).

**Every project's records.** Arbor holds the saved agents of every project in
the list (Personal too): it reads
each project's `session.json` at start, reads a project added later when the
next poll sees it, and lets go of a removed one. Each poll keeps every
project's records: a record for each agent Arbor started, each agent's state
and end, and the "stopped by a restart" rows. A project whose `session.json`
can't be read is left alone, file untouched, and a change in it says why in
plain words; the other projects carry on, and the file is read again on each
poll until it can be.

A quiet poll (nothing changed) costs, per project in the list, one read of its
`session.json` (to see whether another window changed it) and one take and
release of its lock; nothing is written. A project is changed under its own
lock, one project at a time (a window never holds two projects' locks), and
all the waits for project locks while one message is handled share one wait
of a few hundred milliseconds, so many projects never add up to a stall.

Several Arbor windows can run at once, and every window keeps every project's
records. Each change to a project's saved agents (`session.json`) is made and saved under the project's
lock (`projects/<id>/lock`), which a window holds only while it handles that one
change; before it acts, it first takes in whatever another window saved. When
the lock can't be had within a few hundred milliseconds (another window is
stuck, or an older Arbor that keeps the lock while it has the project open has
it), the change is refused with "Another Arbor window is changing <name>, so
<key> did nothing", and nothing of it is done. Text typed into an open
box is always taken; what would change the project is still refused, such as sending a reply; Esc still closes the box, and a box for an agent on another computer takes every key. Moving, showing an
agent, going to a project, quitting and keys on another project's agents still
work then, and the poll still
lists the agents but leaves that project's saved records alone until the lock
is free; the other projects' records are kept as usual, and `R` still restores
their stopped agents (the held project's are refused with the reason). A change Arbor makes
in any project (a restore with `R`, a key on one of
its agents) is refused for that project the same way, with its own reason. A
result of something Arbor already did (an agent started, stopped or restored)
waits until the lock is free and is recorded then, in the order it came; the
bottom line says how many wait. At quit Arbor waits a little longer to record
them, and when it can't, says on exit how many changes it could not record:
those agents keep running (or stay stopped) without Arbor's record of them.
A restore is claimed per agent when `y` is pressed, so two windows never
restore the same agent: the second says it is being restored in another Arbor
window, or finds it already restored. A finished restore is recorded only on
the agent it was started for (the same conversation, tmux session and recorded
process); if another window removed or replaced that record meanwhile, Arbor
records nothing and says so, and the restored agent runs on as one Arbor did
not start.

Adding your home folder, `/`, or anything inside a `.git` folder is refused; start
Arbor in your home folder to get Personal. If you start Arbor with `--session`,
the project whose records that file holds can't be removed in that run.
Arbor also refuses its own data folder as a project.

## Project groups

A project whose folder is inside another project's folder is that project's child. The list draws it under its parent, one step in, and briefs flow between them: agents in the child are told to read the parent's brief too, and the parent's lead is told where the children's briefs are. Nothing is configured: Arbor works it out from the folders each time. See [Agents](agents.md#the-agents-list-and-claude-code-sessions) for the list and [the brief](agents.md#the-project-lead-and-its-brief) for the prompts.

### A folder of projects with one manager

Say `~/work` holds `app` and `api`, and you want one manager agent that keeps the big picture while each project has its own agents.

1. Add the parent folder: `:project add ~/work`.
2. Add the projects inside it the same way: `:project add ~/work/app`, then `:project add ~/work/api`. On the next refresh they show under `work`, one step in.
3. Put the cursor on `work`'s heading and press `c`. Pick what to start, and at the name question type `manager` and press `Ctrl-F`, so it runs in `~/work` itself and not in a new worktree.
4. With the cursor on the manager's row, run `:lead`. It is now `work`'s lead and gets a `◆`.
5. Ask the manager to write the brief (or press `e` on `work`'s heading and write it yourself).

From then on every agent you start in `app` or `api`, on any of the six programs, is told where `work`'s brief is and to send additions to `manager`. When you restart the manager (`:restart`), its prompt lists `app` and `api` with the paths of their briefs. Give `app` a lead of its own the same way and its agents read both briefs, `app`'s first.
