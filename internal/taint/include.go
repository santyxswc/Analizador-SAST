/*
 * @file include.go
 * @brief Flows through include and require: resolution of the included files from the constant parts of the path,
 * and the store of global variables that functions read with "global".
 * @author Santiago Caicedo
 */

package taint

import (
	"path"
	"sort"
	"strings"

	"github.com/santyxswc/sink-php/internal/ir"
)

// maxIncludeTargets bounds how many files one include statement may be
// resolved to. A path so vague that it matches more is left unresolved.
const maxIncludeTargets = 16

// maxPathParts bounds how far the definition of an include path is
// followed through concatenations.
const maxPathParts = 64

// pathPart is one piece of an include path: constant text, or something
// only known at run time.
type pathPart struct {
	text  string
	known bool
}

// pathParts flattens the value of an include path into its pieces,
// following temporaries back to the concatenations that built them.
func pathParts(v ir.Value, defs map[int]*ir.Instr, out []pathPart, budget *int) []pathPart {
	if *budget--; *budget < 0 {
		return append(out, pathPart{})
	}
	switch v := v.(type) {
	case ir.Const:
		if v.Kind == ir.ConstString {
			return append(out, pathPart{text: v.Text, known: true})
		}
	case ir.Place:
		if def := defs[v.ID]; v.IsTemp() && def != nil {
			for _, arg := range def.Args {
				out = pathParts(arg, defs, out, budget)
			}
			return out
		}
	}
	return append(out, pathPart{})
}

// includeTargets returns the top-level code of the files an include
// statement may load.
//
// The path is rarely a plain string: it is built from constants, directory
// names and variables. What the source fixes is used: when the path ends in
// constant text, the files whose path ends the same way; when it ends in a
// variable after a constant directory, the files of that directory. The
// first handles "__DIR__ . '/lib/db.php'", the second handles
// "'pages/' . $page . '.php'" well enough to follow the data. An include
// that fixes nothing is not followed.
func (a *analysis) includeTargets(in *ir.Instr) []*unit {
	if cached, ok := a.eng.includes[in]; ok {
		return cached
	}
	var targets []*unit
	defer func() { a.eng.includes[in] = targets }()
	if len(in.Args) == 0 {
		return nil
	}
	if a.concats == nil {
		a.concats = map[int]*ir.Instr{}
		for _, blk := range a.fn.Blocks {
			for i := range blk.Instrs {
				if def := &blk.Instrs[i]; def.Op == ir.OpConcat && def.Dst != nil && def.Dst.IsTemp() {
					a.concats[def.Dst.ID] = def
				}
			}
		}
	}
	budget := maxPathParts
	parts := pathParts(in.Args[0], a.concats, nil, &budget)

	// The constant text at the end, and whether something unknown follows.
	end := len(parts)
	for end > 0 && !parts[end-1].known {
		end--
	}
	start := end
	for start > 0 && parts[start-1].known {
		start--
	}
	var text strings.Builder
	for _, p := range parts[start:end] {
		text.WriteString(p.text)
	}
	fixed := text.String()
	if fixed == "" {
		return nil
	}
	whole := start == 0 && end == len(parts) // the path is one literal
	tail := end == len(parts)                // the path ends in constant text

	prog := a.eng.prog
	add := func(file *ir.File) {
		if u := prog.byFile[file][0]; u != nil && u != a.u && len(targets) <= maxIncludeTargets {
			targets = append(targets, u)
		}
	}

	if tail {
		// PHP resolves a relative path against the including file first.
		if whole || start > 0 {
			local := path.Join(path.Dir(a.path), fixed)
			if file := prog.paths[local]; file != nil {
				add(file)
				return targets
			}
		}
		suffix := cleanFragment(fixed)
		if suffix == "" {
			return nil
		}
		for _, p := range prog.sortedPaths {
			if p == suffix || strings.HasSuffix(p, "/"+suffix) {
				add(prog.paths[p])
			}
		}
	} else {
		// "dir/" . $name: the files directly inside the directory.
		dir := cleanFragment(fixed)
		if !strings.HasSuffix(dir, "/") {
			return nil
		}
		dir = strings.TrimSuffix(dir, "/")
		for _, p := range prog.sortedPaths {
			if d := path.Dir(p); d == dir || strings.HasSuffix(d, "/"+dir) {
				add(prog.paths[p])
			}
		}
	}
	if len(targets) > maxIncludeTargets {
		targets = nil
	}
	return targets
}

