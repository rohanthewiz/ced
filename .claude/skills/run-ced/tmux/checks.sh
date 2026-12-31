#!/bin/bash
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
# The checks run SLOTS at a time (default 8; they mostly wait), the next one
# starting as soon as one is done, each on its own copy of the project: they
# would share a .ced/ otherwise. Their results come in the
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
  # A page with a web link (N-159), and a folder with a one.md of its own to
  # move the other one into (N-173).
  printf '# Web\n\nSee [the site](https://example.com/a/page) here.\n' >web.md &&
  mkdir dst && echo 'the other one' >dst/one.md &&
  # Twenty lines with a changed and a deleted one, and a branch with a commit
  # to pick (N-079, N-084 and the Find-all checks).
  i=1; while [ $i -le 20 ]; do echo "row $i"; i=$((i + 1)); done >diff.txt &&
  git add -A && git -c user.email=h@h -c user.name=h commit -qm init &&
  git checkout -q -b side && sed -e 's/^row 9$/row nine/' -e 's/^row 19$/row nineteen/' diff.txt >d && mv d diff.txt &&
  git -c user.email=h@h -c user.name=h commit -qam 'side change' && git checkout -q - &&
  sed -e 's/^row 3$/row THREE/' -e '/^row 15$/d' diff.txt >d && mv d diff.txt &&
  # A remote that answers a push the way GitHub does (N-078). It lives inside
  # .git to be copied with the project.
  git init -q --bare .git/hub.git && git remote add origin /work/.git/hub.git)
