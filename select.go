package nttypeset

import (
	"cmp"
	"context"
	"image"
	"strings"

	"github.com/go-text/typesetting/di"
	"golang.org/x/image/math/fixed"
)

// Place is one end of a selection. A viewer gives a point on the page, in
// layout pixels; the result gives it back placed in the text, as a rune of a
// paragraph of a block, which is the same place at every width, zoom and
// theme. A Placed end is used as a place and its Point is ignored, but kept.
type Place struct {
	Point             image.Point // a page point in layout pixels, used when not Placed
	Block, Para, Rune int         // a rune of a paragraph of a block, used when Placed
	Placed            bool
}

// Selection is the text between two places, in either order.
type Selection struct {
	Anchor, Focus Place
}

// caret is a place in the laid-out text: a rune of a paragraph of a block. The
// display list has the runs of a line from left to right, which is not the
// order to read them in if some run from right to left; carets are in reading
// order.
type caret struct{ block, para, rune int }

func (c caret) before(d caret) bool {
	return cmp.Or(cmp.Compare(c.block, d.block), cmp.Compare(c.para, d.para), cmp.Compare(c.rune, d.rune)) < 0
}

// samePara reports whether two text operations draw parts of one paragraph.
func samePara(a, b *operation) bool { return a.block == b.block && a.para == b.para }

// Selected is a Selection resolved against one Layout: its ends in reading
// order. It is valid for that layout only, and is drawn by passing it in
// RasterOptions.Selection.
type Selected struct {
	layout     *Layout
	start, end caret
	places     Selection
}

// Select places both ends of s in the laid-out text, laying out as far as a
// placed end asks. It returns nil, nil when a place is not in the document, or
// when a point has no text to land on. Gutter line numbers are never text.
func (l *Layout) Select(ctx context.Context, s Selection) (sel *Selected, err error) {
	if err := l.stale(); err != nil {
		return nil, err
	}
	defer l.guard(ctx, &err)
	defer l.e.enter(ctx)()
	a, ok := l.place(s.Anchor)
	if !ok {
		return nil, nil
	}
	b, ok := l.place(s.Focus)
	if !ok {
		return nil, nil
	}
	out := &Selected{layout: l, start: a, end: b, places: Selection{Anchor: l.placed(s.Anchor, a), Focus: l.placed(s.Focus, b)}}
	if b.before(a) {
		out.start, out.end = b, a
	}
	return out, nil
}

// Places returns both ends as places in the text, in the order they were
// given, with the points they were given kept. A nil Selected has none.
func (s *Selected) Places() Selection {
	if s == nil {
		return Selection{}
	}
	return s.places
}

// Text returns the selected text in reading order: a paragraph's original text
// across styles and visual wraps, paragraphs of a block by a line break each,
// and blocks by a blank line. The cells of a table row are parted by a tab and
// its rows by a line break, with empty cells counted, at every width.
// A nil Selected has no text.
func (s *Selected) Text() string {
	if s == nil {
		return ""
	}
	return s.layout.selected(s)
}

func (l *Layout) placed(p Place, c caret) Place {
	return Place{Point: p.Point, Block: c.block, Para: c.para, Rune: c.rune, Placed: true}
}

func (l *Layout) place(p Place) (caret, bool) {
	if !p.Placed {
		return l.caretAt(p.Point)
	}
	for l.next <= p.Block && l.next < len(l.doc.Blocks) {
		l.ensure(l.y + 1)
	}
	from, to, found := 0, 0, false
	for i := range l.ops {
		op := &l.ops[i]
		if op.run == nil || op.gutter || op.block != p.Block || op.para != p.Para {
			continue
		}
		r := op.run.Runes
		if !found {
			from, to, found = r.Offset, r.Offset+r.Count, true
		}
		from, to = min(from, r.Offset), max(to, r.Offset+r.Count)
	}
	return caret{p.Block, p.Para, max(from, min(to, p.Rune))}, found
}

// selectable reports whether the operation is text to select.
func (op *operation) selectable() bool { return op.run != nil && !op.gutter }

// nearestLine is the operation of those in whose line is nearest to page y;
// -1 for none.
func (l *Layout) nearestLine(y int, in func(*operation) bool) int {
	best, dist := -1, 0
	for i := range l.ops {
		op := &l.ops[i]
		if !in(op) {
			continue
		}
		d := max(op.rect.Min.Y-y, y-op.rect.Max.Y+1, 0)
		if best < 0 || d < dist {
			best, dist = i, d
		}
	}
	return best
}

// ends is the first and the last place in the text operations in, of which
// there is at least one.
func (l *Layout) ends(in func(*operation) bool) (start, end caret) {
	found := false
	for i := range l.ops {
		op := &l.ops[i]
		if !in(op) {
			continue
		}
		from := caret{op.block, op.para, op.run.Runes.Offset}
		to := from
		to.rune += op.run.Runes.Count
		if !found || from.before(start) {
			start = from
		}
		if !found || end.before(to) {
			end = to
		}
		found = true
	}
	return start, end
}

