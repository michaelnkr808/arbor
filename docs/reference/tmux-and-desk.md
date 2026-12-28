# tmux and the desk

Running agents in tmux sessions: how Arbor starts tmux for itself, how it finds agents, how to start one, how Enter shows an agent beside Arbor (so you never leave Arbor), and the optional hook that keeps the lead prompt after `/clear`.

## Arbor starts tmux for itself

Arbor shows an agent's real terminal by moving tmux panes, so it runs inside
tmux. Plain `arbor` does this for you. Started from an ordinary terminal (no
`$TMUX` or `$TMUX_PANE`), it creates a detached session, marks it (and records the folder it was started for), and attaches:

```
tmux new-session -d -s arbor -- /usr/bin/env -u <each key variable> <absolute path of this arbor> <the same arguments>
tmux set-option -t =arbor: @arbor-desk 1
tmux set-option -t =arbor: @arbor-desk-root <your folder>
tmux attach-session -t =arbor
```

and exits with tmux's exit status. When none of `LC_ALL`, `LC_CTYPE` and `LANG` names a UTF-8 locale (a plain ssh session that sent no locale), the new session and the attach run as `tmux -u ...`, so tmux draws Arbor's screen in UTF-8; otherwise the commands are exactly as above. The program is given as several arguments
(never one string), so tmux never hands it to a shell. Every flag passes
through, so `arbor --config-dir DIR` behaves the same. The key
variables (`ANTHROPIC_API_KEY` and the others listed in [Safety](safety.md)) are
removed by `env` inside the new session, because a tmux server that is already
running gives new sessions its own environment. The `tmux` client itself gets
your environment unchanged. This means `arbor` may start your default tmux
server (if none is running), and tmux sessions you start later get their normal
environment.

If a session named `arbor` exists already, Arbor checks its `@arbor-desk` mark
and whether Arbor still runs in it (a pane that is alive and runs this Arbor's
program, even while Arbor has handed the terminal to your editor or to `claude
attach`). When the session is Arbor's, `arbor` also compares what that Arbor was
started for (the folder recorded in `@arbor-desk-root`) with what
you ran now:

- It is Arbor, still running, and you gave no flags: `arbor` attaches to it
  (reattach).
- It is Arbor, still running, and you gave flags (`--session`,
  `--config-dir`...): Arbor refuses, "Arbor is already running in tmux session
  arbor; quit it first, or use --no-tmux", rather than silently dropping the flags.
- It is Arbor, still running, but it was opened for another folder: Arbor refuses
  instead of opening the other project. The message is "Arbor
  is open for ~/other-folder. Quit it there, or run arbor --no-tmux here." (the
  folder is written as `~/...` under your home folder). Running `arbor` in the same
  folder attaches as usual. A session an
  older build started has no recorded folder; then the session's own start folder
  stands in for it, and only the folder is compared.
- It is Arbor's session but Arbor no longer runs in it (it crashed or quit and only
  other windows are left): `arbor` starts Arbor again there, in a new window in
  your folder with your flags, and attaches. Arbor first prints
  "arbor: Arbor was no longer running in tmux session arbor, so it starts again
  there". Because that start is a normal Arbor startup, an agent pane that Arbor
  had moved beside itself before the crash is put back where it came from.
- The session has no mark but Arbor runs in it (an older build did not set the
  mark): Arbor adopts it, sets the mark, and then treats it like any Arbor session
  above. A session without the mark where Arbor does not run is not Arbor.
