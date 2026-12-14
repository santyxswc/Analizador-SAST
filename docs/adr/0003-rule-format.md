---
status: accepted
date: 2026-12-14
---

# Describe taint knowledge as YAML models joined to finding rules by taint kind

## Context and Problem Statement

The engine knows how taint moves through code. It does not know which functions introduce untrusted data, which ones are dangerous, or which ones make data safe. That knowledge has to live somewhere, and users must be able to extend it for their own frameworks without rebuilding the tool. A stated goal of the project is that a new weakness class (command injection after SQL injection and XSS, for example) is added without touching Go code.

Which format carries this knowledge, and how is it structured so that it stays correct as it grows?

## Decision Drivers

* A new CWE, a new framework pack or a project-specific sink must be data only.
* The format has to express what real PHP sinks need: an argument position, a receiver class with inheritance, a taint kind. A map from function name to "dangerous" is not enough.
* Rule files are written and reviewed by people, so they need comments and readable diffs.
* A typo must fail at load time with file, line and column. It must never produce a rule that silently matches nothing.
* Rule files can come from a repository under scan, so loading them must be safe on untrusted input.
* One person implements the loader. No embedded pattern language in the first version.

## Considered Options

1. YAML models (sources, sinks, sanitizers, propagators) plus separate finding rules, joined by taint kind
2. Pattern rules in the style of Semgrep
3. Tuple rows in the style of CodeQL models-as-data
4. Annotated PHP stubs in the style of Psalm and Pysa
5. Tables compiled into the binary, as phan-taint-check does
6. The structure of option 1 serialized as JSON

## Decision Outcome

Chosen option: "YAML models plus separate finding rules, joined by taint kind", because it is the only option that keeps a new CWE data-only, stays readable for the people who review rules, and can be implemented without a pattern-matching engine or a second PHP parser.

The format has two layers:

* **Models** state facts about APIs: this argument of this function is a SQL sink, this function removes the `html` kind. They carry no severity and no CWE.
* **Rules** state what counts as a finding: taint of kind `sql` reaching a sink of kind `sql` is `php/sql-injection`, CWE-89. They carry all reporting metadata.

The two meet at the **taint kind**, a name from a closed vocabulary declared in the rule files. CodeQL and Pysa arrived at the same split, and it is what makes a new weakness class a matter of adding one kind, one rule and some models.

```yaml
version: 1

kinds:
  - id: sql
    description: Reaches a SQL interpreter as query text
  - id: html
    description: Reaches an HTML response without escaping

rules:
  - id: php/sql-injection
    kind: sql
    cwe: CWE-89
    security-severity: "8.8"
    message: User-controlled data reaches a SQL query
    help: Pass the value as a bound parameter instead of building the query string.

sources:
  - id: php.superglobals
    variable: [$_GET, $_POST, $_REQUEST, $_COOKIE]

sinks:
  - id: php.mysqli-query
    function: mysqli_query
    arg: 1
    kind: sql
  - id: php.pdo.prepare
    method: { class: PDO, name: prepare }   # the query text is the sink; bound parameters are not
    arg: 0
    kind: sql
  - id: php.echo
    construct: echo
    arg: all
    kind: html

sanitizers:
  - id: php.intval
    function: intval
    removes: all
  - id: php.htmlspecialchars
    function: htmlspecialchars
    from: arg[0]
    removes: [html]                         # does not clear sql

propagators:
  - id: php.sprintf
    function: sprintf
    from: arg[*]
    to: return
```

The decisions inside the format:

* **Taint is a set of kinds.** A source taints for every declared kind unless it lists a subset. A sanitizer removes the kinds it names, or `all`. A sink of kind `k` fires when `k` is still in the set. Kind names follow Psalm's vocabulary where one exists (`sql`, `html`, `shell`, `file`, `ssrf`, `unserialize`), which keeps benchmark comparisons direct.
* **A sink is an argument position.** `arg` is zero-based, as in CodeQL and phan; `all` covers variadic constructs. An optional `param` gives the parameter name so that PHP named arguments resolve for built-in functions.
* **Three matchers.** `function` for global functions, `method` for a class member, `construct` for language constructs that are not calls (`echo`, `print`, `include`, `eval`, `exit`). Names are matched the way PHP resolves them: case-insensitive, leading backslash ignored.
* **Methods match on the receiver type, including subtypes.** `method: { class, name }` applies to the class and everything that extends or implements it. When the receiver type cannot be resolved the model does not match, unless it sets `unknown-receiver: match`. That flag is the precision and recall dial for each model: reasonable for a distinctive name such as `whereRaw`, noisy for `query`. Findings that depend on it are reported with lower confidence.
* **A sanitizer is a propagator that removes kinds.** Both describe a flow `from` one position `to` another; positions are `arg[N]`, `arg[*]`, `receiver` and `return`. Sanitizers default to `from: arg[*]`, `to: return`.
* **What an unmodelled function does is engine policy, not rule data.** The default (taint in, taint out) is set in one place in the engine and documented with the analysis design.
* **Packs are directories.** `rules/php/` and `rules/laravel/` ship with the tool and `--rules` adds more. All files are merged; identifiers must be unique across the merge.
* **Rules are tested next to their fixtures.** A PHP fixture marks the expected sink line with `// expect: <rule-id>` and safe variants with `// ok: <rule-id>`. `sink-php rules test` fails on any difference.

