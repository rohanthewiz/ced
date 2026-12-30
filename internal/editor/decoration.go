// =============================================================================
// File: internal/editor/decoration.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-07-08
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// decoration.go is the editor's span/overlay system. Decoration sources
// produce Spans (a buffer range plus a partial style override) and
// GutterMarks (a per-line glyph in the gutter's mark column); Render
// merges them over the base syntax grid each frame.
//
// The design exists so every "paint something over the code" feature —
// selection, find matches today; git diff marks and LSP diagnostics in
// later phases — goes through one merge path instead of each growing
// its own ad-hoc branch inside Render's inner loop (which is exactly
// how the pre-refactor selection/find code worked). A new overlay is a
// new DecorationSource, not a Render edit.
//
//	sources (in precedence order)          Render, per visible row
//	┌──────────────────────────┐
//	│ Tab.DecoSources (git,    │   spans   ┌──────────────────────────┐
//	│ LSP, … — phases 4/5)     ├──────────►│ base syntax styles       │
//	│ selectionSource (builtin)│           │ + line-highlight bg      │
//	│ findSource     (builtin) │   marks   │ + span deltas, in order  │
//	└──────────────────────────┘──────────►│ gutter mark column       │
//	                                       └──────────────────────────┘
//
// Later sources win where spans overlap, so the built-ins run last:
// user-interaction feedback (selection, find) must stay visible on top
// of ambient annotations like diagnostics.

package editor

import (
	"github.com/gdamore/tcell/v2"

	"github.com/rohanthewiz/ced/internal/theme"
)

// StyleDelta is a partial style override. Colors apply only when their
// Set* flag is true; attribute bits are OR-ed in. Deltas compose — a
// find-match background can land on top of an LSP underline without
// either knowing about the other — which is the property a plain
// tcell.Style replacement wouldn't give us.
type StyleDelta struct {
	FG, BG       tcell.Color
	SetFG, SetBG bool
	Bold         bool
	Italic       bool
	Underline    bool
	// ULStyle and ULColor shape and colour the underline. Zero values mean
	// a plain line in the text's own ink. Both are sent as colon-form SGR,
	// which some terminals misread, so only the app, which knows the
	// terminal, sets them (app/undercolor.go).
	ULStyle tcell.UnderlineStyle
	ULColor tcell.Color
}

// Apply layers the delta over st and returns the result.
func (d StyleDelta) Apply(st tcell.Style) tcell.Style {
	if d.SetFG {
		st = st.Foreground(d.FG)
	}
	if d.SetBG {
		st = st.Background(d.BG)
	}
	if d.Bold {
		st = st.Bold(true)
	}
	if d.Italic {
		st = st.Italic(true)
	}
	switch {
	case !d.Underline:
	case d.ULStyle != tcell.UnderlineStyleNone:
		st = st.Underline(d.ULStyle, d.ULColor)
	case st.GetUnderlineStyle() == tcell.UnderlineStyleNone:
		// A plain line adds nothing to a cell that has one already, and must
		// not flatten a diagnostic's wave under it.
		st = st.Underline(true)
	}
	return st
}

// Span is one styled buffer range: [Start, End) in the same rune-indexed,
// half-open convention selections use, so producers can hand selection or
// match ranges straight through without off-by-one adjustment.
type Span struct {
	Start, End Position
	Delta      StyleDelta
}

// colRange projects the span onto one line, returning the [start, end)
// rune-column window it covers there. ok=false when the span doesn't
// touch the line at all. lineLen caps the window on interior and start
// lines of a multi-line span (the span conceptually covers the newline,
// but there's no cell to paint for it).
func (s Span) colRange(line, lineLen int) (start, end int, ok bool) {
	if line < s.Start.Line || line > s.End.Line {
		return 0, 0, false
	}
	start = 0
	if line == s.Start.Line {
		start = s.Start.Col
	}
	end = lineLen
	if line == s.End.Line && s.End.Col < end {
		end = s.End.Col
	}
	if start >= end {
		return 0, 0, false
	}
	return start, end, true
}

// GutterMark is a per-line glyph drawn in the mark column — the single
// cell between the line numbers and the code. One mark per line; when
// several sources mark the same line, the highest-precedence (latest)
// source wins, same rule as span styling.
type GutterMark struct {
	Line  int
	Glyph rune
	FG    tcell.Color
}

