package nttypeset

import (
	"context"
	"image"
	"image/color"
	"strings"
	"testing"
	"unicode"

	"golang.org/x/image/math/fixed"
)

const selectWidth = 400

// selectDocument mirrors the gloss selection fixture: a heading, two
// paragraphs, a two-line code block, a table, and a paragraph that wraps.
func selectDocument() *Document {
	return &Document{Blocks: []Block{
		{Kind: KindHeading, Spans: []Span{{Text: "Title", Style: Bold}}, Size: 50},
		{Kind: KindParagraph, Spans: []Span{{Text: "Hello wide world of words."}}},
		{Kind: KindParagraph, Spans: []Span{{Text: "Second paragraph here."}}},
		{Kind: KindCode, Spans: []Span{{Text: "code line one\ncode line two", Style: Mono}}},
		{Kind: KindTable, Rows: [][][]Span{
			{{{Text: "A", Style: Bold}}, {{Text: "B", Style: Bold}}},
			{{{Text: "alpha"}}, {{Text: "beta"}}},
		}},
		{Kind: KindParagraph, Spans: []Span{{Text: strings.Repeat("wrapped words ", 40) + "end."}}},
	}}
}

func selectLayout(t *testing.T, e *Engine, doc *Document, width int, opts LayoutOptions) *Layout {
	t.Helper()
	l := mustLayout(t, e, doc, width, opts)
	if err := l.Ensure(context.Background(), 100000); err != nil {
		t.Fatal(err)
	}
	return l
}

// runAt is the first text operation whose paragraph holds s, and the page x
// where s starts in it.
func runAt(t *testing.T, l *Layout, s string) (*operation, int) {
	t.Helper()
	for i := range l.ops {
		op := &l.ops[i]
		if op.run == nil || op.gutter {
			continue
		}
		at := strings.Index(string(op.text), s)
		if at < 0 {
			continue
		}
		r := len([]rune(string(op.text)[:at]))
		if r < op.run.Runes.Offset || r >= op.run.Runes.Offset+op.run.Runes.Count {
			continue
		}
		return op, runX(op, r-op.run.Runes.Offset)
	}
	t.Fatalf("no run holds %q", s)
	return nil, 0
}

func mid(op *operation) int { return (op.rect.Min.Y + op.rect.Max.Y) / 2 }

// endX is the page x just inside the end of s in op's paragraph.
func endX(op *operation, s string) int {
	return runX(op, strings.Index(string(op.text), s)+len([]rune(s))-op.run.Runes.Offset) - 1
}

func TestTypesetSelectionTextAndPlaces(t *testing.T) {
	ctx := context.Background()
	e := testEngine(t)
	doc := selectDocument()
	l := selectLayout(t, e, doc, selectWidth, LayoutOptions{})
	from, x0 := runAt(t, l, "wide")
	to, _ := runAt(t, l, "Second")
	s, err := l.Select(ctx, Selection{
		Anchor: Place{Point: image.Pt(x0+1, mid(from))},
		Focus:  Place{Point: image.Pt(endX(to, "Second"), mid(to))},
	})
	if err != nil || s == nil {
		t.Fatalf("select: %v %v", s, err)
	}
	const want = "wide world of words.\n\nSecond"
	if got := s.Text(); got != want {
		t.Fatalf("selected %q", got)
	}
	p := s.Places()
	if !p.Anchor.Placed || !p.Focus.Placed || p.Anchor.Block == p.Focus.Block {
		t.Fatalf("places not resolved: %+v", p)
	}
	if p.Anchor.Point != image.Pt(x0+1, mid(from)) {
		t.Fatalf("anchor point not kept: %+v", p.Anchor)
	}
	// The same text reads back when the places, not the points, are given,
	// in either order and at another width.
	reversed := Selection{Anchor: p.Focus, Focus: p.Anchor}
	reversed.Anchor.Point, reversed.Focus.Point = image.Point{}, image.Point{}
	wide := selectLayout(t, e, doc, 2*selectWidth, LayoutOptions{})
	ws, err := wide.Select(ctx, reversed)
	if err != nil || ws == nil || ws.Text() != want {
		t.Fatalf("reflowed selection %v %v", ws, err)
	}
	p.Anchor.Point, p.Focus.Point = image.Point{}, image.Point{}
	if got := ws.Places(); got.Anchor != p.Focus || got.Focus != p.Anchor {
		t.Fatalf("places changed across widths: %+v", got)
	}
	// A place that is not in the document selects nothing.
	gone, err := l.Select(ctx, Selection{Anchor: Place{Block: 99, Placed: true}, Focus: p.Focus})
	if err != nil || gone != nil {
		t.Fatalf("missing place selected %v %v", gone, err)
	}
	gone, err = l.Select(ctx, Selection{Anchor: p.Anchor, Focus: Place{Block: 1, Para: 7, Placed: true}})
	if err != nil || gone != nil {
		t.Fatalf("missing paragraph selected %v %v", gone, err)
	}
}

