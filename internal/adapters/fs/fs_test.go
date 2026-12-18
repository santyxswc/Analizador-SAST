/*
 * @file fs_test.go
 * @brief Tests of the file system adapter: skipped directories, symbolic links, single-file roots and the size
 * limit.
 * @author Santiago Caicedo
 */

package fs

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestListFindsOnlyProjectPHPFiles(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	write(t, filepath.Join(root, "index.php"), "<?php")
	write(t, filepath.Join(root, "app", "Http", "Controller.PHP"), "<?php")
	write(t, filepath.Join(root, "app", "notes.txt"), "text")
	write(t, filepath.Join(root, "app", "view.phtml"), "<?php")
	write(t, filepath.Join(root, "app", "db.inc"), "<?php")
	write(t, filepath.Join(root, "vendor", "lib", "lib.php"), "<?php")
	write(t, filepath.Join(root, "node_modules", "x", "x.php"), "<?php")
	write(t, filepath.Join(root, ".git", "hooks", "hook.php"), "<?php")
	write(t, filepath.Join(outside, "secret.php"), "<?php")

	// Links must not pull in files from outside the project.
	if err := os.Symlink(filepath.Join(outside, "secret.php"), filepath.Join(root, "link.php")); err != nil {
		t.Skipf("symbolic links unavailable: %v", err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "linkdir")); err != nil {
		t.Fatal(err)
	}

	files, skipped, err := Sources{}.List(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	// What is left out is said: third-party directories and links. The
	// version control directory is not code and is not listed.
	var left []string
	for _, k := range skipped {
		rel, err := filepath.Rel(root, filepath.FromSlash(k.Path))
		if err != nil {
			t.Fatal(err)
		}
		left = append(left, fmt.Sprintf("%s excluded=%v", filepath.ToSlash(rel), k.Excluded))
	}
	slices.Sort(left)
	wantLeft := []string{"link.php excluded=false", "linkdir excluded=false", "node_modules excluded=true", "vendor excluded=true"}
	if strings.Join(left, "; ") != strings.Join(wantLeft, "; ") {
		t.Errorf("skipped entries:\n got: %v\nwant: %v", left, wantLeft)
	}
	var got []string
	for _, f := range files {
		rel, err := filepath.Rel(root, f)
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, filepath.ToSlash(rel))
	}
	want := []string{"app/Http/Controller.PHP", "app/db.inc", "app/view.phtml", "index.php"}
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestListAcceptsASingleFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "page.phtml")
	write(t, path, "<?php")
	files, _, err := Sources{}.List(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(files, []string{path}) {
		t.Errorf("got %v, want the file itself", files)
	}
}

func TestListMissingRoot(t *testing.T) {
	if _, _, err := (Sources{}).List(context.Background(), filepath.Join(t.TempDir(), "nope")); err == nil {
		t.Fatal("expected an error for a missing path")
	}
}

func TestReadEnforcesSizeLimit(t *testing.T) {
	dir := t.TempDir()
	small := filepath.Join(dir, "small.php")
	big := filepath.Join(dir, "big.php")
	write(t, small, "12345")
	write(t, big, "123456")

	s := Sources{MaxFileSize: 5}
	data, err := s.Read(small)
	if err != nil || string(data) != "12345" {
		t.Errorf("Read(small) = %q, %v", data, err)
	}
	if _, err := s.Read(big); err == nil || !strings.Contains(err.Error(), "limit") {
		t.Errorf("Read(big) error = %v, want a size limit error", err)
	}
}

func TestReadRefusesSymlinks(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target.php")
	link := filepath.Join(dir, "link.php")
	write(t, target, "<?php")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symbolic links unavailable: %v", err)
	}
	if _, err := (Sources{}).Read(link); err == nil {
		t.Fatal("expected an error when reading a symbolic link")
	}
}
