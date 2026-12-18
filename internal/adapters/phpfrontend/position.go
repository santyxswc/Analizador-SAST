/*
 * @file position.go
 * @brief Conversion of tree-sitter points (zero-based rows, byte columns) to domain positions (one-based, columns
 * in code points), with a per-line cache so very long lines stay linear.
 * @author Santiago Caicedo
 */

package phpfrontend

import (
	"unicode/utf8"

	ts "github.com/tree-sitter/go-tree-sitter"

	"github.com/santyxswc/sink-php/internal/domain"
	"github.com/santyxswc/sink-php/internal/ir"
)

// positioner converts byte offsets to positions. Lowering asks for positions
// mostly from left to right, so it remembers the last answer and counts code
// points only from there. Without the cache a minified file, one line of a
// megabyte, would cost quadratic time.
type positioner struct {
	src       []byte
	lineStart uint // offset of the first byte of the cached line
	offset    uint // offset the cached count refers to
	runes     int  // code points between lineStart and offset
	valid     bool
}

func (p *positioner) position(offset uint, point ts.Point) domain.Position {
	size := uint(len(p.src))
	offset = min(offset, size)
	start := offset - min(point.Column, offset)

	var runes int
	if p.valid && p.lineStart == start && offset >= p.offset {
		runes = p.runes + utf8.RuneCount(p.src[p.offset:offset])
	} else {
		runes = utf8.RuneCount(p.src[start:offset])
	}
	p.lineStart, p.offset, p.runes, p.valid = start, offset, runes, true

	return domain.Position{
		Line:   int(point.Row) + 1, // #nosec G115 -- bounded by the file size limit
		Column: runes + 1,
	}
}

func (p *positioner) span(n *ts.Node) ir.Span {
	start := p.position(n.StartByte(), n.StartPosition())
	end := p.position(n.EndByte(), n.EndPosition())
	return ir.Span{Start: start, End: end}
}