func TestTypesetSelectionSeparators(t *testing.T) {
	ctx := context.Background()
	e := testEngine(t)
	l := selectLayout(t, e, selectDocument(), selectWidth, LayoutOptions{})
	pick := func(from, to string) string {
		t.Helper()
		a, x0 := runAt(t, l, from)
		b, _ := runAt(t, l, to)
		s, err := l.Select(ctx, Selection{
			Anchor: Place{Point: image.Pt(x0+1, mid(a))},
			Focus:  Place{Point: image.Pt(endX(b, to), mid(b))},
		})
		if err != nil || s == nil {
			t.Fatalf("select: %v %v", s, err)
		}
		return s.Text()
	}
	if got := pick("code line one", "code line two"); got != "code line one\ncode line two" {
		t.Fatalf("code lines %q", got)
	}
	if got := pick("alpha", "beta"); got != "alpha\tbeta" {
		t.Fatalf("table cells %q", got)
	}
	if got := pick("Title", "Hello"); got != "Title\n\nHello" {
		t.Fatalf("blocks %q", got)
	}
	got := pick("wrapped", "end.")
	if strings.Contains(got, "  ") || strings.Contains(got, "\n") || !strings.HasSuffix(got, "end.") || strings.Count(got, "wrapped") != 40 {
		t.Fatalf("wrapped paragraph %q", got)
	}
	// Points off the text snap to the nearest line: the margin left of a
	// line is its start, below the last line is its end.
	a, _ := runAt(t, l, "Hello")
	s, err := l.Select(ctx, Selection{Anchor: Place{Point: image.Pt(0, a.rect.Min.Y)}, Focus: Place{Point: image.Pt(1<<20, 1<<20)}})
	if err != nil || s == nil || !strings.HasPrefix(s.Text(), "Hello wide") || !strings.HasSuffix(s.Text(), "end.") {
		t.Fatalf("snapped selection %v %v", s, err)
	}
}

func TestTypesetSelectionHighlight(t *testing.T) {
	ctx := context.Background()
	e := testEngine(t)
	l := selectLayout(t, e, selectDocument(), selectWidth, LayoutOptions{})
	view := View{Width: selectWidth, Height: 1200, Scale: 1}
	pal := LightPalette()
	plain, err := l.Raster(ctx, view, RasterOptions{Palette: pal})
	if err != nil {
		t.Fatal(err)
	}
	a, x0 := runAt(t, l, "wide")
	x1 := runX(a, strings.Index(string(a.text), "world")-a.run.Runes.Offset)
	y := mid(a)
	s, err := l.Select(ctx, Selection{Anchor: Place{Point: image.Pt(x0+1, y)}, Focus: Place{Point: image.Pt(x1-1, y)}})
	if err != nil || s == nil || s.Text() != "wide " {
		t.Fatalf("selected %v %v", s, err)
	}
	r, err := l.Raster(ctx, view, RasterOptions{Palette: pal, Selection: s})
	if err != nil {
		t.Fatal(err)
	}
	b := plain.Bounds()
	inside, outside := 0, 0
	for yy := b.Min.Y; yy < b.Max.Y; yy++ {
		for xx := b.Min.X; xx < b.Max.X; xx++ {
			before, after := plain.At(xx, yy), r.At(xx, yy)
			if before == after {
				continue
			}
			if color.RGBAModel.Convert(after) == pal.Selection {
				if xx >= x0 && xx < x1 && yy >= a.rect.Min.Y && yy < a.rect.Max.Y {
					inside++
				} else {
					outside++
				}
			}
		}
	}
	if inside == 0 || outside > 0 {
		t.Fatalf("highlight pixels inside %d outside %d", inside, outside)
	}
	// A selection of another layout is not drawn.
	other := selectLayout(t, e, selectDocument(), selectWidth, LayoutOptions{})
	r, err = l.Raster(ctx, view, RasterOptions{Palette: pal, Selection: mustSelect(t, other, s.Places())})
	if err != nil {
		t.Fatal(err)
	}
	if !equalImages(plain, r) {
		t.Fatal("a selection of another layout was drawn")
	}
}

