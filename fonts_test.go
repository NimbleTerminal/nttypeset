package nttypeset

import (
	"strings"
	"testing"
	"unicode"

	"github.com/go-text/typesetting/font"
	"github.com/go-text/typesetting/shaping"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/math/fixed"
	"nimbleterminal.dev/nttypeset/internal/testfonts"
)

var testLook = FontLook{Name: testfonts.Name, Body: testfonts.Body, Code: testfonts.Code}

type countingSource struct {
	inner FaceSource
	calls map[string]int
}

func (c *countingSource) Face(family, variant string) ([]byte, error) {
	if c.calls == nil {
		c.calls = map[string]int{}
	}
	c.calls[family+"/"+variant]++
	return c.inner.Face(family, variant)
}

type funcSource func(family, variant string) ([]byte, error)

func (f funcSource) Face(family, variant string) ([]byte, error) { return f(family, variant) }

func TestResolveFont(t *testing.T) {
	look, err := ResolveFont("", "")
	if err != nil || look.Name != "readable" || look.Body != "Literata" || look.Code != "Iosevka" {
		t.Fatalf("default = %+v, %v", look, err)
	}
	look, err = ResolveFont("readable", "jetbrains")
	if err != nil || look.Code != "JetBrains Mono" || look.Body != "Literata" {
		t.Fatalf("jetbrains = %+v, %v", look, err)
	}
	_, err = ResolveFont("missing", "")
	if err == nil || err.Error() != `nttypeset: unknown font look "missing"` {
		t.Fatalf("unknown look err = %v", err)
	}
	_, err = ResolveFont("readable", "other")
	if err == nil || err.Error() != `nttypeset: mono override must be "jetbrains"` {
		t.Fatalf("bad override err = %v", err)
	}
	if got := FontKey("", ""); got != "readable/" {
		t.Fatalf("FontKey = %q", got)
	}
	if got := FontKey("compact", "jetbrains"); got != "compact/jetbrains" {
		t.Fatalf("FontKey = %q", got)
	}
}

func TestFontLooksTable(t *testing.T) {
	want := []FontLook{
		{"readable", "Literata", "Iosevka"},
		{"editorial", "Newsreader", "Iosevka"},
		{"technical", "IBM Plex Sans", "IBM Plex Mono"},
		{"compact", "Source Serif 4", "JetBrains Mono"},
	}
	got := FontLooks()
	if len(got) != len(want) {
		t.Fatalf("len = %d", len(got))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("look %d = %+v, want %+v", i, got[i], want[i])
		}
	}
	got[0].Body = "changed"
	if FontLooks()[0].Body != "Literata" {
		t.Error("FontLooks returned the internal table")
	}
}

func TestStyleVariant(t *testing.T) {
	cases := []struct {
		s    Style
		want string
	}{
		{0, VariantRegular},
		{Bold | Mono, VariantBold},
		{Italic, VariantItalic},
		{Bold | Italic | Strike, VariantBoldItalic},
	}
	for _, c := range cases {
		if got := c.s.Variant(); got != c.want {
			t.Errorf("Style(%d).Variant() = %q, want %q", c.s, got, c.want)
		}
	}
	if VariantRegular != "Regular" || VariantBold != "Bold" || VariantItalic != "Italic" || VariantBoldItalic != "BoldItalic" {
		t.Error("variant constants changed")
	}
}

func TestLoadFacesLoadsEightFaces(t *testing.T) {
	src := &countingSource{inner: testfonts.Source}
	faces, err := loadFaces(src, testLook)
	if err != nil {
		t.Fatal(err)
	}
	for i, f := range faces {
		if f == nil {
			t.Errorf("face %d is nil", i)
		}
	}
	if src.calls["Go Mono/BoldItalic"] == 0 || src.calls["Go/Regular"] == 0 {
		t.Errorf("calls = %v", src.calls)
	}
}

func TestLoadFacesNamesMissingFamily(t *testing.T) {
	look, err := ResolveFont("", "")
	if err != nil {
		t.Fatal(err)
	}
	_, err = loadFaces(testfonts.Source, look)
	if err == nil || !strings.Contains(err.Error(), "Literata") {
		t.Fatalf("err = %v, want one naming Literata", err)
	}
	if !strings.Contains(err.Error(), VariantRegular) {
		t.Errorf("err = %v, want it to name the variant", err)
	}
}

