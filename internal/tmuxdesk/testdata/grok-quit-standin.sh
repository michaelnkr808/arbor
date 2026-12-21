#!/bin/sh
log="$1"
mode="$2"
stty -icanon -echo min 1 2>/dev/null
top='  ╭──────────────────────────────────────────────────────────────────────────╮'
bottom='  ╰───────────────────────────────────────────────── Grok 4.7 · auto-review ─╯'
rule='  ────────────────────────────────────────────────────────────────────────────'
buf=""
if [ "$mode" = draft ]; then
  buf="fix it"
fi
del=$(printf '\177')
draw() {
  printf '\033[H\033[2J'
  printf 'kid stand-in\n\n'
  if [ "$mode" = busy ]; then
    printf '  ⸬ Reading files · 4s                                              [stop]\n'
  fi
  if [ "$buf" = /exit ]; then
    printf '%s1─\n    ❯ /exit Quit the application\n%s\n' "$rule" "$rule"
  fi
  printf '%s\n' "$top"
  printf '  │ ❯ %-71s│\n' "$buf"
  printf '%s\n\n' "$bottom"
  if [ -z "$buf" ]; then
    printf '  Shift+Tab:mode  │  Ctrl+x:shortcuts                                [unified]\n'
  else
    printf '  Enter:send  │  Opt+Enter:newline  │  Shift+Tab:mode                [unified]\n'
  fi
}
draw
while :; do
  c=$(dd bs=1 count=1 2>/dev/null)
  if [ -z "$c" ]; then
    printf 'enter %s\n' "$buf" >> "$log"
    if [ "$buf" = /exit ]; then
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
