/*
 * @file ir_test.go
 * @brief Tests of the IR package: the finishing pass (pruning, jump threading, block order, predecessors), the
 * verifier against hand-built broken functions, and the printed forms.
 * @author Santiago Caicedo
 */

package ir

import (
	"strings"
	"testing"

	"github.com/santyxswc/sink-php/internal/domain"
)

var at = Span{Start: domain.Position{Line: 1, Column: 1}, End: domain.Position{Line: 1, Column: 2}}

func jump(to int) Terminator { return Terminator{Kind: TermJump, Succs: []int{to}, Span: at} }

func branch(cond Value, t, f int) Terminator {
	return Terminator{Kind: TermBranch, Cond: cond, Succs: []int{t, f}, Span: at}
}

func ret(v Value) Terminator { return Terminator{Kind: TermReturn, Value: v, Span: at} }

func assign(dst Place, v Value) Instr {
	return Instr{Op: OpAssign, Dst: &dst, Args: []Value{v}, Span: at}
}

// function builds a function from blocks listed in id order.
func function(temps int, blocks ...*Block) *Function {
	for i, b := range blocks {
		b.ID = i
	}
	return &Function{Name: "f", Blocks: blocks, NumTemps: temps}
}

func TestFinishOrdersPrunesAndThreads(t *testing.T) {
	// 0: branch -> 3 (else), 1 (then)   written "else first" on purpose
	// 1: then, jumps to the empty block 2
	// 2: empty, jumps to 4
	// 3: else, jumps to 4
	// 4: join, returns
	// 5: nothing reaches it
	f := function(0,
		&Block{Term: branch(Var("c"), 1, 3)},
		&Block{Instrs: []Instr{assign(Var("x"), Str("then"))}, Term: jump(2)},
		&Block{Term: jump(4)},
		&Block{Instrs: []Instr{assign(Var("x"), Str("else"))}, Term: jump(4)},
		&Block{Term: ret(Var("x"))},
		&Block{Instrs: []Instr{assign(Var("dead"), Null)}, Term: ret(nil)},
	)
	f.Finish()
	if err := f.Verify(); err != nil {
		t.Fatal(err)
	}
	want := `func f():
b0:
  branch $c -> b1, b2
b1:
  $x = "then"
  jump b3
b2:
  $x = "else"
  jump b3
b3:
  return $x
`
	if got := f.String(); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	if got := f.Blocks[3].Preds; len(got) != 2 {
		t.Errorf("join block has predecessors %v, want two", got)
	}
}

func TestFinishKeepsBlocksThatCarryStateToHandlers(t *testing.T) {
	// Block 1 is empty but has a handler its predecessor lacks: skipping
	// it would lose the edge that brings the state before the try to the
	// catch.
	f := function(0,
		&Block{Instrs: []Instr{assign(Var("x"), Str("before"))}, Term: jump(1)},
		&Block{Term: jump(2), Handlers: []int{3}},
		&Block{Instrs: []Instr{assign(Var("x"), Str("inside"))}, Term: ret(nil), Handlers: []int{3}},
		&Block{Term: ret(Var("x"))},
	)
	f.Finish()
	if err := f.Verify(); err != nil {
		t.Fatal(err)
	}
	if len(f.Blocks) != 4 {
		t.Fatalf("got %d blocks, want 4:\n%s", len(f.Blocks), f)
	}
}

func TestFinishCollapsesBranchWithEqualTargets(t *testing.T) {
	f := function(0,
		&Block{Term: branch(Var("c"), 1, 2)},
		&Block{Term: jump(3)},
		&Block{Term: jump(3)},
		&Block{Term: ret(nil)},
	)
	f.Finish()
	if f.Blocks[0].Term.Kind != TermJump || len(f.Blocks) != 2 {
		t.Errorf("a branch to the same block twice must become a jump:\n%s", f)
	}
}

func TestFinishHandlesSelfLoop(t *testing.T) {
	f := function(0, &Block{Term: jump(1)}, &Block{Term: jump(1)})
	f.Finish() // must terminate
	if err := f.Verify(); err != nil {
		t.Fatal(err)
	}
}