// inTable finds the place for a point nearest to the row of a table that has
// operation near. The lines of a row's cells are side by side, so the nearest
// line is that of the longest cell, wherever the point is. Above and below the
// table, the place is its start and its end; in an empty cell, the end of the
// text before it in the row, or else the start of the text after it. Otherwise
// found is false, and the place is in the operations in: the text of the
// point's cell, or the text it is on, which can be wider than its column.
func (l *Layout) inTable(g grid, near *operation, p image.Point) (in func(*operation) bool, c caret, found bool) {
	block := near.block
	in = func(op *operation) bool { return op.selectable() && op.block == block }
	if p.Y < g.rect.Min.Y {
		c, _ = l.ends(in)
		return in, c, true
	}
	if p.Y >= g.rect.Max.Y {
		_, c = l.ends(in)
		return in, c, true
	}
	for i := range l.ops {
		if op := &l.ops[i]; in(op) && p.In(op.rect) {
			return func(o *operation) bool { return o == op }, caret{}, false
		}
	}
	cells := l.doc.Blocks[block].cells()
	at := image.Pt(0, cells[near.para].Y)
	for i, left := range g.columns {
		if left <= p.X {
			at.X = i
		}
	}
	cell := image.Pt(-1, at.Y)
	for i := range l.ops {
		if op := &l.ops[i]; in(op) && cells[op.para].Y == at.Y && (cell.X < 0 || cells[op.para].X <= at.X) {
			cell.X = cells[op.para].X
		}
	}
	in = func(op *operation) bool { return op.selectable() && op.block == block && cells[op.para] == cell }
	switch start, end := l.ends(in); {
	case cell.X < at.X:
		return in, end, true
	case cell.X > at.X:
		return in, start, true
	}
	return in, caret{}, false
}

// caretAt is the text place nearest a point: on the line the point is on,
// or else the nearest line, before the glyph the point is in or after it,
// or at the line's start or end when the point is beside it. In a table, that
// is a line of the point's cell.
func (l *Layout) caretAt(p image.Point) (caret, bool) {
	in := (*operation).selectable
	best := l.nearestLine(p.Y, in)
	if best < 0 {
		return caret{}, false
	}
	if g, ok := l.grids[l.ops[best].block]; ok {
		var c caret
		var found bool
		if in, c, found = l.inTable(g, &l.ops[best], p); found {
			return c, true
		}
		best = l.nearestLine(p.Y, in)
	}
	line := l.ops[best].rect
	onLine := func(op *operation) bool {
		return in(op) && op.rect.Min.Y == line.Min.Y && op.rect.Max.Y == line.Max.Y
	}
	first, before := best, -1
	for i := range l.ops {
		op := &l.ops[i]
		if !onLine(op) {
			continue
		}
		if op.rect.Min.X <= p.X && p.X < op.rect.Max.X {
			return caret{op.block, op.para, op.run.Runes.Offset + runRune(op, p.X)}, true
		}
		if op.rect.Min.X < l.ops[first].rect.Min.X {
			first = i
		}
		if op.rect.Max.X <= p.X && (before < 0 || op.rect.Max.X > l.ops[before].rect.Max.X) {
			before = i
		}
	}
	// Beside its text, a line starts on the left and ends on the right, as
	// the page reads, also where its runs read from right to left.
	beside := &l.ops[first]
	if before >= 0 {
		beside = &l.ops[before]
	}
	from, to := beside.run.Runes.Offset, beside.run.Runes.Offset+beside.run.Runes.Count
	for i := range l.ops {
		op := &l.ops[i]
		if !onLine(op) || !samePara(op, beside) {
			continue
		}
		if before >= 0 && op.rect.Min.X > p.X {
			// In a gap between runs of the line, as beside a code chip.
			return caret{beside.block, beside.para, beside.run.Runes.Offset + runRune(beside, beside.rect.Max.X)}, true
		}
		from, to = min(from, op.run.Runes.Offset), max(to, op.run.Runes.Offset+op.run.Runes.Count)
	}
	if before < 0 {
		return caret{beside.block, beside.para, from}, true
	}
	return caret{beside.block, beside.para, to}, true
}

// Hit is the text under a page point: a rune of a paragraph of a block, and
// the whole of that paragraph's text, the same at every width.
type Hit struct {
	Block, Para, Rune int
	Text              string
}

// TextAt returns the text under page point p, false when no text is drawn
// there: in a margin, between lines or runs, on a picture or a line number.
// Unlike a selection's place, it does not take the nearest text.
func (l *Layout) TextAt(p image.Point) (Hit, bool) {
	for i := range l.ops {
		op := &l.ops[i]
		if op.run == nil || op.gutter || !p.In(op.rect) {
			continue
		}
		pos, at := fixed.I(op.rect.Min.X), fixed.I(p.X)
		for _, g := range op.run.Glyphs {
			if at < pos+g.Advance {
				return Hit{Block: op.block, Para: op.para, Rune: g.TextIndex(), Text: string(op.text)}, true
			}
			pos += g.Advance
		}
	}
	return Hit{}, false
}

