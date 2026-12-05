#!/bin/sh
# A fake "claude" for tests. It never talks to the real program.
# It records every call, appending to files in $FAKE_CLAUDE_DIR:
#   args.log  one argument per line, each call ended by a line --END--
#   env.log   the call's environment, each call ended by a line --ENVEND--
# and answers from files in that folder:
#   agents.json              printed by "agents"
#   agents_after_start.json  copied over agents.json by "--bg"
#   fail_after_start         if present, "--bg" makes the next 2 "agents" calls fail
#   logs.txt                 printed by "logs"
#   rm.out, rm.exit          output and exit status of "rm"
#   start.exit, start.err    exit status and stderr text of "--bg"
# If FAKE_CLAUDE_SLEEP is set, the fake just sleeps that many seconds.
# If FAKE_CLAUDE_HOLD is set, "--bg" leaves a child holding stdout open for
# 3 seconds and exits 0, like the real background service does.

dir="$FAKE_CLAUDE_DIR"

{
  for arg in "$@"; do
    printf '%s\n' "$arg"
  done
  echo "--END--"
} >> "$dir/args.log"
{
  env
  echo "--ENVEND--"
} >> "$dir/env.log"

if [ -n "$FAKE_CLAUDE_SLEEP" ]; then
  exec sleep "$FAKE_CLAUDE_SLEEP"
fi

case "$1" in
  agents)
    if [ -f "$dir/agents.fail" ] && [ "$(cat "$dir/agents.fail")" -gt 0 ]; then
      echo $(( $(cat "$dir/agents.fail") - 1 )) > "$dir/agents.fail"
      echo "temporary failure" >&2
      exit 1
    fi
    cat "$dir/agents.json"
    ;;
  --bg)
    if [ -f "$dir/start.exit" ]; then
      cat "$dir/start.err" >&2
      exit "$(cat "$dir/start.exit")"
    fi
    echo "Starting background service..." >&2
    echo "backgrounded · deadbeef · fake"
    if [ -f "$dir/agents_after_start.json" ]; then
      cp "$dir/agents_after_start.json" "$dir/agents.json"
    fi
    if [ -f "$dir/fail_after_start" ]; then
      echo 2 > "$dir/agents.fail"
    fi
    if [ -n "$FAKE_CLAUDE_HOLD" ]; then
      sleep 3 &
    fi
    ;;
  logs)
    cat "$dir/logs.txt"
    ;;
  stop)
    echo "stopped $2"
    ;;
  rm)
    cat "$dir/rm.out"
    exit "$(cat "$dir/rm.exit")"
    ;;
  *)
    echo "fake claude: unexpected call: $*" >&2
    exit 2
    ;;
esac
