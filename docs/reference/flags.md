# Command-line flags

The flags and subcommands `arbor` takes.

Plain `arbor` opens the desk. Flags come before a subcommand (`arbor --config-dir DIR report`).

| Flag | What it does |
| --- | --- |
| `--session PATH` | Load and save this one file instead of the project's own session file, for this run. Switching projects is off for that run. |
| `--config-dir DIR` | Arbor's home folder, for settings and all saved data (default: your user config folder, under `arbor`). |
| `--no-tmux` | Do not start inside tmux. Without this flag, `arbor` run outside tmux re-runs itself in a tmux session called `arbor` (started as `env -u <key variables> <this arbor> <the same flags>`; an existing Arbor session is reattached, or refused if you gave flags), so the live view of your agents works. Inside tmux Arbor never nests. If tmux is not installed, Arbor starts anyway and says so in the status bar. See [tmux and the desk](tmux-and-desk.md#arbor-starts-tmux-for-itself). |

## Subcommands

None of these opens the screen or starts tmux for itself, except `desk`, which can fall back to plain `arbor`.

| Command | What it does |
| --- | --- |
| `arbor report [--once] [--config-dir DIR]` | Read-only. Prints the agent list as one JSON line per poll (a whole snapshot each time, so the lines also work as a heartbeat). `--once` prints one settled snapshot and exits. This is what another computer's Arbor runs over ssh, see [Other machines](machines.md). |
| `arbor attach PANE` | Attaches this terminal to the tmux session that holds the pane (for example `%12`), the way another computer opens an agent here. Asks a running Arbor here to put the agent back first if it shows it beside itself. |
| `arbor desk` | What another computer runs to show this computer's desk: attaches to the running `arbor` tmux session, or starts plain `arbor` in your home folder when there is none. |
| `arbor waiting [--always]` | One short line for a tmux status line (`2 need you`, `1 asked`), or nothing. `--always` prints `0 need you` or `arbor off` instead of nothing. Always exits 0. See [tmux and the desk](tmux-and-desk.md#see-who-needs-you-from-any-window). |
| `arbor next` | Moves your tmux client to Arbor's window and asks the running Arbor to do what `W` does. Types nothing into any pane. |
| `arbor specialist request --craft NAME --why "one line"` | For a project's lead, run in its own pane: asks you for a specialist, always named PROJECT-CRAFT (project and craft names in lower case, for example `web-literature`; `-2` ... `-9` when that is taken). There is no `--name`. You answer in Arbor's inbox; nothing starts until you approve. |
| `arbor specialist status ID` | Prints where such a request stands. |
| `arbor craft propose --name NAME --file PATH` | For a project's lead: proposes a new craft from an identity file (at most 32 KiB). Nothing is added until you approve. See [Agents](agents.md#positions-lead-specialists-and-everyone-else). |
| `arbor statusline` | The status line command of the Claude agents Arbor starts. It saves how full each conversation's context is and prints a short line. Not for typing by hand. Always exits 0. |

`--config-dir` goes before the subcommand; `report` also accepts it after.
