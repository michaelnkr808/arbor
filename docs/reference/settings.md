# Settings

The Settings page: every setting, its six tabs, and what is saved where.

The Settings page holds the choices that used to live only in `settings.json`,
plus the notification switches and Arbor's MCP servers. Open it with `,` from the list, or
from Home (`~`, the Settings row; see [Home and the Guide](views-and-keys.md#home-and-the-guide)).
It is a page over the whole window, under the title line "arbor › Settings";
`Esc` closes it (back to Home when you opened it from there). It has six tabs, in this order:
**Agents**, **Theme**, **Alerts**, **Autopilot**, **MCP** (`:mcp` opens Settings on it) and **Advanced**.
Identities is not one of them: it is a page of its own
(`:identities`, or its row on Home; see [Identities](roles.md#identities)). Switch with `[` and `]` (or `Shift+Tab` and `Tab`; with vim
mode on also `h` and `l`). The page opens on Agents each time, and every tab fits an
80 by 24 window without scrolling.

Each tab's rows are grouped in named sections. The left pane draws each section's name as a
faint heading with a blank line before it and, in a window of 100 columns or more, the rows moved
in under it (narrower, the rows stay at the left edge so their values fit). The right pane
explains the selected row in plain words. `j`/`k` move; `{` and `}` jump to the previous or
next section, with vim mode on or off. When the bottom line is too narrow for all of the page's keys
it gives up `: more`, then "none need you", before it drops a key. `/` opens a search box: type a few letters and the list becomes every setting of every tab that mentions all your words in its name, its explanation, its tab's name or its section's name ("Theme › Colours › Accent: green"; in a narrow list the section goes first, then the value, and the tab is cut to three letters before the setting's name is cut), so you can find one without knowing its tab. The MCP tab's servers are in it by name ("MCP › github"), and `Enter` on one opens the MCP tab with that server selected. The Alerts rows are found by their explanation too. `Up` and `Down` move in the list (`j` and `k` are letters there), `Enter` goes to the setting on its own tab with the cursor on it (it does not start a change), and `Esc` closes the search with the page as it was. Nothing matching says `No setting matches "..."`. While the box is open no other key acts. On the Identities page `/` is the list search, as everywhere. Every change is saved the moment you make it, to `settings.json`
(written atomically; the Alerts switches go to `notify.json`), and the status bar says "Saved" or why it could not save.
Every open Arbor window shares `settings.json`. A save keeps what the other windows changed, and they
take it in at their next refresh, without a restart. Only the list's width stays each window's own; a new window starts with the last saved one. A `settings.json` that is damaged or can't be read is never written over:
the save is refused and says so, and the same when another window holds the file for more than about a third of a second.
A setting, provider or model this Arbor does not know, such as one a newer Arbor saved, stays in the file as it was.
An Arbor older than 0.1.6 that is still open knows none of this: it takes no lock and can write its own copy over what the
other windows saved, in `settings.json` and in `picker.json`, `machines.json`, `mcp-signin.json` and `mcp-values.json` too.
After an update, close the older windows and open them again.
Arbor takes no API keys (see [Providers](providers.md)).

## Agents

What a new agent gets.

**New agents**

| Setting | Keys | What it does |
| --- | --- | --- |
| Claude model | `Space` | The model a new Claude Code agent starts on from the `c` picker, and the model the picker's "Model:" line starts from for Claude Code until you pick another one there (changing this setting makes the picker forget that pick): sonnet (the default), opus, fable, haiku, default (passes no `--model`, so your own Claude Code setting applies), or other…, which asks for a full model name (letters, digits and `. - _ : @`, no spaces, at most 120 characters; an empty or bad name is refused). Each press moves to the next choice; the press at "other…" opens the text box, and `Esc` there makes the next press go to the first choice. The picker's default row shows it ("Claude Code · sonnet · new worktree") before you press Enter. An identity that names a model keeps it unless you change the picker's Model line for that start; Codex agents get none. Saved as `agent_model` in `settings.json`. |
| Claude effort | `Space` | The `--effort` level a new Claude Code agent starts with from the `c` picker, and where the picker's "Effort:" line starts for Claude Code until you pick another level there (changing this setting makes the picker forget that pick): none (the default: no flag, Claude Code's own), low, medium, high, xhigh or max. An identity that names an effort keeps it unless you change the picker's Effort line for that start; Codex agents never get it. Saved as `agent_effort` in `settings.json`. |
| Permissions | `Space` | Whether the `c` picker starts on each program's own mode (the default) or skip (`--dangerously-skip-permissions`: the agent never asks before editing files or running commands). On its own mode Arbor adds no skip flag, and what the program then does differs: Claude Code asks first; Codex edits files and runs commands inside its sandbox and asks to go outside it; Grok Build starts in auto-review, or asks nothing when your Claude Code settings say `bypassPermissions`, which it reads too; Muse Code starts in its Auto-review mode; Antigravity makes file edits, and may run commands it considers safe, without asking; OpenCode does not ask. Your own settings for a program can change that. The row, the picker's Permissions line and an identity's summary say it in a few words, from one place in Arbor's programs table; the list on the left just says "own mode". It only sets where the picker's own Permissions line (`Tab`) starts: that line goes back to this setting every time Arbor starts, and nothing else (resume, branch, an identity or a saved choice) turns skip on. It does not reach an identity that names a permission mode: that one starts in its mode unless you press `Tab` for it. Saved as `default_permissions` in `settings.json` (`"skip"`; any other value, or none, means the program's own mode). Only set it for folders you trust. |

**What agents are told**

| Setting | Keys | What it does |
| --- | --- | --- |
| Rules | `Enter` | Shows the path of `rules.md` in Arbor's home and whether it is used: none, its first line and how many lines it has, or the one-sentence reason it is left out (over 64 KiB, not UTF-8 text, can't be read, not a plain file such as a folder or a named pipe, a link out of Arbor's home). It reads the file when Settings opens, when search opens or lands on the row, and after the editor closes, never on each redraw. `Enter` opens it in your editor (the Editor row); Arbor never writes it. Its text goes first in the prompt of the agents Arbor starts in a project. A Claude Code agent gets it at every start, restart and resume. A Codex, OpenCode, Antigravity, Grok Build or Muse Code agent gets it only along with a prompt Arbor hands it at the start, an identity's or its project lines, so one started with neither gets none. Agents started outside any project and branches of another agent's conversation get none. See [Rules for every agent](agents.md#rules-for-every-agent). Not saved in `settings.json`. |
| Arbor's tools | `Space` | On (the default): every Claude Code, Codex, OpenCode and Muse Code agent Arbor starts is handed Arbor's own MCP server, called `arbor`, so it can see who else is in its project, send them a message, wait, read the brief and ask for a specialist. It can never stop or delete an agent, answer a request, or change your settings, and it starts one only through a worker request while "Workers without asking" is on. A running agent gets it at its next start. Off: no agent gets it. Arbor hasn't built handing its own tools (team, messages, workers) to Grok Build or Antigravity yet. See [MCP servers](mcp.md). |
| Team file | `Space` | On (the default): Arbor keeps each project's team file (who works there and what each agent is for, one line per agent from the Summary model, asked once per agent) and tells every agent it starts in a project where the file is, on any of the six programs and with or without an identity, so it asks a teammate instead of doing that teammate's work. Off: no team file updates, no model call, no team lines in prompts. See [Agents](agents.md#the-team-file). Saved as `team_off` (true when off). |

**Leads and specialists**

| Setting | Keys | What it does |
| --- | --- | --- |
| Lead prompt | `Enter` | The lead prompt (default `~/.claude/lead-prompt.md`). It is optional: Arbor works without the file, and the starter Lead identity carries its own prompt. When the file exists, a lead of any program gets it: Arbor adds its text to the prompt of a Claude Code or OpenCode lead at every start, resume, restore and `:restart`, and tells a Codex, Grok Build, Antigravity or Muse Code lead once to read first the copy it keeps in its home (`lead-prompt.md`), unless the lead's identity already loads this same file as its `prompt_file`; a specialist or worker never gets it (see [Agents](agents.md#positions-lead-specialists-and-everyone-else)). Arbor only reads the file. The built-in Lead identity example names it too: a change only reaches examples written from now on, and an identity you already have keeps its own `prompt_file` line. A leading `~` is your home folder and the file must exist. Saved as `lead_prompt_file`. |
| Nudge stale brief | `Space` | How many days a project's lead's brief may go unchanged while the lead keeps working before Arbor types it one line asking it to update the brief (at most once a day, only through the autopilot's checked typing path, never while an autopilot run owns it) and the inbox's flags show the brief's age: 1, 2 (the default), 3, 5, 7 or 14 days, or off. See [Keeping a lead sharp](agents.md#keeping-a-lead-sharp). Saved as `lead_brief_stale_days` (left out for the default, -1 for off). |
| Retire idle after | `Space` | How many days a specialist may do nothing (not working, not needing you, no workers running) before the inbox's flags offer to pause it: 1, 2, 3 (the default), 5, 7 or 14 days, or off. See [Asking for a specialist](agents.md#asking-for-a-specialist-or-a-new-identity). Saved as `retire_idle_days` (left out for the default, -1 for off). |
| Workers without asking | `Space` | "Leads may start workers without asking". Off (the default), a worker a lead or specialist asks for (`arbor worker request` or the `arbor_request_worker` tool) waits in the inbox for your `y`, like a specialist request. On, the first Arbor window that reads such a request starts it without asking. An OpenCode worker always waits for your `y`, setting or not. See [Asking for a worker on any program](agents.md#asking-for-a-worker-on-any-program). Saved as `leads_start_workers` (true when on). |

## Theme

How Arbor looks and moves.

**Colours**

| Setting | Keys | What it does |
| --- | --- | --- |
| Colours | `Space` | Arbor's own colours, or terminal: Arbor takes its colours from your terminal. That is your kitty theme file when there is one (`~/.config/kitty/current-theme.conf`, or the file `ARBOR_KITTY_THEME` names), followed live when you change the theme with `kitten themes`. Otherwise, when Arbor starts with terminal chosen and no theme file, it asks the terminal (through tmux) for its text and background colours, once, waiting at most half a second, so the list sits on the same background as the agent pane beside it; Arbor's own accents are made readable on that background. A terminal that does not answer gets no background at all (its own shows through), the terminal's own numbered colours, and the selected row in reverse video. With your own colours, or with a theme file, Arbor never asks. Choosing terminal while Arbor runs uses the terminal's own background until the next start. The row's detail says which is in use. Saved as `theme`: `Arbor`, or `kitty` for terminal (a file that says `terminal` means the same). |
| Accent | `Space`, `Enter` | The colour of Arbor's highlights: the selected row's bar, keys and letters, the focused panel's border, the label on the border of a shown agent, and Home's tree mark, `>` and selected bar (the bar is the accent mixed into the background, so it reads on dark and light). `Space` cycles theme (the accent of the colours in use: amber in Arbor's own), green, blue, purple, pink, red, teal and custom…; custom… opens a box for your own colour written `#rrggbb` (the `#` is optional; anything else, or a colour too close to the background to see, is refused with a note, and Esc leaves the box). On a light palette a preset or colour that would be too faint is darkened, keeping its hue. It wins over the accent of the terminal's colours, applies at once and at every start, and the shown agent's border label follows. Saved as `accent`: a preset name, or the hex colour; none means the colours' own. |
| Program marks | `Space`, `Enter` | What each agent row shows after its name for the program it runs, before the short nickname of its model: symbols (the default, where logos don't show) draws one small sign per program (`✻` Claude Code in orange, `⬡` Codex in grey-white, `✦` Antigravity in blue, `✕` Grok Build, `▢` OpenCode and `❖` Muse Code in the text colour); letters draws one coloured letter instead (C, X, A, G, O, M), for a font that draws the signs badly. Logos draws each program's own logo two cells wide and is the default where the terminal can show it: kitty, on its own or around tmux. tmux passes pictures on only with its `allow-passthrough` option, so when the terminals looking are kitty and the option is off, Arbor turns it on for its own pane, never for a window, a session or all of tmux, and takes it off again when it ends or when you choose symbols or letters here. A value you set on that pane yourself stays as it is ([one exception](safety.md#other-sessions-and-other-programs)). Where Arbor can't turn it on (you set it off on the pane, or tmux refuses), the bottom line says once, and this row's text says, what to set yourself. On a tmux older than 3.3, which has no such option, they say that logos in tmux need 3.3 or later. Arbor changes no setting of kitty. Anywhere else logos shows the symbols, and the row only offers logos where they can show. The help page (`?`) lists them. It applies at once. Saved as `program_marks`: `letters`, `symbols` or `logos` (none means logos where they can show, symbols elsewhere). |

**Agent list**

| Setting | Keys | What it does |
| --- | --- | --- |
| Summaries | `Space` | Shown or hidden (default shown): whether the agents list draws the dim lines under an agent (recap and handoff on Claude Code; the selected row's last-said line on Claude Code, Codex, OpenCode, Grok Build and Antigravity). Hidden gives each agent one line; the right pane's catch-up is unchanged. The `s` key on the list changes it too. Saved as `hide_summaries`. |
| Context: wrap up | `Space` | The context size where an agent's figure on its row turns amber, a hint to wrap up (see [Agents](agents.md)): 100k, 150k, 200k, 250k, 300k or 400k tokens (default 150k). Below it the figure stays dim. It applies at once. Saved as `context_wrap`. |
| Context: close | `Space` | The context size where the figure turns orange, a hint to close the agent and start a fresh one: the same choices (default 250k). Saved as `context_close`. |

**Motion**

| Setting | Keys | What it does |
| --- | --- | --- |
| Moving lights | `Space` | On (the default): lights run along the lines of the Pipeline page while agents work and pass things on, and "needs you" fades gently down and back while something waits on you (see [Moving lights](views-and-keys.md#the-pipeline-page-pipeline)). Off: the page and the list stay still, and the page leaves out `arbor send` messages; when on, a move Arbor only guesses runs no light until it is certain. It applies at once. Saved as `still_lights` (true when off). |

**Keys**

| Setting | Keys | What it does |
| --- | --- | --- |
| Vim keys | `Space` | On or off (on by default). See [Vim mode](views-and-keys.md#vim-mode) for the keys. |
| Next after answer | `Space` | Off by default. When on, right after a reply (`r`) or a numbered answer (`A` and a digit) has been sent, Arbor does what `W` does: the cursor goes to the next agent that needs you (never back to the one you just answered). It never moves when the send failed, and never while you are typing something else or a panel is open. See [Next up](views-and-keys.md#next-up-w). Saved as `next_after_answer`. |

## Alerts

When Arbor gets your attention.

**Notifications** has the on/off switch for the terminal bell and desktop
notifications (the Notifications row, `Space` or `Enter`; saved in `notify.json`),
then Quiet after, then a switch for quiet notices (see [Notifications](notifications.md);
turning it off keeps the `quiet` mark on the row and stops only the notification).

| Setting | Keys | What it does |
| --- | --- | --- |
| Quiet after | `Space` | How long a working agent's screen may stay the same before its row says `quiet` (see [Agents](agents.md)): off, 10, 20, 30 or 60 minutes (default 20). It applies from the next check. |

**Muted agents** lists the agents you have muted; the heading is hidden when none
are. `d` on a muted agent lets it make noise again.

**Hooks** shows your [event hooks](hooks.md), read only: the `hooks.json` path, each
event's program with how its last run went, and anything Arbor refused in the file.

## Autopilot

What unattended runs may do.

**Limits**

| Setting | Keys | What it does |
| --- | --- | --- |
| Weekly usage cap | `Space` | When the weekly Claude usage figure is fresh (at most 15 minutes old) and at or above this, the autopilot wraps up and pauses its agent (see [Autopilot](views-and-keys.md#autopilot-autopilot)): it stops exactly the agent it started, and the conversation stays resumable. An autopilot run does not start while the weekly usage is already at or above this. A missing or old figure, one stamped in the future or one from before its window reset, never pauses anything. 85, 90, 95 or 100% (default 90%). No 5-hour hard stop: Claude Code halts an agent that runs out of that window. Saved as `hard_ceiling`. |
| OpenCode spend | `Space` | The autopilot's nightly spending cap for OpenCode: what OpenCode's own cost figures say was spent under autopilot in the last 24 hours (a rolling 24 hours, not a calendar night), every session in the agent's folder and its sub-agents counted, across runs, `:autopilot off` and Arbor restarts (see [Autopilot](views-and-keys.md#autopilot-autopilot)). At or above it the autopilot wraps up and pauses the agent the way `w` pauses an OpenCode agent; a run started with the cap already reached ends before its brief. A free or local model counts as $0 when OpenCode's own model list says it is free or runs on this machine; when the cost can't be read otherwise, autopilot types nothing and ends the run. $1, $2, $5, $10 or $20 (default $2). Saved as `opencode_cap` (whole dollars). |
| Refresh usage by itself | `Space` | On (the default): while Arbor is open and the saved Claude usage figure is older than 15 minutes (or a window is missing or has reset since), Arbor asks Claude for a fresh one by itself, the same one tiny Haiku turn as `:usage refresh`. Never while a figure an agent's status line saved is fresh, at most once every 15 minutes across all your Arbor windows (and shared with the autopilot's own refresh), never when `claude` is not installed, and after a failed turn it waits 30 minutes (6 hours when Claude says it is not signed in). Off: only agents' status lines, `:usage refresh` and the autopilot's own refresh (at most every 30 minutes) update the figure. Saved as `usage_auto_off` (true when off). |

**Outside reviews**. Command and May read sit under Outside checker, moved in, and
are drawn faint unless the checker is custom command.

| Setting | Keys | What it does |
| --- | --- | --- |
| Outside checker | `Space` | Who gives the outside check, a second opinion from an AI that is not Claude: Codex (the default; used when it is installed), custom command (the program on the next row), or off. It is used by [`arbor check`](review.md#an-outside-check-of-any-pull-request-arbor-check), by the [automatic review](review.md#automatic-review-of-the-pull-requests-arbor-opens) of the pull requests the autopilot opens, and by the [decisions-log read](agents.md#the-codex-read-of-a-leads-decisions). Off: `arbor check` posts nothing and says so, the automatic review runs on your Claude reviewer (its first line says `outside checker off`), and no decisions log is read. Choosing custom command with no command set says to set one. A missing or failing checker never blocks anything. Every check counts against "Checks per day". Saved as `outside_checker` (`custom` or `off`; left out for Codex). |
| Command | `Enter` | The custom checker's command line: the program (a name on your PATH, or a full path starting with `/`) and its arguments, split on spaces, with `'...'` or `"..."` around an argument that has spaces (inside `"..."`, `\"` and `\\` are a quote and a backslash; outside quotes a backslash keeps the next character). Any program that reads a prompt on its standard input and prints a review will do, for example a Gemini CLI that is logged in with its own account. Arbor runs it directly, never through a shell (a `;` or `$( )` in it is just a character of an argument), in an empty scratch folder in the Arbor home that is removed afterwards, with the review prompt and the diff on its standard input; what it prints is the review (up to 1 MiB). It reads a diff an agent wrote and is not sandboxed, so it gets no secrets: every variable whose name has KEY, TOKEN, SECRET or PASSWORD in it, or PAT, AUTH, CREDENTIAL(S), PASSWD or PRIVATE as a part between underscores, and SSH_AUTH_SOCK, GPG_AGENT_INFO, GOOGLE_APPLICATION_CREDENTIALS and every `AWS_` variable are removed from its environment, except the names on the "May read" row. A CLI that needs one of them fails and says so until you list it there. Arbor cannot make another program read-only; the prompt tells it to change nothing. A relative path, a first word that starts with `-`, or an unclosed quote is refused and the box stays open; empty clears it. Saved as `outside_checker_command`, a list of the words. A hand-edited list whose first word is a relative path or a flag is refused the same way when the check runs, with the same reason. |
| May read | `Enter` | The secret-looking variables the custom checker may still read, for example `GEMINI_API_KEY` when your checker logs in with a key variable. Names separated by spaces or commas (letters, digits and `_`; anything else is refused and the box stays open). None by default; empty clears it. Codex is not affected: it keeps its own login in its own config. Saved as `outside_checker_env`. |
| Checks per day | `Space` | The most outside checks Arbor runs per day, on Codex or on the custom checker (see "Outside checker"): the [`arbor check`](review.md#an-outside-check-of-any-pull-request-arbor-check) reviews, the [automatic reviews](review.md#automatic-review-of-the-pull-requests-arbor-opens) of the pull requests the autopilot opens that run on Codex, and the [decisions-log reads](agents.md#the-codex-read-of-a-leads-decisions), counted together across every Arbor window and starting again at local midnight. Arbor also skips Codex when its own limits say the plan is at 90% of a window. At the cap a review falls back to your Claude reviewer and says so in its first line. Cycles off, 2, 4, 6 (the default), 10, 20. Saved as `codex_checks_per_day` (left out for the default, -1 for off). |
| Review autopilot PRs | `Space` | On or off: the automatic review, once per head commit, of the pull requests an autopilot run opens. Off: the autopilot's pull requests get no review. A new install is off: Arbor writes the settings file when it first starts in an empty home. An existing install keeps it on, whether its settings file has no `codex_auto_review_off` line or it never saved a settings file but its home already holds Arbor's data. Setup says the current state in one line. Saved as `codex_auto_review_off`. |
| Read decisions logs | `Space` | On (the default) or off: once a day Codex reads each lead's autopilot decisions log and the inbox flags the decisions it questions. Saved as `codex_read_off`. |

## MCP

Lists Arbor's MCP servers, the ones the Claude Code, Codex, OpenCode and Muse Code agents Arbor starts get, in the lines `arbor mcp` prints, and the servers Claude Code and the other programs keep in their own files, read only: turn a server off or on, choose where it goes, remove it, take one of theirs over, or add a new one by pasting its JSON (`a`: the paste is not shown, a y/n shows what it would run with secrets masked and `s` shows it whole, and nothing is saved before `y`). `:mcp` opens Settings on it. See [The MCP tab in Arbor](mcp.md#the-mcp-tab-in-arbor).

## Advanced

Plumbing most people never touch.

**Arbor's own notes**

| Setting | Keys | What it does |
| --- | --- | --- |
| Notes run on | `Enter` or `s` | Which subscription writes Arbor's own short notes. Switch between your two subscriptions, Claude Code (the default) and Codex, when the other one is ready; otherwise it says why not. It is the provider that writes fold, finish and ship summaries when no Fold identity names another backend (see [Providers](providers.md)). |
| Model | `Enter` | Type the model for the selected provider. Empty goes back to that provider's default. A model name is letters, digits, dots, underscores and dashes, and does not start with a dash or dot. |
| Effort | `Space` | Cycle none, low, medium, high, xhigh, max, for the selected provider. |
| Summary model | `Space` | The smaller model that the fold, finish and ship summaries use, so a note of two or three sentences does not cost what your main model does: haiku (the default), sonnet, or off (your own model). Only Claude Code takes these names; Codex keeps its chosen model. It also writes the team file's one line per agent (see [Agents](agents.md#the-team-file)). The agents you start never use it (a new agent's model is the picker's, see [Agents](agents.md)). A Fold identity that names its own model wins for summaries. Saved as `summary_model` in `settings.json`. |

The Notes run on row is the `provider` field of `settings.json`; only its name on the page changed.

**Programs** has one status line per program Arbor can start, so you can see at a
glance what is ready. Claude Code shows installed or not found. Codex shows not
installed, or logged in or not: its line comes from `codex login status`, which
prints one line and costs nothing. It runs once each time you open Settings,
with a 3 second limit, and with the AI key variables (and `CODEX_API_KEY`, which
would override the login) removed from its environment. OpenCode, Antigravity,
Grok Build and Muse Code have no sign-in check Arbor can run, so their lines only
say whether the program is on your PATH (installed or not found), looked up each
time you open Settings.

**Housekeeping**

| Setting | Keys | What it does |
| --- | --- | --- |
| Refresh every | `Space` | How often Arbor looks at your agents (it asks Claude Code for its list and reads the other programs' panes): 2, 3, 5 or 10 seconds (default 3). It applies from the next check. When no key has been pressed for half a minute and no agent is working, every other check only looks at the session files Claude Code keeps and asks for the list only when one changed, so a change shows within two checks; a key or a working agent brings back the list on every check. |
| Tmux sweep | `Space` | On (the default): at most every 5 minutes Arbor closes by itself a tmux session that has a name it recorded for an agent, holds only ended panes that still carry the note Arbor put on them when it started that agent, and is quiet for at least 10 minutes (an idle shell never closes by itself, and after a tmux server restart nothing does); each close is a line in the daily log. Off: nothing closes by itself; `:sweep` still lists and closes on `y`. See [The sweep](views-and-keys.md#the-sweep-sweep). Saved as `sweep_off` (true when off). |
| New versions | `Space` | On (the default): once a day Arbor asks GitHub which release is newest, and Home offers it when it is newer than yours: `y` updates, `n` skips that version. There is no telemetry; once a day it asks GitHub for the newest version, and you can turn that off here. Off: Arbor asks only when you type `:update`, or `arbor --update` in a shell. See [Outward actions](safety.md#outward-actions). |
| Editor | `Enter` | The command that opens identity files and `rules.md`, for example `code -w`. Empty means use, in this order, `$VISUAL`, `$EDITOR`, `nvim` if it is on your PATH, and `vi`. |

While you type in a text row, every key goes into the box: `Enter` saves,
`Esc` cancels, and a refused value (a model with a space, a lead prompt file
that is missing) keeps the box open with a note. The file's fields are
`provider`, `models`, `efforts`, `vim`, `poll_seconds`, `quiet_minutes`, `context_wrap`, `context_close`, `editor`, `lead_prompt_file`, `summary_model`, `agent_model`, `agent_effort`, `default_permissions`, `list_width`, `hide_summaries`, `next_after_answer`, `theme`, `accent`, `hard_ceiling`, `team_off`, `sweep_off`, `update_look_off`, `usage_auto_off`, `retire_idle_days`, `lead_brief_stale_days`, `codex_checks_per_day`, `codex_auto_review_off`, `codex_read_off`, `outside_checker`, `outside_checker_command`, `outside_checker_env`, `program_marks`, `still_lights` and `usage_pins` (the programs whose usage the list's top border shows, by ID; empty or missing shows none; set with `p` on the Usage page or `:usage pin NAME`, see [Views and keys](views-and-keys.md)); a missing
field gets its default.

**The list's width.** On the one screen `<` and `>` change the list's share of
the window (a percent, 20 to 60) and save it as `list_width` in `settings.json`;
absent means 35. The Identities page shows Arbor's own worker identity as **Crew
worker** (the identity is still found as `worker`, so anything that names it keeps
working) and puts Claude Code's agents under a **From Claude Code
(read-only)** heading.

## Upgrading from a pre-release build

A `settings.json` from a pre-release build loads fine. A `ui` line, the old `anthropic`, `openai` or `gemini` provider with its models and the old `chosen` and `last_api` lines, and any key this Arbor does not know are ignored, and Arbor uses Claude Code until you choose a provider. The next save (changing any setting saves it) drops the `ui`, `chosen` and `last_api` lines and leaves the rest as it was. See [Providers](providers.md#upgrading-from-a-pre-release-build).

**Identities** is not a tab: it is a page of its own (`:identities`, or its row on Home) that lists your identities and Claude Code's own agents. See [Identities](roles.md#identities).
