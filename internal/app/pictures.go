// =============================================================================
// File: internal/app/pictures.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-31
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// pictures.go draws images with real pixels where the terminal can (N-183): the
// image tab, and the images on a markdown page. Everywhere else the tab keeps
// its coloured half-blocks and a page its ▣ links.
//
// How a picture gets on a screen that tcell owns is explained in package
// kittyimg: its pixels are sent once, past tcell, and what is drawn each frame
// are ordinary cells that name it. This file decides when.
//
//	frame     wants file F in 60 × 20 cells
//	  │         the terminal has it so ─────────────▶ paint the cells
//	  │         it has F in another size ──▶ resize ─▶ paint the cells
//	  │         it hasn't ─▶ half-blocks, or blanks on a page, and after the frame:
//	  ▼
//	goroutine decode, scale, PNG, send ··▶ terminal ··▶ "OK" ─▶ next frame has it
//
// Decisions:
//
//   - THE TERMINAL IS ASKED, NOT GUESSED AT, and not before there is a picture
//     to show. An old cats, or one whose cathost wasn't restarted, looks from
//     the environment like one that can. What the environment does say is who
//     may be asked: Apple's Terminal prints a question it doesn't know on the
//     screen. The names are undercolor.go's, for the same reasons.
//
//   - PLACEHOLDERS HAVE TO BE THERE TOO. WezTerm shows pictures and doesn't know
//     placeholders, so its plain OK would fill the pane with odd characters. A
//     terminal not known to have them is asked for them by name, and will be
//     believed the day it says yes.
//
//   - "OK" COMES BEFORE THE FIRST CELL. The cells of a picture the terminal
//     doesn't have yet are blank, and one it refuses would stay blank. So the
//     half-blocks stay until it has said that it has it.
//
//   - ONE UPLOAD AT A TIME, OFF THE LOOP, and only what the last frame wanted.
//     While a border is dragged each frame wants another size; what is on its
//     way arrives in an old one and is resized, which takes no pixels.
//
//   - FRAMES GO IN BETWEEN. An upload is many short writes, no faster than they
//     arrive (pictureflow.go), and tcell writes a frame in one, so typing goes on
//     while a photo is on its way. Other picture commands can't go in between (the
//     protocol's rule), hence the lock in pictureOut and the "try" in everything
//     the main loop sends.
//
//   - TMUX is asked nothing: it passes pictures on when allow-passthrough is
//     set, but not the answers. "images": "on" is how to say that it is.

package app

import (
	"errors"
	"image"
	"io"
	"maps"
	"math/rand/v2"
	"os"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gdamore/tcell/v2"

	"github.com/rohanthewiz/ced/internal/crash"
	"github.com/rohanthewiz/ced/internal/editor"
	"github.com/rohanthewiz/ced/internal/kittyimg"
	"github.com/rohanthewiz/ced/internal/userconfig"
)

const (
	// pictureKeep is how many bytes of pixels ced leaves in the terminal, so that
	// going back to a picture is instant. cats holds 64 MB for a pane and then
	// drops the oldest itself; staying under that keeps it ced's choice.
	pictureKeep = 48 << 20
	// pictureKeepCount bounds the same by number: the ids run out at 240.
	pictureKeepCount = 100

	// pictureBudget is the most one picture may weigh as it is sent, and
	// pictureBudgetSSH the same over ssh, where it is what the reader waits for
	// before a photo is sharp. Only photos come near either.
	pictureBudget    = 6 << 20
	pictureBudgetSSH = 3 << 19 // 1.5 MB

	// pagePictureRows is the tallest an image is on a markdown page. A page is
	// for reading; the whole pane is one click away.
	pagePictureRows = 24
	// pagePictureMinRows is the shortest. A badge or an icon is less than that,
	// and says as much as a label.
	pagePictureMinRows = 2
	// pagePictureMaxPixels keeps a page from having a huge picture unpacked just
	// because it mentions one.
	pagePictureMaxPixels = 64_000_000

	// pictureLosses is how often a picture is sent again after the terminal lost
	// it. More than this and it has no room for it.
	pictureLosses = 3
)

// pictureHow is what is done to find out whether the terminal shows pictures.
type pictureHow int

const (
	picturesNever pictureHow = iota
	picturesAsk              // known to have placeholders if it has pictures
	picturesAskPlaceholders
	picturesTrust // the user says so
)

