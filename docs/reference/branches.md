# Branches, ship and pause

Branching an agent into its own worktree, folding the branch back, shipping it as a pull request, pausing and resuming it, and looking at its diff. These keys (`b`, `u`, `P`, `w`, `D`) work on the agent under the cursor.

## Agent branches

The idea in plain words: an agent branch is a second copy of an agent working
on a copy of the code. It remembers everything the parent did, but it has its
own folder and its own git branch, so the two can't step on each other.

The parent can also be a Claude session you started yourself in tmux (marked
`outside`, see [Sessions you started yourself](agents.md#sessions-you-started-yourself)).
`b` then works while that session is idle; `u` and `P` on the session itself
only say to branch it first, since the folding and shipping are of the copy.

`b` on an agent. Arbor asks what the copy should do first (that becomes its
first message). The right pane's header says in full what Enter will do, for
example "Branch calm-fern into a new worktree from arbor/calm-fern; uncommitted
work is included. Enter starts, Esc cancels." When Arbor can read the parent's
real context size from its session file (see [Agents](agents.md), token
figures), the header adds "Its context is about 38k tokens, and the branch
replays all of it" (a percentage for Codex); when the size is unknown it says
nothing about size, never an estimate. Enter then does, with no second
question:

1. **Snapshot.** It builds a commit of the parent's code as it is right now,
   uncommitted edits and new files included, `.gitignore` respected, without
   touching the parent's files, index, stash or HEAD (a branch from the project
   folder reads your checkout and writes only git objects). It refuses if a new,
   unignored file looks like a secret (`.env`, keys, credentials) and warns if
   the new files are over 50 MB. The snapshot is taken at Enter, and the notice
   after the start gives its time ("Started calm-fern from the snapshot at
   15:04:05"), followed by any size warning (an agent that is still writing can
   change things a moment later). Esc before Enter makes nothing.
2. **Folder.** A worktree `<home>/worktrees/<project id>/<name>` and a
   branch `arbor/<name>` are made from the snapshot.
3. **Start.** The agent starts in that folder in tmux, forking the parent's
   conversation: `claude --model <the parent's model> --resume <id>
   --fork-session '<instruction>'`, or `codex fork <thread id> -C <folder>
   --no-daemon '<instruction>'`. The child gets the child-session environment
   (no `CLAUDECODE`, `CLAUDE_CODE_*` plumbing or `CODEX_COMPANION_*`) on top of
   the usual key stripping. The parent keeps running untouched.

**Large new files.** Before anything is written (before the snapshot), Arbor
adds up the new, unignored files the snapshot would carry (with a read-only check that runs git with the same hardening as every other git call:
fsmonitor off, hooks and filter programs blanked, a cleaned environment). Normally that is small and Enter goes straight on. Over 50 MB the
question stays open with a warning in its header, "the new, untracked files add
up to about 80 MB, and the branch would carry them. Enter again starts anyway,
Esc cancels", and a second Enter (or Esc) decides; nothing has been written
until then. A size that can't be read goes on (the snapshot refuses what it
must).

If a step fails the later ones do not run (a folder made for a start that failed
is taken back). A trust dialog or Codex's update screen can appear the first
time an agent runs in a repo: the status line says "stuck? Enter shows it"; Arbor
never answers those for you.

The child is listed under its parent. It is an ordinary agent (it follows the
live agent), and Arbor saves its folder, branch, base branch, fork point (the
snapshot commit), parent and paused flag. A worker that a Claude Code lead
started can't be forked. Arbor also records the tmux session, pane id and
process id it started the child in; that record is what lets a fold or a pause
stop the child later (see below).

## Folding an agent branch

The idea in plain words: folding brings a child agent's work home. Its code is
merged into the parent's branch and the parent is told, in a few lines, what the
child did and why. Nothing lands until you press `y`, and if the code can't land
cleanly, no code changes at all: Arbor offers to ask the parent to do the merge
itself.

`u` on an agent branch (or on a top-level agent started in its own worktree):

1. **Commit.** The child's uncommitted changes become a commit on its own
   `arbor/<name>` branch ("arbor: fold <title>"). New files are included,
   `.gitignore` is respected, and a new file that looks like a secret stops the
   fold. This is the only write before you answer.
