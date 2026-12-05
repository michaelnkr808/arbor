#!/bin/sh
# A fake "codex" for tests. It never talks to a model.
# Behaviour comes from environment variables:
#   FAKE_CODEX_DIR         folder where this call writes what it saw:
#                          args (one per line), stdin, env (variable NAMES), cwd
#   FAKE_CODEX_EVENTS      file printed on standard output for exec calls
#   FAKE_CODEX_STDERR      text printed on standard error
#   FAKE_CODEX_EXIT        exit status (default 0)
#   FAKE_CODEX_SLEEP       sleep that many seconds first (to test timeouts)
#   FAKE_CODEX_EVENTS      (also) for "app-server": the lines printed as the server's answers
#   FAKE_CODEX_QUIT        for "app-server": exit right after printing instead of waiting for EOF
#   FAKE_CODEX_LOGIN_TEXT  what "login status" prints (default: Logged in using ChatGPT)

if [ -n "$FAKE_CODEX_DIR" ]; then
  : > "$FAKE_CODEX_DIR/args"
  for a in "$@"; do printf '%s\n' "$a" >> "$FAKE_CODEX_DIR/args"; done
  env | cut -d= -f1 > "$FAKE_CODEX_DIR/env"
  pwd > "$FAKE_CODEX_DIR/cwd"
fi

if [ -n "$FAKE_CODEX_SLEEP" ]; then
  # exec replaces this script with sleep, so killing the call kills the sleep.
  exec sleep "$FAKE_CODEX_SLEEP"
fi

if [ -n "$FAKE_CODEX_STDERR" ]; then
  printf '%s\n' "$FAKE_CODEX_STDERR" >&2
fi

if [ "$1" = "login" ]; then
  printf '%s\n' "${FAKE_CODEX_LOGIN_TEXT:-Logged in using ChatGPT}"
  exit "${FAKE_CODEX_EXIT:-0}"
fi

if [ "$1" = "app-server" ]; then
  # Read the three request lines, print the canned answers, then either exit
  # (FAKE_CODEX_QUIT set) or, like the real server, keep reading until the
  # client closes its end, recording every line, and leave a marker file.
  if [ -n "$FAKE_CODEX_DIR" ]; then head -n 3 > "$FAKE_CODEX_DIR/stdin"; else head -n 3 > /dev/null; fi
  if [ -n "$FAKE_CODEX_EVENTS" ]; then cat "$FAKE_CODEX_EVENTS"; fi
  if [ -z "$FAKE_CODEX_QUIT" ]; then
    if [ -n "$FAKE_CODEX_DIR" ]; then cat >> "$FAKE_CODEX_DIR/stdin"; echo eof > "$FAKE_CODEX_DIR/eof"; else cat > /dev/null; fi
  fi
  exit "${FAKE_CODEX_EXIT:-0}"
fi

if [ "$1" = "exec" ]; then
  if [ -n "$FAKE_CODEX_DIR" ]; then cat > "$FAKE_CODEX_DIR/stdin"; fi
  if [ -n "$FAKE_CODEX_EVENTS" ]; then
    cat "$FAKE_CODEX_EVENTS"
  else
    echo '{"type":"thread.started","thread_id":"11111111-2222-3333-4444-555555555555"}'
    echo '{"type":"turn.started"}'
    echo '{"type":"item.completed","item":{"id":"item_0","type":"agent_message","text":"ok"}}'
    echo '{"type":"turn.completed","usage":{"input_tokens":1,"output_tokens":1}}'
  fi
fi
exit "${FAKE_CODEX_EXIT:-0}"
