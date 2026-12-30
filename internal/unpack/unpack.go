// =============================================================================
// File: internal/unpack/unpack.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-26
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// Package unpack extracts archives: the other half of ced's Zip verb. The usual
// formats are read by the standard library, so no `unzip` / `tar` has to exist on
// the host; the rest are translated by a program that is there (tools.go).
//
//	here        .zip · .tar · .tar.gz .tgz · .tar.bz2 .tbz2 .tbz
//	            · .gz · .bz2 (one file each)
//	by a tool   .7z · .rar, in several parts too (rar.go) · .tar.xz .txz
//	            · .xz (one file)
//
// A zip can be password-protected (locked.go).
//
// An archive is a file somebody else wrote, usually fresh from a download,
// so its entry names are treated as hostile:
//
//	                  ┌─ cleanName: refuses "..", strips a leading "/"
//	entry name ──────▶│
//	                  └─ os.Root: every create goes through a handle on the
//	                     staging folder, which the OS-level walk can't leave
//
// Two layers on purpose. cleanName gives a readable refusal; os.Root is what
// still holds if a name gets past it by a route nobody thought of.
//
// NOTHING APPEARS UNTIL ALL OF IT IS THERE. Entries are written to a hidden
// staging folder beside the archive, then renamed into place in one step
// (same directory, so always the same filesystem). A truncated download or a
// full disk therefore leaves nothing behind, rather than half a folder
// wearing the finished one's name.
//
//	x.zip ─▶ .ced-extract-123/out/… ─┬─ one top-level entry ─▶ <entry>
//	                                 └─ several ────────────▶ x/
//
// That last fork is what desktop archivers do: an archive that already holds
// a single folder isn't wrapped in a second one, and one that would scatter
// loose files gets a folder of its own.
package unpack

