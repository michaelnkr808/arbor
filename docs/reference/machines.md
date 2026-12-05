# Other machines

Arbor on your laptop can show the agents running on another computer you own (a desktop, a Mac studio) at the end of its list, under that computer's name, and `Enter` opens one of them in the right pane as if it ran here. The laptop reaches the other computer with ssh and reads what that computer's own Arbor sees there.

The steps below call the other computer studio. Use any short name you like (lower-case letters, digits and dashes).

## On the other computer

1. Install `arbor`, `tmux` and `claude` there, the same way as on the laptop (see the [README](../../README.md#install)). Use the same version of Arbor on both.
2. Turn on SSH so the laptop can log in.
   - macOS: System Settings, General, Sharing, turn on Remote Login.
   - Linux: install and start the ssh server (`sshd`; on Debian or Ubuntu, `sudo apt install openssh-server`).
3. Run your agents there as you always do (in Arbor's desk, or in tmux).

## On the laptop

1. In a terminal, run `ssh DEST` once by hand. DEST is what you would type after `ssh`: `studio.local`, `me@studio.local`, or a name from your `~/.ssh/config`. Answer the host-key question with yes. Login must work with a key, not a password (for example `ssh-copy-id DEST`), because Arbor's background connection never types one. Then `exit`.
2. In Arbor, press `:` and type `machine add studio DEST`, then `Enter`. If arbor is not in one of the usual places on studio, add its full path: `machine add studio DEST /path/to/arbor`.
3. A heading `studio` appears at the end of the list with how many agents it has and how many need you. Under it is studio's own list, as its Arbor draws it: its projects, its agents and their states. A row from studio is faint while studio is not connected.
4. Move onto one of studio's agents and press `Enter`. Its terminal opens in the right pane and your typing goes to it. Your tmux pane key takes you back to the list, the same as for an agent on the laptop. Studio's tmux status line is not drawn there (the laptop's own stays at the bottom): while the laptop looks, the agent's tmux session on studio has its status line off, and it comes back as it was when the last viewer closes. Someone sitting at studio keeps theirs: while a tmux client at studio is on that same session (attached there, or switched to it), its status line is as it was, and the laptop sees studio's bar under the agent meanwhile. Studio's running Arbor sees them come and go and shows or hides the bar within a few seconds, so a laptop that sleeps or loses power with the agent open (studio only notices once its ssh server gives up on the connection, which can take hours unless studio's sshd sets `ClientAliveInterval`) no longer takes the bar away from them. When no Arbor runs on studio, only the laptop opening an agent decides: someone already on the session keeps the bar until the last viewer closes, and someone who comes later sees none until then (or until a laptop opens an agent there again). See [Safety](safety.md) for exactly what that sets on studio. If studio's own Arbor is showing that agent beside itself right then, it puts it back where it came from first, as `Esc` would there, so the laptop shows only the agent (studio's Arbor says "Put … back where it came from (another computer opened it)" in its bottom line). If studio's Arbor has a reply box, a prompt or its Settings open at that moment, it leaves the agent where it is (so nothing half-typed is lost), and the right pane shows studio's whole Arbor window, its list and the agent, after a line saying that someone at studio is in the middle of typing something. The same happens, with a line saying so, when studio's Arbor does not answer within a few seconds (it was started with another `--config-dir`, say). Either way the row keeps the agent's own name in the laptop's list while it sits beside studio's Arbor.
5. Press `Esc` (or `Enter` on the same row again) to close it. `Enter` on another agent, on the laptop or on studio, swaps it in.

   Each of studio's agents that `Enter` can open also has a label in front of its row, from the same letters as the laptop's own agents (so no two agents anywhere share one, and past fourteen they are two letters, see [Agents](agents.md)). Press it from any row to open that agent the same way `Enter` does, with the cursor moved onto its row. Pressing the label of the studio agent that is already open only moves your typing into it; it does not close it. Headings, notes, workers, the workers line, studio's own terminals and its Recent rows have no label. The label is kept while studio is not connected (its faint row keeps it; pressing it then says studio is not connected, as `Enter` does) and through `/clear` and `/resume` there. It is freed only when the agent has been missing from studio's fresh reports for about half a minute, or when you remove studio. Studio's own Arbor has its own letters for the same agents; the laptop does not use them.

   A lead's workers on studio are folded the way the laptop folds its own: one line under the lead, "3 workers · 1 needs you", closed until you open it with `Enter` or `Space` on it (or `za`, `zo`, `zc` on it, on the lead or on one of its workers, as for a lead on the laptop). Open, it shows the workers that are still going; the finished ones wait behind an "N finished" line of their own, which opens the same way. The folds are the laptop's own, kept while it runs, and studio's heading still counts its agents and who needs you as before. These lines only open and close: nothing on them reaches studio.
6. Move onto the heading `studio` and press `Enter`. Studio's own Arbor opens in the right pane: the laptop runs `arbor desk` there, which shows the desk already running on studio, whatever folder it was opened for, or starts one in your home folder when none runs. (If a tmux session called `arbor` on studio is not Arbor's, it is left alone and the view closes with a notice.) Use it for everything the laptop can't do for a remote agent yet (see below). `Esc` closes the view; the Arbor on studio keeps running. `Space` on the heading folds studio's rows.
7. `:machines` says how each saved computer is doing. `:machine remove studio` stops watching it; to change its address or path, remove it and add it again.

## When the heading says something is wrong

The heading says it in a few words, and the faint line under it says more.

- **connecting…** or **reconnecting…**: ssh is starting. Wait a few seconds.
- **can't reach**: ssh failed, and the line under the heading shows ssh's own last error. Check that studio is on and awake, that Remote Login (or sshd) is on, and that `ssh DEST` works by hand. Arbor tries again by itself, every few seconds at first and then once a minute. A connection that brings no line for half a minute ("the report said nothing", or "no report" after the first) is dropped and dialled again the same way.
- **ssh needs you**: ssh wanted a password or an answer about the host key. Run `ssh DEST` once in a terminal and set up key login (step 1 above).
- **not installed**: arbor was not found on studio. Install it there, or remove studio and add it again with the path of arbor at the end.
- **update Arbor**: the two computers run versions of Arbor that don't understand each other. Update Arbor on both to the same version.
- **no report for 30s** (or another time): the link is up but studio has said nothing lately, so the list shows the last rows it sent. Studio may be asleep or the network slow.

When an agent you opened from studio closes by itself, the list comes back to its usual width and a notice says why: "Lost the connection to studio. Enter opens it again." when the link dropped, or "That agent's pane is gone on studio." when the agent's pane ended over there.

## What is not there yet

- Answering with `A`, starting, pausing, folding and shipping a remote agent straight from the laptop. Open studio's own Arbor with `Enter` on its heading and do it there.
- Notifications for studio's agents.
- mosh.

## From another network

ssh has to reach studio. At home, `studio.local` usually works. From anywhere else you need something that connects the two computers, such as Tailscale; then use the name Tailscale gives studio as DEST.

## Things to know

- On studio, tmux and claude are often not on the short PATH an ssh command gets. Then Arbor there asks your login shell once for its PATH (`$SHELL -lc`, and `$SHELL -ilc` only if that was not enough). This runs your shell's startup files on studio, as opening a terminal there would.
- On a Mac, agents started from inside an SSH session (for example with `c` in studio's own Arbor opened from the laptop) may not find the Claude login in the keychain. Agents that are already running on studio are fine. If a new one asks you to log in, start it at studio itself.
- If studio's Arbor shows an agent beside itself while the laptop has it open, the laptop's right pane shows the note Arbor leaves in the agent's place ("Arbor is showing the agent that lives here beside itself"), and what you type there goes to that note, not to the agent. When studio's Arbor puts the agent back, the laptop shows it again. To take it back from the laptop, press `Esc` and then `Enter` on the same row: opening it asks studio's Arbor to put it back.
- What travels between the computers, and what Arbor does and does not do on each, is on the [Safety](safety.md#other-machines) page.
