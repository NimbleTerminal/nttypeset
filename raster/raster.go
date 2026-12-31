// Package raster draws go-text shaped runs into RGBA images. It owns only
// glyph-mask caching; document layout and semantic styling belong to callers.
//
// Direct shaped-run outline, bitmap, and SVG glyph rendering is adapted from
// github.com/go-text/render v0.2.1 (Copyright 2021 The go-text authors,
// Unlicense OR BSD-3-Clause).
package raster

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"io"
	"math"

	"github.com/NimbleMarkets/oksvg"
	"github.com/go-text/typesetting/font"
	"github.com/go-text/typesetting/font/opentype"
	"github.com/go-text/typesetting/shaping"
	"github.com/srwiley/rasterx"
	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/math/fixed"
	"golang.org/x/image/tiff"
	"golang.org/x/image/vector"
)

const glyphQuanta = 4

// glyphOverhead is what a cache entry takes besides its mask's pixels: the
// key, the mask's headers and its share of the map, about 170 bytes.
const glyphOverhead = 192

// smallTile is a tile, in pixels, rendered whole however small the picture is.
const smallTile = 256 * 256

// vectorFloat is the raster side above which x/image/vector computes in
// floating point; below it, fixed point overflows on large outlines.
const vectorFloat = 512

type glyphKey struct {
	face  *font.Face
	gid   font.GID
	size  int
	scale float32
	fx    uint8
	fy    uint8
}

type glyphMask struct {
	mask   *image.Alpha
	offset image.Point
}

// Stats describes the bounded cache owned by a Rasterizer. Bytes counts the
// masks and the cache's own bookkeeping, and is never over Budget once an
// insertion has applied it.
type Stats struct {
	Entries, Bytes, Budget int
	Hits, Misses           int
}

// Rasterizer is not safe for concurrent use. A caller should serialize access
// or give each independent layout its own rasterizer.
type Rasterizer struct {
	glyphs map[glyphKey]*glyphMask
	bytes  int
	budget int
	hits   int
	misses int
}

func New(budget int) *Rasterizer {
	if budget <= 0 {
		budget = 32 << 20
	}
	return &Rasterizer{glyphs: map[glyphKey]*glyphMask{}, budget: budget}
}

func (r *Rasterizer) Stats() Stats {
	return Stats{Entries: len(r.glyphs), Bytes: r.bytes, Budget: r.budget, Hits: r.hits, Misses: r.misses}
}

// SetBudget changes the cache limit. Existing masks remain until the next
// insertion would exceed it, when the cache is cleared.
func (r *Rasterizer) SetBudget(budget int) {
	if budget > 0 {
		r.budget = budget
	}
}

// Clear drops masks for old font faces after a font-set change.
func (r *Rasterizer) Clear() {
	r.glyphs = map[glyphKey]*glyphMask{}
	r.bytes = 0
}

// Draw paints one shaped run. Outline glyphs use cached quarter-pixel masks;
// bitmap or SVG glyph data falls back to direct shaped-run rendering. A glyph
// larger than the picture or the budget is drawn only where the picture is,
// and not cached.
func (r *Rasterizer) Draw(dst *image.RGBA, run *shaping.Output, size int, scale float64, x, baseline, height int, ink color.RGBA) {
	for _, g := range run.Glyphs {
		if _, ok := run.Face.GlyphData(g.GlyphID).(font.GlyphOutline); !ok {
			r.DrawDirect(dst, run, size, scale, x, baseline, height, ink)
			return
		}
	}
	pixScale := float32(scale)
	src := image.NewUniform(ink)
	pos := float32(x)
	largest := largestTile(dst)
	for _, g := range run.Glyphs {
		gx := pos + float32(g.XOffset)/64*pixScale
		gy := float32(baseline) - float32(g.YOffset)/64*pixScale
		pos += float32(g.Advance) / 64 * pixScale
		ix, fx := quantize(gx)
		iy, fy := quantize(gy)
		key := glyphKey{run.Face, g.GlyphID, size, pixScale, fx, fy}
		m, ok := r.glyphs[key]
		if ok {
			r.hits++
		} else {
			r.misses++
			t := newGlyphTile(key, g, height)
			if n := area(t.ink); n > largest || n+glyphOverhead > int64(r.budget) {
				m = t.mask(dst.Rect.Sub(image.Pt(ix, iy).Sub(t.origin)))
			} else {
				m = t.mask(t.ink)
				r.add(key, m)
			}
		}
		if m == nil {
			continue
		}
		b := m.mask.Bounds()
		dstRect := image.Rect(ix+m.offset.X, iy+m.offset.Y, ix+m.offset.X+b.Dx(), iy+m.offset.Y+b.Dy())
		draw.DrawMask(dst, dstRect, src, image.Point{}, m.mask, b.Min, draw.Over)
	}
}

