package nttypeset

import (
	"fmt"
	"image"
	"image/color"
	"math/bits"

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

// columnWeights shares a table's width out by the widest cell of each column.
// The first row says how many columns there are; without a TableFormat, other
// rows may have fewer cells, and any more are left out.
func (l *Layout) columnWeights(b *Block, style *tableStyle, size, width int) (weights []int, sum uint64) {
	weights = make([]int, len(b.Rows[0]))
	for r, row := range b.Rows {
		l.e.check()
		for i, cell := range row[:min(len(row), len(weights))] {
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
			weights[i] = max(weights[i], min(width/2, max(80, advance.Ceil()+chipRoom(s, size)+inset.Left+inset.Right)))
		}
	}
	for _, w := range weights {
		sum += uint64(w)
	}
	return weights, sum
}

// table lays a table's rows from l.y down. It reports false, with nothing
// laid, for a width with no room for columns.
func (l *Layout) table(b *Block, size, x, width int) bool {
	if len(b.Rows) == 0 || len(b.Rows[0]) == 0 {
		return true
	}
	style := b.tableStyle()
	weights, sum := l.columnWeights(b, &style, size, width)
	if sum == 0 {
		return false
	}
	for r, row := range b.Rows {
		row = row[:min(len(row), len(weights))]
		var ops []operation
		widths := make([]int, len(row))
		xx, height := x, 0
		for i, cell := range row {
			l.e.check()
			format := style.cell(r, i)
			inset := format.insets()
			// Avoid overflow on 32-bit hosts and very wide logical layouts.
			hi, lo := bits.Mul64(uint64(width), uint64(weights[i]))
			share, _ := bits.Div64(hi, lo, sum)
			w := int(share)
			if i == len(weights)-1 {
				w = x + width - xx
			}
			widths[i] = w
			contentWidth := max(1, w-inset.Left-inset.Right)
			cellOps, h := l.text(cell, size, xx+inset.Left, l.y+inset.Top, contentWidth)
			alignCell(cellOps, xx+inset.Left, contentWidth, format.TextAlign)
			l.tableOperationBudget(len(ops) + len(cellOps))
			ops = append(ops, cellOps...)
			height = max(height, h+inset.Top+inset.Bottom)
			xx += w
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
	return true
}
