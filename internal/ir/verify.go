/*
 * @file verify.go
 * @brief Finishing pass and verifier of the IR: prunes unreachable blocks, computes predecessors and checks the
 * invariants every lowered function must hold (ADR 0002, Confirmation).
 * @author Santiago Caicedo
 */

package ir

import (
	"errors"
	"fmt"
)

// Finish removes the blocks that cannot be reached from the entry, orders
// the rest in reverse postorder and computes predecessors. Reverse postorder
// puts a block before its successors except along back edges, which is the
// order a person reads and the order a forward analysis converges fastest
// in. Frontends call Finish once per function after lowering.
func (f *Function) Finish() {
	if len(f.Blocks) == 0 {
		return
	}

	f.threadJumps()

	// Depth-first search with an explicit stack: a function can have more
	// blocks than the goroutine stack has room for frames.
	edges := func(blk *Block) []int {
		out := make([]int, 0, len(blk.Term.Succs)+len(blk.Handlers))
		out = append(out, blk.Term.Succs...)
		return append(out, blk.Handlers...)
	}
	type frame struct {
		id   int
		next []int // successors still to visit, taken from the end
	}
	visited := make([]bool, len(f.Blocks))
	postorder := make([]int, 0, len(f.Blocks))
	stack := []frame{{id: 0, next: edges(f.Blocks[0])}}
	visited[0] = true
	for len(stack) > 0 {
		top := &stack[len(stack)-1]
		if len(top.next) == 0 {
			postorder = append(postorder, top.id)
			stack = stack[:len(stack)-1]
			continue
		}
		// Taking the last successor first makes the first one finish
		// last, so it comes first in the final order: "then" before
		// "else", loop body before loop exit.
		succ := top.next[len(top.next)-1]
		top.next = top.next[:len(top.next)-1]
		if succ >= 0 && succ < len(f.Blocks) && !visited[succ] {
			visited[succ] = true
			stack = append(stack, frame{id: succ, next: edges(f.Blocks[succ])})
		}
	}

	renumber := make([]int, len(f.Blocks))
	for i := range renumber {
		renumber[i] = -1
	}
	kept := make([]*Block, len(postorder))
	for i, id := range postorder {
		position := len(postorder) - 1 - i
		renumber[id] = position
		kept[position] = f.Blocks[id]
	}
	f.Blocks = kept

	f.Opaque = 0
	for id, blk := range f.Blocks {
		blk.ID = id
		blk.Preds = nil
		// Edges to blocks that do not exist are left for Verify to report.
		exists := func(id int) bool { return id >= 0 && id < len(renumber) }
		for i, s := range blk.Term.Succs {
			if exists(s) {
				blk.Term.Succs[i] = renumber[s]
			} else {
				blk.Term.Succs[i] = len(renumber) + 1
			}
		}
		handlers := blk.Handlers[:0]
		for _, h := range blk.Handlers {
			if exists(h) && renumber[h] >= 0 {
				handlers = append(handlers, renumber[h])
			}
		}
		blk.Handlers = handlers
		for _, in := range blk.Instrs {
			if in.Op == OpOpaque {
				f.Opaque++
			}
		}
	}
	for _, blk := range f.Blocks {
		for _, s := range blk.Term.Succs {
			if s >= 0 && s < len(f.Blocks) {
				f.Blocks[s].Preds = appendUnique(f.Blocks[s].Preds, blk.ID)
			}
		}
		for _, h := range blk.Handlers {
			f.Blocks[h].Preds = appendUnique(f.Blocks[h].Preds, blk.ID)
		}
	}
}

// threadJumps makes every edge skip blocks that only jump onwards. Lowering
// creates many of them, as the join points of nested constructs. A block is
// skipped only when it has the same handlers as the block that jumps to it:
// otherwise it is what carries a state to those handlers.
func (f *Function) threadJumps() {
	for _, blk := range f.Blocks {
		for i, succ := range blk.Term.Succs {
			for hops := 0; hops < len(f.Blocks) && succ >= 0 && succ < len(f.Blocks); hops++ {
				mid := f.Blocks[succ]
				if len(mid.Instrs) > 0 || mid.Term.Kind != TermJump || mid.Term.Succs[0] == succ || !sameInts(mid.Handlers, blk.Handlers) {
					break
				}
				succ = mid.Term.Succs[0]
			}
			blk.Term.Succs[i] = succ
		}
		// A branch whose two targets became the same block is a jump.
		if blk.Term.Kind == TermBranch && len(blk.Term.Succs) == 2 && blk.Term.Succs[0] == blk.Term.Succs[1] {
			blk.Term = Terminator{Kind: TermJump, Succs: blk.Term.Succs[:1], Span: blk.Term.Span}
		}
	}
}