func TestLoadFacesRejectsBadBytes(t *testing.T) {
	src := funcSource(func(family, variant string) ([]byte, error) { return []byte("not a font"), nil })
	_, err := loadFaces(src, testLook)
	if err == nil || !strings.Contains(err.Error(), "font Go "+VariantRegular+":") {
		t.Fatalf("err = %v, want one naming the family and variant", err)
	}
}

// corruptSource serves bad bytes for every face of the built-in families.
type corruptSource []byte

func (c corruptSource) Face(family, variant string) ([]byte, error) { return c, nil }

func TestLoadFacesRejectsCorruptBytes(t *testing.T) {
	half := goregular.TTF[:len(goregular.TTF)/2]
	flipped := xorEvery(goregular.TTF, 0, 50, 0xff)
	// This corruption makes go-text's ParseTTF panic (slice bounds out of
	// range); the two above are returned as errors by ParseTTF itself.
	panicky := xorEvery(goregular.TTF, 10, 1, 0x01)
	for name, data := range map[string][]byte{"truncated": half, "flipped": flipped, "panicky": panicky} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if p := recover(); p != nil {
					t.Fatalf("NewEngine panicked: %v", p)
				}
			}()
			e, err := NewEngine(WithFonts(corruptSource(data)))
			if err == nil || e != nil {
				t.Fatalf("NewEngine = %v, %v; want an error", e, err)
			}
			if !strings.Contains(err.Error(), "font Literata "+VariantRegular+":") {
				t.Fatalf("err = %v, want one naming the family and variant", err)
			}
		})
	}
}

// xorEvery returns a copy of data with width bytes XORed by x at every
// 1,000 bytes from offset.
func xorEvery(data []byte, offset, width int, x byte) []byte {
	out := append([]byte(nil), data...)
	for i := offset; i < len(out); i += 1000 {
		for j := i; j < min(i+width, len(out)); j++ {
			out[j] ^= x
		}
	}
	return out
}

func TestLoadFaceRecoversSourcePanic(t *testing.T) {
	src := funcSource(func(family, variant string) ([]byte, error) { panic("source broke") })
	_, err := loadFace(src, "Go", VariantBold)
	if err == nil || err.Error() != "font Go Bold: source broke" {
		t.Fatalf("err = %v", err)
	}
}

func TestFallbackRecoversCorruptBytes(t *testing.T) {
	// The primary faces load; the fallback family's bytes make go-text panic.
	panicky := xorEvery(goregular.TTF, 10, 1, 0x01)
	src := funcSource(func(family, variant string) ([]byte, error) {
		if family == "Literata" {
			return panicky, nil
		}
		return testfonts.Source.Face(family, variant)
	})
	f, err := newFaces(src, testLook)
	if err != nil {
		t.Fatal(err)
	}
	m := fallbackMap{f: f, style: 0}
	if got := m.ResolveFace('漢'); got != f.faces[0] {
		t.Fatal("did not return the primary face")
	}
	if !f.fallbackFailed[0] || !f.missing['漢'] {
		t.Fatalf("failed=%v missing=%v", f.fallbackFailed, f.missing)
	}
}

func TestFallbackFailureCountsMissing(t *testing.T) {
	src := &countingSource{inner: testfonts.Source}
	f, err := newFaces(src, testLook)
	if err != nil {
		t.Fatal(err)
	}
	m := fallbackMap{f: f, style: 0}
	primary := f.faces[0]
	if got := m.ResolveFace('漢'); got != primary {
		t.Fatal("did not return the primary face")
	}
	if len(f.fallbackUsed) != 0 {
		t.Errorf("fallbackUsed = %v", f.fallbackUsed)
	}
	if !f.missing['漢'] {
		t.Errorf("missing = %v", f.missing)
	}
	if !f.fallbackFailed[0] {
		t.Error("fallbackFailed[0] not set")
	}
	n := src.calls["Literata/Regular"]
	if n != 1 {
		t.Fatalf("Literata calls = %d, want 1", n)
	}
	m.ResolveFace('漢')
	m.ResolveFace('字')
	if src.calls["Literata/Regular"] != n {
		t.Errorf("Face called again for a failed fallback: %v", src.calls)
	}
	if !f.missing['字'] {
		t.Error("second missing rune not recorded")
	}
	// Mono style asks for Iosevka and remembers its own failure.
	mm := fallbackMap{f: f, style: Mono}
	mm.ResolveFace('漢')
	if src.calls["Iosevka/Regular"] != 1 || !f.fallbackFailed[Mono] {
		t.Errorf("mono fallback: %v", src.calls)
	}
}