2. **Summary.** The Fold role writes a short note from a throwaway copy of the
   child's session (`--resume <id> --fork-session`, or `codex exec fork`); the
   child itself is never resumed or typed into. If the role is on another
   program, the copy runs on the child's own program with the role's model when
   it can; with no session to copy, it works from the end of the transcript.
   The copy gets your Code Mode setting (`CLAUDE_CODE_EXPERIMENTAL_CODE_MODE`
   from Arbor's environment, else from the `env` block of your
   `~/.claude/settings.json`) as `--settings '{"env":{...}}'` holding only that
   key, and nothing else from your settings, since Claude Code won't resume a
   session started in Code Mode with Code Mode off. (Code Mode is an experimental
   Claude Code feature; if you don't use it, nothing changes.)
   When the copy still fails, it works from the end of the transcript; the pane says
   why in a few words, and Claude Code's own message goes to the log.
   **The shape of every summary** (fold, finish and ship):
   the prompt asks for two or three sentences on what changed and why, with no
   questions and no list of worries; whatever comes back is cut to 500
   characters at the end of a sentence. The
   pull request body (`P`, or `p` in a fold) is that same text, so there is one
   short note to read. The summary runs on the smaller model of the Summary
   model setting (haiku by default on Claude Code, see [Settings](settings.md)),
   unless a Fold role names its own model.
3. **The pane** shows the summary (`e` edits it), the files changed since the
   fork point with +/- counts, the result of a dry merge into the parent's
   branch (`git merge-tree`, which changes nothing), whether the parent's folder
   is clean and on its branch, and the ignored files (`node_modules`, `.env`,
   logs) that removing the child's folder would delete.

Then:

- **`y` when the merge is clean:** the question names exactly what changes,
  for example "Merge arbor/x into main? y/n (in ~/code/app, ...)"; the pane
  shows the whole question. Arbor merges the
  exact commit the pane showed (it refuses if the branch moved meanwhile) into
  the parent's branch in the parent's folder, with `--no-ff` and the title and
  summary as the message. The notice gives the merge commit and an exact undo
  that names the commit the branch was on just before (for example "undo: git
  reset --merge 1a2b3c..."); Arbor only shows it and never runs it. It then
  types the summary into the parent through the usual answering path, starting
  "Folded from <child>: ", saying the code is now merged and which files
  changed under it. Only after the merge worked does it stop the child (only
  the tmux pane it recorded starting, see
  [Safety](safety.md#other-sessions-and-other-programs)), remove its folder and
  delete its merged branch. The child is then finished.
  - If the child can't be confirmed as the agent Arbor started, nothing is
    stopped and its folder and branch stay. The code is merged, but the child
    is not shown as folded: it stays a live agent marked "merged, still
    running".
  - If any other tmux pane is still working inside the child's folder (a
    shell, another agent), the folder and the branch stay; the notice names the
    pane, and the row says "folded, folder kept".
- **`y` when the parent's folder has uncommitted changes, or the merge would
  conflict:** no code changes. The pane says plainly, in its first lines, why the direct merge was
  refused ("Because parent's worktree has uncommitted changes (2 files)" or
  "Because the merge would conflict"). Arbor types the summary into the parent
  followed by "Please merge branch arbor/<name> into your branch and resolve
  conflicts." The child keeps running and keeps its folder and branch, and its
  row says "merge asked" (saved, so it survives a restart). The same offer
  appears if the parent's folder changes between the pane and `y`.
  - **Finishing it.** After each poll Arbor checks, off the screen thread and
    with read-only git, whether the child's branch is now part of the parent's
    branch. When the parent has merged it the row says "merged by parent" and
    the status line tells you. Press `u` on it again for one confirm: "Stop
    <child> and remove its worktree and branch arbor/<name>? y/n (folder
    <folder>)". On `y`
    Arbor checks again that the branch is merged and that the child's folder
    has nothing uncommitted, then uses the same guards as a fold's cleanup:
    only the tmux pane it recorded starting is stopped, the folder stays while
    any pane is in it, the branch is deleted only once merged, and the saved
    folder and branch are re-checked as Arbor's own. If a guard refuses, the
    notice says why and nothing more changes. `n` cancels. A finished child
    is then done, with the summary that was sent.
- **`n` or Esc** cancels: nothing is merged, sent or stopped (the commit of step
  1 stays on the child's own branch).

The parent's folder is its own worktree when it has one, or the project folder
for a parent that works there (which must then be on the branch the child
started from). A merge into the project folder under a live parent is the
explicit fold-into-base step, with two more guards: Arbor merges only while the
parent is at rest, meaning idle at its input prompt or done. Working, or
waiting at a permission prompt mid-turn, gives "The parent is busy; fold when
it stops"; a state not known yet (right after a restart, before the first
poll) gives "The parent's state isn't known yet; try again in a moment". This
is checked when you press `u` and again right before the merge, and the question names that folder
and branch. Every saved folder and branch is checked again before git
writes anything: the child's (and an agent parent's) folder must be exactly
`<home>/worktrees/<project id>/<name>` on the branch `arbor/<name>`, and the
child's folder must still be on that branch. A session file edited to point
elsewhere is refused.

**A top-level worktree agent** has no parent agent, so the pane offers two
endings instead: `y` merges into the base branch in the project folder (only
when that folder is clean, on the base branch, and the dry merge is clean; then
the child is stopped and cleaned up as above), or `p` pushes `arbor/<name>` to
`origin` and opens a pull request against the base branch with the summary as
its body (`gh pr create`; the agent, folder and branch stay).

## Shipping and pausing an agent

The idea in plain words: `P` sends an agent's work upstream (commit, push, pull
request) and `w` puts an agent down and picks it up later. Neither merges
anything, and neither removes anything: the folder and the branch stay put.
`P` works on an agent that has its own worktree (an agent branch, or a top-level
agent started in a worktree). `w` works on those, and on an agent Arbor started
in the project folder itself (see the end of the `w` section).

### `P`: commit, push, pull request

The pane shows the branch and the base branch it would be compared with, how
many files are uncommitted, the commit message (the agent's title, then the Fold
role's summary written from a throwaway copy of the agent's session; `e` edits
it) and the files changed since the fork point with +/- counts. A title that is
only the agent's name (an agent started with `c` is titled by its name) says
nothing about the change, so the commit and pull request title is then the
title Claude Code gave the session, or else the summary's first sentence made
into a title ("I created x" becomes "Created x"; kept whole when it fits in
72 characters, else cut at the last word break that fits). An agent started from the base branch has no saved fork point; its
fork point is where its branch and the base branch last shared history (the
same base `D` compares with). If no session
can be copied (a paused or ended agent), the message is a plain
"Changes from <name> on <branch>." that you can edit. Nothing is written until
`y`. Then, one step at a time:

1. Commit everything pending on the agent's `arbor/<name>` branch (new files
   included, `.gitignore` respected; a new file that looks like a secret stops
   it).
