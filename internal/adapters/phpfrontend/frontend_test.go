/*
 * @file frontend_test.go
 * @brief Tests of the PHP frontend: reported and safe expressions, positions with multi-byte text, syntax errors,
 * cancellation, deep nesting and a fuzz target.
 * @author Santiago Caicedo
 */

package phpfrontend

import (
	"context"
	"strings"
	"testing"

	"github.com/santyxswc/sink-php/internal/app"
	"github.com/santyxswc/sink-php/internal/domain"
)

func newWorker(t testing.TB) app.Worker {
	t.Helper()
	frontend, err := New()
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	w, err := frontend.NewWorker()
	if err != nil {
		t.Fatalf("NewWorker: %v", err)
	}
	t.Cleanup(w.Close)
	return w
}

func analyze(t testing.TB, w app.Worker, src string) app.FileResult {
	t.Helper()
	res, err := w.Analyze(context.Background(), "test.php", []byte(src))
	if err != nil {
		t.Fatalf("Analyze: %v", err)
	}
	return res
}

func TestReportedExpressions(t *testing.T) {
	tests := []struct {
		name string
		src  string
		want int
	}{
		{"echo", `<?php echo $_GET['q'];`, 1},
		{"print", `<?php print $_POST['q'];`, 1},
		{"short echo tag", `<p><?= $_GET['q'] ?></p>`, 1},
		{"two short echo tags", `<?= $_GET['a'] ?> and <?= $_COOKIE['b'] ?>`, 2},
		{"concatenation", `<?php echo 'a' . $_GET['q'] . 'b';`, 1},
		{"interpolation", `<?php echo "a {$_GET['q']} b";`, 1},
		{"simple interpolation", `<?php echo "a $_GET[q] b";`, 1},
		{"heredoc", "<?php echo <<<EOT\n{$_GET['q']}\nEOT;\n", 1},
		{"null coalescing", `<?php echo $_GET['q'] ?? '';`, 1},
		{"ternary branch", `<?php echo $ok ? $_GET['q'] : '';`, 1},
		{"short ternary", `<?php echo $_GET['q'] ?: 'none';`, 1},
		{"nested subscript", `<?php echo $_POST['a']['b'];`, 1},
		{"every operand", `<?php echo $_GET['a'], $_GET['b'];`, 2},
		{"parentheses", `<?php echo (($_GET['q']));`, 1},

		{"sanitizer call", `<?php echo htmlspecialchars($_GET['q']);`, 0},
		{"cast", `<?php echo (int) $_GET['q'];`, 0},
		{"arithmetic", `<?php echo $_GET['q'] + 1;`, 0},
		{"ternary condition only", `<?php echo $_GET['q'] ? 'a' : 'b';`, 0},
		{"whole superglobal", `<?php echo $_GET;`, 0},
		{"server variable", `<?php echo $_SERVER['PHP_SELF'];`, 0},
		{"ordinary variable", `<?php echo $rows['q'];`, 0},
		{"statement after a normal tag", `<?php $_GET['q']; ?>`, 0},
		{"expression statement after short echo", `<?= 'x' ?><?php $_GET['q'];`, 0},
		{"not echoed", `<?php $q = $_GET['q'];`, 0},
		{"inline html only", `<p>$_GET['q']</p>`, 0},
	}
	w := newWorker(t)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := analyze(t, w, tt.src)
			if got := len(res.Findings); got != tt.want {
				t.Errorf("got %d findings, want %d: %+v", got, tt.want, res.Findings)
			}
			if res.ErrorNodes+res.MissingNodes != 0 {
				t.Errorf("test source does not parse cleanly: %d ERROR, %d MISSING", res.ErrorNodes, res.MissingNodes)
			}
		})
	}
}

func TestFindingContent(t *testing.T) {
	w := newWorker(t)
	// "ñ" and "é" take two bytes each, so the byte column differs from the
	// code point column.
	res := analyze(t, w, "<?php\n  /* ñé */ echo $_GET['q'];\n")
	if len(res.Findings) != 1 {
		t.Fatalf("got %d findings, want 1", len(res.Findings))
	}
	got := res.Findings[0]
	want := domain.Finding{
		RuleID:  "php/reflected-xss",
		Message: "Value read from $_GET is written to the HTML response without escaping.",
		Location: domain.Location{
			Path:  "test.php",
			Start: domain.Position{Line: 2, Column: 17},
			End:   domain.Position{Line: 2, Column: 27},
		},
		Snippet: "/* ñé */ echo $_GET['q'];",
	}
	if got != want {
		t.Errorf("finding mismatch\n got: %+v\nwant: %+v", got, want)
	}
}

