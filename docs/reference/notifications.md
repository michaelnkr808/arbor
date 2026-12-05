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
- a Codex agent in tmux starts asking you to approve a command ("<agent> needs
  you"), or goes from working to idle ("<agent> finished": its answer is on
  screen), or its session disappears after being seen. Codex has no "done"
  state, so idle after working is the nearest thing; a long pause between two
  steps could in rare cases look like a finish;
- a working agent in tmux goes quiet (see Quiet agents in [Agents](agents.md):
  "<agent> has been quiet for 20 min");
- a worker from a Claude Code lead starts waiting for your approval
  ("Worker <title> is waiting for you").

The text holds names only, never the reason an agent waits or anything it
printed, and nothing is written to the daily log for a notification. There is
no event during the first 10 seconds after Arbor starts (agents that were
already waiting stay quiet), none on the first successful refresh, and none
for the agent whose tmux session Arbor itself runs in.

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
turns off only the quiet notices. Both switches are also on Settings, Notifications. (An old `"handoff_notices"` key is ignored and kept when Arbor saves the file.) Arbor re-reads the file each time it is about to notify, so no
restart is needed.

