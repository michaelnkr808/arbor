# arbor list --json

`arbor list` prints the agents Arbor knows, one line each: the project, the name and the state. `arbor list --json` prints the same agents as one JSON object, so you can build your own status bar, script or dashboard without reading Arbor's files.

```
arbor list              # lines for a person, no colours or escape codes
arbor list --json       # one JSON object on stdout
arbor --config-dir DIR list --json
```

## What it does and does not do

- It is read-only. It writes nothing (no home folder, no lock file) except the note `login-path.json` described below, starts no tmux, never types into or touches a pane, and works whether or not an Arbor window is running.
- It takes about a second (two looks at Claude Code and tmux, so the list is as settled as the Agents view). That is fine for a script and too slow for a status bar that refreshes every second: cache its answer.
- If `claude` or `tmux` is not on a short PATH (a cron job, a status bar), it asks your login shell for its PATH, so it finds the program your own shell would run. That runs your shell startup files and can add a few seconds. It keeps the answer in `login-path.json` in Arbor's home for 10 minutes, so a status bar that calls it every few seconds doesn't start a shell each time; when a program it found there is gone, it asks again at once. The shell is asked as for a terminal (`-ilc`), and once more as a plain login shell (`-lc`) only when that gave no answer, both within 8 seconds, and never gets your terminal. It ends with Arbor when you interrupt it. While it gives no answer, Arbor looks in the usual folders (`~/.local/bin`, `~/.npm-global/bin`, Homebrew's and the like), and asks the shell again after half a minute.
- It looks at the tmux server your shell would reach: inside tmux, the one you are in; outside, the default socket. An Arbor on a private tmux socket is not seen from outside it.
- An error goes to stderr with a non-zero exit status, and stdout stays empty: you never get half a document. With no Arbor home yet, or no agents, the answer is an empty list (`{"version":1,"agents":[]}`, or `No agents.`) and exit status 0. With Claude Code missing from the PATH, the other programs' agents are still listed when one of those programs is installed, the JSON says so in [`unseen`](#programs-that-were-not-looked-at), and so does one line on stderr: a `needs_you` count is then not the whole answer. The same goes for a `claude` that is there but fails (it ends with an error, prints something that is not its list, or gives no answer within 15 seconds). With no other program installed, a failing `claude` is an error. With no agent program found at all it is an error, and so is tmux missing, or tmux failing while sessions are listed or while Claude Code is missing (one line on stderr, exit 1): without tmux's answer every session would look like a terminal one and none like it needs you. No tmux server running at all is a true answer: those sessions really are in terminals.
- It carries no message text and nothing from a conversation. It does carry folders, and names: an agent's name and tmux session are whatever the person typed when starting it.

## Order

Always the same, whatever folder you run it in: by project name (case-insensitive), agents in no project last; inside a project the lead first, then by name. The plain output has the same order, marks a lead or specialist with a short word after the state, and ends with a count such as `7 agents, 2 need you`. There is no stable id: a name can repeat across projects, and a tmux pane changes when an agent restarts.

## The promise

The top level is `{"version": 1, "agents": [...]}`. Within version 1, fields and state words may be added, never renamed or removed. Read the fields you know and ignore the rest. Treat a state word you do not know as `unknown`. The one thing you can always rely on is `needs_you`. A change that would break a reader gets version 2.

## Programs that were not looked at

`unseen` is there only when Arbor could not look at a program's running agents, so with every program looked at the document has no such field. It is a list of objects with `program` (the same word an agent's `program` has) and `reason` (a sentence for a person). Today only Claude Code can be in it, when `claude` is not on your PATH, when it fails, or when Arbor isn't sure it asked the right one: your login shell gave no answer, so Arbor asked a `claude` in a usual folder, and that one listed no agents (the reason names it). For one that fails the reason says that its agents couldn't be read, and what `claude` answered. For one that is not on your PATH the reason says which of three things is true: Claude Code wasn't found; it sits in a usual folder that is not on the PATH your login shell sets (the reason names it, and Arbor doesn't use it); or Arbor can't tell whether it is installed because your login shell gave no answer (its agents may then be running):

```json
{"version":1,"agents":[],"unseen":[{"program":"claude","reason":"Claude Code wasn't found on PATH, so its running agents can't be seen"}]}
```

A status bar that shows how many agents need you should show that the count is not complete while `unseen` is there.

## Fields of an agent

A field Arbor does not really know is left out, not guessed: absent means unknown. The only exceptions are the five that are always there. An empty `position` means the agent has no role, not that it is unknown.

