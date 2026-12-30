#!/bin/sh
dir="$1"
set -m
stty -icanon -echo -icrnl min 0 time 1
rule='────────────────────────────────────────'
buf=""
draw() {
  printf '\033[H\033[2J'
  printf 'kid stand-in\n%s\n' "$rule"
  if [ -z "$buf" ]; then
    printf '> Auto mode: edits auto-approved (shift+tab to cycle)\n%s\n' "$rule"
  else
    printf '> %s\n%s\n' "$buf" "$rule"
  fi
  if [ "$buf" = /exit ]; then
    printf '> /exit  Exit the CLI\n\n  ↑/↓ Navigate · enter Select\nesc to cancel          auto · model\n'
  else
    printf '? for shortcuts          auto · model\n'
  fi
}
draw
while :; do
  if [ -e "$dir/open" ]; then
    sh -c 'stty -icanon -echo min 1; : > "$1/opened"; exec cat -u >> "$1/editor"' editor "$dir"
    exit 0
  fi
  c=$(dd bs=1 count=1 2>/dev/null; printf x)
  c=${c%x}
  if [ -n "$c" ]; then
    printf '%s' "$c" >> "$dir/agent"
    buf="$buf$c"
    draw
  fi
done
