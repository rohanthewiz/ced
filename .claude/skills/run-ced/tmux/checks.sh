#!/bin/sh
# =============================================================================
# File: .claude/skills/run-ced/tmux/checks.sh
# Author: Rohan Allison <rohanthewiz@gmail.com>
# Created: 2026-11-17
# Copyright: 2026 Rohan Allison. All rights reserved.
# =============================================================================
#
# The scripted half of the hand checks that are about TMUX ITSELF (N-139):
# each check drives the real ced binary inside tmux (run.sh) and greps
# tmux's own view of the pane, or the raw bytes tmux sent its terminal.
#
#   checks.sh <scratch-dir>          # every check, PASS / FAIL lines
#
# What only an eye can judge (colours, glyph width) and cats / Terminal.app
# stay hand checks. The validate items each check speaks to are named in
# its label; record results there.
#
# The checks run SLOTS at a time (default 5), each on its own copy of the
# project: they would share a .ced/ otherwise. Their results come in the
# order they are written here, at the end. A FAIL on a busy machine may only
# mean that a script's waits were too short; run it again before believing it.
# ONLY=REGEX runs the checks whose label matches: ONLY='N-16[05]' checks.sh …
#
# Geometry: 100×30, no tmux status line, a small Go project. The tab
# bar's ✕ quit button is at column 32 and ≡ at 36 of row 1 (1-based, as
# SGR mouse reports count) — re-measure if the tree's default width or
# the tab bar lead changes. user.go's misspelled tag name "usrNmae" sits
# on row 6, columns 61–67 ("Nmae" from 64), when user.go is the open tab.
set -u
here="$(cd "$(dirname "$0")" && pwd)"
scratch="$1"
proj="$scratch/proj"
rm -rf "$proj" && mkdir -p "$proj"
(cd "$proj" && git init -q &&
  printf 'package main\n\nimport "fmt"\n\nfunc main() {\n\tfmt.Println("hello (world)")\n}\n' >main.go &&
  printf 'package main\n\n// User is a wire record.\ntype User struct {\n\tName string `json:"usrNmae,omitempty"`\n\tAge  int    `json:"age"`\n}\n' >user.go &&
  # Two links to pick by key (N-160).
  printf '# Links\n\nSee [one](one.md) and [two](two.md) here.\n' >links.md &&
  printf '# One\n\nThis is page one.\n' >one.md && printf '# Two\n\nThis is page two.\n' >two.md &&
  # A trailing comma for the validator to mark (N-180).
  printf '{"a": 1,}\n' >bad.json &&
  # Three lines for the recipe "get_x to fetch_x" (N-165).
  printf 'package main\n\nfunc get_name() string { return "x" }\n' >r1.go &&
  printf 'package main\n\nvar y = get_name()\nvar z = get_name()\n' >r2.go &&
  # A book of a cover and two pages, with a folded box on the first (N-168).
  mkdir book && printf '# The Book\n\nA cover.\n\n- [Alpha](a.md)\n- [Beta](b.md)\n' >book/README.md &&
  printf '# Alpha\n\nalpha starts\n\n??? "Answer"\n    hidden words\n' >book/a.md &&
  printf '# Beta\n\nbeta starts\n\nneedle in beta\n' >book/b.md &&
  git add -A && git -c user.email=h@h -c user.name=h commit -qm init)

# What every run finds in ~/.config/ced: the recipe, on the key Esc x g.
seed="$scratch/seed"
mkdir -p "$seed/plugins/fix"
cat >"$seed/plugins/fix/plugin.json" <<'EOF'
{"name": "fix", "commands": [{"label": "get_x to fetch_x", "leader": "g", "glob": "*.go",
  "rewrite": [{"find": "\\bget_(\\w+)", "replace": "fetch_$1"}]}]}
EOF

# One build for every run below.
HARNESS_BIN="$scratch/bin"
export HARNESS_BIN
rm -rf "$HARNESS_BIN"
"$here/run.sh" "$proj" "$scratch/build" -text -script '200@SNAP;100@{esc}q;300@' >/dev/null 2>&1 || true
[ -x "$HARNESS_BIN/ced" ] || { echo "build failed"; exit 1; }