2. Push that branch to `origin`: a plain push of that one branch, never forced,
   nothing else. Arbor refuses if the repository's own settings name a program
   to run for pushing.
3. Run `gh pr create --base <base branch> --head <branch> --title <title>
   --body <summary>`. `git` and `gh` run with the stripped environment (no
   API-key variables, no `GIT_*` variables).

With no remote called `origin` it says so and stops after the commit. With no
`gh` installed, or `gh` not logged in, it says so and stops after the push. Any
other failure (a rejected push, a `gh` error) keeps the pane open so `y` can try
again; the commit is not made twice. `n` or Esc cancels with nothing changed.
On success the notice gives the pull request's address; the agent keeps running.

### `w`: pause and resume

`w` on a running agent asks "Pause <name>? y/n (commits its changes; the folder
and branch stay)". On `y`:

1. Arbor commits what is pending on the agent's branch with the message
   "arbor: pause".
2. Arbor stops the agent through the same recorded-identity check a fold uses:
   only the tmux pane and process Arbor recorded when it started the agent. If
   the check fails (Arbor did not start it, the pane now runs something else),
   nothing is stopped, the agent is not paused, and the notice says why (the
   commit stays on the branch).

A resumed agent is started under its own name (`--name` is its tmux session name), so the row keeps that name.