// LineAnnotation is one line's worth of annotation TEXT, drawn in a
// column of its own between the line numbers and the code.
//
// It is a third primitive rather than a use of the two above because
// neither can carry it: a Span styles cells that already hold the
// user's text, and a GutterMark is a single cell. "a3f2c1 rohan 3d"
// is neither — it is text the file does not contain, and it needs
// room made for it.
type LineAnnotation struct {
	Text string
	FG   tcell.Color
	// BG, when set, fills the WHOLE column on every row of the line —
	// wrapped continuations included — so a run of lines sharing one
	// color reads as a single band (blame's "dated bands" style). The
	// zero value is tcell.ColorDefault, meaning "no band": the column
	// keeps the line's own background, which is what every annotation
	// written before this field existed expects.
	BG tcell.Color
}

// AnnotationSource is a DecorationSource that also owns an annotation
// column. Width is in cells and is the SAME for every line of a render
// (the source reports what its widest row needs), because a column
// whose width tracked the visible rows would shift the code sideways
// as the user scrolled — the one thing a reader's eye cannot forgive.
//
// Only the first source offering a non-zero width is honored. The
// column is a place, not a stack: two sources splitting it would each
// get a fraction of the room they measured themselves against, and
// both would render elided nonsense.
type AnnotationSource interface {
	DecorationSource
	Annotations(t *Tab, th theme.Theme, firstLine, lastLine int) (width int, byLine map[int]LineAnnotation)
}

// collectAnnotations returns the annotation column for the visible
// window: its width and the per-line text. Zero width means no column,
// which is the state every tab is in until a source says otherwise —
// so a build with no annotation source renders exactly as it did
// before this primitive existed.
func (t *Tab) collectAnnotations(th theme.Theme, firstLine, lastLine int) (int, map[int]LineAnnotation) {
	for _, src := range t.DecoSources {
		as, ok := src.(AnnotationSource)
		if !ok {
			continue
		}
		if w, byLine := as.Annotations(t, th, firstLine, lastLine); w > 0 {
			return w, byLine
		}
	}
	return 0, nil
}

// LineWashSource is a DecorationSource that also tints WHOLE ROWS: the
// returned colour replaces the line's background across the full width
// of the pane, past the end of the text and through the gutter, on every
// screen row of the line.
//
// A fourth primitive for the same reason LineAnnotation is a third: a
// Span can only restyle cells the buffer owns, so a span-painted region
// stops at each line's last character and a block of short lines reads
// as a ragged comb rather than a region. Merge conflicts are the first
// user — "these seven lines are the incoming side" is a statement about
// rows, not characters.
//
// The wash REPLACES the caret line's highlight rather than mixing with
// it; a source that wants the caret line told apart returns a different
// colour for it (the source can see t.Cursor). Spans still apply over
// the wash, so selection and find hits stay visible inside a washed
// region. When several sources wash one line, the later source wins.
type LineWashSource interface {
	DecorationSource
	LineWashes(t *Tab, th theme.Theme, firstLine, lastLine int) map[int]tcell.Color
}

// washedNumberInk is the line number's ink on a washed row: Muted, moved
// until it stands off the wash as far as it stands off the page. A conflict
// wash takes most of that distance (1.15:1 was left on cool-blue, N-190), and
// a wash is meant to colour the row, not to hide where in the file it is.
func washedNumberInk(th theme.Theme, wash tcell.Color) tcell.Color {
	return theme.LiftToContrast(th.Muted, wash, theme.ContrastRatio(th.Muted, th.BG))
}

// collectLineWashes gathers the row tints for the visible window. nil
// when no source washes anything, which is every tab not mid-conflict.
func (t *Tab) collectLineWashes(th theme.Theme, firstLine, lastLine int) map[int]tcell.Color {
	var out map[int]tcell.Color
	for _, src := range t.DecoSources {
		ws, ok := src.(LineWashSource)
		if !ok {
			continue
		}
		for line, c := range ws.LineWashes(t, th, firstLine, lastLine) {
			if out == nil {
				out = make(map[int]tcell.Color)
			}
			out[line] = c
		}
	}
	return out
}