func mustSelect(t *testing.T, l *Layout, s Selection) *Selected {
	t.Helper()
	sel, err := l.Select(context.Background(), s)
	if err != nil || sel == nil {
		t.Fatalf("select: %v %v", sel, err)
	}
	return sel
}

func equalImages(a, b *image.RGBA) bool {
	return a.Rect == b.Rect && string(a.Pix) == string(b.Pix)
}

// Copy uses logical text, including whitespace omitted by visual wrapping.
func TestTypesetSelectionPreservesWrappedText(t *testing.T) {
	ctx := context.Background()
	token := strings.Repeat("abcdefghij", 25)
	for _, tc := range []struct {
		name  string
		block Block
		want  string
	}{
		{"token", Block{Spans: []Span{{Text: token}}}, token},
		{"url", Block{Spans: []Span{{Text: "https://example.com/" + token}}}, "https://example.com/" + token},
		{"spaces", Block{Spans: []Span{{Text: strings.Repeat("café   résumé ", 20) + "end"}}}, strings.Repeat("café   résumé ", 20) + "end"},
		{"code", Block{Kind: KindCode, Spans: []Span{{Text: token + "   tail\n    next line", Style: Mono}}}, token + "   tail\n    next line"},
		{"styles", Block{Spans: []Span{{Text: "start "}, {Text: token, Style: Bold}, {Text: " end"}}}, "start " + token + " end"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := testEngine(t)
			doc := &Document{Blocks: []Block{tc.block}}
			l := selectLayout(t, e, doc, selectWidth, LayoutOptions{})
			s := mustSelect(t, l, Selection{Anchor: Place{Point: image.Pt(0, 0)}, Focus: Place{Point: image.Pt(99999, 99999)}})
			if got := s.Text(); got != tc.want {
				t.Fatalf("copy differs: got %q, want %q", got, tc.want)
			}
			// Placed endpoints preserve the exact bytes through font and width changes.
			if _, err := e.SetFonts("technical", ""); err != nil {
				t.Fatal(err)
			}
			wide := selectLayout(t, e, doc, 2*selectWidth, LayoutOptions{})
			ws, err := wide.Select(ctx, s.Places())
			if err != nil || ws == nil || ws.Text() != tc.want {
				t.Fatalf("reflowed copy %v: %v", ws, err)
			}
		})
	}
}

func TestSelectPastDocument(t *testing.T) {
	ctx := context.Background()
	e := testEngine(t)
	doc := selectDocument()
	l := mustLayout(t, e, doc, selectWidth, LayoutOptions{})
	s, err := l.Select(ctx, Selection{Anchor: Place{Placed: true, Block: 10_000}, Focus: Place{Placed: true}})
	if err != nil || s != nil {
		t.Fatalf("select past the document: %v %v", s, err)
	}
	if l.Laid() != len(doc.Blocks) {
		t.Fatalf("laid %d blocks, want %d", l.Laid(), len(doc.Blocks))
	}
	// Negative places and an empty layout are not found either.
	for _, p := range []Place{{Placed: true, Block: -1}, {Placed: true, Para: -1}, {Point: image.Pt(5, 5)}} {
		fresh := mustLayout(t, e, &Document{}, selectWidth, LayoutOptions{})
		if s, err := fresh.Select(ctx, Selection{Anchor: p, Focus: p}); err != nil || s != nil {
			t.Fatalf("empty layout selected %+v: %v %v", p, s, err)
		}
	}
	if s, err := l.Select(ctx, Selection{Anchor: Place{Placed: true, Block: -1}, Focus: Place{Placed: true}}); err != nil || s != nil {
		t.Fatalf("negative block selected: %v %v", s, err)
	}
	// A cancelled request is an error, not a panic.
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	late := mustLayout(t, e, doc, selectWidth, LayoutOptions{})
	if _, err := late.Select(cancelled, Selection{Anchor: Place{Placed: true, Block: 3}, Focus: Place{Placed: true}}); err == nil {
		t.Fatal("cancelled select returned no error")
	}
}