// DrawDirect paints a run directly without consulting the mask cache. A run
// larger than the picture is rendered only where the picture is, which can
// round the edges of its glyphs differently: by a few levels of 255, or tens
// at thousands of pixels per em.
//
// Outline, bitmap, and SVG glyph rendering in DrawDirect and drawShapedRunAt
// is adapted from github.com/go-text/render v0.2.1 (Copyright 2021 The go-text
// authors, Unlicense OR BSD-3-Clause).
func (r *Rasterizer) DrawDirect(dst *image.RGBA, run *shaping.Output, size int, scale float64, x, baseline, height int, ink color.RGBA) {
	pad := max(1, int(math.Ceil(float64(size)*scale)))
	width := 0
	for _, g := range run.Glyphs {
		width += int(math.Ceil(float64(g.Advance) / 64 * scale))
	}
	full := image.Rect(0, 0, max(1, width)+2*pad, max(1, height)+2*pad)
	at := image.Pt(x-pad, baseline-pad)
	visible := full.Intersect(dst.Rect.Sub(at))
	if visible.Empty() {
		return
	}
	if area(full) <= largestTile(dst) {
		visible = full
	}
	tile := image.NewRGBA(visible)
	drawShapedRunAt(tile, *run, float32(size), float32(scale), ink, pad, pad, isWide(full))
	draw.Draw(dst, visible.Add(at), tile, visible.Min, draw.Over)
}

func quantize(v float32) (int, uint8) {
	i := int(math.Floor(float64(v)))
	q := int(math.Round(float64(v-float32(i)) * glyphQuanta))
	if q == glyphQuanta {
		return i + 1, 0
	}
	return i, uint8(q)
}

// add caches a mask, nil for a glyph without ink, emptying the cache first
// when it would go over the budget. A mask over the budget by itself is not
// cached.
func (r *Rasterizer) add(key glyphKey, m *glyphMask) {
	cost := glyphOverhead
	if m != nil {
		cost += len(m.mask.Pix)
	}
	if cost > r.budget {
		return
	}
	if r.bytes+cost > r.budget {
		r.Clear()
	}
	r.bytes += cost
	r.glyphs[key] = m
}

// glyphTile is an outline glyph placed for rasterizing: its origin is at
// (x, y), a quarter-pixel phase from the pixel origin.
type glyphTile struct {
	outline     font.GlyphOutline
	scale, x, y float32
	origin      image.Point
	ink         image.Rectangle // around its outline, at most an em past its advance and line
	wide        bool
}

// newGlyphTile places the glyph of key. It leaves out g's offset, which is part
// of where Draw puts the glyph: the mask is shared by every use of the glyph.
func newGlyphTile(key glyphKey, g shaping.Glyph, height int) glyphTile {
	outline, _ := key.face.GlyphData(key.gid).(font.GlyphOutline)
	pad := max(1, int(math.Ceil(float64(key.size)*float64(key.scale))))
	advance := int(math.Ceil(float64(g.Advance) / 64 * float64(key.scale)))
	full := image.Rect(0, 0, max(1, advance)+2*pad, max(1, height)+2*pad)
	phase := func(quarters uint8) float32 {
		return fixed266ToFloat(fixed.Int26_6(math.Round(float64(quarters)/glyphQuanta/float64(key.scale)*64))) * key.scale
	}
	t := glyphTile{
		outline: outline,
		x:       float32(pad) + phase(key.fx),
		y:       float32(pad) + phase(key.fy),
		origin:  image.Pt(pad, pad),
		wide:    isWide(full),
	}
	if upem := key.face.Upem(); upem != 0 {
		t.scale = float32(key.size) * key.scale / float32(upem)
		t.ink = outlineBounds(outline, t.scale, t.x, t.y).Intersect(full)
	}
	return t
}

// mask rasterizes the part of the glyph's ink within clip, nil when there is
// none.
func (t glyphTile) mask(clip image.Rectangle) *glyphMask {
	clip = clip.Intersect(t.ink)
	if clip.Empty() {
		return nil
	}
	mask := image.NewAlpha(clip)
	f := newFiller(mask, t.wide)
	f.SetColor(color.White)
	drawOutline(t.outline, f, t.scale, t.x, t.y)
	f.Draw()
	mask.Rect = mask.Rect.Sub(clip.Min)
	return &glyphMask{mask: mask, offset: clip.Min.Sub(t.origin)}
}

