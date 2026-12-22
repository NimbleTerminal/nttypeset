package nttypeset

import (
	"context"
	"errors"
	"image"
	"image/color"
	"strings"
	"testing"

	"golang.org/x/image/math/fixed"
)

func TestStyledTablePaint(t *testing.T) {
	red := color.RGBA{220, 30, 40, 255}
	green := color.RGBA{20, 180, 70, 255}
	black := color.RGBA{0, 0, 0, 255}
	d := &Document{Blocks: []Block{{Kind: KindTable, Format: &BlockFormat{LineHeight: 20}, Rows: [][][]Span{{nil, nil}, {nil, nil}}, Table: &TableFormat{Cells: [][]CellFormat{
		{{Padding: Insets{Top: 3, Right: 4, Bottom: 5, Left: 6}, Background: red, Top: Border{2, black}, Right: Border{3, black}, Bottom: Border{4, black}, Left: Border{5, black}}, {Background: green}},
		{{}, {}},
	}}}}}
	e := testEngine(t)
	l := mustLayout(t, e, d, 300, LayoutOptions{})
	p := LightPalette()
	pic, err := l.Raster(context.Background(), View{Width: 300, Height: 200, Scale: 1}, RasterOptions{Palette: p})
	if err != nil {
		t.Fatal(err)
	}
	// Two equal 100px columns at x=50. Row 1 is 20+3+5+2+4=34px;
	// row 2 is 20px. These coordinates come from the fixture, not a golden.
	for _, sample := range []struct {
		x, y int
		c    color.RGBA
	}{
		{50, 60, black}, {100, 50, black}, {148, 60, black}, {100, 82, black},
		{56, 53, red}, {140, 78, red}, {170, 60, green}, {170, 82, green},
		{70, 85, p.Background}, {170, 85, p.Background}, {100, 103, p.Background},
	} {
		if got := pic.RGBAAt(sample.x, sample.y); got != sample.c {
			t.Errorf("(%d,%d)=%v want %v", sample.x, sample.y, got, sample.c)
		}
	}
	if l.Extent() != 154 {
		t.Errorf("extent=%d want 154", l.Extent())
	}
}

func TestStyledTableAlignmentAndSelection(t *testing.T) {
	ctx := context.Background()
	for _, align := range []string{"left", "center", "right"} {
		t.Run(align, func(t *testing.T) {
			text := "one two three four five six seven"
			d := &Document{Blocks: []Block{{Kind: KindTable, Size: 16, Format: &BlockFormat{}, Rows: [][][]Span{{{{Text: text, Href: "https://example.test"}}}}, Table: &TableFormat{Cells: [][]CellFormat{{{Padding: Insets{Left: 10, Right: 10}, TextAlign: align}}}}}}}
			e := testEngine(t)
			for _, width := range []int{220, 300} {
				l := mustLayout(t, e, d, width, LayoutOptions{})
				if err := l.Complete(ctx); err != nil {
					t.Fatal(err)
				}
				lines := map[int]image.Rectangle{}
				for _, op := range l.ops {
					if op.run != nil {
						lines[op.baseline] = lines[op.baseline].Union(op.rect)
					}
				}
				if len(lines) < 2 {
					t.Fatal("fixture did not wrap")
				}
				for _, r := range lines {
					left, right := Margin+10, width-Margin-10
					switch align {
					case "left":
						if r.Min.X != left {
							t.Errorf("left edge=%d want %d", r.Min.X, left)
						}
					case "right":
						if r.Max.X != right {
							t.Errorf("right edge=%d want %d", r.Max.X, right)
						}
					case "center":
						if delta := (r.Min.X - left) - (right - r.Max.X); delta < -1 || delta > 1 {
							t.Errorf("unbalanced center: %v", r)
						}
					}
					if _, ok := l.TextAt(image.Pt(r.Min.X+1, r.Min.Y+1)); !ok {
						t.Error("aligned text lost hit area")
					}
				}
				selected, err := l.Select(ctx, Selection{Anchor: Place{Block: 0, Para: 0, Rune: 0, Placed: true}, Focus: Place{Block: 0, Para: 0, Rune: len([]rune(text)), Placed: true}})
				if err != nil || selected == nil || selected.Text() != text {
					t.Fatalf("selection %v %v", selected, err)
				}
				if len(l.Links(View{Width: width, Height: 400, Scale: 1})) == 0 {
					t.Fatal("lost aligned link")
				}
			}
		})
	}
}

