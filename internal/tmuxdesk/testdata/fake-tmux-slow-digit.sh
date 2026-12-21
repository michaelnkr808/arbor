#!/bin/sh
fake="$(dirname "$0")/fake-tmux.sh"
case "$*" in
  *"if-shell "*"send-keys -t "*" -l -- "*)
    "$fake" "$@" > /dev/null 2>&1
    exec sleep 5
    ;;
esac
exec "$fake" "$@"
