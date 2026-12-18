# Contributing

## Prerequisites

- Go, at the version declared in `go.mod`.
- A C compiler (gcc or clang), because the PHP parser is linked through cgo.

## Build and test

```console
$ go build ./cmd/sink-php
$ go test -race ./...
$ go test ./internal/adapters/phpfrontend -run '^$' -fuzz 'FuzzAnalyze$' -fuzztime 20s
```

CI also runs `gofmt`, `go vet`, `golangci-lint` and `govulncheck`. Run `gofmt -l .` and `go vet ./...` before pushing.

There are four fuzz targets: `FuzzAnalyze` (parser, lowering and taint engine on arbitrary PHP) and `FuzzBladeToPHP` in `internal/adapters/phpfrontend`, `FuzzLoad` (rule files) in `internal/adapters/rules`, and `FuzzHarmlessPattern` in `internal/taint`. A change to one of those areas deserves a longer run of its target.

To measure speed on a real program:

```console
$ SINKPHP_CORPUS=/path/to/a/php/project go test ./cmd/sink-php -run '^$' -bench Scan -benchmem
```

## Test cases

Scanner behavior is covered by the entries of `testdata/cases`. Each entry is scanned as its own program: a single PHP file, or a directory for flows that cross files, such as `laravel_app` with its controller and Blade views. Mark each line where a finding is expected with a comment:

```php
echo $_GET['q']; // expect: php/reflected-xss
```

```blade
<p>{!! $bio !!}</p> {{-- expect: php/reflected-xss --}}
```

Use `// expect-above: <rule-id>` when the comment cannot share the line. Every finding must be expected and every expectation must be met, so a safe variant next to each vulnerable one is how false positives are tested. See `cmd/sink-php/cli_test.go` for the details.

Engine behavior that needs many small programs is tested in tables in `internal/taint/engine_test.go`. `TestMetamorphic` writes one flow in many shapes and expects the same answer for each: add a shape there when the engine learns a new construct.

## Rules

Sources, sinks, sanitizers and guards are data in `rules/`. `docs/rules.md` is the reference of the format. Adding a function to a pack needs no Go code: add the entry, add a case under `testdata/cases`, and run `go run ./cmd/sink-php rules validate`.

## Architecture

Design decisions are recorded in `docs/adr/`. Read the relevant record before changing the parser integration, the intermediate representation or the rule format. `docs/design.md` describes the intermediate representation and the analysis as they are implemented, and `docs/threat-model.md` what the tool does with untrusted input.

## Commits and pull requests

- Use [Conventional Commits](https://www.conventionalcommits.org/) (`feat:`, `fix:`, `docs:`, `ci:`, ...).
- Sign your commits.
- Open pull requests against `main`. CI must be green before merging.
- Keep a pull request focused on one change and include tests for it.

Report security problems privately as described in `SECURITY.md`.
