package raster

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"runtime"
	"strings"
	"testing"

	"github.com/go-text/typesetting/di"
	"github.com/go-text/typesetting/font"
	"github.com/go-text/typesetting/shaping"
	"github.com/srwiley/rasterx"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/math/fixed"
)

func TestDrawCachesShapedGlyphs(t *testing.T) {
	face, err := font.ParseTTF(bytes.NewReader(goregular.TTF))
	if err != nil {
		t.Fatal(err)
	}
	shaper := shaping.HarfbuzzShaper{}
	text := []rune("Raster cache")
	run := shaper.Shape(shaping.Input{
		Text: text, RunEnd: len(text), Face: face, Size: fixed.I(24), Direction: di.DirectionLTR,
	})
	r := New(1 << 20)
	first := image.NewRGBA(image.Rect(0, 0, 240, 48))
	second := image.NewRGBA(first.Bounds())
	for _, dst := range []*image.RGBA{first, second} {
		r.Draw(dst, &run, 24, 1.5, 8, 36, 36, color.RGBA{R: 20, G: 40, B: 80, A: 255})
	}
	for i := range first.Pix {
		if first.Pix[i] != second.Pix[i] {
			t.Fatal("cached raster differs from the first raster")
		}
	}
	stats := r.Stats()
	if stats.Entries == 0 || stats.Hits == 0 || stats.Bytes > stats.Budget {
		t.Fatalf("unexpected cache stats: %+v", stats)
	}
}

func TestDrawBitmapAndSVGGlyphs(t *testing.T) {
	g := shaping.Glyph{
		Width:    fixed.I(16),
		Height:   -fixed.I(16),
		XBearing: 0,
		YBearing: fixed.I(16),
	}

	// 1. Black-and-white bitmap glyph
	bwDst := image.NewRGBA(image.Rect(0, 0, 32, 32))
	bwScanner := rasterx.NewScannerGV(32, 32, bwDst, bwDst.Bounds())
	bwFiller := rasterx.NewFiller(32, 32, bwScanner)
	bwBitmap := font.GlyphBitmap{
		Width:  8,
		Height: 8,
		Format: font.BlackAndWhite,
		Data:   []byte{0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff},
	}
	ink := color.RGBA{R: 30, G: 60, B: 120, A: 255}
	if err := drawBitmap(g, bwBitmap, bwDst, bwFiller, 1, 1, ink, 4, 20); err != nil {
		t.Fatalf("drawBitmap BlackAndWhite: %v", err)
	}
	if bwDst.RGBAAt(8, 8) != ink {
		t.Fatalf("BlackAndWhite pixel = %v, want %v", bwDst.RGBAAt(8, 8), ink)
	}

	// 2. PNG bitmap glyph
	srcPNG := image.NewRGBA(image.Rect(0, 0, 4, 4))
	wantPNG := color.RGBA{R: 200, G: 40, B: 60, A: 255}
	for y := 0; y < 4; y++ {
		for x := 0; x < 4; x++ {
			srcPNG.SetRGBA(x, y, wantPNG)
		}
	}
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, srcPNG); err != nil {
		t.Fatal(err)
	}
	pngDst := image.NewRGBA(image.Rect(0, 0, 32, 32))
	pngScanner := rasterx.NewScannerGV(32, 32, pngDst, pngDst.Bounds())
	pngFiller := rasterx.NewFiller(32, 32, pngScanner)
	pngBitmap := font.GlyphBitmap{
		Width:  4,
		Height: 4,
		Format: font.PNG,
		Data:   pngBuf.Bytes(),
	}
	if err := drawBitmap(g, pngBitmap, pngDst, pngFiller, 1, 1, ink, 4, 20); err != nil {
		t.Fatalf("drawBitmap PNG: %v", err)
	}
	if pngDst.RGBAAt(8, 8) != wantPNG {
		t.Fatalf("PNG pixel = %v, want %v", pngDst.RGBAAt(8, 8), wantPNG)
	}

	// 3. OpenType SVG glyph
	svgDst := image.NewRGBA(image.Rect(0, 0, 32, 32))
	svgGlyph := font.GlyphSVG{
		Source: []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16"><rect width="16" height="16" fill="#108040"/></svg>`),
	}
	if err := drawSVG(g, svgGlyph, svgDst, 1, 4, 20); err != nil {
		t.Fatalf("drawSVG: %v", err)
	}
	wantSVG := color.RGBA{R: 0x10, G: 0x80, B: 0x40, A: 0xff}
	if svgDst.RGBAAt(8, 8) != wantSVG {
		t.Fatalf("SVG pixel = %v, want %v", svgDst.RGBAAt(8, 8), wantSVG)
	}
}