func TestStyledTableValidationAndLimits(t *testing.T) {
	good := func() *Document {
		return &Document{Blocks: []Block{{Kind: KindTable, Rows: [][][]Span{{nil}}, Table: &TableFormat{Cells: [][]CellFormat{{{}}}}}}}
	}
	for _, tc := range []struct {
		name   string
		mutate func(*Document)
	}{
		{"wrong kind", func(d *Document) { d.Blocks[0].Kind = KindParagraph }},
		{"missing row", func(d *Document) { d.Blocks[0].Table.Cells = nil }},
		{"ragged", func(d *Document) { d.Blocks[0].Rows[0] = append(d.Blocks[0].Rows[0], nil) }},
		{"negative inset", func(d *Document) { d.Blocks[0].Table.Cells[0][0].Padding.Left = -1 }},
		{"huge border", func(d *Document) { d.Blocks[0].Table.Cells[0][0].Left.Width = 65537 }},
		{"alignment", func(d *Document) { d.Blocks[0].Table.Cells[0][0].TextAlign = "justify" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := good()
			tc.mutate(d)
			if _, err := testEngine(t).Layout(d, 300, LayoutOptions{}); err == nil {
				t.Fatal("invalid style accepted")
			}
		})
	}
	e, err := NewEngine(WithFonts(aliasSource{}), WithLimits(Limits{Blocks: 1, Operations: 2}))
	if err != nil {
		t.Fatal(err)
	}
	d := good()
	d.Blocks[0].Rows[0] = append(d.Blocks[0].Rows[0], nil)
	d.Blocks[0].Table.Cells[0] = append(d.Blocks[0].Table.Cells[0], CellFormat{})
	if _, err := e.Layout(d, 300, LayoutOptions{}); !errors.Is(err, ErrLimit) {
		t.Fatal("cell budget", err)
	}
	d = good()
	d.Blocks[0].Rows[0][0] = []Span{{Text: strings.Repeat("word ", 100)}}
	l := mustLayout(t, e, d, 200, LayoutOptions{})
	if err := l.Complete(context.Background()); !errors.Is(err, ErrLimit) {
		t.Fatal("operation budget", err)
	}
	if l.Laid() != 0 || len(l.ops) != 0 {
		t.Fatal("failed table retained partial layout")
	}
	l = mustLayout(t, testEngine(t), good(), 200, LayoutOptions{})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := l.Complete(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal("cancellation", err)
	}
}

func TestLegacyTableDecorationUnchanged(t *testing.T) {
	e := testEngine(t)
	d := &Document{Blocks: []Block{{Kind: KindTable, Format: &BlockFormat{LineHeight: 20}, Rows: [][][]Span{{nil}, {nil}}}}}
	l := mustLayout(t, e, d, 300, LayoutOptions{})
	p := LightPalette()
	pic, err := l.Raster(context.Background(), View{Width: 300, Height: 200, Scale: 1}, RasterOptions{Palette: p})
	if err != nil {
		t.Fatal(err)
	}
	for _, sample := range []struct {
		y   int
		ink color.RGBA
	}{{60, p.Header}, {89, p.Border}, {100, p.Background}, {129, p.Border}} {
		if got := pic.RGBAAt(100, sample.y); got != sample.ink {
			t.Errorf("legacy y=%d: %v want %v", sample.y, got, sample.ink)
		}
	}
	if l.Extent() != 180 {
		t.Errorf("legacy extent=%d want 180", l.Extent())
	}
}

