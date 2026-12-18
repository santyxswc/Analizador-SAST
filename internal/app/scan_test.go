/*
 * @file scan_test.go
 * @brief Tests of the scan use case with fake adapters: ordering, determinism, per-file problems, cancellation and
 * start-up failures.
 * @author Santiago Caicedo
 */

package app_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"

	"github.com/santyxswc/sink-php/internal/app"
	"github.com/santyxswc/sink-php/internal/domain"
)

type fakeSources struct {
	files   map[string]string
	order   []string
	skipped []app.Skipped
}

func (s fakeSources) List(context.Context, string) ([]string, []app.Skipped, error) {
	return s.order, s.skipped, nil
}

func (s fakeSources) Read(path string) ([]byte, error) {
	content, ok := s.files[path]
	if !ok {
		return nil, errors.New("permission denied")
	}
	return []byte(content), nil
}

// fakeFrontend reports one finding per byte 'x' in a file, at the column of
// that byte, and fails on files whose content is "fail".
type fakeFrontend struct{ workerErr error }

func (f fakeFrontend) Rules() []domain.Rule { return []domain.Rule{{ID: "r"}} }

func (f fakeFrontend) NewWorker() (app.Worker, error) {
	if f.workerErr != nil {
		return nil, f.workerErr
	}
	return fakeWorker{}, nil
}

type fakeWorker struct{}

func (fakeWorker) Close() {}

func (fakeWorker) Analyze(_ context.Context, path string, src []byte) (app.FileResult, error) {
	if string(src) == "fail" {
		return app.FileResult{}, errors.New("over budget")
	}
	res := app.FileResult{Lines: 1}
	// Emit in reverse to prove that Scan sorts.
	for i := len(src) - 1; i >= 0; i-- {
		switch src[i] {
		case 'x':
			res.Findings = append(res.Findings, domain.Finding{
				RuleID:   "r",
				Location: domain.Location{Path: path, Start: domain.Position{Line: 1, Column: i + 1}},
			})
		case 'E':
			res.ErrorNodes++
		}
	}
	return res, nil
}

func TestScanIsDeterministicAndSorted(t *testing.T) {
	sources := fakeSources{files: map[string]string{}}
	for i := range 40 {
		name := fmt.Sprintf("f%02d.php", 39-i)
		sources.files[name] = "x.x"
		sources.order = append(sources.order, name)
	}

	var first app.Result
	for run := range 5 {
		got, err := app.Scanner{Sources: sources, Frontend: fakeFrontend{}, Workers: 8}.Scan(context.Background(), ".")
		if err != nil {
			t.Fatal(err)
		}
		if run == 0 {
			first = got
			continue
		}
		if !reflect.DeepEqual(got, first) {
			t.Fatal("two scans of the same input differ")
		}
	}

	if len(first.Findings) != 80 {
		t.Fatalf("got %d findings, want 80", len(first.Findings))
	}
	for i := 1; i < len(first.Findings); i++ {
		a, b := first.Findings[i-1].Location, first.Findings[i].Location
		if a.Path > b.Path || (a.Path == b.Path && a.Start.Column > b.Start.Column) {
			t.Fatalf("findings out of order at %d: %+v then %+v", i, a, b)
		}
	}
}

func TestScanRecordsProblemsPerFile(t *testing.T) {
	sources := fakeSources{
		files:   map[string]string{"ok.php": "x", "broken.php": "E", "slow.php": "fail"},
		order:   []string{"ok.php", "broken.php", "slow.php", "unreadable.php"},
		skipped: []app.Skipped{{Path: "cache", Reason: "permission denied"}},
	}
	got, err := app.Scanner{Sources: sources, Frontend: fakeFrontend{}, Workers: 2}.Scan(context.Background(), ".")
	if err != nil {
		t.Fatal(err)
	}

	wantStats := app.Stats{
		Files:                 2,
		Bytes:                 2,
		Lines:                 2,
		FilesWithSyntaxErrors: 1,
		ErrorNodes:            1,
		Skipped: []app.Skipped{
			{Path: "cache", Reason: "permission denied"},
			{Path: "slow.php", Reason: "over budget"},
			{Path: "unreadable.php", Reason: "permission denied"},
		},
	}
	if !reflect.DeepEqual(got.Stats, wantStats) {
		t.Errorf("stats mismatch\n got: %+v\nwant: %+v", got.Stats, wantStats)
	}
	if len(got.Findings) != 1 {
		t.Errorf("got %d findings, want 1", len(got.Findings))
	}
}

func TestScanFailsWhenFrontendCannotStart(t *testing.T) {
	sources := fakeSources{files: map[string]string{"a.php": "x"}, order: []string{"a.php"}}
	_, err := app.Scanner{Sources: sources, Frontend: fakeFrontend{workerErr: errors.New("no grammar")}, Workers: 4}.Scan(context.Background(), ".")
	if err == nil {
		t.Fatal("expected an error")
	}
}

func TestScanStopsOnCancelledContext(t *testing.T) {
	sources := fakeSources{files: map[string]string{"a.php": "x"}, order: []string{"a.php"}}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := app.Scanner{Sources: sources, Frontend: fakeFrontend{}}.Scan(ctx, ".")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v, want context.Canceled", err)
	}
}

func TestScanEmptyProject(t *testing.T) {
	got, err := app.Scanner{Sources: fakeSources{}, Frontend: fakeFrontend{}, Workers: 4}.Scan(context.Background(), ".")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Findings) != 0 || got.Stats.Files != 0 {
		t.Errorf("unexpected result for an empty project: %+v", got)
	}
}

func TestSilenced(t *testing.T) {
	tests := []struct {
		line  string
		rule  string
		alone bool // the line is the one above the finding
		want  bool
	}{
		{"mysqli_query($db, $sql); // sink-php:ignore", "php/sql-injection", false, true},
		{"// sink-php:ignore php/sql-injection -- table name from a constant list", "php/sql-injection", true, true},
		{"// sink-php:ignore php/sql-injection", "php/reflected-xss", true, false},
		{"# sink-php:ignore php/reflected-xss, php/sql-injection", "php/sql-injection", true, true},
		{"/* sink-php:ignore php/reflected-xss */ echo $x;", "php/reflected-xss", false, true},
		{"<?php /* sink-php:ignore */ ?><p><?= $x ?></p>", "php/reflected-xss", false, true},
		{"<!-- sink-php:ignore php/reflected-xss -- escaped upstream -->", "php/reflected-xss", true, true},
		{"{{-- sink-php:ignore --}}", "php/reflected-xss", true, true},
		{"  * sink-php:ignore php/reflected-xss", "php/reflected-xss", true, true},
		{"echo $x; // sink-php ignore", "php/reflected-xss", false, false},
		{"echo $x;", "php/reflected-xss", false, false},
		// A reason without "--" is still a reason.
		{"// sink-php:ignore the id is checked above", "php/sql-injection", true, true},
		{"// sink-php:ignore php/sql-injection the id is checked above", "php/reflected-xss", true, false},
		// A marker at the end of a statement is about that statement only.
		{"echo $a; // sink-php:ignore", "php/reflected-xss", true, false},
		{"<?php /* sink-php:ignore */ echo $a; ?>", "php/reflected-xss", true, false},
	}
	for _, tt := range tests {
		if got := app.Silenced(tt.line, tt.rule, tt.alone); got != tt.want {
			t.Errorf("Silenced(%q, %q, %v) = %v, want %v", tt.line, tt.rule, tt.alone, got, tt.want)
		}
	}
}