cat >"$proj/.git/hub.git/hooks/post-receive" <<'EOF'
#!/bin/sh
read -r _ _ ref
b=${ref#refs/heads/}
printf '\nCreate a pull request for %s on GitHub by visiting:\n     https://github.com/someone/a-project-with-a-name/pull/new/%s\n\n' "$b" "$b"
EOF
chmod +x "$proj/.git/hub.git/hooks/post-receive"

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
#              · clip (the last copy sent to the outer terminal, its lines
#                joined with "/")
#   SNAPCMD, when set, replaces the pane capture at SNAP; PRE is a script to
#   run first, in a ced of its own on the same project. CONFIG is ced's
#   config.json, and DESKTOP=1 gives the box a desktop (run.sh).
check() {
  echo "$1" | grep -qE -- "${ONLY:-.}" || return 0
  n=$((n + 1))
  while [ "$(jobs -r | wc -l)" -ge "${SLOTS:-8}" ]; do sleep 0.2; done
  one "$(printf %03d "$n")" "$@" &
  return 0
}

# one runs a single check and leaves its result line in $results.
one() {
  id="$1"; label="$2"; mode="$3"; pat="$4"; script="$5"; conf="${6:-tmux.conf}"
  out="$scratch/out-$id-$(echo "$label" | tr -c 'a-zA-Z0-9' '-')"
  rm -rf "$out" && mkdir -p "$out"
  cp -R "$proj" "$out/proj" && cp -R "$seed" "$out/seed"
  drive() {
    TMUX_CONF="$conf" DESKTOP="${DESKTOP:-}" "$here/run.sh" "$out/proj" "$out" -text -cols 100 -rows 30 \
      -config "${CONFIG:-}" \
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
  clip) python3 -I -c 'import base64, re, sys
last = re.findall(rb"\x1b\]52;[^;]*;([A-Za-z0-9+/=]+)", open(sys.argv[1], "rb").read())[-1:]
print("/".join(base64.b64decode(b).decode() for b in last).replace("\n", "/"))' "$out/raw.bin" | grep -q -- "$pat" ;;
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

# right X Y: the same with the right button.
right() { printf '{esc}[<2{semi}%s{semi}%sM;60@{esc}[<2{semi}%s{semi}%sm' "$1" "$2" "$1" "$2"; }

# drag X1 Y1 X2 Y2: a press, a move in two steps, a release. hold is the
# same with the button still down.
hold() {
  printf '{esc}[<0{semi}%s{semi}%sM;80@{esc}[<32{semi}%s{semi}%sM;80@{esc}[<32{semi}%s{semi}%sM' "$1" "$2" "$1" "$4" "$3" "$4"
}
drag() { hold "$@"; printf ';80@{esc}[<0{semi}%s{semi}%sm' "$3" "$4"; }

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

# N-186 · a double Esc written at once: what tmux makes of a quick double tap
# while it waits out its escape-time.
check "N-186 Esc Esc in one write opens the menu" has 'Type to search commands' "$OPEN;{esc}{esc};900@SNAP;$QUIT"
check "N-186 the key after it is not a leader" has 'Menu \|Command palette' "$OPEN;{esc}{esc};900@q;900@SNAP;$QUIT"

# N-195 · an Esc with a mouse report right behind it, as when the pointer moves
# while it is pressed: the palette closes, a leader is still one, and a drag in
# the tree (one.md, row 9, onto dst/, row 4) is called off.
MOVED='{esc}[<35{semi}60{semi}20M'
check "N-195 Esc with the mouse moving closes the palette" has 'No file open' "2500@{esc}k;800@{esc}$MOVED;900@SNAP;$QUIT"
check "N-195 Esc s with the mouse moving types nothing" has ' 1  package main' "$OPEN;{esc}$MOVED;5@s;900@SNAP;$QUIT"
check "N-195 Esc with the mouse moving ends a tree drag" has 'No file open' \
  "2500@$(hold 6 9 6 4);200@{esc}{esc}[<0{semi}6{semi}4m;900@SNAP;$QUIT"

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

# N-066 · the star after the project's name (column 7 of " work ⭑")
check "N-066 click on the star asks for Recent folders (none in a fresh home)" has 'No other recent folders' \
  "2500@$(click 7 2);900@SNAP;300@{esc};$QUIT"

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
# N-010 · the pointer resting on the underlined comma (motion, no button)
check "N-010 resting on an underline shows the problem" has '│ ✗ trailing comma.*(ced)' \
  "${OPEN_BAD}{esc}[<35{semi}60{semi}12M;200@{esc}[<35{semi}45{semi}2M;900@SNAP;$QUIT"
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

# diff.txt: line 3 is changed and "row 15" is gone after line 14. A Z typed at
# the end of a check says where the caret is.
DIFF='2500@;300@{esc}p;500@diff.txt;700@{enter};1200@'
LINE='tmux -L ced capture-pane -p | tr "\n" " "' # the whole screen as one line

# N-079 · the change bar's popup, the change view behind it, and Revert.
check "N-079 a click inside the change popup opens the change view" has 'Revert change' \
  "$DIFF;$(click 37 4);900@$(click 45 6);900@SNAP;$QUIT"
check "N-079 alt+r through tmux reverts the change" has ' 3  row 3 *$' \
  "$DIFF;$(click 37 4);900@$(click 45 6);900@{esc}r;900@SNAP;$QUIT"
check "N-079 a removal reverted after a save lands in place" has ' 15  row 15 *$' \
  "$DIFF;Z;300@{esc}s;1500@$(click 37 15);900@$(click 45 17);900@{esc}r;900@SNAP;$QUIT"
SNAPCMD="$LINE"
check "N-079 right-click, Git…: the line's and the file's verbs" has 'Show change….*Blame this' \
  "$DIFF;{esc}[<2{semi}42{semi}4M;60@{esc}[<2{semi}42{semi}4m;900@$(click 48 27);900@SNAP;$QUIT"
SNAPCMD=

# N-082 · the mouse half: the bar's .* and the prompt's chip.
check "N-082 a click on the bar's .* turns regex on" has 'missing closing' \
  "$OPEN;{esc}f;400@(fmt;300@$(click 97 29);900@SNAP;$QUIT"
check "N-082 a click on the prompt's chip turns regex on" has 'regex: on' \
  "$DIFF;{esc}F;600@$(click 80 27);900@SNAP;$QUIT"

# N-084 · the diff views' toolbar by mouse, their keys through tmux.
GITP="$DIFF;{esc}g;1500@"
check "N-084 git panel: a click on split" has '3 row 3  .*3 row THREE' "$GITP$(click 87 20);900@SNAP;$QUIT"
check "N-084 git panel: a click on the down arrow" has 'Change 1 of 2' "$GITP$(click 82 20);900@SNAP;$QUIT"
check "N-084 git panel: resting on the down arrow names it" has 'Next change' \
  "$GITP{esc}[<35{semi}82{semi}20M;1200@SNAP;$QUIT"
check "N-084 git log: a click on split" has 'Diffs side by side' "$DIFF;{esc}L;1500@$(click 74 20);900@SNAP;$QUIT"
CMP="$DIFF;{down}{down};300@zz;400@{esc}k;500@saved copy;600@{enter};900@"
check "N-084 compare: a click on split" has '3 row THREE  .*3 zzrow THREE' "$CMP$(click 83 20);900@SNAP;$QUIT"
check "N-084 compare: a click on the revert chip" has 'Reverted — no differences left' "$CMP$(click 98 23);900@SNAP;$QUIT"
VIEW="$DIFF;$(click 37 4);900@$(click 45 6);900@"
check "N-084 change view: a click on Next" has '2 of 2' "$VIEW$(click 42 21);900@SNAP;$QUIT"
check "N-084 change view: a click on Side by side" has 'row 3  .*row THREE' "$VIEW$(click 55 21);900@SNAP;$QUIT"
check "N-084 change view: alt+n through tmux" has '2 of 2' "$VIEW{esc}n;900@SNAP;$QUIT"
check "N-084 change view: alt+s through tmux" has 'row 3  .*row THREE' "$VIEW{esc}s;900@SNAP;$QUIT"
PICK="$DIFF;{esc}k;500@Cherry-pick from;600@{enter};900@side;600@{enter};1500@"
check "N-084 cherry-pick: alt+d, alt+v through tmux" has 'row 9  .*row nine' "$PICK{esc}d;1200@{esc}v;900@SNAP;$QUIT"
check "N-084 cherry-pick: alt+n through tmux steps to a change" has '▸+row nine' "$PICK{esc}d;1200@{esc}n;900@SNAP;$QUIT"
# Review all is the walk; ] and [ step in it.
check "N-084 git walk: ] and [ step through the changes" has 'Change 1 of 2' \
  "$GITP$(click 20 20);900@];500@];500@[;900@SNAP;$QUIT"

# N-086 · a drag over a diff copies what it covers, and nothing else. In the
# compare and git panels that is the old side: a press on the new one edits it.
LOG="$DIFF;{esc}L;1500@"
check "N-086 git log: a drag reaches the outer clipboard" clip '^hor: .*/Aut.*/Comm.*/Commit' \
  "$LOG$(drag 46 22 60 25);1200@SNAP;$QUIT"
check "N-086 compare, side by side: only the side pressed" clip '^row 1/row 2/row THREE$' \
  "$CMP$(click 83 20);900@$(drag 5 24 20 26);1200@SNAP;$QUIT"
check "N-086 git panel, side by side: only the side pressed" clip '^row 1/row 2/row 3$' \
  "$GITP$(click 87 20);900@$(drag 38 26 44 28);1200@SNAP;$QUIT"
check "N-086 git log: a drag onto a cut row's … takes the rest of the line" clip '^commit .*(HEAD -> main)$' \
  "$LOG$(drag 43 21 99 21);1200@SNAP;$QUIT"
check "N-086 cherry-pick preview: a drag copies" clip '^row 8/-row 9$' "$PICK{esc}d;1200@$(drag 6 23 11 24);1200@SNAP;$QUIT"
check "N-086 git panel: a hunk's [+] still answers a click" has 'Stage hunk in diff.txt — done' "$GITP$(click 94 25);2000@SNAP;$QUIT"
# The colour is the default theme's "selection".
SNAPCMD='tmux -L ced capture-pane -p -e'
check "N-086 the highlight is there while the button is down" has '48;2;51;70;124m[^m]*AuthorDate' \
  "$LOG$(hold 46 22 60 25);400@SNAP;$QUIT"
check "N-086 Esc drops the highlight" lacks '48;2;51;70;124m[^m]*AuthorDate' \
  "$LOG$(drag 46 22 60 25);600@{esc};900@SNAP;$QUIT"
SNAPCMD=

# N-090 · leaving the Find-all list, and the right dock's seam.
FALL="$DIFF;{esc}F;600@row;600@{enter};900@"
check "N-090 a clicked row: the hint says esc stays" has 'esc stay' "$FALL$(click 45 12);600@SNAP;$QUIT"
check "N-090 a clicked row, Esc: the caret stays there" has 'Zrow 7' "$FALL$(click 45 12);600@{esc};600@Z;500@SNAP;$QUIT"
check "N-090 a row walked to by arrows, Esc: the caret stays there" has 'Zrow 4' "$FALL{down}{down}{down};500@{esc};600@Z;500@SNAP;$QUIT"
SNAPCMD="$LINE"
check "N-090 revert loc from Find in project returns to the first tab" has 'main.go ×.*row THREE' \
  "$DIFF;{esc}P;600@{esc}x;300@fmt.Println;600@{enter};2000@$(click 45 6);900@$(click 75 3);900@SNAP;$QUIT"
SNAPCMD=
# Without the tree the list's seam is row 2's only divider, and there is room to
# move it. The second one clicks in the text afterwards, which would close a
# list that is not pinned.
WIDE="$DIFF;{esc}t;500@{esc}F;600@row;600@{enter};900@d;900@"
check "N-090 the right dock's seam drags" divider 50 "$WIDE$(drag 39 15 52 15);900@SNAP;$QUIT"
check "N-090 a pinned list's seam drags" divider 50 \
  "$WIDE$(click 91 3);900@$(drag 39 15 52 15);900@$(click 20 20);900@SNAP;$QUIT"

# N-094 · the live prompt and the bar, by mouse and by paste.
check "N-094 a click on the prompt's cross empties it" has '1 of 1 ' \
  "$OPEN;{esc}F;600@fmtzz;400@$(click 85 25);600@Println;600@SNAP;$QUIT"
check "N-094 a paste into the prompt searches it" has '1 of 1 ' \
  "$DIFF;{esc}F;600@{esc}[200~row 9{esc}[201~;900@SNAP;$QUIT"
check "N-094 alt+c through tmux" has 'case: on' "$DIFF;{esc}F;600@row;400@{esc}c;900@SNAP;$QUIT"
check "N-094 a click on code closes the list and lands there" has 'row 9Z' "$FALL$(click 60 25);600@Z;500@SNAP;$QUIT"
check "N-094 a click on code closes the prompt and lands there" has 'row 9Z' \
  "$DIFF;{esc}F;600@row;600@$(click 60 10);600@Z;500@SNAP;$QUIT"
check "N-094 find bar: Esc goes back" has 'Zrow 1 *$' "$DIFF;{esc}f;500@row 9;600@{esc};600@Z;500@SNAP;$QUIT"
check "N-094 find bar: a click in the text, Esc: stays" has 'row 9Z' \
  "$DIFF;{esc}f;500@row;600@$(click 60 10);500@{esc};600@Z;500@SNAP;$QUIT"

# N-154 · editing in the compare pane. Its + line is on row 27, and on row 25
# once the pane shows the whole file.
EDIT="$CMP$(click 6 27);900@"
SNAPCMD='tmux -L ced display-message -p "caret #{cursor_x} #{cursor_y} #{cursor_flag}"'
check "N-154 the terminal's caret is in the pane" has 'caret 5 24 1' "$EDIT;SNAP;$QUIT"
SNAPCMD=
check "N-154 a drag in the pane selects what is typed over" has '+Qrow THREE' "$EDIT$(drag 4 25 6 25);600@Q;900@SNAP;$QUIT"
check "N-154 Esc s saves from the pane" file:diff.txt 'zzQrow THREE' "${EDIT}Q;500@{esc}s;1200@SNAP;$QUIT"
check "N-154 Esc u undoes in the pane" has '+zzrow THREE' "${EDIT}Q;900@{esc}u;900@SNAP;$QUIT"
LONG='0123456789012345678901234567890123456789012345678901234567890123456789012345678901234567890123456789TAIL'
check "N-154 a sideways swipe scrolls the pane" has '^ .*TAIL' \
  "$EDIT$LONG;400@{home};600@{esc}[<67{semi}40{semi}25M{esc}[<67{semi}40{semi}25M{esc}[<67{semi}40{semi}25M{esc}[<67{semi}40{semi}25M{esc}[<67{semi}40{semi}25M;900@SNAP;$QUIT"

# N-179 · only changed cells are sent: nothing may be left behind.
for what in menu resize junk theme; do
  SNAPCMD="sh /harness/redraw.sh $what"
  check "N-179 $what: the screen is as it was" has '^clean' "$DIFF;5000@SNAP;300@"
done
SNAPCMD=

# N-159 · a web link in a preview: opened on a desktop, copied to the outer
# terminal's clipboard where there is none, as over SSH.
WEB='3500@;300@{esc}p;900@web;900@{enter};900@{esc}v;900@'
check "N-159 no desktop: Enter on a web link copies it" clip '^https://example.com/a/page$' "$WEB{tab};500@{enter};900@SNAP;$QUIT"
check "N-159 no desktop: it says so" has 'No desktop session here' "$WEB$(click 37 5);900@SNAP;$QUIT"
DESKTOP=1
check "N-159 a click on a web link opens it" file:opened.txt '^opened https://example.com/a/page$' "$WEB$(click 37 5);900@SNAP;$QUIT"

# N-057 · the tree's right-click on book/. The menu is longer than the window, so
# a press on its ▼ goes to the end: file manager on row 26, terminal on 27.
TREEMENU="2500@$(right 6 3);900@$(click 17 30);900@"
check "N-057 Open file manager opens the folder" file:opened.txt '^opened /work/book$' \
  "$TREEMENU$(click 15 26);1200@SNAP;$QUIT"
DESKTOP=
SNAPCMD='tmux -L ced list-panes -F "#{pane_index} #{pane_current_path}"'
check "N-057 Open in terminal splits a pane in the folder clicked" has '^1 /work/book$' \
  "$TREEMENU$(click 15 27);1500@SNAP;$QUIT"
check "N-057 its menu row splits one in the open file's folder" has '^1 /work/book$' \
  "3500@;300@{esc}p;900@book/a;900@{enter};900@{esc}k;500@Open in terminal;600@{enter};1500@SNAP;$QUIT"
SNAPCMD=
CONFIG='{"copilot":"off","autosave":"off","terminal":"echo at {{DIR}} from $PWD >/work/term.txt"}'
check "N-057 a terminal command of one's own runs in the folder" file:term.txt '^at /work/book from /work/book$' \
  "$TREEMENU$(click 15 27);1500@SNAP;$QUIT"
CONFIG=

# N-173 · Move here by mouse: Copy (row 7 of a file's menu) and Move here (row 15
# of the folder's). one.md is on row 9 of the tree, two.md on 12, dst/ on 4.
MOVE1="2500@$(right 6 9);900@$(click 12 7);900@$(right 6 4);900@$(click 15 15);1200@"
check "N-173 a taken name is a question" has 'keep both' "${MOVE1}SNAP;$QUIT"
check "N-173 Yes keeps both" file:'dst/one copy.md' '^# One$' "$MOVE1$(click 54 17);1200@SNAP;$QUIT"
check "N-173 No leaves the file where it was" file:one.md '^# One$' "$MOVE1$(click 41 17);1200@SNAP;$QUIT"
check "N-173 an open tab goes with its file" file:dst/two.md '^Z# Two$' \
  "2500@;300@{esc}p;500@two.md;700@{enter};900@$(right 6 12);900@$(click 12 7);900@$(right 6 4);900@$(click 15 15);1500@$(click 37 2);500@Z;500@{esc}s;1200@SNAP;$QUIT"

# N-078 · a new branch and its first push. The receipt's buttons are on row 21.
BRANCH="$DIFF;{esc}k;500@New branch;600@{enter};900@"
check "N-078 New branch says that changes come along" has 'uncommitted changes come along' "${BRANCH}SNAP;$QUIT"
check "N-078 a bad branch name shows what git says" has "'a b' is not a valid branch name" "${BRANCH}a b;300@{enter};1200@SNAP;$QUIT"
PUSH="${BRANCH}my-feature-with-a-long-name;300@{enter};1500@{esc}k;500@Push…;600@{enter};1200@$(click 74 21);2500@"
URL='https://github.com/someone/a-project-with-a-name/pull/new/my-feature-with-a-long-name'
check "N-078 the push's link is on one row, and stays" has "│ remote: $URL  *│" "${PUSH};9000@SNAP;$QUIT"
check "N-078 a click on Copy link (recommended tmux.conf)" clip "^$URL\$" "$PUSH$(click 92 21);1200@SNAP;$QUIT" tmux.conf
check "N-078 a click on Copy link (untouched tmux)" clip "^$URL\$" "$PUSH$(click 92 21);1200@SNAP;$QUIT" tmux-default.conf
check "N-078 a key closes the receipt" lacks 'Copy link' "$PUSH{down};900@SNAP;$QUIT"
check "N-078 Show last push output brings it back" has 'Copy link' "$PUSH{down};600@{esc}k;500@last push;600@{enter};900@SNAP;$QUIT"
DESKTOP=1
check "N-078 a click on Open link" file:opened.txt "^opened $URL\$" "$PUSH$(click 76 21);1200@SNAP;$QUIT"
DESKTOP=

# N-182 · two views of the editor, 34 columns each: main.go at the left (from
# column 31), user.go at the right (from 67), the rule between them on 66.
VIEWS="$OPEN;{esc}k;500@Split editor;600@{enter};900@{esc}p;500@user.go;700@{enter};1200@"
check "N-182 Split editor right: two files beside each other" has ' 3  import "fmt" .* 3  // User is' "${VIEWS}SNAP;$QUIT"
check "N-182 a click in the left view types there" has ' 1  Zpackage main .* 1  package main' "$VIEWS$(click 37 2);500@Z;700@SNAP;$QUIT"
check "N-182 Focus other view types there" has ' 1  Zpackage main .* 1  package main' \
  "$VIEWS{esc}k;500@Focus other;600@{enter};700@Z;700@SNAP;$QUIT"
check "N-182 the wheel turns the view it is over" has ' 4  row 4 .* 1  package main' \
  "$DIFF;{esc}k;500@Split editor;600@{enter};900@{esc}p;500@user.go;700@{enter};1200@{esc}[<65{semi}40{semi}5M;900@SNAP;$QUIT"
check "N-182 setup: the tag is cut off at the right" lacks 'usrNmae' "${VIEWS}SNAP;$QUIT"
check "N-182 the rule drags" has 'usrNmae' "$VIEWS$(drag 66 9 56 9);900@SNAP;$QUIT"
check "N-182 right-click, Close split: the view clicked in stays" lacks 'User is' \
  "$VIEWS$(right 45 3);900@$(click 60 21);900@SNAP;$QUIT"
# The tab clicked goes to the right; main.go's is the second one.
check "N-182 a tab's Split editor right" has ' 3  // User is .* 3  import "fmt"' \
  "2500@;300@{esc}p;500@user.go;700@{enter};800@{esc}p;500@main.go;700@{enter};800@{esc},;700@$(right 56 1);900@$(click 60 12);900@SNAP;$QUIT"

# The other view under the pointer, without a click first. diff.txt at the left has
# its change bar at column 37 of row 4; bad.json its comma at 45 of row 2.
BESIDE="{esc}k;500@Split editor;600@{enter};900@{esc}p;500@user.go;700@{enter};1200@"
rest() { printf '{esc}[<35{semi}50{semi}15M;200@{esc}[<35{semi}%s{semi}%sM' "$1" "$2"; }
check "N-182 resting on a change bar in the other view shows the change" has '│ +row THREE ' \
  "$DIFF;$BESIDE$(rest 37 4);900@SNAP;$QUIT"
check "N-182 and leaves the keyboard where it is" has ' 1  row 1 .* 1  Zpackage main' \
  "$DIFF;$BESIDE$(rest 37 4);900@Z;700@SNAP;$QUIT"
check "N-182 a click in its popup opens the change view" has 'Revert change' \
  "$DIFF;$BESIDE$(rest 37 4);900@$(click 42 6);900@SNAP;$QUIT"
check "N-182 resting on a problem in the other view says what it is" has '✗ trailing comma' \
  "$OPEN_BAD$BESIDE$(rest 45 2);900@SNAP;$QUIT"
# Without the tree: 35 columns have no room for the blame column.
check "N-182 blame fills both views" has ' h  *row 1 .* h  package main' \
  "$DIFF;{esc}t;500@$BESIDE{esc}A;2500@SNAP;$QUIT"
check "N-182 past an open list a click in the other view goes there" has 'row Z7 ' \
  "$DIFF;$BESIDE{esc}F;600@User;600@{enter};900@$(click 42 23);900@Z;700@SNAP;$QUIT"

# Another folder and back is two restarts of ced, over state.json (the prompt holds
# the folder that is open). The rule is dragged first, so that usrNmae is in view.
AWAY="{esc}k;700@Open folder;600@{enter};700@/dst;500@{enter};2500@"
BACK="{esc}k;700@Open folder;600@{enter};700@{bs x4};500@{enter};2500@"
check "N-182 setup: the other folder has none of it" lacks 'package main' "$VIEWS${AWAY}SNAP;$QUIT"
check "N-182 a restart brings both views back, divided as they were" has ' 5  func main() .*usrNmae' \
  "$VIEWS$(drag 66 9 56 9);900@$AWAY${BACK}SNAP;$QUIT"
check "N-182 and the keyboard to the one it was in" has ' 1  Zpackage main .* 1  package main' \
  "$VIEWS$(click 37 2);900@$AWAY${BACK}Z;900@SNAP;$QUIT"
check "N-182 a page beside its source is a page again" has '│ Links  .* 1  # Links' \
  "2500@;300@{esc}p;500@links.md;700@{enter};900@{esc}v;900@{esc}k;500@Split editor;600@{enter};900@$AWAY${BACK}SNAP;$QUIT"

# Closing files with two views up. A right-click on main.go's tab has "Close other
# tabs" on row 25; user.go beside it has a Z that isn't saved, so it stays there.
CONFIG='{"autosave": "off"}'
check "N-182 Close other tabs on the file beside goes to it, and shows it once" has ' 1  Ypackage main .* 1  Zpackage main' \
  "${VIEWS}Z;500@$(right 44 1);900@$(click 55 25);900@Y;700@SNAP;$QUIT"
check "N-182 unsaved in both views is one question" has 'No file open' \
  "$OPEN;{esc}k;500@Split editor;600@{enter};900@Z;400@{esc}k;500@Close tab;700@{enter};900@{enter};900@SNAP;$QUIT"
CONFIG=
check "N-182 closing the book leaves a page that has its source beside it" has '│ Alpha  .* 1  # Alpha' \
  "$BOOK{right};700@{esc}k;500@Split editor;600@{enter};900@{esc}k;500@Focus other;600@{enter};900@{esc}k;500@Close book;700@{enter};900@SNAP;$QUIT"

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
echo "$(cat "$results"/* | grep -c ^PASS) passed, $(cat "$results"/* | grep -c ^FAIL) failed"
! grep -q ^FAIL "$results"/*
