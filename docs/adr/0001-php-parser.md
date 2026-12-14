---
status: accepted
date: 2026-12-14
---

# Parse PHP with the tree-sitter grammar on its C runtime

## Context and Problem Statement

Every stage of the analyzer starts from a syntax tree. The tool is written in Go, PHP is a large language that adds syntax every year, real PHP files mix code with HTML, and the files being scanned are untrusted input that may be incomplete or deliberately malformed.

Where do the syntax trees come from?

## Decision Drivers

* Scanning must not require PHP or Composer on the machine. The tool is a single binary.
* The parser has to follow current PHP syntax (8.4, 8.5) and somebody else should maintain the grammar.
* One unsupported construct must not cost the rest of the file: the parser has to recover and return a tree.
* Every node needs exact byte and line positions.
* Throughput must hold for projects with thousands of files.
* Malformed input must never crash or hang the scanner.
* Build and distribution cost, and the health of the dependency, count against an option.

## Considered Options

1. The tree-sitter PHP grammar on the C runtime, through the official Go bindings
2. The tree-sitter PHP grammar on a pure-Go reimplementation of the runtime
3. A PHP parser written in Go
4. PHP's own parser in a helper process
5. A hand-written parser

## Decision Outcome

Chosen option: "The tree-sitter PHP grammar on the C runtime, through the official Go bindings", because it is the only option that is error-tolerant, current with PHP 8.5 and independent of a PHP installation, and because it held up when measured against real code.

Measured on 2026-12-14 with `github.com/tree-sitter/go-tree-sitter` v0.25.0 and `github.com/tree-sitter/tree-sitter-php` v0.25.2, on an 8-core desktop CPU:

| Measure | Result |
| --- | --- |
| Corpus | laravel/framework and laravel/laravel: 3,248 files, 589,088 lines |
| Files with ERROR or MISSING nodes | 1, a fixture that is invalid on purpose |
| Parse throughput | about 170,000 lines per second on one core, above 800,000 with 16 workers |
| Full walk of every node | adds about 60% to parse time |
| Peak memory | about 50 MB with one worker, about 150 MB with 16 |
| Feature samples | 45 of 45 parse clean, including property hooks and asymmetric visibility (8.4) and the pipe operator (8.5) |
| Build | cgo required; a fully static binary links without warnings; the parser adds about 3 MB |

The grammar used is `LanguagePHP()`, which understands HTML with embedded `<?php ?>` blocks. The package also ships `LanguagePHPOnly()` for fragments without an opening tag.

The measurements also showed what this choice costs. Each cost becomes a rule of the implementation:

* **Nothing from tree-sitter leaves the frontend package.** Trees, nodes, cursors and parsers hold C memory that Go's garbage collector does not manage. Reading a node after its tree was closed crashed the process in three runs out of three, and so did sharing one parser between goroutines; a crash inside C code cannot be recovered. The frontend therefore lowers each file to the IR, which is plain Go data, and closes the tree before returning. Only `internal/adapters/phpfrontend` may import the bindings.
* **One parser per worker,** created and closed by that worker.
* **Node kind and field identifiers are resolved once at start-up.** Three binding functions (`Language.FieldIdForName`, `Language.IdForNodeKind`, `Node.ChildrenByFieldName`) leak about 30 bytes per call, so none of them is called per node.
* **Trees are never retained.** A tree costs about 139 bytes per node, roughly 38 times the size of the source.
* **Parse errors are data, not failures.** tree-sitter always returns a tree and marks what it could not parse with ERROR and MISSING nodes. The lowering turns those subtrees into `opaque` instructions and `--stats` reports them.
* **Positions are converted at the edge.** tree-sitter reports zero-based rows and byte columns; reporters convert to what each output format requires.

Known gaps in the grammar, each one valid PHP that produced an error node in the measurements:

* A property named with a keyword inside simple string interpolation (`"$o->class"`).
* Constructor promotion that starts with `readonly` (`__construct(readonly private int $b)`), and `final` on a promoted parameter.
* The `(void)` cast, `<?= $a, $b ?>`, `declare` with two directives, and a trailing comma in a grouped `use`.
* An `<?xml ?>` prolog, data after `__halt_compiler()`, and identifiers that are not valid UTF-8.

One gap is silent: `"$obj?->q"` in simple interpolation parses as the variable followed by literal text, with no error node. Errors stayed local in every case examined: one error node, the rest of the file intact. A test file pins each gap so that an upstream fix shows up as a test change, and the fixes are worth contributing upstream.

Blade templates are plain text to this grammar. How Blade is handled is a separate decision.

