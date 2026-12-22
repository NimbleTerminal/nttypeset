package nttypeset

import (
	"bytes"
	"image"
	"image/color"
	"testing"
)

// gradient is a picture without two equal rows or columns.
func gradient(w, h int, alpha uint8) *image.NRGBA {
	m := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			m.SetNRGBA(x, y, color.NRGBA{R: uint8(255 * x / w), G: uint8(255 * y / h), B: uint8(x ^ y), A: alpha})
		}
	}
	return m
}

func pictures(stills ...image.Image) *Document {
	doc := &Document{}
	for _, still := range stills {
		doc.Blocks = append(doc.Blocks, Block{Kind: KindImage, Image: &Image{Still: still}})
	}
	return doc
}

// Scaling an image takes memory for its source rows, so a page that is drawn
// again and again must not scale its images each time.
func TestImagesAreScaledOnce(t *testing.T) {
	l := mustLayout(t, testEngine(t), pictures(gradient(1600, 1200, 255)), 800, LayoutOptions{})
	v := View{Width: 800, Height: 600, Scale: 1}
	for range 2 {
		mustRaster(t, l, v, LightPalette())
	}
	v.Top = 10
	if n, picture := allocated(func() { mustRaster(t, l, v, LightPalette()) }), uint64(4*800*600); n > 2*picture {
		t.Errorf("a repeated raster allocated %d KiB for a picture of %d KiB", n>>10, picture>>10)
	}
}

// Whatever was drawn before, a raster is that of a new engine. A translucent
// image may round a level differently.
func TestScaledImagesDrawAsNewOnes(t *testing.T) {
	for _, alpha := range []uint8{255, 100} {
		e := testEngine(t)
		// The first image of each document has the same place and size.
		docs := []*Document{pictures(gradient(1000, 700, alpha), gradient(300, 400, alpha)), pictures(gradient(1500, 1050, alpha))}
		var layouts []*Layout
		for _, doc := range docs {
			layouts = append(layouts, mustLayout(t, e, doc, 640, LayoutOptions{}))
		}
		for round := range 3 {
			for i, l := range layouts {
				for _, v := range []View{
					{Width: 640, Height: 480, Scale: 1},
					{Width: 640, Height: 480, Scale: 1, Top: 137, Left: 40},
					{Width: 500, Height: 300, Scale: 1.7, Top: 61},
					{Width: 500, Height: 300, Scale: 1.7, Top: 62},
				} {
					got := mustRaster(t, l, v, LightPalette())
					want := mustRaster(t, mustLayout(t, testEngine(t), docs[i], 640, LayoutOptions{}), v, LightPalette())
					worst := 0
					for p := range got.Pix {
						d := int(got.Pix[p]) - int(want.Pix[p])
						worst = max(worst, d, -d)
					}
					if alpha == 255 && !bytes.Equal(got.Pix, want.Pix) || worst > 1 {
						t.Errorf("alpha %d, round %d, document %d, view %+v is off by %d", alpha, round, i, v, worst)
					}
				}
			}
		}
	}
}

func TestImageCacheKeepsToItsLimit(t *testing.T) {
	const limit = 1 << 20
	e, err := NewEngine(WithFonts(aliasSource{}), WithLimits(Limits{ImageCache: limit}))
	if err != nil {
		t.Fatal(err)
	}
	held := func() int {
		n := 0
		for _, m := range e.scaled {
			n += scaledCost(m)
		}
		if n != e.scaledBytes {
			t.Fatalf("the cache holds %d bytes and counts %d", n, e.scaledBytes)
		}
		return n
	}
	l := mustLayout(t, e, pictures(gradient(500, 300, 255), gradient(400, 400, 255), gradient(700, 700, 255)), 800, LayoutOptions{})
	v := View{Width: 800, Height: 1600, Scale: 1}
	mustRaster(t, l, v, LightPalette())
	if n := held(); n > 1<<10 {
		t.Errorf("one raster keeps %d bytes; a picture drawn once needs none", n)
	}
	most := 0
	for range 4 {
		mustRaster(t, l, v, LightPalette())
		most = max(most, held())
	}
	if most > limit || most < 4*400*400 {
		t.Errorf("the cache held up to %d bytes, want an image and at most %d", most, limit)
	}
	for top := range 20000 {
		e.scale(scaledKey{layout: l.id, op: 0, size: image.Pt(1, top+1)}, nil)
	}
	if n := held(); n > limit {
		t.Errorf("sizes seen once hold %d bytes of %d", n, limit)
	}
	if _, err := e.SetFonts("technical", ""); err != nil {
		t.Fatal(err)
	}
	if n := held(); n != 0 {
		t.Errorf("a font change keeps %d bytes for layouts it made stale", n)
	}
}
