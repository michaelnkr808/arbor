# What each program can do in Arbor

Arbor treats Claude Code, Codex, OpenCode, Grok Build, Antigravity and Muse Code as equals, but not everything is built for all six yet. This page lists what differs. It repeats the answers of Arbor's own programs table (`internal/programs/features.go`), and a test keeps the two the same. Whether an agent can be paused, branched, folded, closed, restarted or reviewed is in [Agents](agents.md).

Branching an agent (`b`) works on Claude Code, Codex, OpenCode and Grok Build: each continues in a true copy of the conversation. The new worktree is in Arbor's home, except for Grok Build, which makes the copy's worktree itself, in its own worktrees folder. Antigravity and Muse Code can copy a conversation too, but Arbor hasn't built branching them yet. Folding a branch back (`u`) works on Claude Code, Codex and OpenCode; Arbor hasn't built it for Grok Build, Antigravity or Muse Code yet. See [Agent branches](branches.md#agent-branches).

| What | Works on | Not yet |
| --- | --- | --- |
| listing models | Codex, OpenCode, Grok Build, Antigravity and Muse Code | Arbor hasn't built reading the model list of Claude Code yet: the picker offers the model names it knows. |
| setting the effort | Claude Code, Codex, Grok Build, Antigravity and Muse Code | Arbor hasn't built setting an effort for OpenCode yet. |
| finer permission modes | Claude Code | Arbor hasn't built choosing the finer permission modes of Codex, OpenCode, Grok Build, Antigravity or Muse Code yet. |
| extra flags of your own | Claude Code | Arbor hasn't built passing extra flags to Codex, OpenCode, Grok Build, Antigravity or Muse Code yet. |
| project lines on a start with no identity | Claude Code, Codex, OpenCode, Grok Build, Antigravity and Muse Code |  |
| project lines again on :restart and resume | Claude Code, Codex, OpenCode, Grok Build, Antigravity and Muse Code |  |
| the lead prompt | Claude Code, Codex, OpenCode, Grok Build, Antigravity and Muse Code |  |
| MCP servers from Arbor's list | Claude Code, Codex, OpenCode and Muse Code | Arbor hasn't built handing its MCP servers to Grok Build or Antigravity yet. |
| Arbor's own tools | Claude Code, Codex, OpenCode and Muse Code | Arbor hasn't built handing its own tools (team, messages, workers) to Grok Build or Antigravity yet. |
| a specialist a lead asks for | Claude Code, Codex, Grok Build, Antigravity and Muse Code | Arbor hasn't built a safe way for a lead to ask for a specialist on OpenCode yet, so only you start one. |
| workers started without asking | Claude Code, Codex, Grok Build, Antigravity and Muse Code | Arbor hasn't built a safe way to start OpenCode workers without your y yet. |
| numbered answers with A | Claude Code, Codex and Grok Build | Arbor never answers OpenCode, Antigravity or Muse Code's questions; answer them in its pane. |
| one answer for every agent with the same question | Claude Code | Arbor hasn't built answering the same question on every Codex, OpenCode, Grok Build, Antigravity or Muse Code agent at once yet. |
| the trust question of a first start | Claude Code and OpenCode | Arbor hasn't built answering the trust question of Codex, Grok Build, Antigravity or Muse Code yet: answer it in its pane. |
| the last-said line | Claude Code, Codex, OpenCode, Grok Build and Antigravity | Arbor hasn't built reading the last message of Muse Code agents yet. |
| recap and handoff lines | Claude Code | Arbor hasn't built recap and handoff lines for Codex, OpenCode, Grok Build, Antigravity or Muse Code yet. |
| the asked? mark | Claude Code, Codex, OpenCode, Grok Build, Antigravity and Muse Code |  |
| the quiet mark | Claude Code, Codex, OpenCode, Grok Build, Antigravity and Muse Code |  |
| telling a failed turn from a finished one | Claude Code and OpenCode | Arbor hasn't built telling a failed turn from a finished one for Codex, Grok Build, Antigravity or Muse Code yet. |
| an agent's own subagents | Claude Code | Arbor hasn't built showing the subagents of Codex, OpenCode, Grok Build, Antigravity or Muse Code yet. |
| a written pull request description (P) | Claude Code, Codex and OpenCode | Arbor hasn't built pull request summaries for Grok Build, Antigravity or Muse Code yet. |
| searching its conversations | Claude Code and Codex | Arbor hasn't built searching the conversations of OpenCode, Grok Build, Antigravity or Muse Code yet. |
| plan limits | Claude Code and Codex | Arbor hasn't built showing the plan limits of OpenCode, Grok Build, Antigravity or Muse Code yet. |
| finding earlier work in arbor setup | Claude Code | Arbor hasn't built looking for Codex, OpenCode, Grok Build, Antigravity or Muse Code work yet. |
| agents running outside tmux | Claude Code | Arbor hasn't built finding Codex, OpenCode, Grok Build, Antigravity or Muse Code agents outside tmux yet. |
| several agents in one tmux session | Claude Code | Arbor hasn't built listing more than one Codex, OpenCode, Grok Build, Antigravity or Muse Code agent in a tmux session yet. |
| D on an agent started by hand | Claude Code | Arbor hasn't built D for Codex, OpenCode, Grok Build, Antigravity or Muse Code agents it did not start yet. |
| folder and start time of a running agent in arbor list | Claude Code and Codex | Arbor hasn't built the folder and start time of running OpenCode, Grok Build, Antigravity or Muse Code agents in arbor list yet. |
| origin of a running agent in arbor list | Claude Code | Arbor hasn't built the origin of running Codex, OpenCode, Grok Build, Antigravity or Muse Code agents in arbor list yet. |
| your own /close command | Claude Code | Arbor hasn't built typing a /close command of yours into Codex, OpenCode, Grok Build, Antigravity or Muse Code yet: it types its own wrap-up message. |
| leftover worktrees | Claude Code | Arbor hasn't built listing the leftover worktrees of Codex, OpenCode, Grok Build, Antigravity or Muse Code yet. |
| your workers as its own subagents | Claude Code, Codex, OpenCode and Muse Code | Arbor hasn't built handing your workers to Grok Build or Antigravity as its own subagents yet; asking Arbor for the worker (arbor worker request) works there. |
| reporting its own state to Arbor | OpenCode | Arbor hasn't built having Claude Code, Codex, Grok Build, Antigravity or Muse Code report its own state yet. |

On an agent of [another computer](machines.md#replying-answering-and-closing-from-the-laptop), opening it with `Enter`, replying with `r` and closing it with `:close` work for all six programs, and `A` works for the programs in the "numbered answers with A" line above, with the same conditions.

Where a program is under "Works on" with a condition:

- project lines again on :restart and resume, on Codex: once, in a message Arbor types while it is idle, and again only when its position changed.
- project lines again on :restart and resume, on Grok Build: once, in a message Arbor types while it is idle, and again only when its position changed.
- project lines again on :restart and resume, on Antigravity: once, in a message Arbor types while it is idle, and again only when its position changed.
- project lines again on :restart and resume, on Muse Code: once, in a message Arbor types while it is idle, and again only when its position changed.
- the lead prompt, on Codex: Arbor puts a copy in its own home and the start tells the lead to read it first.
- the lead prompt, on Grok Build: Arbor puts a copy in its own home and the start tells the lead to read it first.
- the lead prompt, on Antigravity: Arbor puts a copy in its own home and the start tells the lead to read it first.
- the lead prompt, on Muse Code: Arbor puts a copy in its own home and the start tells the lead to read it first.
- numbered answers with A, on Grok Build: only its approval card for a command, an edit or a tool, while Arbor can read all of it on its screen and the card has the keys.
- the trust question of a first start, on OpenCode: it asks no such question.
- the asked? mark, on Grok Build: only while Arbor can read its last answer in its file or on its screen.
- the asked? mark, on Antigravity: only while Arbor can read its last answer in its file or on its screen.
- the asked? mark, on Muse Code: only while Arbor can read its last answer on its screen.
- a written pull request description (P), on OpenCode: only one Arbor started with a session id of its own.
- reporting its own state to Arbor, on OpenCode: only an agent Arbor started, and not while both OPENCODE_CONFIG and OPENCODE_CONFIG_CONTENT are set.
