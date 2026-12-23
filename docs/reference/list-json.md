# arbor list --json

`arbor list` prints the agents Arbor knows, one line each: the project, the name and the state. `arbor list --json` prints the same agents as one JSON object, so you can build your own status bar, script or dashboard without reading Arbor's files.

```
arbor list              # lines for a person, no colours or escape codes
arbor list --json       # one JSON object on stdout
arbor --config-dir DIR list --json
```

## What it does and does not do

- It is read-only. It writes nothing (no home folder, no lock file), starts no tmux, never types into or touches a pane, and works whether or not an Arbor window is running.
- It takes about a second (two looks at Claude Code and tmux, so the list is as settled as the Agents view). That is fine for a script and too slow for a status bar that refreshes every second: cache its answer.
- If `claude` or `tmux` is not on a short PATH (a cron job, a status bar), it asks your login shell for its PATH, which runs your shell startup files and can add a few seconds. `arbor report` does the same.
- It looks at the tmux server your shell would reach: inside tmux, the one you are in; outside, the default socket. An Arbor on a private tmux socket is not seen from outside it.
- An error goes to stderr with a non-zero exit status, and stdout stays empty: you never get half a document. With no Arbor home yet, or no agents, the answer is an empty list (`{"version":1,"agents":[]}`, or `No agents.`) and exit status 0. Claude Code missing from the PATH is an error, because Arbor cannot see any agents then. So is tmux missing or failing while sessions are listed (one line on stderr, exit 1): without tmux's answer every session would look like a terminal one and none like it needs you. No tmux server running at all is a true answer: those sessions really are in terminals.
- It carries no message text and nothing from a conversation. It does carry folders, and names: an agent's name and tmux session are whatever the person typed when starting it.

## Order

Always the same, whatever folder you run it in: by project name (case-insensitive), agents in no project last; inside a project the lead first, then by name. The plain output has the same order, marks a lead or specialist with a short word after the state, and ends with a count such as `7 agents, 2 need you`. There is no stable id: a name can repeat across projects, and a tmux pane changes when an agent restarts.

## The promise

The top level is `{"version": 1, "agents": [...]}`. Within version 1, fields and state words may be added, never renamed or removed. Read the fields you know and ignore the rest. Treat a state word you do not know as `unknown`. The one thing you can always rely on is `needs_you`. A change that would break a reader gets version 2.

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
| `needs_you` | boolean | Whether a person is being waited for: true exactly when the Agents list counts the agent as needing you (the same test as its "needs you" section and `arbor waiting`). Always there. |
| `folder` | string | The folder the agent works in, when known. |
| `origin` | string | How the agent came to be, see below. Absent for a Codex agent and for a worker. |
| `tmux_session` | string | The tmux session it runs in, when it has one. |
| `tmux_pane` | string | Its tmux pane (`%12`), when it has one. A worker has none: its lead's pane shows it. |
| `started_at` | string | When the agent's current process started, as UTC time (RFC 3339). A restart or a resume starts a new process, so it changes then: it is not when the agent was first created. Absent when not known. |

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
| `asked` | It is idle and its last message ended in a question. A guess from its words. Claude Code, Codex and OpenCode only: Arbor reads no last message of Grok Build, Antigravity or Muse Code. | Maybe: it waits for your reply to that question, but Arbor does not count it as needing you (`arbor waiting` shows it apart, as "asked"). |
| `blocked` | A worker that reported it cannot go on. | Its lead is the one waiting, and the lead shows as `needs_you`. The worker itself is not counted. |
| `quiet` | It is working but its screen has not changed for a while. A guess that it is stuck; how long is the person's "Quiet after" setting, so it differs between machines. | No. Not counted. |
| `working` | Busy with a turn (or a worker still running). | No. |
| `idle` | Alive and waiting for the next message you choose to send. | No. |
| `starting` | Started but not yet listed by Claude Code. | No. |
| `paused` | Stopped on purpose by a person (the `w` key). Its record stays. It comes back only when a person resumes it. | No. |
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
