// =============================================================================
// File: internal/spell/spell.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-11-16
// Copyright: 2026 Rohan Allison. All rights reserved.
// The word list, lookups and suggestions moved to github.com/rohanthewiz/spell
// on 2026-11-29 (N-146), shared with cats-todo; this file is ced's layer on it.
// =============================================================================

// Package spell is ced's struct-tag spell check: the rules for deciding
// which parts of a Go struct-tag name are words (ident.go, structtag.go),
// asked of a shared English dictionary.
//
// The dictionary itself — SCOWL's en_US expanded to ~90k forms, the
// software vocabulary in extra.txt, the case-lenient lookup, Suggest's
// ranking, the user-dictionary reader and writer — lives in
// github.com/rohanthewiz/spell, imported here as `wordlist`. It used to be a
// copy of cats-todo's internal package, and two copies meant a ranking or
// word-list fix landing twice (N-146). What stays HERE is everything that is
// about identifiers rather than English:
//
//	github.com/rohanthewiz/spell          ced/internal/spell (this package)
//	  Dictionary  Known  Has  Trusted       Dictionary{*wordlist.Dictionary}
//	  Suggest  Candidates  SuggestMax   ◄─  Load (+ ident.txt, degrades)
//	  Add  AppendWord(header)               CheckIdent  SuggestPiece  Recase
//	  en_US.txt.gz  extra.txt               TagNames  AppendWord(ced header)
//	                                        ident.txt
//
// It is deliberately a CHECKER, not a speller. There are no affix rules
// and no language model — just "is this word in the list", asked of the
// parts of a tag name the identifier splitter (ident.go) decides are
// words. All of the judgement is in that split and in which tags are read
// at all (structtag.go).
//
// # Two tiers of "known"
//
//	words   ─ SCOWL + extra.txt + ident.txt + the user's dictionaries → Known
//	trusted ─ ident.txt + the user's dictionaries                     → compound parts
//
// A word in either set is spelled correctly. The second set exists for
// the RUN-TOGETHER name ("createdat", "apikey"): splitting one into known
// pieces is what lets it pass, and SCOWL is full of three-letter words
// (pas, con, sep, rec) that would let a typo split too — "pasword" is
// "pas" + "word". So a compound piece must be a list word of four letters
// or more, or a word someone chose on purpose: the curated identifier list
// or the user's own dictionary. See ident.go.
//
// ident.txt is ced's own list: the words that only make sense inside
// identifiers — the abbreviations (addr, cfg, ctx), struct-tag options
// (omitempty) and short connectors (at, by, id) that tag names are built
// from. It is handed to the shared loader as a TRUSTED list; that tier is
// a shared-module feature only ced asks about (cats-todo checks whole
// prose words and never splits one).
package spell

import (
	_ "embed"

	wordlist "github.com/rohanthewiz/spell"
)

//go:embed ident.txt
var ident []byte

// Dictionary is the shared dictionary with ced's identifier methods on
// top (CheckIdent, SuggestPiece; ident.go). Embedding — rather than a
// named field — keeps every shared method (Known, Suggest, Add, Len…) on
// the type ced's app code already holds, so the move to the module cost
// the call sites nothing. It is safe for concurrent reads once built; Add
// is the one mutator and must not race a reader.
type Dictionary struct {
	*wordlist.Dictionary
}

// Load builds the dictionary from the shared embedded lists plus ced's
// trusted ident.txt, plus each of userFiles that exists (one word per
// line, '#' comments and blank lines ignored).
//
// A missing user file is not an error: it is the normal state of a fresh
// install. A file that exists but cannot be read is skipped and REPORTED:
// the dictionary still comes back (the embedded lists are what make the
// check useful at all, and an editor feature must degrade rather than
// vanish), with the error alongside so the caller can hold it and say why
// a word the user added is still flagged. This is where ced parts from
// cats-todo, whose Load refuses outright — the shared loader returns
// both, and each editor keeps its own policy here.
func Load(userFiles ...string) (*Dictionary, error) {
	d, err := wordlist.LoadWith([]wordlist.List{
		{Name: "ident.txt", Data: ident, Trusted: true},
	}, userFiles...)
	if d == nil {
		// Only an embedded list failing to parse gets here: a broken
		// build, with nothing to degrade to.
		return nil, err
	}
	return &Dictionary{d}, err
}

// New builds a dictionary holding exactly words and none of the embedded
// lists. It is for tests that want to say precisely which words are known
// without paying for the 90k-word gunzip; the words are plain list words,
// not trusted ones (Add them for that).
func New(words ...string) *Dictionary {
	return &Dictionary{wordlist.New(words...)}
}
