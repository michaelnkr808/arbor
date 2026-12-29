# Notifications

When Arbor rings the bell or posts a desktop notification, what the text holds, and how to mute or turn it off.

If you are in another workspace you won't see a row turn to
"needs you", so Arbor taps you on the shoulder: it rings the terminal bell
(one beep per event) and posts a desktop notification titled "Arbor". On macOS that goes through the
system `osascript` program; on Linux through `notify-send` (the `libnotify-bin`
package on Debian and Ubuntu). Neither is run through a shell: the text is
passed as plain arguments, a call is stopped after a few seconds, and the
program starts without any API key variable. When the program is not
installed, only the bell rings. An event is one of:
- an agent starts needing you ("<agent> needs you");
- an agent in a tmux session finishes, stops, or disappears after being seen
  ("<agent> finished");
- an agent in a tmux session ends with an error ("<agent> failed"); it is
  not also reported as finished when it stops or disappears afterwards. An
  OpenCode agent whose turn ends in an error says "<agent> failed" too, in
  place of "finished". Where its screen decides, that takes both the screen (an "Error: ..." above its
  prompt, the free limit notice, or a paid usage limit or out of credits notice)
  and OpenCode's own database recording the failure for the agent's session;
  where Arbor can't tell which session is the agent's, it says "finished". Arbor doesn't read a failed turn on Codex, Grok Build,
  Antigravity or Muse Code yet, so theirs says "finished";
- a Codex agent in tmux starts asking you to approve a command, whether you
  trust its folder, what to do about an update, or to sign in ("<agent> needs you"), or goes from working to idle ("<agent> finished": its answer is on
  screen), or its session disappears after being seen. Codex has no "done"
  state, so idle after working is the nearest thing; a long pause between two
  steps could in rare cases look like a finish;
