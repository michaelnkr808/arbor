# Review

The `:review` action: a second reader looks over a branch before you merge it, and can post what it found on the pull request.

## Reviewing a branch

`:review` asks a second reader to look over a branch before it is merged, and can
post what it found on the branch's pull request.

**Where it works.**
- On a `worker worktree` row (they are hidden until you run
  `:worktrees`), and on a tmux agent that
  lives in a worktree (a Claude Code agent in `<repo>/.claude/worktrees/<name>`,
  a Claude Code agent started with `c`, which works in a worktree Arbor made
  under its own home, or a Codex agent whose folder is a linked git worktree).
- Anything else is refused with a sentence saying where a review can start: an
  agent in no worktree is not reviewed from its own row; `:review` works on a
  worker worktree row (`:worktrees` shows them) or on an agent that works in a
  worktree.

The target is a folder plus a base: the branch the folder is on, compared with
the base Arbor recorded for an agent it started with `c` (Claude Code or Codex) (the branch the project
was on when the agent started; if git no longer has it, the default branch is
used instead), or else with the
repository's default branch (the branch `origin/HEAD` points at, else the
first of `origin/main`, `origin/master`, `main` and `master` that exists). A
folder on the base branch itself, or on a branch with no commits beyond it, is
refused in plain words. On the headless path only committed work is reviewed
(`base...HEAD`). Codex's own `--base` review may also look at uncommitted edits
in the folder.