Loading is strict by construction:

* The top-level `version` is required. Unknown versions are rejected.
* Unknown keys and duplicate keys are errors.
* One document per file. Anchors, aliases, merge keys and explicit tags are rejected, which removes alias-expansion attacks and keeps every file self-contained. Files have a size limit.
* The Go loader is the authority: strict typed decoding followed by semantic checks. Every kind is declared, every sink kind has a rule, identifiers are unique, required fields are present, names contain no control characters, and integers are written in plain decimal.
* The format has no boolean fields. Options are named values (`unknown-receiver: match`), which sidesteps YAML's coercion of `yes`, `no` and `on`.
* A JSON Schema (`rules/schema.json`) is published for editors and CI. A test runs the schema and the loader over the same fixtures and fails if their verdicts differ.
* Every error is reported as `file:line:column`. `sink-php rules validate` runs the same checks in CI.

Deliberately not expressible in version 1, each one a known source of false positives or false negatives recorded in the limitations:

* Sanitizers that depend on an argument value (`htmlspecialchars($x, ENT_NOQUOTES)`).
* Validators that make a value safe on one branch (`is_numeric`, `in_array` against a constant list).
* Functions that undo a sanitizer (`html_entity_decode`, `urldecode`).
* Flows into by-reference parameters (`preg_match($p, $s, $matches)`).
* Where the taint came from as a rule condition, which stored XSS needs.
* Quoting context inside a kind (`mysqli_real_escape_string` is only safe inside quotes).
* Disabling or overriding a shipped model from a user pack.

Because `version` is mandatory and unknown keys are errors, each of these can be added later as an explicit schema revision without changing the meaning of existing files.

We rejected "Pattern rules in the style of Semgrep" because matching code patterns needs a pattern engine with metavariables, which is a project of its own, and because syntactic patterns cannot see the receiver type that PHP method sinks depend on.

We rejected "Annotated PHP stubs" because it requires parsing PHP docblocks and stub signatures into a second model of the language, and still cannot describe `echo`.

### Consequences

* Good, because adding CWE-78 is one kind, one rule and a list of sinks. This is tested as a release criterion: the first new CWE must land with no change under `internal/`.
* Good, because reporting metadata lives in one place per weakness class instead of being repeated on every sink.
* Good, because the loader rejects malformed input instead of guessing, and rule files cannot execute code, read files or open connections.
* Good, because the kind vocabulary can later split a kind (`sql` into quoted and unquoted) without changing the format.
* Bad, because a sink that needs a code shape rather than a call (a query built in a specific loop, say) cannot be written as a rule. Those cases need engine support.
* Bad, because method models are only as good as receiver type resolution. Untyped legacy code leans on `unknown-receiver: match` and pays for it in false positives.
* Bad, because seven useful modelling features are postponed, and until they arrive some real sanitizers are modelled too generously or not at all.

### Confirmation

* The schema, the strict loader and the semantic checks each have tests with one failing file per rule above; every test asserts the reported line and column.
* The loader is a fuzz target: arbitrary bytes must produce a value or an error, never a panic or a hang.
* `sink-php rules validate` and `sink-php rules test` run in CI over the shipped packs.
* The data-only claim is confirmed when the first post-1.0 CWE is merged without touching Go code.

## Pros and Cons of the Options

### YAML models plus finding rules, joined by kind