func TestFallbackControlAndSpaceUsePrimary(t *testing.T) {
	src := &countingSource{inner: testfonts.Source}
	f, err := newFaces(src, testLook)
	if err != nil {
		t.Fatal(err)
	}
	m := fallbackMap{f: f, style: Bold}
	for _, r := range []rune{'\t', '\n', ' ', ' ', 0x1f} {
		if m.ResolveFace(r) != f.faces[Bold] {
			t.Errorf("%U did not resolve to primary", r)
		}
	}
	if len(f.missing) != 0 || f.fallbackFailed[Bold] || len(src.calls) != 8 {
		t.Errorf("missing=%v failed=%v calls=%v", f.missing, f.fallbackFailed, src.calls)
	}
}

func TestFallbackLoadsOncePerStyleWhenSourceHasFamily(t *testing.T) {
	// A source that serves Literata and Iosevka lets the fallback load. The Go
	// fonts share one glyph set, so the rune is still missing, but the fallback
	// face is loaded once and kept.
	src := &countingSource{inner: funcSource(func(family, variant string) ([]byte, error) {
		switch family {
		case "Literata":
			family = testfonts.Body
		case "Iosevka":
			family = testfonts.Code
		}
		return testfonts.Source.Face(family, variant)
	})}
	f, err := newFaces(src, testLook)
	if err != nil {
		t.Fatal(err)
	}
	m := fallbackMap{f: f, style: Italic}
	m.ResolveFace('漢')
	m.ResolveFace('字')
	if f.fallback[Italic] == nil || f.fallbackFailed[Italic] {
		t.Error("fallback should have loaded")
	}
	if src.calls["Literata/Italic"] != 1 {
		t.Errorf("calls = %v", src.calls)
	}
	if !f.missing['漢'] || len(f.fallbackUsed) != 0 {
		t.Errorf("missing=%v used=%v", f.missing, f.fallbackUsed)
	}
}

func TestMissingCappedAt32(t *testing.T) {
	f, err := newFaces(testfonts.Source, testLook)
	if err != nil {
		t.Fatal(err)
	}
	m := fallbackMap{f: f, style: 0}
	for r := rune(0x4e00); r < 0x4e00+100; r++ {
		m.ResolveFace(r)
	}
	if len(f.missing) != 32 {
		t.Errorf("missing = %d, want 32", len(f.missing))
	}
}

func TestNoLigatures(t *testing.T) {
	if len(noLigatures) != 4 {
		t.Fatalf("len = %d", len(noLigatures))
	}
	for _, f := range noLigatures {
		if f.Value != 0 {
			t.Errorf("%v enabled", f.Tag)
		}
	}
}

// covers is a cmap with the runes of has alone. The Go fonts have no combining
// accents, so those get the glyph of the letter o.
type covers struct {
	font.Cmap
	has string
}

func (c covers) Lookup(r rune) (font.GID, bool) {
	if !strings.ContainsRune(c.has, r) {
		return 0, false
	}
	if unicode.IsMark(r) {
		r = 'o'
	}
	return c.Cmap.Lookup(r)
}

// An accent can only be placed over a letter of its own run, so both must be
// in one font when any has both.
func TestAccentsShareTheFontOfTheirLetter(t *testing.T) {
	const acute, overline = "\u0301", "\u0305"
	for _, tc := range []struct {
		name, text        string
		primary, fallback string
		want              string // The font of each rune: p or f.
	}{
		{"letter only in the fallback", "aЯ" + acute + "b", "ab" + acute, "abЯ" + acute, "pffp"},
		{"accent only in the fallback", "ax" + overline + "b", "abx", "abx" + overline, "pffp"},
		{"second accent only in the fallback", "ax" + acute + overline, "ax" + acute, "ax" + acute + overline, "pfff"},
		{"accents from both fonts", "Я" + acute + overline + "a", "a" + acute, "aЯ" + acute + overline, "fffp"},
		{"no font has both", "ax" + overline + "b", "abx", overline, "ppfp"},
		{"all in the primary", "ax" + acute + "b", "abx" + acute, "abx" + acute, "pppp"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := testEngine(t)
			fallback, err := loadFace(aliasSource{}, fallbackBody, "Regular")
			if err != nil {
				t.Fatal(err)
			}
			primary := e.faces.faces[0]
			primary.Cmap = covers{primary.Cmap, tc.primary}
			fallback.Cmap = covers{fallback.Cmap, tc.fallback}
			e.faces.fallback[0] = fallback
			s, err := e.shapeForTest([]Span{{Text: tc.text}}, 25)
			if err != nil {
				t.Fatal(err)
			}
			got := ""
			for _, run := range s.runs {
				if run.Runes.Offset != len(got) {
					t.Fatalf("a run starts at rune %d, want %d", run.Runes.Offset, len(got))
				}
				name := "p"
				if run.Face == fallback {
					name = "f"
				}
				got += strings.Repeat(name, run.Runes.Count)
			}
			if got != tc.want {
				t.Errorf("fonts %s, want %s", got, tc.want)
			}
		})
	}
}