// pictureSupport turns the "images" mode into how to go about it.
func pictureSupport(mode userconfig.ImagesMode, env func(string) string) pictureHow {
	switch mode {
	case userconfig.ImagesOff:
		return picturesNever
	case userconfig.ImagesOn:
		return picturesTrust
	}
	switch underlineColorTerminal(env) {
	case "cats", "kitty", "ghostty", "rio":
		return picturesAsk
	case "wezterm":
		return picturesAskPlaceholders
	}
	return picturesNever
}

// pictureFile names an image's pixels: a file, as it was at some time.
type pictureFile struct {
	path string
	mod  int64
}

// pictureKey is an image at a size in cells.
type pictureKey struct {
	pictureFile
	cols, rows int
}

// pictureSlot is an image in the terminal, or on its way there.
type pictureSlot struct {
	key pictureKey
	id  kittyimg.ID
	// box is the place in pixels it was made for, px what was sent and whole
	// whether that is every pixel the file has.
	box, px image.Point
	whole   bool
	// written and answered are the two halves of having arrived. The answer can
	// overtake the news that the last piece is out.
	written, answered bool
	used              uint64   // the last frame it was in
	cells             []string // its cells, row by row
}

// pictureWant is an image that a frame had no picture for.
type pictureWant struct {
	key  pictureKey
	box  image.Point
	load func() (image.Image, error)
}

// pictureInfo is what a page needs to know about an image file. No size means
// that it can't be shown.
type pictureInfo struct {
	stamp editor.DiskStamp
	size  image.Point
}

// pictureState is the App's part of it all. The zero value shows no pictures,
// which is what an App built in a test does.
type pictureState struct {
	how    pictureHow
	out    *pictureOut
	listen func()                      // have answers posted from now on
	window func() (w tcell.WindowSize) // the window, in cells and pixels
	budget int

	asked bool
	query kittyimg.ID // the question's number
	yes   bool
	cell  image.Point // a cell in pixels

	session byte // the ids' top byte
	nextID  int
	frame   uint64

	shown  map[pictureKey]*pictureSlot  // ready to be painted
	sent   map[kittyimg.ID]*pictureSlot // not arrived yet
	busy   bool                         // an upload is running
	want   *pictureWant                 // the first of this frame's
	doomed []kittyimg.ID                // to be deleted when the line is free
	bad    map[pictureFile]bool         // can't be read, or was refused
	lost   map[pictureFile]int

	files map[string]pictureInfo // the image files pages mention
	pages map[string]bool        // the pages that mention any
}

// pictureSentEvent says that an upload is written out, or why it isn't.
type pictureSentEvent struct {
	when time.Time
	slot *pictureSlot
	px   image.Point
	all  bool
	err  error
}

// When satisfies tcell.Event.
func (e *pictureSentEvent) When() time.Time { return e.when }

// pictureReplyEvent is an answer from the terminal.
type pictureReplyEvent struct {
	when  time.Time
	reply kittyimg.Reply
}

// When satisfies tcell.Event.
func (e *pictureReplyEvent) When() time.Time { return e.when }

// initPictures connects the feature to the terminal behind scr. Nothing is sent
// yet.
func (a *App) initPictures(scr *frameScreen) {
	tty, ok := scr.Tty()
	if !ok {
		return
	}
	p := &a.pics
	p.out = &pictureOut{w: tty, wrap: hostEnv("TMUX") != ""}
	p.session = byte(1 + rand.IntN(255))
	p.budget = pictureBudget
	if hostEnv("SSH_CONNECTION") != "" || hostEnv("SSH_TTY") != "" {
		p.budget = pictureBudgetSSH
	}
	p.window = func() tcell.WindowSize {
		ws, _ := tty.WindowSize()
		return ws
	}
	p.listen = func() {
		if e, ok := tty.(*escTty); ok {
			e.onReply(func(r kittyimg.Reply) {
				postResult(scr, &pictureReplyEvent{when: time.Now(), reply: r})
			})
			e.onAnswer(func() { p.out.flow.answered(time.Now()) })
		}
	}
	// Close comes by closePictures; a crash comes only by Fini.
	scr.beforeFini = p.out.close
}

// closePictures ends it, before the terminal's last words are read.
func (a *App) closePictures() {
	if a.pics.out != nil {
		a.pics.out.close()
	}
}

