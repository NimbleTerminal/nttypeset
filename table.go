package nttypeset

import (
	"cmp"
	"fmt"
	"image"
	"image/color"
	"math/bits"
	"slices"

	"golang.org/x/image/math/fixed"
)

// CellFormat supplies physical insets, paint and horizontal text alignment.
// TextAlign is "", "left", "center" or "right". Empty means left.
// Zero padding and transparent paint are explicit, not semantic defaults.
// Borders are separate solid edges; transparent borders still reserve space.
// Cells align to the top of their row. Sizes use the same limits as Insets.
type CellFormat struct {
	Padding                  Insets
	Background               color.RGBA
	Top, Right, Bottom, Left Border
	TextAlign                string
}

// TableFormat opts into cell styling without implicit header fill or row rules.
// Cells must exactly match a nonempty rectangular Block.Rows. Column allocation
// remains content-weighted; there are no spans, border collapsing or CSS sizing.
// Total styled cells per Document cannot exceed Limits.Blocks. Callers keep the
// document and its style slices immutable for the lifetime of a Layout.
type TableFormat struct{ Cells [][]CellFormat }

func (l *Layout) initTables() error {
	remaining := l.e.limits.Blocks
	for _, b := range l.doc.Blocks {
		if b.Table == nil {
			if b.Kind == KindTable && len(b.Rows) > 0 {
				for _, align := range b.ColumnAlign[:min(len(b.ColumnAlign), len(b.Rows[0]))] {
					if err := validAlign(align); err != nil {
						return err
					}
				}
			}
			continue
		}
		if b.Kind != KindTable || len(b.Rows) == 0 || len(b.Rows) != len(b.Table.Cells) || len(b.Rows[0]) == 0 {
			return fmt.Errorf("nttypeset: table styles require matching nonempty table rows")
		}
		cols := len(b.Rows[0])
		if len(b.Rows) > remaining/cols {
			return &LimitError{What: "typeset styled table cells exceed block budget", Limit: int64(l.e.limits.Blocks)}
		}
		remaining -= len(b.Rows) * cols
		for r, row := range b.Table.Cells {
			if len(row) != cols || len(b.Rows[r]) != cols {
				return fmt.Errorf("nttypeset: styled tables must be rectangular with one format per cell")
			}
			for _, c := range row {
				if err := validInsets(c.Padding); err != nil {
					return err
				}
				if err := validSpacing(c.Top.Width, c.Right.Width, c.Bottom.Width, c.Left.Width); err != nil {
					return err
				}
				if err := validAlign(c.TextAlign); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func validAlign(align string) error {
	switch align {
	case "", "left", "center", "right":
		return nil
	}
	return fmt.Errorf("nttypeset: unsupported table text alignment %q", align)
}

func (c CellFormat) insets() Insets {
	return Insets{Top: c.Padding.Top + c.Top.Width, Right: c.Padding.Right + c.Right.Width, Bottom: c.Padding.Bottom + c.Bottom.Width, Left: c.Padding.Left + c.Left.Width}
}

func alignCell(ops []operation, x, width int, align string) {
	if align != "center" && align != "right" {
		return
	}
	for start := 0; start < len(ops); {
		end := start + 1
		right := ops[start].rect.Max.X
		for end < len(ops) && ops[end].baseline == ops[start].baseline {
			right = max(right, ops[end].rect.Max.X)
			end++
		}
		dx := max(0, x+width-right)
		if align == "center" {
			dx /= 2
		}
		for i := start; i < end; i++ {
			ops[i].rect = ops[i].rect.Add(image.Pt(dx, 0))
		}
		start = end
	}
}

func (l *Layout) tableOperationBudget(pending int) {
	if len(l.ops)+pending > l.e.limits.Operations {
		panic(&LimitError{What: "typeset table exceeds display-list operations", Limit: int64(l.e.limits.Operations)})
	}
}

// tableStyle is a table's decoration: a TableFormat's cells, or the defaults
// of a table without one, whose colors are the palette's.
type tableStyle struct {
	cells        [][]CellFormat // nil gives every cell the format each
	each         CellFormat
	align        []string // the text of each's columns
	header, rule fillRole // behind the first row, and along the bottom of every row
}

func (b *Block) tableStyle() tableStyle {
	if b.Table != nil {
		return tableStyle{cells: b.Table.Cells}
	}
	return tableStyle{each: CellFormat{Padding: Insets{Top: 10, Right: 12, Bottom: 10, Left: 12}}, align: b.ColumnAlign, header: fillHeader, rule: fillBorder}
}

func (s *tableStyle) cell(row, col int) CellFormat {
	if s.cells != nil {
		return s.cells[row][col]
	}
	format := s.each
	if col < len(s.align) {
		format.TextAlign = s.align[col]
	}
	return format
}

// columnWidths shares a table's width out by the widest cell of each column,
// and nil if there is no room for columns. The first row says how many there
// are; without a TableFormat, other rows may have fewer cells, and any more
// are left out.
//
// A column whose share is narrower than its longest word gets the room for
// that word, from the columns that can spare it. A word over half the table
// wide is likely to break in any case, and has a claim to no more than an
// equal part. If the words of all columns do not fit, none gets more than its
// share.
func (l *Layout) columnWidths(b *Block, style *tableStyle, size, width int) []int {
	columns := make([]column, len(b.Rows[0]))
	for r, row := range b.Rows {
		l.e.check()
		for i, cell := range row[:min(len(row), len(columns))] {
			s := l.e.shape(cell, size)
			var advance fixed.Int26_6
			for _, run := range s.runs {
				// Explicit cells have always rounded up each run, and default
				// ones the sum. Either way for both would move columns.
				if style.cells != nil {
					advance += fixed.I(run.Advance.Ceil())
				} else {
					advance += run.Advance
				}
			}
			inset := style.cell(r, i).insets()
			c := &columns[i]
			c.weight = max(c.weight, min(width/2, max(80, advance.Ceil()+chipRoom(s, size)+inset.Left+inset.Right)))
			for _, line := range splitParagraphs(cell) {
				word := l.e.shape(line, size).longestWord(size) + inset.Left + inset.Right
				if word > width/2 {
					word = width / len(columns)
				}
				c.word = max(c.word, word)
			}
		}
	}
	return shareWidth(columns, width)
}

// column is what a table's column asks for: a share of the width by weight,
// and room for its longest word.
type column struct{ weight, word int }

func shareWidth(columns []column, width int) []int {
	var sum uint64
	words := 0
	for _, c := range columns {
		sum += uint64(c.weight)
		words = min(width+1, words+c.word) // Past the width, how far does not matter.
	}
	if sum == 0 {
		return nil
	}
	widths := make([]int, len(columns))
	rest := width
	// Avoid overflow on 32-bit hosts and very wide logical layouts.
	share := func(c column) int {
		hi, lo := bits.Mul64(uint64(rest), uint64(c.weight))
		w, _ := bits.Div64(hi, lo, sum)
		return int(w)
	}
	if words <= width {
		// The column shortest of room for its weight comes first. Room given
		// to it narrows the other shares, so the next is held to what is left.
		// Once one has room enough, so do all after it.
		order := make([]int, len(columns))
		for i := range order {
			order[i] = i
		}
		slices.SortStableFunc(order, func(i, j int) int {
			a, b := columns[i], columns[j]
			return cmp.Compare(float64(b.word)*float64(a.weight), float64(a.word)*float64(b.weight))
		})
		for _, i := range order {
			c := columns[i]
			if share(c) >= c.word {
				break
			}
			widths[i] = c.word
			rest -= c.word
			sum -= uint64(c.weight)
		}
	}
	used := 0
	for i, c := range columns {
		if widths[i] == 0 {
			widths[i] = share(c)
		}
		if i == len(columns)-1 {
			widths[i] = width - used
		}
		used += widths[i]
	}
	return widths
}

// cells is the cell of each paragraph of a table, its column as X and its row
// as Y. Every line of a cell is a paragraph, and an empty cell is one.
func (b *Block) cells() []image.Point {
	var cells []image.Point
	for r, row := range b.Rows {
		for i, cell := range row[:min(len(row), len(b.Rows[0]))] {
			for range splitParagraphs(cell) {
				cells = append(cells, image.Pt(i, r))
			}
		}
	}
	return cells
}

// grid is where a table is: around its rows, with the left edge of each column.
type grid struct {
	rect    image.Rectangle
	columns []int
}

// table lays a table's rows from l.y down. It reports false, with nothing
// laid, for a width with no room for columns.
func (l *Layout) table(b *Block, size, x, width int) bool {
	if len(b.Rows) == 0 || len(b.Rows[0]) == 0 {
		return true
	}
	style := b.tableStyle()
	columns := l.columnWidths(b, &style, size, width)
	if columns == nil {
		return false
	}
	g := grid{rect: image.Rect(x, l.y, x+width, l.y)}
	for left, i := x, 0; i < len(columns); i++ {
		g.columns = append(g.columns, left)
		left += columns[i]
	}
	for r, row := range b.Rows {
		row = row[:min(len(row), len(columns))]
		widths := columns[:len(row)]
		var ops []operation
		xx, height := x, 0
		for i, cell := range row {
			l.e.check()
			format := style.cell(r, i)
			inset := format.insets()
			contentWidth := max(1, widths[i]-inset.Left-inset.Right)
			cellOps, h := l.text(cell, size, xx+inset.Left, l.y+inset.Top, contentWidth)
			alignCell(cellOps, xx+inset.Left, contentWidth, format.TextAlign)
			l.tableOperationBudget(len(ops) + len(cellOps))
			ops = append(ops, cellOps...)
			height = max(height, h+inset.Top+inset.Bottom)
			xx += widths[i]
		}
		if l.y+height+Margin > l.e.limits.Height {
			panic(&LimitError{What: "typeset table exceeds layout height", Limit: int64(l.e.limits.Height)})
		}
		if r == 0 && style.header != fillNone {
			l.rect(image.Rect(x, l.y, x+width, l.y+height), style.header)
		}
		xx = x
		for i, w := range widths {
			c := style.cell(r, i)
			box := image.Rect(xx, l.y, xx+w, l.y+height)
			l.solid(box, c.Background)
			l.solid(image.Rect(box.Min.X, box.Min.Y, min(box.Max.X, box.Min.X+c.Left.Width), box.Max.Y), c.Left.Color)
			l.solid(image.Rect(max(box.Min.X, box.Max.X-c.Right.Width), box.Min.Y, box.Max.X, box.Max.Y), c.Right.Color)
			l.solid(image.Rect(box.Min.X, box.Min.Y, box.Max.X, min(box.Max.Y, box.Min.Y+c.Top.Width)), c.Top.Color)
			l.solid(image.Rect(box.Min.X, max(box.Min.Y, box.Max.Y-c.Bottom.Width), box.Max.X, box.Max.Y), c.Bottom.Color)
			l.tableOperationBudget(len(ops))
			xx += w
		}
		l.ops = append(l.ops, ops...)
		if style.rule != fillNone {
			l.rect(image.Rect(x, l.y+height-1, x+width, l.y+height), style.rule)
		}
		l.y += height
	}
	g.rect.Max.Y = l.y
	if l.grids == nil {
		l.grids = map[int]grid{}
	}
	l.grids[l.next-1] = g
	return true
}