- an OpenCode agent in tmux starts asking for a permission or an answer
  ("<agent> needs you"), goes from working to idle and is still idle at the
  next poll ("<agent> finished"; the second look keeps a short pause between
  two steps from counting), or its session disappears after being seen
  ("<agent> finished"). An OpenCode agent Arbor started tells Arbor itself
  when it works, asks, was answered, finished or failed (see
  [Safety](safety.md)): that is taken as soon as it is said, without the
  second look. A turn so short that no look saw the agent work is told of too,
  once, as "finished" or "failed", but not one that ended before Arbor first
  saw the agent, one you stopped, a helper session's, or one followed by a
  question before the next look (then only "needs you"). A failure less than a
  second old waits for the next look, in case OpenCode opens its free limit box:
  then Arbor says "needs you" instead. When Arbor can't use the report for a
  while (it can't tell which session the pane shows, say), such a turn is still
  told of if it ended less than 2 minutes before Arbor can again. While a helper session of its own still works, the agent is
  working too, and once the helper is done the second look is back.
  A helper counts for at most 30 minutes from the start of its turn or your
  last answer to it, whichever is later, in case its end is never reported; a
  question it asks counts until it is closed.
  A shell command you run yourself with `!` changes nothing here.
  Its screen decides, as below, for an agent you started yourself or an
  earlier Arbor started, or started while your environment sets both
  `OPENCODE_CONFIG` and `OPENCODE_CONFIG_CONTENT`, before the first such line, once the OpenCode that
  wrote it is gone, for a line about another session than the one in the pane,
  for OpenCode's free limit box, and always before Arbor types anything.
  A screen Arbor can't read for up to three polls in a
  row keeps what it showed before, so a question that comes back after such
  a gap is not announced again, while one answered (working or idle seen in
  between) and then asked anew is. Arbor reads the session the pane shows:
  if you switch OpenCode to another session in that pane while the first one
  works, Arbor can say "finished" for the first one and misses a question
  from the hidden session until you switch back; when the first one really
  finished in the last 2 minutes, it says so again then. After a shell command is
  moved to the background inside OpenCode (ctrl+b) the session is idle, so
  Arbor says "finished" while that shell still runs, and may say it again
  when the shell ends and OpenCode wakes the session. A screen Arbor can't
  read for more than three polls in a row can lose a finish: Arbor then says
  nothing rather than guess;
- an Antigravity agent in tmux starts asking a permission question ("Run this
  command?") or the folder-trust question ("<agent> needs you"), goes from
  working to idle and is still idle at the next poll ("<agent> finished"), or
  its session disappears after being seen. It is read from its screen the same
  way as OpenCode's. Arbor never types the
  answer: on a question the inbox offers Tab and Enter, not r or A, and you
  answer in its pane; on one that finished, r replies as it does to a Codex
  agent;
- a Grok Build agent in tmux starts asking its folder-trust question or for your
  permission to run something ("<agent> needs you"), goes from working to idle and is still idle at the next poll
  ("<agent> finished"), or its session disappears after being seen, read from
  its screen the same way as Antigravity's. Its request for permission you can answer from
  the list or the inbox with A and a number; the folder-trust question you answer in its pane;
- a working agent in tmux goes quiet (see Quiet agents in [Agents](agents.md):
  "<agent> has been quiet for 20 min");
- a worker from a Claude Code lead starts waiting for your approval
  ("Worker <title> is waiting for you").

An agent that Arbor stops and starts again (`:restart`, `w`, `R`, `:close`, a
project's close, a change of its permission mode) did not finish, so Arbor says
nothing about the stop or the start, for any program. Neither do the turns Arbor
asks for itself: the wrap-up of a `:close`, and the first message Arbor gives an
agent it starts again. When the agent had finished a turn just before and Arbor
had not said so yet, it says so once. The line Codex shows while it starts its
MCP servers is not work, so it is never followed by "finished". When the tmux
server dies, the agents in it did not finish either, so Arbor says nothing about
them; when an agent's session was the only one in that server, Arbor can't tell
the server's end from the agent's and says "finished". A first message counts the
same in every Arbor window that was open by then.

The text holds names only, never the reason an agent waits or anything it
printed, and nothing is written to the daily log for a notification. There is
no event during the first 10 seconds after Arbor starts, and none
for the agent whose tmux session Arbor itself runs in.

An agent of any program that asks something different right after you answered says
"<agent> needs you" again, once two looks in a row read that new question on its tmux
screen. There is no second alert where Arbor can't read the question whole (an agent outside tmux, a pane too small for
it), for the first question it can read when it has read none since the agent began to wait, when an agent asks the same thing twice in a row, or when the new question
is the one before it with lines added or left out (`git add .`, then `git add .` and `git commit`). On Claude Code there is
none either for a question it already asked during the same wait (A, then B, then A), nor for a second plan right behind a plan,
or a second tick-box list right behind one with the same tab names.

An agent of any program that is already waiting for an answer when Arbor first
sees it says "<agent> needs you" too, once: when Arbor's next look finds it
still waiting (a question that goes by itself while a program starts is not
told), and never in those first 10 seconds. Arbor remembers which waits it
has told you of (`alerted.json` in its home folder), so closing and opening
Arbor does not tell you of the same one again; once Arbor sees the agent work or
rest, its next wait is a new one. What happens while Arbor is closed it can't
see: if you answer the agent in its own pane and it asks something new before
you open Arbor again, that looks like the same wait, so there is no alert for it
(the list, Home and the inbox still show that it needs you). Several agents found
waiting at the same look share one alert, "3 agents need you: ada, bo, cy" (past
three, the first two names and how many more). This is the bell and the desktop notification only:
[event hooks](hooks.md) still run for changes Arbor sees happen.

`:mute` in the [Agents view](agents.md) mutes the selected agent (the status line says "Muted
<name>"); `:mute` again unmutes it ("Unmuted <name>"). Mutes are by name, so a
tmux agent stays muted across restarts.

Both the mutes and the on/off switch live in `notify.json` in the Arbor home
folder:

```json
{ "enabled": true, "quiet_notices": true, "muted": ["arbor-live-one"] }
```

To turn notifications off completely, set `"enabled": false` in that file
(a missing file or a missing `enabled` means on); `"quiet_notices": false`
turns off only the quiet notices. Both switches are also on Settings, Alerts, under Notifications. To run a program of your own on these events (a status bar, a phone push), see [Event hooks](hooks.md). (An old `"handoff_notices"` key is ignored and kept when Arbor saves the file.) Arbor re-reads the file each time it is about to notify, so no
restart is needed.