// picturesReady reports whether the terminal shows pictures. The first call asks
// it, so call it only with a picture to show.
func (a *App) picturesReady() bool {
	p := &a.pics
	if p.asked || p.how == picturesNever || p.out == nil {
		return p.yes
	}
	p.asked = true
	p.listen()
	if p.how == picturesTrust {
		a.picturesYes()
		return true
	}
	p.query = p.newID()
	q := p.query.Query()
	if p.how == picturesAskPlaceholders {
		q = p.query.QueryPlaceholders()
	}
	p.out.try(q)
	return false
}

// picturesYes is the terminal, or the user, saying that it does.
func (a *App) picturesYes() {
	p := &a.pics
	p.yes = true
	p.shown = map[pictureKey]*pictureSlot{}
	p.sent = map[kittyimg.ID]*pictureSlot{}
	p.bad = map[pictureFile]bool{}
	p.lost = map[pictureFile]int{}
	p.measure()
}

// measure reads how many pixels a cell has, and reports whether that changed. A
// terminal that won't say gets the usual shape, twice as high as wide.
func (p *pictureState) measure() bool {
	ws, was := p.window(), p.cell
	p.cell = image.Pt(10, 20)
	if ws.Width > 0 && ws.Height > 0 && ws.PixelWidth >= ws.Width && ws.PixelHeight >= ws.Height {
		p.cell = image.Pt(ws.PixelWidth/ws.Width, ws.PixelHeight/ws.Height)
	}
	return p.cell != was
}

// newID is a number no picture has.
func (p *pictureState) newID() kittyimg.ID {
	for {
		id := kittyimg.NewID(p.session, p.nextID)
		p.nextID++
		taken := p.sent[id] != nil || slices.Contains(p.doomed, id)
		for _, s := range p.shown {
			taken = taken || s.id == id
		}
		if !taken {
			return id
		}
	}
}

// -----------------------------------------------------------------------------
// A frame
// -----------------------------------------------------------------------------

// picturesFrame begins a frame.
func (a *App) picturesFrame() {
	p := &a.pics
	if !p.yes {
		return
	}
	p.frame++
	p.want = nil
	if p.measure() { // the font size: a page's images take other room now
		a.picturesChanged()
	}
}

// paintPictures draws the pictures of the tab just rendered over the room it
// left for them. Called for each pane.
func (a *App) paintPictures() {
	t := a.activeTabPtr()
	switch {
	case t == nil || a.pics.how == picturesNever:
	case t.IsImage():
		a.paintImageTab(t)
	case t.IsMarkdownView():
		a.paintPagePictures(t)
	}
}

// paintImageTab replaces the half-blocks of an image tab, once the picture is
// there. It is as large as they were.
func (a *App) paintImageTab(t *editor.Tab) {
	x, y, w, h := a.editorRect()
	if t.Image == nil || !a.picturesReady() {
		return
	}
	img := t.Image
	cols, rows := kittyimg.Grid(img.Bounds().Size(), a.pics.cell, w, h, 0)
	s := a.picture(pictureKey{pictureFile{t.Path, t.Mtime.UnixNano()}, cols, rows},
		func() (image.Image, error) { return img, nil })
	if s == nil {
		return
	}
	bg := tcell.StyleDefault.Background(a.theme.BG)
	for cy := y; cy < y+h; cy++ {
		for cx := x; cx < x+w; cx++ {
			a.screen.SetContent(cx, cy, ' ', nil, bg)
		}
	}
	for row := range rows {
		a.paintPictureRow(s, row, x+(w-cols)/2, y+(h-rows)/2+row, x+w)
	}
}

// paintPagePictures fills the rows a markdown page keeps for its images.
func (a *App) paintPagePictures(t *editor.Tab) {
	x, y, w, h := a.editorRect()
	rows := a.markdownRows(t)
	left, _ := t.MDLayout(w)
	for i := range h {
		at := t.MDScroll + i
		if at < 0 || at >= len(rows) || rows[at].Picture == nil {
			continue
		}
		r := rows[at]
		s := a.picture(pictureKey{pictureFile{r.Picture.Path, a.pics.files[r.Picture.Path].stamp.ModTime.UnixNano()},
			r.Picture.Cols, r.Picture.Rows}, func() (image.Image, error) { return loadPicture(r.Picture.Path) })
		if s != nil {
			a.paintPictureRow(s, r.PictureRow, x+left+r.PictureCol, y+i, x+w)
		}
	}
}