results="$scratch/results"
rm -rf "$results" && mkdir -p "$results"
n=0
OPEN='2500@;300@{esc}p;500@main.go;700@{enter};800@'
# The struct-tag file; the extra wait is the spelling dictionary's lazy
# load, which starts only once a Go tab is active.
OPEN_USER='2500@;300@{esc}p;500@user.go;700@{enter};1500@'
QUIT='400@{esc};300@{esc};300@{esc}q;800@'

# check LABEL GREP-MODE PATTERN SCRIPT [conf]
#   GREP-MODE: has | lacks (tmux's pane text) · raw (bytes tmux wrote out)
#              · ul (underlined runs in what tmux wrote out, -underlines)
#              · file:NAME (a file of the project, when ced has gone)
#   SNAPCMD, when set, replaces the pane capture at SNAP; PRE is a script to
#   run first, in a ced of its own on the same project.
check() {
  echo "$1" | grep -qE -- "${ONLY:-.}" || return 0
  n=$((n + 1))
  one "$(printf %03d "$n")" "$@" &
  [ $((n % ${SLOTS:-5})) -eq 0 ] && wait
  return 0
}

# one runs a single check and leaves its result line in $results.
one() {
  id="$1"; label="$2"; mode="$3"; pat="$4"; script="$5"; conf="${6:-tmux.conf}"
  out="$scratch/out-$id-$(echo "$label" | tr -c 'a-zA-Z0-9' '-')"
  rm -rf "$out" && mkdir -p "$out"
  cp -R "$proj" "$out/proj" && cp -R "$seed" "$out/seed"
  drive() {
    TMUX_CONF="$conf" "$here/run.sh" "$out/proj" "$out" -text -cols 100 -rows 30 \
      -underlines /out/underlines.txt -seed /out/seed \
      -snapcmd "${SNAPCMD:-tmux -L ced capture-pane -p}" \
      -script "$1" >"$out/screen.txt" 2>"$out/stderr.txt"
  }
  [ -n "${PRE:-}" ] && drive "$PRE"
  drive "$script"
  case "$mode" in
  has) grep -q -- "$pat" "$out/screen.txt" ;;
  lacks) [ -s "$out/screen.txt" ] && ! grep -q -- "$pat" "$out/screen.txt" ;;
  raw) LC_ALL=C grep -q -a -- "$pat" "$out/raw.bin" ;;
  ul) grep -q -- "$pat" "$out/underlines.txt" ;;
  file:*) grep -q -- "$pat" "$out/proj/${mode#file:}" ;;
  # divider: row 2's first │/┃ (1-based column) is at least PATTERN.
  divider) python3 -I -c 'import sys
row = open(sys.argv[1]).read().split("\n")[1]
cols = [i + 1 for i, c in enumerate(row) if c in "│┃"]
sys.exit(0 if cols and cols[0] >= int(sys.argv[2]) else 1)' "$out/screen.txt" "$pat" ;;
  esac
  if [ $? -eq 0 ]; then
    echo "PASS  $label" >"$results/$id"
  else
    echo "FAIL  $label   (see $out)" >"$results/$id"
  fi
}

# click X Y: a press and a release there, as SGR reports.
click() { printf '{esc}[<0{semi}%s{semi}%sM;60@{esc}[<0{semi}%s{semi}%sm' "$1" "$2" "$1" "$2"; }

# N-082 · Esc folded into Alt: "Esc r" sent as one write arrives through
# tmux as Alt+r, which the find bar takes as its regex toggle (not the
# Esc-r Redo leader) — so "(fmt" becomes an invalid regex and says so.
check "N-082 find bar alt+r through tmux toggles regex" has 'missing closing' \
  "$OPEN;{esc}f;400@(fmt;300@{esc}r;900@SNAP;$QUIT"

# N-094 · Alt+x in a find prompt empties the field, and the Esc-x plugin
# leader does not fire (its which-key hint would name "Plugin").
check "N-094 prompt alt+x through tmux clears the field" lacks 'fmtzz' \
  "$OPEN;{esc}F;600@fmtzz;400@{esc}x;900@SNAP;$QUIT"
check "N-094 prompt alt+x does not arm the plugin leader" lacks 'Plugin' \
  "$OPEN;{esc}F;600@fmtzz;400@{esc}x;900@SNAP;$QUIT"

