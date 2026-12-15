/*
 * @file fs.go
 * @brief File system adapter: lists and reads PHP sources of an untrusted project without following symbolic links
 * and under a size limit.
 * @author Santiago Caicedo
 */

// Package fs finds and reads PHP source files on the local file system.
//
// The files being scanned are untrusted. This package never follows symbolic
// links, reads only regular files and refuses files above a size limit.
package fs

import (
	"context"
	"errors"
	"fmt"
	"io"
	iofs "io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/santyxswc/sink-php/internal/app"
)

// DefaultMaxFileSize is the largest file that is read, in bytes.
const DefaultMaxFileSize = 5 << 20

// DefaultSkipDirs are directory names that are not descended into: version
// control data and third-party code that the project does not own.
var DefaultSkipDirs = []string{".git", "vendor", "node_modules"}

// Sources implements app.Sources over the local file system.
type Sources struct {
	MaxFileSize int64    // zero means DefaultMaxFileSize
	SkipDirs    []string // nil means DefaultSkipDirs
}

var _ app.Sources = Sources{}

// List returns the .php files under root, or root itself when it is a file,
// in lexical order.
func (s Sources) List(ctx context.Context, root string) ([]string, []app.Skipped, error) {
	info, err := os.Lstat(root)
	if err != nil {
		return nil, nil, err
	}
	if info.Mode().IsRegular() {
		return []string{root}, nil, nil
	}
	if !info.IsDir() {
		return nil, nil, fmt.Errorf("%s: not a directory or a regular file", root)
	}

	skipDirs := s.SkipDirs
	if skipDirs == nil {
		skipDirs = DefaultSkipDirs
	}
	skip := make(map[string]bool, len(skipDirs))
	for _, d := range skipDirs {
		skip[d] = true
	}

	var files []string
	var skipped []app.Skipped
	err = filepath.WalkDir(root, func(path string, d iofs.DirEntry, walkErr error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if walkErr != nil {
			skipped = append(skipped, app.Skipped{Path: filepath.ToSlash(path), Reason: reason(walkErr)})
			if d != nil && d.IsDir() {
				return iofs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			if path != root && skip[d.Name()] {
				return iofs.SkipDir
			}
			return nil
		}
		// WalkDir does not follow symbolic links; Type() reports them, and
		// they are ignored so a link cannot pull in files from outside root.
		if !d.Type().IsRegular() {
			return nil
		}
		if strings.EqualFold(filepath.Ext(d.Name()), ".php") {
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	return files, skipped, nil
}

// Read returns the content of a regular file no larger than the size limit.
func (s Sources) Read(path string) ([]byte, error) {
	limit := s.MaxFileSize
	if limit <= 0 {
		limit = DefaultMaxFileSize
	}

	info, err := os.Lstat(path)
	if err != nil {
		return nil, errors.New(reason(err))
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("not a regular file")
	}
	if info.Size() > limit {
		return nil, fmt.Errorf("larger than the %d byte limit", limit)
	}

	f, err := os.Open(path) // #nosec G304 -- reading user-selected source files is the purpose of the tool
	if err != nil {
		return nil, errors.New(reason(err))
	}
	defer func() { _ = f.Close() }() // read-only: nothing to lose on a failed close

	// The file can grow between Lstat and here, so the limit is enforced
	// again while reading.
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, errors.New(reason(err))
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("larger than the %d byte limit", limit)
	}
	return data, nil
}

// reason strips the path from file system errors: the caller already
// reports the path next to the reason.
func reason(err error) string {
	var pathErr *iofs.PathError
	if errors.As(err, &pathErr) {
		return pathErr.Err.Error()
	}
	return err.Error()
}
