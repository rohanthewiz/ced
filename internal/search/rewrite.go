// =============================================================================
// File: internal/search/rewrite.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-25
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// rewrite.go is the engine behind plugin RECIPES: an ordered list of
// find/replace steps, saved in a plugin.json, run over the project. This
// package compiles the steps and says which lines would change; showing
// them and writing them is app/recipes.go.
//
// Three decisions shape it.
//
// THE LINE IS THE UNIT. Every matcher in ced works within one line, so the
// steps compose per line and nothing wider is ever needed:
//
//	"var x = get_name"
//	     │ step 1  \bget_(\w+) → Get${1}
//	     ▼
//	"var x = Getname"
//	     │ step 2  \bvar x\b → var fn        (sees step 1's OUTPUT)
//	     ▼
//	"var fn = Getname"        one Change{Before, After}, however many hits
//
// That makes a Change something a person can review, strike off, and have
// verified before it is written — "is the line still Before?" is the whole
// staleness question. Per-hit edits could not offer that: a second step's
// hits exist only in text no file holds.
//
// STEPS ARE STRICT BY DEFAULT — regex, and case-sensitive, unlike the find
// bar's case-insensitive substring. The bar's default suits a query typed
// while watching the hits; a recipe is written once and run later over
// files nobody is looking at, where `id` quietly matching `ID` is damage.
//
// MISTAKES ARE CAUGHT AT COMPILE, not in the diff. RE2 expands a reference
// to a group that isn't there to NOTHING, so `$1_x` (which names a group
// "1_x") deletes text in every file it touches. NewRewriter refuses it,
// and a missing "replace", with a message that names the step.
package search

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/rohanthewiz/ced/internal/editor"
)

// Step is one find/replace of a recipe, as written in a plugin.json.
type Step struct {
	Find string `json:"find"`
	// Replace is a pointer so a MISSING key is an error rather than "delete
	// every match": the likely cause is a typo ("with", "replacement"), and
	// an explicit "" still says delete.
	Replace *string `json:"replace"`

	Literal    bool `json:"literal,omitempty"`    // Find and Replace are plain text
	IgnoreCase bool `json:"ignoreCase,omitempty"` // default is case-sensitive
	Word       bool `json:"word,omitempty"`       // whole words only, the find bar's |W|
}

// Rewriter is a compiled recipe. Read-only after NewRewriter, so one is
// shared by every worker of a scan (editor.Matcher's own contract).
type Rewriter struct {
	steps []compiledStep
}

// compiledStep pairs a step's matcher with its replacement text.
type compiledStep struct {
	match    *editor.Matcher
	template string
}

// NewRewriter compiles steps, refusing any that could not do what it says.
// Errors name the step by its 1-based position — a recipe has no other
// handle on one — and read as the tail of a "plugin.json: …" message.
func NewRewriter(steps []Step) (*Rewriter, error) {
	if len(steps) == 0 {
		return nil, errors.New("no steps")
	}
	rw := &Rewriter{}
	for i, s := range steps {
		fail := func(format string, args ...any) error {
			return fmt.Errorf("step %d: %s", i+1, fmt.Sprintf(format, args...))
		}
		if s.Find == "" {
			return nil, fail(`"find" is empty`)
		}
		if s.Replace == nil {
			return nil, fail(`"replace" is missing (use "" to delete the match)`)
		}
		if strings.Contains(s.Find, "\n") {
			// It would compile and then never match: the scan hands the
			// matcher one line at a time.
			return nil, fail(`"find" can't contain a line break — matching is per line`)
		}
		opts := editor.FindOptions{
			CaseSensitive: !s.IgnoreCase,
			WholeWord:     s.Word,
			Regex:         !s.Literal,
		}
		if err := editor.FindQueryError(s.Find, opts); err != nil {
			return nil, fail("bad regex %q: %v", s.Find, err)
		}
		m, err := editor.NewMatcher(s.Find, opts)
		if err != nil {
			return nil, fail("%v", err)
		}
		if !s.Literal {
			if bad := unknownGroup(s.Find, *s.Replace); bad != "" {
				hint := ""
				if gluedGroup.MatchString(bad) {
					hint = " (write ${1}x when a letter, digit or _ follows a group)"
				}
				return nil, fail("%q names a group %q doesn't have%s", bad, s.Find, hint)
			}
		}
		rw.steps = append(rw.steps, compiledStep{match: m, template: *s.Replace})
	}
	return rw, nil
}