func TestVerifyRejectsBrokenFunctions(t *testing.T) {
	t0, t1 := Temp(0), Temp(1)
	tests := []struct {
		name string
		fn   func() *Function
		want string
	}{
		{"missing terminator", func() *Function {
			return function(0, &Block{})
		}, "missing terminator"},
		{"wrong successor count", func() *Function {
			return function(0, &Block{Term: Terminator{Kind: TermBranch, Cond: Null, Succs: []int{0}, Span: at}})
		}, "successors"},
		{"edge to a missing block", func() *Function {
			return function(0, &Block{Term: jump(7)})
		}, "missing block"},
		{"temporary assigned twice", func() *Function {
			return function(1, &Block{Instrs: []Instr{assign(t0, Null), assign(t0, Null)}, Term: ret(nil)})
		}, "assigned 2 times"},
		{"temporary used before assignment", func() *Function {
			return function(2, &Block{Instrs: []Instr{assign(t1, t0), assign(t0, Null)}, Term: ret(nil)})
		}, "used before"},
		{"temporary assigned on one path only", func() *Function {
			return function(1,
				&Block{Term: branch(Var("c"), 1, 2)},
				&Block{Instrs: []Instr{assign(t0, Null)}, Term: jump(2)},
				&Block{Term: ret(t0)},
			)
		}, "used before"},
		{"temporary inside an access path", func() *Function {
			dst := Var("a").With(Accessor{Kind: AccIndex, Key: t0})
			return function(1, &Block{Instrs: []Instr{{Op: OpAssign, Dst: &dst, Args: []Value{Null}, Span: at}}, Term: ret(nil)})
		}, "used before"},
		{"instruction without span", func() *Function {
			dst := Var("a")
			return function(0, &Block{Instrs: []Instr{{Op: OpAssign, Dst: &dst, Args: []Value{Null}}}, Term: ret(nil)})
		}, "no span"},
		{"assignment without operand", func() *Function {
			dst := Var("a")
			return function(0, &Block{Instrs: []Instr{{Op: OpAssign, Dst: &dst, Span: at}}, Term: ret(nil)})
		}, "operands"},
		{"call without call data", func() *Function {
			dst := Var("a")
			return function(0, &Block{Instrs: []Instr{{Op: OpCall, Dst: &dst, Span: at}}, Term: ret(nil)})
		}, "call data"},
		{"reference to a constant", func() *Function {
			dst := Var("a")
			return function(0, &Block{Instrs: []Instr{{Op: OpAssignRef, Dst: &dst, Args: []Value{Null}, Span: at}}, Term: ret(nil)})
		}, "not a place"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := tt.fn()
			f.Finish()
			err := f.Verify()
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("Verify() = %v, want an error containing %q", err, tt.want)
			}
		})
	}
}

func TestVerifyAcceptsTemporaryAssignedOnEveryPath(t *testing.T) {
	// A loop: the temporary is assigned in the header, used in the body.
	t0 := Temp(0)
	f := function(1,
		&Block{Term: jump(1)},
		&Block{Instrs: []Instr{{Op: OpIter, Name: "valid", Dst: &t0, Args: []Value{Var("a")}, Span: at}}, Term: branch(t0, 2, 3)},
		&Block{Instrs: []Instr{assign(Var("x"), t0)}, Term: jump(1)},
		&Block{Term: ret(nil)},
	)
	f.Finish()
	if err := f.Verify(); err != nil {
		t.Fatal(err)
	}
}

func TestVerifyHandlerSeesOnlyWhatPrecedesTheBlock(t *testing.T) {
	// The handler uses a temporary that the throwing block assigns. The
	// exception may come before the assignment, so this is invalid.
	t0 := Temp(0)
	f := function(1,
		&Block{Term: jump(1)},
		&Block{Instrs: []Instr{assign(t0, Null)}, Term: ret(nil), Handlers: []int{2}},
		&Block{Term: ret(t0)},
	)
	f.Finish()
	if err := f.Verify(); err == nil || !strings.Contains(err.Error(), "used before") {
		t.Errorf("Verify() = %v, want a use-before-assignment error", err)
	}
}

