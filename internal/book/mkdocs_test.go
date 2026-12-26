// =============================================================================
// File: internal/book/mkdocs_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-26
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package book

import (
	"path/filepath"
	"strings"
	"testing"
)

// siteYML is an mkdocs.yml with what real ones have around and in the nav.
const siteYML = `site_name: x
markdown_extensions:
  - toc:
      permalink: true
  - x:
      format: !!python/name:pymdownx.superfences.fence_code_format

nav: # the order
  - Home: index.md
  # - Gone: gone.md
  - Architecture:
      - Overview: arch/index.md
      - "Mode 1 — \"solo\": one Mac": arch/solo.md   # why not
      - Deeper:
          - arch/deep.md
      - 'Don''t': arch/dont.md
  - Start: start.md
  - Web: https://example.org/a.md
  - Missing: missing.md
  - ../README.md
extra:
  - Not nav: late.md
`

// siteFiles lays out the site siteYML describes, under the given extras.
func siteFiles(extra map[string]string) map[string]string {
	files := map[string]string{
		"mkdocs.yml": siteYML, "README.md": "# Repo\n",
		"docs/index.md": "# The site\n\nSee [start](start.md).\n", "docs/start.md": "", "docs/late.md": "",
		"docs/arch/index.md": "# Arch\n", "docs/arch/solo.md": "", "docs/arch/deep.md": "# Deep down\n", "docs/arch/dont.md": "",
	}
	for k, v := range extra {
		files[k] = v
	}
	return files
}

// TestLoad_MkdocsNavOrdersASite pins the feature on the site's own folder: the
// nav's order, titles and sections, a bare path taking its page's heading,
// and a page the nav leaves out kept at the end.
func TestLoad_MkdocsNavOrdersASite(t *testing.T) {
	root := write(t, siteFiles(nil))
	docs := filepath.Join(root, "docs")
	want(t, outline(t, docs),
		"|The site|index.md",
		"Architecture|Overview|arch/index.md",
		`Architecture|Mode 1 — "solo": one Mac|arch/solo.md`,
		"Deeper|Deep down|arch/deep.md",
		"Architecture|Don't|arch/dont.md",
		"|Start|start.md",
		"|late|late.md")
	if b, _ := Load(docs); b.Nav != filepath.Join(root, "mkdocs.yml") {
		t.Errorf("Nav = %q", b.Nav)
	}
	// A folder of the site, and the repository around it.
	want(t, outline(t, filepath.Join(docs, "arch")),
		"|Arch|index.md", `Architecture|Mode 1 — "solo": one Mac|solo.md`, "Deeper|Deep down|deep.md", "Architecture|Don't|dont.md")
	if got := outline(t, root); got[0] != "|Repo|README.md" || got[1] != "|Home|docs/index.md" || got[6] != "|Start|docs/start.md" {
		t.Errorf("the repository reads as %q", got)
	}
}

// TestLoad_MkdocsNavAgainstAContentsList pins which one orders the book: the
// one that names more pages, the cover's on a tie, and always a SUMMARY.md.
func TestLoad_MkdocsNavAgainstAContentsList(t *testing.T) {
	yml := "nav:\n- B: b.md\n- A: a.md\n"
	files := map[string]string{"docs/a.md": "", "docs/b.md": "", "mkdocs.yml": yml}
	order := func(name, body string) string {
		files[name] = body
		defer delete(files, name)
		return strings.Join(outline(t, filepath.Join(write(t, files), "docs")), " ")
	}
	if got := order("docs/README.md", "# T\n\n- [Only a](a.md)\n"); got != "|T|README.md |B|b.md |A|a.md" {
		t.Errorf("a shorter list: %s", got)
	}
	if got := order("docs/README.md", "# T\n\n1. [a](a.md)\n2. [b](b.md)\n"); got != "|T|README.md |1. a|a.md |2. b|b.md" {
		t.Errorf("a list as long: %s", got)
	}
	if got := order("docs/SUMMARY.md", "- [a](a.md)\n"); got != "|a|a.md |b|b.md" {
		t.Errorf("a SUMMARY.md: %s", got)
	}
}

// TestLoad_MkdocsFoundOnlyInItsOwnRepository pins where the search ends, and
// that a file naming none of the folder's pages doesn't end it.
func TestLoad_MkdocsFoundOnlyInItsOwnRepository(t *testing.T) {
	nav := "docs_dir: \"repo/docs\"\nnav:\n  - b.md\n  - a.md\n"
	files := map[string]string{"mkdocs.yml": nav, "repo/docs/a.md": "", "repo/docs/b.md": "",
		"repo/docs/mkdocs.yaml": "nav:\n  - other.md\n"}
	want(t, outline(t, filepath.Join(write(t, files), "repo", "docs")), "|b|b.md", "|a|a.md")
	files["repo/.git/HEAD"] = ""
	want(t, outline(t, filepath.Join(write(t, files), "repo", "docs")), "|a|a.md", "|b|b.md")
}

// TestSplitYAML pins the strings a nav is written with.
func TestSplitYAML(t *testing.T) {
	for in, want := range map[string][2]string{
		`Home: index.md`:            {"Home", "index.md"},
		`index.md`:                  {"", "index.md"},
		`Section:`:                  {"Section", ""},
		`Section:  # soon`:          {"Section", ""},
		`C# in 5:30 min: a.md # x`:  {"C# in 5:30 min", "a.md"},
		`"a: b" : 'c d.md'`:         {"a: b", "c d.md"},
		`"tab\tand \u2014": x.md`:   {"tab\tand —", "x.md"},
		`'it''s': x.md`:             {"it's", "x.md"},
		`"quoted.md"`:               {"", "quoted.md"},
		`"never closed: x.md`:       {"", `"never closed: x.md`},
		`Site: https://x.org/a.md`:  {"Site", "https://x.org/a.md"},
		`"bad \q escape": x.md`:     {`bad \q escape`, "x.md"},
		``:                          {"", ""},
		`# all comment`:             {"", ""},
		`!!python/name:x.y: "z.md"`: {"!!python/name:x.y", "z.md"},
	} {
		if k, v := splitYAML(in); [2]string{k, v} != want {
			t.Errorf("splitYAML(%q) = %q, %q; want %q", in, k, v, want)
		}
	}
}

// FuzzReadNav checks that no file makes the reader fail, and that what it
// returns is always a page in some folder.
func FuzzReadNav(f *testing.F) {
	f.Add(siteYML)
	f.Add("nav:\n- a.md\n -  b.md\n- \"x\n- '': c.md\n-\n- - d.md\n")
	f.Fuzz(func(t *testing.T, src string) {
		docs, got := readNav(strings.Split(src, "\n"))
		if docs == "" {
			t.Error("no documents folder")
		}
		for _, e := range got {
			if !IsPage(e.dest) {
				t.Errorf("%q is not a page", e.dest)
			}
		}
	})
}
