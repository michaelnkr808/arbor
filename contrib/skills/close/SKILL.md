---
name: close
description: End a work session cleanly. Saves the session's state and notes, commits work in progress, and ends with a short closing summary. Arbor's :close types /close and then starts the agent again as a new conversation.
---

# /close

End this work session so a fresh conversation can pick it up later. Work
through the steps below in order, without asking questions unless a step
really needs a decision from the user.

## 1. Look back over the session

Go over what happened in this conversation: what was asked, what you changed,
what was decided and why, and what is still open.

## 2. Save the state and notes

Write down what the next conversation needs to carry on, in the project's own
notes, not in this conversation:

- If you are a project's lead and Arbor gave you a brief file, update the
  brief: the goal, what is decided, what is in flight and the open questions.
- Otherwise add a short dated entry to the project's notes file (for example
  `NOTES.md` at the top of the repository, or whatever notes file the project
  already uses): what was done, what was decided, what is left.

Keep it short and factual. Never write passwords, keys or tokens.

## 3. Commit the work in progress

If the repository has changes from this session:

- Commit them on the current branch with a clear message.
- If the current branch is the main branch, stop and ask the user before
  committing there.
- Never push, and never commit files that hold secrets (`.env`, key files).

If there is nothing to commit, say so.

## 4. End with the closing summary

Your last message is the summary below and nothing else. Do not ask a
question in it: Arbor waits for a last message that asks nothing.

```
Memory: <what you saved in step 2, and where>
Git: <the commit you made, or "nothing to commit">
Open loops: <what is left, or "none">
```

Arbor recognises the end of /close by these labels: keep at least two of
`Memory:`, `Git:` and `Open loops:` at the start of their lines.