func TestPlaceWithDoesNotAlias(t *testing.T) {
	base := Var("a").With(Accessor{Kind: AccIndex, Key: Str("x")})
	one := base.With(Accessor{Kind: AccProp, Name: "p"})
	two := base.With(Accessor{Kind: AccProp, Name: "q"})
	if one.String() != `$a["x"]->p` || two.String() != `$a["x"]->q` || base.String() != `$a["x"]` {
		t.Errorf("places share storage: %s, %s, %s", base, one, two)
	}
}

func TestPrintedForms(t *testing.T) {
	dst := Temp(0)
	key := Temp(3)
	tests := []struct {
		in   Instr
		want string
	}{
		{Instr{Op: OpConcat, Dst: &dst, Args: []Value{Str("a"), Var("b")}}, `t0 = concat("a", $b)`},
		{Instr{Op: OpBinary, Dst: &dst, Name: "+", Args: []Value{Var("a"), Const{Kind: ConstInt, Text: "1"}}}, `t0 = $a + 1`},
		{Instr{Op: OpCast, Dst: &dst, Name: "int", Args: []Value{Var("a")}}, `t0 = (int) $a`},
		{Instr{Op: OpArray, Dst: &dst, Args: []Value{Var("a"), Var("b"), Var("c")}, Keys: []Value{nil, Str("k"), SpreadKey}}, `t0 = array($a, "k" => $b, ...$c)`},
		{Instr{Op: OpCall, Dst: &dst, Args: []Value{Var("a"), Var("r")},
			Call: &Call{Kind: CallMethod, Receiver: Var("o"), Name: "m", NullSafe: true, ArgInfo: []ArgInfo{{Name: "x"}, {Spread: true}}}},
			`t0 = call $o?->m(x: $a, ...$r)`},
		{Instr{Op: OpCall, Dst: &dst, Call: &Call{Kind: CallStatic, Class: `A\B`, Name: "make", Partial: true}}, `t0 = call A\B::make(...)`},
		{Instr{Op: OpCall, Dst: &dst, Call: &Call{Kind: CallNew, Receiver: Var("class")}}, `t0 = new {$class}()`},
		{Instr{Op: OpConstruct, Name: "echo", Args: []Value{Var("a")}}, `echo($a)`},
		{Instr{Op: OpAssignRef, Dst: &dst, Args: []Value{Var("a")}}, `t0 =& $a`},
		{Instr{Op: OpAssign, Dst: &dst, Args: []Value{Place{Root: RootClass, Name: "C", Path: []Accessor{{Kind: AccStaticProp, Name: "p"}, {Kind: AccIndex, Key: key}, {Kind: AccAppend}}}}}, `t0 = C::$p[t3][]`},
		{Instr{Op: OpAssign, Dst: &dst, Args: []Value{Str(strings.Repeat("é", 80))}}, `t0 = "` + strings.Repeat("é", 30) + `"...`},
	}
	for _, tt := range tests {
		if got := tt.in.String(); got != tt.want {
			t.Errorf("got  %s\nwant %s", got, tt.want)
		}
	}
}

func TestWriteDOT(t *testing.T) {
	f := function(0,
		&Block{Instrs: []Instr{assign(Var("x"), Str(`a "quoted" \ value`))}, Term: branch(Var("c"), 1, 2), Handlers: []int{2}},
		&Block{Term: ret(nil)},
		&Block{Term: ret(nil)},
	)
	f.Finish()
	var b strings.Builder
	if err := (&File{Functions: []*Function{f}}).WriteDOT(&b); err != nil {
		t.Fatal(err)
	}
	got := b.String()
	for _, want := range []string{
		"digraph cfg {", `label="f()"`, `f0_b0 -> f0_b1 [label="true"]`, `f0_b0 -> f0_b2 [label="false"]`,
		`f0_b0 -> f0_b2 [style=dashed]`,
		// The value is quoted once as a string constant and once more as a
		// Graphviz label.
		`\\\"quoted\\\" \\\\ value`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("DOT output lacks %q:\n%s", want, got)
		}
	}
}
