# Agent tracking: one package, one rule

Arbor's agent tracking decides which running Claude process is which agent, and whether Arbor started it. The logic lives in one package, internal/tracking, as one written rule and a few small decision tables. Every caller asks the package instead of deciding for itself. This page is the reference for that rule: what it answers, the tables, the guarantees it keeps, and how to change it safely. The code is the final word; the doc comments in internal/tracking name the same rows.

## The idea in plain words

Arbor looks at a list of running Claude processes every few seconds and has to say, for each one, "this is agent fa, which I started" or "this is someone else's". The tempting keys for that answer are the conversation id, the tmux session name, the pane and the pid. Each one is wrong in some corner: a hand copy of the conversation, a pane shown beside another window, a renamed session, a reused pid.

So the rule agrees on what an agent is: **a record stands for one process, and a process is its pid plus its start time.** Everything else (pane, session name, conversation, list id, marks) is evidence. It is used, in one fixed order, only to bind a process to a record or to decide whose it is.

## What tracking answers

| Question | Where | Section |
|---|---|---|
| Is this listed process that record's process? | Binds | [Is this listing that record's process?](#is-this-listing-that-records-process) |
| Did Arbor start it, and how is that known? | OriginOf | [Did Arbor start it?](#did-arbor-start-it) |
| Which project's list is it under? | ProjectOf | [Which project?](#which-project) |
| Which name does its row show? | NameOf | [Which name does its row show?](#which-name-does-its-row-show) |
| What becomes of a record no listing is bound to? | FateOf | [When does a record end?](#when-does-a-record-end) |
| Which node follows which listing in a poll? | Reconcile | [The package](#the-package) |
| May a new agent take this tmux name? | NameBook, FreeName | [Names a record keeps](#names-a-record-keeps) |

## The facts

### About a running process (a "sighting": one per listed Claude process per poll)

| Fact | Source | Identity? | Notes |
|---|---|---|---|
| pid | claude agents --json, the session card | part of identity | reused by the OS after the process ends |
| start time | the card (~/.claude/sessions/<pid>.json), checked with ps | part of identity | "" when the card is missing; ps then answers for a recorded pid |
| list id | GiveIDs: short id, else term-<conv>, else term-<conv>-pid<pid> | no | the plain term-<conv> moves between processes as copies come and go |
| conversation id | the card (follows /clear and /resume) | no | two processes can share one (a hand copy) |
| kind | the card (interactive, or a background claude -p) | no | only interactive ones are agents |
| busy or idle | the card status | no | never decides identity |
| tmux server | the server's start time and pid | qualifies the pane | pane ids start over in a new server |
| tmux session (as tmux reports it now) | askTmux | no | changes when the pane is shown beside an Arbor window, moved or renamed |
| home session | this window's sidebar origins, plus the shown-pane marks of other windows (applyShown, shownMarks) | no | the session the pane belongs to, read in every window |
| pane id | tmux | with the server, yes | a process never changes panes; join-pane, swap, rename and move keep it |
| pane's first process | tmux and ps | qualifies a wrapper | the shell for a wrapped agent or a hand-run claude, claude itself for a direct start |
| ancestry | the process table | filters | a claude under another listed claude is a helper; Arbor's own children are throwaways |
| project mark | @arbor-project on the session | evidence of origin | read for the pane's home session |
| flags mark | @arbor-flags on the session | evidence of origin | |
| argv | the process arguments | evidence of origin | the prompt file under <home>/projects/<id>/prompts, only flags Arbor passes |
| folder | the card's cwd | evidence of project | moves with cd and /resume |
| local or remote | machines rows | | remote rows are never tracked locally |

### About a record (a tree node of type agent, saved in projects/<id>/session.json)

| Fact | Field | Notes |
|---|---|---|
| which project | the tree it is in | one record per process across all projects |
| the process Arbor recorded | TmuxSession, TmuxPane, TmuxPID, ClaudeStart (and the identity fields below) | TmuxPID is the pane's first process; ClaudeStart is the start read at the write. Only internal/tracking writes these fields |
| the process of an adopted agent | Outside, ClaudePID, ClaudeStart, TmuxSession, TmuxPane, TmuxPID | the same fields, for an agent Arbor did not start |
| list key | ClaudeID, LiveKey | claude:<list id>, or tmux:<name> between a start and the first listing |
| conversation | ResumeID, PrevResumeIDs | |
| lifecycle | Paused, StoppedByRestart, EndedByYou, Status killed or folded, Kept | |
| what it was started with | AgentModel, SkipPermissions, AgentRole, AgentEffort, AgentPermission, AgentFlags, WorktreePath, ClaudeCwd | |
| name | Title, WorktreeBranch (arbor/<name>), ClaudeName | |

### About this run (memory only, per Arbor window)

| Fact | Kept by |
|---|---|
| start journal: this window's starts, with the pane and its first process | (server, pane) |
| recognised agents (the marks check) | list id |
| seen alive, and on which tmux server | node id |
| miss counts | node id |
| ps answers | pid |
| the name table | tmux name |

## The rule

**A record stands for one process. A listed process is that record's process when it has the record's pid and start time, or when it runs in the record's pane on the same tmux server (under the pane's first process, for a wrapped agent). Nothing else binds a process to a record: not the conversation id, the list id, the tmux session name or a start record by name.**

Every question below is answered from that rule and the facts above, in the order each table gives, first match wins. "Unknown" is a third answer: it neither binds nor counts as missing.

### Records are whole when written

A record gets its process identity at the moment Arbor writes it. Arbor reads the start time of the pane's process (and, for a direct start, of claude) from ps right after tmux answers, and stores the tmux server id and the time of the write. When ps fails or the process is already gone, the read is retried a few times within about a second. If it still fails the record is written marked "identity unknown". Such a record binds only by row 6b below, and no stop key (w, d, :restart, :close, p, u) acts on it until a later poll has read its identity: the key says "Arbor can't tell yet which process this is". The same refusal applies to a listed row whose binding is Unknown.

A record holds two clearly named things: the pane (server, session, pane id, the pane process's pid and start) and the agent process (claude pid and start, learned at the start for a direct start and on the first binding for a wrapped one). An adopted record uses the same fields. A record saved by an earlier build, with no start time and no server id, is "legacy" and binds only by row 6a.

### Is this listing that record's process?

| # | Record | Listing | Verdict |
|---|---|---|---|
| 1 | has no live claim (paused, stopped by a restart, ended, folded, ended by you) | any | No |
| 2 | Arbor is stopping or starting it right now (see [Arbor's own actions](#arbors-own-actions)) | the process Arbor is replacing | No, and the listing is "replaced": its row is the record's, and keys on it go to the record. It is hidden only behind a paused or stopped record's row; after a start it stays listed until the next poll |
| 3 | live | the record's claude pid, start equal (card, else ps) | Yes, in any session, any window, after any rename or /clear |
| 4 | live | the record's claude pid, start different | No (pid reused), unless it is in the record's pane and conversation: then row 5b decides |
| 5 | live, its claude not learned yet (just started) | the record's pane on the same tmux server, and either (a plain start) the pane's recorded first process with its recorded start, or (a start into a shell) a claude below that process that started no earlier than a second before the write and within the launch window (60 s) after it | Yes (the first listing after a start). The record learns the claude pid and start, and from then on only row 3 binds it |
| 5b | live, its claude known and gone (ps) | a claude with a known start in the record's pane on the same tmux server, in the record's conversation (or one this run saw it go on to) | Yes: a script or the user started the agent again in its own pane. The record learns the new claude. A claude in that pane in another conversation is not the agent |
| 6a | live, a legacy record | the record's pid, pane and session, its conversation (or one it went on to by /clear that this run saw), and no tmux server change seen by this run since the record was loaded | Yes, and the record takes the start and server now (Unknown while the listing's start can't be read) |
| 6b | live, written "identity unknown" | the pane process's pid, pane, session and server, and (when the record has one) its conversation; never a child under a wrapper | Yes, and the record takes the start now (Unknown while the start can't be read) |
| 7 | live | the start a row needs can't be read (no card, and ps gave no clean answer or says the pid is gone), or ps can't say whether the record's own claude still runs (5b) | Unknown |
| 8 | live | anything else | No |

Details of the rows:

- Row 5 binds by pane only once per start, and only the claude Arbor launched. If no claude shows up in the pane within the launch window (the wrapper's claude exited before the first poll, say), the record never binds by pane: a claude the user later starts from that still-open shell is not Arbor's, and the record goes through the misses. For a plain start claude is the pane's first process and only that process binds; only a start into a shell (a leftover wrapper reused) binds a claude below the shell. The record keeps which (RecordFacts.Direct). Until row 5 has bound and the claude's start is recorded, no stop key acts on the record.
- Row 6a never adopts on pane and pid alone. After a tmux restart that reuses the session name and pane id, and a pid reused by another claude, the conversation differs or this run saw the server change, so the legacy record goes to the misses and the end table decides its fate.
- Once the record knows its claude, the pane alone never carries it to another process. A shell or wrapper that outlives the agent's claude and later starts a claude in another conversation is not the agent. The same pane and the same conversation is the agent started again, by row 5b.
- No row takes a process without its start time: a row that would bind one answers Unknown until the start can be read.

The other direction (which record does this listing belong to) is the same table read across every record of every project, in the Index. Normally one record says Yes. More than one can, when two records hold the same process or pane: a record filed in the wrong project by an old build, or a write two windows raced. The Index counts the Yes answers for every listing before anything acts on them:

- One Yes: bound.
- One record that said Yes for several listings (two claudes below one shell within the launch window) is a conflict too: none of them is bound, the record counts no miss and no key acts on it, until one of the claudes ends (then the other binds by row 5) or the record learns its claude another way.
- Several records for one listing: a conflict. None of the records is bound, followed or missed this poll, and every key on the row refuses with "two records claim this agent". ResolveConflict settles it in a fixed order: the record in the project the origin table names; else the one whose process was written last. The others become ended lines (a kept record keeps its launch facts for a later R or w). A record in a project another window holds waits for that lock, and the conflict stays until then.

A tie is never broken by node id or by the order of the list.

A node that records no process at all (a mirror of a listed session, which is no record of Arbor's, or an agent whose process was never written) can't be bound by this table. It is matched by its list key, but only by a listing that no record with a process binds or claims, and two such nodes of one key bind neither (Index.Build).

### Did Arbor start it?

| # | Fact | Answer |
|---|---|---|
| 1 | Arbor's own child (a throwaway summary run), a claude under another listed claude, the process in Arbor's own pane, or a listing from a remote source (another computer's row) | not an agent: no row |
| 2 | bound to a record that is not outside | Arbor's |
| 3 | an unused entry of this window's start journal for its (server, pane), and it is either the pane's recorded first process with its start (a plain start) or a claude below that process that started within the launch window after the entry (a start into a shell); the entry is used once | Arbor's: write the record now (it binds by row 5) |
| 4 | its marks prove it: the home session's @arbor-project names a known project, or its prompt file lies in <home>/projects/<id>/prompts of a known project; its argv has only flags Arbor passes (plus that session's @arbor-flags); exactly one prompt file, the one composed for its home session's name; it is the only live interactive process in its conversation | Arbor's: write the record in that project (a held project: when its lock frees) |
| 5 | bound to an outside record | not Arbor's (adopted) |
| 6 | in a pane of Arbor's tmux server | not Arbor's: adopt it (outside record) |
| 7 | not in tmux, or in a pane of another tmux server | not Arbor's: "terminal" row, no actions |

Row 3 means a hand copy in another pane of the agent's session is never "started here": it is not in the journal's pane. Row 4 never reads busy or idle: identity does not depend on what the agent is doing. Being busy matters only for a stop or a fork, which keep their own checks (OutsideStopRefusal, OutsideForkRefusal).

### Which project?

| # | Fact | Project |
|---|---|---|
| 1 | bound to a record (an adopted agent too) | the project whose tree holds the record. A saved record's project never changes on its own; records in two projects bound to one process are repaired (see the case "misfiled record") |
| 2 | unbound, Arbor's by the journal | the journal entry's project |
| 3 | unbound, Arbor's by marks | the session mark's project, else the prompt file's |
| 4 | not Arbor's | the user's m filing for its home session, else its folder (a linked worktree counts as its repository) |

For an agent Arbor did not start, m decides its project (row 4). For one Arbor started, m changes only where its row is drawn (the Agents view's filing), never ProjectOf's answer, and never moves its record to another tree.

### Which name does its row show?

| # | Fact | Name |
|---|---|---|
| 1 | the user named the conversation (/rename, or a --name the user typed; not the --name Arbor passes) | that name |
| 2 | bound to a record | the record's own name: its Arbor name, the one it passes as --name, which is its tmux session's. A session tmux gave name-2 because its own name was taken reads its arbor/ branch name or title when that is the plain name |
| 3 | Arbor's by the journal or by marks, no record yet | the name Arbor started it under: the name the start asked for (journal), or the name its prompt was composed for (marks) |
| 4 | the only listed process in its home session | the home session's name |
| 5 | otherwise | Claude's own name for the conversation |

A name is never the session the pane sits in while shown beside an Arbor window: rows 3 and 4 use the home session, which comes from the origin marks in every window. An agent the user started by hand with --name keeps that name once Arbor takes it over (tracking.OwnerName reads it from the command line; every later start passes it as --name instead of the tmux session's name).

### When does a record end?

| # | Fact this poll | Fate |
|---|---|---|
| 1 | a listing binds to it (in any project's list) | Running: misses reset |
| 2 | no live claim (paused, stopped by a restart, ended by you, folded) | Unchanged |
| 3 | Arbor is stopping or starting it (an event in flight) | Unchanged |
| 4 | a binding to it was Unknown | Wait: no miss counted |
| 5 | not bound, but ps says its process (pid and start) still runs | Wait: the list lags, or the agent sits on a startup question |
| 5' | not bound, fewer misses than the limit | Missing: one more miss |
| 6 | ps can't tell whether its process runs | Wait: the miss is counted, nothing is decided |
| 7 | not bound for the limit's number of polls in a row, process gone, seen alive by this run on the same tmux server | Ended: a kept record stays as an ended line; a mirror goes |
| 8 | as 7, but the server changed since it was seen, or this run never saw it alive, and it has a conversation to resume | StoppedByRestart: R offers it |
| 9 | as 8, but with nothing to resume | Ended |

"Not bound" is what counts, never "no listing under its key": a hand copy of a dead agent's conversation can't keep the record running, and a listing in another project's list counts as bound. A poll whose ps gave no clean answer still counts a miss; only the deciding poll needs a clean answer, so a record is never ended on a guess. A record that Arbor wrote after the poll began counts no miss for that poll. A legacy record on a live pid that no listing binds waits at most legacyWaitPolls polls (20), then counts as gone, so R can offer it.

### Arbor's own actions

Every start, pause, w resume, :restart, :close, R and delete changes a record's process from inside Arbor. Each reports to tracking at once, so rows, keys and targets never point at a process that is gone for the few seconds until the next poll:

- A stop notes the process it ends (Stopped for a pause, Replacing for a stop that a start follows) when the stop is sent.
- A start writes the record's new pane and process (WriteProcess) when tmux answers, with the start time read from ps right away.

From that moment the old (pid, start) is "replaced": its row is the record's (never outside, the record's jump letter) and any key pressed on it goes to the record; the record's targets (r, A, Enter) use the new pane. The old process is noted on the record in memory only (tree.Node ReplacedPID and ReplacedStart, never saved). The record's fate waits while a listing still shows it (Index.Replacing). A process Arbor stopped on purpose for a pause is hidden behind the record's paused row (Index.Stopped) while it is provably that process.

### Names a record keeps

A record that may come back (paused, or stopped by a restart) keeps its tmux name: no new agent may start under it, in any project. The name table is tracking's (HoldsName, NameBook, FreeName, Names, SavedNames). Every start checks it: c in the folder and in a worktree, b, lead and specialist starts, and every start again (R, :close, :restart, w, an adopted agent's restart). A new agent takes no name a record keeps; a start again takes its own name, or name-N when a second record holds it too. A script relaunch revives its ended record only while no other record holds its name.

### Jump letters

An agent's jump letter is kept by its record for its whole life, from its start until the record ends (killed, folded, deleted), whether a row shows it or not, and no other identity ever takes it over. A row is the record's for its letter when the rule binds its process to the record (also the old process a :close, :restart, w or R just replaced, still listed until the next poll), or when this window's own start of that very process was written on the record. Nothing ties a row to a record by its tmux session name. A listing the rule can't tie to a record yet, in a session a record holds, waits ten seconds before it gets a letter of its own, and never the record's. Letters are kept in one file in the Arbor home (labels.json), read, merged and written under its lock, so an agent has the same letter in every window.

## The package

internal/tracking imports tree, claudecode and tmuxdesk; nothing in agentops, agentsview or app is imported by it. It owns every write of a record's process fields.

- Facts (facts.go): Proc (pid and start), Pane, Source (Local for this computer, a machine name for a remote row), Sighting, RecordFacts, PS (the poll's ps read).
- The tables, pure (binds.go, origin.go, names.go, fate.go): Binds, OriginOf, ProjectOf, NameOf, FateOf. Each returns the row of the table that decided.
- The index (index.go): Build applies Binds across every record of every project and every local listing at once. Its queries include Record, Bound, ReplacedBy, Stopped, Held, Sighting, Unknown, Undecided, Conflict, Learned, Listed and Verdict. ResolveConflict settles a conflict. A remote source never resolves to a local record.
- The sync (reconcile.go): Reconcile takes the Index and one project's records and listings and answers, for each listing, follow (the record the Index binds it to), make (no record of any project claims it) or skip (its record is in another project, a conflict, a process an action of Arbor's just replaced, or a listing some record's binding to was Unknown); and for every record no listing follows, its fate from the fate table. agentops SyncClaudeNodes applies the answers to the tree (rekeys, new nodes, state, ends) and writes what the rule learned. Misses are counted by record.
- Writing a record's process (record.go): WriteProcess, ClearProcess, Learn, LearnStart, Adopt, Unadopt, Stopped, Replacing, ForgetReplaced, Probe, Holding, CopyRecord; IdentityUnknown and FactsOf read a node. The start journal is the Agents view's: this window's start memory keyed by (server, pane), with what a start needs (skip, model, role, effort, permission, flags, project, and the trust and startup probes). Its "starting" and "trust folder" rows read the journal entries the index has not bound yet.
- The name table (names.go): HoldsName, NameBook, FreeName, Names, SavedNames, OwnerName.

The Index is built once per message (a poll or a save). The app's tests run with a ps stand-in installed once in TestMain, and with records that match their listings, as Arbor writes them.

### Where it is used

Callers ask the Index; none matches a process by key, pane or name on its own.

- Reading a record for a row: app claudeNodeIn and oneNodeFor; ClaudeNodeFor and ClaudeNodeIn in app, agentsview and agentops; agentsview ListedProcess; the app's syncAll and syncOthers build the Index and run SyncClaudeNodes per project, the open one and the others alike.
- Targets of keys: the answer keys (r and A), Enter, delete and pause in agentsview and agentops (startPause checks the side source).
- Writes of a record's process, all through tracking: R (restore), w (resume) and pause, :restart and p, :close, delete, a new agent's start record, and an adopted agent's takeover (followOutside).
- Restart and resume checks: agentops restartItemFor and otherCopyWhy build the outside probe from the row's pid.
- Recognition: agentsview recogniseOne and recogniseOwn read the marks and hand them to OriginOf; origin.go asks OriginOf, ProjectOf and NameOf for every listed agent.
- A record bound to a process whose marks or this window's start name another project moves there whole, under both projects' locks, with a log line (app repairMisfiled).

## Guarantees

These hold after every poll and every action. The matrix, sequence and scenario tests assert them as invariants, not as hand-written expectations.

1. One live process is bound to at most one live record across all projects, and one record binds at most one process. Two records of one process (misfiled, two windows) end in the conflict state and then in one record, never two bound ones.
2. A record binds only by rows 3, 5, 5b or 6 of the rule.
3. No node of another process ever records the agent's pane and pid.
4. Name, conversation and session changes never change a binding.
5. A record bound this poll never ends. One unbound for the limit's number of polls with its process gone ends, or is stopped by a restart exactly when the server changed or it was never seen alive.
6. Nodes never pile up: at most the records that exist plus one per unrecorded process.
7. A key on any row targets the process that row stands for, or refuses.

## How it is tested

- A matrix (binds_test.go and agentops process_matrix_test.go): a pure table over Binds and OriginOf covers every combination of record state, process, pid, start time, pane, tmux server, session the pane is in now (its own, shown beside this window, shown beside a second Arbor window in the same session, shown beside another session, renamed, NAME-N), wrapper, other copies of the conversation, conversation, project, origin of an unrecorded process, machine and the launch window. A slice of it runs end to end through the Index and Reconcile with fakes, so the flags (Outside, StartedHere) come from the real code.
- A sequence test (sequence_test.go, TestTheIndexThroughRandomSequences): a seeded random walk over a small model of the world (start, pause, w, :restart, :close, R, quit and reopen Arbor, a hand copy opens or quits, show beside window A or B, tmux kill-server, pid reuse, /clear, a second project) runs a few thousand steps per seed on fakes, checks the guarantees after every step, and prints the step list on failure.
- Mutants (mutants_test.go): one small change per condition of every table, of the name table, Held, Stopped and IdentityUnknown. With ARBOR_TRACKING_MUTANTS=1 the package's tests run once per mutant (go test -overlay), and any mutant that every test lets through fails the run, so each condition has a test that pins it.
- A guard (guard_test.go): it type-checks every package of the module (this system's build with the scenario hooks, and another system's) and fails for any write of a process field (TmuxSession, TmuxPane, TmuxPID, ClaudePID, AgentPID, AgentStart, PaneStart, ProcServer, ProcAt, ProcUnknown, ClaudeStart, Replaced*) outside internal/tracking, any tree.Node literal with no field names, and any whole node written at once. internal/tree is left out: it defines the node and reads and writes it whole from the session file.
- Scenarios (internal/scenario, the real Arbor in a private tmux with the stand-in claude): one for each named case below that shows on screen, and for the five situations in the next section. Three cases are unit tests instead: "misfiled record" (internal/app), "record without a start time" (internal/agentops) and "close beside a second window" (internal/tmuxdesk).

## Changing it

- A new condition in a table is a new row (or a change to a row) in the doc comment of its function in internal/tracking and on this page, a case in the matrix, and a mutant in mutants_test.go that the case kills. Run ARBOR_TRACKING_MUTANTS=1 go test ./internal/tracking -run TestEveryMutantIsCaught.
- Write a record's process only through the functions in record.go. The guard test fails the build of any other write.
- Never match an agent by key, session name, pane or conversation outside the Index. If a caller needs an answer the Index does not give, add it to the Index.
- A bug in tracking gets a failing test first, in the matrix or the sequence test when it is a question of the rule, and a scenario when it was hit by hand. See [development.md](development.md) for the guidelines for changes, including how to say what a change does in the five situations.

## How it behaves in the five situations

- **Remote machines.** Remote rows carry their machine as the source of their key; the Index holds local listings only, so a remote row never resolves to a local record, whatever its id.
- **After a restart and R.** The tmux server id changes, so no pane comparison crosses the restart. Records whose process is gone become "stopped by a restart" by fate row 8; R starts them again, each start writes a full process identity, so the first poll binds by pid and start.
- **Two Arbor windows.** Both build an Index from the same facts and the same saved records. A window that did not start an agent has no journal entry for it, but the record it reads from disk already holds the process (written at the start), and the origin marks give both windows the same home session. Held projects are read from disk (refreshOther).
- **The agent shown beside Arbor.** Pane id and pid don't change when a pane is joined, so binding is untouched; the home session comes from this window's sidebar or another window's marks.
- **An agent of another project.** The Index spans every listed project, so "bound" and "one record per process" are decided across projects in one place.
- **Quit and reopen Arbor.** The journal is empty, so Arbor's agents are known by their saved records (rule rows 3 and 5) or by their marks (origin row 4); nothing is keyed by memory of this run except the starting rows.

## Matched by something other than the process, on purpose

- A Codex agent and a crew worker follow their row key (the rule binds Claude processes only).
- A node made for a start's "tmux:<name>" row before Claude Code listed it, with no process on it, is taken by the listing of that session (it had none to bind by); so is a record of an earlier build known by that name whose recorded process ps proved gone, and any node known by that name when the listing has no pid.
- An ended node of no process (a mirror, a kept link) comes back when its row key is listed again. A record the user ended or deleted is never brought back by its row key.
- Two adopted records of one process (no origin, no write time to settle it): the one listing under the listing's own id keeps it; the other ends with no resume id. If neither does, both wait.
- An adopted record whose conversation a new process now lists under its key (claude --continue in its pane) ends at once. An adopted record counts as running only while its own project's list shows it.
- The start journal (agentsview Started) is keyed by tmux name because it also feeds the "starting" and "trust folder" rows of an agent Claude Code has not listed yet; every read of it for a listing goes through the journal rule (by pane and process). A start record stands for one start only: the very process Arbor started, or a claude below it in the pane it still runs, within the launch window. A claude the user starts later in a pane kept after the agent's claude ended is not Arbor's start, so it is adopted as outside and never revives the ended record.
- StartedAgainNode, justStarted, startedAndPaused and the tmux:<name> keys cover another window's start (its listing is the old, ended process, and that window never noted it as replaced). The Index's replaced process (row 2) covers the window that made the start.

## Named cases the design guards

Each case is pinned by a test; the comments in the code and the tests name the case in quotes.

1. **"shown beside a second window".** An agent shown beside a second Arbor window in the same tmux session used to leave a ghost "asks" row and a row named after the session in the first window. The home session now comes from the shown-pane marks in every window (askTmux reads them whenever any pane carries one), and the "starting" row comes from an unbound journal entry by pane.
2. **"hand copy of a paused agent".** w on a hand copy's row must answer as the hand copy, not the paused agent that keeps the same list key. A paused record binds nothing (row 1), so the key lookup that confused them is gone. Guard: TestWOnAHandCopyOfAPausedAgentIsTheHandCopys.
3. **"close right after restart".** After :restart of an adopted agent the record is Arbor's, but the list still carries the old listing until the next poll; the restart probe built from that row's pid found no card. The old process is "replaced" the moment the stop is sent, and its row goes to the record.
4. **"reply right after close".** r right after :close went to the pane the close had just ended. Targets come from the record's process, updated when the new process is written.
5. **"name kept by a restart row".** A new agent must not take the tmux name of an agent on a restart row (two rows would share a tmux session and every lookup by session name would mix them). The name table is checked by every start; nothing is looked up by name any more.
6. **"busy agent not recognised".** An agent busy with a background task got no record from recognition by marks, stayed outside, and :close, w and R refused it. Recognition now ignores busy or idle and counts only terminal processes in a conversation; a script that starts an agent again after its tmux session was killed is Arbor's own again (the record that ended in that conversation under that tmux name comes back, with its worktree, branch and launch facts: endedRecordOf).
7. **"misfiled record".** A record an older build filed in the wrong project stayed there for good. It now moves to the right project under both locks (repairMisfiled).
8. **"record without a start time".** A restored agent that never listed kept an empty start, so a reused pid could not be told from it and a bare pid could bind. A record keeps the start it read at the write.
9. **"close beside a second window".** :close in the first of two windows of one session said the agent waits on a startup question, because of the ghost row of case 1. tmuxdesk StopStarted refuses to put back only a pane in this Arbor's own tmux window (inOwnWindow), not one in its whole session.
10. **"pause right after close".** w right after :close said Arbor had no record of the agent until the next poll, the same family as cases 3 and 4. Guard: TestPauseRightAfterClose.

## Design choices

- Row keys stay as they are (claude:<list id>, node:...) and resolve through the Index. Keying rows by identity (record id, or pid and start for unrecorded processes) would remove the last place a key can point at the wrong process, but it touches cursor following, jump letters, notes and filings.
- A misfiled record is moved (two session files written under both locks), not ended and rewritten, so its launch facts (model, skip, role, flags) survive.
- Reconcile decides and the caller (agentops SyncClaudeNodes) applies: the tree is changed in one place, which also logs and saves. The process fields are written only by tracking (see the guard above).
- tree.Node keeps its field layout and saved format.
