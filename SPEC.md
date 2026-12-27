# Arbor: spec

What Arbor is today, in short. The details are in [docs/reference](docs/reference). When this page and the code disagree, the code wins and this page is wrong.

## What Arbor is

Arbor is a terminal desk for the coding agents you run in tmux: Claude Code, Codex, OpenCode, Grok Build, Antigravity and Muse Code. It keeps one list of every agent, puts the ones that need you at the top, and opens any of them beside the list.

Every agent is its own normal program in its own tmux session. It keeps running when Arbor is closed, and you can attach to it yourself.

Arbor is not:

- a chat client. You talk to an agent in its own program.
- an API client. It takes no API keys. The agents run on whatever login their programs have.
- a replacement for any of the programs it starts.

## Every program is first class

The six programs are equals. A feature is designed for "an agent program" first, and one table in the code (internal/programs) says what Arbor can do with each. When something is missing for a program, Arbor says so in plain words. [What each program can do](docs/reference/programs.md) lists the differences, and [Agents](docs/reference/agents.md) has each program's conditions.

## The screen

Arbor opens on Home, a menu that also says what needs you. Behind it is the one screen: the list on the left, the agent you opened on the right, and a line of keys at the bottom.

- **The list** has every project as a heading with its agents under it, each with its state. Agents that need you are also pinned at the top.
- **The inbox** (`Tab`) holds agents that need you, requests from leads, open pull requests, and flags such as a stopped autopilot run.
- **The live pane.** `Enter` moves the agent's own tmux pane beside Arbor, and your typing goes into it. Closing it puts the pane back.
- **Pages** cover the window: Settings, Identities, Projects, Pipeline (each piece of work and who has it), Search (where something was said), Usage and the Guide.

Frequent actions are single keys. The rest are words after `:`. The bottom line and the `?` list come from one key table (internal/ui/keytable.go), and tests fail when that table and the keys Arbor handles differ. See [Views and keys](docs/reference/views-and-keys.md).

## Projects and positions

A project is a folder. All projects are on the list at once, and none is "open". A project inside another one's folder is drawn under it. Personal is a built-in project with no folder, and no agent starts there. See [Projects](docs/reference/projects.md).

Three facts describe an agent:

- its **identity**: what it is good at. This is an optional file with a prompt, and it may name a program, a model and an effort. An identity can be for any program. See [Identities](docs/reference/roles.md).
- its **position**: lead, specialist or neither. Arbor keeps this, never the identity file.
- its **project**: where it runs.

A project has at most one lead, and an agent of any of the six programs can be it. The lead keeps the project's brief, a file Arbor makes from a template and never rewrites. Agents Arbor starts in a project with a lead are told where the brief is. A team file, which Arbor keeps, says who works there and on what.

A lead can ask for a specialist, a new identity or a worker. Nothing starts until you approve it in the inbox, except workers when you turned on "Workers without asking" in Settings. An OpenCode worker always waits for you.

## An agent's life

- `c` starts one. In a git repository it gets a worktree of its own inside Arbor's home, on a new `arbor/<name>` branch, unless you choose the project folder.
- `r` sends it a message. If it is working, Arbor holds the message until it is idle.
- `w` pauses it and later resumes the same conversation.
- `R` brings back the agents a computer or tmux restart stopped.
- `:restart` stops idle agents and starts them again in their conversations, so they pick up new settings.
- `:close` ends a stretch of work: the agent wraps up, then starts a new conversation under the same name, with the same identity and folder.
- `d` ends it and takes it off the list. Its worktree and branch stay.

These work on all six programs, mostly on agents Arbor started and with conditions that differ by program.

## Branches, pull requests and review

