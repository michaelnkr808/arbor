# Providers

Who writes Arbor's short summaries and reviews, and who pays: always one of your two subscriptions, Claude Code or Codex. Arbor never uses an API key. Includes how Arbor runs Codex.

The agents you start with `c` are ordinary Claude Code or Codex programs in tmux, and they run on whatever login those programs have. A provider matters to Arbor for the small jobs it runs itself: the summary a fold, a ship or a finished agent writes (see [Branches](branches.md)), a review (see [Review](review.md)) and the `:usage refresh` turn.

## The two subscriptions

| Provider | What it is |
| --- | --- |
| Claude Code (your subscription) | The default. Runs `claude -p` on your Claude login. Model `sonnet` (any alias or full name Claude Code accepts). |
| Codex (your ChatGPT subscription) | The other choice. Runs `codex exec` on your ChatGPT login. Model `gpt-6-luna`, the cheapest Codex model. |

Neither takes a key: each uses the login its program already has. Pick one on the Settings page, Backends tab (see [Settings](settings.md)): the Provider row (`Enter`, or `s` anywhere on the page) moves to the other one when it is ready, and the Model and Effort rows set its model and effort. The choice is saved in `settings.json`. A role can still name either backend for its own job (see [Roles](roles.md#roles)); the built-in Fold role uses Claude Code with `haiku`.

Which provider Arbor starts on: the one you saved, or Claude Code when you never chose. A provider you chose stays selected even when it is not ready: when `claude` is not on your PATH (or Codex is not logged in), Arbor starts as usual, nothing opens by itself, and the status line says so in one plain line, for example `Claude Code is not ready (claude not found on PATH)`. A summary or review that needs it then says the same and nothing is sent.

## Upgrading from a pre-release build

A pre-release build could also bill an API account with a key. That is gone: Arbor runs only Claude Code and Codex, on your subscriptions. A `settings.json` that names another provider is read as Claude Code, and a role whose backend is not `claudecode` or `codex` is listed as a role file that can't be used until you change its backend. Keys that build saved stay in your operating system keychain (service `arbor`) and Arbor never reads or deletes them; to remove them on macOS, search Keychain Access for `arbor`.

Arbor still removes every AI key variable from everything it starts (see [Safety](safety.md#keys-and-billing)), so a key in your environment can never move the bill.

## Claude Code (your subscription)

This provider runs `claude -p` (Claude Code in headless mode) for each short job, so summaries and reviews draw on your Claude subscription, sharing its usage windows with your other Claude Code sessions. Arbor removes `ANTHROPIC_API_KEY` and the other AI key variables from what it hands to `claude`, and refuses the reply if Claude Code reports that it is using an API key, so a stray key can never move the bill.

- Claude Code saves each session as a file under `~/.claude/projects`. Arbor reads only the end of those files, for the figures on the list, and never edits them.
- Each job starts a `claude` process, so expect about two seconds before it answers.
- If `claude` is not installed (or disappears from your PATH), the job says so in a plain note and nothing is sent.

## Codex (your ChatGPT subscription)

Codex is OpenAI's coding agent, and it can run on a ChatGPT subscription the way Claude Code runs on yours. Arbor sees Codex agents in tmux, starts them, and has a careful wrapper for running Codex headless (`internal/codexcli` in the source). The wrapper is the building block for the places that call it: the summaries, the review action (see [Review](review.md)) and the `c` picker. What it does:

- **Seeing Codex agents.** A tmux pane that runs `codex` becomes a row in the list, named after its tmux session, with the word `codex` faint after the name. Enter shows it beside Arbor, like a Claude agent in tmux. Arbor never stops, removes or kills a Codex session: show it with Enter and quit it there. These rows come from the same poll as the Claude list.
- **State from the screen.** Codex has no list Arbor can read, so Arbor looks at the bottom 20 lines of each Codex pane once per poll. If the last line is Codex's "Press enter to confirm or esc to cancel" (with its question "Would you like to run the following command?" above), the row says `needs you`. The same words further up the screen (a model quoting code, or a prompt you already answered) do not count. While Codex's "Working (... esc to interrupt)" line is up the row says `working`; with the composer at the bottom and no such line it says `idle`; anything else stays `working`. Only that state is kept; the text is dropped at once and never saved or logged. Only panes running Codex are read. A pane running a one-shot `codex exec`, `review`, `login` and the like is not an agent and gets no row. By default Codex's sandbox blocks most risky commands without asking, so `needs you` shows up less often than with Claude.
- **Starting one.** The `c` picker starts a Codex role (see Codex roles in [Roles](roles.md#roles)). Codex has no flag for a system prompt, so Arbor reads the prompt file itself and types the prompt as the first message once Codex's input line shows (the text goes in literally, control characters are dropped, and Enter follows after a short pause, because Codex takes a quick burst of typing for a paste and would turn an immediate Enter into a new line). With no tmux server running, starting any agent stops with a plain message: start one in your own terminal first (`tmux new -d`), so your tmux configuration loads there. The "bypass approvals and sandbox" flag is passed only when you chose to skip permissions.
- **The key rule.** Codex prefers a `CODEX_API_KEY` in the environment over your subscription login, and would then bill the API without any warning. Arbor removes `CODEX_API_KEY` (along with the other AI key variables) from everything it starts, including a Codex agent in tmux, which is started through `env -u` because a new tmux session inherits the tmux server's environment, not Arbor's.
- **Headless calls** (`codex exec --json`) run with the prompt on standard input, a time limit, and a cap on the output kept. A turn can be new, resumed (`exec resume <id>`) or forked (`exec fork <id>`); Arbor always names the session by id and never uses `--last`, which would pick your newest session whichever program made it. Reviews use `codex exec review --json`. Codex does not stream text in this mode, so a reply arrives whole.
- A review leaves a saved session behind in Codex unless it is run as ephemeral. Arbor can delete a session by id with `codex delete --force`.

As a summary provider, Codex needs the `codex` program on your PATH and a ChatGPT login (`codex login`). Arbor refuses to run it unless `codex login status` exits cleanly and says ChatGPT, so an API-key login never bills by accident. It runs in a quiet setup (your own Codex config, `AGENTS.md` and plugins are left out) with a read-only sandbox, and never touches your other Codex threads. The check runs once per run of Arbor, in the background, never at startup unless Codex is the selected provider.
