#!/bin/sh
fake="$(dirname "$0")/fake-tmux.sh"
call="$*"
case "$call" in
  "-u if-shell "*"send-keys -t "*" Enter"*|"if-shell "*"send-keys -t "*" Enter"*)
    if [ -n "$FAKE_TMUX_REFUSE_ENTER" ]; then
      if [ -n "$FAKE_TMUX_LOG" ]; then
        one=$(mktemp)
        FAKE_TMUX_LOG="$one" "$fake" "$@" > /dev/null 2>&1
        head -n 1 "$one" >> "$FAKE_TMUX_LOG"
        rm -f "$one"
      fi
      echo arbor-enter-refused
      exit 0
    fi
    ;;
esac
"$fake" "$@" || exit
case "$call" in
  "-u set-buffer "*|"-u load-buffer "*|"set-buffer "*|"load-buffer "*)
    if [ -n "$FAKE_TMUX_REFUSE_PASTE" ]; then echo arbor-paste-refused; fi
    ;;
esac
