// Package headless is the llm.Provider named "claudecode". It answers Arbor's
// model calls by running `claude -p` (Claude Code in headless mode) on the owner's
// Claude subscription, so no API key and no API credits are involved.
//
// # The idea in plain words
//
// Each call starts a fresh `claude` process, hands it one prompt, and reads the
// reply as a stream of JSON lines (one object per line). Unlike the API
// translators, Claude Code keeps the conversation itself: Arbor stores only an
// opaque session id per conversation and says "continue that one". Roughly two
// seconds pass before the first word, almost all of it the model, so starting
// a process per message costs little.
//
// # Flags on every call
//
//	-p                          headless mode: one prompt in, stream out
//	--output-format stream-json --verbose --include-partial-messages
//	                            JSON lines, with text arriving token by token
//	--system-prompt <prompt>    replaces Claude Code's own prompt with Arbor's
//	--permission-prompts none   never stop to ask a question nobody can answer
//	--strict-mcp-config         load no MCP servers (the owner's connectors
//	                            would otherwise start up on every call)
//	--disable-slash-commands    no skills or slash commands
//	--setting-sources ""        load no user, project or local settings
//	--tools ""                  no built-in tools
//	--model <m> [--effort <e>]  from Arbor's settings
//
// The prompt is not on the command line: it is written to claude's standard
// input. A command line is limited in size (about 1 MiB on macOS, less on
// Linux), and a long flattened history can exceed that. Stdin has no such
// limit, and a prompt starting with a dash cannot be read as a flag there.
//
// What the spike found about --setting-sources: with the value "" (nothing)
// the login still works and the reply is normal, apiKeySource is still
// "none", and the owner's SessionStart hooks, skills and 100+ slash commands
// no longer load (the init event lists no skills and no slash commands, and no
// hook events appear). So it is kept.
//
// # The modes
//
// Which flags and which prompt a call gets depends on the Request:
//
//   - New (no ForkFrom, not OneShot): the first turn of a node.
//     The whole conversation is flattened into one plain-text prompt
//     ("Earlier conversation:", the earlier messages with User/Assistant
//     labels inside <earlier_conversation> tags, then the new message), so a
//     conversation Arbor holds as text (a summary's prompt and transcript tail) arrives whole.
//     Claude Code saves a session and its id comes back in Event.Session.
//   - Fork (ForkFrom set, first turn of a branch): `--resume <parent>
//     --fork-session`, with the owner's CLAUDE_CODE_EXPERIMENTAL_CODE_MODE
//     (Arbor's environment, else the env block of the user settings.json) so a
//     session started in Code Mode can be resumed (see envFor). The branch continues a copy of the parent's session and
//     gets its own new id; the parent is untouched. The newest message is sent,
//     with the branch's own earlier turns (if a first reply was cancelled) as text.
//   - OneShot: `--no-session-persistence`, with the whole conversation
//     flattened. Nothing is saved and Event.Session is empty. Folds and
//     worker replies use this.
//
// Claude Code stores each saved session as a file of a few hundred KB under
// ~/.claude/projects. Arbor never reads or writes those files.
//
// # The billing guard
//
// An API key in the environment would silently move billing from the
// subscription to the API. So the child's environment is Arbor's own minus
// ANTHROPIC_API_KEY, ANTHROPIC_AUTH_TOKEN, OPENAI_API_KEY, GEMINI_API_KEY,
// GOOGLE_API_KEY, CODEX_API_KEY, CLAUDE_CODE_USE_BEDROCK, CLAUDE_CODE_USE_VERTEX and
// CLAUDE_CODE_USE_FOUNDRY (this package reads the environment only to remove
// those, never to find a key). On top of that, the first system/init event
// must say apiKeySource is "none". Anything else, or a model event arriving
// before the init event, kills the process and ends the stream with an error
// in plain words. No init event within 30 seconds is an error too.
//
// # Events
//
// Text deltas become EventText. A thinking block becomes EventThinking (Claude
// Code hides the reasoning text; only token estimates exist). The
// rate_limit_event becomes EventUsage with the weekly (or other) window's
// share used and its reset time. The result line becomes EventDone with the
// session id, token counts (input includes cached tokens) and the reply text.
// A failed result becomes EventError with Claude Code's own words. Lines of
// unknown type, and lines that are not JSON, are skipped.
//
// Tool calls: Claude Code runs tools itself, so every tool_use block was
// already executed by the time we see it. EventToolUse is therefore always
// informational for this provider, sent as soon as the block is complete. The
// name has Claude Code's "mcp__arbor__" prefix removed ("read_file"). The
// tool_result block in the following "user" line becomes an EventToolResult
// (the call's ID, the start of its text, whether it failed), also only
// informational. This relaxes the Provider.Stream rule that EventToolUse only comes with
// StopToolUse. A Done is never StopToolUse: tool blocks stay out of
// Done.Message and a raw "tool_use" stop reason maps to StopFinished, with the
// raw value kept in RawStopReason. If a turn has several assistant messages,
// a line break is put between their texts.
//
// # Safety limits and cancelling
//
// The child leads its own process group. Cancelling the context sends SIGINT
// to the group, waits half a second, then sends SIGKILL to the whole group, so
// no helper process survives, and the channel closes once the process is
// reaped. A stream that ends without a result line is an EventError ("the
// reply ended unexpectedly") with the last lines of stderr, cleaned of
// terminal codes. A single line over 16 MiB is skipped (it cannot break the
// reader), and more than 64 MiB of output in total is an error. If the process
// is still running 2 seconds after its result line, it is killed so the stream
// can end.
package headless
