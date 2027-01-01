#!/bin/sh
log="$1"
mode="$2"
card="$3"
rest="$4"
stty -icanon -echo min 1 2>/dev/null
shown=card
buf=""
del=$(printf '\177')
draw() {
  printf '\033[H\033[2J'
  if [ "$shown" = card ]; then
    printf '%s\033[18;8H' "$(cat "$card")"
    return
  fi
  if [ "$mode" = busy ]; then
    printf '%s' "$(sed '17s/.*/  Reading files 4s                          [stop]/' "$rest")"
  elif [ "$buf" = /exit ]; then
    printf '%s' "$(sed '17s/.*/    ❯ \/exit Quit the application/' "$rest")"
  else
    printf '%s' "$(cat "$rest")"
  fi
  printf '\033[19;7H%s' "$buf"
}
draw
while :; do
  c=$(dd bs=1 count=1 2>/dev/null)
  if [ -z "$c" ]; then
    printf 'enter %s\n' "$buf" >> "$log"
    [ "$buf" = /exit ] && exit 0
    buf=""
  elif [ "$shown" = card ]; then
    printf 'key %s\n' "$c" >> "$log"
    if [ "$c" = X ] && [ "$mode" != stays ]; then
      shown=box
      [ "$mode" = draft ] && buf="fix it"
    fi
  elif [ "$c" = "$del" ]; then
    printf 'key DEL\n' >> "$log"
    buf=${buf%?}
  else
    printf 'key %s\n' "$c" >> "$log"
    buf="$buf$c"
  fi
  draw
done