// cleanFragment drops what a path fragment says about where it starts:
// leading slashes and "./" or "../" segments.
func cleanFragment(s string) string {
	for {
		switch {
		case strings.HasPrefix(s, "/"):
			s = s[1:]
		case strings.HasPrefix(s, "./"):
			s = s[2:]
		case strings.HasPrefix(s, "../"):
			s = s[3:]
		default:
			return s
		}
	}
}

// visible returns the part of a state that outlives the code it was
// computed for: variables and static properties, with real taint only.
// Temporaries belong to one function, and taint that stands for a
// function's own inputs means nothing outside it.
func (a *analysis) visible(st state) state {
	out := state{}
	for k, c := range st {
		if k != wildKey && !strings.HasPrefix(k, "$") && !strings.HasPrefix(k, "c:") {
			continue
		}
		if c = c.mapFacts(func(f fact) fact { return f.only(labelSource, a.all) }); !c.empty() {
			out[k] = c
		}
	}
	return out
}

// include handles include and require: the included file runs in the scope
// of the statement, so the variables here are its input and the variables
// it leaves are visible after the statement.
func (a *analysis) include(e *env, in *ir.Instr) {
	for _, t := range a.includeTargets(in) {
		if t.dependents == nil {
			t.dependents = map[*unit]struct{}{}
		}
		t.dependents[a.u] = struct{}{}
		if a.report {
			merged, _ := joinStates(a.entries[t], a.handOver(e.m))
			a.entries[t] = merged
		}
		if merged, grew := joinStates(e.m, a.takeBack(t.exit)); grew {
			e.m, e.owned = merged, true
		}
		if a.report {
			for k := range t.exit {
				a.written[k] = true
			}
		}
	}
}

// handOver returns the state an included file starts from: the variables
// in scope, with their taint marked as brought in by this code.
func (a *analysis) handOver(st state) state {
	out := a.visible(st)
	for k, c := range out {
		out[k] = c.mapFacts(func(f fact) fact {
			marked := make(fact, len(f))
			for i, it := range f {
				if it.from.via == nil {
					it.from.via = a.u
				}
				marked[i] = it
			}
			return marked
		})
	}
	return out
}

// takeBack returns what an included file leaves for this code: the taint
// that started inside the file, and the taint this code brought in itself.
// What other includers brought in is theirs.
func (a *analysis) takeBack(exit state) state {
	out := make(state, len(exit))
	for k, c := range exit {
		c = c.mapFacts(func(f fact) fact {
			var kept fact
			for _, it := range f {
				switch it.from.via {
				case nil:
				case a.u:
					it.from.via = nil
				default:
					continue
				}
				kept = join(kept, fact{it})
			}
			return kept
		})
		if !c.empty() {
			out[k] = c
		}
	}
	return out
}

// own returns the part of a state whose taint did not come in through an
// include.
func own(st state) state {
	out := make(state, len(st))
	for k, c := range st {
		c = c.mapFacts(func(f fact) fact {
			var kept fact
			for _, it := range f {
				if it.from.via == nil {
					kept = append(kept, it)
				}
			}
			return kept
		})
		if !c.empty() {
			out[k] = c
		}
	}
	return out
}

// findWrites collects the variables the function assigns. The top-level
// code of a file hands back to the code that includes it only what it
// wrote, itself or through its own includes: the rest is unchanged, and
// the includer knows it better.
func (a *analysis) findWrites() {
	a.written = map[string]bool{}
	for _, blk := range a.fn.Blocks {
		for i := range blk.Instrs {
			switch in := &blk.Instrs[i]; {
			case in.Op == ir.OpVarWrite:
				a.written[wildKey] = true
			case in.Dst != nil && named(*in.Dst):
				a.written[a.key(*in.Dst)] = true
			}
		}
	}
}

// leaves returns the state the top-level code hands back when it ends.
func (a *analysis) leaves(st state) state {
	out := a.visible(st)
	for k := range out {
		if !a.written[k] {
			delete(out, k)
		}
	}
	return out
}

// sortedUnits returns the units of a set in a stable order.
func sortedUnits(set map[*unit]struct{}) []*unit {
	out := make([]*unit, 0, len(set))
	for u := range set {
		out = append(out, u)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].id < out[j].id })
	return out
}
