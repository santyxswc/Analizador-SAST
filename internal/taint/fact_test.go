/*
 * @file fact_test.go
 * @brief Property tests for the join of states: the laws the dataflow solver relies on to reach a fixpoint.
 * @author Santiago Caicedo
 */

package taint

import (
	"fmt"
	"math/rand"
	"sort"
	"strings"
	"testing"

	"github.com/santyxswc/sink-php/internal/domain"
	"github.com/santyxswc/sink-php/internal/ir"
)

// randomState builds a small state out of a few variables, fields, origins,
// kinds and guards, so that two random states often overlap.
func randomState(r *rand.Rand) state {
	fact := func() fact {
		var f fact
		for n := r.Intn(3); n > 0; n-- {
			label := []int{labelSource, labelThis, labelParam, labelParam + 1}[r.Intn(4)]
			it := item{label: label, kinds: Kinds(1 + r.Intn(7))}
			if label == labelSource {
				line := 1 + r.Intn(3)
				it.from = origin{path: "a.php", span: ir.Span{Start: domain.Position{Line: line, Column: 1}}}
			}
			f = join(f, fact{it})
		}
		return f
	}
	st := state{}
	for _, key := range []string{"$a", "$b", "t0", "c:app::v", wildKey} {
		if r.Intn(2) == 0 {
			continue
		}
		c := cell{whole: fact()}
		for _, name := range []string{"[k", "->p"} {
			if r.Intn(3) == 0 {
				c = c.withField(name, fact(), false)
			}
		}
		if !c.empty() {
			st[key] = c
		}
	}
	for _, key := range []string{"g:$a", "g:$b[0]", `g:$_GET["x"]`} {
		if k := Kinds(r.Intn(8)); k != 0 && r.Intn(2) == 0 {
			st[key] = guardCell(k)
		}
	}
	return st
}

// render prints a state in a canonical form: what the analysis can tell
// apart, without the provenance, which the first value to arrive keeps.
func render(st state) string {
	var keys []string
	for k := range st {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	show := func(f fact) string {
		var items []string
		for _, it := range f {
			items = append(items, fmt.Sprintf("%d@%d=%b", it.label, it.from.span.Start.Line, it.kinds))
		}
		sort.Strings(items)
		return strings.Join(items, ",")
	}
	var b strings.Builder
	for _, k := range keys {
		c := st[k]
		fmt.Fprintf(&b, "%s{%s", k, show(c.whole))
		fields := append([]fieldFact(nil), c.fields...)
		sort.Slice(fields, func(i, j int) bool { return fields[i].name < fields[j].name })
		for _, ff := range fields {
			// A field reads as itself joined with the whole value, so
			// one that adds nothing to the whole is no different from
			// one that is not there.
			if read := show(join(c.whole, ff.f)); read != show(c.whole) {
				fmt.Fprintf(&b, " %s:%s", ff.name, read)
			}
		}
		b.WriteString("} ")
	}
	return b.String()
}

func TestJoinOfStatesIsALatticeJoin(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	joined := func(a, b state) state {
		out, _ := joinStates(a, b)
		return out
	}
	for i := 0; i < 5000; i++ {
		a, b, c := randomState(r), randomState(r), randomState(r)

		if again, changed := joinStates(a, a); changed || render(again) != render(a) {
			t.Fatalf("not idempotent:\n a      %s\n a ⊔ a  %s", render(a), render(again))
		}
		ab, ba := joined(a, b), joined(b, a)
		if render(ab) != render(ba) {
			t.Fatalf("not commutative:\n a      %s\n b      %s\n a ⊔ b  %s\n b ⊔ a  %s", render(a), render(b), render(ab), render(ba))
		}
		if left, right := joined(ab, c), joined(a, joined(b, c)); render(left) != render(right) {
			t.Fatalf("not associative:\n a %s\n b %s\n c %s\n (a ⊔ b) ⊔ c  %s\n a ⊔ (b ⊔ c)  %s", render(a), render(b), render(c), render(left), render(right))
		}
		// Joining again what is already in adds nothing: this is what
		// makes the solver stop.
		if _, changed := joinStates(ab, a); changed {
			t.Fatalf("a ⊔ b changes when a is joined again:\n a      %s\n b      %s\n a ⊔ b  %s", render(a), render(b), render(ab))
		}
		if _, changed := joinStates(ab, b); changed {
			t.Fatalf("a ⊔ b changes when b is joined again:\n a      %s\n b      %s\n a ⊔ b  %s", render(a), render(b), render(ab))
		}
	}
}