# N-095 · Alt+Enter in the find bar closes it and STAYS on the hit. Inside
# tmux the chord reaches ced as ESC CR (tcell's Alt+Ctrl+m), which the bar
# used to type into its query as an "m". The Z typed after it lands at
# the caret: on the hit ("fmt.ZPrintln"), not back at the file's top
# where the bar's Esc goes. Esc u undoes the Z so main.go stays as built.
check "N-095 find bar alt+Enter through tmux stays on the hit" has 'fmt.ZPrintln' \
  "$OPEN;{esc}f;400@Println;600@{esc}{enter};900@Z;500@SNAP;400@{esc}u;$QUIT"

# N-152 · inside a DIALOG the same ESC CR is dropped unread: it is either a
# deliberate Alt+Enter or a fast "Esc, Enter", which point opposite ways.
# The Go to line prompt (Esc j) used to type it as an "m" ("5m"); it must
# stay up holding just "5". The ✕ quit confirm opens on YES, so a fold to
# Enter would have quit — it must still be asking.
check "N-152 prompt alt+Enter through tmux types nothing" lacks '5m' \
  "$OPEN;{esc}j;500@5;400@{esc}{enter};900@SNAP;$QUIT"
check "N-152 prompt alt+Enter through tmux leaves the prompt up" has 'Go to line' \
  "$OPEN;{esc}j;500@5;400@{esc}{enter};900@SNAP;$QUIT"
check "N-152 quit confirm alt+Enter through tmux does not quit" has 'Close the editor' \
  "$OPEN;{esc}[<0{semi}32{semi}1M;60@{esc}[<0{semi}32{semi}1m;900@{esc}{enter};900@SNAP;$QUIT"

# N-070 · a real click on ✕ through tmux's mouse forwarding opens the
# quit confirm; a click on ≡ beside it opens the menu.
check "N-070 click on the quit button asks first" has 'Close the editor' \
  "$OPEN;{esc}[<0{semi}32{semi}1M;60@{esc}[<0{semi}32{semi}1m;900@SNAP;$QUIT"
check "N-070 click on the menu button opens the menu" has 'Quit editor' \
  "$OPEN;{esc}[<0{semi}36{semi}1M;60@{esc}[<0{semi}36{semi}1m;900@SNAP;$QUIT"

# N-073 · resting the pointer on ≡ (a motion report, button 35) shows its
# label after ~½s — tmux forwards motion only to an app that asked for it.
check "N-073 hover label on the menu button" has 'Action menu' \
  "$OPEN;{esc}[<35{semi}36{semi}1M;1200@SNAP;$QUIT"

# N-090 (drag through tmux) · press on the tree/editor seam, drag right,
# release: the explorer widens, so row 2's divider moves from column 30
# to at least 40.
check "N-090 seam drag through tmux moves the divider" divider 40 \
  "$OPEN;{esc}[<0{semi}30{semi}12M;80@{esc}[<32{semi}38{semi}12M;80@{esc}[<32{semi}46{semi}12M;80@{esc}[<0{semi}46{semi}12m;900@SNAP;$QUIT"

# N-086 / N-078 · OSC 52 through tmux: "Copy reference" (palette) copies
# `<abs path>:<line>`, and tmux must hand an OSC 52 to ITS terminal (the
# outer one), which is what reaches the Mac clipboard over SSH. Any
# selection parameter counts: the passthrough form arrives as `52;c;`,
# tmux's own load-buffer route (N-151 — the one an untouched tmux allows)
# as `52;;`, the form tmux's copy mode uses.
check "N-086 copy reaches the outer terminal (recommended tmux.conf)" raw ']52;' \
  "$OPEN;{esc}k;500@Copy reference;600@{enter};1200@SNAP;$QUIT" tmux.conf
check "N-086 copy reaches the outer terminal (untouched tmux)" raw ']52;' \
  "$OPEN;{esc}k;500@Copy reference;600@{enter};1200@SNAP;$QUIT" tmux-default.conf