func sameInts(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func appendUnique(list []int, v int) []int {
	for _, x := range list {
		if x == v {
			return list
		}
	}
	return append(list, v)
}

// Verify checks the invariants of a finished function and returns every
// violation found. A nil result means the function is well formed:
//
//   - block ids match their index, and every block ends in one terminator
//     whose successors exist and match its kind;
//   - predecessor lists agree with the edges;
//   - every instruction has the operands its operation needs and a span;
//   - every temporary is assigned exactly once, and on every path to a use
//     it has been assigned before.
func (f *Function) Verify() error {
	if f.Abstract {
		if len(f.Blocks) != 0 {
			return fmt.Errorf("%s: abstract function has blocks", f.Name)
		}
		return nil
	}
	if len(f.Blocks) == 0 {
		return fmt.Errorf("%s: no blocks", f.Name)
	}

	var errs []error
	fail := func(format string, args ...any) {
		if len(errs) < 20 {
			errs = append(errs, fmt.Errorf("%s: "+format, append([]any{f.Name}, args...)...))
		}
	}

	defs := make([]int, f.NumTemps) // how many instructions assign each temporary

	for id, blk := range f.Blocks {
		if blk.ID != id {
			fail("block at index %d has id %d", id, blk.ID)
		}
		want := map[TermKind]int{TermJump: 1, TermBranch: 2, TermReturn: 0, TermThrow: 0, TermExit: 0}
		n, known := want[blk.Term.Kind]
		switch {
		case !known:
			fail("b%d: missing terminator", id)
		case len(blk.Term.Succs) != n:
			fail("b%d: %s has %d successors, want %d", id, blk.Term, len(blk.Term.Succs), n)
		}
		if blk.Term.Kind == TermBranch && blk.Term.Cond == nil {
			fail("b%d: branch without a condition", id)
		}
		for _, s := range append(append([]int{}, blk.Term.Succs...), blk.Handlers...) {
			if s < 0 || s >= len(f.Blocks) {
				fail("b%d: edge to missing block b%d", id, s)
				continue
			}
			if !contains(f.Blocks[s].Preds, id) {
				fail("b%d: successor b%d does not list it as predecessor", id, s)
			}
		}
		for _, p := range blk.Preds {
			if p < 0 || p >= len(f.Blocks) {
				fail("b%d: missing predecessor b%d", id, p)
				continue
			}
			if !contains(f.Blocks[p].Term.Succs, id) && !contains(f.Blocks[p].Handlers, id) {
				fail("b%d: predecessor b%d has no edge to it", id, p)
			}
		}
		if blk.Term.Span.Start.Line < 1 {
			fail("b%d: terminator without a span", id)
		}

		for i, in := range blk.Instrs {
			if msg := checkShape(in); msg != "" {
				fail("b%d[%d]: %s: %s", id, i, in, msg)
			}
			if in.Span.Start.Line < 1 {
				fail("b%d[%d]: %s: no span", id, i, in)
			}
			if in.Dst != nil && in.Dst.IsTemp() {
				if in.Dst.ID < 0 || in.Dst.ID >= f.NumTemps {
					fail("b%d[%d]: temporary t%d out of range", id, i, in.Dst.ID)
				} else {
					defs[in.Dst.ID]++
				}
			}
		}
	}
	for t, n := range defs {
		if n > 1 {
			fail("t%d is assigned %d times", t, n)
		}
	}
	if len(errs) == 0 {
		f.checkTempsDefinedBeforeUse(fail)
	}
	return errors.Join(errs...)
}

func contains(list []int, v int) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// checkShape reports what is wrong with the operands of an instruction, or
// "" when they fit its operation.
func checkShape(in Instr) string {
	need := func(dst bool, minArgs, maxArgs int) string {
		if dst && in.Dst == nil {
			return "needs a destination"
		}
		if len(in.Args) < minArgs || (maxArgs >= 0 && len(in.Args) > maxArgs) {
			return fmt.Sprintf("has %d operands", len(in.Args))
		}
		for i, a := range in.Args {
			if a == nil {
				return fmt.Sprintf("operand %d is nil", i)
			}
		}
		return ""
	}
	switch in.Op {
	case OpAssign, OpCast, OpUnary:
		return need(true, 1, 1)
	case OpAssignRef:
		if msg := need(true, 1, 1); msg != "" {
			return msg
		}
		if _, ok := in.Args[0].(Place); !ok {
			return "reference to something that is not a place"
		}
	case OpBinary:
		return need(true, 2, 2)
	case OpConcat:
		return need(true, 1, -1)
	case OpArray:
		if len(in.Keys) != len(in.Args) {
			return "keys and values differ in length"
		}
		return need(true, 0, -1)
	case OpCall:
		if in.Call == nil {
			return "call without call data"
		}
		if len(in.Call.ArgInfo) != len(in.Args) {
			return "argument info and arguments differ in length"
		}
		return need(true, 0, -1)
	case OpConstruct, OpOpaque:
		if in.Name == "" {
			return "no name"
		}
		return need(false, 0, -1)
	case OpInclude:
		return need(true, 1, 1)
	case OpGlobal:
		return need(true, 0, 0)
	case OpStatic:
		return need(true, 0, 1)
	case OpClosure:
		return need(true, 0, -1)
	case OpIter:
		return need(true, 1, 1)
	case OpYield:
		return need(true, 0, 2)
	case OpCatch:
		return need(false, 0, 0)
	case OpVarRead:
		return need(true, 1, -1)
	case OpVarWrite:
		return need(false, 2, 2)
	default:
		return "unknown operation"
	}
	return ""
}

// usedTemps calls visit for every temporary the value reads, including the
// ones inside access paths.
func usedTemps(v Value, visit func(int)) {
	p, ok := v.(Place)
	if !ok {
		return
	}
	if p.Root == RootTemp {
		visit(p.ID)
	}
	for _, a := range p.Path {
		if a.Key != nil {
			usedTemps(a.Key, visit)
		}
	}
}

// Uses calls visit for every value the instruction reads: its operands, its
// array keys, the values inside its call data and the keys inside the access
// path of its destination.
func (in Instr) Uses(visit func(Value)) {
	for _, a := range in.Args {
		if a != nil {
			visit(a)
		}
	}
	for _, k := range in.Keys {
		if k != nil {
			visit(k)
		}
	}
	if in.Call != nil {
		if in.Call.Receiver != nil {
			visit(in.Call.Receiver)
		}
		if in.Call.Callee != nil {
			visit(in.Call.Callee)
		}
	}
	if in.Dst != nil {
		for _, a := range in.Dst.Path {
			if a.Key != nil {
				visit(a.Key)
			}
		}
		// Writing through a temporary root reads the temporary.
		if in.Dst.Root == RootTemp && len(in.Dst.Path) > 0 {
			visit(Temp(in.Dst.ID))
		}
	}
}

// checkTempsDefinedBeforeUse runs a forward must-analysis: a temporary is
// available at a point if every path from the entry assigns it first.
func (f *Function) checkTempsDefinedBeforeUse(fail func(string, ...any)) {
	words := (f.NumTemps + 63) / 64
	if words == 0 {
		return
	}
	full := func() []uint64 {
		s := make([]uint64, words)
		for i := range s {
			s[i] = ^uint64(0)
		}
		return s
	}
	out := make([][]uint64, len(f.Blocks))
	for i := range out {
		out[i] = full() // optimistic start; shrinks to the fixpoint
	}

	transfer := func(blk *Block, in []uint64, report bool) []uint64 {
		state := append([]uint64(nil), in...)
		check := func(v Value) {
			usedTemps(v, func(t int) {
				if report && (t < 0 || t >= f.NumTemps || state[t/64]&(1<<(t%64)) == 0) {
					fail("b%d: t%d is used before it is assigned", blk.ID, t)
				}
			})
		}
		for _, in := range blk.Instrs {
			in.Uses(check)
			if in.Dst != nil && in.Dst.IsTemp() {
				state[in.Dst.ID/64] |= 1 << (in.Dst.ID % 64)
			}
		}
		if blk.Term.Cond != nil {
			check(blk.Term.Cond)
		}
		if blk.Term.Value != nil {
			check(blk.Term.Value)
		}
		return state
	}

	entry := func(blk *Block) []uint64 {
		if blk.ID == 0 {
			return make([]uint64, words)
		}
		in := full()
		for _, p := range blk.Preds {
			src := out[p]
			if contains(f.Blocks[p].Handlers, blk.ID) && !contains(f.Blocks[p].Term.Succs, blk.ID) {
				// An exception can leave a block before any of its
				// instructions ran, so a handler can rely only on what
				// was available when the block was entered.
				src = entryOf(f, p, out, words)
			}
			for i := range in {
				in[i] &= src[i]
			}
		}
		return in
	}

	for changed := true; changed; {
		changed = false
		for _, blk := range f.Blocks {
			next := transfer(blk, entry(blk), false)
			for i := range next {
				if next[i] != out[blk.ID][i] {
					out[blk.ID] = next
					changed = true
					break
				}
			}
		}
	}
	for _, blk := range f.Blocks {
		transfer(blk, entry(blk), true)
	}
}

// entryOf returns what is available on entry to block id given the current
// out sets, without following exceptional edges again.
func entryOf(f *Function, id int, out [][]uint64, words int) []uint64 {
	if id == 0 {
		return make([]uint64, words)
	}
	in := make([]uint64, words)
	for i := range in {
		in[i] = ^uint64(0)
	}
	for _, p := range f.Blocks[id].Preds {
		if !contains(f.Blocks[p].Term.Succs, id) {
			continue // a handler edge into id; conservative enough to skip
		}
		for i := range in {
			in[i] &= out[p][i]
		}
	}
	return in
}