// Some fonts have positions for accents but leave out letters, such as the x
// of Literata. The shaper leaves an accent on those at the pen, after the letter.
func TestAccentsWithoutAPositionGoOverTheirLetter(t *testing.T) {
	const size = 100
	letters := "abxЯ"
	for _, text := range []string{"x\u0301", "ax\u0301b", "b\u0301Я\u0301", "x\u0301\u0301"} {
		e := testEngine(t)
		face := e.faces.faces[0]
		face.Cmap = covers{face.Cmap, letters + "\u0301"}
		face.GPOS.Lookups = []font.GPOSLookup{} // A table without this accent.
		s, err := e.shapeForTest([]Span{{Text: text}}, size)
		if err != nil {
			t.Fatal(err)
		}
		accents := 0
		for _, run := range s.runs {
			if run.Face != face {
				t.Errorf("%q: a run is not in the look's font", text)
			}
			var letter shaping.Glyph
			var pen, start, top fixed.Int26_6
			for _, g := range run.Glyphs {
				if g.Advance != 0 {
					letter, start, top = g, pen, g.YBearing
					pen += g.Advance
					continue
				}
				accents++
				middle := pen + g.XOffset + g.XBearing + g.Width/2
				if off := middle - (start + letter.Advance/2); off < -64 || off > 64 {
					t.Errorf("%q: accent %d is %v pixels off the middle of its letter", text, accents, off)
				}
				if bottom := g.YOffset + g.YBearing + g.Height; bottom < top-fixed.I(size)/4 {
					t.Errorf("%q: accent %d is %v below the top of what it is over", text, accents, top-bottom)
				}
				if g.YOffset <= 0 {
					t.Errorf("%q: accent %d is not raised over its letter", text, accents)
				}
				top = g.YOffset + g.YBearing
			}
		}
		if want := strings.Count(text, "\u0301"); accents != want {
			t.Errorf("%q: %d accents, want %d", text, accents, want)
		}
	}
}

// The numbers are those of the fonts named, at 1,000 pixels an em.
func TestStrayAccent(t *testing.T) {
	glyph := func(advance, offset, bearing, width int) shaping.Glyph {
		return shaping.Glyph{Advance: fixed.I(advance), XOffset: fixed.I(offset), XBearing: fixed.I(bearing), Width: fixed.I(width)}
	}
	for _, tc := range []struct {
		name           string
		letter, accent shaping.Glyph
		text           string
		want           bool
	}{
		{"Literata x, no position", glyph(567, 0, 7, 557), glyph(0, 0, -140, 280), "x\u0304", true},
		{"JetBrains Mono x, a cell to the right", glyph(600, 0, 50, 500), glyph(0, 0, 140, 320), "x\u0304", true},
		{"Literata m, placed", glyph(970, 0, 46, 893), glyph(0, -476, -151, 303), "m\u0302", false},
		{"Iosevka x, drawn over the letter", glyph(500, 0, 54, 392), glyph(0, 0, -400, 300), "x\u0304", false},
		{"right to left, the letter after its accent", glyph(0, 0, -140, 280), glyph(567, 0, 7, 557), "\u05d0\u0301", false},
		{"Arabic mark", glyph(567, 0, 7, 557), glyph(0, 0, -140, 280), "\u0628\u064e", false},
		{"Devanagari mark", glyph(567, 0, 7, 557), glyph(0, 0, -140, 280), "\u0915\u0941", false},
	} {
		if got := strayAccent(tc.letter, tc.accent, []rune(tc.text)); got != tc.want {
			t.Errorf("%s: stray = %v, want %v", tc.name, got, tc.want)
		}
	}
}
