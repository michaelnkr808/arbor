#!/bin/sh
# A fake "tmux" for tests. It never talks to a real tmux server.
# Every call appends one line to $FAKE_TMUX_LOG: the arguments joined by the
# character 0x1f (unit separator), so the tests can compare them exactly. A
# line break inside an argument (a reply of several lines) is written as the
# character 0x1e (record separator), so a call is still one line.
# Behaviour comes from environment variables:
#   FAKE_TMUX_SLEEP     sleep that many seconds first (to test timeouts)
#   FAKE_TMUX_ENVDUMP   write the NAMES of this call's environment to this file
#   FAKE_TMUX_SESSIONS  space separated session names that "exist" (has-session)
#   FAKE_TMUX_LIST      file printed by list-sessions
#   FAKE_TMUX_PANES     file printed by list-panes
#   FAKE_TMUX_SHOWN     file printed instead by list-panes when its format asks
#                       about the stand-in tag (@arbor-holder): the shown-pane
#                       read (ShownOrigins); without it that read prints nothing
#   FAKE_TMUX_KEYS      file printed by list-keys
#   FAKE_TMUX_PREFIX    printed by "show -gv prefix" (the tmux prefix key)
#   FAKE_TMUX_OWN       printed by display-message
#   FAKE_TMUX_INMODE    printed by display-message when its format asks about
#                       pane_in_mode (default 0: the pane is in no mode)
#   FAKE_TMUX_PANEINFO  printed by display-message when its format asks about
#                       pane_current_command (session, command, pane pid and
#                       start command, tab separated)
#   FAKE_TMUX_CAPTURE   file printed by capture-pane
#   FAKE_TMUX_CAPDIR    folder of per-target captures. For -t TARGET the file
#                       is named TARGET with every character that is not a
#                       letter or digit turned into "_". Call number N prints
#                       <name>.N, or the highest <name>.M with M below N, or
#                       <name> when there is no numbered file. This is how a
#                       test makes the screen change between two captures.
#   FAKE_TMUX_GONE      if set, display-message answers a "#{pane_id}" format
#                       with another pane's id (%999), like a gone target
#   FAKE_TMUX_NOSERVER  if set, has-session says "no server running" (exit 1)
#   FAKE_TMUX_FAIL      if set, new-session and switch-client print it to
#                       stderr and exit 1
#   FAKE_TMUX_FAIL_PASTE if set, set-buffer and load-buffer fail (exit 1)
#   FAKE_TMUX_SHOWS_PASTE if set, capture-pane shows a pasted text
#                       on Codex's input line ("›") until an
#                       Enter, one of over 1000 characters as Codex's own
#                       "[Pasted Content N chars]"
#   FAKE_TMUX_STDIN     load-buffer reads its standard input ("-") and writes
#                       it to this file (each call replaces it)
#   FAKE_TMUX_SLOW_LOAD load-buffer then sleeps that many seconds (a send
#                       cancelled while the buffer loads)
#   FAKE_TMUX_FAIL_ENTER if set, a send-keys whose last key is Enter is logged
#                       (delivered) and then fails (exit 1)
#   FAKE_TMUX_SLOW_ENTER a send-keys whose last key is Enter is logged and then
#                       sleeps that many seconds (an Enter call that times out)
#   an if-shell that guards a digit, a / command, Down, Up or Enter runs it: its
#                       send-keys is logged as a call of its own, as tmux runs it, and
#                       FAKE_TMUX_SLOW_ENTER and FAKE_TMUX_FAIL_ENTER apply to an Enter

# Arbor puts -u (UTF-8 output) in front of every call; it is not part of the
# command the tests look at.
if [ "$1" = "-u" ]; then shift; fi

if [ -n "$FAKE_TMUX_LOG" ]; then
  line=""
  sep=$(printf '\037')
  nl='
'
  for arg in "$@"; do
    case "$arg" in
      *"$nl"*) arg=$(printf '%s' "$arg" | tr '\n' '\036') ;; # one call stays one line
    esac
    if [ -z "$line" ]; then line="$arg"; else line="$line$sep$arg"; fi
  done
  printf '%s\n' "$line" >> "$FAKE_TMUX_LOG"
