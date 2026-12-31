// =============================================================================
// File: internal/app/pictures_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-31
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package app

import (
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"

	"github.com/rohanthewiz/ced/internal/editor"
	"github.com/rohanthewiz/ced/internal/kittyimg"
	"github.com/rohanthewiz/ced/internal/userconfig"
)

// fakeTerminal takes picture commands and answers them as a terminal does. It
// keeps what a real one would: which pictures there are and their grids.
type fakeTerminal struct {
	t *testing.T
	a *App

	mu      sync.Mutex
	log     []string // every command's keys
	grids   map[string]string
	loading string // the id of a half-sent picture
	refuse  string // the answer to uploads, "" for OK
	silent  bool
	gate    chan struct{} // when set, each write takes one
}

var picKeyRe = regexp.MustCompile(`(?:^|,)([a-zA-Z])=([^,;]*)`)

// Write implements io.Writer: one whole sequence each time.
func (f *fakeTerminal) Write(b []byte) (int, error) {
	if f.gate != nil {
		<-f.gate
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	s := string(b)
	if s == flowQuestion { // any terminal answers this one
		f.a.pics.out.flow.answered(time.Now())
		return len(b), nil
	}
	if !strings.HasPrefix(s, kittyimg.ReplyStart) || !strings.HasSuffix(s, kittyimg.ReplyEnd) {
		f.t.Errorf("not one whole command: %.60q", s)
		return len(b), nil
	}
	head, _, _ := strings.Cut(strings.TrimPrefix(s, kittyimg.ReplyStart), ";")
	head = strings.TrimSuffix(head, kittyimg.ReplyEnd)
	f.log = append(f.log, head)
	k := map[string]string{}
	for _, m := range picKeyRe.FindAllStringSubmatch(head, -1) {
		k[m[1]] = m[2]
	}
	if f.loading != "" && k["a"] != "" && k["a"] != "d" {
		f.t.Errorf("a command in the middle of an upload: %q", head)
	}
	grid := k["c"] + "x" + k["r"]
	switch k["a"] {
	case "q":
		if k["e"] != "" {
			f.answer("i=" + k["i"] + ",e=T;OK") // pictures, but no placeholders
			break
		}
		f.answer("i=" + k["i"] + ";OK")
	case "T":
		f.loading = k["i"]
		if f.refuse == "" {
			f.grids[f.loading] = grid
		}
		fallthrough
	case "":
		if k["m"] == "0" {
			answer := f.refuse
			if answer == "" {
				answer = "OK"
			}
			f.answer("i=" + f.loading + ";" + answer)
			f.loading = ""
		}
	case "p":
		if f.grids[k["i"]] == "" {
			f.answer("i=" + k["i"] + ";ENOENT:no such image")
			break
		}
		f.grids[k["i"]] = grid
	case "d":
		f.loading = ""
		delete(f.grids, k["i"])
	}
	return len(b), nil
}

// answer posts what escTty would.
func (f *fakeTerminal) answer(s string) {
	if f.silent {
		return
	}
	r, ok := kittyimg.ParseReply(s)
	if !ok {
		f.t.Errorf("bad answer %q", s)
	}
	_ = f.a.screen.PostEvent(&pictureReplyEvent{when: time.Now(), reply: r})
}

// count is how many commands so far had a key.
func (f *fakeTerminal) count(key string) (n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, l := range f.log {
		if strings.Contains(","+l+",", ","+key+",") {
			n++
		}
	}
	return n
}

// has lists the pictures in the terminal by grid.
func (f *fakeTerminal) has() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, g := range f.grids {
		out = append(out, g)
	}
	slices.Sort(out)
	return strings.Join(out, " ")
}

// pictureApp is an App with a terminal that shows pictures, cells of 10 × 20
// pixels, and a folder with some images in it.
func pictureApp(t *testing.T) (*App, *fakeTerminal) {
	t.Helper()
	root := t.TempDir()
	writePNG(t, filepath.Join(root, "wide.png"), 400, 100)
	writePNG(t, filepath.Join(root, "icon.png"), 16, 16)
	writeFileT(t, filepath.Join(root, "page.md"), "# Page\n\nSee ![the plan](wide.png) and ![ico](icon.png).\n\nBelow.\n")
	a := newTestApp(t, root)
	term := &fakeTerminal{t: t, a: a, grids: map[string]string{}}
	a.pics.how = picturesAsk
	a.pics.out = &pictureOut{w: term}
	a.pics.listen = func() {}
	a.pics.window = func() tcell.WindowSize {
		return tcell.WindowSize{Width: 120, Height: 40, PixelWidth: 1200, PixelHeight: 800}
	}
	a.pics.session, a.pics.budget = 7, pictureBudget
	return a, term
}

