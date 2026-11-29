// =============================================================================
// File: internal/spell/userdict.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-11-16
// Copyright: 2026 Rohan Allison. All rights reserved.
// Adapted from cats-todo's internal/spell (same author). The reader, writer
// and Add moved to github.com/rohanthewiz/spell on 2026-11-29 (N-146).
// =============================================================================

// The user's own word lists. Reading one is Load's business, and teaching a
// running dictionary a word (Add) and writing it down (AppendWord) are the
// shared module's — what stays here is the one thing about the FILE that is
// ced's: the header a newly created dictionary opens with.
//
// The two halves of accepting a word go together and are deliberately not
// one call: the caller (app/spellfix.go) appends to the file first, and Adds
// to the loaded dictionary only when the write succeeded, so the list on
// disk and the list in memory cannot disagree about what was accepted.
// Add is promoted from the embedded *wordlist.Dictionary, and trusts the
// word — "acme" added makes "acmeid" pass as a compound.
package spell

import (
	wordlist "github.com/rohanthewiz/spell"
)

// dictHeader is written above the first word of a dictionary file ced
// creates. The file is meant to be opened and edited by hand — that is the
// whole point of a plain list — so it says what it is on the way in,
// rather than being a mystery file that appeared in a config directory or
// a repository.
const dictHeader = `# ced dictionary — one word per line; '#' starts a comment.
# Words listed here are never flagged by ced's struct-tag spell check.
`

// AppendWord adds word to the dictionary file at path under ced's header,
// creating the file (and the directory holding it) if it is not there yet;
// a word the file already lists, in any case, is not written twice. See
// wordlist.AppendWord for the rules.
//
// The word is written exactly as given; ced's caller lowercases an
// identifier piece first, since its capital is the camelCase convention's
// and not the word's.
func AppendWord(path, word string) error {
	return wordlist.AppendWord(path, dictHeader, word)
}
