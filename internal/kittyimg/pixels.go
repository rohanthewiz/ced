// =============================================================================
// File: internal/kittyimg/pixels.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-31
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// The pixels: how many cells a picture gets, and the PNG that is sent for them.
//
// A picture is sent at the size it will be SEEN at, not at the size of the
// file. The terminal could scale it down, but most do it by looking at four
// neighbouring pixels and skipping the rest, and the small text of a screenshot
// at a third of its size turns to dots. Averaging all the pixels that fall into
// one keeps it readable, and there is less to send.
//
//	smaller than its place    1×–3×   as it is; the terminal stretches it
//	                          3× up   every pixel a square: an icon looked at
//	                                  closely has edges, not a blur
//	larger                            averaged down

package kittyimg

import (
	"bytes"
	"errors"
	"image"
	"image/draw"
	"image/png"
	"math"
)

// squareFrom is the enlargement from which pixels are drawn as squares.
const squareFrom = 3

// Grid is the smallest grid of cells, of cell pixels each, that holds a picture
// of src pixels scaled to fit in cols × rows cells. maxScale limits how far it
// is enlarged; 0 is no limit. A picture or a place without a size gets 0, 0.
func Grid(src, cell image.Point, cols, rows int, maxScale float64) (int, int) {
	cols, rows = min(cols, MaxCells), min(rows, MaxCells)
	if src.X <= 0 || src.Y <= 0 || cell.X <= 0 || cell.Y <= 0 || cols <= 0 || rows <= 0 {
		return 0, 0
	}
	scale := min(float64(cols*cell.X)/float64(src.X), float64(rows*cell.Y)/float64(src.Y))
	if maxScale > 0 {
		scale = min(scale, maxScale)
	}
	// Not quite up: a width that comes to 40 cells and a rounding error is 40.
	need := func(px, cell, limit int) int {
		return max(1, min(limit, int(math.Ceil(float64(px)*scale/float64(cell)-1e-6))))
	}
	return need(src.X, cell.X, cols), need(src.Y, cell.Y, rows)
}

// Encode makes the PNG to send for a picture that is shown in a place of box
// pixels, and reports its size. One that comes out larger than budget bytes is
// made again with fewer pixels: a photo then loses some of its sharpness, where
// a screenshot, which a PNG holds in a tenth of the space, keeps all of it.
func Encode(img image.Image, box image.Point, budget int) ([]byte, image.Point, error) {
	src := img.Bounds().Size()
	if src.X <= 0 || src.Y <= 0 || box.X <= 0 || box.Y <= 0 {
		return nil, image.Point{}, errors.New("nothing to show")
	}
	scale := min(float64(box.X)/float64(src.X), float64(box.Y)/float64(src.Y))
	switch {
	case scale >= squareFrom:
		img = enlarge(img, int(scale))
	case scale < 1:
		img = shrink(img, scaled(src, scale))
	}
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	whole := img
	for try := 0; ; try++ {
		var buf bytes.Buffer
		if err := enc.Encode(&buf, img); err != nil {
			return nil, image.Point{}, err
		}
		// Bytes go with the area, so a side goes with the root. A little less
		// than that, since fewer pixels are harder to compress.
		if buf.Len() <= budget || try == 3 {
			return buf.Bytes(), img.Bounds().Size(), nil
		}
		img = shrink(whole, scaled(img.Bounds().Size(), 0.95*math.Sqrt(float64(budget)/float64(buf.Len()))))
	}
}

// scaled is a size times by, at least a pixel each way.
func scaled(p image.Point, by float64) image.Point {
	side := func(n int) int { return max(1, int(math.Round(float64(n)*by))) }
	return image.Pt(side(p.X), side(p.Y))
}

// enlarge draws every pixel as a square of f × f.
func enlarge(src image.Image, f int) *image.NRGBA {
	b := src.Bounds()
	small := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(small, small.Rect, src, b.Min, draw.Src)
	out := image.NewNRGBA(image.Rect(0, 0, b.Dx()*f, b.Dy()*f))
	for y := range b.Dy() * f {
		row := out.Pix[y*out.Stride:]
		if y%f > 0 {
			copy(row[:out.Stride], out.Pix[(y-1)*out.Stride:])
			continue
		}
		from := small.Pix[y/f*small.Stride:]
		for x := range b.Dx() * f {
			copy(row[x*4:x*4+4], from[x/f*4:])
		}
	}
	return out
}

// span is the source pixels that fall into one pixel of a smaller picture,
// the first and the last of them possibly in part.
type span struct {
	from   int
	weight []float32 // they add up to 1
}

// spans divides n pixels among m, m ≤ n.
func spans(n, m int) []span {
	out := make([]span, m)
	each := float64(n) / float64(m)
	for i := range out {
		lo, hi := float64(i)*each, float64(i+1)*each
		from := int(lo)
		to := min(n, int(math.Ceil(hi-1e-9)))
		s := span{from: from, weight: make([]float32, to-from)}
		for k := range s.weight {
			at := float64(from + k)
			s.weight[k] = float32((min(at+1, hi) - max(at, lo)) / each)
		}
		out[i] = s
	}
	return out
}

// shrink averages src down to size, which may not be larger than it.
//
// It takes the source some rows at a time and keeps running sums, so a photo of
// 50 megapixels doesn't need a second copy of itself in memory. The averaging
// is done on colours multiplied by their alpha, or what a transparent pixel
// happens to hold would bleed into the edge next to it.
func shrink(src image.Image, size image.Point) *image.RGBA {
	b := src.Bounds()
	size.X, size.Y = min(size.X, b.Dx()), min(size.Y, b.Dy())
	out := image.NewRGBA(image.Rectangle{Max: size})
	across, down := spans(b.Dx(), size.X), spans(b.Dy(), size.Y)

	const bandRows = 32
	band := image.NewRGBA(image.Rect(0, 0, b.Dx(), bandRows)) // premultiplied
	bandAt := -bandRows                                       // the source row band starts at
	row := make([]float32, size.X*4)                          // one source row, averaged across
	rowAt := -1                                               // which one that is
	sum := make([]float32, size.X*4)
	for y, d := range down {
		clear(sum)
		for k, wy := range d.weight {
			// The row two pixels share is averaged once.
			if sy := d.from + k; sy != rowAt {
				if sy >= bandAt+bandRows {
					bandAt = sy
					draw.Draw(band, band.Rect, src, b.Min.Add(image.Pt(0, sy)), draw.Src)
				}
				shrinkRow(row, band.Pix[(sy-bandAt)*band.Stride:], across)
				rowAt = sy
			}
			for i, v := range row {
				sum[i] += v * wy
			}
		}
		to := out.Pix[y*out.Stride:]
		for i, v := range sum {
			to[i] = uint8(min(v+0.5, 255))
		}
	}
	return out
}

// shrinkRow averages one row of RGBA pixels into to.
func shrinkRow(to []float32, from []uint8, across []span) {
	for x, s := range across {
		var r, g, b, a float32
		px := from[s.from*4:]
		for k, w := range s.weight {
			p := px[k*4 : k*4+4 : k*4+4]
			r += float32(p[0]) * w
			g += float32(p[1]) * w
			b += float32(p[2]) * w
			a += float32(p[3]) * w
		}
		to[x*4], to[x*4+1], to[x*4+2], to[x*4+3] = r, g, b, a
	}
}