// goRun is text shaped in the Go regular face at size.
func goRun(t *testing.T, text string, size int) *shaping.Output {
	t.Helper()
	face, err := font.ParseTTF(bytes.NewReader(goregular.TTF))
	if err != nil {
		t.Fatal(err)
	}
	shaper := shaping.HarfbuzzShaper{}
	runes := []rune(text)
	run := shaper.Shape(shaping.Input{Text: runes, RunEnd: len(runes), Face: face, Size: fixed.I(size), Direction: di.DirectionLTR})
	return &run
}

func liveHeap() int64 {
	var m runtime.MemStats
	runtime.GC()
	runtime.GC()
	runtime.ReadMemStats(&m)
	return int64(m.HeapAlloc)
}

// The budget bounds the memory the cache keeps, bookkeeping included: small
// masks at many scales, as from a smooth zoom, are mostly bookkeeping.
func TestCacheBudgetCoversBookkeeping(t *testing.T) {
	const budget = 2 << 20
	run := goRun(t, "the quick brown fox jumps over the lazy dog", 25)
	r := New(budget)
	dst := image.NewRGBA(image.Rect(0, 0, 400, 40))
	live := liveHeap()
	for i := 0; r.Stats().Bytes < budget*9/10; i++ {
		r.Draw(dst, run, 25, 0.2+float64(i)*0.0001, 4, 20, 20, color.RGBA{A: 255})
	}
	if n := liveHeap() - live; n > budget*5/4 {
		t.Errorf("a cache with a budget of %d KiB holds %d KiB in %d entries", budget>>10, n>>10, r.Stats().Entries)
	}
	runtime.KeepAlive(r)
}

// Glyphs without ink take room in the cache too.
func TestCacheCountsEmptyGlyphs(t *testing.T) {
	run := goRun(t, " ", 25)
	r := New(4096)
	dst := image.NewRGBA(image.Rect(0, 0, 40, 40))
	for i := range 2000 {
		r.Draw(dst, run, 25, 1+float64(i)*0.001, 4, 20, 20, color.RGBA{A: 255})
	}
	if s := r.Stats(); s.Entries > 100 {
		t.Errorf("a 4 KiB cache holds %d empty glyphs", s.Entries)
	}
}

// A run drawn straight from its glyph data costs about the picture, however
// long the run is.
func TestDrawDirectAllocatesForThePicture(t *testing.T) {
	run := goRun(t, strings.Repeat("wide ", 800), 25)
	dst := image.NewRGBA(image.Rect(0, 0, 800, 40))
	r := New(0)
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	r.DrawDirect(dst, run, 25, 2, 0, 30, 76, color.RGBA{A: 255})
	runtime.ReadMemStats(&after)
	if n := after.TotalAlloc - before.TotalAlloc; n > 8<<20 {
		t.Errorf("an 800x40 picture of a 4,000-glyph run allocated %d MiB", n>>20)
	}
}

// Whatever part of a run a picture shows, it shows the same pixels as a
// picture of the whole run. Only what is too large to render whole, here a
// mask of size 1,000 and a run from 100, may round its edges a few levels
// differently.
func TestPartialPicturesMatchTheWhole(t *testing.T) {
	ink := color.RGBA{R: 20, G: 40, B: 80, A: 255}
	draws := map[string]func(*image.RGBA, *shaping.Output, int, int, int){
		"Draw": func(dst *image.RGBA, run *shaping.Output, size, x, y int) {
			New(0).Draw(dst, run, size, 1, x, y, size, ink)
		},
		"DrawDirect": func(dst *image.RGBA, run *shaping.Output, size, x, y int) {
			New(0).DrawDirect(dst, run, size, 1, x, y, size, ink)
		},
	}
	exact := map[string]int{"Draw": 300, "DrawDirect": 25}
	for _, size := range []int{25, 100, 300, 1000} {
		run := goRun(t, "&g", size)
		for name, drawRun := range draws {
			limit := 0
			if size > exact[name] {
				limit = 8
			}
			whole := image.NewRGBA(image.Rect(0, 0, 2*size, 2*size))
			drawRun(whole, run, size, 0, size)
			ink := 0
			for _, at := range []image.Point{{}, {X: size / 3, Y: size / 2}, {X: size, Y: size * 3 / 4}, {X: size * 3 / 4, Y: size}} {
				part := image.NewRGBA(image.Rect(0, 0, 40, 30))
				drawRun(part, run, size, -at.X, size-at.Y)
				worst := 0
				for y := range 30 {
					for x := range 40 {
						got, want := int(part.RGBAAt(x, y).A), int(whole.RGBAAt(at.X+x, at.Y+y).A)
						worst = max(worst, got-want, want-got)
						ink += want
					}
				}
				if worst > limit {
					t.Errorf("%s at size %d from %v is off the whole by %d of 255", name, size, at, worst)
				}
			}
			if ink == 0 {
				t.Errorf("%s at size %d: no part shows any ink", name, size)
			}
		}
	}
}

