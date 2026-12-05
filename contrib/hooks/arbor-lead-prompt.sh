#!/bin/sh
# Prints the lead prompt of an agent that Arbor started, so a Claude Code
# SessionStart hook can put it back into the conversation after /clear or
# /compact. Arbor sets ARBOR_LEAD_PROMPT to the prompt file's path. For any
# other session the variable is empty and this prints nothing.
[ -n "$ARBOR_LEAD_PROMPT" ] && [ -r "$ARBOR_LEAD_PROMPT" ] && cat "$ARBOR_LEAD_PROMPT"; exit 0