func TestStyledTableWideLayout(t *testing.T) {
	width := int(^uint(0) >> 1)
	ink := color.RGBA{10, 20, 30, 255}
	d := &Document{Blocks: []Block{{Kind: KindTable, Format: &BlockFormat{LineHeight: 20}, Rows: [][][]Span{{nil, nil}}, Table: &TableFormat{Cells: [][]CellFormat{{{Background: ink}, {Background: ink}}}}}}}
	l := mustLayout(t, testEngine(t), d, width, LayoutOptions{})
	if err := l.Complete(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(l.ops) != 2 {
		t.Fatalf("paint ops=%d", len(l.ops))
	}
	content := width - 2*Margin
	if l.ops[0].rect.Dx() != content/2 || l.ops[1].rect.Max.X != width-Margin || l.ops[0].rect.Max.X != l.ops[1].rect.Min.X {
		t.Fatal("overflow or gap in wide table", l.ops[0].rect, l.ops[1].rect)
	}
}

// A column as wide as its content needs holds a code chip on one line: the
// column's share counts the chip's padding.
func TestTableColumnsMakeRoomForCodeChips(t *testing.T) {
	e := testEngine(t)
	chip, plain := []Span{{Text: "configuration", Style: Mono | Code}}, []Span{{Text: "acknowledgements"}}
	natural := func(spans []Span) int {
		var advance fixed.Int26_6
		for _, r := range e.shape(spans, 25).runs {
			advance += r.Advance
		}
		return advance.Ceil() + 24
	}
	// Three columns, so that none is held to half the table.
	width := 2*Margin + natural(chip) + 2*chipPad(25) + 2*natural(plain)
	pad := CellFormat{Padding: Insets{Left: 12, Right: 12}}
	for name, format := range map[string]*TableFormat{"plain": nil, "styled": {Cells: [][]CellFormat{{pad, pad, pad}}}} {
		doc := &Document{Blocks: []Block{{Kind: KindTable, Rows: [][][]Span{{chip, plain, plain}}, Table: format}}}
		l := mustLayout(t, e, doc, width, LayoutOptions{})
		if err := l.Complete(context.Background()); err != nil {
			t.Fatal(err)
		}
		if got := chips(l); len(got) != 1 {
			t.Errorf("%s table: chips %v, want the code span on one line", name, got)
		}
	}
}

// Alignment moves a line as a whole: its chips stay behind their code.
func TestAlignedCellKeepsChipsBehindTheirText(t *testing.T) {
	cell := []Span{{Text: "a "}, {Text: "code", Style: Mono | Code}, {Text: " tail "}, {Text: "end", Style: Mono | Code}}
	for _, align := range []string{"left", "center", "right"} {
		doc := &Document{Blocks: []Block{{Kind: KindTable, Rows: [][][]Span{{cell}}, Table: &TableFormat{Cells: [][]CellFormat{{{TextAlign: align}}}}}}}
		l := mustLayout(t, testEngine(t), doc, 800, LayoutOptions{})
		if err := l.Complete(context.Background()); err != nil {
			t.Fatal(err)
		}
		var code []image.Rectangle
		for _, op := range l.ops {
			if op.run != nil && op.style&Code != 0 {
				code = append(code, op.rect)
			}
		}
		got := chips(l)
		if len(got) != 2 || len(code) != 2 {
			t.Fatalf("%s: %d chips for %d code runs, want 2 and 2", align, len(got), len(code))
		}
		for i := range got {
			if got[i].Min.X != code[i].Min.X-chipPad(25) || got[i].Max.X != code[i].Max.X+chipPad(25) {
				t.Errorf("%s: chip %v is not around its code %v", align, got[i], code[i])
			}
			if got[i].Max.X > 800-Margin {
				t.Errorf("%s: chip %v passes the cell's edge at %d", align, got[i], 800-Margin)
			}
		}
	}
}

func TestPlainTableStopsAtTheOperationLimit(t *testing.T) {
	e, err := NewEngine(WithFonts(aliasSource{}), WithLimits(Limits{Operations: 100}))
	if err != nil {
		t.Fatal(err)
	}
	doc := &Document{Blocks: []Block{{Kind: KindTable, Rows: make([][][]Span, 50000)}}}
	for i := range doc.Blocks[0].Rows {
		doc.Blocks[0].Rows[i] = [][]Span{{}}
	}
	l := mustLayout(t, e, doc, 800, LayoutOptions{})
	if err := l.Complete(context.Background()); !errors.Is(err, ErrLimit) {
		t.Fatalf("err = %v", err)
	}
	if l.Laid() != 0 || cap(l.ops) > 1000 {
		t.Fatalf("laid %d blocks, and the display list grew to %d entries past a limit of 100", l.Laid(), cap(l.ops))
	}
}

// Default cells round the sum of their runs up, and explicit ones each run.
func TestTableColumnRounding(t *testing.T) {
	var cell []Span
	for i := range 12 {
		cell = append(cell, Span{Text: "word ", Style: Style(i % 2)}) // Alternate faces, for a run each.
	}
	e := testEngine(t)
	var sum fixed.Int26_6
	each := 0
	for _, run := range e.shape(cell, 25).runs {
		sum += run.Advance
		each += run.Advance.Ceil()
	}
	if sum.Ceil() == each {
		t.Fatal("the runs round to the same width either way")
	}
	const width = 2000
	padding := CellFormat{Padding: Insets{Top: 10, Right: 12, Bottom: 10, Left: 12}}
	for _, tc := range []struct {
		name   string
		table  *TableFormat
		weight int
	}{
		{"default", nil, sum.Ceil() + 24},
		{"explicit", &TableFormat{Cells: [][]CellFormat{{padding, padding}}}, each + 24},
	} {
		doc := &Document{Blocks: []Block{{Kind: KindTable, Table: tc.table, Rows: [][][]Span{{cell, {{Text: "x"}}}}}}}
		l := mustLayout(t, e, doc, width+2*Margin, LayoutOptions{})
		if err := l.Complete(context.Background()); err != nil {
			t.Fatal(err)
		}
		// The second column is the least there is, 80 pixels.
		want, got := Margin+width*tc.weight/(tc.weight+80)+12, 0
		for _, op := range l.ops {
			if op.run != nil && string(op.text) == "x" {
				got = op.rect.Min.X
			}
		}
		if got != want {
			t.Errorf("%s: second column's text at %d, want %d", tc.name, got, want)
		}
	}
}

func TestDefaultTableTakesUnevenRows(t *testing.T) {
	one := func(s string) []Span { return []Span{{Text: s}} }
	long := strings.Repeat("wrap ", 40)
	l := mustLayout(t, testEngine(t), &Document{Blocks: []Block{{Kind: KindTable, Rows: [][][]Span{
		{one("a"), one("b"), one("c")}, {one(long)}, {}, {one("d"), one("e"), one("f"), one("extra")},
	}}}}, 600+2*Margin, LayoutOptions{})
	if err := l.Complete(context.Background()); err != nil {
		t.Fatal(err)
	}
	// Weights are 300 (half the table), 80 and 80, so the first column ends here.
	end := Margin + 600*300/460
	rules := 0
	for _, op := range l.ops {
		switch {
		case op.fill == fillBorder:
			rules++
		case op.run != nil && string(op.text) == long && op.rect.Max.X > end:
			t.Errorf("a short row's cell runs to %d, past its column's end at %d", op.rect.Max.X, end)
		case op.run != nil && string(op.text) == "extra":
			t.Error("a cell without a column was laid")
		}
	}
	if rules != 4 {
		t.Errorf("%d row rules, want one under each of 4 rows", rules)
	}
}