import (
	"archive/tar"
	"archive/zip"
	"compress/bzip2"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

// Format is a kind of archive this package can extract.
type Format int

const (
	None Format = iota
	Zip
	Tar
	TarGz
	TarBz2
	Gz  // one compressed file, not an archive of several
	Bz2 // likewise

	// These the standard library can't read; see tools.go.
	SevenZip
	Rar
	TarXz
	Xz // one compressed file
)

// suffixes maps file-name endings to formats. Longest first: "x.tar.gz" must
// match before ".gz" claims it as a single compressed file.
var suffixes = []struct {
	ext    string
	format Format
}{
	{".tar.bz2", TarBz2}, {".tar.gz", TarGz}, {".tbz2", TarBz2}, {".tbz", TarBz2},
	{".tgz", TarGz}, {".tar", Tar}, {".zip", Zip}, {".bz2", Bz2}, {".gz", Gz},
	{".tar.xz", TarXz}, {".txz", TarXz}, {".7z", SevenZip}, {".rar", Rar}, {".xz", Xz},
}

// Formats names the endings for a message ("ced extracts …").
const Formats = ".zip, .tar, .tar.gz, .tar.bz2, .tar.xz, .gz, .bz2, .xz, .7z and .rar"

// split matches name's ending, returning its format and the name without it.
func split(name string) (Format, string) {
	lower := strings.ToLower(name)
	for _, s := range suffixes {
		// A bare ".zip" is a dotfile, not an archive with an empty name.
		if strings.HasSuffix(lower, s.ext) && len(name) > len(s.ext) {
			return s.format, name[:len(name)-len(s.ext)]
		}
	}
	return None, name
}

// FormatOf reads the format off a file name. By name, not content: this
// decides whether a menu row is offered, once per right-click, and a .docx
// or .jar is a zip nobody means to unpack.
func FormatOf(name string) Format {
	f, _ := split(filepath.Base(name))
	return f
}

// IsArchive reports whether Extract handles a file of this name.
func IsArchive(name string) bool { return FormatOf(name) != None }

// ErrEncrypted is a password-protected zip that no password was given for. The
// caller asks for one and calls ExtractLocked.
var ErrEncrypted = errors.New("it is password-protected")

// Result is what an extraction produced.
type Result struct {
	Path  string // the file or folder that appeared
	Files int    // regular files written
	// Skipped names entries deliberately left out: links leading outside
	// the archive's own folder, and devices / pipes. The caller says so — a
	// folder that is quietly missing something reads as complete.
	Skipped []string
}

// Extract unpacks the archive src beside itself. place picks the final,
// collision-free path for a top-level name; the caller owns the naming
// policy so extracted names collide the same way pasted ones do.
func Extract(src string, place func(base string, isDir bool) string) (Result, error) {
	return ExtractLocked(src, "", place)
}

// ExtractLocked is Extract for a zip that takes a password. The wrong one is
// ErrPassword.
func ExtractLocked(src, password string, place func(base string, isDir bool) string) (res Result, err error) {
	format, stem := split(filepath.Base(src))
	if format == None {
		return res, fmt.Errorf("not an archive ced can read (%s)", Formats)
	}
	parts := []string{src}
	if format == Rar { // rar.go
		if parts, err = rarParts(src); err != nil {
			return res, err
		}
		if whole, ok := rarStem(filepath.Base(src)); ok && len(parts) > 1 {
			stem = whole
		}
	}
	stage, err := os.MkdirTemp(filepath.Dir(src), ".ced-extract-")
	if err != nil {
		return res, err
	}
	// Ours alone, whatever happens: after a successful rename only the empty
	// shell is left in it.
	defer os.RemoveAll(stage)

	// MkdirTemp makes a private 0700 folder. The content goes one level down
	// in a folder made with ordinary permissions, since that one may become
	// the result itself.
	out := filepath.Join(stage, "out")
	if err := os.Mkdir(out, 0o777); err != nil {
		return res, err
	}
	root, err := os.OpenRoot(out)
	if err != nil {
		return res, err
	}
	defer root.Close()

	w := &writer{root: root, password: password, written: map[string]bool{}}
	if err := w.unpack(src, parts, stem, format); err != nil {
		return res, err
	}
	w.finish()

	entries, err := os.ReadDir(out)
	if err != nil {
		return res, err
	}
	from, name, isDir := out, stem, true
	switch len(entries) {
	case 0:
		return res, errors.New("it is empty")
	case 1:
		name, isDir = entries[0].Name(), entries[0].IsDir()
		from = filepath.Join(out, name)
	}
	dest := place(name, isDir)
	// Rename replaces an existing FILE silently, and place's answer can have
	// gone stale while a large archive was being read.
	if _, err := os.Lstat(dest); err == nil {
		return res, fmt.Errorf("%s already exists", filepath.Base(dest))
	}
	if err := os.Rename(from, dest); err != nil {
		return res, err
	}
	return Result{Path: dest, Files: w.files, Skipped: w.skipped}, nil
}

// writer puts entries into the staging folder.
type writer struct {
	root     *os.Root
	password string // for a zip's encrypted entries, "" when none was given
	files    int
	skipped  []string
	links    []link
	dirs     []dirTime
	// written holds the names of files this run created, to tell a tar's
	// updated entry from two names one disk can't tell apart (writeFile).
	written map[string]bool
}

// link is a symlink held back until every file is written (finish).
type link struct{ name, target string }

// dirTime is a folder's recorded time, applied last: writing into a folder
// moves its own modification time.
type dirTime struct {
	name string
	mod  time.Time
}

// unpack opens src and dispatches on its format. parts are the files the archive
// is in: src alone, unless it is a .rar in several.
func (w *writer) unpack(src string, parts []string, stem string, format Format) error {
	if format == Zip {
		zr, err := zip.OpenReader(src)
		if err != nil {
			return err
		}
		defer zr.Close()
		return w.zip(&zr.Reader)
	}
	f, err := os.Open(src)
	if err != nil {
		return err
	}
	defer f.Close()
	// The one file of a .gz, .bz2 or .xz is named after the archive, not by the
	// name a gzip header can carry: that one is whatever its author typed.
	single := func(r io.Reader) error {
		info, err := f.Stat()
		if err != nil {
			return err
		}
		return w.writeFile(stem, r, info.Mode().Perm(), info.ModTime(), false)
	}
	if len(tools[format]) > 0 {
		return throughTool(src, parts, format, func(r io.Reader) error {
			if format == Xz {
				return single(r)
			}
			return w.tar(tar.NewReader(r))
		})
	}
	var r io.Reader = f
	switch format {
	case TarGz, Gz:
		gz, err := gzip.NewReader(f)
		if err != nil {
			return err
		}
		defer gz.Close()
		r = gz
	case TarBz2, Bz2:
		r = bzip2.NewReader(f)
	}
	if format == Gz || format == Bz2 {
		return single(r)
	}
	return w.tar(tar.NewReader(r))
}

// zip writes every entry of a zip archive.
func (w *writer) zip(zr *zip.Reader) error {
	for _, f := range zr.File {
		raw := f.Name
		if !utf8.ValidString(raw) {
			raw = decodeCP437(raw)
		}
		name, err := cleanName(raw)
		if err != nil {
			return err
		}
		// Finder's own zips carry a shadow tree of resource forks here; no
		// archiver on a Mac shows it, and elsewhere it is litter.
		if name == "." || name == "__MACOSX" || strings.HasPrefix(name, "__MACOSX/") {
			continue
		}
		mode := f.Mode()
		switch {
		case mode.IsDir():
			err = w.mkdir(name, mode.Perm(), f.Modified)
		case mode&fs.ModeSymlink != 0:
			err = w.zipLink(f, name)
		case mode.IsRegular():
			var rc io.ReadCloser
			if rc, err = w.openEntry(f); err == nil {
				err = w.writeFile(name, rc, mode.Perm(), f.Modified, false)
				rc.Close()
			}
		default:
			w.skipped = append(w.skipped, name)
		}
		if errors.Is(err, ErrEncrypted) || errors.Is(err, ErrPassword) {
			return err // about the archive, whichever entry came first
		}
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	return nil
}

// openEntry opens a zip entry's content, decrypting it if need be.
func (w *writer) openEntry(f *zip.File) (io.ReadCloser, error) {
	if f.Flags&0x1 == 0 {
		return f.Open()
	}
	if w.password == "" {
		return nil, ErrEncrypted
	}
	r, err := openLocked(f, w.password)
	if err != nil {
		return nil, err
	}
	return io.NopCloser(r), nil
}

// maxLinkTarget bounds a zip symlink's stored target, which is ordinary file
// content and so could claim to be gigabytes. PATH_MAX everywhere we run.
const maxLinkTarget = 4096

// zipLink queues a symlink stored the zip way: its content is the target.
func (w *writer) zipLink(f *zip.File, name string) error {
	rc, err := w.openEntry(f)
	if err != nil {
		return err
	}
	defer rc.Close()
	target, err := io.ReadAll(io.LimitReader(rc, maxLinkTarget+1))
	if err != nil {
		return err
	}
	if len(target) > maxLinkTarget {
		return errors.New("link target is too long")
	}
	w.links = append(w.links, link{name, string(target)})
	return nil
}

// tar writes every entry of a tar stream.
func (w *writer) tar(tr *tar.Reader) error {
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if h.Typeflag == tar.TypeXGlobalHeader {
			// Metadata wearing an entry's clothes: every `git archive`
			// tarball starts with one, named pax_global_header.
			continue
		}
		name, err := cleanName(h.Name)
		if err != nil {
			return err
		}
		if name == "." {
			continue
		}
		mode := h.FileInfo().Mode().Perm()
		switch h.Typeflag {
		case tar.TypeDir:
			err = w.mkdir(name, mode, h.ModTime)
		case tar.TypeReg, tar.TypeGNUSparse:
			err = w.writeFile(name, tr, mode, h.ModTime, true)
		case tar.TypeSymlink:
			w.links = append(w.links, link{name, h.Linkname})
		case tar.TypeLink:
			// Another name for a file already unpacked, spelled from the
			// archive's top like any entry.
			var old string
			if old, err = cleanName(h.Linkname); err == nil {
				if err = w.parent(name); err == nil {
					err = w.root.Link(old, name)
				}
			}
			if err == nil {
				w.files++
			}
		default:
			w.skipped = append(w.skipped, name)
		}
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
}

// parent makes the folders above name. Archives may list a file without
// ever listing its folder.
func (w *writer) parent(name string) error {
	if dir := path.Dir(name); dir != "." {
		return w.root.MkdirAll(dir, 0o777)
	}
	return nil
}

// mkdir makes one folder with the archive's permissions, always leaving it
// usable by its owner: a folder recorded without write permission could not
// be filled, moved into place, or deleted afterwards.
func (w *writer) mkdir(name string, perm fs.FileMode, mod time.Time) error {
	if err := w.parent(name); err != nil {
		return err
	}
	if err := w.root.Mkdir(name, perm|0o700); err != nil {
		// Already made as some file's parent, or listed twice.
		if info, serr := w.root.Lstat(name); serr != nil || !info.IsDir() {
			return err
		}
	}
	w.dirs = append(w.dirs, dirTime{name, mod})
	return nil
}

// writeFile writes one regular file. updates says a repeated name REPLACES
// the earlier entry, which is how `tar -r` records a newer version.
//
// Any other clash is refused. The usual cause is an archive made on Linux
// holding "Readme" and "README", opened on a Mac whose disk takes them for
// one name; writing the second over the first would lose a file silently.
func (w *writer) writeFile(name string, r io.Reader, perm fs.FileMode, mod time.Time, updates bool) (err error) {
	if err := w.parent(name); err != nil {
		return err
	}
	if perm == 0 {
		// Some zip writers record no permissions at all. Taken literally the
		// file would be one its owner can't open.
		perm = 0o644
	}
	const flags = os.O_CREATE | os.O_EXCL | os.O_WRONLY
	f, err := w.root.OpenFile(name, flags, perm)
	if errors.Is(err, fs.ErrExist) {
		if !updates || !w.written[name] {
			return errors.New("the archive holds two entries this disk gives the same name")
		}
		if err := w.root.Remove(name); err != nil {
			return err
		}
		w.files--
		f, err = w.root.OpenFile(name, flags, perm)
	}
	if err != nil {
		return err
	}
	defer func() {
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err == nil {
			w.written[name] = true
			w.files++
			if !mod.IsZero() {
				// Best-effort: a wrong date isn't worth failing over.
				_ = w.root.Chtimes(name, mod, mod)
			}
		}
	}()
	_, err = io.Copy(f, r)
	return err
}

// finish creates the symlinks, then dates the folders.
//
// Links go last so nothing is ever written THROUGH one: an archive that
// lists "x -> /etc" and then "x/passwd" gets a plain folder x. A link whose
// target leads outside the extracted folder is skipped and reported: at best
// it points at something on the author's machine, at worst it was put there
// for the user to open.
func (w *writer) finish() {
	for _, l := range w.links {
		inside := !path.IsAbs(l.target) && filepath.IsLocal(path.Join(path.Dir(l.name), l.target))
		if !inside || w.parent(l.name) != nil || w.root.Symlink(l.target, l.name) != nil {
			w.skipped = append(w.skipped, l.name)
		}
	}
	// Deepest first, though any order works: dating a folder doesn't touch
	// its parent's time.
	for i := len(w.dirs) - 1; i >= 0; i-- {
		if d := w.dirs[i]; !d.mod.IsZero() {
			_ = w.root.Chtimes(d.name, d.mod, d.mod)
		}
	}
}

// cleanName turns an entry's name into a slash-separated path inside the
// staging folder. An absolute name is taken from the top (what tar does with
// `tar -P` backups); a name that climbs out with ".." refuses the archive,
// since no honest one contains it.
func cleanName(raw string) (string, error) {
	name := path.Clean(strings.TrimLeft(raw, "/"))
	if raw == "" || !filepath.IsLocal(name) {
		return "", fmt.Errorf("refused: entry %q points outside the archive's folder", raw)
	}
	return name, nil
}

// cp437 is the upper half of the IBM PC code page, which is what a zip name
// without the UTF-8 flag is written in. One rune per byte, so two different
// names can never become the same one.
var cp437 = []rune("ÇüéâäàåçêëèïîìÄÅÉæÆôöòûùÿÖÜ¢£¥₧ƒáíóúñÑªº¿⌐¬½¼¡«»░▒▓│┤╡╢╖╕╣║╗╝╜╛┐└┴┬├─┼╞╟╚╔╩╦╠═╬╧╨╤╥╙╘╒╓╫╪┘┌█▄▌▐▀αßΓπΣσµτΦΘΩδ∞φε∩≡±≥≤⌠⌡÷≈°∙·√ⁿ²■\u00a0")

// decodeCP437 spells a legacy zip name in UTF-8. macOS refuses to create a
// file whose name isn't valid UTF-8.
func decodeCP437(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if c := s[i]; c < 0x80 {
			b.WriteByte(c)
		} else {
			b.WriteRune(cp437[c-0x80])
		}
	}
	return b.String()
}
