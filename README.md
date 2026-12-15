# sink-php

**English** | [Español](README.es.md)

Interprocedural taint analysis for PHP and Laravel, shipped as a single Go binary.

The name comes from taint analysis: a *sink* is the dangerous function that untrusted data must never reach.

> **Status: pre-alpha.** The first end-to-end slice works: the scanner walks a project, parses every PHP file and reports request data echoed straight to the response, as text or SARIF. The taint engine is not there yet; the [roadmap](#roadmap) shows what lands in each release.

## Try it

Building needs Go and a C compiler, because the parser is linked through cgo.

```console
$ go build -o sink-php ./cmd/sink-php
$ ./sink-php scan testdata/cases
testdata/cases/xss_direct.php:4:6: Value read from $_GET is written to the HTML response without escaping. [php/reflected-xss]
    echo $_GET['q']; // expect: php/reflected-xss
...
14 findings in 3 files
$ ./sink-php scan --format sarif -o results.sarif --stats path/to/project
```

The exit status is 0 when nothing is reported, 1 when there are findings and 2 when the scan could not run. `--stats` prints how many files were analyzed and how many had syntax the parser could not understand.

## What it is

sink-php is a static analysis (SAST) command-line tool. It follows user-controlled data from where it enters a program (sources) to the dangerous functions it may reach (sinks), across functions and across files, and reports:

- SQL injection (CWE-89)
- Reflected cross-site scripting (CWE-79)

Every finding carries its full trace, from the source through each propagation step to the sink, and is emitted as SARIF so GitHub Code Scanning can display the path.

## Why another analyzer

- CodeQL, the engine behind GitHub's native code scanning, does not support PHP.
- Semgrep Community Edition limits taint tracking to a single function.
- Psalm performs whole-program taint analysis for PHP and is the reference this project is measured against.

sink-php does not claim to be first. Its goals are narrower:

- One binary, with no PHP runtime and no Composer install needed to scan a project.
- A Laravel model that connects controllers to Blade views, so `{!! $name !!}` is traced back to the request that produced it.
- Findings that explain themselves: the whole source-to-sink path, in the terminal and in Code Scanning.
- A reproducible benchmark that publishes where the tool fails, not only where it succeeds.

## How it works

```mermaid
flowchart LR
    A[PHP and Blade files] --> B[Frontend<br/>tree-sitter]
    B --> C[Three-address IR]
    C --> D[CFG per function]
    D --> E[Symbols and<br/>call graph]
    E --> F[Taint engine<br/>summaries and fixpoint]
    R[YAML rules] --> F
    F --> G[Filters<br/>suppressions, baseline, severity]
    G --> H[SARIF, JSON, text]
```

The decisions that shape the analysis:

- **Taint has kinds.** A value is tainted for `sql`, for `html`, or for both. `htmlspecialchars` clears `html` and leaves `sql`; `intval` clears both. A single "sanitized" flag would miss `htmlspecialchars($_GET['q'])` inside a SQL query.
- **Sinks are argument positions.** In `prepare($sql)` the query string is a sink and the bound parameters are not. Prepared statements are not sanitizers: concatenating into `prepare()` is still injection.
- **Function summaries.** Each function is summarized once (which parameter reaches which sink or the return value) and the summary is applied at every call site, bottom-up over the call graph.
- **Blade compiles to PHP.** Templates are lowered to PHP with line numbers preserved and analyzed by the same pipeline. Each view becomes a function whose parameters are the data passed to `view()`.
- **Rules are data.** Sources, sinks and sanitizers live in YAML. Adding a CWE should not require touching the engine.

## Roadmap

| Release | Delivers |
| --- | --- |
| v0.1.0 | End-to-end slice: CLI, tree-sitter parsing, one syntactic rule, SARIF uploaded to Code Scanning |
| v0.2.0 | Three-address IR, control-flow graphs, taint analysis within a function, traces |
| v0.3.0 | Symbol table, call graph, analysis across functions and files |
| v0.4.0 | Laravel sources and sinks, Blade support, controller-to-view flows |
| v0.5.0 | Full SARIF (code flows, severity, fingerprints), suppressions, baseline, GitHub Action |
| v1.0.0 | Benchmark against Psalm and Semgrep CE, regression corpus of real CVEs, signed release |

## Scope of 1.0

In scope:

- CWE-89 and reflected CWE-79.
- PHP 8.x syntax: plain PHP (superglobals, mysqli, PDO) and Laravel (Request, DB and query builder, Blade).
- Analysis across functions and files, with a trace per finding.

Out of scope, and documented as known limitations:

- Stored and second-order XSS, DOM XSS, and escaping that depends on the HTML context (attribute, script, URL).
- `eval`, variable variables (`$$x`), dynamic calls, reflection, `extract()` and includes with a dynamic path.
- Aliasing and references (`&$x`), and path sensitivity beyond simple guards.
- Other frameworks. More CWEs arrive after 1.0 as YAML rules.

sink-php is not sound and does not claim to be. No findings does not mean the code is safe.

## Responsible use

Run sink-php on code you own or are authorized to assess. Reproduce any finding only in your own environment, report it privately to the maintainers, and do not publish details before a fix is available. Testing systems without authorization may be a crime; in Colombia, Ley 1273 de 2009 covers unauthorized access and data interception.

## License

Apache-2.0. See [LICENSE](LICENSE).