// A small window on a huge glyph is rasterized in floating point, as the whole
// glyph is: fixed point overflows and loses or fills whole spans.
func TestWindowOnAHugeGlyph(t *testing.T) {
	const size, side = 4000, 64
	run := goRun(t, "W", size)
	whole := image.NewRGBA(image.Rect(0, 0, size, size*3/4))
	New(0).Draw(whole, run, size, 1, 0, size*3/4, size, color.RGBA{A: 255})
	for top := 100; top < size*3/4-side; top += 300 {
		for left := 0; left < size-side; left += 190 {
			part := image.NewRGBA(image.Rect(0, 0, side, side))
			New(0).Draw(part, run, size, 1, -left, size*3/4-top, size, color.RGBA{A: 255})
			for y := range side {
				for x := range side {
					got, want := int(part.RGBAAt(x, y).A), int(whole.RGBAAt(left+x, top+y).A)
					if max(got-want, want-got) > 64 {
						t.Fatalf("pixel %d,%d of the window at %d,%d is %d, want %d", x, y, left, top, got, want)
					}
				}
			}
		}
	}
}

// offsetRun is a run of one letter for each offset, in pixels: how a shaper
// places accents over their letters.
func offsetRun(t *testing.T, size int, offsets ...image.Point) *shaping.Output {
	t.Helper()
	run := goRun(t, strings.Repeat("g", len(offsets)), size)
	for i, at := range offsets {
		run.Glyphs[i].XOffset, run.Glyphs[i].YOffset = fixed.I(at.X), fixed.I(at.Y)
	}
	return run
}

// A glyph's offset moves its ink by just that: right by X and up by Y.
func TestDrawMovesAGlyphByItsOffset(t *testing.T) {
	const size, scale = 40, 2
	picture := func(offset image.Point, x, baseline int) *image.RGBA {
		dst := image.NewRGBA(image.Rect(0, 0, 200, 200))
		New(0).Draw(dst, offsetRun(t, size, offset), size, scale, x, baseline, size, color.RGBA{A: 255})
		return dst
	}
	for _, offset := range []image.Point{{X: -12}, {X: 9}, {Y: 11}, {Y: -7}, {X: -12, Y: 11}} {
		got := picture(offset, 60, 100)
		want := picture(image.Point{}, 60+scale*offset.X, 100-scale*offset.Y)
		if !bytes.Equal(got.Pix, want.Pix) {
			t.Errorf("a glyph offset by %v is not where the offset puts it", offset)
		}
	}
}

// The same accent sits differently over different letters, so a cached mask
// must not keep the offset of the glyph it was made for.
func TestCachedGlyphsKeepTheirOwnOffsets(t *testing.T) {
	const size = 40
	picture := func(r *Rasterizer, run *shaping.Output) *image.RGBA {
		dst := image.NewRGBA(image.Rect(0, 0, 200, 200))
		r.Draw(dst, run, size, 1, 60, 100, size, color.RGBA{A: 255})
		return dst
	}
	run := offsetRun(t, size, image.Pt(-12, 11))
	r := New(0)
	picture(r, run)
	run.Glyphs[0].XOffset, run.Glyphs[0].YOffset = fixed.I(5), fixed.I(-3)
	got, want := picture(r, run), picture(New(0), run)
	if s := r.Stats(); s.Hits != 1 || s.Misses != 1 {
		t.Fatalf("stats %+v, want the second glyph from the cache", s)
	}
	if !bytes.Equal(got.Pix, want.Pix) {
		t.Error("a cached glyph is drawn with another glyph's offset")
	}
}
