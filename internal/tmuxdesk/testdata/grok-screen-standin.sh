#!/bin/sh
log="$1"
screen="$2"
stty -icanon -echo min 1 2>/dev/null
buf=""
del=$(printf '\177')
draw() {
  printf '\033[H\033[2J'
  if [ "$buf" = /exit ]; then
    printf '    ❯ /exit Quit the application\n'
  fi
  printf '%s' "$(cat "$screen")"
}
draw
while :; do
  c=$(dd bs=1 count=1 2>/dev/null)
  if [ -z "$c" ]; then
    printf 'enter %s\n' "$buf" >> "$log"
    [ "$buf" = /exit ] && exit 0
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
