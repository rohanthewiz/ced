// =============================================================================
// File: internal/kittyimg/pixels_test.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-31
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

package kittyimg

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math/rand/v2"
	"testing"
	"time"
)

// noise is a picture a PNG can't make small.
func noise(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	rnd := rand.New(rand.NewPCG(1, 2))
	for i := range img.Pix {
		img.Pix[i] = uint8(rnd.Uint32())
		if i%4 == 3 {
			img.Pix[i] = 255
		}
	}
	return img
}

// TestGrid pins the sizes: as large as fits, the shape kept, and no larger than
// maxScale says.
func TestGrid(t *testing.T) {
	cell := image.Pt(10, 20)
	for name, tc := range map[string]struct {
		src        image.Point
		cols, rows int
		max        float64
		c, r       int
	}{
		"fills the width":        {image.Pt(2000, 500), 100, 50, 0, 100, 13},
		"fills the height":       {image.Pt(500, 2000), 100, 50, 0, 25, 50},
		"an icon fills the pane": {image.Pt(16, 16), 100, 50, 0, 100, 50},
		"an icon at its size":    {image.Pt(16, 16), 100, 50, 1, 2, 1},
		"a page's picture":       {image.Pt(400, 200), 100, 50, 1, 40, 10},
		"one pixel wide":         {image.Pt(1, 4000), 100, 50, 0, 1, 50},
		"more cells than marks":  {image.Pt(1000, 1000), 1000, 1000, 0, 297, 149},
		"no room":                {image.Pt(10, 10), 0, 5, 0, 0, 0},
		"no picture":             {image.Point{}, 10, 5, 0, 0, 0},
	} {
		if c, r := Grid(tc.src, cell, tc.cols, tc.rows, tc.max); c != tc.c || r != tc.r {
			t.Errorf("%s: %d × %d, want %d × %d", name, c, r, tc.c, tc.r)
		}
	}
	if c, r := Grid(image.Pt(10, 10), image.Point{}, 10, 10, 0); c != 0 || r != 0 {
		t.Errorf("cells of no size gave %d × %d", c, r)
	}
}

// TestEncode_Sizes: down to the place it is shown in, squares for a tiny one,
// and in between as it is.
func TestEncode_Sizes(t *testing.T) {
	for name, tc := range map[string]struct{ src, box, want image.Point }{
		"larger":        {image.Pt(400, 200), image.Pt(100, 100), image.Pt(100, 50)},
		"as it is":      {image.Pt(80, 40), image.Pt(80, 90), image.Pt(80, 40)},
		"twice as much": {image.Pt(80, 40), image.Pt(160, 90), image.Pt(80, 40)},
		"an icon":       {image.Pt(16, 16), image.Pt(90, 80), image.Pt(80, 80)},
		"a hair":        {image.Pt(4000, 1), image.Pt(100, 100), image.Pt(100, 1)},
	} {
		src := image.NewRGBA(image.Rectangle{Max: tc.src})
		data, size, err := Encode(src, tc.box, 1<<20)
		if err != nil || size != tc.want {
			t.Errorf("%s: %v, %v, want %v", name, size, err, tc.want)
			continue
		}
		if cfg, err := png.DecodeConfig(bytes.NewReader(data)); err != nil || cfg.Width != size.X || cfg.Height != size.Y {
			t.Errorf("%s: the PNG is %d × %d (%v), said to be %v", name, cfg.Width, cfg.Height, err, size)
		}
	}
	for _, box := range []image.Point{{}, {X: 5}, {X: -1, Y: 9}} {
		if _, _, err := Encode(image.NewRGBA(image.Rect(0, 0, 4, 4)), box, 1<<20); err == nil {
			t.Errorf("a place of %v should be refused", box)
		}
	}
	if _, _, err := Encode(image.NewRGBA(image.Rectangle{}), image.Pt(9, 9), 1<<20); err == nil {
		t.Error("a picture with no pixels should be refused")
	}
}

// TestEncode_Budget: a picture that won't compress is made smaller until it is
// in the budget, its shape kept; one that is in it is left alone.
func TestEncode_Budget(t *testing.T) {
	src := noise(400, 200)
	const budget = 60_000 // it takes 240 KB as it is
	data, size, err := Encode(src, image.Pt(400, 200), budget)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) > budget || len(data) < budget/3 {
		t.Errorf("%d bytes for a budget of %d", len(data), budget)
	}
	if ratio := float64(size.X) / float64(size.Y); ratio < 1.95 || ratio > 2.05 {
		t.Errorf("%v: the shape is gone", size)
	}
	if _, size, _ := Encode(src, image.Pt(400, 200), 1<<20); size != image.Pt(400, 200) {
		t.Errorf("shrunk to %v with room to spare", size)
	}
}

