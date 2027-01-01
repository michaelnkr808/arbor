# MCP servers

The idea in plain words: you keep one list of MCP servers, in `mcp.json` in Arbor's home, and Arbor hands that list to the agents it starts. You write a server down once, and each agent gets it in its own program's way. Claude Code, Codex, OpenCode and Muse Code agents get the list. Grok Build and Antigravity keep their own list, so for them Arbor only shows the one line to run to add a server yourself (see [Grok and Antigravity](#grok-and-antigravity)).

A server reaches an agent when the agent starts, whether you started it, resumed it, restarted it, branched it or moved it in. Arbor never writes into a program's own files (Claude Code's `~/.claude.json` and a project's `.mcp.json`, Codex's `config.toml`, OpenCode's, Muse's, Grok's and Antigravity's): a server is handed over on the program's command line or in the environment of its start, never written down for it. A key never goes on a command line either (see [How Codex, OpenCode and Muse Code get them](#how-codex-opencode-and-muse-code-get-them)).

Besides your servers, every agent can get Arbor's own tools, a small MCP server called `arbor` (see [Arbor's own tools](#arbors-own-tools)).

## Adding a server

```
arbor mcp add github --all < github.json
```

The definition comes on standard input, never as an argument, so a key in it never shows in the process list or your shell's history. It is one server written the way Claude Code takes it; any of these forms works:

- `{"type": "http", "url": "https://...", "headers": {"Authorization": "Bearer ${GITHUB_TOKEN}"}}` (a bare definition: the name is the one you give)
- `{"github": {...}}` or `"github": {...}`
- a whole `{"mcpServers": {"github": {...}}}` block, as Claude Code's docs show one (with several servers in it, the one you name is taken)

Where it is on:

- `--all`: every project, and agents in no project.
- `--project NAME` (again for more): those projects only. A name or a project id.
- Neither: a new server starts off. Given again for a server that is there already, it replaces the definition and keeps where it was on, off included (the y/n and the done line then say it stays off). When the server is changed elsewhere while its y/n is open (the MCP tab, another `arbor mcp`), nothing is saved and it says so: run it again to see it as it is now.

Before anything is written, `arbor mcp add` shows on your terminal what the server will run (the command and its arguments, or its address, with secrets masked as below; `s` shows everything), the names of its environment variables and headers, every other field Claude will get (`oauth`, with the metadata address Claude will contact, the tool `timeout`, `alwaysLoad`), any field it leaves out, and where it will be on, and asks y/n. What it shows is the definition as Arbor checked it, and that is exactly what is kept and what Claude gets (see below). It asks on the terminal itself, not on standard input. The y/n is a guard against accidents and unattended pipes (a script with no terminal is refused), not protection against an agent: a program running in a tmux pane can answer its own pane's question (`tmux send-keys -t "$TMUX_PANE" y Enter`), and anything running as you can edit `mcp.json` by hand anyway (see [Safety](safety.md#mcp-servers)).

`arbor mcp` lists the servers, masked the same way (it has no `s`), with where each is on. When the whole file is refused it says only that, and why; an entry that is left out is named with the reason. A field Arbor left out of a server is named under that server, as in the y/n, a field inside `oauth` too (`oauth.extra`). A server whose name Claude Code's own files use too is marked "also in Claude Code", with where, for as long as both do (see [A name Claude already uses](#a-name-claude-already-uses)). Like a start, it makes a list others can read private and says so. `arbor mcp remove NAME` takes one out (no question: removing gives nothing new to run).

Changes reach an agent when it starts. An agent that is running keeps the servers it started with until it is restarted (`:restart`, or `w` twice); its conversation is kept. Arbor tells which running agents keep an old list, and offers to restart them (see [Agents with an old list](#agents-with-an-old-list)).

## The arbor mcp commands

- `arbor mcp` (or `arbor mcp list`) lists the servers, masked. It takes no flags.
- `arbor mcp add NAME [--all | --project P]...` adds or replaces a server from the definition on standard input, after a y/n on your terminal. `--all` and `--project` are described under [Adding a server](#adding-a-server); giving both is refused. The name can also come after the flags.
- `arbor mcp remove NAME` takes a server out, with no question.
- `arbor mcp run [--home HOME] FINGERPRINT NAME` and `arbor mcp run [--home HOME] --name NAME` start one stdio server of the list. This is the line the programs run for a stdio server, not one to type: see [How Codex, OpenCode and Muse Code get them](#how-codex-opencode-and-muse-code-get-them). `--home` must be an absolute path and defaults to Arbor's home. With a fingerprint it starts the server as it is in the list a start handed out; with `--name` it starts the server as it is in the list now, for the project of the folder it runs in, and refuses one that is turned off or not on there. Remote servers are refused: only stdio servers go through it.
- `arbor mcp serve` is Arbor's own tools server (see [Arbor's own tools](#arbors-own-tools)). It speaks MCP on standard input and output, takes no flags, and is started by the agent's program, not by you.

Like every `arbor` subcommand they take `--config-dir DIR` before the word `mcp`, for another home (see [Flags](flags.md)).

## The file

The list is `mcp.json` in Arbor's home (see [Data files](data-files.md)), mode 0600. `arbor mcp` writes it, under `mcp.lock` and atomically, and you can edit it by hand too:

```json
{
  "version": 1,
  "servers": {
    "github": {
      "all": true,
      "projects": {"p-3f2a": false},
      "server": {"type": "http", "url": "https://api.example.com/mcp", "headers": {"Authorization": "Bearer ${GITHUB_TOKEN}"}}
    },
    "files": {
      "projects": {"p-91bc": true},
      "server": {"command": "npx", "args": ["-y", "@modelcontextprotocol/server-filesystem", "/Users/me/notes"]}
    }
  }
}
```

- `server` is the definition, in the form Claude Code takes in `mcpServers`. Arbor reads it strictly and hands Claude its own writing of what it checked, never your text, so what you confirmed is exactly what Claude gets, and a definition Claude would reject never reaches it (Claude Code stops at startup on an `--mcp-config` file it can't take). The fields Arbor knows, from [Claude Code's MCP page](https://code.claude.com/docs/en/mcp.md):
  - a stdio server (no `type`, or `"stdio"`): `command` (text, needed), `args` (a list of text), `env` (an object of text);
  - an `http` or `sse` server: `url` (an `http://` or `https://` address, needed), `headers` (an object of text), `headersHelper` (a command, text), `oauth` (an object of `clientId` text, `callbackPort` a port number, `authServerMetadataUrl` an `https://` address, as Claude's page asks, `scopes` text);
  - either: `timeout` (a whole number of milliseconds) and `alwaysLoad` (`true` or `false`).

  A field Arbor does not know (a README's `cwd`, Cline's `disabled` and `autoApprove`) is left out: the y/n and `arbor mcp` name it ("left out, Claude Code does not document it: cwd"), `mcp.json` keeps it so the list can still name it, and the file handed to Claude never holds it. A relative `command` then runs in the agent's folder, whatever `cwd` said. It is used once Arbor learns it. These still refuse the server, with the field named: a known field with a value of the wrong type, a key given twice, a key that differs from a known one only by case (`"Command"` is not `"command"`), and a field of another type of server (`url` on a stdio server). Other types (`ws`, `sdk`) are refused too for now.
- `all` turns it on everywhere. `projects` says, by project id, where it is on (`true`) or off (`false`); a project named there wins over `all`. An agent in no project gets only the `all` servers. A project id that is no longer on the list is ignored. A name given twice (or `servers` given twice) is said by `arbor mcp` and on the tab; Arbor then uses the last copy and changes the file no more until one copy is removed by hand. `off` (true) turns it off wherever `all` and `projects` put it, and keeps them for when it is turned on again; an Arbor from before `off` leaves such an entry out (so it is not passed on either).
- A name is letters, digits, `_` and `-`, at most 64, Claude Code's own rule.

## What Arbor checks

`mcp.json` makes your agents run programs (a stdio server is a command), so Arbor takes it the way it takes [hooks.json](hooks.md):

- Not when it belongs to another user, or when others can change it (group- or world-writable; `chmod go-w mcp.json` fixes that), or when it is not a plain file (a named pipe or a device is never even opened). A symlinked `mcp.json` is read and judged by the file it points to, but `arbor mcp add` and `remove` refuse to change it: writing would replace the link with a plain file and leave the file it points to behind. Change that file by hand, or put the file itself in the link's place.
- Not when it is damaged JSON, or of another `version`.
- When others can read it, Arbor makes it private (0600) the moment it reads it, and says so once: its entries hold secrets.
- An entry with a bad name or a definition Arbor can't pass on is left out; the others still work.

A refused file is never a reason not to start an agent: the agent starts with none of Arbor's servers, and the status bar says why once (`arbor mcp` lists it too). When only some entries are left out, the status bar says how many and `arbor mcp` names each with its reason; once they are fixed, that notice goes. The note that Arbor made a readable list private is shown in the status bar until it has stayed there for a moment (a start's own notice can replace it at once), and then not again. `arbor mcp add` and `remove` refuse to change a file Arbor refuses, and leave it as it is.

## How Claude Code gets them

For each start Arbor writes the servers that are on for the agent's project into a file of its own, `mcp/<hash>.json` in its home (mode 0600 in a 0700 folder, in the form `{"mcpServers": {...}}`), and starts claude with `--mcp-config` and that file's path. The file is written by Arbor from the checked definitions only. Before naming a file that is already there, Arbor checks it is a plain file of yours (a link is not followed), mode 0600, holding exactly what its name says; anything else is replaced. The `mcp` folder must be a real folder of yours and is made 0700 again when it is not. Never the JSON itself: that would put the secrets in the process list. The file is named after what is in it and never changed afterwards, so agents of projects with the same servers share one, and a running agent's file never changes under it. With no server on for the project, no flag is passed.

Every Claude agent Arbor starts gets it: a new agent from `c`, a lead or a specialist, `w` on a paused agent, `R` after a reboot, `:restart` and its project forms, `:close`'s new conversation, a branch (`b`), and a session `arbor setup` moves in. One place in Arbor builds every Claude command line, and a test holds that line. An agent you started with an `--mcp-config` of your own (the picker's Command line, or a session Arbor restarts) keeps yours and gets Arbor's as well: Claude adds them up. Arbor's own file is never carried over from an agent's old command line: a restart gets the file that is current then.

The agent's project is the one Arbor started it for; when a start does not say, the agent's folder decides, as for everything else per project.

## How Codex, OpenCode and Muse Code get them

Each server that is on for the agent's project is turned into the program's own form, at every start:

- Codex: one `-c mcp_servers.NAME={...}` setting for each server on its command line.
- OpenCode: its own config for that start, in OpenCode's `OPENCODE_CONFIG_CONTENT` setting. Arbor never replaces a setting of yours: when your tmux environment already sets both `OPENCODE_CONFIG` and `OPENCODE_CONFIG_CONTENT`, it hands none and says so.
- Muse Code: one `-c mcpServers.NAME={...}` setting for each server.

A key never goes on the line:

- A stdio server is not started from the line. The line starts `arbor mcp run`, which reads the server from the list (the one this start handed out, named by its fingerprint, so a running agent keeps its servers), fills each `${VAR}` in the command, arguments and environment from the environment of the program that started it, starts the server, and writes down what became of it (see [What an agent's right pane says](#what-an-agents-right-pane-says)). A `${VAR}` that is not set makes it refuse and name the variable.
- A remote server (`http`) gets its address and its headers. A header is handed only as a variable name: write it `${VAR}`, or `Bearer ${VAR}`, and the program fills it in from its own environment. Codex takes `Bearer ${VAR}` only in `Authorization`, and Muse only a header that is `${VAR}` whole.

A server a program can't take is left out of that program's start, and the status bar says so ("Codex was not handed the MCP server NAME: why") and so does the agent's right pane. The reasons: the name is not one Arbor hands on; Grok's names must start with a letter or `_`; an `sse` server for Codex; its headers come from a command (`headersHelper`); its address holds a `${...}` the program won't fill, or what looks like a secret (put the token in a header as `${VAR}`); a header written out in full. Fields that are Claude Code's own are not handed on: `oauth`, `alwaysLoad`, and for OpenCode the `timeout`, whose meaning there is another one.

Your own server wins. When the program's own settings already have a server of the same name (the files are listed below), Arbor hands none under that name and says so: "your own Codex settings have a server called NAME (FILE), and yours is kept". Muse refuses to start when it is given a name twice, so for Muse the same happens, and the note says that.

Where Arbor looks for them:

- **Codex:** `config.toml` and `managed_config.toml` in `~/.codex` (or `CODEX_HOME`) and in `/etc/codex`, `.codex/config.toml` from the project up to its top, and the Mac's managed preferences.
- **OpenCode:** `opencode.json` and `opencode.jsonc` in `~/.config/opencode` (in `opencode` under `XDG_CONFIG_HOME` instead, when Arbor's environment sets that to a full path; in the folder `OPENCODE_CONFIG_DIR` names instead, when tmux has it set), in `/Library/Application Support/opencode` on a Mac or `/etc/opencode` on Linux, and in every folder and its `.opencode` from the project up to the top of the disk; `config.json` in your own folder and the computer's; the file `OPENCODE_CONFIG` names and the text in `OPENCODE_CONFIG_CONTENT`; and the Mac's managed preferences. A path in one of these settings that is not a full one starts at the agent's folder, as it does for OpenCode.
- **Muse Code:** `settings.json` in `~/.config/muse` (and under `XDG_CONFIG_HOME`), and `.mcp.json` from the project up to the top of its repository.

It does not look at servers your organization sends through the copy Codex keeps in its folder or OpenCode in its database, nor in OpenCode's `project` folders, which may belong to another project.

When Arbor can't read one of your usual files, it hands none of the list to that start and says why. Those are the ones in the program's own folder in your home, in the project up to the top of its repository, `/etc/codex/managed_config.toml`, a full path in `OPENCODE_CONFIG`, and `OPENCODE_CONFIG_CONTENT`. It passes over any other file in the list that it can't read, and hands your servers as if that file were not there.

## Grok and Antigravity

Grok Build and Antigravity keep their own MCP list, and Arbor hands them no servers and no tools. Instead, the MCP tab shows for each of Arbor's servers the one line to run once to add it there (`grok mcp add ...` and `agy mcp add ...`), and Arbor never runs it. `y` copies the Grok line and `Y` the Antigravity line to the tmux buffer, and to the clipboard when tmux's `set-clipboard` is on, and the notice says what it reached; they are the keys of the server under the cursor. A stdio server's line runs `arbor mcp run --home HOME --name NAME`, so it follows the list as it is in Arbor, and a remote server's line carries its address and its headers as `${VAR}`. When a line can't be given, the tab says why: a header written out in full, a `headersHelper`, an `sse` server for Antigravity, any header at all for Antigravity (Arbor has not checked that it fills the variable), a Grok name that starts with a digit. When the address has a hidden value, the line shows the dots and `y` has nothing to copy: write the real address in.

The agent's right pane says so too: "Keeps its own MCP list: Arbor hands it no servers."

## Not covered

- Arbor's own one-shot calls to Claude (summaries, reviews, the team file's lines, the usage refresh). They run with no tools at all (`--strict-mcp-config`, `--tools ""`), so a server would only start a program for nothing.
- A Claude session you started yourself outside Arbor gets the servers once Arbor restarts it (a session Arbor can't restart never gets them).
- Agents on another computer get that computer's own list.
- Teammates a Claude Code agent team starts by itself: whether they inherit the servers is up to Claude Code.

Old files are removed when Arbor starts and after `arbor mcp add` or `remove`: a file that no project's agents would get now, that no running process names on its command line, and that was not handed to a start in the last 10 minutes. When the process list can't be read, nothing is removed.

## Arbor's own tools

The idea in plain words: Arbor runs a small MCP server of its own, called `arbor`, so an agent can ask Arbor about its own project (who else is here, what is the brief) and pass things to the other agents of it. It can only ask. You decide in Arbor, and nothing it does changes an agent or answers a question for you.

It is on by default. It is handed to Claude Code, Codex, OpenCode and Muse Code agents at their start, next to your servers, and never to Grok and Antigravity. The Agents tab of Settings has the row "Arbor's tools" to turn it off for every agent; a running agent keeps what it started with, and gets (or loses) it at its next start. When your list, or the program's own settings, already has a server called `arbor`, yours wins and Arbor's tools are not handed to that start; the status bar says so. With a `managed-mcp.json` deployed, Claude Code gets none. The server is `arbor mcp serve`, started by the agent's program from its own pane.

The ten tools:

- `arbor_whoami`: your name, project and position (agent, specialist or lead).
- `arbor_agents`: the agents of your own project, with position, program and state. When Claude Code can't be found, when `claude` is there but fails, or when Arbor can't tell whether it is installed, the other programs' agents are listed as usual and the project's Claude Code agents are listed as "not known" with the reason, and `arbor_wait` on one says it may or may not be running, or that Arbor can't tell, with the reason; the tools need no particular program for anything else.
- `arbor_wait`: wait until an agent of your project is no longer working, for at most the time given (60 seconds when none is given, at most 300). It only watches.
- `arbor_send`: send a message to another agent of your project, the way `arbor send` does: it is typed into that agent's box once it is at rest, marked as from you. To a Claude Code agent that Arbor can't see (`claude` can't be found, or your login shell gave no answer and the `claude` Arbor found in a usual folder lists no agents or fails), the answer says why and that the message may never arrive. Limited to a few a minute and an hour (5 and 40).
- `arbor_brief`: read the project's brief. The project's lead can also replace it by giving the whole new text; nobody else can write it.
- `arbor_team`: read the project's team list.
- `arbor_request_specialist`: lead only. Asks you for a specialist of an identity. Nothing starts until you approve it in Arbor.
- `arbor_request_worker`: lead or specialist. Asks for a worker on any agent program to do one task, the way `arbor worker request` does (see [Asking for a worker on any program](agents.md#asking-for-a-worker-on-any-program)). It only files a request: you approve it in Arbor unless you turned on "Leads may start workers without asking", and an OpenCode worker always waits for you.
- `arbor_propose_identity`: lead only. Proposes a new identity. Nothing is installed until you approve it in Arbor.
- `arbor_request_status`: where the project's requests to you stand.

What they can never do: stop or delete an agent, answer a question or a request, change settings, or reach another project or another computer. They start an agent in one case only: when you turned on "Leads may start workers without asking", a worker request from a lead or specialist, proven to come from its own pane, starts that worker without your answer (an OpenCode worker still waits for your `y`). With the setting off, nothing they do starts an agent. An agent sees and messages only its own project.

Who is calling is checked every time. Arbor works out the agent from the tmux pane the server runs in and its own record of that agent; one it can't match to exactly one agent of one project is refused. For anything that sends or writes (`arbor_send`, writing the brief, the three requests) it also proves the call comes from the agent's own pane: the pane, the tmux server and the process must be the ones Arbor recorded when it started the agent, and the server must be a descendant of that pane's process. Another agent's server, or one started by hand, can't pass that. Each use and each refusal is one line in the project's daily log, with the agent's name and the tool, never what was sent.

## The MCP tab in Arbor

Settings has an MCP tab (`:mcp` opens Settings on it). It lists Arbor's servers in the same lines `arbor mcp` prints, masked the same way, each with where it goes and whether it is on, and under them Claude Code's own servers, marked as Claude's and read only. Each of Claude's servers says where it is defined: "your settings, every folder", "your local settings for FOLDER", or "FOLDER/.mcp.json, a file in the repository", with the Arbor project it belongs to. The left pane has one row per server; the right pane shows the selected server's lines. On a narrow window a row keeps where the server is on and the "also in Claude Code" mark: the name is cut first, with "…". A list longer than the pane says how many lines are above and below.

The tab reads Arbor's own list at once. Claude Code's files are read in the background, with a time limit of a few seconds in all (`git worktree list` for each project included); meanwhile the tab says "Reading Claude Code's servers…" and Arbor's list works. A read that fails says what could not be read, and the rest of the tab works. A read past its time limit makes the tab say Claude Code's files are not answering; the read goes on, and when it ends its answer replaces that message by itself. A file that stops answering (a dead network mount) can't be stopped from outside, so only one read runs at a time: coming back to the tab while one runs waits for that one instead of starting another. A change made elsewhere (`arbor mcp`, another window) shows on the tab's next look.

On one of Arbor's servers:

- `Space` or `Enter` turns it off at once. When it is off, it asks y/n before turning it on again, naming where it will run and showing what it runs (masked), with a warning when Claude Code's files use the name too, or when they could not be read yet. A server that goes nowhere opens the picker first.
- Off keeps where it goes: the projects, an "all but" exception, all of it (`"off": true` in mcp.json). Turning it on again puts it back exactly there; the row says "off (on for P when turned on)".
- `w` chooses where it goes: every agent (all projects), or the agents of one project, or, for a place the picker can't make, "As it was". The highlighted choice is the place it has. A y/n follows the pick.
- `d` takes it out of the list, after a y/n.
- `n`, on a remote server, turns its sign-in notice off or on (see [Signing in to a remote server](#signing-in-to-a-remote-server)).
- `y` and `Y` copy the line that adds it to Grok and to Antigravity (see [Grok and Antigravity](#grok-and-antigravity)); the right pane shows both.

On one of Claude Code's servers, `t` takes it over: Arbor checks its name and definition as strictly as `arbor mcp add` does (a server it can't keep says why on its row, before any question), shows it masked with how many values are hidden, takes `s` to show the whole definition once, and copies it into Arbor's list only on `y` (any other key leaves it). It keeps the name and is saved off, and the confirm and the notice say why: Claude Code still has its own copy, and with both an agent gets one of the two, and which one is not known. To make Arbor's the only one, remove Claude's copy (`claude mcp remove NAME`) and then turn it on here. A name Arbor's list has already is not taken over. It goes where Claude uses it once turned on: a server of your settings to every agent, one of a project's local settings or `.mcp.json` to that project only.

A project's `.mcp.json` comes with the repository, and Claude Code asks before it runs a server from it. The tab says "Claude Code asks before it runs this one" and does not claim either way whether someone said yes (Claude keeps that answer in more than one of its files). Taking such a server over says so in the warning: it comes from a file in the repository, Claude Code would ask before running it, and once it is in Arbor's list Arbor's agents get it without that question. The y/n before its first turn-on is that question, and while Claude Code's copy is there, a y/n that puts it wider than that project says it again.

A question is answered only while it is on screen. It is pinned to the bottom of the right pane; the lines above it scroll with `j` and `k`, with marks for the lines above and below (after `s` too). When the pane is too small for the question, it says to make the window taller, and `y` is not taken. A `y` counts only once the question has been on screen for a moment (300 ms), so Space followed at once by `y` answers nothing; `s` starts the moment again, since it changes what is above the question. A question keeps what it showed: when what it showed changes under it (that server's entry in Arbor's list, the names Claude Code's files use for it, or the Claude server being taken over), it closes and says to look again, saving nothing, and a `y` whose server changed in the file meanwhile is refused the same way.

Every change goes through the same functions `arbor mcp` uses, under the same lock, and says what `arbor mcp` says: agents Arbor starts or restarts from now on get it (or don't), and running ones keep what they have until they are restarted. The tab edits this computer's list, also while you look at another machine's desk.

`a` (on any row, or `Enter` on the last row, "Add a server: press a") adds a new server by pasting its JSON, in any of the forms `arbor mcp add` takes (see [Adding a server](#adding-a-server)). `/` and `:` are letters in the box (the settings search and the palette stay shut). What you paste is never drawn, only counted ("pasted: 10 lines, 340 characters", with the 256 KiB limit counted in bytes as on standard input), so a key in it never shows. `Enter` checks it with the very reader `arbor mcp add` uses (`mcpview.ParseEntry`, which checks the definition as strictly as `mcp.json` is read), and `Ctrl+U` clears it. Text that is not a server definition, one that defines several servers, a field or value Arbor can't pass on, a name Arbor can't keep, or one that is too large is refused in one sentence of fixed words ("Not added: ... Nothing was saved."): no sentence ever quotes what was pasted, and it names the kind of fault, not the field. The box empties for a fresh paste.

How the paste arrives. With bracketed paste (most terminals, tmux `paste-buffer -p`) a multi-line paste arrives whole, as text, never as keys. Without it (tmux `paste-buffer` with no `-p`, some ssh clients, `send-keys`) every line arrives as keys. Then an `Enter` is taken as "check it" only when no other key follows it within a moment (25 ms); an `Enter` with a key right behind it is a line break in the text, so a multi-line definition still arrives whole, and a `y` or a space inside it is text. Keys that follow the question within its first moment (300 ms) are not taken and do not close it. After the box or question closes, every key of the Settings page and of the app (`:` included) that comes within 25 ms of the last one is dropped, and each dropped key restarts that wait, so a tail that keeps arriving is dropped until it goes quiet. What is left: a paste whose reads are split by more than 25 ms can still reach the list, where the worst it can do is turn one server off (turning one on always asks y/n). If that happens, press `Ctrl+U` and paste again.

A definition with no name in it (a bare one) asks for a name next. The name box takes only letters, digits, `_` and `-`, at most 64: anything else, a paste included, is not drawn and not kept, and the box says so in the same words.

Then a y/n shows what the server would run (the command and its arguments, or its address), the names of its environment variables and headers and every other field Claude would get, masked as under [Secrets](#secrets), with how many values are hidden (for a replace, in both the old and the new definition). Until you press `s` everything stays masked; `s` shows the whole new definition as Claude gets it (as the take-over question does) and the y/n then asks again. A server is added **off**, as `arbor mcp add` does with no `--all` or `--project`; `w` then chooses where it goes, and the notice says so. A name Arbor's list has already is said ("Arbor's list has a server called NAME already"), the server it has now is shown next to the new one, and `y` replaces it keeping where it was on (off included). Like the other questions, the y/n is answered only while it is on screen, `y` counts after a moment, any other key (`n`, `Esc`) saves nothing, and it closes without saving when the entry changes under it; `mcp.json` is changed under the lock, and refused if the entry is not the one shown.

The same refusals as `arbor mcp add` hold: a name Claude Code's own files already use is refused (see [A name Claude already uses](#a-name-claude-already-uses)), and so is a name whose check can't be made yet (Claude's files are still being read, or one can't be read; press `Enter` again once they are), and a list Arbor refuses or one that gives a name twice.

## Servers of other programs

The MCP tab also lists the servers that Codex, OpenCode, Muse Code, Grok Build and Antigravity keep in their own files, under "Other programs' own (read only)", below Claude Code's. Arbor reads these files in the same background read as Claude Code's, only opens plain files, never starts a program and never writes a file of theirs. A file that can't be read is named in a row of its own.

Where Arbor looks:

- Codex: `config.toml` in `CODEX_HOME` (else `~/.codex`), the `[mcp_servers.NAME]` tables.
- OpenCode: `opencode.json` and `opencode.jsonc` in `~/.config/opencode` (`XDG_CONFIG_HOME` when set), the file `OPENCODE_CONFIG` names, and the same two names in each project's folder and its worktrees. Comments and trailing commas are read.
- Muse Code: `mcpServers` in `~/.config/muse/settings.json`. A project's `.mcp.json` is Claude Code's row too, so it is shown once, as Claude's.
- Grok Build: `config.toml` in `GROK_HOME` (else `~/.grok`) and `.grok/config.toml` in each project's folder, the `[mcp_servers.NAME]` tables.
- Antigravity: `mcpServers` in `~/.gemini/config/mcp_config.json`.

Each server is translated into the form Claude Code takes, the one `arbor mcp add` checks: Codex's `env_vars` become `env` entries of the form `NAME: "${NAME}"`, `bearer_token_env_var` becomes `Authorization: Bearer ${VAR}`, `env_http_headers` becomes a header `${VAR}`, and OpenCode's `{env:VAR}` becomes `${VAR}`. A reference to a variable is kept. A value written out in the file is not copied: any plain text in `env` or in a header; the user and password of an address; a path segment of an address that looks like a key, and a query value that looks like a key or sits under a name such as key, token, secret, password, auth, sig, cred or session; and an argument that follows a flag whose name holds key, token, secret, password, passwd, auth or bearer (or is its `=value`), the value of a `-H` or `--header` argument and of a `-e` or `--env` argument that is written out, or any argument that looks like a key (`sk-`, `ghp_`, `github_pat_`, `xox`, `glpat-`, `AKIA`, a JWT, or a long high-entropy string). A plain short value (a name, a number, a folder) stays. Each emptied place stays, empty, and the row lists it as "values to enter" (`env NAME`, `header NAME`, `url login`, `url path N`, `url query N`, `arg N`, where N counts from 1). Settings of the other program that Claude Code has no place for (`enabled`, `cwd`, startup timeouts and the like) are listed on the row as "not carried over". The same server found in several files (same name, same translated definition) is one row that names every file; the same name with a different definition is a row of its own.

`t` on one of these rows asks the same y/n as for one of Claude's servers and copies it into Arbor's list, saved off: a server of a user-level file goes to every agent once turned on, one of a project's file to that project only, and the question says so when the file is in the repository. Nothing is copied of a server Arbor can't keep (the row says why), or whose name Arbor's list has.

Before an imported server is turned on with a value the import emptied still empty (Arbor keeps a small record of those, `mcp-values.json` next to `mcp.json`: only which places were emptied, and a fingerprint of the saved definition, never a value; a server added another way, or one whose definition changed, is never asked), a box asks for each value in turn ("Type the value of env API_KEY (1 of 2)"). What is typed is never drawn, only counted. `Enter` keeps it and goes on; `Enter` with nothing typed leaves it empty, and the next turn-on asks again; `Esc` saves nothing. The values are written into `mcp.json` (mode 0600, as for any server added with `arbor mcp add`) under the same lock as every other change, only if the entry is still the one the box was opened for, and the turn-on y/n follows with the secrets hidden as always.

## What an agent's right pane says

Put the cursor on an agent's row, with no agent shown beside Arbor, and the right pane tells what became of the servers it was handed (an agent of Claude Code, Codex, OpenCode or Muse Code that Arbor started and recorded; a crew worker, a remote row and a heading say nothing). It reads, for example:

```
MCP servers handed
  github: handed (remote, no status; may need a sign-in)
  notes: started
arbor tools: connected
```

The first line is "MCP servers handed", or "MCP servers: none handed", and says "(old list: restart to get the current one)" when the list has changed since the start. Then one line for each server, with one of:

- `handed`: Arbor passed it on and has nothing more to say. For Claude Code it is "handed (Claude Code starts it itself, no status)", for a remote server "handed (remote, no status)", with "; may need a sign-in" when it may.
- `handed, not started yet`: the program has not started the server (many start one only when they need it).
- `started`, `exited N` (its exit code), `not found: WHY` (the server is not in the list the agent was handed), `refused: WHY` (a variable it needs is not set, say) and `could not start: WHY`: what `arbor mcp run` wrote down for this agent's own run of a stdio server. A record from before the agent started is not shown for it.
- `not handed: WHY`: Arbor left it out for this program (see [How Codex, OpenCode and Muse Code get them](#how-codex-opencode-and-muse-code-get-them)).

The last line is about Arbor's own tools: "arbor tools: connected" once the agent's `arbor` server answered its first call, "arbor tools: handed, not connected yet" before that, and nothing when the start did not hand them. A Grok Build or Antigravity agent shows "Keeps its own MCP list: Arbor hands it no servers." and the pointer to the tab's lines.

What `arbor mcp run` wrote down is kept in `mcp-run.json` in Arbor's home: the state, an exit code and a short reason, never a definition or a value.

## Signing in to a remote server

The idea in plain words: a remote server such as GitHub's wants you to sign in once, and each program keeps its own token for it. Arbor holds none. So when an agent starts with a remote server that may need a sign-in, Arbor tells you once, and `S` opens that program's own login for you.

A remote server may need a sign-in when it has an `oauth` setting, or has no `Authorization` header and no `headersHelper`. The status bar then says, once for each server and program, "github may need a sign-in in Codex: press S". While that notice is on the status bar (two minutes at most, and one offer at a time), `S` does this:

- Codex, OpenCode and Muse Code: opens that program's own login for the server, with Arbor's definition of it, in a small pane beside Arbor (the program's `mcp login`, and `mcp auth` for OpenCode). You finish in the browser; the pane closes when the login ends. For OpenCode Arbor writes a small file for the login and removes it when the pane closes.
- Claude Code, Grok Build and Antigravity: opens nothing. The notice says to type `/mcp` in the agent's own pane and pick the server.

What was said is kept, so the same server and program are not told again (`mcp-signin.json` in Arbor's home: names only, never a token). `n` on a remote server's row in the MCP tab turns the notice off for that server, for every program, and `n` again turns it on. A local server has no sign-in notice.

## Agents with an old list

A running agent of Claude Code, Codex, OpenCode or Muse Code keeps the servers it was started with. So at every start (a new agent, a resume, a restart, a branch, a move-in), Arbor records on the agent's tmux pane which list it handed over: a short fingerprint, the hash that names the handed-out file (`mcp/<hash>.json`), or "none", with the project the start was made for. Never the servers themselves: they hold secrets. The record is the pane option `@arbor-mcp`, and its value names the pane it was written for, so it belongs to the pane Arbor started and to nothing else: a program you run by hand in another pane of that session has no record. A restart in the same pane replaces the record in the same tmux step as the restart.

An agent has an old list when it is a running agent of one of those four programs whose fingerprint differs from the one it would get if it were started now (the same project choice as a start: the project the start was made for, else its folder's). Each poll works that out, reading `mcp.json` once. An agent with no record (started before Arbor kept one, or not started by Arbor in that pane) is unknown, and never said to have an old list. A Grok Build or Antigravity agent is never one (they keep their own list), nor a crew worker (it runs inside its lead). While `mcp.json` can't be read or is refused, nobody is said to have an old list (the tab says what is wrong with the file, as always, and `R` says the list can't be read); only a list that was read and gives an agent no servers counts as "none". Once the file is mended, the agents the status bar named before it broke are not named again.

- After a change, the notice says how many running agents keep the old list until they are restarted, and names them: at once for a change made in the MCP tab, and for a change made with `arbor mcp` the next time the tab is drawn (it reads the list again when `mcp.json` changes) or the next poll of the agent list (the status bar says it once for each new set of agents, with `:mcp` to go on). While the status bar still shows it, it follows the agents, and it goes once none keeps an old list.
- The MCP tab's first line, under "Running agents", says how many agents have an old list and which. `R` (on any row of the tab) offers to restart them: a y/n that names the agents `:restart`'s own plan would restart now, and the ones it leaves alone with the reason (working, waiting for you (except a Grok Build agent at its usage limit card, which is restarted), on a startup question, a lead whose crew workers still run, a command running in the background, no saved transcript), drawn before it takes a key like the tab's other questions (a `y` counts only once it has been on screen a moment). `y` restarts only the agents the question named for a restart, one after another, each keeping its conversation; an agent the question left alone stays alone even if it is free by then (press `R` again). One of the named agents that can't be restarted any more at `y` (it started working, or it no longer has an old list) is left alone, and the run's last line names it with the reason. One that another window stops and starts at about the same moment (its own offer, `:restart`, or a `w`, `R` or `:close` there) is started once, by that window: this one's last line says so ("NAME is being brought back in another window", or "NAME was already brought back in another window") and does not count it as not restarted. Arbor then shows the agent list, where the `:restart` pane follows the run. When none of them can be restarted now, or another pane is open, no question opens and the status bar says why. A change to the list while the question is open closes it ("look again").
- On the agent list, an agent with an old list has a dim `↻` after its name.

Arbor never restarts an agent by itself for this: only `R` and `y` in the tab, or your own `:restart`, do.

## When your organization deploys managed-mcp.json

Claude Code exits at startup when it is given `--mcp-config` while a `managed-mcp.json` is in place (`/Library/Application Support/ClaudeCode/managed-mcp.json` on macOS, `/etc/claude-code/managed-mcp.json` on Linux). Arbor looks before every start, and while one is there it passes no server of your list to any program, and no tools to Claude Code (the other programs still get Arbor's tools); the status bar and `arbor mcp` say why.

## A name Claude already uses

`arbor mcp add` refuses a name that Claude Code's own files already use: your user settings, the local settings of one of your projects' folders or of their worktrees (`git worktree list`), or the `.mcp.json` in any of those folders. Two definitions under one name make Claude keep one of them without saying which, and their tools would have the same names. Which of the two Claude Code keeps is not known. When one of those files can't be read (damaged, say), `arbor mcp add` refuses too, since a server of that name could be in it. Arbor reads those files to check (`.claude.json` in `CLAUDE_CONFIG_DIR` when that is set, else in your home folder) and never writes them. It opens only a plain file: a `.mcp.json` that is a link to a device or a named pipe (git keeps links, so a repository can hold one) is refused, not opened. It never runs `claude mcp list`, which starts every server to check it.

The MCP tab's take-over is the one way a name Claude uses gets into Arbor's list, and it is saved off. Every turn-on in the tab is a y/n, and while Claude Code's own files still use the name (or can't be read) it carries the same warning, so the off state is never skipped by accident. Arbor never edits Claude Code's files: removing Claude's copy is yours to do.

## Secrets

Hiding is a courtesy against someone looking over your shoulder, not a safety boundary. The order of duty: first, never hide anything that could be code or that says what runs; second, hide what is plainly a secret; when the two pull apart, Arbor shows. It can still hide something that runs, and counts it on the y/n when it does (the `arbor mcp` list and the tab's list show no count): a long key-shaped string inside a path or a script, a program name after a secret-sounding flag (`--auth ./evil`), a plain word after `-H` or after `Bearer`, `Basic` or `Token`, and a value joined to a secret-sounding name in an argument that is not a script. Before you say y to a definition you did not write, press `s`.

- Environment values, header values, and an address's user, password, query values and `#` part are never shown; the names are. An address is otherwise shown exactly as written (`%3F` stays `%3F`, the host as written): the hidden parts are cut out of the written text. A `file://` address, and one that can't be split safely (a backslash, a space or an odd character in it, or one Go's reader splits differently), is shown whole with nothing hidden. An address with nothing between `://` and the next `/`, `?` or `#` (`postgresql:///db?password=...`, `https:///host/x`: a browser reads what follows as the host) is shown as written up to its `?`, so nothing that decides where it connects is hidden; its query values and `#` part are still hidden and counted. A host written with `%` escapes is shown as written and counted as one odd character.
- The `command` is never masked.
- A `headersHelper` is a program, so it is shown as written; only something shaped like a key (a known key format, or a long run of mixed letters and digits) is masked in it. Do not write a secret into it: have it read one from a variable or a file.
- Each argument is one word, as Claude hands it over: never split on spaces, and a line break in it is just a character. Something shaped like a key is masked in every argument. Besides that, an argument is changed only by these, and only where the hidden part is one plain word (no space and none of `$` `` ` `` `(` `)` `;` `|` `&` `<` `>` or quotes):
  - in one argument, a value joined to a secret-sounding name by `=` or `:`: `--api-key=••••`, `API_KEY=••••`, `X-Api-Key:••••`, `{"apiKey":"••••"}`, `-e GH_TOKEN=••••`;
  - the argument right after a flag (it starts with `-`) whose name sounds secret, when it does not itself start with `-`: `--api-key ••••`, `--auth ••••`. When that argument is an `http`, `https`, `ws` or `wss` address with a host, only its scheme and host are shown, so you see where it connects; its user, path, query and `#` part are hidden and counted (`--auth https://hooks.example/••••`), because a webhook address holds its secret in the path. Anything else there (`x://word`, a `file://` address, an address with no host) is hidden whole;
  - the argument right after `-H` or `--header` shaped `Name: value`: the name stays and the rest is hidden (`-H 'Authorization: ••••'`);
  - the word after `Bearer`, `Basic` or `Token` in the same argument (`'Authorization:Bearer ••••'`);
  - an address as an argument, as above.
  A name sounds secret by its last word, a trailing version (`V2`, `2`) left aside (`GIT_CONFIG_KEY_0`, git's numbered setting name, is not a secret and is shown): token, key, apikey, secret, password, passwd, passphrase, pass, pwd, pat, credential(s), bearer, cookie, auth, authorization. `--auth-url`, `--key-file`, `--token-path`, `--max-tokens` and `--key-id` don't sound secret. The argument after `-c`, `-e` (`docker` and `podman`'s `-e` aside), `-E`, `--eval`, `-p`, `--print` or `-r` is a script, and so is the one after a group of short flags ending in `c` or `e` for `sh`, `bash`, `zsh`, `perl`, `ruby`, `node` or `python` (`bash -lc`, `perl -le`): only key shapes are masked in it. A value with an odd character in it (below) is never hidden.
- Shown, by rule: everything in a `headersHelper`; a secret written as a plain argument, a path or a package-like name; after a flag whose name doesn't sound secret, short flags included (`-k abc123`, `curl -u user:pw`); after `Bearer` in the next argument (`Bearer` `abc123`); a header attached to its flag (`-HX-Key:abc123`, `--header=X-Key:abc123`); in JSON given as an argument under a name that doesn't sound secret, or when the value is not one plain word; a value given across two arguments (`env TOKEN= abc123`, `docker -e TOKEN abc123` is a name and an image); the default in `${TOKEN:-value}` outside an address's hidden parts (it can be what runs); and anything inside a script but key shapes. Put secrets in `env` or `headers`, or in a variable (`${TOKEN}`), and they are never shown.
- The y/n always takes a third answer, `s`, and says how many values are hidden ("Nothing is hidden above" when none: written text can copy Arbor's own dots or escapes, and only the whole definition tells them apart). `s` prints the whole definition as Claude gets it, nothing hidden, once, on the terminal only, and asks y/n again. The MCP tab's take-over does the same in its right pane. `arbor mcp` (the list) and the tab's list stay masked.
- Control characters, line breaks, tabs, invisible format characters (a zero-width space, a right-to-left mark), blanks that look like a space but are not one (a no-break space, any other Unicode space, the Hangul fillers, the blank Braille pattern), characters Unicode marks as ignorable by default (the combining grapheme joiner), variation selectors and code points Unicode has not assigned (by Go's Unicode tables) are shown as visible escapes (`\n`, `\t`, `\u200b`), in the masked view and in `s`, so a definition can't redraw your terminal and nothing is replaced silently. When there are any, the y/n says how many ("2 odd characters are shown as escapes").
- A reference such as `${GITHUB_TOKEN}` is shown as written. Claude Code fills it in from the agent's environment when it starts the server, so the key itself need not be in the file at all. Arbor keeps the AI API keys out of its agents' environment, except an OpenCode agent's (see [Safety](safety.md#keys-and-billing)); other variables reach them as they are in Arbor's.
- `mcp.json` and the handed-out files are mode 0600. Nothing of a server's definition goes into the daily log.

## Where secrets live

- A key written in a definition lives in `mcp.json` (mode 0600) and in the handed-out files made from it. Write `${VAR}` instead and no file of Arbor's holds the key: Claude Code, the other programs and `arbor mcp run` read it from the environment when the server starts.
- A value you type for an imported server (the box that asks when you turn it on) is written into that server's definition in `mcp.json`, like any other value: same lock, same mode. It is never drawn, never logged, and never put in `mcp-values.json`, which holds none.
- A sign-in token of a remote server lives in the program's own files. Arbor holds none; `mcp-signin.json` holds server names only.
- The other state files hold no secret either: `mcp-run.json` (what `arbor mcp run` wrote down), `mcp-values.json` and `mcp-state.json` (when Arbor's tools last sent a message, for their limit).
- A command line never holds a key: Claude Code gets a file by its path, the other programs get a launcher line or the name of a variable, and `arbor mcp add` takes the definition on standard input.
