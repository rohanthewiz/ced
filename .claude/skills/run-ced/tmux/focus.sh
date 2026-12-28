#!/bin/sh
# =============================================================================
# File: .claude/skills/run-ced/tmux/focus.sh
# Author: Rohan Allison <rohanthewiz@gmail.com>
# Created: 2026-12-28
# Copyright: 2026 Rohan Allison. All rights reserved.
# =============================================================================
#
# Run inside the harness container (checks.sh, N-141) while ced is up in
# tmux's first pane: gives the focus to a second pane, makes a file in the
# project, and prints how long ced's tree took to show it.
#
#   focus.sh away    the focus stays in the other pane
#   focus.sh back    the focus comes back to ced once the file is there
set -u
t() { tmux -L ced "$@"; }
# Three rows, no more: ced draws nothing but a notice in a pane that is too low.
t split-window -v -l 3 'sleep 120'
sleep 1
file="new-$1.txt"
: >"/work/$file"
if [ "$1" = back ]; then
  sleep 2 # long enough for a look at once to be told from the tick
  t select-pane -t 0
fi
start=$(date +%s)
i=0
while [ $i -lt 400 ]; do
  if t capture-pane -p -t 0 | grep -q "$file"; then
    echo "seen after $(($(date +%s) - start))s"
    exit 0
  fi
  sleep 0.1
  i=$((i + 1))
done
echo "never seen"