// paintPictureRow draws one row of a picture's cells from (x, y) on, as far as
// column end.
func (a *App) paintPictureRow(s *pictureSlot, row, x, y, end int) {
	st := tcell.StyleDefault.Foreground(tcell.PaletteColor(s.id.Color())).Background(a.theme.BG)
	for col, c := range s.cells[row*s.key.cols : (row+1)*s.key.cols] {
		if x+col >= end {
			return
		}
		a.screen.Put(x+col, y, c, st)
	}
}

// picture is the picture for key, or nil while the terminal doesn't have it,
// which is then seen to after the frame. load gets its pixels, off the main loop.
func (a *App) picture(key pictureKey, load func() (image.Image, error)) *pictureSlot {
	p := &a.pics
	if !p.yes || key.cols <= 0 || key.rows <= 0 || p.bad[key.pictureFile] {
		return nil
	}
	s := p.shown[key]
	if s == nil {
		s = p.resized(key)
	}
	box := image.Pt(key.cols*p.cell.X, key.rows*p.cell.Y)
	if s != nil {
		s.used = p.frame
	}
	if p.want == nil && (s == nil || !s.sharpIn(box)) && !p.coming(key) {
		p.want = &pictureWant{key: key, box: box, load: load}
	}
	return s
}

// sharpIn reports whether the pixels that were sent are about right for a place
// of box pixels. Some way off is fine: the terminal scales, and a border that is
// dragged would have them sent over and over.
func (s *pictureSlot) sharpIn(box image.Point) bool {
	tooFew := !s.whole && box.X > s.box.X*5/4
	tooMany := s.px.X > box.X*2
	return !tooFew && !tooMany
}

// coming reports whether an image is on its way at this size.
func (p *pictureState) coming(key pictureKey) bool {
	for _, s := range p.sent {
		if s.key == key {
			return true
		}
	}
	return false
}

// resized takes the same image at another size that this frame has no use for,
// the nearest one, and gives it this size. Which of two panes gets which is
// settled by the next frame: each then finds its own.
func (p *pictureState) resized(key pictureKey) *pictureSlot {
	var best *pictureSlot
	off := func(s *pictureSlot) int { return max(s.key.cols-key.cols, key.cols-s.key.cols) }
	for _, s := range p.shown {
		if s.key.pictureFile != key.pictureFile || s.used == p.frame {
			continue
		}
		if best == nil || off(s) < off(best) || off(s) == off(best) && s.id < best.id {
			best = s
		}
	}
	// The frame's cells go out after this, so the size is there before them.
	if best == nil || !p.out.try(best.id.Place(key.cols, key.rows)) {
		return nil
	}
	delete(p.shown, best.key)
	best.setKey(key)
	p.shown[key] = best
	return best
}

// setKey gives the slot a size, and the cells to go with it.
func (s *pictureSlot) setKey(key pictureKey) {
	s.key = key
	s.cells = make([]string, 0, key.cols*key.rows)
	for row := range key.rows {
		for col := range key.cols {
			s.cells = append(s.cells, s.id.Cell(row, col))
		}
	}
}

// picturesAfterFrame starts what the frame could have used, and clears out what
// has gone unused for longest.
func (a *App) picturesAfterFrame() {
	p := &a.pics
	if !p.yes {
		return
	}
	p.trim()
	for len(p.doomed) > 0 && p.out.try(p.doomed[0].Delete()) {
		p.doomed = p.doomed[1:]
	}
	if p.want == nil || p.busy {
		return
	}
	w := p.want
	p.want = nil
	s := &pictureSlot{id: p.newID(), box: w.box}
	s.setKey(w.key)
	p.sent[s.id], p.busy = s, true
	scr, out, budget, quiet := a.screen, p.out, p.budget, p.how == picturesTrust
	go func() {
		defer crash.Recover()
		ev := &pictureSentEvent{slot: s}
		img, err := w.load()
		if err == nil {
			var data []byte
			if data, ev.px, err = kittyimg.Encode(img, w.box, budget); err == nil {
				ev.all = ev.px.X >= img.Bounds().Dx()
				err = out.upload(s.id, w.key.cols, w.key.rows, data, quiet)
			}
		}
		ev.err, ev.when = err, time.Now()
		postResult(scr, ev)
	}()
}

