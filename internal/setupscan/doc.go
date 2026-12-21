// Package setupscan is the read-only look `arbor setup` takes before it
// changes anything: what Arbor needs on this computer, which Claude sessions
// run now and where, and which folders the user worked in lately.
//
// The idea in plain words: a new user already has Claude Code work going.
// Before Arbor takes any of it in, it shows a checklist of what it found and
// what it would do with each thing, so nothing happens by surprise. The scan
// (Scan, Write) writes nothing anywhere: no project is added, no file under
// the Arbor home or Claude Code's folder is touched, and no process is
// signalled. Every question to the computer goes through a System, so tests
// answer with fakes.
//
// Applying it (apply.go) is separate and only follows a yes: Choose asks
// which folders to add, Apply adds them through workspace.AddProject and
// notes them in setup.json (record.go), Undo takes exactly those projects off
// the list again through workspace.RemoveProject. Both hold the setup lock
// (workspace.LockSetup) and write only in Arbor's home; running sessions are
// never touched (moving them in is a later step).
//
// Where the answers come from:
//   - Requirements: tmux and git (run with -V / --version), claude (run with
//     --version) and gh (optional, only looked up: running it writes a file).
//   - Running sessions: Claude Code's session cards (claudecode.ReadCards)
//     plus the process list, so a session without a card is found too. Where
//     each one lives is the tracking package's answer (tracking.Build binds it
//     to an Arbor record, tracking.OriginOf says whose it is); this package
//     only adds whether a session outside Arbor's tmux server is in another
//     tmux server or in a plain terminal. Arbor's tmux server is read
//     through tmuxdesk's read-only Desk (ArborTmux).
//   - Recent folders: the transcripts under Claude Code's projects folder
//     changed in the last 14 days. The folder is read from the cwd field near
//     the top of each transcript (the folder name Claude Code files it under
//     is lossy); only the first part of a file is read. Old conversations only
//     point at folders: they never become rows of their own.
package setupscan