// TestShrink_AveragesEverything: a pattern finer than the pixels it goes into
// comes out as its average, at a whole and at an uneven scale. Picking single
// pixels, as resizing did, would give black or white.
func TestShrink_AveragesEverything(t *testing.T) {
	src := image.NewGray(image.Rect(0, 0, 300, 120))
	for i := range src.Pix {
		src.Pix[i] = uint8((i%300 + i/300) % 2 * 255) // a chequerboard
	}
	for _, size := range []image.Point{{X: 30, Y: 12}, {X: 37, Y: 11}} {
		out := shrink(src, size)
		for i, v := range out.Pix {
			if i%4 == 3 {
				if v != 255 {
					t.Fatalf("%v: alpha %d at %d", size, v, i/4)
				}
			} else if v < 110 || v > 145 {
				t.Fatalf("%v: pixel %d is %d, want the average", size, i/4, v)
			}
		}
	}
}

// TestShrink_KeepsPlaces: no part of the picture is lost or moved, whatever the
// source's own origin and kind: each quarter keeps its colour to its edge.
func TestShrink_KeepsPlaces(t *testing.T) {
	bounds := image.Rect(7, 5, 7+130, 5+90) // rows from three bands
	quarters := []color.RGBA{{255, 0, 0, 255}, {0, 255, 0, 255}, {0, 0, 255, 255}, {255, 255, 0, 255}}
	rgba, pal := image.NewRGBA(bounds), image.NewPaletted(bounds, color.Palette{quarters[0], quarters[1], quarters[2], quarters[3]})
	quarter := func(i int) image.Rectangle {
		at := image.Pt(7+i%2*65, 5+i/2*45)
		return image.Rectangle{Min: at, Max: at.Add(image.Pt(65, 45))}
	}
	for i, c := range quarters {
		draw.Draw(rgba, quarter(i), image.NewUniform(c), image.Point{}, draw.Src)
		draw.Draw(pal, quarter(i), image.NewUniform(c), image.Point{}, draw.Src)
	}
	for name, src := range map[string]image.Image{"rgba": rgba, "paletted": pal} {
		out := shrink(src, image.Pt(26, 18))
		for y := range 18 {
			for x := range 26 {
				if got, want := out.RGBAAt(x, y), quarters[y/9*2+x/13]; got != want {
					t.Fatalf("%s: (%d, %d) is %v, want %v", name, x, y, got, want)
				}
			}
		}
	}
}

// TestShrink_TransparentDoesNotBleed: what a see-through pixel holds isn't
// seen, so it may not tint the edge it is averaged into.
func TestShrink_TransparentDoesNotBleed(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 2, 1))
	src.SetNRGBA(0, 0, color.NRGBA{0, 0, 200, 255})
	src.SetNRGBA(1, 0, color.NRGBA{255, 0, 0, 0})
	got := color.NRGBAModel.Convert(shrink(src, image.Pt(1, 1)).At(0, 0)).(color.NRGBA)
	if got.R != 0 || got.B < 195 || got.A < 126 || got.A > 129 {
		t.Errorf("got %v, want a half-transparent blue", got)
	}
}

// TestEnlarge: every pixel is a square, transparency included.
func TestEnlarge(t *testing.T) {
	src := image.NewNRGBA(image.Rect(3, 3, 5, 5))
	src.SetNRGBA(3, 3, color.NRGBA{255, 0, 0, 255})
	src.SetNRGBA(4, 4, color.NRGBA{0, 0, 255, 100})
	out := enlarge(src, 4)
	for y := range 8 {
		for x := range 8 {
			if got, want := out.NRGBAAt(x, y), src.NRGBAAt(3+x/4, 3+y/4); got != want {
				t.Fatalf("(%d, %d) is %v, want %v", x, y, got, want)
			}
		}
	}
}

// TestEncode_Fast is a loose budget: a photo of 12 megapixels made to fit a
// large pane. It runs off the main loop, but the reader waits for it. Very loose:
// with the race detector it takes CI's machines 10s on a good day and 15 on a bad one.
func TestEncode_Fast(t *testing.T) {
	photo := image.NewYCbCr(image.Rect(0, 0, 4000, 3000), image.YCbCrSubsampleRatio420)
	start := time.Now()
	if _, _, err := Encode(photo, image.Pt(1600, 1200), 6<<20); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 40*time.Second { // 0.1s; the race detector makes it many times that
		t.Errorf("took %s", d)
	}
}

// BenchmarkEncode is the same photo.
func BenchmarkEncode(b *testing.B) {
	photo := image.NewYCbCr(image.Rect(0, 0, 4000, 3000), image.YCbCrSubsampleRatio420)
	for b.Loop() {
		if _, _, err := Encode(photo, image.Pt(1600, 1200), 6<<20); err != nil {
			b.Fatal(err)
		}
	}
}