We rejected "A pure-Go reimplementation of the runtime" for now. `github.com/odvcencio/gotreesitter` would remove cgo, manual memory management and the cross-compilation toolchain in one move. The project started in February 2026, is still before 1.0, and bundles an older revision of the PHP grammar with a hand-ported scanner. It was not measured for this decision. It becomes the preferred option when three things hold: a stable release, trees identical to the C runtime over the regression corpus, and no crash under the frontend's fuzz target. The frontend boundary above keeps that switch contained in one package.

We rejected "A PHP parser written in Go" because none is maintained with released support for PHP 8.4. `VKCOM/php-parser` stopped at PHP 8.2 with its last release in June 2022.

We rejected "PHP's own parser in a helper process" because nikic/PHP-Parser, the reference syntax tree for PHP analysis tools, needs PHP and Composer installed wherever the scanner runs, which breaks the single-binary goal.

### Consequences

* Good, because the grammar is maintained by the tree-sitter organization and already covers syntax from PHP 8.5 and proposals for 8.6.
* Good, because a broken or partial file still yields a tree for everything around the problem.
* Good, because throughput is far above what the analysis stages will need; parsing will not be the bottleneck.
* Bad, because cgo is mandatory. `CGO_ENABLED=0` does not build, every target platform needs a C toolchain, and release binaries are built on native runners or with a cross compiler. A container image is the primary distribution for CI.
* Bad, because the memory rules above are enforced by discipline and tests, not by the compiler.
* Bad, because the Go bindings are a weak link. The `v0.25.0` tag that the grammar requires is absent from the upstream repository and is served only by the Go module proxy, and the bindings have had no release since. `go.sum` pins the content, and a `replace` directive to the commit builds without the proxy, at the price of breaking `go install` at a version.
* Bad, because the grammar publishes no statement of which PHP version it tracks. Coverage is whatever the measurements say.

### Confirmation

* An import rule in the linter fails the build if any package other than the frontend imports the bindings.
* CI parses the corpus at a pinned commit and fails if the number of files with error nodes moves from the recorded baseline, or if throughput or peak memory leave their budget.
* The known-gaps test asserts the current behaviour of each construct listed above.
* The frontend is a fuzz target: arbitrary bytes must produce IR or an error within the time and memory budget, never a crash.
* A leak test parses the same file repeatedly and asserts that resident memory stays flat.
* Parsing is bounded by a file-size limit and a time budget. Which cancellation mechanism of the bindings enforces the budget is settled when the frontend is written, since the timeout functions in the current bindings are marked for removal.

## Pros and Cons of the Options

### The tree-sitter PHP grammar on the C runtime

* Good, because it is the reference runtime, shared with editors and code-hosting platforms that run it over arbitrary code.
* Good, because it handles files that mix HTML and PHP.
* Neutral, because the concrete syntax tree is closer to the text than an abstract syntax tree: many children are positional, `<?=` has no echo node, and inline HTML floats as an extra node. The lowering absorbs this once.
* Bad, because of cgo and manual memory management.
* Bad, because every node access crosses from Go into C, at 170 to 460 nanoseconds per node.

### A pure-Go reimplementation of the runtime

* Good, because it builds with `CGO_ENABLED=0`, cross-compiles with plain `go build`, and cannot corrupt memory.
* Good, because it reuses the same grammar, so the lowering would not change.
* Bad, because it is young, and parity with the reference runtime is a claim that has to be verified, not assumed.
* Bad, because its bundled PHP grammar lags the upstream releases.

### A PHP parser written in Go

* Good, because it would give a typed abstract syntax tree with no cgo.
* Bad, because the maintained candidates stop at PHP 8.2 or have no released version.
* Bad, because every PHP release would leave the tool waiting on the parser, or maintaining a fork of it.

### PHP's own parser in a helper process

* Good, because it is the most accurate tree available and is current by definition.
* Bad, because it requires a PHP runtime, and running one on the scanning machine widens the attack surface of a tool that reads untrusted repositories.
* Bad, because each scan pays for process start-up and serialization.

### A hand-written parser

* Good, because there is no dependency and the tree has exactly the shape the lowering wants.
* Bad, because PHP's grammar is large and changes yearly; the work would never end, and none of it is what this project is about.

## More Information

* Official Go bindings: <https://github.com/tree-sitter/go-tree-sitter>
* PHP grammar: <https://github.com/tree-sitter/tree-sitter-php>
* Upstream reports matching the gaps above: <https://github.com/tree-sitter/tree-sitter-php/issues/315>, <https://github.com/tree-sitter/tree-sitter-php/pull/312>
* Thread-safety notes of the runtime: <https://tree-sitter.github.io/tree-sitter/using-parsers/3-advanced-parsing.html>
* Pure-Go runtime under watch: <https://github.com/odvcencio/gotreesitter>
* `VKCOM/php-parser`: <https://github.com/VKCOM/php-parser>
