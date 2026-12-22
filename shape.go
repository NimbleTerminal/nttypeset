package nttypeset

import (
	"fmt"
	"image/color"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/alecthomas/chroma/v2"
	"github.com/go-text/typesetting/di"
	"github.com/go-text/typesetting/font"
	"github.com/go-text/typesetting/shaping"
	"golang.org/x/image/math/fixed"
)

// shaped is one paragraph's shaped runs and the per-rune attributes the
// painter needs. It is cached and shared; callers must not modify it.
type shaped struct {
	tokens []chroma.TokenType
	text   []rune
	runs   []shaping.Output
	styles []Style
	inks   []color.RGBA
	roles  []Role
	size   int
}

// shape shapes spans at size layout pixels, reusing the cache. It panics with
// a *LimitError for a paragraph over Limits.Runes, and with the context's
// error once the engine's context is done; the Layout boundary recovers both.
func (e *Engine) shape(spans []Span, size int) *shaped {
	e.check()
	count := 0
	for _, sp := range spans {
		count += utf8.RuneCountInString(sp.Text)
	}
	if count > e.limits.Runes {
		panic(&LimitError{
			What:  fmt.Sprintf("typeset paragraph exceeds %s runes", groupDigits(e.limits.Runes)),
			Limit: int64(e.limits.Runes),
		})
	}

	var key strings.Builder
	fmt.Fprintf(&key, "%d/", size)
	for _, s := range spans {
		fmt.Fprintf(&key, "%d:%d:%v:%d:%d:%s", s.Token, s.Style, s.Ink, s.Role, len(s.Text), s.Text)
	}
	k := key.String()
	if s := e.cache[k]; s != nil {
		return s
	}
	s := &shaped{size: size}
	for _, sp := range spans {
		r := []rune(sp.Text)
		s.text = append(s.text, r...)
		for range r {
			s.styles = append(s.styles, sp.Style)
			s.tokens = append(s.tokens, sp.Token)
			s.inks = append(s.inks, sp.Ink)
			s.roles = append(s.roles, sp.Role)
		}
	}
	offset := 0
	for _, sp := range spans {
		end := offset + utf8.RuneCountInString(sp.Text)
		if end == offset {
			continue
		}
		in := shaping.Input{
			Text: s.text, RunStart: offset, RunEnd: end,
			Direction: di.DirectionLTR, Face: e.faces.faces[sp.Style&7],
			FontFeatures: noLigatures, Size: fixed.I(size),
		}
		for _, run := range joinAccents(e.segmenter.Split(in, fallbackMap{e.faces, sp.Style})) {
			s.runs = append(s.runs, e.shapeRun(run))
		}
		offset = end
	}
	// The cache is bounded by an estimate of its size: each entry, run, rune and
	// glyph with its share of the slices and the map. Eviction is simple: when
	// the next entry would not fit, drop everything.
	bytes := 256 + len(s.text)*28 + len(k)
	for _, r := range s.runs {
		bytes += 128 + len(r.Glyphs)*128
	}
	if e.cacheBytes+bytes > e.limits.ShapeCache {
		e.cache = map[string]*shaped{}
		e.cacheBytes = 0
	}
	if bytes <= e.limits.ShapeCache {
		e.cache[k] = s
		e.cacheBytes += bytes
	}
	return s
}

// joinAccents moves the bounds of runs that part a combining mark from its
// letter, as the shaper places a mark only over a letter of its own run. The
// segmenter picks a font for each rune, so a letter and its mark can get two:
// the mark joins the letter if the letter's font has it, or else the letter
// joins the mark if the mark's font has the letter. It reuses runs.
func joinAccents(runs []shaping.Input) []shaping.Input {
	out := runs[:0]
	for _, run := range runs {
		if n := len(out); n > 0 && out[n-1].RunEnd == run.RunStart {
			letter := &out[n-1]
			for run.RunStart < run.RunEnd && unicode.IsMark(run.Text[run.RunStart]) && hasGlyphs(letter.Face, run.Text[run.RunStart:run.RunStart+1]) {
				run.RunStart++
				letter.RunEnd++
			}
			if run.RunStart == run.RunEnd {
				continue
			}
			start := run.RunStart
			for start > letter.RunStart && unicode.IsMark(run.Text[start]) {
				start--
			}
			if hasGlyphs(run.Face, run.Text[start:run.RunStart]) {
				run.RunStart, letter.RunEnd = start, start
				if letter.RunStart == start {
					out = out[:n-1]
				}
			}
		}
		out = append(out, run)
	}
	return out
}

// hasGlyphs reports whether face has a glyph for every rune of text.
func hasGlyphs(face *font.Face, text []rune) bool {
	return !slices.ContainsFunc(text, func(r rune) bool {
		_, ok := face.NominalGlyph(r)
		return !ok
	})
}

// shapeRun shapes in, and puts the accents its font has no position for where
// HarfBuzz puts those of a font without any positions: centered over the
// letter and clear of its ink. Many fonts leave some letters out.
func (e *Engine) shapeRun(in shaping.Input) shaping.Output {
	run := e.shaper.Shape(in)
	var plain []shaping.Glyph // The run without the font's positions, once needed.
	for i, end := 0, 0; i < len(run.Glyphs); i = end {
		cluster := run.Glyphs[i]
		end = i + max(1, cluster.GlyphsCount())
		text := in.Text[cluster.TextIndex() : cluster.TextIndex()+cluster.RunesCount()]
		if !slices.ContainsFunc(run.Glyphs[i+1:end], func(g shaping.Glyph) bool { return strayAccent(cluster, g, text) }) {
			continue
		}
		if plain == nil {
			unplaced := in
			unplaced.Face = e.faces.withoutPositions(in.Face)
			plain = e.shaper.Shape(unplaced).Glyphs
			if !slices.EqualFunc(run.Glyphs, plain, func(a, b shaping.Glyph) bool { return a.GlyphID == b.GlyphID }) {
				break
			}
		}
		// Offsets are from the pen, which the font's kerning can have moved.
		var moved fixed.Int26_6
		for j := i + 1; j < end; j++ {
			moved += plain[j-1].Advance - run.Glyphs[j-1].Advance
			run.Glyphs[j].XOffset = plain[j].XOffset + moved
			run.Glyphs[j].YOffset = plain[j].YOffset
		}
	}
	return run
}

// strayAccent reports whether the font left an accent on letter without a
// position: at the pen, with its ink away from the letter's middle. A font can
// also draw its accents back over the letter, which needs none. text is what
// the two are for; only U+0300 to U+036F, the accents of Latin, Greek and
// Cyrillic, belong in the middle.
func strayAccent(letter, accent shaping.Glyph, text []rune) bool {
	if len(text) < 2 || slices.ContainsFunc(text[1:], func(r rune) bool { return r < 0x300 || r > 0x36f }) {
		return false
	}
	off := letter.Advance/2 + accent.XBearing + accent.Width/2
	return accent.Advance == 0 && accent.XOffset == 0 && accent.YOffset == 0 && max(off, -off) > letter.Advance/4
}

// groupDigits formats n with thousands separators: 16384 becomes "16,384".
func groupDigits(n int) string {
	s := fmt.Sprint(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}