// writePNG writes a picture with some content.
func writePNG(t *testing.T, path string, w, h int) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.RGBA{uint8(x), uint8(y), 90, 255})
		}
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

// settlePictures draws and handles events until nothing is on its way.
func settlePictures(t *testing.T, a *App) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); ; {
		a.draw()
		p := &a.pics
		if !a.screen.HasPendingEvent() && !p.busy && p.want == nil && (len(p.sent) == 0 || p.how == picturesAsk && p.out.w.(*fakeTerminal).silent) {
			return
		}
		if time.Now().After(end) {
			t.Fatalf("still busy %v, wanting %v, %d on their way", p.busy, p.want, len(p.sent))
		}
		if a.screen.HasPendingEvent() {
			a.handleEvent(a.screen.PollEvent())
		} else {
			time.Sleep(time.Millisecond)
		}
	}
}

// pictureCells is where pictures are on the screen: for each id colour, the box
// of its cells, with a check that every cell shows the right piece.
func pictureCells(t *testing.T, a *App) string {
	t.Helper()
	w, h := a.screen.Size()
	boxes := map[int]image.Rectangle{}
	var order []int
	for y := range h {
		for x := range w {
			s, st, _ := a.screen.Get(x, y)
			if !strings.HasPrefix(s, string(rune(kittyimg.Placeholder))) {
				continue
			}
			fg, _, _ := st.Decompose()
			n := int(fg & 0xff)
			if _, ok := boxes[n]; !ok {
				boxes[n] = image.Rect(x, y, x+1, y+1)
				order = append(order, n)
			}
			b := boxes[n].Union(image.Rect(x, y, x+1, y+1))
			boxes[n] = b
			id := kittyimg.ID(uint32(a.pics.session)<<24 | uint32(n))
			if want := id.Cell(y-b.Min.Y, x-b.Min.X); s != want {
				t.Errorf("cell (%d, %d) is %+q, want %+q", x, y, s, want)
			}
		}
	}
	var out []string
	for _, n := range order {
		out = append(out, fmt.Sprintf("%dx%d", boxes[n].Dx(), boxes[n].Dy()))
	}
	return strings.Join(out, " ")
}

// halfBlocks counts the cells of the old drawing.
func halfBlocks(a *App) (n int) {
	w, h := a.screen.Size()
	for y := range h {
		for x := range w {
			if s, _, _ := a.screen.Get(x, y); s == "▀" {
				n++
			}
		}
	}
	return n
}

