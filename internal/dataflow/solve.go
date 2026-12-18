/*
 * @file solve.go
 * @brief Generic forward dataflow solver: a worklist over the blocks of a function, in reverse postorder, that
 * iterates an analysis to its fixpoint. Knows nothing about taint.
 * @author Santiago Caicedo
 */

// Package dataflow solves forward dataflow problems over the IR. The solver
// is generic in the state it propagates; the taint analysis is one client.
package dataflow

import (
	"container/heap"
	"fmt"

	"github.com/santyxswc/sink-php/internal/ir"
)

// Analysis describes one forward dataflow problem with states of type F.
//
// States are values: the solver hands the same state to several blocks, so
// Join and Transfer must return new states and never modify their inputs.
// For the solver to terminate, Join must be monotone over a lattice of
// finite height: joining can only add information, and only finitely often.
type Analysis[F any] interface {
	// Entry returns the state on entry to the function.
	Entry() F

	// Join merges an incoming state into the state a block already has.
	// changed reports whether the result differs from current, in which
	// case the block is analyzed again.
	Join(current, incoming F) (merged F, changed bool)

	// Transfer returns the state after the block, given the state before.
	Transfer(block *ir.Block, in F) F
}

// Stopper is an optional part of an analysis that knows that control never
// leaves some blocks the normal way: a block that calls a function which
// always throws or exits. The state after such a block is not propagated
// to its successors; its exception handlers still get it.
type Stopper interface {
	Stops(block *ir.Block) bool
}

// Limiter is an optional part of an analysis that keeps count of the room
// its states take. Once it says the room is used up, Solve stops and
// returns what it has with an error, as it does when the states do not
// settle.
type Limiter interface {
	Exhausted() bool
}

// Refiner is an optional part of an analysis that learns from the way out
// of a block: on the edge to the successor with index succ in the block's
// terminator, the state is what Refine returns instead of the state after
// the block. For a branch, index 0 is the edge taken when the condition
// holds. Edges to exception handlers are not refined.
type Refiner[F any] interface {
	Refine(block *ir.Block, succ int, out F) F
}

// maxVisitsPerBlock bounds the work the solver does, as a defence against
// an analysis that does not converge. A correct analysis never reaches it.
const maxVisitsPerBlock = 1000

// Solve runs the analysis to its fixpoint and returns the state on entry to
// every block. reached[i] is false for blocks no path reaches, whose state
// is the zero value of F.
//
// A block's state flows to its successors and to its handlers alike: an
// exceptional edge carries the state after the block, which is the
// approximation of exceptional control flow the IR is built for.
func Solve[F any](fn *ir.Function, a Analysis[F]) (in []F, reached []bool, err error) {
	n := len(fn.Blocks)
	in = make([]F, n)
	reached = make([]bool, n)
	if n == 0 {
		return in, reached, nil
	}

	// Blocks are numbered in reverse postorder, so taking the lowest
	// pending block first visits predecessors before successors, except
	// around loops.
	refiner, _ := a.(Refiner[F])
	stopper, _ := a.(Stopper)
	limiter, _ := a.(Limiter)
	pending := &blockQueue{queued: make([]bool, n)}
	in[0], reached[0] = a.Entry(), true
	pending.add(0)

	visits := 0
	for pending.Len() > 0 {
		id := pending.next()
		if visits++; visits > maxVisitsPerBlock*n {
			return in, reached, fmt.Errorf("dataflow did not converge on %s after %d block visits", fn.Name, visits)
		}
		if limiter != nil && limiter.Exhausted() {
			return in, reached, fmt.Errorf("the states of %s take too much room after %d block visits", fn.Name, visits)
		}
		block := fn.Blocks[id]
		out := a.Transfer(block, in[id])

		propagateState := func(succ int, out F) {
			if !reached[succ] {
				in[succ], reached[succ] = out, true
				pending.add(succ)
				return
			}
			if merged, changed := a.Join(in[succ], out); changed {
				in[succ] = merged
				pending.add(succ)
			}
		}
		for i, s := range block.Term.Succs {
			if stopper != nil && stopper.Stops(block) {
				break
			}
			if refiner != nil {
				propagateState(s, refiner.Refine(block, i, out))
				continue
			}
			propagateState(s, out)
		}
		for _, h := range block.Handlers {
			propagateState(h, out)
		}
	}
	return in, reached, nil
}

// blockQueue is a set of block ids that yields the lowest id first.
type blockQueue struct {
	ids    []int
	queued []bool
}

func (q *blockQueue) Len() int           { return len(q.ids) }
func (q *blockQueue) Less(i, j int) bool { return q.ids[i] < q.ids[j] }
func (q *blockQueue) Swap(i, j int)      { q.ids[i], q.ids[j] = q.ids[j], q.ids[i] }

// Push and Pop implement heap.Interface; use add and next instead.
func (q *blockQueue) Push(x any) { q.ids = append(q.ids, x.(int)) }

// Pop removes the last element, as heap.Interface requires.
func (q *blockQueue) Pop() any {
	last := q.ids[len(q.ids)-1]
	q.ids = q.ids[:len(q.ids)-1]
	return last
}

func (q *blockQueue) add(id int) {
	if !q.queued[id] {
		q.queued[id] = true
		heap.Push(q, id)
	}
}

func (q *blockQueue) next() int {
	id := heap.Pop(q).(int)
	q.queued[id] = false
	return id
}
