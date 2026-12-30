#!/bin/sh
# =============================================================================
# File: .claude/skills/run-ced/tmux/redraw.sh
# Author: Rohan Allison <rohanthewiz@gmail.com>
# Created: 2026-12-29
# Copyright: 2026 Rohan Allison. All rights reserved.
# =============================================================================
#
# Run inside the harness container (checks.sh, N-179) while ced is up in
# tmux's first pane. ced sends only the cells that changed, so what these ask
# is whether anything is left on the screen that shouldn't be there. The
# screens are compared with their colours (capture-pane -e).
#
#   redraw.sh menu     the ≡ menu opens over the text and closes again
#   redraw.sh resize   the window shrinks and grows back
#   redraw.sh junk     another program writes over the screen; the focus leaves
#                      and comes back
#   redraw.sh theme    another theme is picked; what is on the screen then must be
#                      what drawing it from nothing gives
#
# Prints "clean", or what was wrong.
set -u
t() { tmux -L ced "$@"; }
shot() { t capture-pane -p -e -t 0 >"/tmp/$1"; }
same() { cmp -s "/tmp/$1" "/tmp/$2"; }
keys() { for k in "$@"; do t send-keys -t 0 "$k"; sleep 0.6; done; }

case "$1" in
theme)
  shot old
  t send-keys -t 0 Escape k
  sleep 0.6
  keys theme: Enter Down Down Enter
  sleep 5 # the message goes at the first key after its time
  keys Down Up
  shot before
  if same old before; then
    echo "the theme did not change"
    exit
  fi
  # A new size draws everything.
  t resize-window -x 90 -y 24
  sleep 1
  shot during
  t resize-window -x 100 -y 30
  ;;
junk)
  # The split comes first: it resizes ced's pane, which would redraw the lot.
  t split-window -v -l 3 'sleep 60'
  sleep 1.5
  shot before
  printf '\033[4;40HJUNKJUNK' >"$(t display-message -p -t 0 '#{pane_tty}')"
  sleep 0.5
  shot during
  t select-pane -t 0
  ;;
menu)
  shot before
  t send-keys -t 0 Escape Escape
  sleep 1
  shot during
  t send-keys -t 0 Escape
  ;;
resize)
  shot before
  t resize-window -x 90 -y 24
  sleep 1
  shot during
  t resize-window -x 100 -y 30
  ;;
esac
sleep 1.5
shot after
if same before during; then
  echo "nothing happened in between"
elif same before after; then
  echo clean
else
  echo "left behind:"
  diff /tmp/before /tmp/after
fi