**Which identities.** `:review` opens a small picker of the identities whose kind is `review`
(see [Identities](roles.md#identity-files)), with the built-in Reviewer first. An identity whose backend can't run a
review here is listed with a red mark and refused when you press enter. Codex,
Claude Code and OpenCode run reviews; an identity on Grok Build, Antigravity or
Muse Code is refused ("Reviews on Grok Build come later").

**Which model.** The picker shows each identity with its backend and the model the
review would run on (the identity's own model; for a Claude Code identity with none,
the model chosen in Settings, else Arbor's default). `h` / `l` (or the left and
right arrows) step the model of the identity under the cursor through one list and
stop at the ends (no wrap). For a Claude Code identity the list is the same as the
`c` picker's Model list (sonnet, opus, fable, haiku) and nothing else: a Claude Code review always runs
on a named model. A full model name the identity file holds that is not in the list
is added first. A Codex identity has
its own model (if it names one), then `default`, which passes no `-m` so Codex
picks. The first time the picker is on a Codex row in a run, Arbor reads the
models Codex offers now in the background (`codex debug models`, which
refreshes Codex's own catalog as every Codex start does; no turn; 5 seconds at
most, 2 MiB at most, one read at a time). When that read fails or runs out of
time, Arbor reads the list built into the installed codex program instead
(`codex debug models --bundled`: no login, no network; 5 more seconds at
most), which may be out of date, and the daily log says so. When Codex itself
can't refresh (offline, say) it still answers, with the list it saved last or
its built-in one, and Arbor can't tell that apart. The read runs with the same environment as the `c` picker's: your `CODEX_HOME`, `CODEX_CA_CERTIFICATE` and `SSL_CERT_FILE` are kept and key variables are left out. The Codex row then offers those
models in Codex's own order (only the ones Codex marks for listing, at most 50, names of letters,
digits and `. - _ / :` that do not start with `-`, `.` or `/`), then `default`. A
model the identity names that the list does not have is added first. While the list
loads, or if the read fails, the row keeps the short list above and nothing
shows on screen (a failure leaves one line in the daily log). A read that ran
out of time, or found no codex program, is tried again the next time the
picker is on a Codex row; any other failure is not tried again in the same run.
When the list arrives with the picker open, the row stays on the same name.
Quitting Arbor ends the read. The row starts on the identity's own model; when you step away from it, a dim
note says which model the identity usually runs on, such as `(usually sonnet)`. The model name is kept whole (control characters and newlines removed, up to 120 characters) and the posted comment names it in full; the screen clips it to the width where it draws. The
choice is for this one review: nothing is written to the identity file, and a review
started without the picker (the automatic review, `arbor check`) always uses the
identity's own model as before. Effort is not offered in the picker; the identity's
effort is used (unless you switched the provider, below).

**Which provider.** `Tab` switches the provider for this one review, from Claude Code to Codex and back (it wraps; a later provider joins the same cycle). When the `opencode` program is on your PATH, OpenCode joins the cycle after Codex, so a review can run on another program than the one that wrote the code; its list is the identity's own OpenCode model when the identity is on OpenCode, then `default` (no `--model`, so OpenCode's own choice applies). A Claude or Codex model is never carried over to OpenCode.
The row then reads `Claude Code → Codex` (`claude → codex` when the picker is narrow), and the dim note says what the identity usually
runs on, such as `(usually Claude Code, sonnet)`. The model list becomes the new provider's, never the other's: Claude Code
gets its list and starts on the model chosen in Settings; Codex gets the model chosen in Settings (else Arbor's default) and `default`
(no `-m`). Each provider keeps the model you stepped to while you look at the other. An identity
that runs on Codex (its own provider or after a switch) has its prompt ignored, because Codex's review takes no instructions with `--base`, and the picker says so in a
dim line before you press Enter. An identity switched to Claude Code uses its own prompt, or the plain default. The identity's effort is
not passed on after a switch (its words differ between the two providers); the provider's own default applies. The picker also says so in a dim line before you press Enter ("Effort: the provider's default, not this identity's.") when the identity has an effort. If the provider an identity runs on can't run (Codex not
installed, Claude Code not installed), whether it is the identity's own or one you switched to, its row is marked and says why, and Enter refuses with the same words; Tab still moves on. A Codex that is installed but not
logged in is not marked on the row: the review starts and fails in the pane with Codex's own words. Nothing is written
to the identity file, and a review started without the picker never switches. The pane's header and the posted comment name the provider
only after a switch: `Review: Reviewer · Codex · gpt-6-luna` and `**Review: Reviewer (Codex, gpt-6-luna)**`.

**Two ways it runs.**
- An identity on the **codex** backend runs `codex exec review --base <branch>`:
  Codex reads the repository itself, on your ChatGPT subscription. Codex does
  not accept extra instructions together with `--base`, so the identity's prompt
  is not used on this path (its model and effort are). The saved Codex
  session the review leaves behind is deleted afterwards (only the one this
  review created).
- An identity on the **claudecode** backend gets the diff as one message: `git diff
  <base>...HEAD`, built with the same hardening Arbor uses everywhere (no
  external diff or textconv program, the repository's filter programs blanked,
  submodules not inspected, no `GIT_*` variables; the same git runner the
  list uses for changed files), cut at 200,000 characters
  with a "diff truncated" note where it was cut. The identity's prompt is the
  system prompt (its body, its `prompt_file`, or a plain default), the diff is
  the user message, ending with "Review this change. Report concrete problems
  with file:line.", and it goes through Claude Code headless on your
  subscription, like a one-shot turn. No session is saved.
- An identity on the **opencode** backend (or a review switched to OpenCode)
  gets the same diff and the same message, sent on standard input to
  `opencode run --standalone --format json --agent <name> [--model <model>]
  --session <new id> --archived`, run in an empty temporary folder of its own
  (so no project settings, plugins or instructions of the reviewed branch are
  read). The agent
  is one of Arbor's own, made up for this one run in OpenCode's settings
  (`OPENCODE_CONFIG_CONTENT`, or `OPENCODE_CONFIG` pointing at a temporary file
  when you set `OPENCODE_CONFIG_CONTENT` yourself; with both of yours set the
  review is refused with the reason): its prompt is the identity's prompt, read
  from a temporary file so nothing in it is expanded as an OpenCode setting, and
  its every permission is denied, so the model can't read, run, edit or fetch
  anything through OpenCode's tools. Your OpenCode plugins and MCP servers are
  turned off for it, unless your own OpenCode settings allow one by policy, and
  your own OpenCode instruction files still reach its model (see [What a job on
  OpenCode can and cannot do](providers.md#jobs-on-opencode)). The identity's
  model is passed as `--model` (an `anthropic` or `openai` model is
  refused, as on the picker); with none, OpenCode chooses. It runs on your own
  OpenCode login and keeps your API key variables, as an OpenCode agent does
  (see [OpenCode and your keys](providers.md#opencode-and-your-keys)); Arbor's
  own `ARBOR_` variables and other sessions' variables are left out. OpenCode's
  own error (such as "Model unavailable") is shown in the pane; the free
  model's daily limit and an account out of credit are said in plain words, and
  an error with no message shows the last lines OpenCode wrote. The session the
  review leaves in OpenCode is deleted afterwards with `opencode session delete
  <id> --standalone` (only the one this review named), and the temporary
  folder is removed. When Arbor quits or dies during the review, its next start
  deletes that session. The automatic review and `arbor check` never run on
  OpenCode.

The right pane says "Reviewing with <identity> (<model>)..." while it runs, with
OpenCode's retries under it ("OpenCode is retrying (attempt 3): ...") when
OpenCode can't reach the model. A review on Claude Code or OpenCode stops after
20 minutes: the program and everything it started are stopped, its session is
deleted, and then the pane says "The review gave up after 20 minutes without an
answer and stopped the reviewer.", with the reviewer's last word when there was
one. `x` (or Esc or `q`)
cancels and kills the process and everything it started (for Codex, the whole process group). Quitting Arbor does the same for every Codex review,
check and read still running. A review that fails shows its reason in the
pane.

`:` opens the command line on the review screen, in the picker, while a
review runs, on the findings and at the post question. Every key goes to the line until Enter or
Esc (Esc at the post question returns to it unanswered), so `:quit` quits Arbor
the usual way and ends the running review with it, posting nothing. `:quit` is
the only word that runs there; any other word is refused with what Esc does
in that phase (it cancels a running review and closes the others).

**The findings** appear in the right pane, scrollable (`j`/`k`, space and
`pgup`/`pgdn`, `g`/`G`, the wheel), under a header with the identity and the model that ran ("Review: Reviewer · opus"),
the branch and the base. The text is cleaned of terminal control codes first. In the
pane:

| Key | Action |
| --- | --- |
| `p` | Post the findings as a comment on the branch's pull request; its first line is `**Review: <identity> (<model>)**` (`(<provider>, <model>)` after a provider switch) |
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
gets two names-only lines: `Review "<identity>" ran on <branch>` and, after a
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
(`codex exec review --base`, as on the Codex path above, now with `-c sandbox_mode="read-only"` and `-c approval_policy="never"` so the owner's config can never give an unattended review write access; this applies to `:review` too) when Codex is
installed, the day's cap is not used up, and Codex's own rate limits (read the
way the Home view reads them) do not say the plan is at 90% of a window (a limits
read that fails does not stop it). Otherwise it runs on your default Claude
reviewer: the first review identity on the Claude Code backend, the built-in
Reviewer first (the identity `:review` picks by default). With no such identity the review is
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
the Arbor home except this comment. "Codex auto review" is off for a new install
(setup says the current state); turn it on in Settings. An install that
already had Arbor's data keeps it on, with or without a saved settings file. Off, the autopilot's pull requests
get no review.

**The daily cap.** "Codex checks per day" (6 by default, 0 is off) counts the
automatic reviews that ran on Codex and the decisions-log reads together. The
count lives in `outside-check.json`, is shared by every Arbor window on the
home, and starts again at local midnight. A skipped or capped use says why in
the daily log, and a review that fell back says it in its first line.
