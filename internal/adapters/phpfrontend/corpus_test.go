/*
 * @file corpus_test.go
 * @brief Lowers every PHP file of an external corpus and verifies the IR invariants on each function. Runs only
 * when SINKPHP_CORPUS names a directory, such as a checkout of laravel/framework.
 * @author Santiago Caicedo
 */

package phpfrontend

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/santyxswc/sink-php/internal/ir"
)

// TestCorpus is the measurement behind "lowering never fails": real code
// must lower to well-formed IR, and the share of functions that needed an
// opaque instruction is printed.
func TestCorpus(t *testing.T) {
	root := os.Getenv("SINKPHP_CORPUS")
	if root == "" {
		t.Skip("set SINKPHP_CORPUS to a directory of PHP code to run this test")
	}
	w := newWorker(t)

	var files, functions, withOpaque, opaque, invalid int
	opaqueKinds := map[string]int{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".php") {
			return err
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		res, err := w.Analyze(context.Background(), path, src)
		if err != nil {
			t.Errorf("%s: %v", path, err)
			return nil
		}
		files++
		for _, fn := range res.IR.Functions {
			if fn.Abstract {
				continue
			}
			functions++
			if err := fn.Verify(); err != nil {
				invalid++
				if invalid <= 10 {
					t.Errorf("%s: %v", path, err)
				}
			}
			if fn.Opaque > 0 {
				withOpaque++
			}
			for _, blk := range fn.Blocks {
				for _, in := range blk.Instrs {
					if in.Op == ir.OpOpaque {
						opaque++
						opaqueKinds[in.Name]++
					}
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Logf("%d files, %d functions, %d invalid", files, functions, invalid)
	if functions > 0 {
		t.Logf("%d functions with opaque instructions (%.2f%%), %d opaque instructions",
			withOpaque, 100*float64(withOpaque)/float64(functions), opaque)
	}
	kinds := make([]string, 0, len(opaqueKinds))
	for k := range opaqueKinds {
		kinds = append(kinds, k)
	}
	sort.Slice(kinds, func(i, j int) bool { return opaqueKinds[kinds[i]] > opaqueKinds[kinds[j]] })
	for _, k := range kinds {
		t.Logf("  opaque %-40s %d", k, opaqueKinds[k])
	}
}
