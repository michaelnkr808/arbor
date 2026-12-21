# contrib

Optional extras for Arbor. Nothing here is installed by `go install`; copy what
you want.

## skills/close: the /close command

Arbor's `:close` ends a stretch of work on an agent: it has the agent wrap up,
waits for it to finish, and starts the agent again as a new conversation with
the same name, folder and identity. It works out of the box with Arbor's own
wrap-up message. If you have your own `/close` command, Arbor types `/close`
and uses yours instead.

`skills/close/SKILL.md` is an example: it saves the session's state and
notes, commits work in progress, and ends with a short summary. On the main
branch it asks you before committing, so a `:close` there waits for your
answer (the agent shows as needing you) before it starts the agent again. Install it for every project:

```
mkdir -p ~/.claude/skills
cp -R contrib/skills/close ~/.claude/skills/
```

or for one project only, in that repository's `.claude/skills/`. Commit it there: an agent Arbor starts in its own worktree only sees the files the branch has, so an uncommitted skill reaches only agents in the project folder itself. Edit it to
fit how you work. Arbor finds a `/close` command in any of these places:

- a skill named `close` in `~/.claude/skills/` or in the project's `.claude/skills/` (or a folder above it),
- a command file `close.md` in `~/.claude/commands/` or the project's `.claude/commands/`, also in a subfolder of either.

`~/.claude` means `$CLAUDE_CONFIG_DIR` when you set that. A plugin's close
does not count: Claude Code calls it `/<plugin>:close`, and `:close` types
a plain `/close`.

Arbor knows `/close` is done when the agent is idle again and its last
message holds at least two of these labels at the start of a line, and asks
no question: `Memory:`, `Brief:`, `Git:`, `Timeline:`, `Open loops:`,
`Suggested:`. Keep that ending if you write your own.

## identities: example identities

Five small identities you can copy and edit: a code reviewer, a tester, a docs
writer, a bug hunter and a release notes writer. Each is one markdown file.
Copy the ones you want into the `roles/` folder in Arbor's home (the folder
is still called `roles/`); they then show on the Identities page. The three agent ones (tester,
docs writer, bug hunter) are also in the `c` picker; the code reviewer is a
review identity, which `:review` offers, and the release notes writer is a
background job, which neither the picker nor `:review` starts. [Installing an identity from a file](../docs/reference/roles.md#installing-an-identity-from-a-file)
has the steps.

## hooks/arbor-lead-prompt.sh

An optional Claude Code hook that keeps a lead's prompt after `/clear`. See
[tmux and the desk](../docs/reference/tmux-and-desk.md#keeping-the-lead-prompt-after-clear).