# N-145 · struct-tag spelling marks a misspelled tag word UNDERLINED (SGR
# 4) in DiagWarning ink. On gruvbox-dark / super-warm that ink sits ~1.2–1.3:1
# from the string colour around it, so the underline is what carries the
# mark — it must survive the multiplexer. -underlines reads the bytes
# tmux sent ITS terminal, not what tmux believes the pane holds. Both
# configs: nothing in tmux.conf should be needed for an underline. With
# `usstyle` it is dotted and coloured (N-180), without it a plain line.
check "N-145 spelling underline reaches the outer terminal, dotted (recommended tmux.conf)" ul '"usrNmae" ul=4 fg=.* ulc=[^-]' \
  "$OPEN_USER;SNAP;$QUIT" tmux.conf
check "N-145 spelling underline reaches the outer terminal (untouched tmux)" ul '"usrNmae" ul=1' \
  "$OPEN_USER;SNAP;$QUIT" tmux-default.conf

# N-180 · the same two configs for a problem: a wave in its own colour, or a
# plain line with the ink still there. And the cursor is a bar (CSI 5 q), which
# tmux passes on with no setting.
OPEN_BAD='2500@;300@{esc}p;500@bad.json;700@{enter};1500@'
check "N-180 a problem's wave and colour reach the outer terminal (recommended tmux.conf)" ul '"," ul=3 fg=.* ulc=[^-]' \
  "$OPEN_BAD;SNAP;$QUIT" tmux.conf
check "N-180 a problem is a plain line in an untouched tmux" ul '"," ul=1 fg=.* ulc=-' \
  "$OPEN_BAD;SNAP;$QUIT" tmux-default.conf
check "N-180 the cursor is a bar" raw '\[5 q' "$OPEN;SNAP;$QUIT" tmux-default.conf

# N-145 · a right-click (SGR button 2 → tcell ButtonSecondary) on the
# flagged word arrives through tmux and the editor menu leads with the
# fix. tmux forwards it only because ced has mouse reporting on; without
# that, an untouched tmux would open its own pane menu instead.
check "N-145 right-click on a misspelled tag word offers the fix (recommended tmux.conf)" has 'Fix spelling of "Nmae"' \
  "$OPEN_USER;{esc}[<2{semi}65{semi}6M;60@{esc}[<2{semi}65{semi}6m;900@SNAP;$QUIT" tmux.conf
check "N-145 right-click on a misspelled tag word offers the fix (untouched tmux)" has 'Fix spelling of "Nmae"' \
  "$OPEN_USER;{esc}[<2{semi}65{semi}6M;60@{esc}[<2{semi}65{semi}6m;900@SNAP;$QUIT" tmux-default.conf

# N-160 · the preview's link keys: Tab and Shift-Tab pick, Enter follows,
# and Esc o (Alt+o, once tmux has folded it) comes back to the same pick. The
# last one outwaits "Opened one.md" in the status bar, then moves the mouse: a
# message past its time is cleared by the next event, not by a timer.
LINKS='3500@;300@{esc}p;900@links;900@{enter};900@{esc}v;900@'
check "N-160 Tab picks a preview link" has 'Link 2/2' "$LINKS{tab}{tab};900@SNAP;$QUIT"
check "N-160 Shift-Tab goes back a link" has 'Link 1/2' "$LINKS{tab}{tab};500@{esc}[Z;900@SNAP;$QUIT"
check "N-160 Enter follows the picked link" has 'This is page one' "$LINKS{tab};500@{enter};900@SNAP;$QUIT"
check "N-160 Esc o comes back with the link still picked" has 'Link 1/2' \
  "$LINKS{tab};500@{enter};900@{esc}o;5000@{esc}[<35{semi}60{semi}25M;500@SNAP;$QUIT"

# N-165 · a recipe from its key to the files it writes. The list's rows
# start at row 6; [ Apply to 3 ] is at columns 85–98 of row 4, a row's ✕ at
# 99, and ↺ ⟳ ◇ ◨ at 74, 88, 91 and 94 of row 3.
RECIPE='6500@;300@{esc}x;900@g;2500@'
check "N-165 Esc x g lists what the recipe would change" has 'Rewrite "get_x to fetch_x"' "$RECIPE;SNAP;$QUIT"
check "N-165 y, then Yes: the files are written" file:r2.go 'var z = fetch_name()' \
  "$RECIPE;y;1200@{right};300@{enter};2000@SNAP;$QUIT"
