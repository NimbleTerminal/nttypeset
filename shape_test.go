package nttypeset

import (
	"context"
	"math/rand/v2"
	"slices"
	"testing"
)

// drawnOrder is the runes of a one-line paragraph from left to right.
func drawnOrder(t *testing.T, e *Engine, spans []Span) []int {
	t.Helper()
	l := mustLayout(t, e, &Document{Blocks: []Block{{Kind: KindParagraph, Spans: spans}}}, 4000, LayoutOptions{})
	if err := l.Complete(context.Background()); err != nil {
		t.Fatal(err)
	}
	var order []int
	for i, op := range l.ops {
		if op.run == nil {
			continue
		}
		if op.baseline != l.ops[0].baseline {
			t.Fatalf("%q takes more than a line", string(op.text))
		}
		if i > 0 && op.rect.Min.X < l.ops[i-1].rect.Min.X {
			t.Fatalf("operations of %q are not from left to right", string(op.text))
		}
		for _, g := range op.run.Glyphs {
			order = append(order, g.TextIndex())
		}
	}
	return order
}

func TestRightToLeftWordsOfSeveralStyles(t *testing.T) {
	e := testEngine(t)
	// Each letter is left of the one before it, and spaces are between words.
	spans := []Span{{Text: "אבג "}, {Text: "דהו", Style: Bold}, {Text: " זחט"}}
	if got, want := drawnOrder(t, e, spans), []int{10, 9, 8, 7, 6, 5, 4, 3, 2, 1, 0}; !slices.Equal(got, want) {
		t.Errorf("drew runes in order %v, want %v", got, want)
	}
	spans = []Span{{Text: "a אב "}, {Text: "גד", Style: Bold}, {Text: " z"}}
	if got, want := drawnOrder(t, e, spans), []int{0, 1, 6, 5, 4, 3, 2, 7, 8}; !slices.Equal(got, want) {
		t.Errorf("drew runes in order %v, want %v", got, want)
	}
}

func TestStylesDoNotReorderText(t *testing.T) {
	e, r := testEngine(t), rand.New(rand.NewPCG(1, 2))
	pieces := []string{"אבג", "דה", "ו", "سلام", "word", "ab", "12", "3,456", " ", " ", " ", "-", ".", "(", ")", "\"", "!", "%", "é", "Я"}
	for range 400 {
		var text []rune
		for range 1 + r.IntN(9) {
			text = append(text, []rune(pieces[r.IntN(len(pieces))])...)
		}
		var spans []Span
		for rest := text; len(rest) > 0; {
			n := 1 + r.IntN(len(rest))
			spans = append(spans, Span{Text: string(rest[:n]), Style: Style(r.IntN(8))})
			rest = rest[n:]
		}
		want := drawnOrder(t, e, []Span{{Text: string(text)}})
		if got := drawnOrder(t, e, spans); !slices.Equal(got, want) {
			t.Fatalf("%+q in %d spans draws runes in order %v, want %v as in one", string(text), len(spans), got, want)
		}
	}
}

func TestTurnsText(t *testing.T) {
	// Hebrew, Arabic, Syriac, N'Ko, their presentation forms, an ancient and a
	// modern script past the first plane, and the direction controls.
	for _, r := range "אسܐߊ\ufb1d\ufdf2\ufe8d\U00010900\U0001e900\u200f\u202b\u202e\u2067" {
		if !turnsText(r) {
			t.Errorf("%U does not turn text", r)
		}
	}
	for _, r := range "aéЯ—“”…•✓漢한क\ufe0f\ufeff😀" {
		if turnsText(r) {
			t.Errorf("%U turns text", r)
		}
	}
}