// rightToLeft reports whether the operation's run reads from right to left:
// its glyphs are drawn from left to right, the last of the text first.
func (op *operation) rightToLeft() bool {
	return op.run.Direction.Progression() == di.TowardTopLeft
}

// runRune is the rune boundary of a run nearest to page x: on the side of the
// glyph cluster at x that x is in the half of.
func runRune(op *operation, x int) int {
	pos, at := fixed.I(op.rect.Min.X), fixed.I(x)
	for _, g := range op.run.Glyphs {
		if at < pos+g.Advance/2 {
			left := g.TextIndex() - op.run.Runes.Offset
			if op.rightToLeft() {
				left += g.RunesCount()
			}
			return max(0, min(op.run.Runes.Count, left))
		}
		pos += g.Advance
	}
	if op.rightToLeft() {
		return 0
	}
	return op.run.Runes.Count
}

// runX is the page x of a rune boundary of a run: the edge of the cluster that
// begins at it, or the edge the run ends at.
func runX(op *operation, r int) int {
	start, end := op.rect.Min.X, op.rect.Max.X
	if op.rightToLeft() {
		start, end = end, start
	}
	if r <= 0 {
		return start
	}
	if r >= op.run.Runes.Count {
		return end
	}
	pos := fixed.I(op.rect.Min.X)
	for _, g := range op.run.Glyphs {
		if begun := g.TextIndex()-op.run.Runes.Offset < r; begun == op.rightToLeft() {
			return pos.Floor()
		}
		pos += g.Advance
	}
	return op.rect.Max.X
}

// runes is the selected part of a text operation, as runes [from, to) counted
// from its run's start; from is not below to when that is none.
func (s *Selected) runes(op *operation) (from, to int) {
	start := caret{op.block, op.para, op.run.Runes.Offset}
	end := start
	end.rune += op.run.Runes.Count
	if start.before(s.start) {
		start = s.start
	}
	if s.end.before(end) {
		end = s.end
	}
	if !start.before(end) {
		return 0, 0
	}
	return start.rune - op.run.Runes.Offset, end.rune - op.run.Runes.Offset
}

// span is the page x range of the selected part of a text operation. A nil
// selection, or one of another layout, selects nothing.
func (s *Selected) span(l *Layout, op *operation) (x0, x1 int, ok bool) {
	if s == nil || s.layout != l || op.run == nil || op.gutter {
		return 0, 0, false
	}
	from, to := s.runes(op)
	return runSpan(op, from, to)
}

// runSpan is the page x range of runes [from, to) of a text operation's run,
// counted from the run's start; false when that is no runes.
func runSpan(op *operation, from, to int) (x0, x1 int, ok bool) {
	if from >= to {
		return 0, 0, false
	}
	x0, x1 = runX(op, from), runX(op, to)
	return min(x0, x1), max(x0, x1), true
}

// selected is the selection's text in reading order.
func (l *Layout) selected(s *Selected) string {
	// The selected runes of a paragraph, from all its operations. Wrapping may
	// omit whitespace from the runs; between two of them it is recovered.
	type part struct {
		op       *operation
		from, to int
	}
	var parts []part
	for i := range l.ops {
		op := &l.ops[i]
		if op.run == nil || op.gutter {
			continue
		}
		from, to := s.runes(op)
		if from >= to {
			continue
		}
		from, to = op.run.Runes.Offset+from, op.run.Runes.Offset+to
		if n := len(parts); n > 0 && samePara(parts[n-1].op, op) {
			parts[n-1].from, parts[n-1].to = min(parts[n-1].from, from), max(parts[n-1].to, to)
			continue
		}
		parts = append(parts, part{op, from, to})
	}
	var b strings.Builder
	var cells []image.Point
	for i, p := range parts {
		switch {
		case i == 0:
		case p.op.block != parts[i-1].op.block:
			cells = nil
			b.WriteString("\n\n")
		default:
			// Paragraphs without text have no operations, but count.
			prev, lines, tabs := parts[i-1].op, 0, 0
			if block := &l.doc.Blocks[p.op.block]; block.Kind == KindTable {
				if cells == nil {
					cells = block.cells()
				}
				a, c := cells[prev.para], cells[p.op.para]
				lines, tabs = c.Y-a.Y, c.X-a.X
				if lines > 0 {
					tabs = c.X
				}
			}
			if lines == 0 && tabs == 0 {
				lines = p.op.para - prev.para
			}
			b.WriteString(strings.Repeat("\n", lines) + strings.Repeat("\t", tabs))
		}
		b.WriteString(string(p.op.text[p.from:p.to]))
	}
	return b.String()
}
