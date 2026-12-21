// Package tokens reads how big an agent's conversation is, and when it last
// got a reply, from the session files Claude Code and Codex write themselves,
// and from the databases OpenCode and Antigravity keep of their conversations.
//
// The idea in plain words: both programs already note the size of the prompt
// in the last reply they recorded, near the end of a plain text file. So we
// look only at the last few hundred kilobytes of the file, find that line and
// keep two numbers and a time. Nothing is ever written, no model is called,
// and when the figure cannot be read reliably there is no figure.
package tokens