// TestPictureSupport pins who is asked, and how. A terminal that isn't known to
// read past the question must not get it.
func TestPictureSupport(t *testing.T) {
	for name, tc := range map[string]struct {
		mode userconfig.ImagesMode
		env  map[string]string
		want pictureHow
	}{
		"cats":            {"auto", map[string]string{"CATS_ENV": "1", "TERM": "xterm-256color"}, picturesAsk},
		"ghostty":         {"auto", map[string]string{"TERM_PROGRAM": "ghostty"}, picturesAsk},
		"kitty, ssh":      {"auto", map[string]string{"TERM": "xterm-kitty"}, picturesAsk},
		"wezterm":         {"auto", map[string]string{"TERM_PROGRAM": "WezTerm"}, picturesAskPlaceholders},
		"apple terminal":  {"auto", map[string]string{"TERM_PROGRAM": "Apple_Terminal"}, picturesNever},
		"iterm":           {"auto", map[string]string{"TERM_PROGRAM": "iTerm.app"}, picturesNever},
		"nothing known":   {"auto", nil, picturesNever},
		"tmux in ghostty": {"auto", map[string]string{"TMUX": "x", "TERM_PROGRAM": "tmux", "GHOSTTY_RESOURCES_DIR": "y"}, picturesNever},
		"on":              {"on", nil, picturesTrust},
		"off, in cats":    {"off", map[string]string{"CATS_ENV": "1"}, picturesNever},
	} {
		if got := pictureSupport(tc.mode, envOf(tc.env)); got != tc.want {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}
}

// TestImageTab_Sharp walks an image tab from half-blocks to the picture. The
// terminal is asked when there is something to show and not before.
func TestImageTab_Sharp(t *testing.T) {
	a, term := pictureApp(t)
	a.draw()
	if len(term.log) != 0 {
		t.Fatalf("sent %q with no picture to show", term.log)
	}
	a.openFile(filepath.Join(a.rootDir, "wide.png"))
	a.draw()
	if term.count("a=q") != 1 || halfBlocks(a) == 0 || pictureCells(t, a) != "" {
		t.Fatalf("%d questions, %d half-blocks, pictures %q", term.count("a=q"), halfBlocks(a), pictureCells(t, a))
	}
	settlePictures(t, a)
	_, _, w, _ := a.editorRect()
	want := fmt.Sprintf("%dx%d", w, (w*10/4+19)/20)
	if got := pictureCells(t, a); got != want || term.has() != want || halfBlocks(a) != 0 {
		t.Errorf("on screen %q, in the terminal %q, want %q; %d half-blocks left", got, term.has(), want, halfBlocks(a))
	}

	// The next frames send nothing, and leaving and coming back doesn't either.
	n := len(term.log)
	a.draw()
	a.openFile(filepath.Join(a.rootDir, "page.md"))
	a.draw()
	a.openFile(filepath.Join(a.rootDir, "wide.png"))
	settlePictures(t, a)
	if len(term.log) != n || pictureCells(t, a) != want {
		t.Errorf("sent %q again; on screen %q", term.log[n:], pictureCells(t, a))
	}
}

// TestImageTab_CoveredByAMenu: what is drawn over a picture takes its cells, and
// they come back with no word to the terminal.
func TestImageTab_CoveredByAMenu(t *testing.T) {
	a, term := pictureApp(t)
	a.openFile(filepath.Join(a.rootDir, "wide.png"))
	settlePictures(t, a)
	count := func() (n int) {
		w, h := a.screen.Size()
		for y := range h {
			for x := range w {
				if s, _, _ := a.screen.Get(x, y); strings.HasPrefix(s, string(rune(kittyimg.Placeholder))) {
					n++
				}
			}
		}
		return n
	}
	before, sent := count(), len(term.log)
	a.openInfo("Title", []string{"a box over the picture"})
	a.draw()
	during := count()
	a.closeAllModals()
	a.draw()
	if during >= before || count() != before || len(term.log) != sent {
		t.Errorf("%d cells, %d under a box, %d after it; %d commands more", before, during, count(), len(term.log)-sent)
	}
}

// TestImageTab_FallsBack: a terminal that doesn't answer, that has pictures but
// no placeholders, that refuses the picture: the half-blocks stay.
func TestImageTab_FallsBack(t *testing.T) {
	for name, set := range map[string]func(*App, *fakeTerminal){
		"never asked":     func(a *App, _ *fakeTerminal) { a.pics.how = picturesNever },
		"no answer":       func(_ *App, f *fakeTerminal) { f.silent = true },
		"no placeholders": func(a *App, _ *fakeTerminal) { a.pics.how = picturesAskPlaceholders },
		"refused":         func(_ *App, f *fakeTerminal) { f.refuse = "ENOSPC:full" },
	} {
		a, term := pictureApp(t)
		set(a, term)
		a.openFile(filepath.Join(a.rootDir, "wide.png"))
		settlePictures(t, a)
		settlePictures(t, a)
		if halfBlocks(a) == 0 || pictureCells(t, a) != "" || term.count("a=T") > 1 {
			t.Errorf("%s: %d half-blocks, pictures %q, %d uploads", name, halfBlocks(a), pictureCells(t, a), term.count("a=T"))
		}
	}
}

// TestImageTab_Resizes: a pane made a little smaller resizes the picture that is
// there; one made much smaller gets pixels to match, and the old ones go.
func TestImageTab_Resizes(t *testing.T) {
	a, term := pictureApp(t)
	writePNG(t, filepath.Join(a.rootDir, "large.png"), 2400, 600)
	a.openFile(filepath.Join(a.rootDir, "large.png"))
	settlePictures(t, a)
	first := pictureCells(t, a)

	a.sidebarWidth += 10
	a.draw()
	if got := pictureCells(t, a); got == first || got == "" || term.count("a=T") != 1 || term.count("a=p") != 1 {
		t.Errorf("%q became %q in the next frame, with %d uploads and %d resizes", first, got, term.count("a=T"), term.count("a=p"))
	}
	settlePictures(t, a)
	if term.count("a=T") != 1 {
		t.Errorf("%d uploads for a few columns less", term.count("a=T"))
	}

	a.width, a.height = 60, 40
	a.sidebarWidth = 30
	a.screen.(tcell.SimulationScreen).SetSize(60, 40)
	settlePictures(t, a)
	settlePictures(t, a)
	if got := pictureCells(t, a); term.count("a=T") != 2 || term.has() != got {
		t.Errorf("on screen %q, in the terminal %q, %d uploads", got, term.has(), term.count("a=T"))
	}
}

// TestImageTab_NewVersion: the file written anew is another picture.
func TestImageTab_NewVersion(t *testing.T) {
	a, term := pictureApp(t)
	path := filepath.Join(a.rootDir, "wide.png")
	a.openFile(path)
	settlePictures(t, a)
	writePNG(t, path, 300, 300)
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(path, later, later); err != nil {
		t.Fatal(err)
	}
	a.refreshTreeNow()
	settlePictures(t, a)
	_, _, _, h := a.editorRect()
	if got, want := pictureCells(t, a), fmt.Sprintf("%dx%d", 2*h, h); got != want || term.count("a=T") != 2 {
		t.Errorf("on screen %q, want %q; %d uploads", got, want, term.count("a=T"))
	}
}

// TestImageTab_LostByTheTerminal: a picture that is gone is sent again, a few
// times, and then the half-blocks are back for good.
func TestImageTab_LostByTheTerminal(t *testing.T) {
	a, term := pictureApp(t)
	a.openFile(filepath.Join(a.rootDir, "wide.png"))
	for i := range pictureLosses {
		settlePictures(t, a)
		if pictureCells(t, a) == "" || term.count("a=T") != i+1 {
			t.Fatalf("loss %d: pictures %q, %d uploads", i, pictureCells(t, a), term.count("a=T"))
		}
		term.mu.Lock()
		clear(term.grids)
		term.mu.Unlock()
		a.sidebarWidth++ // the resize is how it comes out
	}
	settlePictures(t, a)
	if pictureCells(t, a) != "" || halfBlocks(a) == 0 || term.count("a=T") != pictureLosses {
		t.Errorf("pictures %q, %d half-blocks, %d uploads", pictureCells(t, a), halfBlocks(a), term.count("a=T"))
	}
}

// TestPictures_Trusted: with "images": "on" there may be no answers (tmux), and
// none are waited for or asked for.
func TestPictures_Trusted(t *testing.T) {
	a, term := pictureApp(t)
	a.pics.how, term.silent = picturesTrust, true
	a.openFile(filepath.Join(a.rootDir, "wide.png"))
	settlePictures(t, a)
	if pictureCells(t, a) == "" || term.count("a=q") != 0 || term.count("q=2") == 0 {
		t.Errorf("pictures %q after %q", pictureCells(t, a), term.log)
	}
}

// TestPictures_TwoPanes: one image in both panes at two widths is two pictures,
// and they don't take each other's place frame after frame.
func TestPictures_TwoPanes(t *testing.T) {
	a, term := pictureApp(t)
	a.width = 200
	a.screen.(tcell.SimulationScreen).SetSize(200, 40)
	a.openFile(filepath.Join(a.rootDir, "page.md"))
	a.openFile(filepath.Join(a.rootDir, "wide.png"))
	a.menuSplitEditor()
	if !a.splitShown() {
		t.Skip("an image isn't shown twice")
	}
	a.split.share = 0.35
	settlePictures(t, a)
	settlePictures(t, a)
	n, got := len(term.log), pictureCells(t, a)
	if strings.Count(got, "x") != 2 {
		t.Fatalf("on screen %q, want two", got)
	}
	a.draw()
	a.draw()
	if len(term.log) != n {
		t.Errorf("a frame with nothing new sent %q", term.log[n:])
	}
}

// TestPagePictures: a markdown page shows the image under its text; the icon is
// too small to be worth a row. Before the terminal's answer the page is as it is
// in one without pictures, and the answer doesn't move what is being read.
func TestPagePictures(t *testing.T) {
	a, term := pictureApp(t)
	a.openFile(filepath.Join(a.rootDir, "page.md"))
	a.toggleMarkdownView()
	a.draw()
	before := len(a.markdownRows(a.markdownTab()))
	if term.count("a=q") != 1 {
		t.Fatalf("%d questions", term.count("a=q"))
	}
	settlePictures(t, a)
	if got := pictureCells(t, a); got != "40x5" { // its own 400 × 100 pixels
		t.Errorf("on screen %q, want 40x5", got)
	}
	if got := len(a.markdownRows(a.markdownTab())); got != before+5 {
		t.Errorf("%d rows, %d without the image", got, before)
	}

	// A click on it opens it, as one on its label does.
	ex, ey, _, _ := a.editorRect()
	row := slices.IndexFunc(a.markdownRows(a.markdownTab()), func(r editor.MDRow) bool { return r.Picture != nil })
	x, y := ex+20, ey+row+2-a.markdownTab().MDScroll
	if got := a.mdLinkAt(x, y); got != "wide.png" {
		t.Errorf("the link on the image is %q", got)
	}
	if !slices.ContainsFunc(a.mdLinkTips(), func(b buttonTip) bool { return b.rect.y == y && b.text[0] == "Open wide.png" }) {
		t.Error("the image has no label under the pointer")
	}
}

// TestPagePictures_Tag: an <img> is the same image, at the same size whatever
// width it asks for, also inside the tag that centres it.
func TestPagePictures_Tag(t *testing.T) {
	a, _ := pictureApp(t)
	writeFileT(t, filepath.Join(a.rootDir, "page.md"),
		"<p align=\"center\">\n  <img src=\"wide.png\" width=\"80\" alt=\"plan\">\n</p>\n")
	a.openFile(filepath.Join(a.rootDir, "page.md"))
	a.toggleMarkdownView()
	settlePictures(t, a)
	if got := pictureCells(t, a); got != "40x5" {
		t.Errorf("on screen %q, want 40x5", got)
	}
}

// TestPagePictures_Scrolled: scrolled half out of the pane, the rows that are
// left show the lower half.
func TestPagePictures_Scrolled(t *testing.T) {
	a, _ := pictureApp(t)
	writeFileT(t, filepath.Join(a.rootDir, "page.md"), "![p](wide.png)\n\n"+strings.Repeat("words\n\n", 60))
	a.openFile(filepath.Join(a.rootDir, "page.md"))
	a.toggleMarkdownView()
	settlePictures(t, a)
	a.markdownTab().MDScroll = 3 // the label and two rows of five
	a.draw()
	ex, ey, _, _ := a.editorRect()
	left, _ := a.markdownTab().MDLayout(100)
	id := kittyimg.ID(0)
	for _, s := range a.pics.shown {
		id = s.id
	}
	for i, want := range []string{id.Cell(2, 0), id.Cell(3, 0), id.Cell(4, 0)} {
		if got, _, _ := a.screen.Get(ex+left, ey+i); got != want {
			t.Errorf("row %d starts with %+q, want %+q", i, got, want)
		}
	}
}

// TestPagePictures_WhichImages: only files on this disk that are images; not the
// web's, a folder's, a broken one or one too large to unpack unasked.
func TestPagePictures_WhichImages(t *testing.T) {
	a, term := pictureApp(t)
	a.pics.asked = true
	a.picturesYes()
	doc := filepath.Join(a.rootDir, "docs", "page.md")
	if err := os.MkdirAll(filepath.Join(a.rootDir, "docs", "dir.png"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFileT(t, filepath.Join(a.rootDir, "bad.png"), "not a picture")
	writeFileT(t, filepath.Join(a.rootDir, "a b.png"), "")
	writePNG(t, filepath.Join(a.rootDir, "a b.png"), 100, 100)
	for dest, want := range map[string]bool{
		"../wide.png": true, "../wide.png?raw=true": true, "../a%20b.png": true,
		"https://x.dev/wide.png": false, "data:image/png;base64,AAAA": false, "file:///etc/x.png": false,
		"../bad.png": false, "dir.png": false, "../missing.png": false, "../page.md": false, "../icon.png": false, "": false,
	} {
		if _, _, _, ok := a.pagePicture(doc, dest, 80); ok != want {
			t.Errorf("%q: %v, want %v", dest, ok, want)
		}
	}
	if len(term.log) != 0 {
		t.Errorf("measuring images sent %q", term.log)
	}
}

// TestPagePictures_FileComesAndGoes: the tick finds an image that turned up, one
// that changed its shape and one that went, and the page follows.
func TestPagePictures_FileComesAndGoes(t *testing.T) {
	a, _ := pictureApp(t)
	writeFileT(t, filepath.Join(a.rootDir, "page.md"), "![p](new.png)\n\n![q](wide.png)\n")
	a.openFile(filepath.Join(a.rootDir, "page.md"))
	a.toggleMarkdownView()
	settlePictures(t, a)
	path := filepath.Join(a.rootDir, "new.png")
	for _, step := range []struct {
		do   func()
		want string
	}{
		{func() {}, "40x5"},
		{func() { writePNG(t, path, 200, 200) }, "20x10 40x5"},
		{func() { writePNG(t, path, 200, 100) }, "20x5 40x5"},
		{func() { _ = os.Remove(path) }, "40x5"},
	} {
		step.do()
		a.refreshTreeNow()
		settlePictures(t, a)
		if got := pictureCells(t, a); got != step.want {
			t.Errorf("on screen %q, want %q", got, step.want)
		}
	}
}

// TestPagePictures_FontSize: other cells, other room.
func TestPagePictures_FontSize(t *testing.T) {
	a, _ := pictureApp(t)
	a.openFile(filepath.Join(a.rootDir, "page.md"))
	a.toggleMarkdownView()
	settlePictures(t, a)
	a.pics.window = func() tcell.WindowSize {
		return tcell.WindowSize{Width: 120, Height: 40, PixelWidth: 2400, PixelHeight: 2000}
	}
	settlePictures(t, a)
	if got := pictureCells(t, a); got != "20x2" {
		t.Errorf("on screen %q, want 20x2", got)
	}
	a.pics.window = func() tcell.WindowSize { return tcell.WindowSize{Width: 120, Height: 40} }
	a.draw()
	if a.pics.cell != image.Pt(10, 20) {
		t.Errorf("a terminal that doesn't say has cells of %v", a.pics.cell)
	}
}

// TestPictureState_Trim: over the limit, what went unused longest goes first and
// what is on screen stays.
func TestPictureState_Trim(t *testing.T) {
	p := &pictureState{frame: 9, shown: map[pictureKey]*pictureSlot{}}
	add := func(name string, used uint64, px int) {
		k := pictureKey{pictureFile{path: name}, 1, 1}
		p.shown[k] = &pictureSlot{key: k, id: kittyimg.NewID(1, len(p.shown)), used: used, px: image.Pt(1000, px)}
	}
	add("oldest", 2, 5000)
	add("old", 5, 5000)
	add("on screen", 9, 5000)
	p.trim() // 60 MB
	left := map[string]bool{}
	for k := range p.shown {
		left[k.path] = true
	}
	if len(left) != 2 || left["oldest"] || len(p.doomed) != 1 {
		t.Errorf("left %v, %d to delete", left, len(p.doomed))
	}
	clear(p.shown)
	add("on screen", 9, 50_000)
	if p.trim(); len(p.shown) != 1 {
		t.Error("the picture on screen went")
	}
}

// TestPictureOut_Close: an upload under way ends at once, nothing is written
// after it, and every picture is taken out of the terminal.
func TestPictureOut_Close(t *testing.T) {
	a, term := pictureApp(t)
	out := a.pics.out
	term.silent = true
	if err := out.upload(kittyimg.NewID(7, 0), 2, 2, []byte("x"), true); err != nil {
		t.Fatal(err)
	}
	term.gate = make(chan struct{})
	done := make(chan error)
	go func() { done <- out.upload(kittyimg.NewID(7, 1), 2, 2, make([]byte, 1<<20), true) }()
	term.gate <- struct{}{}
	if out.try("x") {
		t.Error("a command went out in the middle of an upload")
	}
	closed := make(chan struct{})
	go func() { out.close(); close(closed) }()
	for !out.closed.Load() {
		time.Sleep(time.Millisecond)
	}
	close(term.gate)
	if err := <-done; !errors.Is(err, errPicturesClosed) {
		t.Errorf("the upload ended with %v", err)
	}
	<-closed
	if n := len(term.log); term.has() != "" || term.count("a=d") != 2 || n > 6 {
		t.Errorf("left %q after %d commands, %d of them deletes", term.has(), n, term.count("a=d"))
	}
	if out.try("x") {
		t.Error("something was sent after the end")
	}
	out.close() // a second time is nothing
}

// TestPictureOut_CloseDoesNotHang: a terminal that has stopped reading doesn't
// keep ced from ending.
func TestPictureOut_CloseDoesNotHang(t *testing.T) {
	_, term := pictureApp(t)
	term.gate = make(chan struct{})
	out := &pictureOut{w: term}
	go func() { _ = out.upload(kittyimg.NewID(7, 1), 2, 2, []byte("x"), true) }()
	for out.mu.TryLock() {
		out.mu.Unlock()
		time.Sleep(time.Millisecond)
	}
	start := time.Now()
	out.close()
	if d := time.Since(start); d > 10*pictureCloseWait {
		t.Errorf("took %s", d)
	}
	close(term.gate)
}

// TestPictures_ClosedBeforeTheDrain: at the end the terminal is told first and
// listened to after, or its answer would be typed at the shell's prompt. A crash,
// which has only Fini, clears up as well.
func TestPictures_ClosedBeforeTheDrain(t *testing.T) {
	src, err := os.ReadFile("app.go")
	if err != nil {
		t.Fatal(err)
	}
	tell, drain := strings.Index(string(src), "a.closePictures()"), strings.Index(string(src), "a.drainPendingInput()")
	if tell < 0 || drain < tell {
		t.Errorf("closePictures at %d, drainPendingInput at %d", tell, drain)
	}

	a, term := pictureApp(t)
	a.openFile(filepath.Join(a.rootDir, "wide.png"))
	settlePictures(t, a)
	scr := newFrameScreen(a.screen)
	scr.beforeFini = a.pics.out.close
	scr.Fini()
	if term.has() != "" {
		t.Errorf("left in the terminal: %q", term.has())
	}
}

// TestPagePictures_Copy: a selection dragged across an image has the text on both
// sides of it, and nothing of the cells in between.
func TestPagePictures_Copy(t *testing.T) {
	a, _ := pictureApp(t)
	a.openFile(filepath.Join(a.rootDir, "page.md"))
	a.toggleMarkdownView()
	settlePictures(t, a)
	tab := a.markdownTab()
	rows := a.markdownRows(tab)
	from := slices.IndexFunc(rows, func(r editor.MDRow) bool { return strings.HasPrefix(r.String(), "See") })
	to := slices.IndexFunc(rows, func(r editor.MDRow) bool { return r.String() == "Below." })
	a.mdSel = mdSelState{active: true, tab: tab, rev: tab.EditRev, width: a.mdSelLayoutWidth(),
		anchor: diffSelPos{row: from}, head: diffSelPos{row: to, col: len("Below.")}}
	if got, want := a.mdSelText(), "See ▣ the plan and ▣ ico.\n\nBelow."; got != want {
		t.Errorf("copied %q, want %q", got, want)
	}
	// From the image itself on: no empty line for it either.
	a.mdSel.anchor = diffSelPos{row: from + 2}
	if got, want := a.mdSelText(), "\nBelow."; got != want {
		t.Errorf("copied %q from the image on, want %q", got, want)
	}
}

// TestPictureOut_Tmux: every command goes wrapped.
func TestPictureOut_Tmux(t *testing.T) {
	var b strings.Builder
	out := &pictureOut{w: &b, wrap: true}
	out.try(kittyimg.NewID(1, 0).Delete())
	if got := b.String(); !strings.HasPrefix(got, "\x1bPtmux;\x1b\x1b_G") {
		t.Errorf("sent %q", got)
	}
}

// BenchmarkDraw_Picture is a frame of a large pane full of picture, as every
// event draws one.
func BenchmarkDraw_Picture(b *testing.B) {
	a := newTestApp(b, b.TempDir())
	a.width, a.height = 220, 60
	a.screen.(tcell.SimulationScreen).SetSize(220, 60)
	s := &pictureSlot{id: kittyimg.NewID(1, 0)}
	s.setKey(pictureKey{cols: 190, rows: 57})
	for b.Loop() {
		for row := range s.key.rows {
			a.paintPictureRow(s, row, 30, 1+row, 220)
		}
	}
}