* Good, because CodeQL (models versus queries) and Pysa (models versus `rules` in `taint.config`) use the same split for their shipped model sets.
* Good, because YAML allows comments, and a rule file is as much documentation as configuration.
* Neutral, because YAML's implicit typing and alias expansion are real hazards; they are closed by typed decoding, the restrictions above and the schema, at the cost of a stricter dialect than YAML itself.
* Bad, because the format is ours: nobody arrives knowing it, and existing rule sets cannot be imported.

### Pattern rules in the style of Semgrep

* Good, because it is the best known rule format in the field and can match arbitrary code shapes.
* Good, because rule tests with `ruleid:` and `ok:` annotations are a proven workflow, which this project borrows.
* Bad, because it requires a pattern-matching engine over PHP syntax with metavariables and ellipses.
* Bad, because receiver matching is syntactic: the published PHP rules match `$MYSQLI->real_escape_string(...)` on any receiver and literal call chains for Laravel.
* Bad, because one rule is one vulnerability class, so sanitizer scope equals rule scope and shared models are repeated across rules.

### Tuple rows in the style of CodeQL models-as-data

* Good, because it is compact and easy to generate, and its access paths (`Argument[0]`, `ReturnValue`) and subtype flag are the right concepts; this format adopts both.
* Bad, because positional columns are unreadable in review and a swapped column is a silent error.
* Neutral, because CodeQL now prefers JSON over YAML for these files for performance; rule volume here is orders of magnitude smaller.

### Annotated PHP stubs in the style of Psalm and Pysa

* Good, because signatures, parameter names and types come for free and PHP developers can read them.
* Good, because Psalm's conditional escapes show how far annotations can go.
* Bad, because the tool would need a docblock grammar and a stub loader in addition to its frontend.
* Bad, because constructs that are not functions have no signature to annotate, so they need a second mechanism anyway.

### Tables compiled into the binary

* Good, because it is the least code and the compiler checks it.
* Bad, because every new sink is a release, and users cannot describe their own framework.

### The same structure as JSON

* Good, because JSON has no implicit typing and no aliases, and Pysa and Progpilot use it.
* Bad, because it has no comments and is noisier to edit by hand.
* Neutral, because JSON is a subset of YAML 1.2, so JSON rule files load anyway.

## More Information

The loader is built on `go.yaml.in/yaml/v4`, pinned to an exact version, behind the rules adapter. The library can change without superseding this decision; the strict-loading rules above are the contract.

Neither library evaluated enforces those rules through its strict option alone. Both honour anchors, aliases, merge keys and explicit tags, to the point that a `!!binary` tag base64-decodes into a string field. The loader therefore composes each file into a node tree, rejects every forbidden construct with its position, and only then decodes with unknown fields disallowed. It keeps the tree to position semantic errors.

With that loader in front, both libraries rejected every required case with a line and column. They differ in what hostile input does before the checks run. Measured on 2026-12-14:

| Input | `go.yaml.in/yaml/v4` v4.0.0 | `github.com/goccy/go-yaml` v1.19.2 |
| --- | --- | --- |
| Fuzzing the strict decode for 60 seconds | No findings in 7.3 million executions | Nil-pointer panic after 3 seconds, on the 9-byte input `sinks: ! ` |
| A 60 kB file nested 30,000 levels deep | Rejected with a position, under 20 MiB | Parser exceeded 900 MiB |
| An alias bomb decoded into a generic value | Rejected as excessive aliasing | Accepted, as 1.1 billion leaves by shared reference |
| `1.10` and `010` decoded into a string field | Preserved | Rewritten to `1.1` and `8` |

Version 4.0.0 of the chosen library was six weeks old at the time, which is why it is pinned exactly and why the loader's fuzz target stays in CI.

Formats studied:

* Semgrep taint mode and rule testing: <https://docs.semgrep.dev/writing-rules/data-flow/taint-mode/overview>, <https://docs.semgrep.dev/writing-rules/testing-rules>
* CodeQL library models: <https://codeql.github.com/docs/codeql-language-guides/customizing-library-models-for-java-and-kotlin/>
* Psalm security analysis annotations and taint kinds: <https://psalm.dev/docs/security_analysis/annotations/>
* Pysa models and `taint.config`: <https://pyre-check.org/docs/pysa-basics/>
* Progpilot analysis specification: <https://github.com/designsecurity/progpilot/blob/master/docs/SPECIFY_ANALYSIS.md>
* phan-taint-check-plugin: <https://github.com/wikimedia/mediawiki-tools-phan-SecurityCheckPlugin>
* YAML hazards: <https://ruuda.nl/2023/the-yaml-document-from-hell>
