/*
 * @file solve_test.go
 * @brief Tests of the solver with a small reaching-constants analysis: straight-line code, joins, loops,
 * unreachable blocks, exceptional edges and the convergence guard.
 * @author Santiago Caicedo
 */

package dataflow

import (
	"sort"
	"strings"
	"testing"

	"github.com/santyxswc/sink-php/internal/domain"
	"github.com/santyxswc/sink-php/internal/ir"
)

// assigned is a test analysis: the state is the set of variables that may
// have been assigned on some path to this point.
type assigned struct{ diverge bool }

type set map[string]bool

func (assigned) Entry() set { return set{} }

func (a assigned) Join(current, incoming set) (set, bool) {
	if a.diverge {
		return current, true // never settles: exercises the guard
	}
	merged := set{}
	for k := range current {
		merged[k] = true
	}
	changed := false
	for k := range incoming {
		if !merged[k] {
			merged[k], changed = true, true
		}
	}
	return merged, changed
}

func (assigned) Transfer(block *ir.Block, in set) set {
	out := set{}
	for k := range in {
		out[k] = true
	}
	for _, instr := range block.Instrs {
		if instr.Dst != nil {
			out[instr.Dst.Name] = true
		}
	}
	return out
}

var at = ir.Span{Start: domain.Position{Line: 1, Column: 1}, End: domain.Position{Line: 1, Column: 2}}

func set1(name string) []ir.Instr {
	dst := ir.Var(name)
	return []ir.Instr{{Op: ir.OpAssign, Dst: &dst, Args: []ir.Value{ir.Null}, Span: at}}
}

func jump(to int) ir.Terminator { return ir.Terminator{Kind: ir.TermJump, Succs: []int{to}, Span: at} }

func branch(t, f int) ir.Terminator {
	return ir.Terminator{Kind: ir.TermBranch, Cond: ir.Var("c"), Succs: []int{t, f}, Span: at}
}

var ret = ir.Terminator{Kind: ir.TermReturn, Span: at}

func build(blocks ...*ir.Block) *ir.Function {
	for i, b := range blocks {
		b.ID = i
	}
	return &ir.Function{Name: "f", Blocks: blocks}
}

func names(s set) string {
	var out []string
	for k := range s {
		out = append(out, k)
	}
	sort.Strings(out)
	return strings.Join(out, ",")
}

func TestSolveJoinsBranches(t *testing.T) {
	f := build(
		&ir.Block{Instrs: set1("a"), Term: branch(1, 2)},
		&ir.Block{Instrs: set1("b"), Term: jump(3)},
		&ir.Block{Instrs: set1("c"), Term: jump(3)},
		&ir.Block{Term: ret},
	)
	in, reached, err := Solve[set](f, assigned{})
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"", "a", "a", "a,b,c"} {
		if !reached[i] || names(in[i]) != want {
			t.Errorf("block %d: reached=%v state=%q, want %q", i, reached[i], names(in[i]), want)
		}
	}
}

func TestSolveIteratesLoops(t *testing.T) {
	// 0 -> 1 (head) -> 2 (body, assigns x) -> 1 ; 1 -> 3 (exit)
	f := build(
		&ir.Block{Term: jump(1)},
		&ir.Block{Term: branch(2, 3)},
		&ir.Block{Instrs: set1("x"), Term: jump(1)},
		&ir.Block{Term: ret},
	)
	in, _, err := Solve[set](f, assigned{})
	if err != nil {
		t.Fatal(err)
	}
	if names(in[1]) != "x" || names(in[3]) != "x" {
		t.Errorf("the assignment in the body must reach the head and the exit: head=%q exit=%q", names(in[1]), names(in[3]))
	}
}

func TestSolveFollowsHandlers(t *testing.T) {
	f := build(
		&ir.Block{Instrs: set1("a"), Term: ret, Handlers: []int{1}},
		&ir.Block{Term: ret},
		&ir.Block{Term: ret}, // nothing reaches this one
	)
	in, reached, err := Solve[set](f, assigned{})
	if err != nil {
		t.Fatal(err)
	}
	if !reached[1] || names(in[1]) != "a" {
		t.Errorf("handler: reached=%v state=%q, want the state after the throwing block", reached[1], names(in[1]))
	}
	if reached[2] {
		t.Error("a block without predecessors must stay unreached")
	}
}

func TestSolveStopsWhenAnalysisDiverges(t *testing.T) {
	f := build(
		&ir.Block{Term: jump(1)},
		&ir.Block{Term: jump(1)},
	)
	if _, _, err := Solve[set](f, assigned{diverge: true}); err == nil {
		t.Fatal("expected an error from an analysis that never settles")
	}
}

func TestSolveEmptyFunction(t *testing.T) {
	in, reached, err := Solve[set](&ir.Function{Name: "abstract"}, assigned{})
	if err != nil || len(in) != 0 || len(reached) != 0 {
		t.Errorf("got %v %v %v", in, reached, err)
	}
}

// refined is assigned with a refiner: the edge taken when the condition of
// a branch holds knows one more thing.
type refined struct{ assigned }

func (refined) Refine(block *ir.Block, succ int, out set) set {
	if block.Term.Kind != ir.TermBranch || succ != 0 {
		return out
	}
	more := set{"checked": true}
	for k := range out {
		more[k] = true
	}
	return more
}

func TestSolveRefinesEdges(t *testing.T) {
	f := build(
		&ir.Block{Instrs: set1("a"), Term: branch(1, 2)},
		&ir.Block{Term: jump(3)},
		&ir.Block{Term: ret},
		&ir.Block{Term: ret},
	)
	in, _, err := Solve[set](f, refined{})
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"", "a,checked", "a", "a,checked"} {
		if names(in[i]) != want {
			t.Errorf("block %d: state=%q, want %q", i, names(in[i]), want)
		}
	}
}

// stopped is assigned with a stopper: block 1 never hands control on.
type stopped struct{ assigned }

func (stopped) Stops(block *ir.Block) bool { return block.ID == 1 }

func TestSolveStopsAtDeadEnds(t *testing.T) {
	f := build(
		&ir.Block{Instrs: set1("a"), Term: branch(1, 2)},
		&ir.Block{Instrs: set1("b"), Term: jump(3), Handlers: []int{4}},
		&ir.Block{Instrs: set1("c"), Term: jump(3)},
		&ir.Block{Term: ret},
		&ir.Block{Term: ret},
	)
	in, reached, err := Solve[set](f, stopped{})
	if err != nil {
		t.Fatal(err)
	}
	// Block 3 is reached through block 2 only; the handler of block 1
	// still sees what block 1 did.
	for i, want := range []string{"", "a", "a", "a,c", "a,b"} {
		if !reached[i] || names(in[i]) != want {
			t.Errorf("block %d: reached=%v state=%q, want %q", i, reached[i], names(in[i]), want)
		}
	}
}
