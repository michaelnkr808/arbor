# Your own commands

You can give Arbor's `:` palette words of your own. Each one runs a script of yours on the agent under the cursor: run its tests, open its folder in your editor, copy its branch name, show a message in its pane. Arbor finds the agent's folder and facts and hands them to your script; your script decides what to do with them.

## Setting one up

Your commands live in one file, `commands.json` in Arbor's home folder (`~/Library/Application Support/arbor/` on macOS, `~/.config/arbor/` on Linux, or the folder you give with `--config-dir`; see [Data files](data-files.md)). You write it by hand. Arbor only reads it: it never creates, changes or repairs it, and there is no command or key that edits it.

```json
{
  "version": 1,
  "commands": [
    {
      "name": "lint",
      "about": "Run the linter in the agent's folder",
      "run": "make lint",
      "confirm": false,
      "timeout_seconds": 60,
      "needs_agent": true
    }
  ]
}
```

Arbor reads the file again each time you open the `:` line, so an edit takes effect without a restart.

| Field | Meaning |
| --- | --- |
| `name` | The palette word: lowercase letters, digits and dashes, at most 24 characters. Required. |
| `about` | One line the palette shows next to the name. |
| `run` | One text handed to `sh -c`. Required. |
| `confirm` | `true` asks y/n first, with the command's name and the agent's name. Default `false`. |
| `timeout_seconds` | How long one run may take, from 1 to 3600. Default 60. |
| `needs_agent` | `true` runs it on the agent under the cursor, in the agent's folder. `false` runs it for the project the cursor is in (its heading or any of its agents), in the project's folder, with no agent needed. Default `true`. |

Fields Arbor does not know are ignored.

## Running one

Put the cursor on an agent on the list, press `:` and type the name. The palette lists your commands after Arbor's own, each marked `yours`. Every one of Arbor's own commands that matches what you typed comes first, except when you type the full name of one of yours: that runs yours. So a few letters run yours only when no command of Arbor's matches them, and you see it as the top row before you press `Enter` (`lin` finds `lint`). Text after the name is handed to the script as `ARBOR_ARG`: `:lint --fix` gives `ARBOR_ARG` the value `--fix`.

The `:` line (and the `/` search line) holds at most 200 characters, the name included. Text that does not fit is never put on it: a paste that would go past the limit is not pasted at all, the line stays as it was, and the bottom line says "Not pasted: the line holds at most 200 characters"; a character typed at the limit is not added. Once any text that arrived for the line was not put on it (a paste, a burst of keys, or a paste that arrives word by word), `Enter` runs nothing at all, Arbor's own commands and a search included, and says why; Backspace does not change that, and only `Ctrl+U` (which empties the line) or closing the line does; the row that says so stays on screen under `Tab`'s list of folders too. So nothing ever runs with a piece of what you typed or pasted missing. `Tab` on a `:project add` line follows the same limit: a folder name that would make the line longer than 200 characters is not put on it, the line stays as it was, and the bottom line says "Not completed".

The bottom line says at once `lint: running on NAME`, and when it ends one of:

- `lint: done`, with the first line the script printed,
- `lint: failed (exit N)`, with the last line it printed,
- `lint: stopped after N s`, when it ran past its `timeout_seconds`.