The throwaway copy of an agent's conversation that writes a fold, finish or
ship summary is run by Arbor itself. It is hidden from the list (a session that is a child process of Arbor is never one of your agents).

Pause **never removes the worktree**. The folder, its ignored files (`node_modules`,
`.env`, build output) and the branch stay exactly where they are, because resume
needs the same path. The row shows `paused`. A paused
agent counts as nothing in "needs you", is not marked ended when it stops being
listed, and survives restarts (it is a saved flag on the agent's link, with the session id
the agent's own program knows it by, read at pause time). It can't
be folded until it is resumed; `P` still works on it. Arbor must have started the
agent in tmux (it needs the recorded pane) and, for Claude Code, be able to find
the agent's session id (a few seconds after it starts; otherwise the pause
says so and does nothing).

`w` on a paused agent resumes it, with no question:

1. If the worktree folder is missing (removed by hand, say), Arbor puts it back
   at the same path from the branch (`git worktree add <path> <branch>`).
2. It starts the agent again in that folder in tmux, continuing **its own**
   session, not a fork: `claude --resume <the session id saved at pause>`, or
   `codex resume <thread id> -C <folder> --no-daemon` (the thread is found from
   the folder). The same path keeps Claude Code's lookup of the session working.
   The new agent gets the child-session environment and the usual key stripping,
   and Arbor records its new pane and process so it can later be stopped the
   same way. Until the next poll lists it (and ties it to the same row, as for any
   agent Arbor starts) it shows "starting".

If the start fails the agent stays paused and the notice says why. A resumed Claude Code agent
gets back the model, identity, effort and extra flags Arbor recorded for it,
and skips permission prompts only when it was started that way.

**An agent in the project folder** (started with `^F` on the name question, so
it has no worktree of its own) is paused the same way, minus the git part:
`w` asks "Pause <name>? y/n (stops it and keeps its conversation; nothing is
committed)", and `y` stops only the tmux pane and process Arbor recorded.
Nothing is committed, because other agents may share that folder, and no folder
or branch changes. Its record and conversation stay, and its row shows
`paused`. `w` on it resumes it in the same folder with
`claude --resume <the session id saved at pause>`, under its own name, with its
extra flags, and with permission prompts skipped only when it was started that way. `P`, `u` and `D` still need a worktree of its own.
A Codex agent is paused this way only in a worktree of its own (in a shared
folder Arbor can't tell which of its conversations to continue).

**Right after `:restart`, `R` or a resume** the list still shows the agent's
row from before for a moment, until the next poll lists the new process. `w`
on that row works at once: Arbor's own record of the start (the tmux session,
pane and process it just started, and the conversation it continued) says
which agent it is, and the stop acts only on that process.

## Diffs in the right pane

The idea in plain words: an agent with its own folder and branch has been
changing code, and this is the quick way to look at what it did without leaving
Arbor.

`D` on an agent that has its own worktree (an agent branch, or an agent started
in a worktree) turns the right pane into a diff. Pressing `D` again cycles:

1. the normal pane,
2. **against the fork point**: what this agent itself changed since it was
   forked or started,
3. **against the base branch**: everything this branch would add to the base
   branch, measured from the merge-base (where the two last agreed), so changes
   the base made after the fork are not shown backwards; this is what would land
   when it is folded back,
4. the normal pane again (a step with nothing to compare with, such as a
   missing fork point, is skipped).

The pane lists the changed files with `+` and `-` line counts, then the diff
with added and removed lines colored. Uncommitted changes and new files are
included. Scroll with Shift+Up and Shift+Down or the mouse wheel (the same in
vim mode). The diff is read once when you press `D`; press `D` through the
cycle to read it again. Moving to another agent puts the right pane back to
normal.

Output is capped at 256 KB, and a diff that is longer shows a note saying so at
the bottom (run `git diff` in the worktree for the rest); at most 500 files are
listed. No external diff or textconv program is run, and control characters in
the files are removed, the same hardening as the review.

On an agent without its own worktree, `D` does nothing but say so.
