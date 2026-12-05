# Roles

Roles are jobs written down in small files (which backend, which model, which prompt). They are plain markdown files in Arbor's home folder.

## Roles

A role is a job written down in a small file, the way a skill is: which
backend does it, which model, and the system prompt. Roles are what the `c`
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
| `name` | Shown in lists and used to find the role by name (matched ignoring case). Optional; the file name is used without it. Two roles may not share a name. |
| `kind` | Required: `agent` (a long-lived agent in its own tmux session), `headless` (a one-shot or resumable turn) or `review` (reviews a diff). |
| `backend` | Required: `claudecode` or `codex`. A role file from an older Arbor that names `anthropic`, `openrouter`, `custom` or `gemini` still loads, but no job runs on it (see below). |
| `model`, `effort` | Optional. The model and the reasoning effort for that backend. |
| `permission` | Optional. One of `acceptEdits`, `plan`, `manual`, `dontAsk`, `auto`; `bypassPermissions` is refused. |
| `skip_permissions` | `agent` kind only. `true` starts the agent with `--dangerously-skip-permissions`. Default `false`. |
| `variant_of` | Optional. The name of the role this one was made from; `v` writes it. Only used to list the role under its parent (see [Variants](#variants)). |
| `extra_flags` | Optional, `agent` kind with backend `claudecode` only; written in the file by hand (the form does not show it). Default extra flags for claude, written as on the `c` picker's Command line (`NAME=value` environment settings first, then flags; quotes keep a value with spaces one word). Picking the identity in the picker fills the Command line with them; you can change them there for each start, and they are checked as typed flags are (the same refusals). Picking another identity without them clears them. Flags you typed yourself always stay: the identity's are then not added, and the bottom line names them. A craft a lead proposes can't carry them. |
| `prompt_file` | Optional. A file used as the system prompt. With text after the header as well, the file comes first and the text is added after it (see [Variants](#variants)). A relative path is read next to the roles folder and must exist when the role loads. A `~` or absolute path is checked when you start the role, so a missing file refuses the start ("the Lead role's prompt file ~/.claude/lead-prompt.md was not found") and does not hide the role. |

The system prompt is the text after the header, or the `prompt_file`, or both:
with both, it is the file's contents, a blank line, then the role's own text
(see [Variants](#variants)). A file that can't be
loaded is listed on the Identities page with the reason, and the rest still load.

What each backend can do is kept in one table. A role may name a backend that
can't do its kind; the tab marks it and starting it is refused with that reason.

| Backend | agent | headless | review |
| --- | --- | --- | --- |
| `claudecode` | yes | yes | yes |
| `codex` | yes | yes | yes |

Arbor writes five built-in roles, each once, and remembers which it has offered
in `roles/.examples` (so one you delete stays deleted, and one added by a
later version appears on its own). It never writes over a file that is
already there, byte for byte, but it still adds each built-in it has not
offered before, so an existing roles folder gains the ones it lacks. Lead and Worker are the two starter crafts: their prompts are
short, general instructions in the files themselves, ready to start as they
are and to edit to fit how you work.

| Role | Kind | Backend | Notes |
| --- | --- | --- | --- |
| Lead | agent | `claudecode` | The starter lead: its prompt is its body (keep the brief, split work into tasks with a done check, hand them out, ask the owner only for decisions). When your lead prompt file (the Settings row, default `~/.claude/lead-prompt.md`) already exists the first time Arbor runs, Lead names it as its `prompt_file` instead. |
| Worker | headless | `claudecode` | The starter worker, model `sonnet`: do the one task, run its check, stop and ask when something is missing, report what changed. A lead can start its workers as this craft. |
| Reviewer | review | `codex` | |
| Fold | headless | `claudecode` | model `haiku`. |

Make your own the way you would add a skill: copy one, change the header and
the prompt. A role such as "security reviewer" (above) can be used by a review
action, and an agent role such as "refactorer" with `backend: claudecode` and
its own `prompt_file` shows up in the `c` picker's Identity pop-up as "refactorer".
An agent role whose prompt is its body (no `prompt_file`) is passed to the agent
as a file: Arbor copies the body to `roles/.prompts/<file>` when it starts one
and removes the copy when
you delete the role. A new agent role starts with a `PLACEHOLDER` line as its
prompt, and starting it is refused until you edit that.

The picker's red `skip` tag is worked out from what would really start: a role
with `skip_permissions: true` shows the tag.

In the `c` picker the order is: the default row ("<Identity or Claude Code> · <model> · <where>"), then the "Identity:", "Model:", "Effort:" and "Permissions:" lines. The default row is the only line that starts an agent; the lines below it decide how. Every agent role is in the Identity pop-up (picking one makes it the identity: the lines fill in "from <role>" and Enter on the default row starts it), and last "New identity…" to make a new role (see [Agents](agents.md)).

**Codex roles.** An agent role with `backend: codex` starts Codex in its own
tmux session, like a Claude one: `model` and `effort` go to Codex
(`-m`, `-c model_reasoning_effort=...`), and the sandbox is `workspace-write`
(it may write in the project folder only). With `skip_permissions: true` Codex
gets its "bypass approvals and sandbox" flag instead, and the picker and the
row show the red `skip` tag (checked on Codex 0.166: the bypass flag alone is accepted, with no `--sandbox`, and Codex's header shows "permissions: YOLO mode"; a role without it starts with `--sandbox workspace-write`, also accepted). A `permission:` line is a Claude Code setting, so a
Codex role that has one is refused
rather than ignored. Codex has no system-prompt flag, so the role's prompt (its
body, or the `prompt_file`, or both joined as for a variant) is typed into Codex as its **first message**: Arbor
waits about a second, then looks at the pane for up to 10 seconds, and types
only once Codex's input line (the `›` line) is on screen. Line breaks become
spaces and the text is cut at 8000 characters, so a long, formatted prompt
arrives as one paragraph; it is also an ordinary first message, so Codex will
answer it. The caveat: if Codex is showing something else first (an update
notice, the "do you trust this folder?" question), nothing is typed, and the
status bar says "Codex is showing a prompt; show it with Enter to answer it, then paste
the role prompt yourself". Answer the question and paste the prompt by hand.

**The Fold role.** The summary that `u` (fold), `P` (ship) and finishing an agent write uses the **Fold** role to choose its backend: the role's backend, model and effort build the provider for that job (Claude Code or Codex; the Backends tab says which are ready). With no such role, the job uses your current provider (see [Providers](providers.md)). When the role is there but its backend is not ready (not installed, not logged in), its backend is one Arbor no longer supports, or the role is not a headless one, the status bar says so and the job uses your current provider. Note that the built-in Fold role is Claude Code with `haiku`, so a fold runs on your Claude subscription even when your selected provider is Codex; edit or delete the role to change that. Review roles are what `:review` offers (see [Review](review.md)).

### Variants

A role made with `v` carries a header line `variant_of: <name of the role it was made from>`
(a variant of a variant names the role it was copied from, not the first base). The line only
says where the role is listed: the Identities page and the `c` picker's full list show a variant
right under its parent, and a `variant_of` that names no role is not an error, the role just
shows as a normal top-level role. A variant made before this line existed is still nested when
it has the same `prompt_file` and kind as exactly one role that has no text of its own and no
`variant_of`; its file is not changed. A variant of a role whose prompt is its body can't be
recognised that way, so add the line by hand if you want it nested.

A variant is a role that shares a base prompt and adds its own lines. Give it
the same `prompt_file` as the role it is based on and write the extra lines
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
builds the combined text into `roles/.prompts/<role file>` in its own home
folder each time the role starts (the same place a body-only role's copy goes,
removed when you delete the role). Because it is rebuilt at every start, an edit
to the base file shows up the next time you start the variant; the base file
itself is never touched. A Codex role gets the same combined text as its first
message, the way Codex roles always get their prompt (see Codex roles, above).
The Identities page's `v` makes a variant for you (see [Identities](#identities)).
A role with a placeholder line still anywhere in its text (a variant's
"Add this variant's own instructions here.", or a new agent role's
`PLACEHOLDER` line) is refused when you start an agent or a review with it:
"edit the role's prompt first".

## Identities

**Identities** is a page of its own. Open it with `:identities` or its row on Home, under the title line "arbor › Identities"; `Esc` goes back to where you came from, and `W` and the flip key work like on every page. It shows every "who does this job" file in one list under small headings: **Agents**, **Background jobs** (headless roles such as Fold and Crew worker), **Reviews**, and at the bottom **From Claude Code (read-only)**. A role file Arbor can't use sits under **Can't be used**. Each row is the name and, dim after it, the model. The right pane is a short summary: the name, a line such as "Claude Code agent · fable · high effort", "Permissions: asks first" (or, in red, "✗ skips prompts"), the variants, and the first lines of the prompt wrapped to the pane with "e opens the full prompt". A field that is not set is left out. The keys sit in one line at the bottom of the right pane: `↵ edit`, `e prompt`, `n new`, `v variant`, `r rename`, `d delete`. Names are shown as the files write them.

**Arbor roles** are the files in `roles/*.md`, Lead included (its prompt is the lead prompt file). Press `Enter` on one and its form opens in the right pane in place of the summary: one row per setting (`name`, `kind`, `backend`, `model`, `effort`, `permission`, `skip_permissions`, `prompt_file`), with the allowed values beside it. `j` and `k` move between rows and `Enter` changes the row: a picker for the fixed choices (`kind`, `backend`, `effort`, `permission`, `skip_permissions`, and `model`, which lists the backend's usual models plus "other…", all in the same pop-up the `c` picker's Model line uses (with "(none)" first, meaning the role sets none)), a one-line text box for free text (`name`, `prompt_file`). `Esc` goes back. `e` opens the role's prompt in your editor: the role file itself, or its `prompt_file` (for example `~/.claude/lead-prompt.md`) when it has one and no text of its own (a variant has both, and `e` opens the role file, where its own lines are). `v` makes a variant of the selected role (see [Variants](#variants)): it asks for a name the way `n` does, writes `roles/<name>.md` with the same header (`kind`, `backend`, `model`, `effort`, `permission`, `skip_permissions` and `prompt_file`, whichever the role has) under the new name, with one line below it, "Add this variant's own instructions here.", then opens it in your editor. A role with only a body, no `prompt_file`, gets a variant whose body is a copy of its own. It refuses a name another role already has and never replaces a file. Until you replace the placeholder line the variant is refused at start. `n` asks for the kind (1 agent, 2 headless, 3 review) and a name (the `c` picker's "New agent…" makes an agent role the same way: it asks a name, makes the role from the agent template, opens its prompt in your editor and then asks "Start it now? y/n"), makes the role from that kind's template (an agent role starts with a placeholder prompt that Arbor refuses to start until you replace it; a headless role's template line does the same if you later turn it into an agent) and opens its form. `d` deletes after `y/n`. A role file that is a link to a file outside Arbor's home (for example into `~/.claude`) is never written or deleted by Arbor: it says so and `e` opens it in your editor.

Variants are listed under the role they were made from, with `└`; a role that has variants carries `▸` (folded) or `▾` (open). They start folded. `Space` (or `za`; `zo` opens, `zc` closes) opens or closes the one under the cursor, on a variant's own row it acts on its parent, and what you opened stays open for the session. The right pane of a variant says `Variant of: <parent>`, with `(missing)` when no role has that name; the parent lists its variants. A variant stays under its parent whatever group the parent is in.

`r` renames the selected role: it asks "New name:" with the current name filled in. On `Enter` the role file moves to the new name's file name (never over an existing file), its old generated prompt copy in `roles/.prompts/` is removed, every variant's `variant_of:` line that named the old name (ignoring case) is changed to the new one. An empty name or a name another role has is refused. The built-in roles (Lead, Worker, Reviewer, Fold) can be renamed too: Arbor remembers which built-ins it has offered, by file, so a renamed one is not written again at the next start.

Saving is careful. The change is checked with the same rules the loader uses, and if it would break the file Arbor says why in plain words and writes nothing (for example "skip_permissions only applies to kind: agent"). Only the one header line changes: the prompt text and any other line are left exactly as they were. The file is written through a temp file and a rename in the same folder, and if the role file is a symlink (a dotfiles link) the file it points to is written and the link stays. Before each save the previous version is copied to `backups/identities/<name>-<time>.md` in Arbor's home folder, and the last 10 copies of each file are kept. Choosing `false` for `skip_permissions` removes the line.

**Claude Code agents** are Claude Code's own files: `~/.claude/agents/*.md`, and, for the project the Agents cursor is in (its heading or any row under it; the open project when the cursor is in none), `<repo>/.claude/agents/*.md` (marked "in the repo"). They are read-only here. Select one and the form shows what it runs on, its description, its tools, where the file is and the first lines of its instructions, with the note "Read-only here. Changes to the file apply to every Claude Code session." `e` opens the real file in your editor, which is the only thing that ever changes it. Arbor never writes, creates, moves or deletes anything under `~/.claude` or in a repo: `Enter`, `n` and `d` on these rows only show a short notice. A file whose header can't be read is listed in red with the reason on its row, and the others still show. Only the first 64 KB of each file is read.