Everything it printed (when it printed more than 20 KiB: its first 16 KiB and its last 4 KiB, without the partial line at each edge of the cut; output that is one very long line, with no line break near the cut, shows only the line saying how much was left out) goes to the [daily log](views-and-keys.md#the-daily-log), under a line such as `lint on NAME: failed (exit 2), its output:`, and the bottom line says so. Escape sequences and other control characters are taken out of it. Arbor hides what looks like a key (the known key shapes, and long runs that mix letters and digits), the same way it does for the [event hooks](hooks.md). That errs on the side of hiding, so a git commit id a script prints can come out as `[hidden]` too. The one exception is the conversation id of the agent the command runs on (`ARBOR_AGENT_CONVERSATION`), which is shown; any other conversation id comes out as `[hidden]`. It does not recognise short secrets: a password, a short token or `API_KEY=short` comes out as it is. The daily log is plain text and not a place for secrets, so a script should not print them (a script that prints `env` puts every value in the log).

## What your script gets

These variables, added to your own environment as Arbor has it. A value Arbor does not know is empty.

| Variable | Value |
| --- | --- |
| `ARBOR_AGENT_NAME` | The agent's name as the list shows it. |
| `ARBOR_AGENT_DIR` | The folder the agent works in: its worktree when it has one. |
| `ARBOR_AGENT_BRANCH` | The branch checked out in that folder. |
| `ARBOR_AGENT_TMUX_SESSION` | The tmux session the agent runs in. |
| `ARBOR_AGENT_TMUX_PANE` | Its tmux pane (`%12`). A lead's worker has none of its own, and for now neither has an OpenCode, Grok Build, Antigravity or Muse Code agent here (empty). |
| `ARBOR_AGENT_CONVERSATION` | Its conversation id, as its own program knows it (empty when Arbor has not learned it). |
| `ARBOR_AGENT_STATE` | The state word its row shows (`idle`, `working`, `needs you`, `paused`...). |
| `ARBOR_PROJECT` | The name of the project it sits under. |
| `ARBOR_PROJECT_DIR` | That project's folder. |
| `ARBOR_HOME` | Arbor's home folder. |
| `ARBOR_ARG` | The text you typed after the name. |

With `needs_agent` `false`, every `ARBOR_AGENT_` variable is empty (the branch too) and `ARBOR_PROJECT` and `ARBOR_PROJECT_DIR` name the project the cursor is in.

Names are whatever someone typed (an agent can name itself), and `ARBOR_ARG` is whatever you typed, so treat every value as data: quote it (`"$ARBOR_AGENT_NAME"`) and never paste it into a command line of its own.

## How it runs

- Through `sh -c`, in the agent's folder (the project's folder when `needs_agent` is `false`), with nothing on its standard input.
- In the background: the screen never waits for it.
- In a session and process group of its own, with no terminal. A command cannot ask you anything: a program that wants a password or an answer (git over https, ssh with a passphrase, sudo, an editor) fails at once instead of waiting, so give it what it needs another way (a credential helper, an ssh agent).
- With your own environment as Arbor has it, minus the AI key variables, exactly as the [event hooks](hooks.md#how-it-runs) get it. `TMUX` and `TMUX_PANE` are Arbor's own, so a plain `tmux` command in a script acts on Arbor's own window and pane: `tmux send-keys "..." Enter` with no `-t` types into Arbor itself. Name the agent's with the variables (`-t "$ARBOR_AGENT_TMUX_PANE"`).
- Arbor types nothing into the agent. A script that wants to can use tmux itself with the variables it gets: `tmux send-keys -t "$ARBOR_AGENT_TMUX_PANE" ...`.
- One run of the same command on the same agent at a time, in one Arbor window: a second try there while the first runs says so and starts nothing. While Arbor is quitting no command starts, and the bottom line says "Not run: Arbor is quitting". Two Arbor windows do not know about each other's runs, so each can run it once. Other commands, and the same command on another agent, run side by side.
- At its `timeout_seconds`, while the script itself still runs, its whole process group is ended, what it started in the background too (but see below for what moves out of the group).
- When Arbor ends, however it ends (`q`, the terminal window closing, a `SIGTERM`), every command still running is ended with its whole process group. Only an Arbor killed outright (`kill -9`) or one that crashes cannot do that: a command running then goes on, with no time limit, until it ends by itself.
- Something a script started in the background and left running after the script itself ended is never ended by Arbor, neither at the time limit nor when Arbor ends. Nor is a program that moved itself out of the script's process group while it ran (one started with `setsid`, one that makes itself a daemon, a job under `set -m`): Arbor ends the group, and that program is no longer in it. It should send its own output elsewhere (`... >/dev/null 2>&1 &`), because Arbor stops reading the script's output shortly after the script ends.

## When it does not run

Each of these says why on the bottom line and starts nothing:

- The cursor is not on an agent (on a heading, or on nothing). A row Arbor keeps for an agent that is not running, a paused agent or one a restart stopped, is fine: the command runs in the folder Arbor keeps for it.
- The agent is on another computer: your commands run on this computer's agents only.
- The agent's folder is gone, or Arbor does not know it.
- The agent has ended (a line of Recent).
- A page over the window (Home, or a place opened from it) hides the list: `Esc` goes back to it. The Inbox hides it too: `Tab` goes back to the list.
- With `needs_agent` `false`: the cursor is in no project (Other, Recent), or the project has no folder (Personal).

## What Arbor refuses

`commands.json` is a file that makes Arbor run programs, so Arbor only takes it from you, from one place:

- Only from Arbor's home folder. Arbor never reads commands from a project folder, a worktree, a repository or anything an agent writes there: a cloned repository could otherwise bring a stranger's code into your palette.
- Not when `commands.json` is a link (a symbolic link), wherever it points: it must be a real file in Arbor's home. The line says "is a link; Arbor only reads a real file here".
- Not when the file belongs to another user, when others can change it (group- or world-writable; `chmod go-w commands.json` fixes that), or when it is larger than 16 KiB.
- Not when it is broken: not JSON, no `version`, a name that is not lowercase letters, digits and dashes, a command with nothing to `run`, a name used twice, a `timeout_seconds` out of range. Then none of your commands is used, Arbor's own all work as always, and one line at the top of the palette list says what is wrong and where (`commands.json: command 2 ("Lint"): a name is lowercase letters, digits and dashes, at most 24 characters, so your commands are not used`).
- Not a version newer than this Arbor knows: the file is not used, and the line says so.
- A name that is one of Arbor's own words, another spelling of one (`quit`, `q`), or the start of either (`clos` for `close`, `mc` for `mcp`) is left out, and the line names it with Arbor's command. So no name of yours is a half-typed command of Arbor's. Your other commands still work. In the palette every command of Arbor's that matches what you typed comes first, except when you type the full name of one of yours.

Like `hooks.json`, this is a line Arbor keeps, not a wall: anything running as you can write files in your home folder. What Arbor promises is that it never writes the file itself and never takes a command from anywhere else.

## A worked example

Run the tests of the agent under the cursor without leaving Arbor:

```json
{
  "version": 1,
  "commands": [
    {
      "name": "tests",
      "about": "Run the tests in the agent's folder",
      "run": "go test ./... $ARBOR_ARG",
      "timeout_seconds": 600
    }
  ]
}
```

1. Save it as `commands.json` in Arbor's home folder.
2. Put the cursor on an agent, press `:` and type `tests`. The list shows `tests  yours · Run the tests in the agent's folder` on top. (A few letters such as `tes` would also match one of Arbor's own commands, which then comes first; the full name always runs yours.)
3. Press `Enter`. The bottom line says `tests: running on NAME`; you can go on working.
4. When it ends, the bottom line says `tests: done` with the first line `go test` printed, or `tests: failed (exit 1)` with its last line. All of the output is in today's daily log.
5. `:tests -run TestLogin` runs only that test: the words after the name arrive as `$ARBOR_ARG` (left unquoted here on purpose, so the shell splits them into arguments).

## The promise

The file is `{"version": 1, "commands": [...]}`. Within version 1, fields and variables may be added, never renamed or removed: a field this Arbor does not know is ignored, and a script reads the variables it knows. A change that would break a file you wrote gets version 2, and an Arbor that only knows version 1 does not use a version 2 file (it says so) rather than guess.
