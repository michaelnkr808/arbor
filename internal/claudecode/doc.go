// Package claudecode is a safe wrapper around the local "claude" command line
// program (Claude Code). Arbor uses it to list the sessions Claude Code knows
// about (the agents in tmux, and the sessions in the owner's own terminals),
// to read how a session is doing, and to look at the cards Claude Code keeps
// for live sessions.
//
// The idea: Claude Code already keeps a list of its sessions ("claude agents
// --json"). This package only runs that program with care and turns its output
// into small Go values. It imports no other Arbor package. Arbor does not
// start, stop, remove or attach to Claude Code sessions through it: agents run
// in tmux sessions that the tmuxdesk package starts and Arbor shows beside
// itself.
//
// # Safety rules built into the package
//
//   - Every child process gets an environment without ANTHROPIC_API_KEY,
//     OPENAI_API_KEY, GEMINI_API_KEY, GOOGLE_API_KEY, CODEX_API_KEY, ANTHROPIC_AUTH_TOKEN,
//     CLAUDE_CODE_USE_BEDROCK, CLAUDE_CODE_USE_VERTEX and
//     CLAUDE_CODE_USE_FOUNDRY. An API key overrides the subscription login,
//     which would bill an API account instead of the subscription.
//     CLAUDE_CODE_OAUTH_TOKEN (the subscription's own token) is kept.
//   - Every call takes a context and has its own timeout.
//   - Text coming back from claude is stripped of terminal escape codes.
//
// # What the spike found (claude 2.1.319, subscription login)
//
// Listing: "claude agents --json --all" prints a JSON array. Fields seen: pid,
// id (8 characters), cwd, kind, startedAt (milliseconds), sessionId, name,
// status (busy, waiting, idle), state (working, blocked, done, ...) and
// waitingFor (null, or "permission prompt"). A finished session has state
// done and status idle, and its process stays alive until it is stopped. A
// session whose turn was cancelled can show state working with status idle,
// which List reports as idle. A file write in the default mode shows state
// blocked, status waiting, waitingFor "permission prompt". Polling the list
// repeatedly does not disturb running sessions.
//
// Kinds: sessions in a terminal (and the agents Arbor starts in tmux) are
// kind "interactive". A session Claude Code itself runs in the background
// (kind "background", started outside Arbor) is left out of the list.
package claudecode
