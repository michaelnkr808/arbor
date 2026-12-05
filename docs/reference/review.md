# Review

The `:review` action: a second reader looks over a branch before you merge it, and can post what it found on the pull request.

## Reviewing a branch

`:review` asks a second reader to look over a branch before it is merged, and can
post what it found on the branch's pull request.

**Where it works.**
- On a `worker worktree` row (they are hidden until you run
  `:worktrees`), and on a tmux agent that
  lives in a worktree (a Claude Code agent in `<repo>/.claude/worktrees/<name>`,
  or a Codex agent whose folder is a linked git worktree).

The target is a folder plus a base: the branch the folder is on, compared with
the repository's default branch (the branch `origin/HEAD` points at, else the
first of `origin/main`, `origin/master`, `main` and `master` that exists). A
folder on the base branch itself, or on a branch with no commits beyond it, is
refused in plain words. On the headless path only committed work is reviewed
(`base...HEAD`). Codex's own `--base` review may also look at uncommitted edits
in the folder.

**Which roles.** `:review` opens a small picker of the roles whose kind is `review`
(see [Roles](roles.md#roles)), with the built-in Reviewer first. A role whose backend can't run a
review here is listed with a red mark and refused when you press enter. Only
Codex and Claude Code run reviews.

**Two ways it runs.**
- A role on the **codex** backend runs `codex exec review --base <branch>`:
  Codex reads the repository itself, on your ChatGPT subscription. Codex does
  not accept extra instructions together with `--base`, so the role's prompt
  is not used on this path (its model and effort are). The saved Codex
  session the review leaves behind is deleted afterwards (only the one this
  review created).
- A role on the **claudecode** backend gets the diff as one message: `git diff
  <base>...HEAD`, built with the same hardening Arbor uses everywhere (no
  external diff or textconv program, the repository's filter programs blanked,
  submodules not inspected, no `GIT_*` variables; the same git runner the
  list uses for changed files), cut at 200,000 characters
  with a "diff truncated" note where it was cut. The role's prompt is the
  system prompt (its body, its `prompt_file`, or a plain default), the diff is
  the user message, ending with "Review this change. Report concrete problems
  with file:line.", and it goes through Claude Code headless on your
  subscription, like a one-shot turn. No session is saved.

The right pane says "Reviewing with <role>..." while it runs. `x` (or Esc)
cancels and kills the process. A review that fails shows its reason in the
pane.

**The findings** appear in the right pane, scrollable (`j`/`k`, space and
`pgup`/`pgdn`, `g`/`G`, the wheel), under a header with the role, the branch
and the base. The text is cleaned of terminal control codes first. In the
pane:

| Key | Action |
| --- | --- |
| `p` | Post the findings as a comment on the branch's pull request |
| `e` | Open the findings in `$EDITOR` (a temp file, removed afterwards), for reading |
| `Esc` | Close the findings |

`p` runs `gh pr view --json number,state,url` in the folder. If the reviewer
returned no findings it says "Nothing to post". With no open pull request
(or no `gh`) it says so in the pane and does nothing; any other `gh` failure
(login, network) is shown as gh's own message. With an open one it asks "Post
this review as a comment on <owner/repo>#N? y/n". Any key but `y` means no
(the pane says "Not posted"); `y` posts with `gh pr comment N --body-file
<temp file>`, once (a second `p` says it was already posted). `gh` runs with
the AI key variables, every `GIT_*` variable, `GH_REPO` and `GH_HOST` removed
from its environment (so it cannot be sent to another repository or server),
and uses your own `gh` login.

**Privacy.** The findings are kept in memory for the session and never written
to a file by Arbor (the temp files for `e` and `p` are removed). The daily log
gets two names-only lines: `Review "<role>" ran on <branch>` and, after a
post, `Review posted on PR #N`.

## An outside check of any pull request: arbor check

Every agent in Arbor is Claude, so they share blind spots. `arbor check N` asks
an AI that is not Claude for a review of pull request `N` and posts it on the
pull request. A lead runs it before it hands a pull request on; you can run it in
any shell. Run it inside the repository (gh finds the repository from the
folder); `arbor check` with no number checks the pull request of the branch
checked out there. `#N` works too. Give `--config-dir DIR` first
(`arbor --config-dir DIR check 12`) to use another Arbor home's settings and
count.

What it does, in order:

1. Asks `gh pr view` for the pull request: it must be open. Its head commit is
   what gets reviewed.
2. Stops when that head commit was reviewed already, by `arbor check` or by the
   [automatic review](#automatic-review-of-the-pull-requests-arbor-opens) (they
   share one record in `outside-check.json`), or when a comment with that head's
   invisible marker is on the pull request.
3. Fetches the diff with `gh pr diff` (the first 256 KiB are sent; the prompt
   says when it was cut).
4. Picks the checker chosen in Settings (Backends tab, "Outside checker") and
   takes one of the day's checks ("Codex checks per day", shared with the
   automatic review and the decisions-log read, across every Arbor window).
   Codex is used when it is installed, the cap is not reached, and its own
   limits do not say the plan is at 90% of a window. The custom command is used
   when it is set and found.
5. Runs the checker on the review prompt and the diff, in an empty scratch folder
   inside the Arbor home: Codex as `codex exec` in its read-only sandbox, with
   its shell tool off and no saved session; the custom command with its saved
   words and no shell (see [Settings](settings.md)). Nothing else of the project
   is sent.
6. Posts the findings as one comment, through a temp file and
   `gh pr comment N --body-file`, with gh's clean environment. Its first line is
   `Arbor review (Codex)` or `Arbor review (NAME)` (NAME is the custom
   program's file name) with the head's invisible marker, so the automatic
   review never reviews that head again; the findings follow in a fenced block,
   so an `@name` or "Fixes #12" in them notifies nobody and closes nothing.
   Findings longer than 60,000 characters are cut, ending with a line
   "(cut: N more characters)", so the comment stays under GitHub's limit (the
   automatic review cuts them the same way).
7. Prints a short summary: who reviewed, where it was posted, how many findings,
   and the first few lines.

A checker that is off, missing, over the day's cap or failing never blocks:
nothing is posted, the command says why in one line ("No outside check of
owner/repo#12: Codex not installed.") and exits 0. There is no Claude fallback
here: the point is a mind that is not Claude. A run that ran the checker counts
against the day's limit even when it failed: when the checker fails, the head is
not recorded, so you can run it again, and that run uses another check. When
only the post fails, the finished review is kept in the Arbor home
(`outside-pending/`, one file per head, mode 0600) with the head's record, and
the next `arbor check` of that head posts it without running the checker again
and without using another check (it says so); the file goes once the comment is
posted, or once a comment with that head's marker is on the pull request. Exit status: 0 when the review was posted or not run for a
stated reason, 1 when the pull request could not be found or read or the
comment could not be posted, 2 for a wrong argument (`arbor check --help`
shows the usage).

## Automatic review of the pull requests Arbor opens

Every agent in Arbor is Claude, so they share blind spots. When you have a
Codex plan, Arbor uses it, within a daily cap, as a second opinion (the
`Codex checks per day` row in [Settings](settings.md)). The automatic review is
one of the two uses; the other is the [decisions-log read](agents.md#the-codex-read-of-a-leads-decisions).

**When it runs.** For the pull requests an autopilot run opens (Arbor looks when
the run ends, and at most every 30 minutes while it runs). Only those: a pull
request Arbor did not open through the autopilot is never reviewed, and neither is
one another session of yours opened in the same repository. The autopilot's brief
tells its agent to write one line `PR: <url>` in its decisions log for each pull
request it opens, and Arbor reviews only the pull requests named that way in that
run's log (a plain file written after the run began) that are open, created after
the run began, in the run's repository, from your own `gh` login and not from a
fork.

**Only what was pushed.** A pull request is reviewed when its branch is checked
out in the agent's folder (or a worktree under it) at exactly the commit that was
pushed and, for the autopilot, with nothing uncommitted. Otherwise it is skipped
this time with no record, and tried again on the next look.

**One review per head commit.** Each pull request head is reviewed once, ever,
whoever asks first (every review shares one record in
`outside-check.json`, keyed by repository, pull request number and head commit,
under a lock, so two Arbor windows never both review it). A review that fails is
not tried again for that head; a new commit pushed later is a new head and is
reviewed once. The comment's first line carries an invisible marker with the head
commit, and before posting Arbor reads the pull request's comments and stays
quiet when the marker is there.

**The outside checker first, Claude as the fallback.** The review runs on the
checker chosen in Settings ("Outside checker" on the Backends tab). With the
custom command chosen, the command gets the review prompt and the branch's diff
against its base (`git diff BASE...HEAD`, the first 256 KiB) on its standard
input, as `arbor check` sends it, and the header is `Arbor review (NAME)`; when
it is not set or not found, over the cap, or fails, the review falls back to
Claude with `no custom checker command set`, `NAME not found`, `outside check
cap reached` or `NAME did not run`. With the checker off it runs on Claude with
`outside checker off`. With Codex chosen (the default) the review runs on Codex
(`codex exec review --base`, as on the Codex path above, now with `-c sandbox_mode="read-only"` and `-c approval_policy="never"` so the owner's config can never give an unattended review write access; this applies to `R` too) when Codex is
installed, the day's cap is not used up, and Codex's own rate limits (read the
way the Home view reads them) do not say the plan is at 90% of a window (a limits
read that fails does not stop it). Otherwise it runs on your default Claude
reviewer: the first review role on the Claude Code backend, the built-in
Reviewer first (the role `R` picks by default). With no such role the review is
skipped and Arbor says so (a notice and a daily-log line). A Codex review that fails also falls back to Claude.

**The comment.** The findings are posted once as one pull request comment (it goes through the
posting code `p` uses: a temp file, `gh pr comment N --body-file`, `gh`'s clean
environment). Its first line says who reviewed (followed by the invisible head marker):

- `Arbor review (Codex)`
- `Arbor review (Claude, Codex cap reached)`, and likewise `Codex near its plan
  limit`, `Codex not installed`, `Codex checks off` (the row set to off) and
  `Codex did not run`.
- `Arbor review (NAME)` for the custom command, and on Claude
  `Arbor review (Claude, outside checker off)`, `no custom checker command set`,
  `NAME not found`, `outside check cap reached` and `NAME did not run`.

The findings follow in a fenced block, so an `@name` or "Fixes #12" in them
notifies nobody and closes nothing. A post that fails never causes a second
review or a switch to Claude: the findings are kept and the autopilot's next look
tries the post once more, and then gives up with a daily-log line. The diff (or, on Codex, the repository's
branch) is the only project text sent, as with `R`. Nothing is written outside
the Arbor home except this comment. "Codex auto review" off in Settings turns
all of this off: the autopilot's pull requests get no review.

**The daily cap.** "Codex checks per day" (6 by default, 0 is off) counts the
automatic reviews that ran on Codex and the decisions-log reads together. The
count lives in `outside-check.json`, is shared by every Arbor window on the
home, and starts again at local midnight. A skipped or capped use says why in
the daily log, and a review that fell back says it in its first line.
