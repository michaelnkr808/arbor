# Event hooks

Arbor can run a program of yours when an agent needs you, finishes, fails, or is blocked. That is how you wire Arbor to a status bar, a phone push, a sound or a log without Arbor knowing about any of them: Arbor says what happened, your program decides what to do about it.

## Setting one up

Hooks live in one file, `hooks.json` in Arbor's home folder (`~/Library/Application Support/arbor/` on macOS, `~/.config/arbor/` on Linux, or the folder you give with `--config-dir`; see [Data files](data-files.md)). You write it by hand. Arbor only reads it: it never creates, changes or repairs it, and there is no command or key that edits it.

```json
{
  "needs_you": ["/Users/me/bin/arbor-push", "--sound"],
  "finished":  ["/Users/me/bin/arbor-log"],
  "blocked":   ["/Users/me/bin/arbor-push"]
}
```

Each key is an event word, each value is the program and its arguments as a list of words, the program first, as a full path that starts with `/`. Leave out an event to run nothing for it. Arbor reads the file again on every look at the agents, so an edit takes effect without a restart.

Settings, Notifications shows the file's path, each event's program (its arguments are not shown) with how its last run went, and anything Arbor refused. Those rows are read only.

## Events

| Event | When |
| --- | --- |
| `needs_you` | An agent starts needing you: the same change that rings the bell ("<agent> needs you"). |
| `finished` | An agent in tmux finishes, stops, or leaves the list after being seen; a Codex agent goes from working to idle; an OpenCode agent Arbor started reports that its turn finished, also one too short for Arbor to see it work (but when a question follows before the next look, only `needs_you` runs, not `finished` or `failed`): the same change as the bell's "<agent> finished". |
| `failed` | An agent in tmux ends with an error (Claude Code says its session failed), or an OpenCode agent's turn ends in one (an agent Arbor started says so itself, also when the turn was too short for Arbor to see it work; where its screen decides, an "Error: ..." or a limit or out of credits notice stands above its prompt, and OpenCode's own database records the failure for the agent's session; where Arbor can't tell which session that is, it runs `finished`): the same change as the bell's "<agent> failed". A failed turn of Codex, Grok Build, Antigravity or Muse Code is not detected: Arbor doesn't read one there yet, so it runs `finished`. `finished` does not run as well, and nothing runs again when it stops or leaves the list afterwards: a hooks file that names only `finished` is not told about a failure (name `failed` to hear it). |
| `blocked` | A lead's worker reports that it is blocked. The agent is the lead, which now needs you; the worker is in `worker`. For that moment only `blocked` runs, not `needs_you` as well (the lead's `needs_you` runs only if the lead itself starts asking). |

Each runs once per change, by the same rules as the bell (see [Notifications](notifications.md)): nothing in the first 10 seconds after Arbor starts, nothing for what was already true when Arbor opened (there the bell tells you once of an agent that is already waiting, and a hook does not run), nothing for a muted agent or for the tmux session Arbor itself runs in. The Notifications on/off switch and the Quiet notices switch are for the bell only; they do not turn hooks off (remove the event from `hooks.json` for that). With several Arbor windows open, only one runs the hooks: the one that holds `hooks.lock` in Arbor's home. When it quits, the next window takes over; nothing missed meanwhile is run later. Rarely, a change both windows saw just around that moment can run twice: once in the window that quit, once in the one that took over.

There is no event for an agent going quiet, or asking a question in its last message: both are guesses.

## What your program gets

One JSON object on its standard input, then the end of input:

```json
{
  "version": 1,
  "event": "needs_you",
  "at": "2026-12-05T21:14:03Z",
  "agent": {
    "name": "arbor-head",
    "project": {"name": "Arbor", "folder": "/Users/me/Desktop/Arbor"},
    "position": "lead",
    "program": "claude",
    "state": "needs_you",
    "needs_you": true,
    "origin": "arbor",
    "tmux_session": "arbor-head",
    "tmux_pane": "%12"
  }
}
```

- `event` is the event word, `at` when Arbor saw the change (UTC, RFC 3339).
- `agent` is the agent exactly as [`arbor list --json`](list-json.md) describes it: the same fields, the same state, position and origin words, built by the same code. `agent.state` is the agent's state now, which can differ from the event (a `finished` agent can be `stopped`). For an agent that has already left the list, Arbor sends only what the event still knows: its name, program, state and tmux session.
- `worker` is there for `blocked` only: `{"name": "..."}`. The name is the one the Agents list and `arbor list --json` show for the worker: the short description its lead gave it when it started it (or `agent <id>` when there is none). Like any name, its lead wrote it, so treat it as data.
- The environment variable `ARBOR_EVENT` holds the event word too, for a script that only wants to switch on it.

