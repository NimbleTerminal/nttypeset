package nttypeset

import (
	"context"
	"errors"
	"fmt"
	"image"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestLimitsDefaults(t *testing.T) {
	got := Limits{}.withDefaults()
	want := Limits{
		Blocks:     32768,
		Runs:       32768,
		Runes:      16384,
		Glyphs:     262144,
		Operations: 32768,
		Height:     11250000,
		Pixels:     32 << 20,
		Deadline:   15 * time.Second,
		ShapeCache: 32 << 20,
		GlyphCache: 32 << 20,
		ImageCache: 32 << 20,
		Em:         4096,
	}
	if got != want {
		t.Fatalf("defaults = %+v, want %+v", got, want)
	}
}

func TestLimitsOnlyLower(t *testing.T) {
	if g := (Limits{Glyphs: 1 << 30}).withDefaults().Glyphs; g != 262144 {
		t.Fatalf("raised Glyphs = %d, want 262144", g)
	}
	if g := (Limits{Glyphs: 100}).withDefaults().Glyphs; g != 100 {
		t.Fatalf("lowered Glyphs = %d, want 100", g)
	}
	if g := (Limits{Glyphs: -5}).withDefaults().Glyphs; g != 262144 {
		t.Fatalf("negative Glyphs = %d, want the default 262144", g)
	}
	if d := (Limits{Deadline: -time.Second}).withDefaults().Deadline; d != 15*time.Second {
		t.Fatalf("negative Deadline = %v, want 15s", d)
	}
	if d := (Limits{Deadline: time.Hour}).withDefaults().Deadline; d != 15*time.Second {
		t.Fatalf("raised Deadline = %v, want 15s", d)
	}
	if d := (Limits{Deadline: time.Second}).withDefaults().Deadline; d != time.Second {
		t.Fatalf("lowered Deadline = %v, want 1s", d)
	}
}

func TestLimitErrorIs(t *testing.T) {
	err := error(&LimitError{What: "typeset layout exceeds 15 seconds"})
	if !errors.Is(err, ErrLimit) {
		t.Fatal("errors.Is(err, ErrLimit) = false")
	}
	if err.Error() != "typeset layout exceeds 15 seconds" {
		t.Fatalf("message = %q", err.Error())
	}
	if errors.Is(err, errors.New("other")) {
		t.Fatal("matched an unrelated error")
	}
}

func TestBoundsFit(t *testing.T) {
	if w, h := (Bounds{Width: 100}).Fit(400, 200); w != 100 || h != 50 {
		t.Fatalf("Fit = %d,%d, want 100,50", w, h)
	}
	if w, h := (Bounds{}).Fit(400, 200); w != 400 || h != 200 {
		t.Fatalf("zero Fit = %d,%d, want 400,200", w, h)
	}
	if w, h := (Bounds{Height: 50}).Fit(400, 200); w != 100 || h != 50 {
		t.Fatalf("Height Fit = %d,%d, want 100,50", w, h)
	}
	if w, h := (Bounds{Width: 1000}).Fit(400, 200); w != 400 || h != 200 {
		t.Fatalf("enlarging Fit = %d,%d, want 400,200", w, h)
	}
	if o := (Bounds{Align: "center"}).Offset(300, 100); o != 100 {
		t.Fatalf("center Offset = %d, want 100", o)
	}
	if o := (Bounds{Align: "right"}).Offset(300, 100); o != 200 {
		t.Fatalf("right Offset = %d, want 200", o)
	}
	if o := (Bounds{Align: "right"}).Offset(50, 100); o != 0 {
		t.Fatalf("overflow Offset = %d, want 0", o)
	}
	if o := (Bounds{}).Offset(300, 100); o != 0 {
		t.Fatalf("left Offset = %d, want 0", o)
	}
}

// allocated is how many bytes f allocates, kept or not.
func allocated(f func()) uint64 {
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	f()
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

// The deadline stops a block part-way, not only the block after it.
func TestDeadlineStopsInsideABlock(t *testing.T) {
	e, err := NewEngine(WithFonts(aliasSource{}), WithLimits(Limits{Deadline: time.Millisecond}))
	if err != nil {
		t.Fatal(err)
	}
	doc := &Document{Blocks: []Block{{Spans: []Span{{Text: strings.Repeat("\n", 1<<20)}}}}}
	l := mustLayout(t, e, doc, 800, LayoutOptions{})
	err = l.Complete(context.Background())
	var le *LimitError
	if !errors.As(err, &le) || le.What != "typeset layout exceeds 0.001 seconds" || le.Limit != int64(time.Millisecond) {
		t.Fatalf("err = %v, want the deadline", err)
	}
	if l.Laid() != 0 || len(l.Starts()) != 0 {
		t.Fatal("the abandoned block was kept")
	}
}

// A small picture of a huge glyph costs about the picture, not the glyph.
func TestHugeGlyphAllocatesForThePicture(t *testing.T) {
	doc := &Document{Blocks: []Block{{Spans: []Span{{Text: "M"}}, Size: 1024}}}
	l := mustLayout(t, testEngine(t), doc, 2000, LayoutOptions{})
	if err := l.Complete(context.Background()); err != nil {
		t.Fatal(err)
	}
	var img *image.RGBA
	n := allocated(func() { // 1,024 layout pixels at scale 4 is the largest em, 4,096.
		img = mustRaster(t, l, View{Top: 500, Left: 100, Width: 200, Height: 16, Scale: 4}, LightPalette())
	})
	if n > 8<<20 {
		t.Errorf("an 800x64 raster allocated %d MiB", n>>20)
	}
	if img.RGBAAt(0, 32) == img.RGBAAt(400, 32) && img.RGBAAt(400, 32) == img.RGBAAt(799, 32) {
		t.Error("the glyph's stems are not in the picture")
	}
}

// The shaped-run cache counts what its entries hold, so its limit bounds the
// memory it keeps.
func TestShapeCacheAccountsForItsMemory(t *testing.T) {
	const limit = 4 << 20
	e, err := NewEngine(WithFonts(aliasSource{}), WithLimits(Limits{ShapeCache: limit}))
	if err != nil {
		t.Fatal(err)
	}
	live := liveHeap()
	for i := 0; e.cacheBytes < limit*9/10; i++ {
		var spans []Span
		for j, r := range fmt.Sprintf("%012d", i) { // a run a rune
			spans = append(spans, Span{Text: string(r), Style: Style(j % 2)})
		}
		e.shape(spans, 25)
	}
	if n := liveHeap() - live; n > limit*5/4 {
		t.Errorf("a cache limited to %d KiB holds %d KiB", limit>>10, n>>10)
	}
	runtime.KeepAlive(e)
}

// liveHeap is the heap in use after a collection.
func liveHeap() int64 {
	var m runtime.MemStats
	runtime.GC()
	runtime.GC()
	runtime.ReadMemStats(&m)
	return int64(m.HeapAlloc)
}