func TestSyntaxErrorsAreCountedNotFatal(t *testing.T) {
	w := newWorker(t)
	res := analyze(t, w, "<?php\nfunction broken( {\necho $_GET['q'];\n")
	if res.ErrorNodes+res.MissingNodes == 0 {
		t.Error("expected ERROR or MISSING nodes for broken source")
	}
	if res.Lines != 3 {
		t.Errorf("got %d lines, want 3", res.Lines)
	}
}

func TestLineCount(t *testing.T) {
	tests := map[string]int{"": 0, "a": 1, "a\n": 1, "a\nb": 2, "\n\n": 2}
	for src, want := range tests {
		if got := countLines([]byte(src)); got != want {
			t.Errorf("countLines(%q) = %d, want %d", src, got, want)
		}
	}
}

func TestCancelledContext(t *testing.T) {
	w := newWorker(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	// Large enough for the parser to consult the progress callback.
	src := []byte("<?php\n" + strings.Repeat("echo $_GET['q'];\n", 50_000))
	if _, err := w.Analyze(ctx, "big.php", src); err == nil {
		t.Fatal("expected an error from a cancelled context")
	}

	// The worker must be usable again after a cancelled parse.
	res := analyze(t, w, `<?php echo $_GET['q'];`)
	if len(res.Findings) != 1 {
		t.Errorf("after cancellation: got %d findings, want 1", len(res.Findings))
	}
}

func TestDeepNestingDoesNotOverflow(t *testing.T) {
	w := newWorker(t)
	depth := 20_000
	src := "<?php echo " + strings.Repeat("(", depth) + "$_GET['q']" + strings.Repeat(")", depth) + ";"
	// The finding is beyond the depth bound and is deliberately missed; the
	// point is that analysis ends.
	if _, err := w.Analyze(context.Background(), "deep.php", []byte(src)); err != nil {
		t.Fatalf("Analyze: %v", err)
	}
}

// FuzzAnalyze checks the contract for untrusted input: any byte sequence
// yields a result or an error, never a crash, and positions stay in range.
func FuzzAnalyze(f *testing.F) {
	seeds := []string{
		"",
		`<?php echo $_GET['q'];`,
		`<p><?= $_POST['a'] ?? '' ?></p>`,
		"<?php echo <<<EOT\n{$_GET['q']}\nEOT;\n",
		`<?php echo "a $_GET[q] {$_COOKIE['c']}" . $_REQUEST['r'];`,
		"<?php function broken( { echo $_GET['q'];",
		"<?php echo $_GET['\xff\xfe'];",
		`<?php echo $x ? $_GET['a'] : ($_GET['b'] ?: $_GET['c']);`,
		"<?php try { foreach ($a as $k => [$x, $y]) { if ($x) continue; return f($y); } } catch (E $e) { } finally { g(); }",
		"<?php $f = fn($x) => $x . $y; $g = function () use (&$z) { yield $z; }; class C { function m() { return static::$p[1] ?? new self; } }",
		"<?php switch ($a) { case 1: $b .= \"x{$c['k']}\"; default: goto end; } end: $r = match($a) { 1, 2 => $b, default => throw new E };",
		"<?php namespace A; use B\\{C, function d}; [$a, [$b]] = $c; $$n = &$o->p; `ls $x`; echo <<<T\n $v {$w->q()}\nT;\n",
	}
	for _, s := range seeds {
		f.Add([]byte(s))
	}
	w := newWorker(f)
	f.Fuzz(func(t *testing.T, src []byte) {
		res, err := w.Analyze(context.Background(), "fuzz.php", src)
		if err != nil {
			return
		}
		verify(t, res.IR)
		lines := countLines(src)
		for _, finding := range res.Findings {
			start, end := finding.Location.Start, finding.Location.End
			if start.Line < 1 || start.Column < 1 || end.Line < start.Line {
				t.Fatalf("invalid location %+v", finding.Location)
			}
			if start.Line > lines+1 || end.Line > lines+1 {
				t.Fatalf("location %+v outside a file of %d lines", finding.Location, lines)
			}
		}
	})
}