func area(r image.Rectangle) int64 { return int64(r.Dx()) * int64(r.Dy()) }

// largestTile is the most pixels of a glyph or run to render whole for dst:
// what is larger than the picture is rendered only where the picture is, so a
// raster's memory follows the picture's size and not the text's.
func largestTile(dst *image.RGBA) int64 { return max(smallTile, area(dst.Rect)) }

// isWide reports whether outlines that fill a tile need floating point.
func isWide(tile image.Rectangle) bool { return tile.Dx() > vectorFloat || tile.Dy() > vectorFloat }

// newFiller fills outlines given in a tile's coordinates into img, which is the
// tile or a part of it. The part's pixels are the tile's: curves are flattened
// before they are moved to the part, as where they lie decides how they round,
// and a part of a wide tile is rasterized in floating point like the whole.
func newFiller(img draw.Image, wide bool) *rasterx.Filler {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if wide {
		w = max(w, vectorFloat+1)
	}
	return rasterx.NewFiller(w, h, &partScanner{img: img, origin: fixed.P(b.Min.X, b.Min.Y)})
}

// partScanner fills flattened outlines, given in a tile's coordinates, into
// img, the part of the tile that begins at origin. It is used in place of
// rasterx.ScannerGV, which differs between upstream and our fork in where it
// puts a picture that does not begin at (0, 0) and in when it computes in
// floating point. Only a program's own go.mod chooses between the two.
type partScanner struct {
	raster vector.Rasterizer
	img    draw.Image
	origin fixed.Point26_6
	ink    image.Uniform
	extent fixed.Rectangle26_6
	drawn  bool // whether the path has a point
}

func (s *partScanner) point(p fixed.Point26_6) (x, y float32) {
	p = p.Sub(s.origin)
	if !s.drawn {
		s.extent, s.drawn = fixed.Rectangle26_6{Min: p, Max: p}, true
	}
	s.extent.Min.X, s.extent.Max.X = min(s.extent.Min.X, p.X), max(s.extent.Max.X, p.X)
	s.extent.Min.Y, s.extent.Max.Y = min(s.extent.Min.Y, p.Y), max(s.extent.Max.Y, p.Y)
	return float32(p.X) / 64, float32(p.Y) / 64
}

// Start begins a contour at p.
func (s *partScanner) Start(p fixed.Point26_6) { s.raster.MoveTo(s.point(p)) }

// Line continues a contour to p.
func (s *partScanner) Line(p fixed.Point26_6) { s.raster.LineTo(s.point(p)) }

// Draw fills the path with the ink.
func (s *partScanner) Draw() {
	if s.drawn {
		s.raster.Draw(s.img, s.img.Bounds(), &s.ink, image.Point{})
	}
}

// Clear forgets the path.
func (s *partScanner) Clear() { size := s.raster.Size(); s.SetBounds(size.X, size.Y) }

// SetBounds sets the raster's size and forgets the path.
func (s *partScanner) SetBounds(w, h int) { s.raster.Reset(w, h); s.drawn = false }

// SetColor sets the ink, a color.Color.
func (s *partScanner) SetColor(ink any) { s.ink.C = ink.(color.Color) }

// GetPathExtent reports the bounds of the path in the part's coordinates.
func (s *partScanner) GetPathExtent() fixed.Rectangle26_6 { return s.extent }

// SetWinding does nothing: vector always fills by the nonzero rule, as glyphs need.
func (s *partScanner) SetWinding(bool) {}

// SetClip does nothing: the picture is the clip.
func (s *partScanner) SetClip(image.Rectangle) {}

// outlineArgs is how many points each segment operation has.
var outlineArgs = map[opentype.SegmentOp]int{
	opentype.SegmentOpMoveTo: 1, opentype.SegmentOpLineTo: 1,
	opentype.SegmentOpQuadTo: 2, opentype.SegmentOpCubeTo: 3,
}

