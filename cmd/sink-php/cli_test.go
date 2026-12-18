/*
 * @file cli_test.go
 * @brief End-to-end tests: golden cases under testdata/cases, exit codes, SARIF output to a file and byte-identical
 * output across runs.
 * @author Santiago Caicedo
 */

package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/santyxswc/sink-php/internal/adapters/fs"
	"github.com/santyxswc/sink-php/internal/adapters/phpfrontend"
	"github.com/santyxswc/sink-php/internal/app"
)

const casesDir = "../../testdata/cases"

// Test cases mark the lines where a finding is expected:
//
//	echo $_GET['q']; // expect: php/reflected-xss
//
// "expect-above:" refers to the previous line, for places where a comment
// cannot share the line. Every finding must be expected and every
// expectation must be met.
var expectation = regexp.MustCompile(`expect(-above)?:\s*([a-z0-9/-]+)`)

func TestGoldenCases(t *testing.T) {
	frontend, err := phpfrontend.New()
	if err != nil {
		t.Fatal(err)
	}
	scanner := app.Scanner{Sources: fs.Sources{}, Frontend: frontend, Workers: 4}
	result, err := scanner.Scan(context.Background(), casesDir)
	if err != nil {
		t.Fatal(err)
	}
	if result.Stats.Files == 0 {
		t.Fatal("no test cases found")
	}
	if len(result.Stats.Skipped) != 0 || result.Stats.FilesWithSyntaxErrors != 0 {
		t.Errorf("test cases must be readable and parse cleanly: %+v", result.Stats)
	}

	var got []string
	for _, f := range result.Findings {
		got = append(got, fmt.Sprintf("%s:%d %s", filepath.Base(f.Location.Path), f.Location.Start.Line, f.RuleID))
	}

	var want []string
	files, err := filepath.Glob(filepath.Join(casesDir, "*.php"))
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range files {
		f, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		scanner := bufio.NewScanner(f)
		for line := 1; scanner.Scan(); line++ {
			for _, m := range expectation.FindAllStringSubmatch(scanner.Text(), -1) {
				target := line
				if m[1] != "" {
					target--
				}
				want = append(want, fmt.Sprintf("%s:%d %s", filepath.Base(path), target, m[2]))
			}
		}
		f.Close()
		if err := scanner.Err(); err != nil {
			t.Fatal(err)
		}
	}

	sort.Strings(got)
	sort.Strings(want)
	for _, g := range got {
		if !slices.Contains(want, g) {
			t.Errorf("unexpected finding: %s", g)
		}
	}
	for _, w := range want {
		if !slices.Contains(got, w) {
			t.Errorf("missing finding:    %s", w)
		}
	}
	if len(got) != len(want) {
		t.Errorf("got %d findings, want %d", len(got), len(want))
	}
}

func runCLI(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code = run(context.Background(), args, &out, &errOut)
	return code, out.String(), errOut.String()
}

func TestExitCodes(t *testing.T) {
	clean := filepath.Join(t.TempDir(), "clean.php")
	if err := os.WriteFile(clean, []byte("<?php echo 'hello';\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name string
		args []string
		want int
	}{
		{"findings", []string{"scan", filepath.Join(casesDir, "xss_direct.php")}, exitFindings},
		{"clean", []string{"scan", clean}, exitClean},
		{"missing path", []string{"scan", filepath.Join(t.TempDir(), "nope")}, exitError},
		{"no path", []string{"scan"}, exitError},
		{"unknown format", []string{"scan", "--format", "xml", clean}, exitError},
		{"bad workers", []string{"scan", "--workers", "0", clean}, exitError},
		{"unknown command", []string{"frobnicate"}, exitError},
		{"version", []string{"--version"}, exitClean},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, _, stderr := runCLI(t, tt.args...)
			if code != tt.want {
				t.Errorf("exit code %d, want %d (stderr: %s)", code, tt.want, stderr)
			}
			if tt.want == exitError && !strings.HasPrefix(stderr, "sink-php: ") {
				t.Errorf("errors must be reported on stderr, got %q", stderr)
			}
		})
	}
}

func TestSARIFOutputToFile(t *testing.T) {
	out := filepath.Join(t.TempDir(), "report.sarif")
	code, stdout, stderr := runCLI(t, "scan", "--format", "sarif", "-o", out, "--stats", casesDir)
	if code != exitFindings {
		t.Fatalf("exit code %d, want %d (stderr: %s)", code, exitFindings, stderr)
	}
	if stdout != "" {
		t.Errorf("with -o nothing goes to stdout, got %q", stdout)
	}
	if !strings.Contains(stderr, "files analyzed:") {
		t.Errorf("--stats must print to stderr, got %q", stderr)
	}

	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	var log struct {
		Runs []struct {
			Results []json.RawMessage `json:"results"`
		} `json:"runs"`
	}
	if err := json.Unmarshal(data, &log); err != nil {
		t.Fatalf("report is not JSON: %v", err)
	}
	if len(log.Runs) != 1 || len(log.Runs[0].Results) == 0 {
		t.Errorf("expected one run with results")
	}
}

func TestOutputIsByteIdenticalAcrossRuns(t *testing.T) {
	_, first, _ := runCLI(t, "scan", "--format", "sarif", casesDir)
	for range 5 {
		if _, again, _ := runCLI(t, "scan", "--format", "sarif", "--workers", "3", casesDir); again != first {
			t.Fatal("two runs over the same input produced different output")
		}
	}
}

func TestDumpCommands(t *testing.T) {
	source := filepath.Join(t.TempDir(), "page.php")
	if err := os.WriteFile(source, []byte("<?php\nif ($a) { echo $_GET['q']; }\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	code, out, stderr := runCLI(t, "dump", "ir", source)
	if code != exitClean {
		t.Fatalf("dump ir: exit code %d (stderr: %s)", code, stderr)
	}
	for _, want := range []string{"func {main}():", "branch $a -> b1, b2", `echo($_GET["q"])`} {
		if !strings.Contains(out, want) {
			t.Errorf("dump ir lacks %q:\n%s", want, out)
		}
	}

	code, out, stderr = runCLI(t, "dump", "cfg", source)
	if code != exitClean {
		t.Fatalf("dump cfg: exit code %d (stderr: %s)", code, stderr)
	}
	if !strings.HasPrefix(out, "digraph cfg {") || !strings.Contains(out, "f0_b0 -> f0_b1") {
		t.Errorf("dump cfg is not a graph:\n%s", out)
	}

	if code, _, _ := runCLI(t, "dump", "ir", filepath.Join(t.TempDir(), "nope.php")); code != exitError {
		t.Errorf("dump of a missing file: exit code %d, want %d", code, exitError)
	}
}
