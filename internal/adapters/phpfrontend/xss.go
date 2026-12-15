/*
 * @file xss.go
 * @brief Syntactic reflected XSS rule (CWE-79): walks the syntax tree and reports request superglobals written to
 * the response in the same expression.
 * @author Santiago Caicedo
 */

package phpfrontend

import (
	"bytes"
	"fmt"
	"strings"
	"unicode/utf8"

	ts "github.com/tree-sitter/go-tree-sitter"

	"github.com/santyxswc/sink-php/internal/domain"
)

// ruleReflectedXSS is the only rule of the first milestone. It is purely
// syntactic: it reports request data written to the response in the same
// expression. The taint engine replaces this implementation later and keeps
// the rule identifier.
var ruleReflectedXSS = domain.Rule{
	ID:               "php/reflected-xss",
	Name:             "Reflected cross-site scripting",
	ShortDescription: "Request data is written to the HTML response without escaping",
	FullDescription: "A value taken from the HTTP request is written to the response " +
		"without escaping. An attacker can craft a link that makes the page run " +
		"their JavaScript in the browser of whoever opens it.",
	Help: "Escape the value for the HTML context where it is written, for example " +
		"`htmlspecialchars($value, ENT_QUOTES | ENT_SUBSTITUTE, 'UTF-8')`, or use a " +
		"template engine that escapes by default, such as Blade's `{{ }}`.",
	CWE:              79,
	SecuritySeverity: "6.1",
	Precision:        "high",
	Level:            domain.LevelError,
}

// requestVariables are the superglobals an attacker controls directly.
var requestVariables = map[string]bool{
	"$_GET":     true,
	"$_POST":    true,
	"$_REQUEST": true,
	"$_COOKIE":  true,
}

// maxOperandDepth bounds the recursion over one echoed expression, so that a
// pathologically nested file cannot exhaust the stack.
const maxOperandDepth = 256

const maxSnippetBytes = 200

type analysis struct {
	frontend     *Frontend
	path         string
	src          []byte
	findings     []domain.Finding
	errorNodes   int
	missingNodes int
}

func (a *analysis) kindOf(n *ts.Node) kind {
	id := int(n.KindId())
	if id >= len(a.frontend.kinds) {
		return kindOther
	}
	return a.frontend.kinds[id]
}

// walk visits every node of the tree once, in document order, without
// recursion.
func (a *analysis) walk(root *ts.Node) {
	cursor := root.Walk()
	defer cursor.Close()

	// The grammar has no node for "<?= expr ?>": it is a "<?=" tag followed
	// by an ordinary expression statement. afterShortEcho is true while the
	// node being visited comes right after such a tag.
	afterShortEcho := false

	for {
		n := cursor.Node()
		shortEchoTag := false

		switch {
		case n.IsError():
			a.errorNodes++
		case n.IsMissing():
			a.missingNodes++
		default:
			switch a.kindOf(n) {
			case kindEchoStatement, kindPrintIntrinsic:
				a.checkOperands(n)
			case kindExpressionStatement:
				if afterShortEcho {
					a.checkOperands(n)
				}
			case kindPHPTag:
				shortEchoTag = bytes.Equal(a.text(n), []byte("<?="))
			}
		}
		afterShortEcho = shortEchoTag

		if cursor.GotoFirstChild() {
			continue
		}
		for !cursor.GotoNextSibling() {
			if !cursor.GotoParent() {
				return
			}
		}
	}
}

func (a *analysis) checkOperands(n *ts.Node) {
	for i := range n.NamedChildCount() {
		a.checkOperand(n.NamedChild(i), 0)
	}
}

// checkOperand reports request variables that reach the output through
// operations that keep the value as it is: grouping, concatenation, string
// interpolation, the null-coalescing operator and the branches of a ternary.
// Anything else, a function call in particular, stops the search: whether a
// call sanitizes its argument is a question for the taint engine.
func (a *analysis) checkOperand(n *ts.Node, depth int) {
	if n == nil || depth > maxOperandDepth {
		return
	}
	switch a.kindOf(n) {
	case kindSubscriptExpression:
		if name, ok := a.requestVariable(n); ok {
			a.report(n, name)
		}
	case kindSequenceExpression, kindParenthesizedExpression, kindEncapsedString, kindHeredoc, kindHeredocBody:
		for i := range n.NamedChildCount() {
			a.checkOperand(n.NamedChild(i), depth+1)
		}
	case kindBinaryExpression:
		operator := n.ChildByFieldId(a.frontend.fieldOp)
		if operator == nil {
			return
		}
		switch string(a.text(operator)) {
		case ".", "??":
			for i := range n.NamedChildCount() {
				a.checkOperand(n.NamedChild(i), depth+1)
			}
		}
	case kindConditionalExpression:
		body := n.ChildByFieldId(a.frontend.fieldBody)
		if body == nil {
			// Short form "a ?: b": the condition is also the value.
			a.checkOperand(n.ChildByFieldId(a.frontend.fieldCond), depth+1)
		}
		a.checkOperand(body, depth+1)
		a.checkOperand(n.ChildByFieldId(a.frontend.fieldAlt), depth+1)
	}
}

// requestVariable reports whether n reads an element of a request
// superglobal, such as $_GET['q'] or $_POST['a']['b'], and returns the name
// of the superglobal.
func (a *analysis) requestVariable(n *ts.Node) (string, bool) {
	for depth := 0; n != nil && depth <= maxOperandDepth; depth++ {
		switch a.kindOf(n) {
		case kindSubscriptExpression:
			n = n.NamedChild(0)
		case kindVariableName:
			name := string(a.text(n))
			return name, requestVariables[name]
		default:
			return "", false
		}
	}
	return "", false
}

func (a *analysis) report(n *ts.Node, variable string) {
	a.findings = append(a.findings, domain.Finding{
		RuleID:  ruleReflectedXSS.ID,
		Message: fmt.Sprintf("Value read from %s is written to the HTML response without escaping.", variable),
		Location: domain.Location{
			Path:  a.path,
			Start: a.position(n.StartByte(), n.StartPosition()),
			End:   a.position(n.EndByte(), n.EndPosition()),
		},
		Snippet: a.snippet(n.StartByte(), n.StartPosition()),
	})
}

func (a *analysis) text(n *ts.Node) []byte {
	start, end := n.StartByte(), n.EndByte()
	if start > end || end > uint(len(a.src)) {
		return nil
	}
	return a.src[start:end]
}

// lineStart returns the offset of the first byte of the line that contains
// offset. tree-sitter reports the column as a byte count from that point.
func (a *analysis) lineStart(offset uint, point ts.Point) uint {
	if point.Column > offset || offset > uint(len(a.src)) {
		return min(offset, uint(len(a.src)))
	}
	return offset - point.Column
}

// position converts a tree-sitter point, zero-based with byte columns, to a
// domain position, one-based with columns counted in code points.
func (a *analysis) position(offset uint, point ts.Point) domain.Position {
	offset = min(offset, uint(len(a.src)))
	start := a.lineStart(offset, point)
	return domain.Position{
		Line:   int(point.Row) + 1, // #nosec G115 -- bounded by the file size limit
		Column: utf8.RuneCount(a.src[start:offset]) + 1,
	}
}

func (a *analysis) snippet(offset uint, point ts.Point) string {
	line := a.src[a.lineStart(offset, point):]
	if i := bytes.IndexByte(line, '\n'); i >= 0 {
		line = line[:i]
	}
	line = bytes.TrimSpace(line)
	if len(line) > maxSnippetBytes {
		line = line[:maxSnippetBytes]
	}
	return strings.ToValidUTF8(string(line), "�")
}