check "N-165 a click on Apply asks first" has 'rewrites 3 lines in 2 files' "$RECIPE;$(click 90 4);1200@SNAP;$QUIT"
check "N-165 a click on a row's cross leaves the line out" has 'Apply to 2' "$RECIPE;$(click 99 6);900@SNAP;$QUIT"
check "N-165 a click on the dock button moves the list right" has '⬒' \
  "$RECIPE;$(click 94 3);900@SNAP;$QUIT"

check "N-165 pinned, a line left out, run again: all back, still pinned" has 'Rewrite "get_x.*[1-3]/3.*◆' \
  "$RECIPE;$(click 91 3);900@$(click 99 6);900@$(click 88 3);2500@SNAP;$QUIT"

# N-168 · book mode's keys and clicks. Page n of 3 is what the footer says.
BOOK='3500@;300@{esc}k;900@Read a folder;600@{enter};900@book;600@{enter};1500@'
check "N-168 right arrow turns the page" has '2 of 3' "$BOOK{right};900@SNAP;$QUIT"
check "N-168 left arrow turns it back" has '1 of 3' "$BOOK{right};700@{left};900@SNAP;$QUIT"
check "N-168 space at the end reads on" has '2 of 3' "$BOOK{space};900@SNAP;$QUIT"
check "N-168 page up at the top goes back" has '1 of 3' "$BOOK{right};700@{pgup};900@SNAP;$QUIT"
check "N-168 a click on the contents opens a page" has '3 of 3' "$BOOK;$(click 6 4);900@SNAP;$QUIT"
check "N-168 a click on the footer turns the page" has '2 of 3' "$BOOK;$(click 94 29);900@SNAP;$QUIT"
check "N-168 a click on a box's title opens it" has '▾ Answer' "$BOOK{right};900@$(click 36 7);900@SNAP;$QUIT"
check "N-168 Esc f, a word, Esc: still on the page" has '3 of 3' \
  "$BOOK;$(click 6 4);900@{esc}f;500@needle;500@{esc};900@SNAP;$QUIT"
INBOOK="$BOOK{esc}k;900@Find in book;600@{enter};900@needle;600@{enter};2500@"
check "N-168 a click on a Find in book row turns to it" has '3 of 3' "$INBOOK;$(click 45 6);900@SNAP;$QUIT"
check "N-168 revert loc goes back to the page before" has '1 of 3' \
  "$INBOOK;$(click 45 6);900@$(click 78 3);900@SNAP;$QUIT"
SNAPCMD='tmux -L ced capture-pane -p | tr "\n" " "' # the whole screen as one line
check "N-168 a pinned Find in book list stays as the page turns" has 'Find in book "needle".*◆.*2 of 3' \
  "$INBOOK;$(click 91 3);900@$(click 94 29);900@SNAP;$QUIT"
SNAPCMD=
PRE="$BOOK;$(click 6 4);900@SNAP;$QUIT"
# The prompt offers the folder read last, so Enter alone opens it again.
check "N-168 a book reopens where it was left" has '3 of 3' \
  "3500@;300@{esc}k;900@Read a folder;600@{enter};900@{enter};1500@SNAP;$QUIT"
PRE=

# N-141 · the refresh tick follows focus. focus.sh makes a file beside ced
# and says how many seconds its tree took to show it.
SNAPCMD='sh /harness/focus.sh away'
check "N-141 next pane has the focus: slow tick, 11 to 32s" has 'seen after \(1[1-9]\|2[0-9]\|3[0-2]\)s' "2500@;SNAP;300@"
SNAPCMD='sh /harness/focus.sh back'
check "N-141 coming back shows it at once" has 'seen after [0-2]s' "2500@;SNAP;300@"
SNAPCMD='sh /harness/focus.sh away'
check "N-141 no focus-events: the 10s tick stays" has 'seen after \([0-9]\|1[0-1]\)s' "2500@;SNAP;300@" tmux-default.conf
SNAPCMD=

wait
cat "$results"/*
echo "$(grep -c ^PASS "$results"/* | awk -F: '{t+=$2} END {print t}') passed, $(grep -l ^FAIL "$results"/* | wc -l | tr -d ' ') failed"
! grep -q ^FAIL "$results"/*
