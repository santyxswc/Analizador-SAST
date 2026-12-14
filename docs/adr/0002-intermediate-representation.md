---
status: accepted
date: 2026-12-14
---

# Lower PHP to a non-SSA three-address IR over basic blocks

## Context and Problem Statement

The taint analysis does not run on the parse tree. Between the tree-sitter frontend and the dataflow solver sits an intermediate representation, and its shape decides how hard every later stage is: how a transfer function is written and tested, how PHP's awkward storage locations are modelled, how a finding gets its source-to-sink trace, and whether a second language frontend can reuse the engine.

What does the analysis run on?

## Decision Drivers

* The analysis is flow-sensitive, tracks taint as a set of kinds, summarizes each function once and must report a full trace for every finding.
* PHP's storage model is the hard part: arrays with value semantics, object properties, references, `global` and `static`, variable variables, `extract()`.
* A transfer function should be small enough to test with a table of cases, one instruction at a time.
* Every instruction must map back to an exact source span for SARIF.
* The core packages (`ir`, `dataflow`, `taint`) must not know PHP syntax; a frontend lowers into them.
* One person builds and debugs it, so the IR has to be readable when printed.

## Considered Options

1. Non-SSA three-address code in basic blocks, with access-path places and single-assignment temporaries
2. Static single assignment (SSA) form
3. A control-flow graph whose nodes hold syntax-tree statements, with no lowering
4. A whole-program dataflow graph built directly over the syntax tree
5. A code property graph in a graph database

## Decision Outcome

Chosen option: "Non-SSA three-address code in basic blocks, with access-path places and single-assignment temporaries", because it handles every PHP storage location with one mechanism, an environment that maps places to taint, and because the two closest precedents, Pixy and Semgrep, made the same choice for the same reasons.

Each PHP function, method, closure and arrow function becomes one IR function. The top-level code of a file becomes a pseudo-function, so a script and a function are analyzed the same way.

```php
$id  = $_GET['id'];
$sql = "SELECT * FROM users WHERE id = $id";
if ($admin) {
    $sql .= " AND active = 1";
}
$db->query($sql);
```

```text
b0:
  $id  = $_GET['id']
  t0   = concat("SELECT * FROM users WHERE id = ", $id)
  $sql = t0
  branch $admin -> b1, b2
b1:
  t1   = concat($sql, " AND active = 1")
  $sql = t1
  jump b2
b2:
  t2   = call method $db->query($sql)
  return
```

The rules of the representation:

* **Three-address instructions.** One operation per instruction, operands are variables, temporaries or constants. Compound assignments are expanded (`.=` becomes a concat and an assignment), and string interpolation becomes one n-ary `concat`.
* **Control flow is in the graph, not in expressions.** `&&`, `||`, `?:`, `??`, `match` and `switch` become branches and joins. The solver's flow sensitivity then covers them with no special cases.
* **Places are access paths.** The left side of a store is a base variable followed by a path of accessors: `$a['x']['y']`, `$o->p`, `C::$p`, `$a[]`. Writes are never routed through temporaries. Semgrep changed its IL to this shape after the alternative failed; its source records that auxiliary variables "would force us to add alias analysis to handle even trivial cases of field sensitivity".
* **Temporaries are assigned exactly once.** Only the variables the programmer wrote are mutable locations that need a join at merge points. Temporaries behave like values, which keeps the environment small and leaves the door open to an SSA pass later.
* **Named variables are not renamed.** There are no phi nodes. The analysis state at each program point is a map from place to taint, and the join at a merge point is the join of the two maps.
* **Calls are one instruction.** A `call` carries the callee kind (function, method, static, dynamic), the receiver, and arguments with their flags (named, spread). `new` is a call that returns the object.
* **Hard features are explicit instructions, not silent omissions.** References become `assign-ref`. `global` and `static` become bindings. A closure is a separate function plus `make-closure` with its captured variables. `include` is an instruction with the path as operand. Variable variables and `extract()` with non-literal arguments become an indirect read or write.
* **Lowering never fails.** A construct the frontend does not understand becomes an `opaque` instruction that keeps its operands and its source span. The analysis applies a conservative rule to it and `--stats` counts it, so coverage is measured instead of assumed.
* **Every instruction carries the source span** of the syntax node it came from.

Three decisions follow from having no def-use chains:

* **Traces come from the analysis state.** Each taint fact records the step that produced it, and a finding walks those links back to the source. Semgrep and phan carry provenance the same way.
* **Summaries are written over parameters.** A function summary states what happens to the taint of each parameter (reaches the return value, reaches a sink, loses these kinds) and is instantiated at each call site. RIPS, Pysa, phan and Semgrep all summarize this way.
* **Array keys and property names are kept in the IR even where the first version of the analysis ignores them.** Precision can be raised later without changing the representation.

We rejected "Static single assignment form" because in PHP it covers only the easy part. php-cfg, the one SSA IR for PHP, excludes bound variables (`$this`, statics, closure captures) from SSA and does not resolve variable-variable writes. The PHP engine's own optimizer gives up on SSA for functions with indirect variable access. Progpilot is built on php-cfg and still runs reaching definitions over its own flat opcodes instead of using the phi nodes. None of the PHP taint tools surveyed runs its analysis on SSA. Arrays, properties, globals and references would need a separate memory model either way, so SSA would add a second mechanism rather than replace one.

