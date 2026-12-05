# Security

Arbor types into terminals and starts programs (Claude Code, Codex, `git`, `gh`, `ssh`) on your behalf, so a bug can have real effects. Reports are welcome.

## Reporting a problem

Please do not open a public issue for a security problem. Use GitHub's private reporting instead: on this repository, open the Security tab and choose "Report a vulnerability". Say what you saw, how to reproduce it, and which version or commit you ran.

I will answer as soon as I can, fix real problems first, and credit you in the fix if you want.

## What counts

Things that matter most: Arbor typing into the wrong pane or with text it should have cleaned; running a program a repository or another computer chose; reading or writing outside its own home folder, the worktrees it makes and the `arbor/*` branches; leaking an API key or other secret; or pushing, merging or posting to GitHub without the confirmation the docs promise.

What Arbor does and does not do is written down in [Safety](docs/reference/safety.md), including every action that leaves your machine. A behaviour that page does not list, or contradicts, is a bug worth reporting.

## What does not count

The agents Arbor starts run with the permissions you give them, and an agent started with skip-permissions can do anything you can. That is how that setting works, not a vulnerability in Arbor.