// DecorationSource produces spans and gutter marks for the visible line
// window [firstLine, lastLine]. Sources are consulted once per render,
// so producers whose data is expensive to compute (git diffs, LSP
// diagnostics) should cache upstream and treat this as a cheap read.
// The theme is passed in because Tab doesn't hold one — Render receives
// it per frame, and sources need it to pick their colors.
type DecorationSource interface {
	Decorations(t *Tab, th theme.Theme, firstLine, lastLine int) ([]Span, []GutterMark)
}

// collectDecorations gathers spans and marks from every source for the
// visible window. External sources (Tab.DecoSources) run first, the
// interaction built-ins last, so precedence is: syntax < external
// annotations < word highlight < bracket pair < selection < find. See
// the file comment for why.
func (t *Tab) collectDecorations(th theme.Theme, firstLine, lastLine int) ([]Span, []GutterMark) {
	var spans []Span
	var marks []GutterMark
	sources := make([]DecorationSource, 0, len(t.DecoSources)+5)
	sources = append(sources, t.DecoSources...)
	// The word highlight and the bracket pair are ambient — they answer
	// questions the user didn't ask — so they run ahead of both
	// interaction built-ins and lose every overlap to them. Between the
	// two, the bracket pair wins: it marks two specific cells the caret
	// points at, where the wash marks everything that merely shares a
	// name. (They cannot actually collide — a bracket is not a word
	// rune — but the order should say what we would want if they could.)
	if t.idle { // see RenderIdle
		sources = append(sources, symbolUseSource{}, selectionSource{}, findSource{})
	} else {
		sources = append(sources, wordHighlightSource{}, symbolUseSource{}, bracketSource{}, selectionSource{}, findSource{})
	}
	for _, src := range sources {
		s, m := src.Decorations(t, th, firstLine, lastLine)
		spans = append(spans, s...)
		marks = append(marks, m...)
	}
	return spans, marks
}

// -----------------------------------------------------------------------------
// Built-in sources — the two pre-existing overlays, migrated onto the
// span system to prove the design carries real weight.
// -----------------------------------------------------------------------------

// selectionSource emits one span covering the active selection.
type selectionSource struct{}

// Decorations returns one background span per caret's selection, culled
// to the visible window. Iterating AllCarets rather than just the
// primary is what makes a multi-caret "select next occurrence" show all
// of its matches — each caret carries its own anchor.
func (selectionSource) Decorations(t *Tab, th theme.Theme, firstLine, lastLine int) ([]Span, []GutterMark) {
	if !t.HasSelection() && !t.HasCarets() {
		return nil, nil
	}
	var spans []Span
	for _, c := range t.AllCarets() {
		if !c.HasSelection() {
			continue
		}
		start, end := PosOrdered(c.Anchor, c.Cursor)
		if end.Line < firstLine || start.Line > lastLine {
			continue
		}
		spans = append(spans, Span{
			Start: start,
			End:   end,
			Delta: StyleDelta{SetBG: true, BG: th.Selection},
		})
	}
	return spans, nil
}

// findSource emits one span per visible find match. The current match
// (FindIndex) gets the louder FindCurrent treatment — background plus
// inverted foreground — so the eye lands on it among the soft tints.
type findSource struct{}

// Decorations converts the tab's cached match list into spans, culled
// to the visible window so a 10k-match query doesn't cost anything for
// the 40 rows actually on screen.
func (findSource) Decorations(t *Tab, th theme.Theme, firstLine, lastLine int) ([]Span, []GutterMark) {
	if len(t.FindMatches) == 0 {
		return nil, nil
	}
	var spans []Span
	for i, m := range t.FindMatches {
		if m.Line < firstLine || m.Line > lastLine {
			continue
		}
		delta := StyleDelta{SetBG: true, BG: th.FindMatch}
		if i == t.FindIndex {
			delta = StyleDelta{SetBG: true, BG: th.FindCurrent, SetFG: true, FG: th.BG}
		}
		spans = append(spans, Span{
			Start: Position{Line: m.Line, Col: m.Col},
			End:   Position{Line: m.Line, Col: m.Col + m.Width},
			Delta: delta,
		})
	}
	return spans, nil
}