// templateRef matches one reference in a regexp.Expand template: `$$`, a
// braced `${name}`, or a bare `$name`, whose name is the LONGEST run of
// letters, digits and underscores — the rule that makes `$1_x` a trap.
var templateRef = regexp.MustCompile(`\$(?:\$|\{([\pL\p{Nd}_]+)\}|([\pL\p{Nd}_]+))`)

// gluedGroup spots the `$1x` mistake among the unknown references — a
// number run into the text after it — which earns a hint the others don't.
var gluedGroup = regexp.MustCompile(`^\$\d+[\pL_]`)

// unknownGroup returns the first reference in template that names no group
// of pattern, spelled as written, or "" when every one resolves. pattern
// has already compiled.
func unknownGroup(pattern, template string) string {
	re, err := regexp.Compile(pattern)
	if err != nil {
		return ""
	}
	for _, m := range templateRef.FindAllStringSubmatch(template, -1) {
		name := m[1] + m[2]
		if name == "" {
			continue // $$, a literal dollar
		}
		if n, err := strconv.Atoi(name); err == nil {
			if n > re.NumSubexp() {
				return m[0]
			}
			continue
		}
		if re.SubexpIndex(name) < 0 {
			return m[0]
		}
	}
	return ""
}

// Line runs every step over one line, each on the output of the one
// before, and returns the result.
//
// A replacement may itself introduce line breaks (adding a line is a fair
// thing to script), so from then on the text is several lines and a later
// step runs on each: `^` and `$` keep meaning what they mean everywhere
// else in ced.
func (rw *Rewriter) Line(raw string) string {
	text := raw
	for _, s := range rw.steps {
		if !strings.Contains(text, "\n") {
			text = s.match.ReplaceLine(text, s.template)
			continue
		}
		parts := strings.Split(text, "\n")
		for i := range parts {
			parts[i] = s.match.ReplaceLine(parts[i], s.template)
		}
		text = strings.Join(parts, "\n")
	}
	return text
}

// Change is one line a recipe would rewrite.
type Change struct {
	Path   string // absolute
	Line   int    // 0-based
	Before string // the line as scanned — what must still be there to apply
	After  string // what it becomes; may hold line breaks
}

// RewriteOptions configures one recipe scan. The zero value uses the text
// search's own limits.
type RewriteOptions struct {
	Limit        int
	MaxFileBytes int64
	// Buffers holds the unsaved text of open files by absolute path, read
	// INSTEAD of the file: the edit will land in that buffer, so lines
	// numbered against the disk copy would be the wrong lines.
	Buffers map[string]string
}

// Rewrite scans paths (relative to rootDir) and returns every line rw
// would change, by path then line, and whether the limit cut the answer
// short. It writes nothing. Unreadable, binary and oversize files are
// skipped, by Project's rules and for Project's reasons.
func Rewrite(rootDir string, paths []string, rw *Rewriter, opts RewriteOptions) (changes []Change, truncated bool) {
	if rw == nil || len(paths) == 0 {
		return nil, false
	}
	limit := opts.Limit
	if limit <= 0 {
		limit = DefaultLimit
	}
	maxBytes := opts.MaxFileBytes
	if maxBytes <= 0 {
		maxBytes = DefaultMaxFileBytes
	}
	out := scanFiles(rootDir, paths, func(path string) []Change {
		var buf *editor.Buffer
		if text, open := opts.Buffers[path]; open {
			buf = editor.NewBuffer(text)
		} else if buf = readSearchable(path, maxBytes); buf == nil {
			return nil
		}
		var found []Change
		for i, line := range buf.Lines {
			if after := rw.Line(line); after != line {
				found = append(found, Change{Path: path, Line: i, Before: line, After: after})
			}
		}
		return found
	})
	sort.Slice(out, func(i, j int) bool {
		if out[i].Path != out[j].Path {
			return out[i].Path < out[j].Path
		}
		return out[i].Line < out[j].Line
	})
	if len(out) > limit {
		return out[:limit], true
	}
	return out, false
}