// trim marks pictures for deletion, longest unused first, until what is left is
// within bounds. One that is on screen stays.
func (p *pictureState) trim() {
	size := 0
	for _, s := range p.shown {
		size += s.px.X * s.px.Y * 4
	}
	if size <= pictureKeep && len(p.shown) <= pictureKeepCount {
		return
	}
	for _, s := range slices.SortedFunc(maps.Values(p.shown), func(a, b *pictureSlot) int {
		return int(int64(a.used) - int64(b.used))
	}) {
		if s.used == p.frame || size <= pictureKeep && len(p.shown) <= pictureKeepCount {
			return
		}
		size -= s.px.X * s.px.Y * 4
		p.drop(s)
	}
}

// drop forgets a picture and has the terminal do so too.
func (p *pictureState) drop(s *pictureSlot) {
	if p.shown[s.key] == s {
		delete(p.shown, s.key)
	}
	p.doomed = append(p.doomed, s.id)
}

// -----------------------------------------------------------------------------
// Answers
// -----------------------------------------------------------------------------

// handlePictureSent takes note that an upload is over.
func (a *App) handlePictureSent(e *pictureSentEvent) {
	p, s := &a.pics, e.slot
	p.busy = false
	if e.err != nil {
		a.pictureRefused(s)
		return
	}
	s.px, s.whole, s.written = e.px, e.all, true
	if p.how == picturesTrust {
		s.answered = true
	}
	p.settle(s)
}

// handlePictureReply takes what the terminal said.
func (a *App) handlePictureReply(e *pictureReplyEvent) {
	p, r := &a.pics, e.reply
	if !p.yes {
		if r.ID == p.query && r.Err == "" && (r.Placeholders || p.how == picturesAsk) {
			a.picturesYes()
			a.picturesChanged()
		}
		return
	}
	if s := p.sent[r.ID]; s != nil {
		if r.Err != "" {
			a.pictureRefused(s)
			return
		}
		s.answered = true
		p.settle(s)
		return
	}
	if r.Err == "" {
		return
	}
	for _, s := range p.shown {
		if s.id != r.ID {
			continue
		}
		// It was there and isn't any more: something cleared the terminal, or
		// it needed the room. The next frame has it sent again.
		p.drop(s)
		if p.lost[s.key.pictureFile]++; p.lost[s.key.pictureFile] >= pictureLosses {
			a.pictureRefused(s)
		}
		return
	}
}

// settle moves a picture to those that can be painted, when both halves of its
// arrival are in. It takes the place of one that wasn't sharp enough.
func (p *pictureState) settle(s *pictureSlot) {
	if !s.written || !s.answered || p.sent[s.id] != s {
		return
	}
	delete(p.sent, s.id)
	if old := p.shown[s.key]; old != nil {
		p.drop(old)
	}
	s.used = p.frame
	p.shown[s.key] = s
}

// pictureRefused gives an image up. The tab goes on with half-blocks and a page
// closes the gap. A new version of the file is a new chance.
func (a *App) pictureRefused(s *pictureSlot) {
	p := &a.pics
	delete(p.sent, s.id)
	p.doomed = append(p.doomed, s.id)
	p.bad[s.key.pictureFile] = true
	a.picturesChanged()
}

// -----------------------------------------------------------------------------
// Markdown pages
// -----------------------------------------------------------------------------

// pagePicture is a page's question about one of its images: which file it is,
// and how many cells it takes (editor.MDPictureFunc). Only images on this disk
// are shown; ced fetches nothing.
func (a *App) pagePicture(doc, dest string, maxCols int) (path string, cols, rows int, ok bool) {
	p := &a.pics
	if p.how == picturesNever || p.out == nil || mdLinkSchemeRe.MatchString(dest) {
		return "", 0, 0, false
	}
	link, _ := splitMarkdownLink(dest)
	if !editor.IsImagePath(link) {
		return "", 0, 0, false
	}
	path = a.resolveMarkdownPath(doc, link)
	if p.pages == nil {
		p.pages, p.files = map[string]bool{}, map[string]pictureInfo{}
	}
	p.pages[doc] = true
	info, known := p.files[path]
	if !known {
		info = readPictureInfo(path)
		p.files[path] = info
	}
	if info.size == (image.Point{}) || !a.picturesReady() ||
		p.bad[pictureFile{path, info.stamp.ModTime.UnixNano()}] {
		return "", 0, 0, false
	}
	cols, rows = kittyimg.Grid(info.size, p.cell, maxCols, pagePictureRows, 1)
	return path, cols, rows, rows >= pagePictureMinRows
}

