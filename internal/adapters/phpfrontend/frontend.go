/*
 * @file frontend.go
 * @brief PHP frontend on tree-sitter: grammar loading, one parser per worker, parse time budget and syntax error
 * counting (ADR 0001).
 * @author Santiago Caicedo
 */

// Package phpfrontend parses PHP with tree-sitter and reports what it finds.
//
// It is the only package allowed to import the tree-sitter bindings. Trees,
// nodes and cursors hold C memory that the Go garbage collector does not
// manage, so none of them leaves this package: every file is reduced to
// plain Go data and its tree is closed before Analyze returns. See
// docs/adr/0001-php-parser.md.
package phpfrontend

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"time"

	ts "github.com/tree-sitter/go-tree-sitter"
	php "github.com/tree-sitter/tree-sitter-php/bindings/go"

	"github.com/santyxswc/sink-php/internal/app"
	"github.com/santyxswc/sink-php/internal/domain"
)

// DefaultParseBudget is the longest a single file may take to parse.
const DefaultParseBudget = 10 * time.Second

// kind is this package's own name for the grammar symbols it cares about.
// Grammar symbol ids are mapped to it once, at start-up.
type kind uint8

const (
	kindOther kind = iota
	kindPHPTag
	kindExpressionStatement
	kindEchoStatement
	kindPrintIntrinsic
	kindSequenceExpression
	kindParenthesizedExpression
	kindBinaryExpression
	kindConditionalExpression
	kindEncapsedString
	kindHeredoc
	kindHeredocBody
	kindSubscriptExpression
	kindVariableName
)

var kindNames = map[string]kind{
	"php_tag":                  kindPHPTag,
	"expression_statement":     kindExpressionStatement,
	"echo_statement":           kindEchoStatement,
	"print_intrinsic":          kindPrintIntrinsic,
	"sequence_expression":      kindSequenceExpression,
	"parenthesized_expression": kindParenthesizedExpression,
	"binary_expression":        kindBinaryExpression,
	"conditional_expression":   kindConditionalExpression,
	"encapsed_string":          kindEncapsedString,
	"heredoc":                  kindHeredoc,
	"heredoc_body":             kindHeredocBody,
	"subscript_expression":     kindSubscriptExpression,
	"variable_name":            kindVariableName,
}

// Frontend implements app.Frontend. It is immutable after New and safe for
// concurrent use.
type Frontend struct {
	language    *ts.Language
	kinds       []kind // indexed by grammar symbol id
	fieldOp     uint16
	fieldBody   uint16
	fieldAlt    uint16
	fieldCond   uint16
	parseBudget time.Duration
}

var _ app.Frontend = (*Frontend)(nil)

// New loads the PHP grammar and resolves the symbol and field identifiers
// used during analysis. The binding functions that resolve names allocate C
// memory on every call, so they are called here once and never per node.
func New() (*Frontend, error) {
	language := ts.NewLanguage(php.LanguagePHP())
	if language == nil {
		return nil, errors.New("load PHP grammar")
	}

	f := &Frontend{
		language:    language,
		kinds:       make([]kind, language.NodeKindCount()),
		parseBudget: DefaultParseBudget,
	}
	found := make(map[kind]bool, len(kindNames))
	for id := range f.kinds {
		symbol := uint16(id) // #nosec G115 -- NodeKindCount fits in uint16 by the grammar format
		if !language.NodeKindIsNamed(symbol) {
			continue
		}
		if k, ok := kindNames[language.NodeKindForId(symbol)]; ok {
			f.kinds[id] = k
			found[k] = true
		}
	}
	for name, k := range kindNames {
		if !found[k] {
			return nil, fmt.Errorf("PHP grammar has no node kind %q", name)
		}
	}

	fields := map[string]*uint16{
		"operator":    &f.fieldOp,
		"body":        &f.fieldBody,
		"alternative": &f.fieldAlt,
		"condition":   &f.fieldCond,
	}
	for name, id := range fields {
		*id = language.FieldIdForName(name)
		if *id == 0 {
			return nil, fmt.Errorf("PHP grammar has no field %q", name)
		}
	}
	return f, nil
}

// Rules returns the rules this frontend can report.
func (f *Frontend) Rules() []domain.Rule {
	return []domain.Rule{ruleReflectedXSS}
}

// NewWorker creates a worker with its own parser. A parser must not be
// shared between goroutines.
func (f *Frontend) NewWorker() (app.Worker, error) {
	parser := ts.NewParser()
	if err := parser.SetLanguage(f.language); err != nil {
		parser.Close()
		return nil, fmt.Errorf("set parser language: %w", err)
	}
	return &worker{frontend: f, parser: parser}, nil
}

type worker struct {
	frontend *Frontend
	parser   *ts.Parser
}

func (w *worker) Close() {
	w.parser.Close()
}

// Analyze parses one file and returns its findings and parse statistics.
// Syntax errors are not failures: tree-sitter always returns a tree, and the
// parts it could not understand are counted. An error is returned only when
// the file could not be parsed within the time budget or ctx was cancelled.
func (w *worker) Analyze(ctx context.Context, path string, src []byte) (app.FileResult, error) {
	deadline := time.Now().Add(w.frontend.parseBudget)
	overBudget := false
	options := &ts.ParseOptions{
		ProgressCallback: func(ts.ParseState) bool {
			if ctx.Err() != nil {
				return true
			}
			if time.Now().After(deadline) {
				overBudget = true
				return true
			}
			return false
		},
	}
	read := func(offset int, _ ts.Point) []byte {
		if offset >= len(src) {
			return nil
		}
		return src[offset:]
	}

	tree := w.parser.ParseWithOptions(read, nil, options)
	if tree == nil {
		w.parser.Reset() // a cancelled parse would otherwise resume on the next file
		if overBudget {
			return app.FileResult{}, fmt.Errorf("parsing took longer than %s", w.frontend.parseBudget)
		}
		if err := ctx.Err(); err != nil {
			return app.FileResult{}, err
		}
		return app.FileResult{}, errors.New("parser returned no tree")
	}
	defer tree.Close()

	a := analysis{frontend: w.frontend, path: path, src: src}
	a.walk(tree.RootNode())

	return app.FileResult{
		Findings:     a.findings,
		Lines:        countLines(src),
		ErrorNodes:   a.errorNodes,
		MissingNodes: a.missingNodes,
	}, nil
}

func countLines(src []byte) int {
	n := bytes.Count(src, []byte{'\n'})
	if len(src) > 0 && src[len(src)-1] != '\n' {
		n++
	}
	return n
}