// outlineBounds is a pixel rectangle around an outline drawn at (x, y). A
// curve stays within its control points.
func outlineBounds(outline font.GlyphOutline, scale, x, y float32) image.Rectangle {
	minX, minY, maxX, maxY := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, s := range outline.Segments {
		for _, p := range s.Args[:outlineArgs[s.Op]] {
			px, py := float64(p.X*scale+x), float64(-p.Y*scale+y)
			minX, maxX = min(minX, px), max(maxX, px)
			minY, maxY = min(minY, py), max(maxY, py)
		}
	}
	if minX > maxX {
		return image.Rectangle{}
	}
	return image.Rect(int(math.Floor(minX))-1, int(math.Floor(minY))-1, int(math.Ceil(maxX))+1, int(math.Ceil(maxY))+1)
}

// drawShapedRunAt rasterizes a shaped glyph run into img starting at
// (startX, startY) in output pixel coordinates. The image may be a part of
// the run's tile, which wide describes.
//
// Adapted from github.com/go-text/render v0.2.1 (Renderer.DrawShapedRunAt,
// drawOutline, drawBitmap, and drawSVG; Copyright 2021 The go-text authors,
// Unlicense OR BSD-3-Clause), updated to import github.com/NimbleMarkets/oksvg
// directly and decode bitmap glyph formats without global image.RegisterFormat
// side effects.
func drawShapedRunAt(img draw.Image, run shaping.Output, fontSize, pixScale float32, ink color.Color, startX, startY int, wide bool) {
	if run.Face == nil {
		return
	}
	upem := run.Face.Upem()
	if upem == 0 {
		return
	}
	if pixScale == 0 {
		pixScale = 1
	}
	scale := fontSize * pixScale / float32(upem)

	b := img.Bounds()
	f := newFiller(img, wide)
	f.SetColor(ink)
	x := float32(startX)
	y := float32(startY)
	for _, g := range run.Glyphs {
		xPos := x + fixed266ToFloat(g.XOffset)*pixScale
		yPos := y - fixed266ToFloat(g.YOffset)*pixScale
		switch format := run.Face.GlyphData(g.GlyphID).(type) {
		case font.GlyphOutline:
			// An outline off the picture could overflow the filler's 26.6.
			if outlineBounds(format, scale, xPos, yPos).Overlaps(b) {
				drawOutline(format, f, scale, xPos, yPos)
			}
		case font.GlyphBitmap:
			_ = drawBitmap(g, format, img, f, scale, pixScale, ink, xPos, yPos)
		case font.GlyphSVG:
			_ = drawSVG(g, format, img, pixScale, xPos, yPos)
		}
		x += fixed266ToFloat(g.Advance) * pixScale
	}
	f.Draw()
}

// drawOutline feeds scaled glyph outline segments into f.
// Adapted from github.com/go-text/render v0.2.1 (Copyright 2021 The go-text authors).
func drawOutline(outline font.GlyphOutline, f *rasterx.Filler, scale, x, y float32) {
	for _, s := range outline.Segments {
		switch s.Op {
		case opentype.SegmentOpMoveTo:
			f.Start(fixed.Point26_6{X: floatToFixed266(s.Args[0].X*scale + x), Y: floatToFixed266(-s.Args[0].Y*scale + y)})
		case opentype.SegmentOpLineTo:
			f.Line(fixed.Point26_6{X: floatToFixed266(s.Args[0].X*scale + x), Y: floatToFixed266(-s.Args[0].Y*scale + y)})
		case opentype.SegmentOpQuadTo:
			f.QuadBezier(
				fixed.Point26_6{X: floatToFixed266(s.Args[0].X*scale + x), Y: floatToFixed266(-s.Args[0].Y*scale + y)},
				fixed.Point26_6{X: floatToFixed266(s.Args[1].X*scale + x), Y: floatToFixed266(-s.Args[1].Y*scale + y)},
			)
		case opentype.SegmentOpCubeTo:
			f.CubeBezier(
				fixed.Point26_6{X: floatToFixed266(s.Args[0].X*scale + x), Y: floatToFixed266(-s.Args[0].Y*scale + y)},
				fixed.Point26_6{X: floatToFixed266(s.Args[1].X*scale + x), Y: floatToFixed266(-s.Args[1].Y*scale + y)},
				fixed.Point26_6{X: floatToFixed266(s.Args[2].X*scale + x), Y: floatToFixed266(-s.Args[2].Y*scale + y)},
			)
		}
	}
	f.Stop(true)
}