- `b` branches an agent: a second agent with the same conversation, in a worktree made from a snapshot of the code, uncommitted edits included. `u` folds the branch back after a trial merge and your `y`. `b` works on Claude Code, Codex, OpenCode and Grok Build; Arbor hasn't built it for Antigravity or Muse Code yet. `u` works on Claude Code, Codex and OpenCode; Arbor hasn't built it for Grok Build, Antigravity or Muse Code yet.
- `P` commits, pushes the agent's one branch and opens a pull request with `gh`, after your `y`.
- `D` shows what an agent changed, also turn by turn, and can undo a turn.
- `:review` has a second reader look over a branch. Claude Code, Codex and OpenCode can be that reader.
- `arbor check N` posts an outside review on a pull request, from Codex or a checker of your own.

See [Branches](docs/reference/branches.md) and [Review](docs/reference/review.md).

Arbor's own short jobs, such as the summary of a fold, run on Claude Code or Codex, whichever you pick in Settings, or on OpenCode through an identity. See [Providers](docs/reference/providers.md).

## Autopilot

`:autopilot` hands one agent the work while you are away. The agent decides by itself and logs each decision. Arbor nudges it when it sits idle and never answers its permission prompts. A run ends when the work is done, at its stop time, at a usage or spending limit, or on `:autopilot off`. It works with Claude Code, Codex and OpenCode so far. See [Autopilot](docs/reference/views-and-keys.md#autopilot-autopilot).

## Other machines

`:machine add NAME DEST` shows another computer's agents at the end of the list, over ssh. You can open, answer, close and start agents there. See [Other machines](docs/reference/machines.md).

## Safety rules

The full rules are in [Safety](docs/reference/safety.md). The ones a change must not break:

- Arbor strips AI key variables from what it starts. OpenCode is the exception: it runs on your own login and keys, so it keeps them. A custom outside checker also gets the variables you list under "May read" in Settings.
- Arbor keeps its files, and the worktrees it makes, in its own home folder. Grok Build makes the worktree of a Grok Build agent's branch itself, in its own folder, and Arbor works there only after checking it. In your repository it makes `arbor/*` branches, and it changes a project folder's files only when you confirm a fold or the undo of a turn.
- It never merges a pull request and never force-pushes.
- It types only into a pane it has identified as an agent, after reading the screen. Without a key press it types only the few kinds of message Safety lists.
- It stops an agent it started only after checking that it is the one it recorded, never by name alone. An agent you started by hand can be ended with `d` after your `y`, and then only the process the question named.
- It never edits a program's saved conversations.
- There is no telemetry: nothing about you is sent to Arbor's makers. While it is open, Arbor makes these requests without a key press, and no others of its own:
  - It asks GitHub once a day for the newest version. You can turn this off.
  - It reads your projects' pull requests with `gh`, about every 5 minutes. There is no setting for this; it needs `gh` signed in.
  - It asks Claude for a fresh usage figure when the saved one is over 15 minutes old. You can turn this off.
  - It asks Codex for your plan's limits, about every 2 minutes. There is no setting for this; it needs `codex` logged in.
  - It asks the summary model once what each new agent is for, for the team file. You can turn this off.
  - It has the outside checker read a lead's autopilot decisions log, at most once a day per project. You can turn this off.
  - It keeps an `ssh` connection to each computer you added, until you remove it.

  An autopilot run you started makes a few more. [Safety](docs/reference/safety.md#outward-actions) says what each one sends and how to turn it off.

## Where things are in the code

`cmd/arbor` has the flags and subcommands. The packages in `internal/` to know first:

- `app`: the Bubbletea program, which ties the views together.
- `programs`: what each agent program is and what Arbor may do with it.
- `agentsview`: the list, the `c` picker and reading each agent's state.
- `agentops`: branch, fold, ship, pause, delete, restore and restart.
- `tmuxdesk`: finding, starting, showing and typing into agents in tmux.
- `gitwork`: worktrees, branches and merges.
- `workspace` and `tree`: what Arbor saves on disk.
- `llm`: Arbor's own short model jobs.
- `ui`: drawing, the key table and the theme.
- `scenario`: the end-to-end tests.

[Development](docs/reference/development.md) says how to build and test, and [CONTRIBUTING.md](CONTRIBUTING.md) how to send a change.
