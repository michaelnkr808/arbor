#!/bin/sh
log="$1"
mode="$2"
stty -icanon -echo min 1 2>/dev/null
rule='────────────────────────────────────────'
buf=""
if [ "$mode" = draft ]; then
  buf="/re"
fi
del=$(printf '\177')
draw() {
  printf '\033[H\033[2J'
  printf 'kid stand-in\n'
  if [ "$mode" = ask ]; then
    printf 'Run this command?\n> 1. Yes\n  2. No\n  ↑/↓ Navigate · enter Select\n1 of 2\n'
    return
  fi
  printf '%s\n' "$rule"
  if [ -z "$buf" ]; then
    printf '> Auto mode: edits auto-approved (shift+tab to cycle)\n'
  else
    printf '> %s\n' "$buf"
  fi
  printf '%s\n' "$rule"
  if [ "$buf" = /exit ] && [ "$mode" != deaf ]; then
    if [ "$mode" = unpicked ]; then
      printf '> /export  Export the chat\n  /exit  Exit the CLI\n'
    else
      printf '> /exit  Exit the CLI\n'
    fi
    printf '\n  ↑/↓ Navigate · enter Select\nesc to cancel          auto · model\n'
  elif [ "$mode" = busy ]; then
    printf 'esc to cancel          auto · model\n'
  else
    printf '? for shortcuts          auto · model\n'
  fi
}
draw
while :; do
  c=$(dd bs=1 count=1 2>/dev/null)
  if [ -z "$c" ]; then
    printf 'enter %s\n' "$buf" >> "$log"
    if [ "$buf" = /exit ] && [ "$mode" != stay ]; then
      exit 0
    fi
    buf=""
  elif [ "$c" = "$del" ]; then
    printf 'key DEL\n' >> "$log"
    buf=${buf%?}
  else
    printf 'key %s\n' "$c" >> "$log"
    buf="$buf$c"
  fi
  draw
done