| Field | Type | Meaning |
| --- | --- | --- |
| `name` | string | The name the list shows for the agent. Always there. |
| `project` | object | `name` (string) and `folder` (string, absent for Personal, which has no folder). Absent altogether for an agent in no project (the list's "Other"), so `.project.name` is null for those. |
| `position` | string | `lead`, `specialist`, `worker`, or `""` for any other agent. Always there. |
| `program` | string | `claude`, `codex`, `opencode`, `grok`, `agy` or `muse`. An agent saved with no word is Claude Code's and shows `claude`. A saved agent of a program Arbor does not know shows its own saved word (never `claude`) when that word is only letters, digits, dashes and underscores, cut to 20 characters, and `unknown` otherwise; a hook's `agent` object shows the same word. Always there. |
| `model` | string | The model the agent was started with, as Arbor recorded it (for example `opus`). Absent when Arbor did not start it or recorded none. It is not read from the running agent. |
| `state` | string | One of the state words below. Always there. |
| `needs_you` | boolean | Whether a person is being waited for: true exactly when the Agents list counts the agent as needing you (the same test as its "needs you" section; `arbor waiting` counts these agents, and the requests of leads that wait for your answer). Always there. |
| `folder` | string | The folder the agent works in, when known. Arbor hasn't built it for running OpenCode, Grok Build, Antigravity and Muse Code agents yet. |
| `origin` | string | How the agent came to be, see below. Absent for a Codex agent, for a worker, and for a running agent of any program but Claude Code: Arbor hasn't built it for those yet. |
| `tmux_session` | string | The tmux session it runs in, when it has one. |
| `tmux_pane` | string | Its tmux pane (`%12`), when it has one. A worker has none: its lead's pane shows it. |
| `started_at` | string | When the agent's current process started, as UTC time (RFC 3339). A restart or a resume starts a new process, so it changes then: it is not when the agent was first created. Absent when not known. Arbor hasn't built it for running OpenCode, Grok Build, Antigravity and Muse Code agents yet. |

There is no "in this state since" field. Arbor learns when a state began only by watching it for minutes, and this command looks once.

The Recent group (agents finished today), a lead's "finished" line and leftover worktrees are not agents and are not listed. A worker is listed as its own agent with `position` `worker`.

### Origin words

| `origin` | Meaning |
| --- | --- |
| `arbor` | Arbor started it. A paused or stopped agent of Arbor's is `arbor` too. |
| `adopted` | Arbor did not start it, but you have let Arbor take it over. |
| `outside` | Someone else started it, in a tmux pane Arbor can see. Arbor watches it and can take it over. |
| `terminal` | A session in your own terminal, not in tmux. Arbor only watches it. |

## State words

`needs_you` is the one flag to script on. It is true when a person is being waited for and Arbor counts it. Every other word is a description: `asked`, `quiet` and `unknown` are guesses, so do not branch on them for anything important.

| `state` | Means | A person is waited for? |
| --- | --- | --- |
| `needs_you` | It stopped and waits for your answer or approval (also: a lead whose worker is blocked, a folder to trust, the Code Mode question). | Yes. `needs_you` is true. |
| `asked` | It is idle and its last message ended in a question. A guess from its words: from its transcript for Claude Code, Codex and OpenCode, from its own file and the last answer on its screen for Grok Build and Antigravity, from its screen for Muse Code. | Maybe: it waits for your reply to that question, but Arbor does not count it as needing you (`arbor waiting` shows it apart, as "asked"). |
| `blocked` | A worker that reported it cannot go on. | Its lead is the one waiting, and the lead shows as `needs_you`. The worker itself is not counted. |
| `quiet` | It is working but its screen has not changed for a while. A guess that it is stuck; how long is the person's "Quiet after" setting, so it differs between machines. | No. Not counted. |
| `working` | Busy with a turn (or a worker still running). | No. |
| `idle` | Alive and waiting for the next message you choose to send. | No. |
| `starting` | Arbor is starting it again (a resume, a restart or a restore) and the start has not finished. The agent has this one entry meanwhile, never a paused one and a running one; when it already asks something, the entry says `needs_you`, with the tmux session and pane it asks in. A `starting` entry of `arbor list` has neither. A brand-new agent is known only to the Arbor window that starts it until a look at the running programs finds it, so `arbor list` does not have it before that, apart from a moment of `starting` if its record is saved just after the look; the `agent` object a [hook](hooks.md) gets can say `starting` for it. | No. |
| `paused` | Stopped on purpose by a person (the `w` key). Its record stays. It comes back only when a person resumes it. | No. |
| `background` | Its terminal is gone, but Claude Code still runs its conversation in the background. Arbor starts no second copy while it does. | No. |
| `stopped_by_restart` | Its process ended because the machine or tmux restarted. Arbor offers to restore it, but does not on its own. | No. |
| `finished` | Its work is done (also a worker that reported DONE or ended). | No. |
| `failed` | It ended with an error (Claude Code). A failed OpenCode turn is announced as failed but the row reads `idle`. | No. |
| `stopped` | Claude Code reports it stopped. It is not one Arbor paused (that is `paused`). Also a Claude Code subagent worker that ended without finishing. | No. |
| `terminal` | A session in a terminal Arbor cannot act on. | No. |
| `unknown` | Claude Code reported a state Arbor does not know. | No. |

## Example

```json
{
  "version": 1,
  "agents": [
    {
      "name": "arbor-head",
      "project": {"name": "Arbor", "folder": "/Users/me/Desktop/Arbor"},
      "position": "lead",
      "program": "claude",
      "model": "opus",
      "state": "needs_you",
      "needs_you": true,
      "folder": "/Users/me/Desktop/Arbor",
      "origin": "arbor",
      "tmux_session": "arbor-head",
      "tmux_pane": "%12",
      "started_at": "2026-12-05T21:14:03Z"
    },
    {
      "name": "old-experiment",
      "project": {"name": "Arbor", "folder": "/Users/me/Desktop/Arbor"},
      "position": "",
      "program": "claude",
      "state": "paused",
      "needs_you": false,
      "origin": "arbor"
    },
    {
      "name": "scratch",
      "position": "",
      "program": "claude",
      "state": "working",
      "needs_you": false,
      "origin": "terminal"
    }
  ]
}
```

A status bar that shows how many agents need you:

```
arbor list --json | jq '[.agents[] | select(.needs_you)] | length'
```