// readPictureInfo looks at a file's header.
func readPictureInfo(path string) (info pictureInfo) {
	st, err := os.Stat(path)
	if err != nil || !st.Mode().IsRegular() { // reading a fifo would block
		return info
	}
	info.stamp = editor.StampOf(st)
	f, err := os.Open(path)
	if err != nil {
		return info
	}
	defer f.Close()
	if cfg, _, err := image.DecodeConfig(f); err == nil && cfg.Width > 0 && cfg.Height > 0 &&
		cfg.Width <= pagePictureMaxPixels/cfg.Height {
		info.size = image.Pt(cfg.Width, cfg.Height)
	}
	return info
}

// loadPicture reads an image file.
func loadPicture(path string) (image.Image, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	return img, err
}

// picturesRefresh looks, with the tree's tick, whether an image on a page has
// changed, gone, or turned up.
func (a *App) picturesRefresh() {
	changed := false
	for path, info := range a.pics.files {
		var now editor.DiskStamp
		if st, err := os.Stat(path); err == nil && st.Mode().IsRegular() {
			now = editor.StampOf(st)
		}
		if now.IsZero() != info.stamp.IsZero() || !now.Same(info.stamp) {
			delete(a.pics.files, path)
			changed = true
		}
	}
	if changed {
		a.picturesChanged()
	}
}

// picturesChanged lays the pages with images out again. What holds on to a row
// of one, a selection or a picked link, goes, since the rows below an image move.
func (a *App) picturesChanged() {
	for _, t := range a.tabViews() {
		if t.IsMarkdownView() && a.pics.pages[t.Path] {
			t.InvalidateMarkdown()
			t.MDUnpickLink()
			if a.mdSel.tab == t {
				a.mdSelClear()
			}
		}
	}
}

// -----------------------------------------------------------------------------
// The line to the terminal
// -----------------------------------------------------------------------------

// errPicturesClosed ends an upload that ced's exit has overtaken.
var errPicturesClosed = errors.New("closed")

// pictureOut writes picture commands to the terminal, beside tcell. Each write
// is a whole sequence, and the terminal's file takes one write at a time, so
// neither ends up in the middle of the other's.
type pictureOut struct {
	w    io.Writer
	wrap bool // tmux is in between

	closed atomic.Bool
	flow   pictureFlow
	// mu is held for as long as an upload takes. live is what may have reached
	// the terminal and is to be cleared away at the end.
	mu   sync.Mutex
	live map[kittyimg.ID]bool
}

// write sends one sequence. The caller has the lock.
func (o *pictureOut) write(seq string) error {
	if o.wrap {
		seq = kittyimg.Tmux(seq)
	}
	_, err := io.WriteString(o.w, seq)
	return err
}

// try sends one short command, unless an upload is in the way.
func (o *pictureOut) try(seq string) bool {
	if o.closed.Load() || !o.mu.TryLock() {
		return false
	}
	defer o.mu.Unlock()
	return o.write(seq) == nil
}

// upload sends a picture, and returns when it is all written. A piece waits for
// those before it to arrive, but for a last few (pictureflow.go).
func (o *pictureOut) upload(id kittyimg.ID, cols, rows int, data []byte, quiet bool) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.live == nil {
		o.live = map[kittyimg.ID]bool{}
	}
	o.live[id] = true
	o.flow.begin()
	for seq := range id.Upload(cols, rows, data, quiet) {
		if o.closed.Load() || !o.wrap && !o.flow.room(&o.closed) {
			return errPicturesClosed
		}
		ask := !o.wrap && o.flow.ask(len(seq), time.Now())
		if err := o.write(seq); err != nil {
			return err
		}
		if ask {
			if _, err := io.WriteString(o.w, flowQuestion); err != nil {
				return err
			}
		}
	}
	return nil
}

// pictureCloseWait is how long the exit waits for an upload to notice it, and for
// the terminal's answers to what it had been asked. An upload that is stuck in a
// write is talking to a terminal that no longer listens.
const pictureCloseWait = 500 * time.Millisecond

// close ends an upload that is under way and clears ced's pictures out of the
// terminal, which would keep them for the shell that gets it back. The delete is
// also what ends a half-sent one; without it the next program's picture would
// be taken for the rest.
func (o *pictureOut) close() {
	if o.closed.Swap(true) {
		return
	}
	o.flow.poke()
	end := time.Now().Add(pictureCloseWait)
	defer o.flow.quiet(end)
	for ; !o.mu.TryLock(); time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			return
		}
	}
	defer o.mu.Unlock()
	for id := range o.live {
		if o.write(id.Delete()) != nil {
			return
		}
	}
}
