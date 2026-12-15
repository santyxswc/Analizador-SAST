/*
 * @file domain.go
 * @brief Vocabulary of the analyzer: rules, findings and source positions. Depends on nothing else in the module.
 * @author Santiago Caicedo
 */

// Package domain holds the vocabulary of the analyzer: rules and findings.
// It depends on nothing else in the module.
package domain

// Level is the default severity level of a rule, using the SARIF names.
type Level string

// Levels a rule can have by default.
const (
	LevelError   Level = "error"
	LevelWarning Level = "warning"
	LevelNote    Level = "note"
)

// Rule describes one kind of finding.
type Rule struct {
	ID               string // stable identifier, e.g. "php/reflected-xss"
	Name             string // short human name
	ShortDescription string
	FullDescription  string
	Help             string // remediation advice, Markdown
	CWE              int
	SecuritySeverity string // CVSS-like score as text, e.g. "6.1"
	Precision        string // "very-high", "high", "medium" or "low"
	Level            Level
}

// Position is a point in a source file. Line and Column start at 1 and
// Column counts Unicode code points, not bytes.
type Position struct {
	Line   int
	Column int
}

// Location is a region of a source file. End is exclusive: it is the
// position right after the last character of the region.
type Location struct {
	Path  string // slash-separated, as given on the command line
	Start Position
	End   Position
}

// Finding is one reported problem.
type Finding struct {
	RuleID   string
	Message  string
	Location Location
	Snippet  string // the source line where the finding starts, trimmed
}