- It has no mark and is provably the empty shell a restart left (tmux-resurrect
  brings Arbor's session back as a bare shell without Arbor's marks): Arbor takes
  it back. It replaces that one shell pane with Arbor
  (`respawn-pane -k -c <your folder>`), sets the marks and attaches, and says "The
  tmux session arbor held only an empty shell left by a restart, so Arbor starts
  there". The checks are the ones in [Restoring into a leftover
  session](#restoring-into-a-leftover-session), with the folder you start Arbor
  in. The same goes for `arbor-desk`, so when both came back after a restart
  Arbor no longer refuses.
- It is not Arbor: Arbor uses a session called `arbor-desk` instead (same checks)
  and says so: "A tmux session called arbor already exists and is not Arbor, so
  Arbor uses arbor-desk". If `arbor-desk` is also taken by something else, Arbor
  stops with "tmux sessions arbor and arbor-desk both exist and neither is Arbor;
  close one, or use --no-tmux".
- If tmux can't be asked whether Arbor runs in a marked session, Arbor assumes it
  does and reattaches, rather than start a second one.

- Inside tmux it never nests: with `$TMUX` or `$TMUX_PANE` set, Arbor just starts.
- `--no-tmux` turns the self-start off (the live view then needs you to start
  tmux yourself; without it Enter on an agent says "start Arbor inside tmux for
  the live view").
- If `tmux` is not installed, or Arbor's input or output is not a terminal (a
  pipe, a script), Arbor starts as it always did; for a missing tmux the status
  bar says "tmux isn't installed, so Arbor started without the live view".

### When tmux is missing

tmux is what keeps your agents running when Arbor is closed, whichever agent
program they run. When plain `arbor` starts in a terminal and finds no tmux, it
offers to install it before its screen opens:

```
Arbor needs tmux, which keeps your agents running when Arbor is closed.
To install it, Arbor would run: sudo apt install tmux
Run it now? y/n
```

Only `y` or `yes` (then Enter) runs the command. Any other answer opens Arbor without the
live view, and the next start asks again. Arbor never asks with `--no-tmux`, with a
subcommand, inside tmux, or when its input or output is not a terminal.

The command is the first of these whose program is on your PATH. `arbor setup`
names the same one.

| System | Command |
| --- | --- |
| macOS with Homebrew | `brew install tmux` |
| Linux with apt | `apt install tmux` |
| Linux with dnf | `dnf install tmux` |
| Linux with pacman | `pacman -S tmux` |
| Linux with zypper | `zypper install tmux` |
| Linux with apk | `apk add --update-cache tmux` |

On Linux the command starts with `sudo` unless you are root. sudo asks for your
password itself, in the same terminal; Arbor never sees it. Without sudo, on a Mac
without Homebrew, and on a system not in the list, Arbor says what to do and runs
nothing.

The command runs in your terminal without a shell in between, so you see its output
and answer its questions. Ctrl+C ends it. Afterwards Arbor looks for tmux again and,
when it is there, goes on inside it in the same start. When it is not, one line says
what happened, under the command's own output, and Arbor waits: Enter opens it without
the live view, Ctrl+C leaves. When apt or pacman fails, that line also says what to
try if the package list is missing or old: `sudo apt update`, or `sudo pacman -Syu tmux`,
which upgrades the whole system too: Arch does not support refreshing the list alone.

### Which tmux

Arbor needs tmux 3.2 or later: from that version tmux can give a new session its own
variables (an OpenCode agent with a model or an identity needs that) and copy to your
clipboard. Before 3.1 an agent can't open beside the list at all, because the split
takes a share of the window. With an older tmux Arbor still starts, and the status bar
and `arbor setup` say that it is too old. Updating it is up to you.

## The desk: agents in tmux

If you run one agent per tmux session, whatever its program,
the row of each one carries the tmux session's name, and Enter shows it beside Arbor.
Arbor finds a Claude Code session by process (another program's pane by the
program tmux runs there): Claude Code says which process each agent
is, tmux says which process each pane started, and walking up from one to the
other tells Arbor where the agent lives. Arbor reads the last lines of an agent's pane
with `tmux capture-pane` on every poll (every 3 seconds by default; see Refresh every in [Settings](settings.md)),
as plain text with control characters removed, to spot prompts, quiet agents and
Codex state. The text stays in memory: it is never written to the log, a session file
or any other file, and never sent to a model. A claude started by another claude (the helper agents of a lead) is
not counted as a tmux agent of its own. The folders
`<project>/.claude/worktrees/agent-*` that no live worker uses are left out of
the list, so they do not crowd the agents you talk to. `:worktrees` lists them
under their project as `worker worktree: <branch>` with the number of changed
files (counted when you run it, read-only), and the same command hides them
again. The cursor can rest on one: its only action is `:review`, a review (see
[Reviewing a branch](review.md)). Nothing here ever removes a worktree.
Needs `tmux` on your PATH; without it every terminal session stays plain.


**Opening a tmux agent (`Enter`).** No key leaves Arbor. `Enter` on a tmux agent
shows it (see
[the live view](#the-live-view-an-agent-beside-arbor-enter)): the agent's
real terminal opens beside Arbor, and tmux's keyboard focus moves into it, so
what you type goes straight to the agent. `Enter` again on the shown agent puts
it back; `Enter` on another agent swaps. A worker has no pane of its own, so
`Enter` on a worker acts on its lead. Arbor refuses its own pane (an agent you
started in another window of Arbor's session is shown like any other). The way
back to Arbor's list is your own tmux pane key: Arbor reads the key bound to
`select-pane -L` from `tmux list-keys` (tmux's default is the prefix then `←`)
and names it in the status line and the right pane, for example "Ctrl-b ←
returns to the list". If none is bound it says "prefix ←".

Arbor names every tmux key the way you would say it: `C-b` is "Ctrl-b", `M-a`
is "Alt-a", `BTab` is "Shift+Tab", and the arrow keys are drawn as arrows.

To end a tmux agent yourself, show it and quit it there (`/exit` in most
programs), or press `d` on its row (see [Deleting an agent](agents.md#deleting-an-agent-d)):
Arbor never ends another session.

**Starting an agent (`c`).** A small picker opens with one default row such as "Claude Code · sonnet · new worktree"
(the model and where Enter starts it) and
"More…" (`Tab` on the picker switches the Permissions setting between the program's own mode and skip; for a program that has a skip flag the row then ends in "skip perms" in the warning colour, and the agent starts with that flag, `--dangerously-skip-permissions` for Claude Code; OpenCode has none, so its row keeps "does not ask"; on an identity that names a permission mode, `Tab` picks skip for that identity in this picker only, and the agent then gets the skip flag alone, without the mode); `Enter` on "More…" lists that row, then "Identity:", "Program:" (Claude Code, Codex, OpenCode, Grok Build, Antigravity or Muse Code; Enter moves to the next one, see [Agents](agents.md)), "Model:", "Effort:", "Permissions:" and "Command" lines (Identity, Model and Effort each open a small pop-up window on top of the picker; see [Agents](agents.md); the Identity pop-up ends with "New identity…", which makes an identity of your own and brings you back here with it chosen). Identity picks an agent identity to start (a Codex identity starts Codex, and the Program line can move any identity to another program: see [One identity, any program](roles.md#one-identity-any-program)); the default row is the only line that starts an agent. Model and Effort list the picked program's own choices and add its own flags (`--effort <level>` for Claude Code; see [Agents](agents.md) for the others). The **Command** line shows the command this start will run, dim (the program, the model, effort and skip flags the lines above give, and "…" for what Arbor adds itself: the agent's name, its prompt and the status line), then your own **extra flags**, empty by default. `Enter` on it opens a text box (`Esc` closes it, an empty box clears the flags): type for example `--add-dir ~/data --verbose`. The text is split the way a shell splits it (single and double quotes, a backslash; a word that starts with `~` gets your home folder) but no shell runs it: each word reaches claude as one argument, placed after Arbor's own flags and before `--resume`. Words of the form `NAME=value` at the start, before the first flag, are environment settings for that one agent, the way a shell reads `NAME=value claude ...`: `CLAUDE_CODE_EXPERIMENTAL_CODE_MODE=0 --chrome` starts that agent with Code Mode off and Chrome on. NAME is letters, digits and `_`, not starting with a digit. They reach claude through `/usr/bin/env` (no shell) and also in the env block of the `--settings` JSON Arbor passes (with its status line, untouched; should Arbor's own settings ever fail to read as JSON, the start is refused with a plain message rather than started without them), because Claude Code applies the env block of your own `settings.json` over its process environment and the `--settings` one over that, so the typed value wins. The Command line shows them before `claude`. Refused, each with one plain reason: a name that would be saved to disk as a secret (one containing KEY, TOKEN, SECRET or PASSWORD anywhere, or PAT, AUTH, CREDENTIAL, PASSWD or PRIVATE as a whole part between underscores, alone or plural, in any case: `GITHUB_PAT` and `AWS_CREDENTIALS` are refused, `PATTERN` and `GIT_AUTHOR_NAME` are not), the key and cloud variables Arbor keeps away from agents (`CLAUDE_CODE_USE_BEDROCK` and the rest of `keys.StrippedEnv`), Arbor's own `ARBOR_` names, the variables Arbor strips from agents as session plumbing (`CLAUDECODE`, `CLAUDE_CODE_SESSION_ID`, `CLAUDE_CODE_ENTRYPOINT`, `CLAUDE_CODE_SSE_PORT`, `CLAUDE_CODE_EXECPATH`, `CLAUDE_CODE_MESSAGING_SOCKET`, `AI_AGENT`, `CLAUDE_EFFORT`, `CLAUDE_PID`, `CLAUDE_PLUGIN_DATA`, `CLAUDE_PLUGIN_ROOT`, `CLAUDE_PROJECT_DIR`, `CLAUDE_ENV_FILE` and any `CODEX_COMPANION_` name; other `CLAUDE_CODE_` names stay allowed), names the start depends on (`PATH`, `HOME`, `SHELL`, `TMUX`, `TMUX_PANE`, and any `LD_` or `DYLD_` name), and a `NAME=value` word after a flag ("environment settings go at the start"). Anything else is allowed, such as Claude Code's experimental `CLAUDE_CODE_*` switches. When the agent is folded or shipped, the headless copy of its session that writes the summary uses the agent's own `CLAUDE_CODE_EXPERIMENTAL_CODE_MODE` when it set one. Flags Arbor decides itself are refused with one plain message naming the flag and why: `--name`/`-n`, `--append-system-prompt`, `--append-system-prompt-file`, `--system-prompt`, `--system-prompt-file`, `--settings`, `--setting-sources`, `--resume`/`-r`, `--continue`/`-c`, `--session-id`, `--fork-session`, `--dangerously-skip-permissions` (the Permissions line does that), `--allow-dangerously-skip-permissions`, `--permission-mode`, `--model` and `--effort` (their lines do that), `--print`/`-p`, `--worktree`/`-w`, and Claude Code's agent-team flags (`--agent-id`, `--agent-name`, `--agent-color`, `--agent-type`, `--team-name`, `--parent-session-id`, `--teammate-mode`: such a process belongs to its team). Every word must be a flag or the value of a flag that takes one: Arbor knows which claude flags take values (from `claude --help`, version 2.1.334: one value, an optional value such as `--debug [filter]`, or several such as `--add-dir A B`), and for a flag it doesn't know only `--flag` or `--flag=value` is accepted. Any other word is refused ("kill-server isn't a flag: a separate word would become the agent's first message"), because claude would take it as the agent's first message. Extra flags reach Claude Code only: an identity started on another program leaves its own out (the Command line says so), and flags you typed refuse such a start (the start says so). With a program that takes no extra flags, `Enter` on the Command line opens no box: it says why, and clears flags you typed before. The flags are kept on the agent's record (`agent_flags`, see [Data files](data-files.md); a value that is no plain path or known word is never written to disk, see [Agent tracking](agent-tracking.md#a-stop-cut-off-when-arbor-quit)) and given again at every start of that agent: `:restart`, `R` after a reboot, `:close`, `w` pause and resume, and from a second Arbor window. The right-hand pane shows "Extra flags: ..." for an agent that has some, with "(not shown)" for such a value; one that has none looks as before. An agent Arbor can't read the flags of any more (a saved text that Arbor refuses now) starts without them and says so. An agent
starts as a new, named tmux session running the picked program in the project folder.
After you pick, Arbor asks for the session name (a short generated one such as
`calm-fern` by default, not the project's name; dots and colons become dashes, and
a name that is taken gets `-2`, `-3`; when Arbor numbered the name itself, a taken `exp-2` gives `exp-3`, while a name you typed that ends in a number, such as `arb-97`, gets `arb-97-2`). In a git repo Enter starts the agent in its
own new worktree and `^F` in the project folder. Then the session is created detached: Arbor does not open it; its row appears in the list, and `Enter` shows it beside Arbor. `c` is refused in Personal (no folder),
and without `tmux` or any agent program on the PATH. tmux returns as soon as the session
exists, so the agent may still be sitting on a prompt: the trust question for
a folder it has not seen, or Claude Code's warning for skipped permissions (its default
answer is "No, exit"). Arbor says so after a start. The new agent has a row at
once, "work" in the list. Arbor records the pane tmux made for it. If Claude Code has
not listed the agent after about 5 seconds, Arbor reads that one pane once
(a read-only `capture-pane`, never repeated for that agent). If the screen is
Claude Code's "do you trust this folder?" question, the row says
"asks" and the detail pane says "waiting for you to trust the folder:
A then 1 trusts it". For Claude Code's question (also once the agent is listed
and its row says it asks), the right pane shows the question with Arbor's
numbers, 1 "Yes, I trust this folder" and 2 "No, exit", whatever order the
screen draws them in, and `A` then a digit answers: Arbor moves the cursor with
the arrow keys, reads the screen again, and presses Enter only when the cursor
is on the chosen line and the dialog is otherwise the same one. `Enter` shows
the pane beside Arbor instead, to answer it there. Codex's trust screen is
still yours to answer in its pane: a Codex agent is listed as soon as its
program runs, and its row says "needs you" for that screen, for its update
screen and for its sign-in screen (see [Answering agents](agents.md#answering-agents)). Arbor never picks an answer by itself and
never writes trust into any settings file. An agent Arbor started whose pane is listed under another tmux session (moved there with `join-pane`) counts as listed and has no "starting" row. After about 15 seconds an agent that is still unlisted keeps the
"starting" row, marked as needing you, and the detail pane says it may be
waiting on a prompt; `Enter` shows nothing for it, because without the trust
dialog Arbor has no pane it may open for an unlisted agent, so open the tmux
session yourself or wait until the row is listed. When the agent has ended
and its tmux session stays, Arbor says so only on an answer from tmux (and,
for a program in front, from the process list); when either can't be asked,
the row stays as it was, and every poll decides again. When tmux kept the
pane with the agent's last screen (`remain-on-exit`), the row says "done"
(the detail pane says it ended), out of needs-you: `Enter`, `A`, `r`,
`b`, `u`, `P` and `:close` on it do nothing and say that it ended
and its pane is still open: close it with `:sweep` or in tmux (`:close`
adds that it has nothing to /close and that `R` starts it again). `d` on
that row asks "Delete NAME? y/n"; on `y` Arbor closes the ended pane with
the same proof `R` uses (below) and forgets the agent, so its row goes and
does not come back. When the proof fails the pane is left as it is, the agent
is still forgotten, and the notice says the pane was not closed and why. `w`
on that row does what `R` does. `R` on
that row starts the agent again under its name: Arbor first closes the ended
pane, and only when the pane is still ended, still in the agent's session,
and still carries the note Arbor put on it at the start (`@arbor-pid`: the
agent's process id, start folder and start command) with exactly the values
Arbor recorded. The note's process id is the one tmux gave when it made the
pane, so an agent that ended before the note was written still matches it.
Then Arbor brings the agent back the way `w` brings back one stopped by a
restart (its own conversation, or a fresh one when it has none to continue).
A pane with no note, a note that does not match, or a pane that runs a
program again is not closed: `R` says "Not started again", with the reason,
and touches nothing (unlike a fold or a pause, `R` does not fall back on the
process id tmux shows for an ended pane). With the cursor on any other row
`R` still restores the agents a restart stopped. When
another program runs in the pane now (the agent quit inside a wrapper shell and you started
something there that is neither a shell nor a claude), the row goes, as a
plain agent's does when its pane closes, and Arbor never types into, shows
or stops that program. A pane that runs again (respawned, or a claude you
started there by hand) is no longer ended: its row comes back as "starting"
until Claude Code lists it. When the agent's pane has closed (`remain-on-exit`
off) and only a shell you opened in its session is left, tmux listing the
session's other panes but not the agent's, the row also says "ended" (not
"starting", not under needs-you); `Enter`, `A`, a digit, `r` and `:close`
on it do nothing and say that only a shell you opened is left, and Arbor never
types into, shows or closes that shell. `d` on that row asks "Delete NAME?
y/n" and on `y` only forgets the agent: its row goes, and your shell and its
session are left as they are. `R` (or `w`, which does the same) on that row starts the agent again
(there is no pane to close): its own conversation, in a new session named like
the held one with `-2`, and the notice says which session it runs as; the
session with your shell is left as it is, and the old row goes. The daily log gets `Agent "<name>" started`, the name only. An identity with `skip_permissions` shows a red `skip` tag in the picker. On an agent's row the
same tag says that Arbor started this very process with its program's skip flag, whichever way skip was chosen (the
identity, `Tab` on the picker or `default_permissions = "skip"`). It stays when Arbor is closed and
opened again, and after a start again that keeps the skip; a start again that drops the skip drops the tag. The tag tells how the
agent was started, not the mode it is in now: switching the mode inside the program neither adds nor removes it.
An agent you started or continued yourself, also one Arbor had started before, has no tag, even when you gave it the
skip flag, and neither has one whose start Arbor can't tell. On a very narrow row the tag gives way before the state
word does. OpenCode has no skip flag, so its rows never have the tag.
The AI key variables and the cloud switches are removed from the environment of
every agent, so it uses its program's own login (your subscription). An OpenCode agent is the one
exception: it runs on your own API keys, so its start removes none of them (see
[Providers](providers.md#opencode-and-your-keys)).

## Restoring into a leftover session

When `R` or `w` restores an agent a restart stopped (see [After a
restart](agents.md)), its tmux name is often taken already: tmux-resurrect brought
the session back, but as a bare shell in the agent's folder with the agent gone.
Arbor reuses that session only when it can prove it is exactly that leftover,
read right before the reuse:

1. The session has the agent's name and no `@arbor-desk` mark.
2. It has one window with one pane.
3. The pane is alive and was started with no command (resurrect passes none;
   Arbor always does).
4. The program in front is a login shell (`zsh`, `bash`, `sh` or `fish`), and the
   pane's own process is a shell too.
5. Nothing runs in that shell (the pane's process has no child process).
6. The shell is in the agent's folder (after symbolic links, so `/tmp` and
   `/private/tmp` are the same).
7. The pane's process is not the agent's recorded process, and the recorded
   process is gone. If `ps` gives no clean answer, the restore is refused with
   a plain notice rather than guessed.
8. Nobody is attached to the session (`#{session_attached}` is 0): a session in
   use is never taken.
9. The session carries none of the options Arbor sets only when it starts or
   stops an agent there (`@arbor-project`, `@arbor-flags`, `@arbor-left`). A
   session that carries one is never reused.

What Arbor can and cannot prove: tmux-resurrect brings back no tmux options,
so a session that still has one of those options has lived on this tmux server
since Arbor started an agent in it. Every start of Arbor's for a project sets
`@arbor-project`, including a `:restart` of an agent you started by hand. When
the agent's pane ended there (claude quit, or you closed that pane), a shell
left in the session is one you opened (every pane Arbor starts runs a command,
which check 3 refuses): Arbor never starts the agent in it, whatever folder it
idles in, and the agent starts as `name-2`. A session with none of those
options was made
after a server restart (tmux-resurrect or your own restore), by you, or by an
Arbor older than these options; there Arbor has only checks 1 to 8. They can't
tell the agent's restored pane from a shell of yours that was the only pane
left in the session when tmux-resurrect last saved it, so in that case Arbor
reuses your shell.

`w` on a paused agent uses these same checks only when the tmux server changed
since the pause (Arbor records which server the agent ran on). On the server it
was paused on, a session under its name is never taken: the shell there is
yours. When the agent does not get its own name, the notice says the name it
got and why, for example "Resumed keen in its worktree as keen-2 (a tmux
session named keen is already there and isn't provably the empty shell a
restart leaves, so Arbor left it alone), continuing its own conversation".
`:restart` says it the same way.

When all hold, Arbor restarts that one pane with the agent
(`respawn-pane -k -c <folder> -t <pane> -- <the agent's command>`), keeping the
session and the pane id. Otherwise nothing existing is touched: the agent starts
in a new session called `name-2` (or `-3`, the first free one), and the notice
says so. No other pane or session is ever touched.

When Arbor stopped the agent's own pane in a session that also held panes of
yours (a split or a window you added), it notes that on the session
(`@arbor-left`). A `:restart`, `w` or `:close` that then finds the session
still open, with that pane gone and no other agent of Arbor's in it, starts the
agent as `name-2` and says "another pane keeps the tmux session NAME open". Your
panes are never reused, typed into or stopped, and the session keeps its marks.

The automatic sweep ([The sweep](views-and-keys.md#the-sweep-sweep)) never
closes an idle shell by itself, whatever these checks say: it can't prove Arbor
made it. It closes a session by itself only when every pane in it has ended and
still carries the note Arbor put on the pane when it started the agent recorded
under that name (`@arbor-pid`: that agent's process id, start folder and start
command), checked again inside tmux in the same command as the kill. What stays
behind until you close it with `:sweep` and `y` (or in tmux): a shell left in an
agent's session after the agent ended, the bare shells tmux-resurrect brings
back after a restart, an ended pane Arbor did not start or whose note does not
match, and, after a tmux server restart, every leftover, since the restart
drops every note.

## Arbor inside tmux

When Arbor runs inside tmux it runs in its own session. That
session is normally the one Arbor started for itself (see above). If you would
rather open Arbor from anywhere inside tmux, one binding does it (put it in
`~/.tmux.conf`; it is a suggestion, adjust the key):

```
bind-key a run-shell "tmux has-session -t =arbor 2>/dev/null || tmux new-session -d -s arbor -c ~ arbor; tmux switch-client -t =arbor"
```

It creates a session named `arbor` running `arbor` the first time and switches
to it every time. (`=arbor` makes tmux match the name exactly, so a session
called `arbor-something` is never taken for it.) That binding is your own tmux
configuration, not something Arbor does while it runs.

## See who needs you from any window

Arbor can show, in your tmux status line, how many agents and requests need you, and one key can take you to the next. Both read from the Arbor that is already running; neither starts anything or asks a model.

Two commands do it:

- `arbor waiting` prints one short line: `2 need you`, `2 need you · 1 asked` or `1 asked` (an agent that only looks like it asked a question, the guess `W` also visits), and nothing at all when none of them waits or Arbor is not running (its note is missing or older than about 20 seconds). `arbor waiting --always` prints `0 need you` or `arbor off` instead of nothing. It prints plain text only, so tmux never reads it as a format, and it makes no tmux call.
- `arbor next` does what `W` does inside Arbor (so it visits guessed questions too) and switches your own tmux client to Arbor's session and window. It types nothing into any pane. If a text box, a question, a picker or any page but the Inbox is open in Arbor, Arbor only comes to the front and says in its bottom line that someone is waiting; what you typed stays. If Arbor is not running, or `W` would find nobody, it says so in one line (in tmux's own line when called from tmux, on stderr otherwise) and changes nothing.

To try it, paste these two lines into your own `~/.tmux.conf` and reload it (`tmux source-file ~/.tmux.conf`):

```
set -g status-right "#(arbor waiting) %H:%M"
bind-key YOUR-KEY run-shell "arbor next"
```

Replace `YOUR-KEY` with a key that is free in your setup: `tmux list-keys` shows what is taken. The first line is only an example: put `#(arbor waiting)` wherever you want the count in `status-left` or `status-right`. If `arbor` is not on the PATH that tmux has, write its full path in both lines. Arbor never edits your tmux configuration.

How it works: the running Arbor rewrites a small note, `waiting.json`, in its home folder after every look at the agents (and at least every few seconds), and removes it when you quit. `arbor next` leaves a second small note, `next-request.json`, which the running Arbor picks up within a fraction of a second and removes. A request older than about 10 seconds is ignored, so one left while Arbor was not running does nothing later. If you started Arbor with `--config-dir`, give the same flag first: `arbor --config-dir DIR waiting`.

## The live view: an agent beside Arbor (`Enter`)

When Arbor runs inside tmux, `Enter` on a tmux agent shows that agent's real terminal next to Arbor, in
Arbor's own tmux window, and moves tmux's keyboard focus into it
(`select-pane -t <the agent's pane>`). Arbor stays a narrow list on the left (the
agent gets the rest of the window), the agent's live pane sits on the right, and what
you type goes straight to the agent, with no delay, because it is the
agent's own pane and not a copy. `Enter` on another agent swaps it in. `Enter`
on the agent that is shown, or quitting Arbor, puts the pane back where it came
from. Only one thing is shown at a time. Outside tmux (with `--no-tmux`), they say "start Arbor inside tmux for
the live view (tmux new -s desk, then arbor)".

**Switching with a letter.** Each agent has a stable capital letter, drawn on its
row in the list. Press the letter (hold
Shift) and that agent is swapped in beside the list and takes your typing, like
switching AeroSpace workspaces: one key, no cursor move. `W` still goes to
whoever needs you. The letters are listed in the `?` key list and the hint line,
and they are described under the keys of the [list](views-and-keys.md#keys-on-the-list). The
shown pane carries a line on its top border, for example, with prefix Ctrl-a, "F · Ctrl-a h back to Arbor · name"
(its letter, the way back to Arbor's list read from your own tmux, and the
agent's name), so you can tell which agent you are in. `Esc` puts the shown agent back. tmux has one on/off switch for the border line
and it belongs to a window, so while an agent is shown, Arbor's own window draws
a border line over its panes; Arbor's own pane's line is left blank (the list's
own title, "arbor · …", sits right below it). The
options are set by id on that one pane, Arbor's own pane and Arbor's own
window, and nowhere else: not on the server, not on any other session or
window. They are `@arbor-label` and `pane-border-format` on the shown pane,
`pane-border-format` on Arbor's pane (set to blank), and `pane-border-status` on Arbor's window
(what the window had set before is written down in `@arbor-border-prev` and
given back). They are removed the moment the pane is swapped out, put back or
Arbor quits, and the next start of Arbor clears them if Arbor crashed. A popup
switcher that works from inside an agent's pane would need a tmux key binding, which Arbor never adds, so from an agent's pane
you press your own pane key to get back to the list first.

To get back to Arbor's list, use your own tmux pane key. Arbor names it in the
status line and in the right pane, read from your tmux (the binding for
`select-pane -L`; tmux's default is the prefix then `←`, shown for example as
"Ctrl-b ←"). Arbor never adds or changes a tmux
key binding or setting. Arbor only ever changes
one thing of tmux's: a pane option it sets on the pane it moved
(`@arbor-origin`), plus a second one (`@arbor-holder`) on its stand-in pane.
The one other thing is the border label of the agent letters, which is
described under "Switching with a letter" above and only lives while an agent
is shown.

**How it works.** Arbor splits its own window to make a small stand-in pane
and swaps it with the agent's pane (`swap-pane`). The agent's pane, with its
program, screen and scrollback, now sits beside Arbor; the stand-in sits in
the agent's old place, so that window and session stay alive, and its note
says "Press Enter on it in Arbor to put it back". Putting back is the same swap, then the
stand-in exits on its own (Arbor types one exact line into it; nothing is ever
killed). Arbor does not use `join-pane`, because an agent that is alone in
its session (the usual case for an agent Arbor started) would take its whole session
with it, and it does not use a nested tmux client, because that resizes the agent's window for good.

**Safety.**

- Only a pane Arbor identified as an agent is moved: a Claude Code pane by the
  agent's process id (still inside that pane), another program's pane by the program
  tmux runs there. It is checked again right before the move, with the same
  checks as typing into an agent. Never Arbor's own pane or session, never a
  shell, never a pane it can't identify.
- An agent's pane is never killed or respawned, and nothing is typed into an
  agent. Arbor never closes an agent's pane. The one pane of this kind it does
  close is a viewer it opened for another computer's agent, with the proof
  described in [Safety](safety.md#other-machines).
- Every moved pane carries `@arbor-origin` (the process id of the Arbor that
  moved it, its session, window id and name, window and pane number, and the
  window's layout). When Arbor starts it puts back every pane carrying that
  marker whose Arbor is no longer running, so a crash (even `kill -9`) while
  showing is repaired by the next start. A pane that another running Arbor is
  showing is left alone, and a pane without the marker is never touched.
- If the window the pane came from was closed meanwhile, it goes to a new
  window in its original session (same name, same number if free). The session
  is found by its tmux id, with the name only as a fallback. If the session is
  gone too, Arbor makes a detached session with the old name and puts the agent
  in it, so it is filed under its own name again; only if that fails does it go
  to a new window in Arbor's own session.
- The stand-in ignores Ctrl-C, Ctrl-\, Ctrl-Z and Ctrl-D, and exits only on the
  one line Arbor types into it. It turns `remain-on-exit` off for itself (a pane
  option on that pane only). The marker's owner counts as alive only while that
  process id is still running the same program as this Arbor, so a reused process
  id never keeps a pane from being put back.
- If the swap goes through but tmux's answer is lost (a timeout), Arbor looks
  where the pane is and carries on as shown, rather than undoing a move that
  happened.
- Arbor's own window gets its layout back when the pane leaves.
- Closing Arbor's window (or the agent's pane) with tmux's own keys while an
  agent is shown closes the agent's pane with it, as it would anywhere else.
  Quit Arbor, or press `Enter` on the shown agent again, first.
- While an agent is shown, answering it from Arbor (`A`, `r`) is refused with
  "It's open beside Arbor: type in it directly" (its pane is not in its own
  session, so the usual checks could not pass); type in the pane itself.

## Keeping the lead prompt after /clear

An agent started from an identity with a `prompt_file` gets the prompt file added to
its system prompt (Arbor reads the file in place and never copies it). In a
live check, that prompt survived `/clear`: after clearing the conversation the
agent still quoted the first heading of the file. If you want a second layer of
insurance, for example because a Claude Code update changes that, Arbor also
sets the variable `ARBOR_LEAD_PROMPT` to the file's absolute path in the
agent's environment, and the script `contrib/hooks/arbor-lead-prompt.sh` in the repository (shown below) is a hook that
prints the file again whenever a session restarts after `/clear` or `/compact`.
Arbor never edits your Claude Code settings, so set it up yourself:

1. Save this script as `~/.claude/hooks/arbor-lead-prompt.sh` and make it executable (`chmod +x`):

   ```sh
   #!/bin/sh
   # Prints the lead prompt of an agent that Arbor started, so a Claude Code
   # SessionStart hook can put it back into the conversation after /clear or
   # /compact. Arbor sets ARBOR_LEAD_PROMPT to the prompt file's path. For any
   # other session the variable is empty and this prints nothing.
   [ -n "$ARBOR_LEAD_PROMPT" ] && [ -r "$ARBOR_LEAD_PROMPT" ] && cat "$ARBOR_LEAD_PROMPT"; exit 0
   ```

2. Add this to `~/.claude/settings.json` (merge it with any `hooks` you have):

   ```json
   {
     "hooks": {
       "SessionStart": [
         {
           "matcher": "clear|compact",
           "hooks": [
             { "type": "command", "command": "~/.claude/hooks/arbor-lead-prompt.sh" }
           ]
         }
       ]
     }
   }
   ```

The script prints nothing unless `ARBOR_LEAD_PROMPT` names a readable file, so
it does nothing for sessions Arbor did not start. For leads you start by hand,
set the same variable in your own `claude-lead` shell function (for example
`ARBOR_LEAD_PROMPT=~/.claude/lead-prompt.md claude ...`) to get the same
insurance there.