// drawBitmap renders a bitmap glyph (and any fallback outline) into img.
// Adapted from github.com/go-text/render v0.2.1 (Copyright 2021 The go-text authors).
func drawBitmap(g shaping.Glyph, bitmap font.GlyphBitmap, img draw.Image, f *rasterx.Filler, fillerScale, pixScale float32, ink color.Color, x, y float32) error {
	top := y - fixed266ToFloat(g.YBearing)*pixScale
	bottom := top - fixed266ToFloat(g.Height)*pixScale
	right := x + fixed266ToFloat(g.Width)*pixScale
	switch bitmap.Format {
	case font.BlackAndWhite:
		if bitmap.Width > 0 && bitmap.Height > 0 {
			rec := image.Rect(0, 0, bitmap.Width, bitmap.Height)
			sub := image.NewPaletted(rec, color.Palette{color.Transparent, ink})
			for i := range sub.Pix {
				sub.Pix[i] = bitAt(bitmap.Data, i)
			}
			rect := image.Rect(int(x), int(top), int(right), int(bottom))
			xdraw.NearestNeighbor.Scale(img, rect, sub, sub.Bounds(), draw.Over, nil)
		}
	case font.JPG, font.PNG, font.TIFF:
		pix, err := decodeBitmapGlyph(bitmap.Format, bitmap.Data)
		if err != nil {
			return err
		}
		rect := image.Rect(int(x), int(top), int(right), int(bottom))
		xdraw.BiLinear.Scale(img, rect, pix, pix.Bounds(), draw.Over, nil)
	}
	if bitmap.Outline != nil {
		drawOutline(*bitmap.Outline, f, fillerScale, x, y)
	}
	return nil
}

func decodeBitmapGlyph(format font.BitmapFormat, data []byte) (image.Image, error) {
	r := bytes.NewReader(data)
	switch format {
	case font.PNG:
		return png.Decode(r)
	case font.JPG:
		return jpeg.Decode(r)
	case font.TIFF:
		return tiff.Decode(r)
	default:
		img, _, err := image.Decode(r)
		return img, err
	}
}

func bitAt(b []byte, i int) byte {
	if i/8 >= len(b) {
		return 0
	}
	return (b[i/8] >> (7 - i%8)) & 1
}

// drawSVG renders an OpenType SVG glyph into img using oksvg and rasterx.
// Adapted from github.com/go-text/render v0.2.1 (Copyright 2021 The go-text authors).
func drawSVG(g shaping.Glyph, svg font.GlyphSVG, img draw.Image, pixScale, x, y float32) error {
	pixWidth := int(fixed266ToFloat(g.Width) * pixScale)
	pixHeight := int(fixed266ToFloat(-g.Height) * pixScale)
	if pixWidth <= 0 || pixHeight <= 0 {
		return nil
	}
	pix, err := renderSVGStream(bytes.NewReader(svg.Source), pixWidth, pixHeight)
	if err != nil {
		return err
	}
	rect := image.Rect(
		int(fixed266ToFloat(g.XBearing)*pixScale),
		int(fixed266ToFloat(-g.YBearing)*pixScale),
		pixWidth,
		pixHeight,
	)
	draw.Draw(img, rect.Add(image.Point{X: int(x), Y: int(y)}), pix, image.Point{}, draw.Over)
	return nil
}

func renderSVGStream(stream io.Reader, width, height int) (*image.NRGBA, error) {
	icon, err := oksvg.ReadIconStream(stream)
	if err != nil {
		return nil, err
	}
	if icon.ViewBox.W <= 0 || icon.ViewBox.H <= 0 {
		return nil, io.ErrUnexpectedEOF
	}
	iconAspect := float32(icon.ViewBox.W / icon.ViewBox.H)
	viewAspect := float32(width) / float32(height)
	imgW, imgH := width, height
	if viewAspect > iconAspect {
		imgW = int(float32(height) * iconAspect)
	} else if viewAspect < iconAspect {
		imgH = int(float32(width) / iconAspect)
	}
	if imgW <= 0 || imgH <= 0 {
		return nil, io.ErrUnexpectedEOF
	}
	icon.SetTarget(icon.ViewBox.X, icon.ViewBox.Y, float64(imgW), float64(imgH))

	out := image.NewNRGBA(image.Rect(0, 0, imgW, imgH))
	scanner := rasterx.NewScannerGV(int(icon.ViewBox.W), int(icon.ViewBox.H), out, out.Bounds())
	raster := rasterx.NewDasher(width, height, scanner)
	icon.Draw(raster, 1)
	return out, nil
}

func fixed266ToFloat(i fixed.Int26_6) float32 {
	return float32(float64(i) / 64)
}

func floatToFixed266(f float32) fixed.Int26_6 {
	return fixed.Int26_6(int(float64(f) * 64))
}
