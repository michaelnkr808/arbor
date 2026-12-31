# Identity files and the Identities page

Identities are jobs written down in small files (which backend, which model, which prompt). They are plain markdown files in Arbor's home folder.

## Identity files

An identity is a job written down in a small file, the way a skill is: which
backend does it, which model, and the system prompt. Identities are what the `c`
picker starts. They live in `roles/<name>.md` inside
Arbor's home folder and start with a `---` header. Manage them on the
Identities page (see [Identities](#identities)), or edit the files yourself.

```
---
name: Security reviewer
kind: review
backend: codex
model: gpt-5
effort: high
---
You review a diff for security problems only: injection, unsafe file access,
secrets in code, missing permission checks. Say where and why. Skip style.
```

The header keys are lowercase and each may appear once:

| Key | Meaning |
| --- | --- |
| `name` | Shown in lists and used to find the identity by name (matched ignoring case). Optional; the file name is used without it. Two identities may not share a name. |
| `kind` | Required: `agent` (a long-lived agent in its own tmux session), `headless` (a one-shot or resumable turn), `review` (reviews a diff) or `worker` (does one task when your lead, a specialist or an agent's own program calls for it; see [Workers](#workers)). |
| `when` | Required for `worker`, and only for it: one line, at most 300 characters, saying when to use the worker. Every agent that can ask for the worker reads it. |
| `replaces` | Only for `worker`, and you can leave it out. `own`: the worker takes the place of each program's own general helper (see [In place of a program's own worker](#in-place-of-a-programs-own-worker)). `off`: the worker is kept but handed to no agent. With no line it is an extra worker beside the program's own. |
| `backend` | The program the identity starts on by default: `claudecode`, `codex`, `opencode` (OpenCode), `grok` (Grok Build), `antigravity` (Antigravity) or `muse` (Muse Code); `opencode` can also be `kind: review` or `kind: headless` (see [Providers](providers.md#jobs-on-opencode)), and the last three are `kind: agent` only. An identity file from an older Arbor that names `anthropic`, `openrouter`, `custom` or `gemini` still loads, but no job runs on it (see below). Required for `headless` and `review`. An `agent` identity may leave it out or write `backend: any` (the Identities page's Program line offers it for agent identities as "any program" and saves `backend: any`; the list and the details say "any program"): it then has no program of its own, so the picker opens with its Program line blank and refuses to start until you pick a program there (see [One identity, any program](#one-identity-any-program)). An agent identity is never locked to its backend: see [One identity, any program](#one-identity-any-program). |
| `model`, `effort` | Optional. The model and the reasoning effort for that backend. An identity with `backend: any` (or none) names them per program instead. |
| `model.PROGRAM`, `effort.PROGRAM` | Optional, `agent` and `worker` kinds only. The model and effort to use when the identity starts on that program, for example `model.codex: gpt-5.5` and `effort.codex: high`. PROGRAM is one of the backend words above. Each line is checked the way the picker checks that program's Model and Effort lines (a provider/model name for OpenCode, which takes no effort; any well-formed name for Grok Build, Antigravity and Muse Code, as under other… in the picker; no model of another program's family on Claude Code or Codex, such as `opus` on a `model.codex` line; an effort only from that program's own levels), and a bad one makes the file one that can't be used. A line for the identity's own backend takes the place of its plain `model` or `effort`: the Identities page shows and edits that value, and saving there turns it into the plain line. |
| `permission` | Optional. One of `acceptEdits`, `plan`, `manual`, `dontAsk`, `auto`; `bypassPermissions` is refused. It reaches Claude Code only: any other program starts in its own mode instead, and the Identities page and the picker say which. The exception is an identity whose own `backend` is such a program: it can't start there until this line is taken out, and the Identities page says so. An identity with this line never skips prompts because of its file, on any program, whatever its `skip_permissions` line says. |
| `skip_permissions` | `agent` kind only. `true` starts the agent with its program's own flag for skipping permission prompts (`--dangerously-skip-permissions` for Claude Code; OpenCode has none). Default `false`. A `permission` line wins over it: a file with both still loads, and the identity does not skip. |
| `variant_of` | Optional. The name of the identity this one was made from; `v` writes it. Only used to list the identity under its parent (see [Variants](#variants)). |
| `extra_flags` | Optional, `agent` kind with backend `claudecode` or `any` only; they reach Claude Code only, and a start on another program leaves them out (the picker's Command line says so); written in the file by hand (the form does not show it). Default extra flags for claude, written as on the `c` picker's Command line (`NAME=value` environment settings first, then flags; quotes keep a value with spaces one word). Picking the identity in the picker fills the Command line with them; you can change them there for each start, and they are checked as typed flags are (the same refusals). Picking another identity without them clears them. Flags you typed yourself always stay: the identity's are then not added, and the bottom line names them. An identity a lead proposes can't carry them. |
| `prompt_file` | Optional. A file used as the system prompt. With text after the header as well, the file comes first and the text is added after it (see [Variants](#variants)). A relative path is read next to the `roles/` folder and must exist when the identity loads. A `~` or absolute path is checked when you start the identity, so a missing file refuses the start ("the Lead identity's prompt file ~/.claude/lead-prompt.md was not found") and does not hide the identity. |

The system prompt is the text after the header, or the `prompt_file`, or both:
with both, it is the file's contents, a blank line, then the identity's own text
(see [Variants](#variants)). A file that can't be
loaded is listed on the Identities page with the reason, and the rest still load.

### One identity, any program

An agent identity is a job (its prompt, team and rules parts), not a program. Its
`backend` is only the program it starts on when you pick it; the picker's Program
line can move it to any other program, and the start goes ahead on that one. The
Model and Effort lines then take the identity's `model.PROGRAM` and
`effort.PROGRAM` lines for the program shown, else that program's own default (the
identity's plain `model` and `effort` only apply on its own backend). An effort the
identity names is never dropped quietly: when the program's model list shows that the
model doesn't take it (Codex and Antigravity list levels), or Antigravity's list can't
be read, the Effort line keeps it with the reason and the start is refused until you
pick another level or default. The Model list is the one that program gives without an identity, so you can pick
another model there too. The prompt goes in the way that program takes it (a prompt
file for Claude Code, the first message for Codex, OpenCode's instructions file,
the launch argument for Grok Build and Antigravity). Settings that only one program
has stay with it: `permission` and `extra_flags` reach Claude Code only, and an
OpenCode start never skips prompts on the identity's word (OpenCode never asks).
What the identity refuses on its own backend (a `permission:` line on a Codex
identity, say) is still refused there.

An identity of any program (`backend: any`) has no backend to start on, so
nothing picks one for it. Chosen in the picker, its Program line is blank, the
Model and Effort lines wait for it, and the start row refuses with the reason
until you pick a program on the Program line (Enter moves through the installed
ones). Then the Model line offers that program's own list, with the identity's
`model.PROGRAM` line for it already picked, and the Effort line its
`effort.PROGRAM` line. A Program line you set yourself
before choosing the identity stays as it was. A lead's `arbor specialist
request` for such an identity may leave out `--program` (a `--model` without
it is refused): your `y` then asks for the program and the model before it
starts anything, and says first when the identity skips permission prompts (see
[Asking for a specialist](agents.md)). A start that reaches Arbor with no program
picked is refused with that reason; it never falls back to Claude Code.

Changing an agent identity's program on the Identities page keeps its plain
`model:` and `effort:` for the program it had, as `model.OLDPROGRAM` and
`effort.OLDPROGRAM` lines, and the notice says so. The new program starts on its own
default, or on its own `model.PROGRAM` and `effort.PROGRAM` lines when the file has
them, which become the plain lines (also when it goes from "any program" to one
program). Switching back brings the old values back. A value the
old program could never start on (`opus` on a Codex identity) is refused: clear that
line first.

Changing it to "any program" does the same: the plain `model:` and `effort:` become the
old program's own lines, since a model or effort belongs to one program.

`w`, `:restart`, `R` and the new conversation of `:close` start the agent on
the program it ran on, with the identity's prompt, even when the identity's
`backend` names another program now.

```
---
name: Literature
kind: agent
backend: claudecode
model: opus
model.codex: gpt-5.5
effort.codex: high
---
You read papers.
```

What each backend can do is kept in one table. An identity may name a backend that
can't do its kind; the tab marks it and starting it is refused with that reason.

| Backend | agent | headless | review |
| --- | --- | --- | --- |
| `claudecode` | yes | yes | yes |
| `codex` | yes | yes | yes |
| `opencode` | yes | yes | yes |
| `grok` | yes | no | no |
| `antigravity` | yes | no | no |
| `muse` | yes | no | no |

Arbor writes four built-in identities, each once, and remembers which it has offered
in `roles/.examples` (so one you delete stays deleted, and one added by a
later version appears on its own). It never writes over a file you made or
edited, but it still adds each built-in it has not
offered before, so an existing `roles/` folder gains the ones it lacks. The one
file it renews is a `worker.md` that is, to the byte, the starter an older Arbor
wrote (see [The Worker](#the-worker)); the old copy goes to `backups/identities/`. Lead and Worker are the two starter identities: their prompts are
short, general instructions in the files themselves, ready to start as they
are and to edit to fit how you work.

| Identity | Kind | Backend | Notes |
| --- | --- | --- | --- |
| Lead | agent | `claudecode` | The starter lead: its prompt is its body (keep the brief, split work into tasks with a done check, hand them out, ask the owner only for decisions). When your lead prompt file (the Settings row, default `~/.claude/lead-prompt.md`) already exists the first time Arbor runs, Lead names it as its `prompt_file` instead. |
| Worker | worker | `claudecode` | The starter worker, model `sonnet`, `replaces: off`: do the one task, run its check, stop and ask when something is missing, report what changed. You can let it take the place of each program's own helper (see [The Worker](#the-worker)). |
| Reviewer | review | `codex` | |
| Fold | headless | `claudecode` | model `haiku`. |

Make your own the way you would add a skill: copy one, change the header and
the prompt. An identity such as "security reviewer" (above) can be used by a review
action, and an agent identity such as "refactorer" with `backend: claudecode` and
its own `prompt_file` shows up in the `c` picker's Identity pop-up as "refactorer".
An agent identity whose prompt is its body (no `prompt_file`) is passed to the agent
as a file: Arbor copies the body to `roles/.prompts/<file>` when it starts one
and removes the copy when
you delete the identity. A new agent identity starts with a `PLACEHOLDER` line as its
prompt, and starting it is refused until you edit that.

The picker's red `skip` tag is worked out from what would really start: an identity
with `skip_permissions: true` and no `permission` line shows the tag on a program that has a skip
flag. When the identity names a permission mode and the picker is on a program that takes none, the
Permissions line shows what that program does and says that the mode reaches Claude Code only.
`Tab` there still picks skip for that one agent: it starts with the skip flag alone, and skips again
after `:restart`, `w`, `R` and `:close` unless its conversation was last in another mode. Arbor
keeps in the agent's record that you picked skip. On an identity that names no mode, and with no
identity, `Tab` is a switch that stays on until you press it again or quit Arbor: the mark covers every
agent started while it is on, except one whose identity has `skip_permissions: true`, which gets
no mark. A skip picked with `Tab` shows in the picker in the warning colour; the red `skip` tag
there is for an identity's own skip. An agent that skips without
that mark (an older Arbor started it, `default_permissions = "skip"` did, or its identity had
`skip_permissions: true` when it started) and whose identity names a mode by now
comes back without skip, in the identity's mode on Claude Code and in the program's own mode elsewhere. Arbor says so once, and later starts stay without it, also when the
identity names no mode any more: the agent then keeps the mode in its record, or asks. If its identity names no mode,
or it has no identity, it keeps its skip. A skip you turned on yourself inside Claude Code, in a message
sent after Arbor last started the agent, counts as your choice too, and gets the mark at the next start.

In the `c` picker the order is: the default row ("<Identity or program> · <model> · <where>"), then the "Identity:", "Program:", "Model:", "Effort:", "Permissions:" and "Command" lines. The default row is the only line that starts an agent; the lines below it decide how. Every agent identity, the Worker, and every Claude Code background-job identity except Fold are in the Identity pop-up (picking one makes it the identity: the lines fill in "from <identity>" and Enter on the default row starts it), and last "New identity…" to make a new identity (see [Agents](agents.md)).

**Codex identities.** An agent identity with `backend: codex` starts Codex in its own
tmux session, like a Claude one: `model` and `effort` go to Codex
(`-m`, `-c model_reasoning_effort=...`), and the sandbox is `workspace-write`
(it may write in the project folder only). Codex keeps every `.git` read-only inside its writable folders, so even in a plain checkout `git add` and `git commit` ask for approval; adding the shared git folder as a writable folder does not change that. A Codex agent in a worktree of its own therefore starts, resumes, restarts and branches with a permissions profile of Arbor's instead of `--sandbox workspace-write`, given only as `-c` settings on its command line (Arbor writes nothing in your Codex settings): `-c sandbox_mode="workspace-write"` (so a Codex that does not know permission profiles still runs in `workspace-write`; on Codex 0.177.4 the profile wins over it, while the `--sandbox` flag would win over the profile, so the flag is left out), `-c default_permissions="arbor_worktree"`, `-c permissions.arbor_worktree.extends=":workspace"` (Codex's own `workspace-write` rules) and `-c permissions.arbor_worktree.filesystem={...}`, which lets it write that worktree's own git folder (the one `git rev-parse --git-dir` names) and, in the repository's shared git folder (`git rev-parse --git-common-dir`), only `objects`, `refs`, `logs`, `packed-refs` and `packed-refs.lock`, and keeps the worktree folder's `commondir`, `gitdir` and `config.worktree` read-only. That is what a commit writes; the shared folder's `config`, `hooks` and everything else stay read-only, as do the worktree's own `.git` file, `.codex` and `.agents`. The agent can write anything in its worktree's own git folder, a half-finished rebase or merge among it, so when you continue a rebase or the like there yourself, git runs what the agent wrote there outside the sandbox. The profile also lets it write its mail folder in Arbor's home and the `writable_roots` of `[sandbox_workspace_write]` in your Codex `config.toml`, so the folders you made writable stay writable. A Codex agent in the project folder itself gets the same profile with only its mail folder and your roots (see [Sending to another agent](agents.md#sending-to-another-agent)). When your Codex config sets a sandbox of its own (the cases listed there), Arbor gives no profile at all, in a worktree too, and the agent starts with plain `--sandbox workspace-write`, so its commits in a worktree ask for approval. A read-only one and a skip one start as before. The picker's Command line for a Codex start shows the same words the start uses, by the same rule, with the folders, not known before the agent starts, as `{…}` (for a new worktree it looks for a project's own `.codex/config.toml` in the project folder, since the worktree does not exist yet). Checked on Codex 0.177.4 with `codex sandbox -P arbor_worktree` and these `-c` words: `git add` and `git commit` in a worktree succeed with no denial, and writing the shared folder's `hooks`, `config` or the worktree's `commondir` is denied; `-c` is listed by `codex --help`, `codex resume --help` and `codex fork --help`, and `codex debug prompt-input` shows the profile in force with `default_permissions` set this way. With `skip_permissions: true` Codex
gets its "bypass approvals and sandbox" flag instead, and the picker and the
row show the red `skip` tag (checked on Codex 0.166: the bypass flag alone is accepted, with no `--sandbox`, and Codex's header shows "permissions: YOLO mode"; an identity without it starts with `--sandbox workspace-write`, also accepted). A `permission:` line is a Claude Code setting, so a
Codex identity that has one is refused
rather than ignored. Codex has no system-prompt flag, so the identity's prompt (its
body, or the `prompt_file`, or both joined as for a variant) is typed into Codex as its **first message**: Arbor
waits about a second, then looks at the pane for up to 10 seconds, and types
only once Codex's input line (the `›` line) is on screen. Line breaks become
spaces and the text is cut at 8000 bytes (about 8000 characters of plain
English, fewer with accented or non-Latin letters), so a long, formatted prompt
arrives as one paragraph; it is also an ordinary first message, so Codex will
answer it. If Codex is showing something else first (an update
notice, the "do you trust this folder?" question), or Arbor does not see it in
front in its pane, nothing is typed yet: Arbor keeps the text as a held message,
says so on the bottom line, and types it once Codex is at rest at an empty input
line. When Arbor can't read which process runs in the pane, it waits for you to
send it with `r` (see [Safety](safety.md)). `r` on the agent opens a held
message. A message another agent sent it
meanwhile waits behind that text. When a message you wrote is held for the agent
already, yours keeps its place: the bottom line says so, and once yours is sent
or dropped, `r` opens the first message for you to send.
In a project, the same first message carries, after the identity's prompt, the project's rules and the agent's position, brief and team lines, the text a Claude Code agent gets in its prompt file and a Grok Build or Antigravity identity in its launch argument; all of it is cut at the same 8000 bytes, from the end (the lines go before the rules, and both before the identity's prompt), and the bottom line says what did not fit, also when `R` brings an agent back as a new conversation. A prompt file is read only up to its first 64 KB; when a first message from a longer one is still owed, the box `r` opens says "Prompt over 64 KB: only its start is here". A Codex agent started with no identity gets its position, brief and team lines typed as its first message (with your rules before them), and nothing when its project has none.
The identity is saved on the agent's record at its start and kept on every start again, so the list and the Pipeline page name it; `w` and `:restart` continue the same conversation and type nothing, and the new conversation of `:close` gets the identity's prompt, with the project's rules and lines after it, typed in again as its first message, with where its last conversation left off at the end.

**OpenCode identities.** An agent identity with `backend: opencode` starts OpenCode (`opencode --standalone`). Its prompt is never typed in and never put on the command line: Arbor names the prompt file in `instructions` in the small OpenCode settings file it writes for that start and passes as `OPENCODE_CONFIG` (the same file that carries the model), which is OpenCode's own way of giving an agent standing instructions; when your own environment (Arbor's, or tmux's global environment) already sets `OPENCODE_CONFIG`, Arbor leaves yours in place and passes the same settings as `OPENCODE_CONFIG_CONTENT`, which OpenCode reads after your file, so every key you set stays, your own `instructions` are read too, and only the model picked for this start, if any, takes the place of yours (with both variables set, the start is refused with the reason, and Arbor checks that before it stops anything: `:restart` leaves such an agent running, `w` does not pause it, `:close` does not close it and `R` does not start it, each with that reason); OpenCode adds them to its system prompt alongside your own `AGENTS.md` and instruction files, which it still reads. The prompt file is the same one a Claude Code identity gets, with the project's rules and lines added, and it is named again on every start of that agent: `w` and resume, `:restart`, `R` and the new session of `:close`. If the identity is gone by then, the agent starts without it and the bottom line says so; an identity whose backend changed since still gives its prompt, since the agent starts again on OpenCode. A `model` line must be written provider/model as on the picker's Model line; with none, OpenCode's own choice applies. OpenCode does not ask before it edits files or runs commands, so it takes no `effort`, `permission` or `skip_permissions` line (an identity with one is refused when it starts), the picker shows the warning as it does for a plain OpenCode start, and only you start one, from the picker: `arbor specialist request` refuses an OpenCode identity (with or without `--file`) and a request for any identity with `--program opencode`, with that reason, so nothing reaches your inbox. OpenCode reads the last part of each `instructions` path as a pattern in its folder, so the file name OpenCode is handed may have none of `*`, `?`, `[`, `]`, `{`, `}` or `\` in it and may not start with `!`; the folders above it may. Inside a project that file is usually Arbor's own copy with the project's lines, whose name is only letters, digits, `-` and `_`, so it is always safe; outside a project, or when Arbor has nothing to add, it is the identity's own prompt file, and every start of one with such a name is refused with the reason. It needs tmux 3.2 or later. A `kind: review` or `kind: headless` identity on OpenCode is not an agent: it runs a review or the Fold summary (see [Providers](providers.md#jobs-on-opencode)).

**Muse Code identities** (`backend: muse`) work the same as Grok Build ones below, except that the effort can also be ultra, and `skip_permissions: true` gives `--disable-approval` (see [Programs with basic support](agents.md#programs-with-basic-support)).

**Antigravity identities** (`backend: antigravity`) work the same as Grok Build ones below, except for the effort, which goes in as part of the model's name as on a plain start: Antigravity lists one name for each level of a model, so an `effort` line needs a `model` line that names a listed model, and Arbor reads `agy models` when the agent starts and passes the name of that model at that level. When the list can't be read, doesn't have the model, or has it without that level, nothing starts and the reason says which; in the picker the Effort line keeps the identity's level with that reason, and `Enter` is refused until you pick another level or default there. The prompt goes in as `agy --prompt-interactive <prompt>` and `skip_permissions: true` gives `--dangerously-skip-permissions` (see [Programs with basic support](agents.md#programs-with-basic-support)).

**Grok Build identities.** An agent identity with `backend: grok` starts Grok Build (see [Programs with basic support](agents.md#programs-with-basic-support)). Its prompt, the same text a Codex identity gets, goes in with Grok Build's own `--rules`, as one word, `--rules=<prompt>`, so a prompt that starts with `-` (a markdown list) is never read as a flag of its own, never typed in and never sent as a first message. Grok Build appends that text to its own system prompt in a block of its own and keeps it with the session, so `w`, `:restart` and `R` give it nothing again. Arbor does not use `--system-prompt-file`, which would replace Grok Build's own system prompt (how it uses its tools) instead of adding to it. A `model` line goes in as `--model` and an `effort` line as `--reasoning-effort`, one of none, minimal, low, medium, high, xhigh or max, the levels Grok Build's own guide lists. A Grok model takes only some of those levels, and Grok Build decides which; Arbor can't read that, so it passes the level as it is. It takes no `permission` line (an identity with one is refused when it starts), and `skip_permissions: true` gives it `--always-approve`. It can only be `kind: agent`: a headless or review identity with this backend is listed as a file that can't be used.

**The Fold identity.** The summary that `u` (fold), `P` (ship) and finishing an agent write uses the **Fold** identity to choose its backend: the identity's backend, model and effort build the provider for that job (Claude Code or Codex, the Advanced tab says which are ready, or OpenCode when `opencode` is on your PATH; an OpenCode Fold identity takes no effort, and with no model OpenCode chooses). With no such identity, the job uses your current provider (see [Providers](providers.md)). When the identity is there but its backend is not ready (not installed, not logged in), its backend is one Arbor no longer supports, or the identity is not a headless one, the status bar says so and the job uses your current provider. Note that the built-in Fold identity is Claude Code with `haiku`, so a fold runs on your Claude subscription even when your selected provider is Codex; edit or delete the identity to change that. Review identities are what `:review` offers (see [Review](review.md)).

### Workers

A worker identity is a job you hand out one task at a time: finding related papers, chasing a flaky test, tidying a file. It has a name, a `when` line, a prompt, and a model and effort for each program.

```
---
name: Lit search
kind: worker
when: finding papers related to a claim
backend: any
model.claudecode: opus
model.codex: gpt-5.5
---
Find papers on the claim you are given. Say in one line why each matters.
```

With `backend: any` (or none) the worker runs on whichever program the one asking names, and the request is refused when none is named: Arbor never picks Claude Code for you. With a program there, that one is used unless another is named. A worker has no `permission`, `skip_permissions` or `extra_flags` line; a file with one is listed under Can't be used, with the reason. A new worker is not offered to anyone until its `when` line and its prompt are written.

It is reached in two ways.

**Asking Arbor for it**, which works on all six programs: `arbor worker request --identity "Lit search" --program codex --name lit --task "..."`, or the `arbor_request_worker` tool. Your approval works as for any worker (see [Asking for a worker on any program](agents.md#asking-for-a-worker-on-any-program)). The project's team file lists every worker, what it is for and how it is called, so an agent on any program can look it up, and the prompt of a lead or a specialist says so once you have saved one.

**As the program's own subagent.** An agent Arbor starts also gets the workers that fit its program (the ones for any program and the ones for that program) under that program's own subagents. Arbor writes only in its own home folder for this, in `helpers/` and `opencode/`, and hands them over at the start:

| Program | How it gets them | What it calls "Lit search" |
| --- | --- | --- |
| Claude Code | a plugin folder of Arbor's, with `--plugin-dir` | `arbor:lit-search` |
| Codex | one file per worker, named by `-c agents.NAME.config_file=…` | `arbor-lit-search` |
| OpenCode | the `agents` part of the settings file Arbor hands it | `arbor-lit-search` |
| Muse Code | `--agents`, on its command line | `arbor-lit-search` |
| Grok Build | Arbor hasn't built this for Grok Build yet: it would have to write `~/.grok/agents/NAME.md`, outside Arbor's home. Asking Arbor for the worker works there. | |
| Antigravity | Arbor hasn't built this for Antigravity yet: it would have to write `~/.gemini/config/agents/NAME.md`, outside Arbor's home. Asking Arbor for the worker works there. | |

A program's own subagent runs inside the agent that called it, under that agent's permissions, and Arbor asks you nothing. The workers are handed over at every start: a new agent, a restart, `:close`, `w` and `R` all read the files as they are then, and an agent that is already running keeps the ones it started with.

What a program can't take is said, not dropped: OpenCode takes no effort, Grok Build's and Antigravity's own subagents take nothing, and a `model` line belongs to the program in `backend`. The worker's page shows "not used on X", and so does the request you approve. The page and the team file name a subagent only where a start really hands it over: Arbor works that out in the background, the way a start does, and until it knows the page says it is checking. A worker that is not handed over is named with the reason, on the page, and in the notice and the daily log when an agent starts:

- Its prompt file is missing or can't be read. Asking Arbor for it, with the command or the tool, is refused with that reason before you are asked anything, and the team file says it can't be started.
- Its prompt is longer than 64 KB or is not plain text.
- Its name has no letter or digit a subagent's name can use, or two workers come out with the same one. Asking Arbor for it still works.
- On Muse Code, its name has a digit (asking Arbor still works), or its prompt does not fit: Muse Code takes the prompts on its command line, which holds about 8000 characters in all, with everything else the start says. So a worker can fit in one start and not in another; the page goes by the last start. Asking Arbor for it still works unless its prompt is too long to arrive whole that way too, and the reason says which.
- On OpenCode, your tmux environment already sets `OPENCODE_CONFIG`, so the settings go in the start's command, which has the same room, and they do not fit there. The workers that fit are kept. With `OPENCODE_CONFIG_CONTENT` set there too, none is handed over.
- Claude Code is too old to have `--plugin-dir`, or you have a Claude Code plugin called `arbor` of your own. The agent then starts without any of the workers that go in the plugin folder; a worker with `replaces: own` goes with `--agents` and needs no plugin.
- Your organization turned `--plugin-dir` off. The agent then starts without any of them.
- The program is not on this computer.

**When your organization turned `--plugin-dir` off.** Claude Code's managed setting is `disableSideloadFlags`, and with it Claude Code ends at once when it is given the flag. Before each start Arbor looks for it, only reading, in the managed settings files, in the settings your organization's server sent (`remote-settings.json` in the Claude Code folder) and, on a Mac, in the configuration profile's files in `/Library/Managed Preferences`. Arbor can't see it when a policy helper program or a gateway of your organization's gives it, or before Claude Code has fetched the server's settings for the first time. Then the first agent ends right after its start. Arbor sees Claude Code's message in its pane, the notice says so, and for a day every start goes without the workers and says why: start that agent again and it stays. After that day Arbor tries once more. The same setting turns `--mcp-config` off, which Arbor uses only when it hands a start MCP servers; an agent that is handed some still ends there, whether you saved a worker or not.

#### The Worker

One identity, **Worker** (`roles/worker.md`), is meant to be the helper your agents use on every program. It is the first row under Workers on the Identities page, and the row says `on` or `off`. It is off until you turn it on. The file makes it the one, whatever you call it: a rename changes only its name, `r` leaves the file where it is, and another file named Worker is an identity like any other. While it is off no agent is handed it, and `arbor worker request --identity Worker` is refused and says where to turn it on; while it is on the request is taken. The `c` picker offers it either way. Its `backend` line says only which program it starts on there and for a request that names none. Unlike other workers, it takes the place on every program that can take it, whatever its `backend`.

`Enter` on the row opens its form:

- **in place of each program's own**: `yes` or `no`. `yes` writes `replaces: own`, `no` writes `replaces: off`, and nothing else in the file changes, so on and off again gives it back as it was.
- **a model and an effort for each program that can take it**, from the same pop-ups the `c` picker has. They are kept as `model.PROGRAM` and `effort.PROGRAM` lines (plain ones for the program in `backend`). "not set" leaves the choice to the program. OpenCode has no effort row, as it takes none.
- Grok Build and Antigravity keep their own helper, and the form says why.
- `name`, `when` and `prompt_file`, as for other workers. `e` opens its prompt.

The right pane says for each program what happens: "this Worker" with its model and effort, "its own", or "you have your own, and yours is kept" with the file. While it is off and another worker of yours has `replaces: own`, the pane names that one. In a small window these lines come first, and a last line such as "↓ 2 more" counts the ones that don't fit: `Enter` shows them in the form, above each program's rows. The first change that matters to running agents, saved in the form or in your editor, says that they keep the worker they started with until they are started again.

**From an older Arbor.** The starter was a background job there, shown as "Crew worker". A file you never changed becomes the Worker by itself at the next start, still off. One you changed stays as it is: its page offers `t`, which shows what would change (`kind: worker`, a `when` line, `replaces: off`, and a `permission`, `skip_permissions` or `extra_flags` line goes) and does it only when you answer `y`. The names "Worker" and "Crew worker" still find it, also after a rename. An older Arbor on the same home can't use the new file and lists it under Can't be used.

If you delete the file, the row stays, off, and `Enter` makes it again. When the name Worker is taken by then, the new one is called "Worker 2" and the notice says why. If your `worker.md` is an agent or review identity, the row stays too and says so: `t` turns that one into the Worker, after the same question. To keep it as well, make a variant of it first (`v`).

#### In place of a program's own worker

Each program comes with a general helper of its own, which its agents use when they hand work out without naming anyone. A worker with `replaces: own` takes that helper's place, so your prompt, model and effort are used instead. Arbor hands it over under the program's own name for it, and not a second time under an `arbor` name:

| Program | The names it takes | How |
| --- | --- | --- |
| Claude Code | `general-purpose` | `--agents`, on its command line; your other workers stay in the plugin folder |
| Codex | `default` and `worker`, and from Codex 0.175.0 on also each helper that is started under no name of your own | one file for each, as for other workers, and settings on the command line: `features.multi_agent_v2.subagent_developer_instructions` for the prompt, `agents.default_subagent_model` and `agents.default_subagent_reasoning_effort` for the model and the effort, when the worker has them for Codex |
| OpenCode | `general` | the settings file Arbor hands it |
| Muse Code | `general-purpose` and `workflow-subagent` | `--agents`, on its command line |
| Grok Build | none: it keeps its own. It reads agents only from `~/.grok/agents` and a project's `.grok/agents`, which are not Arbor's to write in, and takes none on the command line of a start you can type in. | |
| Antigravity | none: it keeps its own. It reads agents from `~/.gemini/config/agents` and a project's `.agents/agents`, which are not Arbor's to write in, and Arbor hasn't found another way to hand one over yet. | |

On Grok Build and Antigravity, asking Arbor for the worker still works.

**Which worker wins.** A worker made for one program (`backend: codex`) goes before one for any program, on that program only. [The Worker](#the-worker) counts as one for any program. When two have an equal claim, neither is handed over, and Arbor names both. A worker made for one program that can't be handed over there, because its prompt file is missing or its prompt does not fit, leaves the place to the one for any program.

**Yours always wins.** When you already have an agent of your own under one of these names, in the program's own folder in your home, in the project, in its settings files, or in its folder for the whole computer, Arbor hands over nothing under that name. The start says so with the file's path, and so does the worker's page; a file that only a start's own flags lead to (a folder you add with `--add-dir`, say) is on the page after that start, with the start's folder, until a later start without that flag; the page looks at the file again each time. On Codex, your own `worker` leaves `default` free, so only that one is taken.

Arbor looks where the program looks, through linked folders too:

- **Claude Code:** `.claude/agents` from the project up to the top of its repository, and in a git worktree that has none, the main checkout's; the folders you add with `--add-dir` or that `.claude/settings.local.json` lists under `additionalDirectories`; `~/.claude/agents`, or `agents` in the folder `CLAUDE_CONFIG_DIR` names; and your organization's managed folder. A `~` in a `CLAUDE_CONFIG_DIR=` start flag is not your home, because Claude Code does not read it that way.
- **Codex:** the `agents` folder and the settings files in `~/.codex` (or `CODEX_HOME`), in `/etc/codex`, and in each `.codex` from the project up to its top, which `project_root_markers` can move; the file a role names as its `config_file`; and what your organization sends, from the Mac's managed preferences and from the copy Codex keeps in its folder.
- **OpenCode:** the `agents`, `agent`, `modes` and `mode` folders and the settings files in `~/.config/opencode` (in `opencode` under `XDG_CONFIG_HOME` instead, when Arbor's environment sets that to a full path; in the folder `OPENCODE_CONFIG_DIR` names instead, when tmux has it set) and its `project` folders, in `/Library/Application Support/opencode` on a Mac or `/etc/opencode` on Linux, and in each `.opencode` from the project up to the top of the disk; every `opencode.json` and `opencode.jsonc` on that way; `OPENCODE_CONFIG` and `OPENCODE_CONFIG_CONTENT`; and what your organization sends, from the Mac's managed preferences and from the copy OpenCode keeps in its database.
- **Muse Code:** `.agents/agents` in the project and `agents` in `~/.config/muse`, and also in `muse` under `XDG_CONFIG_HOME` when Arbor's environment sets that to a full path.

An agent file with no `name` counts under its file name on OpenCode only.

Three things Arbor can't see. Muse Code does not say where it keeps the agents an organization manages; those win over Arbor's anyway, and Arbor can't tell you so. An OpenCode plugin that adds an agent with its own code is not found. And what an organization sends is only as new as the copy the program last kept.

If Arbor can't tell whether you have your own, it hands over nothing and says which file or folder it could not read. That is so for a settings or agent file it can't open, one over 1 MB, a header it can't make sense of, a link that leads nowhere, a folder with more than 2000 agents or folders in it, a worktree whose main checkout git can't find, and a `CODEX_HOME` or `CLAUDE_CONFIG_DIR` that is not a full path. An `OPENCODE_CONFIG` or `OPENCODE_CONFIG_DIR` that is not a full path starts at the agent's folder, as it does for OpenCode; the worker's page has no such folder to start from, so there Arbor says it can't tell.

**When Claude Code keeps its own.** That happens when your own start flags already have `--agents`, when this Claude Code has no such flag, when your organization turned it off, or when the prompt does not fit on the command line, which holds about 8000 characters in all. The start says which, and so does the page. The page knows your own start flags only from the last Claude Code start since Arbor was opened. Your other workers are still handed over where they can be.

**Every helper on Codex.** A Codex lead often starts a helper without naming one, or gives it the whole conversation (`fork_turns "all"`). From Codex 0.175.0 on, that helper gets your worker's prompt, model and effort too, and so does Codex's own `explorer`. A helper of your own keeps what its file sets; a prompt, a model or an effort its file leaves out comes from the worker. A model or effort the lead names for one helper goes before the worker's. When the lead names only one of the two, the worker's other one still goes with it, and Codex refuses the pair if they don't fit; the lead sees that and can try again.

- **Yours wins here too, one setting at a time.** When one of the three settings is in your Codex settings files, a project's, or what your organization sends, Arbor leaves that one out, hands over the others, and says so at the start and on the worker's page, with the file. When both `default` and `worker` are yours, none of the three is handed over. `features.multi_agent_v2 = true` or `false` stays as you set it.
- **A model or an effort that would not work is left out.** Codex refuses to start a helper on a model it doesn't know, or with an effort the model does not take. Arbor checks both against Codex's model list (a model Codex knows but does not show in its picker counts too), leaves a setting out when a helper it reaches could be refused for it, and says so at the start and on the worker's page. Helpers given the whole conversation, `explorer` and your own helpers then go without it. The two files keep the worker's model and effort, since Codex takes a model it doesn't know from a file; a line is taken out of them only when Codex would refuse that very file, because the listed model it runs on doesn't take the effort. The worker's prompt always goes.
- **With a provider of your own,** a lead on a model Codex doesn't list and a worker on one it does, the worker's model stays out of the settings, since your provider may not have it.
- **With an effort but no model for the worker,** a helper runs on its lead's model. Arbor takes that from the start, else from the `model` line that wins in your Codex settings files, and with neither the effort goes along as a setting only when every listed model takes it. The setting is left out when Arbor can't tell what that model takes: a model of a provider of your own, one that isn't listed, or when only the list built into Codex could be read. A branch does not keep its parent's model: Codex takes it from your settings files. For a branch, and for a conversation that is continued while Arbor doesn't know its model, both must take the effort: that `model` line and every listed model. The check is made at the start: when you switch the lead's model inside Codex later, Arbor does not check again.
- **Beside your other helpers.** A helper file of yours that names only a model gets the worker's effort, and one that names only an effort gets the worker's model. When Codex would refuse such a pair, Arbor leaves that setting out and names the file; a helper on a model Codex doesn't list is never refused for its effort. For another worker of yours, Arbor writes the missing half into its file instead when it can: the model's own usual effort, or the lead's model.
- **When Codex's model list can't be read,** Arbor uses the one built into Codex; when that fails too, it leaves the model and the effort out of the settings and says so. A start then asks for the list again after ten minutes, or at once when Arbor has read it since.
- **A long prompt** that does not fit on the command line, which holds about 8000 characters in all, is left out there and stays in the two files. The start and the page say so.
- **An older Codex** gets only the two files, and the start and the page say so. So does one whose version Arbor can't read, without a notice.

**What it doesn't catch.** On Codex, a full copy keeps the lead's prompt, and takes only your worker's model and effort, when the lead's model uses Codex's first helper system. That is every model that does not ask for the second one, unless `multi_agent_v2` is on in your Codex settings (it is off by default): `gpt-5.5` and `gpt-5.6-luna`, for example, and the models of a provider of your own. On a Codex before 0.175.0 a full copy is the lead again. A fork in Claude Code stays a full copy of the agent that starts it.

With `replaces: off` the worker is not in the team file and no agent is handed it (the lead's first lines still name [the Worker](#the-worker), with its file), so every program uses its own. You can still ask Arbor for it by name, except [the Worker](#the-worker). A variant of a worker that is off is off too; `replaces: own` is not copied, and running agents keep the worker they started with until they are started again.

To keep Arbor's workers out of your Claude Code agents, put `"enabledPlugins": {"arbor@inline": false}` in your Claude Code settings. That does not stop a worker with `replaces: own`; for that one, use `replaces: off`.

Changing a file's `kind` to `worker` adds a `when` line for you to fill in; changing it away takes that line and a `replaces` line out. The notice says so both times.

### Variants

An identity made with `v` carries a header line `variant_of: <name of the identity it was made from>`
(a variant of a variant names the identity it was copied from, not the first base). The line only
says where the identity is listed: the Identities page and the `c` picker's full list show a variant
right under its parent, and a `variant_of` that names no identity is not an error, the identity just
shows as a normal top-level identity. A variant made before this line existed is still nested when
it has the same `prompt_file` and kind as exactly one identity that has no text of its own and no
`variant_of`; its file is not changed. A variant of an identity whose prompt is its body can't be
recognised that way, so add the line by hand if you want it nested.

A variant is an identity that shares a base prompt and adds its own lines. Give it
the same `prompt_file` as the identity it is based on and write the extra lines
after the header. Say you have a lead prompt in `~/.claude/lead-prompt.md` and
want a second lead for research:

```
---
name: Research lead
kind: agent
backend: claudecode
prompt_file: ~/.claude/lead-prompt.md
---
You lead research work: read papers and code, and keep a short note of what
each source says before you change anything.
```

Starting "Research lead" gives Claude Code one prompt: the lead prompt file, a
blank line, then these lines. Claude Code takes a single prompt file, so Arbor
builds the combined text into `roles/.prompts/<identity file>` in its own home
folder each time the identity starts (the same place a body-only identity's copy goes,
removed when you delete the identity). Because it is rebuilt at every start, an edit
to the base file shows up the next time you start the variant; the base file
itself is never touched. A Codex identity gets the same combined text as its first
message, the way Codex identities always get their prompt (see Codex identities, above).
The Identities page's `v` makes a variant for you (see [Identities](#identities)).
An identity with a placeholder line still anywhere in its text (a variant's
"Add this variant's own instructions here.", or a new agent identity's
`PLACEHOLDER` line) is refused when you start an agent or a review with it:
"edit the identity's prompt first".

## Installing an identity from a file

An identity is one markdown file, so installing one means putting that file in
`roles/` inside Arbor's home folder. There is no install command. The repository
has five examples in `contrib/identities/` (a code reviewer, a tester, a docs
writer, a bug hunter and a release notes writer). From a clone of Arbor's
repository on macOS:

```
mkdir -p "$HOME/Library/Application Support/arbor/roles"
cp -n contrib/identities/tester.md "$HOME/Library/Application Support/arbor/roles/"
```

`cp -n` leaves a file of the same name alone; without it, `cp` overwrites one
silently, so look in the folder first if you have edited an identity of that name.
If you started Arbor with `--config-dir`, the folder is `roles/` inside that one instead.

On Linux the folder is `~/.config/arbor/roles/` (or under `$XDG_CONFIG_HOME`);
see [Data files](data-files.md). Any identity file from anywhere else installs
the same way. Then open the Identities page: the file is listed there, and an
agent identity is in the `c` picker's Identity pop-up. A file Arbor can't use is
listed under "Can't be used" with the reason. An identity whose `name` is
already taken by another file is refused the same way, so rename one (`name:`
line) before copying. Keep the `.md` ending, and check the prompt reads the way
you want before you start an agent with it: Arbor runs it as written.

A lead inside a project can ask you for an identity that is not installed yet:
`arbor specialist request --file` copies its file aside and installs it only
after your `y` in the inbox (see [Agents](agents.md#asking-for-a-specialist-or-a-new-identity)).

## Identities

**Identities** is a page of its own. Open it with `:identities` or its row on Home, under the title line "arbor › Identities"; `Esc` goes back to where you came from, and `W` and the flip key work like on every page. It shows every "who does this job" file in one list under small headings: **Agents**, **Workers**, **Background jobs** (headless identities such as Fold), **Reviews**, and at the bottom **From Claude Code (read-only)**. An identity file Arbor can't use sits under **Can't be used**. Each row is the name and, dim after it, the model (the Worker shows `on` or `off` instead, and a `worker.md` of kind `headless`, as an older Arbor wrote it, is under Workers too). The right pane is a short summary: the name, a line such as "Claude Code agent · fable · high effort", "Permissions: asks first" (what its program really does when the identity sets nothing, such as "its own mode (auto-review)" for Grok Build; or, in red, "✗ skips prompts"), the variants, and the first lines of the prompt wrapped to the pane with "e opens the full prompt". A field that is not set is left out. The keys sit in one line at the bottom of the right pane: `↵ edit`, `e prompt`, `n new`, `v variant`, `r rename`, `d delete`. Names are shown as the files write them.

**Arbor identities** are the files in `roles/*.md`, Lead included (its prompt is the lead prompt file). Press `Enter` on one and its form opens in the right pane in place of the summary: one row per setting (`name`, `kind`, `backend`, `model`, `effort`, `permission`, `skip_permissions`, `prompt_file`; for a worker `name`, `kind`, `when`, `backend`, `model`, `effort`, `prompt_file`; the Worker has [a form of its own](#the-worker)), with the allowed values beside it. `j` and `k` move between rows and `Enter` changes the row: a picker for the fixed choices (`kind`, `backend`, `effort`, `permission`, `skip_permissions`, and `model`, which lists the models the backend's program lists now, as the `c` picker does (for Claude Code its usual names), plus "other…"; `effort` offers only the levels that program, and the model when its list says, takes; all in the same pop-up the `c` picker's Model line uses (with "(none)" first, meaning the identity sets none)), a one-line text box for free text (`name`, `prompt_file`). `Esc` goes back. `e` opens the identity's prompt in your editor: the identity file itself, or its `prompt_file` (for example `~/.claude/lead-prompt.md`) when it has one and no text of its own (a variant has both, and `e` opens the identity file, where its own lines are). `v` makes a variant of the selected identity (see [Variants](#variants)): it asks for a name the way `n` does, writes `roles/<name>.md` with the same header (`kind`, `backend`, `model`, `effort`, `permission`, `skip_permissions` and `prompt_file`, whichever the identity has) under the new name, with one line below it, "Add this variant's own instructions here.", then opens it in your editor. An identity with only a body, no `prompt_file`, gets a variant whose body is a copy of its own. It refuses a name another identity already has, whatever its file is called, and says which file has it; it never replaces a file. The same holds for `n`, the `c` picker's "New agent…" and an identity a lead proposes. Until you replace the placeholder line the variant is refused at start. `n` asks for the kind (1 agent, 2 headless, 3 review, 4 worker) and a name (the `c` picker's "New agent…" makes an agent identity the same way: it asks a name, makes the identity from the agent template, opens its prompt in your editor and then asks "Start it now? y/n"), makes the identity from that kind's template (an agent identity starts with a placeholder prompt that Arbor refuses to start until you replace it; a headless identity's template line does the same if you later turn it into an agent) and opens its form. `d` deletes after `y/n`. An identity file that is a link to a file outside Arbor's home (for example into `~/.claude`) is never written or deleted by Arbor: it says so and `e` opens it in your editor.

Variants are listed under the identity they were made from, with `└`; an identity that has variants carries `▸` (folded) or `▾` (open). They start folded. `Space` (or `za`; `zo` opens, `zc` closes) opens or closes the one under the cursor, on a variant's own row it acts on its parent, and what you opened stays open for the session. The right pane of a variant says `Variant of: <parent>`, with `(missing)` when no identity has that name; the parent lists its variants. A variant stays under its parent whatever group the parent is in.

`r` renames the selected identity: it asks "New name:" with the current name filled in. On `Enter` the identity file moves to the new name's file name (never over an existing file; [the Worker's](#the-worker) stays `worker.md`), its old generated prompt copy in `roles/.prompts/` is removed, every variant's `variant_of:` line that named the old name (ignoring case) is changed to the new one. Agents that have the identity keep it, in every project, running or not, whichever Arbor window made the change: Arbor remembers the names an identity had (`roles/.renamed`), so an agent whose record says the old name still finds it, and the next `:close` writes the new name on the record. Changing the `name:` field in the form does the same. An identity renamed by hand in its file, or by an Arbor from before it remembered names, is found again by its text: one identity file, and only one, whose prompt is the one Arbor last kept under the old name (in `backups/identities/` or `roles/.prompts/`), never a variant, which is a copy. Deleting an identity ends every name it had: an agent that has one of them counts as having lost its identity, also when another identity gets the name later. When none or more than one matches, the identity is lost too: `:close` says so before it stops the agent, and `i` there gives the agent another. An empty name, a name another identity has, one another identity had before (agents may still have it), or one that no identity has any more but an agent of some project still does (its identity was deleted, or renamed by hand or by an older Arbor), is refused, for a new identity too. So is a name whose file name an agent's identity would be found by (`Gone One` is saved as `gone-one.md`, which an agent with the name `gone-one` would get): the refusal names that identity or that agent and says what to do, so no agent comes back with another identity's prompt. An identity may always go back to a name it had itself: agents with either name keep it. The built-in identities (Lead, Worker, Reviewer, Fold) can be renamed too: Arbor remembers which built-ins it has offered, by file, so a renamed one is not written again at the next start.

Saving is careful. The change is checked with the same rules the loader uses, and if it would break the file Arbor says why in plain words and writes nothing (for example "skip_permissions only applies to kind: agent"). Only the one header line changes, with one exception: `permission` and `skip_permissions` are one answer, so choosing a permission mode takes the `skip_permissions` line out and choosing `true` for `skip_permissions` takes the `permission` line out, in the same save and with one backup. On a file that has both, the form shows the permission mode and `skip_permissions: false`, which is what runs, and choosing "(none)" for `permission` takes both lines out. The prompt text and any other line are left exactly as they were. The file is written through a temp file and a rename in the same folder, and if the identity file is a symlink (a dotfiles link) the file it points to is written and the link stays. Before each save the previous version is copied to `backups/identities/<name>-<time>.md` in Arbor's home folder, and the last 10 copies of each file are kept. Choosing `false` for `skip_permissions` removes the line.

**Claude Code agents** are Claude Code's own files: `~/.claude/agents/*.md`, and, for the project the Agents cursor is in (its heading or any row under it; the open project when the cursor is in none), `<repo>/.claude/agents/*.md` (marked "in the repo"). They are read-only here. Select one and the form shows what it runs on, its description, its tools, where the file is and the first lines of its instructions, with the note "Read-only here. Changes to the file apply to every Claude Code session." `e` opens the real file in your editor, which is the only thing that ever changes it. Arbor never writes, creates, moves or deletes anything under `~/.claude` or in a repo: `Enter`, `n` and `d` on these rows only show a short notice. A file whose header can't be read is listed in red with the reason on its row, and the others still show. Only the first 64 KB of each file is read.
