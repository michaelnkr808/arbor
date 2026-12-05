// Package codexp is the llm.Provider named "codex". It answers Arbor's model
// calls by running `codex exec --json` (the Codex CLI in headless mode) on the
// owner's ChatGPT plan, so no API key and no API credits are involved. It
// imports only package llm, which is why it does not share code with
// internal/codexcli: that package also runs the codex program, for the
// outside check, reviews and the usage read.
//
// # The idea in plain words
//
// Arbor asks the Codex program one question per turn and reads its answer
// from standard output, a bit like the Claude Code provider. Codex keeps the
// conversation itself, in a saved "thread". Arbor only remembers the thread's
// id, and gives it back on the next turn so Codex continues the same thread.
// The one difference you will notice is that Codex does not stream words as
// they are written: the whole reply arrives at once, at the end.
//
// # What each kind of call runs
//
// All calls start with `codex exec`, then:
//
//	new thread        --json ... -                      (prompt on stdin)
//	next turn         resume <thread> --json ... -      (only the new message)
//	first turn of a   fork <parent thread> --json ... - (a copy of the parent's
//	branch                                               thread; the original
//	                                                     stays untouched)
//	fold, worker      --json ... --ephemeral -          (nothing is saved)
//
// The prompt always goes in on standard input ("-"), never on the command
// line. Codex has no flag for a system prompt, so on a new thread, a fork or
// a one-shot call the instructions are written at the top of the prompt and
// the earlier conversation is written out as labelled text (like the
// claudecode provider does). On a resume Codex already has all of it.
// "--last" is never used: it would pick the owner's newest thread, not
// Arbor's.
//
// # Fixed flags
//
//	--json                    machine-readable events, one per line
//	--skip-git-repo-check     Arbor's folder need not be a git repository
//	--ignore-user-config      leave out the owner's config.toml, AGENTS.md,
//	                          plugins and skills. Tried live: the ChatGPT login
//	                          still works and the prompt Codex starts with is
//	                          smaller, so it stays.
//	-m <model>                the model (default gpt-6-luna)
//	-c model_reasoning_effort=<e>   only when an effort is set
//	-c sandbox_mode="read-only"     Codex may look at files but never change
//	                          anything or reach outside
//
// # Events
//
//	thread.started   the thread id (kept for Event.Session)
//	item.completed   an agent_message item is a reply; the LAST one is the
//	                 final answer (earlier ones are remarks before a command)
//	turn.completed   the turn finished; carries the token counts
//	turn.failed      the turn failed; its message becomes the error
//	error            a notice; remembered as a hint if the stream is cut off
//
// Everything else is ignored, so new event types do not break the reader. The
// stream gives one EventText holding the whole reply (Arbor does not strip
// control characters here; the screen code does), then one EventDone whose
// Session is the thread id. A one-shot call is ephemeral, so its Session is
// left empty. Codex gives no usage window, so there is no EventUsage.
//
// A stream that ends before turn.completed is an error that includes the exit
// status and the last lines Codex wrote to stderr.
//
// # No tools yet
//
// Codex runs on its own and is given none of Arbor's tools: no file tools over
// MCP. Its own read-only shell is all it has.
//
// # Billing guard
//
// Codex prefers a CODEX_API_KEY variable over the login, and would then bill
// the API silently. So the environment of every Codex process Arbor starts has
// these removed: OPENAI_API_KEY, CODEX_API_KEY, ANTHROPIC_API_KEY,
// ANTHROPIC_AUTH_TOKEN, GEMINI_API_KEY, GOOGLE_API_KEY and the three
// CLAUDE_CODE_USE_* switches. The environment is read only to remove those.
//
// The login is checked with `codex login status` once per run of Arbor (a
// success is remembered for that codex program, across Providers, since the
// app builds a new Provider for each turn; a failure is checked again next
// time). The check fails closed: only a clean exit whose text says "ChatGPT"
// passes. Anything else stops the call with a plain message that includes the
// line Codex printed, and Codex is never run for the turn. A login made with
// an API key is refused too, since that bills the API. LoginStatus exposes the
// same check to the Settings page.
//
// # Stopping
//
// Codex starts in its own process group. When the context is cancelled Arbor
// sends the whole group SIGINT, waits half a second, then SIGKILL, so no
// helper process of Codex is left behind, and the channel closes within a
// moment. A line longer than 16 MiB is skipped and more than 64 MiB of output
// is an error.
package codexp