func TestSelectionSkipsGutterNumbers(t *testing.T) {
	ctx := context.Background()
	e := testEngine(t)
	doc, err := Lines(ctx, "alpha one\nbeta two\ngamma three\n", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	l := selectLayout(t, e, doc, 800, LayoutOptions{Numbers: true})
	// From the gutter of line 1 to the far corner: the numbers are not text.
	s := mustSelect(t, l, Selection{Anchor: Place{Point: image.Pt(0, 0)}, Focus: Place{Point: image.Pt(99999, 99999)}})
	const want = "alpha one\n\nbeta two\n\ngamma three"
	if got := s.Text(); got != want {
		t.Fatalf("selected %q, want %q", got, want)
	}
	if strings.IndexFunc(s.Text(), unicode.IsDigit) >= 0 {
		t.Fatalf("gutter digits in %q", s.Text())
	}
	p := s.Places()
	if p.Anchor.Para < 0 || p.Focus.Para < 0 {
		t.Fatalf("a gutter place: %+v", p)
	}
}

func TestNilSelected(t *testing.T) {
	var s *Selected
	if got := s.Places(); got != (Selection{}) {
		t.Fatalf("Places = %+v", got)
	}
	if got := s.Text(); got != "" {
		t.Fatalf("Text = %q", got)
	}
}

// selectAll is the text from the document's first rune to its last.
func selectAll(t *testing.T, l *Layout) string {
	t.Helper()
	first, last := -1, -1
	for i, op := range l.ops {
		if op.run != nil && !op.gutter {
			if first < 0 {
				first = i
			}
			last = i
		}
	}
	a, b := l.ops[first], l.ops[last]
	s, err := l.Select(context.Background(), Selection{
		Anchor: Place{Block: a.block, Para: a.para, Placed: true},
		Focus:  Place{Block: b.block, Para: b.para, Rune: 1 << 20, Placed: true},
	})
	if err != nil || s == nil {
		t.Fatalf("select: %v %v", s, err)
	}
	return s.Text()
}

func TestCopiedTableIsTheSameAtEveryWidth(t *testing.T) {
	one := func(s string) []Span { return []Span{{Text: s}} }
	doc := &Document{Blocks: []Block{
		{Kind: KindParagraph, Spans: one("before")},
		{Kind: KindTable, Rows: [][][]Span{
			{one("name"), one("notes"), one("n")},
			{one("ann"), one("some words that wrap in a narrow table"), one("1")},
			{one("bob"), nil, one("2")},
			{nil, one("two\nlines"), one("3")},
			{nil, nil, nil},
			{one("eve")},
			{one("joe"), one("over\n\nblank"), one("5"), one("left out")},
			{one("sue"), nil, one("6")},
		}},
		{Kind: KindTable, Rows: [][][]Span{{one("a"), one("b")}, {one("c"), one("d")}, {one("e"), one("f")}}},
		{Kind: KindParagraph, Spans: one("after")},
	}}
	const want = "before\n\n" +
		"name\tnotes\tn\n" +
		"ann\tsome words that wrap in a narrow table\t1\n" +
		"bob\t\t2\n" +
		"\ttwo\nlines\t3\n" +
		"\n" +
		"eve\n" +
		"joe\tover\n\nblank\t5\n" +
		"sue\t\t6" +
		"\n\na\tb\nc\td\ne\tf" +
		"\n\nafter"
	for _, width := range []int{1200, 700, 420, 330, 2*Margin + 60} {
		if got := selectAll(t, selectLayout(t, testEngine(t), doc, width, LayoutOptions{})); got != want {
			t.Errorf("%d wide:\n got %q\nwant %q", width, got, want)
		}
	}
}

func TestCopiedCodeKeepsItsBlankLines(t *testing.T) {
	const code = "\tif a {\n\n\t\tb()\n\n\n\t}"
	doc := &Document{Blocks: []Block{{Kind: KindCode, Spans: []Span{{Text: code, Style: Mono}}}}}
	if got := selectAll(t, selectLayout(t, testEngine(t), doc, 600, LayoutOptions{})); got != code {
		t.Errorf("copied %q, want %q", got, code)
	}
}

// hebrew is a paragraph of three words whose styles change between letters
// that touch, the case that puts runs next to each other from right to left.
func hebrew() []Span {
	return []Span{{Text: "אבג"}, {Text: "דהו", Style: Bold}, {Text: "זחט יכל"}}
}

func TestSelectionOfRightToLeftText(t *testing.T) {
	ctx := context.Background()
	text := []rune("אבגדהוזחט יכל")
	for _, width := range []int{600, 2*Margin + 70} {
		l := selectLayout(t, testEngine(t), &Document{Blocks: []Block{{Kind: KindParagraph, Spans: hebrew()}}}, width, LayoutOptions{})
		if got := selectAll(t, l); got != string(text) {
			t.Errorf("%d wide: copied %+q, want %+q", width, got, string(text))
		}
		for from := range text {
			for to := from + 1; to <= len(text); to++ {
				s, err := l.Select(ctx, Selection{Anchor: Place{Rune: from, Placed: true}, Focus: Place{Rune: to, Placed: true}})
				if err != nil || s == nil {
					t.Fatalf("select: %v %v", s, err)
				}
				if got, want := strings.TrimSpace(s.Text()), strings.TrimSpace(string(text[from:to])); got != want {
					t.Errorf("%d wide: runes %d to %d copy as %+q, want %+q", width, from, to, got, want)
				}
			}
		}
	}
}

func TestHighlightOfRightToLeftText(t *testing.T) {
	ctx := context.Background()
	l := selectLayout(t, testEngine(t), &Document{Blocks: []Block{{Kind: KindParagraph, Spans: []Span{{Text: "אבגד"}}}}}, 600, LayoutOptions{})
	if len(l.ops) != 1 {
		t.Fatalf("%d operations, want one run", len(l.ops))
	}
	op := &l.ops[0]
	// The first letter is the last glyph, at the right end.
	edges := []int{op.rect.Max.X}
	pos := fixed.I(op.rect.Max.X)
	for i := len(op.run.Glyphs) - 1; i >= 0; i-- {
		pos -= op.run.Glyphs[i].Advance
		edges = append(edges, pos.Round())
	}
	near := func(a, b int) bool { return a-b <= 1 && b-a <= 1 }
	for from := range 4 {
		for to := from + 1; to <= 4; to++ {
			s, err := l.Select(ctx, Selection{Anchor: Place{Rune: from, Placed: true}, Focus: Place{Rune: to, Placed: true}})
			if err != nil {
				t.Fatal(err)
			}
			x0, x1, ok := s.span(l, op)
			if !ok || !near(x0, edges[to]) || !near(x1, edges[from]) {
				t.Errorf("runes %d to %d highlight %d to %d (%v), want %d to %d", from, to, x0, x1, ok, edges[to], edges[from])
			}
			if m0, m1, ok := markSpan(Mark{Start: from, End: to}, op); !ok || m0 != x0 || m1 != x1 {
				t.Errorf("runes %d to %d are marked %d to %d (%v), and highlighted %d to %d", from, to, m0, m1, ok, x0, x1)
			}
		}
	}
	// A point takes the side of the letter it is nearest to.
	for i := range 4 {
		left, right := edges[i+1], edges[i]
		for x, want := range map[int]int{left + 1: i + 1, right - 2: i} {
			if c, ok := l.caretAt(image.Pt(x, mid(op))); !ok || l.placed(Place{}, c).Rune != want {
				t.Errorf("point %d of letter %d is rune %d, want %d", x, i, l.placed(Place{}, c).Rune, want)
			}
		}
	}
	// Beside the line is its start on the left and its end on the right, as
	// the page reads from left to right.
	for x, want := range map[int]int{0: 0, 599: 4} {
		if c, _ := l.caretAt(image.Pt(x, mid(op))); l.placed(Place{}, c).Rune != want {
			t.Errorf("point %d beside the line is rune %d, want %d", x, l.placed(Place{}, c).Rune, want)
		}
	}
}

func TestPlacePastTheTextIsItsEnd(t *testing.T) {
	doc := &Document{Blocks: []Block{{Kind: KindParagraph, Spans: []Span{{Text: "some words"}}}}}
	l := selectLayout(t, testEngine(t), doc, 600, LayoutOptions{})
	p := mustSelect(t, l, Selection{Anchor: Place{Rune: -5, Placed: true}, Focus: Place{Rune: 99, Placed: true}}).Places()
	if p.Anchor.Rune != 0 || p.Focus.Rune != len("some words") {
		t.Errorf("selected runes %d to %d, want 0 to %d", p.Anchor.Rune, p.Focus.Rune, len("some words"))
	}
}

func TestPointBesideRunsOfALine(t *testing.T) {
	at := func(l *Layout, x int) int {
		c, ok := l.caretAt(image.Pt(x, mid(&l.ops[0])))
		if !ok {
			t.Fatalf("no text at %d", x)
		}
		return c.rune
	}
	// The first runs of the text are the last of the line.
	l := selectLayout(t, testEngine(t), &Document{Blocks: []Block{{Kind: KindParagraph, Spans: hebrew()}}}, 600, LayoutOptions{})
	if left, right := at(l, 0), at(l, 599); left != 0 || right != 13 {
		t.Errorf("beside the line are runes %d and %d, want 0 and 13", left, right)
	}
	// Nor are they the start of a table, which is above it, or its end below.
	l = selectLayout(t, testEngine(t), &Document{Blocks: []Block{{Kind: KindTable, Rows: [][][]Span{{hebrew()}}}}}, 600, LayoutOptions{})
	above, _ := l.caretAt(image.Pt(300, 0))
	below, _ := l.caretAt(image.Pt(300, l.y+100))
	if above.rune != 0 || below.rune != 13 {
		t.Errorf("above and below a table are runes %d and %d, want 0 and 13", above.rune, below.rune)
	}
	// In the gap beside a code chip is the end of the run before the gap.
	l = selectLayout(t, testEngine(t), &Document{Blocks: []Block{{Kind: KindParagraph, Spans: []Span{{Text: "one"}, {Text: "two", Style: Code}, {Text: "three"}}}}}, 600, LayoutOptions{})
	var prev *operation
	gaps := 0
	for i := range l.ops {
		op := &l.ops[i]
		if op.run == nil {
			continue
		}
		if prev != nil && op.rect.Min.X > prev.rect.Max.X {
			gaps++
			if got, want := at(l, prev.rect.Max.X), prev.run.Runes.Offset+prev.run.Runes.Count; got != want {
				t.Errorf("the gap after %q is rune %d, want %d", string(prev.text[:want]), got, want)
			}
		}
		prev = op
	}
	if gaps != 2 {
		t.Errorf("%d gaps, want one on each side of the code chip", gaps)
	}
}

func TestDragOverATableWithWrappedCells(t *testing.T) {
	one := func(s string) []Span { return []Span{{Text: s}} }
	const long = "some words that wrap in a narrow table column"
	table := Block{Kind: KindTable, ColumnAlign: []string{"left", "left", "right"}, Rows: [][][]Span{
		{one("aa"), one("bb"), one("cccc")},
		{one("dd"), one(long), nil},
		{nil, one(long), one("ff")},
		{one("gg"), one(long), one("hh")},
	}}
	const all = "aa\tbb\tcccc\ndd\t" + long + "\n\t" + long + "\tff\ngg\t" + long + "\thh"
	l := selectLayout(t, testEngine(t), &Document{Blocks: []Block{
		{Kind: KindParagraph, Spans: one("before")}, table, {Kind: KindParagraph, Spans: one("after")}, table,
	}}, 330, LayoutOptions{})
	first, last := Place{Block: 1, Placed: true}, Place{Block: 1, Para: 11, Rune: 2, Placed: true}
	drag := func(name string, from Place, x, y int, want string) {
		t.Helper()
		s := mustSelect(t, l, Selection{Anchor: from, Focus: Place{Point: image.Pt(x, y)}})
		if got := s.Text(); got != want {
			t.Errorf("%s, at %d,%d:\n got %q\nwant %q", name, x, y, got, want)
		}
	}
	// lines is the rectangles of a paragraph's lines in the first table.
	lines := func(para int) (all []image.Rectangle) {
		for _, op := range l.ops {
			if op.run != nil && op.block == 1 && op.para == para && (len(all) == 0 || all[len(all)-1].Min.Y != op.rect.Min.Y) {
				all = append(all, op.rect)
			}
		}
		return all
	}
	middle := func(r image.Rectangle) int { return (r.Min.Y + r.Max.Y) / 2 }
	b := l.Bounds()[1]
	long1, long2, long3 := lines(4), lines(7), lines(10)
	if len(long1) < 3 || len(long2) < 3 || len(long3) < 3 {
		t.Fatalf("the long cells take %d, %d and %d lines, want 3 or more", len(long1), len(long2), len(long3))
	}
	for _, x := range []int{0, lines(9)[0].Min.X + 1, long3[0].Min.X + 20, lines(11)[0].Max.X, 1 << 20} {
		drag("down past the table", first, x, b.Max.Y+1, all)
		drag("up past the table", last, x, b.Min.Y-1, all)
		drag("down past the document", Place{Block: 3, Placed: true}, x, 1<<20, all)
	}
	end := long3[len(long3)-1]
	drag("right of a short cell, under its text", first, lines(11)[0].Max.X, middle(end), all)
	// The wider text of the first row shows where that column is.
	drag("left of the text in a column aligned right", first, lines(2)[0].Min.X+1, middle(long3[0]), strings.TrimSuffix(all, "\thh"))
	drag("under a short first cell", first, lines(9)[0].Max.X, middle(end), strings.TrimSuffix(all, "\t"+long+"\thh"))
	drag("in an empty last cell", first, lines(2)[0].Max.X, middle(long1[0]), "aa\tbb\tcccc\ndd\t"+long)
	drag("in an empty first cell", first, lines(0)[0].Min.X, middle(long2[len(long2)-1]), "aa\tbb\tcccc\ndd\t"+long)
	// So does a point on text, also where a long word is wider than its column.
	for _, width := range []int{330, 2*Margin + 40} {
		l := selectLayout(t, testEngine(t), &Document{Blocks: []Block{table}}, width, LayoutOptions{})
		outside := 0
		for i := range l.ops {
			op := &l.ops[i]
			if op.run == nil {
				continue
			}
			for x := op.rect.Min.X; x < op.rect.Max.X; x++ {
				p := image.Pt(x, middle(op.rect))
				hit, _ := l.TextAt(p)
				if c, _ := l.caretAt(p); c.para != hit.Para {
					outside++
				}
			}
		}
		if outside > 0 {
			t.Errorf("%d wide: %d points on text are a place in another cell", width, outside)
		}
	}
	// A point on the text of a cell is that text, as before.
	for _, op := range l.ops {
		if op.run == nil || op.block != 1 || op.rect != long3[1] {
			continue
		}
		p := mustSelect(t, l, Selection{Anchor: first, Focus: Place{Point: image.Pt(long3[1].Min.X, middle(long3[1]))}}).Places().Focus
		if p.Block != 1 || p.Para != 10 || p.Rune != op.run.Runes.Offset {
			t.Errorf("the start of a wrapped line is %+v, want rune %d", p, op.run.Runes.Offset)
		}
	}
}