fi

if [ -n "$FAKE_TMUX_ENVDUMP" ]; then
  env | cut -d= -f1 > "$FAKE_TMUX_ENVDUMP"
fi

if [ -n "$FAKE_TMUX_SLEEP" ]; then
  # exec replaces this script with sleep, so killing the call kills the sleep
  # itself and leaves nothing holding the output pipes open.
  exec sleep "$FAKE_TMUX_SLEEP"
fi

show_screen() {
  if [ -z "$FAKE_TMUX_SHOWS_PASTE" ] || [ ! -f "$FAKE_TMUX_LOG.box" ]; then cat "$1"; return; fi
  n=$(LC_ALL=en_US.UTF-8 wc -m < "$FAKE_TMUX_LOG.box" | tr -d ' ')
  if [ "$n" -gt 1000 ]; then shown="[Pasted Content $n chars]"; else shown=$(cat "$FAKE_TMUX_LOG.box"); fi
  FAKE_SHOWN="$shown" awk '/^›/ && !/^› *[0-9]+\./ { print "› " ENVIRON["FAKE_SHOWN"]; next } { print }' "$1"
}

case "$1" in
  has-session)
    if [ -n "$FAKE_TMUX_NOSERVER" ]; then
      echo "no server running on /tmp/tmux-1/default" >&2
      exit 1
    fi
    # The target is the argument after -t, written "=name".
    target=""
    while [ $# -gt 0 ]; do
      if [ "$1" = "-t" ]; then target="$2"; fi
      shift
    done
    name="${target#=}"
    for s in $FAKE_TMUX_SESSIONS; do
      if [ "$s" = "$name" ]; then exit 0; fi
    done
    echo "can't find session: $name" >&2
    exit 1
    ;;
  list-sessions) cat "$FAKE_TMUX_LIST" ;;
  list-panes)
    case "$*" in
      *@arbor-holder*) if [ -n "$FAKE_TMUX_SHOWN" ]; then cat "$FAKE_TMUX_SHOWN"; fi ;;
      *) cat "$FAKE_TMUX_PANES" ;;
    esac
    ;;
  list-keys) [ -n "$FAKE_TMUX_KEYS" ] && cat "$FAKE_TMUX_KEYS" ;;
  show) [ -n "$FAKE_TMUX_PREFIX" ] && echo "$FAKE_TMUX_PREFIX" ;;
  capture-pane)
    if [ -n "$FAKE_TMUX_CAPDIR" ]; then
      target=""; prev=""
      for a in "$@"; do
        if [ "$prev" = "-t" ]; then target="$a"; fi
        prev="$a"
      done
      name="$FAKE_TMUX_CAPDIR/$(printf '%s' "$target" | tr -c 'A-Za-z0-9' '_')"
      n=0
      if [ -f "$name.count" ]; then n=$(cat "$name.count"); fi
      n=$((n + 1))
      echo "$n" > "$name.count"
      m=$n
      while [ "$m" -gt 0 ] && [ ! -f "$name.$m" ]; do m=$((m - 1)); done
      if [ "$m" -gt 0 ]; then show_screen "$name.$m"; elif [ -f "$name" ]; then show_screen "$name"; fi
    elif [ -n "$FAKE_TMUX_CAPTURE" ]; then
      show_screen "$FAKE_TMUX_CAPTURE"
    fi
    ;;
  set-buffer)
    if [ -n "$FAKE_TMUX_FAIL_PASTE" ]; then
      echo "no such pane" >&2
      exit 1
    fi
    case "$*" in
      *"paste-buffer "*) if [ -n "$FAKE_TMUX_SHOWS_PASTE" ]; then printf '%s' "$5" > "$FAKE_TMUX_LOG.box"; fi ;;
    esac
    ;;
  load-buffer)
    if [ -n "$FAKE_TMUX_STDIN" ]; then cat > "$FAKE_TMUX_STDIN"; elif [ -n "$FAKE_TMUX_SHOWS_PASTE" ]; then cat > "$FAKE_TMUX_LOG.box"; else cat > /dev/null; fi
    if [ -n "$FAKE_TMUX_SLOW_LOAD" ]; then exec sleep "$FAKE_TMUX_SLOW_LOAD"; fi
    if [ -n "$FAKE_TMUX_FAIL_PASTE" ]; then
      echo "no such pane" >&2
      exit 1
    fi
    ;;
  if-shell)
    case "$*" in
      *"send-keys -t "*" -l -- "[1-9/]*)
        target=""; prev=""
        for a in "$@"; do
          if [ "$prev" = "-t" ] && [ -z "$target" ]; then target="$a"; fi
          prev="$a"
        done
        digit=$(printf '%s' "$*" | sed -n 's/.*send-keys -t [^ ]* -l -- \([1-9/][a-z]*\).*/\1/p')
        if [ -n "$FAKE_TMUX_LOG" ]; then
          printf 'send-keys\037-t\037%s\037-l\037--\037%s\n' "$target" "$digit" >> "$FAKE_TMUX_LOG"
        fi
        ;;
      *"send-keys -t "*" Down"*|*"send-keys -t "*" Up"*)
        if [ -n "$FAKE_TMUX_LOG" ]; then
          printf '%s\n' "$*" | sed -n 's/.*\(send-keys -t [^ ]* [DU][a-z]*\).*/\1/p' | tr ' ' '\037' >> "$FAKE_TMUX_LOG"
        fi
        ;;
      *"send-keys -t "*" Enter"*)
        target=""; prev=""
        for a in "$@"; do
          if [ "$prev" = "-t" ] && [ -z "$target" ]; then target="$a"; fi
          prev="$a"
        done
        if [ -n "$FAKE_TMUX_LOG" ]; then
          printf 'send-keys\037-t\037%s\037Enter\n' "$target" >> "$FAKE_TMUX_LOG"
          rm -f "$FAKE_TMUX_LOG.box"
        fi
        if [ -n "$FAKE_TMUX_SLOW_ENTER" ]; then exec sleep "$FAKE_TMUX_SLOW_ENTER"; fi
        if [ -n "$FAKE_TMUX_FAIL_ENTER" ]; then
          echo "lost server" >&2
          exit 1
        fi
        ;;
    esac
    ;;
  display-message)
    # A format that starts with the pane's own id ("#{pane_id}" and a tab) gets
    # the requested target back as that id, as a real tmux answers for a pane
    # that exists. With FAKE_TMUX_GONE set it answers with another pane's id
    # (%999), as a real tmux does for a pane that is gone.
    target=""; prev=""; fmt=""
    for a in "$@"; do
      if [ "$prev" = "-t" ]; then target="$a"; fi
      prev="$a"; fmt="$a"
    done
    prefix=""
    case "$fmt" in
      '#{pane_id}'*)
        if [ -n "$FAKE_TMUX_GONE" ]; then target="%999"; fi
        prefix=$(printf '%s\t' "$target")
        ;;
    esac
    case "$*" in
      *pane_in_mode*) printf '%s%s\n' "$prefix" "${FAKE_TMUX_INMODE:-0}" ;;
      *pane_current_command*) printf '%s%s\n' "$prefix" "$FAKE_TMUX_PANEINFO" ;;
      *) printf '%s%s\n' "$prefix" "$FAKE_TMUX_OWN" ;;
    esac
    ;;
  send-keys)
    last=""
    for a in "$@"; do last="$a"; done
    if [ "$last" = "Enter" ]; then
      if [ -n "$FAKE_TMUX_SLOW_ENTER" ]; then exec sleep "$FAKE_TMUX_SLOW_ENTER"; fi
      if [ -n "$FAKE_TMUX_FAIL_ENTER" ]; then
        echo "lost server" >&2
        exit 1
      fi
    fi
    ;;
  new-session|switch-client)
    if [ "$1" = new-session ] && [ -n "$FAKE_TMUX_SLOW_NEW" ]; then exec sleep "$FAKE_TMUX_SLOW_NEW"; fi
    if [ -n "$FAKE_TMUX_FAIL" ]; then
      echo "$FAKE_TMUX_FAIL" >&2
      exit 1
    fi
    ;;
esac
exit 0