We rejected "A whole-program dataflow graph over the syntax tree" because its flow sensitivity comes from a full type-inference engine, which this tool does not have, and because one global graph is context-insensitive unless functions are specialized one by one.

### Consequences

* Good, because references, globals, variable variables and `extract()` are all operations on the same environment, so no storage location needs a design of its own.
* Good, because a transfer function handles one instruction and can be tested with a table of before and after states.
* Good, because `dump ir` and `dump cfg` print something a person can read next to the source.
* Good, because the engine never sees PHP syntax. Blade templates, compiled to PHP, and any later frontend lower into the same instructions.
* Bad, because lowering PHP is the largest single piece of frontend work, and every construct in the language needs a decision.
* Bad, because the state is a map per program point, which costs more memory than SSA values on large functions. Block-level states and sharing unchanged entries keep it bounded.
* Bad, because without def-use chains the trace bookkeeping is the analysis's job, and a bug there produces a wrong explanation rather than a wrong finding.
* Bad, because the first version approximates references, exceptional control flow and generators coarsely. Each approximation is listed in the limitations.

### Confirmation

* A verifier checks the invariants on every lowered function: each block ends in exactly one terminator, each temporary is assigned once and before use, every edge has a matching predecessor, every instruction has a span. It runs in the test suite and inside the fuzz target.
* Each construct in the lowering table has a golden test of its printed IR and its CFG.
* `--stats` reports the share of functions lowered without `opaque` instructions, measured on real projects in CI.

## Pros and Cons of the Options

### Non-SSA three-address code in basic blocks

* Good, because Pixy lowers PHP to a "linearized form resembling three-address code" kept as one CFG per function, and Semgrep's IL is a three-address representation with a CFG, also without SSA.
* Good, because it treats named locals, superglobals, properties and array elements uniformly.
* Neutral, because single-assignment temporaries are most of what SSA gives for expression evaluation; the rest can be added as a lifting pass, as Go's `ssa` package does over its naive form, without changing the instruction set.
* Bad, because the dense state is the known cost of this design.

### Static single assignment form

* Good, because taint becomes a property of a definition, a phi node is the join, and walking operands backwards gives the trace for free.
* Good, because Braun's construction builds it straight from the syntax tree, as php-cfg shows.
* Bad, because the cases that matter most for PHP taint are exactly the ones existing SSA implementations exempt or abandon.
* Bad, because a memory model for arrays, properties, globals and references is still required next to it.

### A control-flow graph over syntax-tree statements

* Good, because there is no lowering pass to write; Pysa and RIPS work this way.
* Bad, because every transfer function has to recurse through expressions and handle evaluation order, short-circuiting and side effects itself.
* Bad, because the engine would depend on the syntax of one language.

### A whole-program dataflow graph over the syntax tree

* Good, because a finding is a path in the graph and taint kinds are bit masks added or removed on edges. Psalm shows how well this reports.
* Bad, because Psalm's documentation states the price: by default a function's parameters and return value are tracked once across all call sites, so tainted input to one call can surface at an unrelated safe call.
* Bad, because it has no per-function summaries by construction, which conflicts with the planned solver.

### A code property graph in a graph database

* Good, because syntax, control flow and data dependence are queryable together, which suits interactive vulnerability research.
* Bad, because it requires a graph store and a query layer, far more infrastructure than a single-binary scanner needs.
* Bad, because the published PHP work under-approximates variable variables and links method calls only when the name is unique.

## More Information

The full instruction set, the lowering of each PHP construct and the list of approximations live in `docs/design.md`.

Sources consulted:

* Jovanovic, Kruegel and Kirda, "Pixy: A Static Analysis Tool for Detecting Web Application Vulnerabilities", IEEE S&P 2006: <https://sites.cs.ucsb.edu/~chris/research/doc/oakland06_pixy.pdf>
* Dahse and Holz, "Simulation of Built-in PHP Features for Precise Static Code Analysis", NDSS 2014: <https://www.ndss-symposium.org/wp-content/uploads/2017/09/04_5_0.pdf>
* Backes, Rieck, Skoruppa, Stock and Yamaguchi, "Efficient and Flexible Discovery of PHP Application Vulnerabilities", EuroS&P 2017: <https://mlsec.tu-berlin.de/docs/2017b-eurosp.pdf>
* Semgrep IL and taint engine: <https://github.com/semgrep/semgrep/blob/develop/src/il/IL.ml>, <https://github.com/semgrep/semgrep/blob/develop/src/tainting/Taint.mli>
* php-cfg: <https://github.com/ircmaxell/php-cfg>
* PHP optimizer, SSA construction guard: <https://github.com/php/php-src/blob/master/Zend/Optimizer/dfa_pass.c>
* Progpilot internals: <https://github.com/designsecurity/progpilot/blob/master/docs/DEV.md>
* Psalm taint flow: <https://psalm.dev/docs/security_analysis/taint_flow/>
* Pysa implementation details: <https://pyre-check.org/docs/pysa-implementation-details/>
* Go `ssa` package: <https://pkg.go.dev/golang.org/x/tools/go/ssa>
