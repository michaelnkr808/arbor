#!/bin/sh
fake="$(dirname "$0")/fake-tmux.sh"
case "$*" in
  *"if-shell "*"send-keys -t "*" -l -- "*)
    if [ -n "$FAKE_TMUX_LOG" ]; then
      one=$(mktemp)
      FAKE_TMUX_LOG="$one" "$fake" "$@" > /dev/null 2>&1
      head -n 1 "$one" >> "$FAKE_TMUX_LOG"
      rm -f "$one"
    fi
    echo arbor-digit-refused
    exit 0
    ;;
esac
exec "$fake" "$@"