Nothing else is passed. There is never a message, a question, the reason an agent waits, or anything from a conversation. Names are whatever someone typed (an agent can name itself), so treat every field as data: read the JSON with a JSON parser (`jq`, say), and never paste a field into a shell command.

A program that only wants a phone push when someone needs you:

```sh
#!/bin/sh
name=$(jq -r '.agent.name')
curl -s --data-urlencode "message=$name needs you" https://example.invalid/push
```

## How it runs

- Directly, never through a shell, so nothing in a name can become a command. If you want a shell, say so yourself: `["/bin/sh", "-c", "your own command"]`; the facts still come on standard input, never inside that text.
- In the background: Arbor never waits for it, and the screen never stalls.
- In Arbor's home folder, in a session and process group of its own, with no controlling terminal: it cannot read from or draw on Arbor's screen. A program that wants a password prompt (`git`, `ssh`, `sudo`) cannot open `/dev/tty`, so it fails or waits quietly until the 10-second limit; Arbor's screen is never drawn over. Give such a program its credentials another way (an agent, a key file, `sudo -n`).
- With your own environment as Arbor has it, minus the AI key variables (the API keys Arbor never passes on). Every other variable is passed, tokens included (`GITHUB_TOKEN`, `AWS_*` and the like), because the hook is your own program. `TMUX` and `TMUX_PANE` are Arbor's own, so a plain `tmux` command in a hook acts on the tmux server and pane Arbor runs in.
- Arbor waits for the program it started, and only for it. When that program exits, the run is over, with its exit status, whatever it started in the background: something you start with `&` (a sound, a push) is your program's own business, is never killed by Arbor, and may outlive Arbor. Such a child should send its own output elsewhere (`afplay ding.aiff >/dev/null 2>&1 &`): while it holds your program's output, Arbor goes on reading it and throwing it away, for at most 8 such children at once; past that Arbor closes its end and the child's writes fail.
- For at most 10 seconds. If the program itself is still running then, its whole process group is killed, its children included.
- At most 4 hooks run at once. An event that comes while 4 are running, or while the same hook for the same agent is still running, is not run, and the daily log says so.
- When Arbor quits, a hook program still running is killed with its process group. What a program left in the background after it exited is not Arbor's to kill.

What your program prints is not shown: Arbor keeps its first 4 KiB, for the log, and reads and throws away the rest, so a program that prints without end costs no memory or disk. A run that fails (a non-zero exit, a program that can't start, the time limit) is one line in the [daily log](views-and-keys.md#the-daily-log): the event, the agent, how it failed and the first line the program printed, with anything that looks like a key hidden. When the same event's hook fails 3 times in a row, the status bar says so once; a run that works starts the count again.

## What Arbor refuses

`hooks.json` is a file that makes Arbor run programs, so Arbor only takes it from you:

- Only from Arbor's home folder: never from a project folder, a repo, an agent's request or anything an agent says.
- Not when the file belongs to another user, or when others can change it (group- or world-writable; `chmod go-w hooks.json` fixes that). Then no hook runs at all. A symlinked `hooks.json` is judged by the file it points to.
- Not when it is damaged JSON. Then no hook runs at all.
- An entry with an event word Arbor does not know, a program that is not a full path, or a value that is not a list of words is left out; the other entries still run.
- A program that is not a plain executable file, that belongs to someone other than you or the system (root), or that others can change (group- or world-writable) is left out the same way. Keep the folder it sits in your own too: Arbor checks the program file, and anyone who can change its folder could swap the file. Only the program itself is checked: a script you pass as an argument (`["/bin/sh", "/path/to/script.sh"]`) is not, so keep it as protected as `hooks.json`.

Every refusal is shown once in the status bar and stays listed on Settings, Notifications until the file is fixed.

This is a line Arbor keeps, not a wall: anything running as you, an agent included, can write files in your home folder, `hooks.json` among them, as it could edit your shell's startup files. What Arbor promises is that it never writes the file itself, never takes a hook from anywhere else, and refuses a file that someone other than you could have changed.

## Sandboxes and tests

With no `hooks.json` nothing runs and Arbor makes no hooks file and no `hooks.lock`. A throwaway Arbor home (`--config-dir`) has none unless you put one there, and Arbor's own test suite never does except in the one test that checks a hook runs.

## The promise

The input is `{"version": 1, ...}`. Within version 1, fields and event words may be added, never renamed or removed: read the fields you know and ignore the rest, and an event word you did not ask for never reaches your program (each program is named per event). The `agent` object follows the promise of [`arbor list --json`](list-json.md): treat a state word you do not know as `unknown`. More events may be added in version 1; each runs only once you name it in `hooks.json`. A change that would break a reader gets version 2.
