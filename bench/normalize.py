#!/usr/bin/env python3
"""
@file normalize.py
@brief Converts sink-php SARIF, Psalm JSON and Semgrep JSON of one scanned directory into one findings CSV.
@author Santiago Caicedo

Output columns: tool, cwe, rule, file, line, end_line, trace.
cwe is one of the seven classes sink-php covers (22, 78, 79, 89, 94, 98, 502)
or "out" when the rule reports another kind of weakness. file is relative to
the scanned directory. trace lists the steps of the reported flow as file:line,
separated by spaces; it is empty when the tool gives none.
"""

import argparse
import csv
import json
import os
import sys

SINK_PHP_CLASSES = {
    "php/sql-injection": "89",
    "php/reflected-xss": "79",
    "php/command-injection": "78",
    "php/file-inclusion": "98",
    "php/path-traversal": "22",
    "php/code-injection": "94",
    "php/unsafe-deserialization": "502",
}

# Psalm issue types of the seven classes. TaintedTextWithQuotes is Psalm's
# HTML taint for values that may hold quotes (attribute context), so it is XSS.
PSALM_CLASSES = {
    "TaintedHtml": "79",
    "TaintedTextWithQuotes": "79",
    "TaintedSql": "89",
    "TaintedShell": "78",
    "TaintedInclude": "98",
    "TaintedFile": "22",
    "TaintedEval": "94",
    "TaintedCallable": "94",
    "TaintedUnserialize": "502",
}

# Semgrep rules mapped by what their sinks are, not by their CWE metadata:
# several registry rules carry a CWE that does not match their sinks
# (exec-use says CWE-94, eval-use says CWE-78, tainted-filename says CWE-918
# but its sinks are file functions, extract-user-data says CWE-502 but it
# reports extract()). Rules not listed here are out of scope.
SEMGREP_CLASSES = {
    "php.lang.security.injection.tainted-sql-string.tainted-sql-string": "89",
    "php.doctrine.security.audit.doctrine-orm-dangerous-query.doctrine-orm-dangerous-query": "89",
    "php.laravel.security.laravel-sql-injection.laravel-sql-injection": "89",
    "php.laravel.security.laravel-api-route-sql-injection.laravel-api-route-sql-injection": "89",
    "php.laravel.security.laravel-unsafe-validator.laravel-unsafe-validator": "89",
    "php.lang.security.injection.echoed-request.echoed-request": "79",
    "php.lang.security.injection.printed-request.printed-request": "79",
    "php.lang.security.injection.tainted-exec.tainted-exec": "78",
    "php.lang.security.tainted-exec.tainted-exec": "78",
    "php.lang.security.exec-use.exec-use": "78",
    "php.lang.security.backticks-use.backticks-use": "78",
    "php.lang.security.file-inclusion.file-inclusion": "98",
    "php.lang.security.injection.tainted-filename.tainted-filename": "22",
    "php.lang.security.eval-use.eval-use": "94",
    "php.lang.security.assert-use.assert-use": "94",
    "php.lang.security.injection.tainted-callable.tainted-callable": "94",
}


def relative(path, root):
    """Returns path relative to the scanned directory, accepting absolute paths and container paths."""
    path = path.replace("\\", "/")
    for prefix in (root.rstrip("/") + "/", "/work/src/"):
        if path.startswith(prefix):
            return path[len(prefix):]
    if path.startswith("./"):
        return path[2:]
    return path


def from_sink_php(path, root):
    """Yields normalized findings from a sink-php SARIF file."""
    with open(path, encoding="utf-8") as fh:
        sarif = json.load(fh)
    for run in sarif.get("runs", []):
        for res in run.get("results", []):
            loc = res["locations"][0]["physicalLocation"]
            region = loc.get("region", {})
            steps = []
            for flow in res.get("codeFlows", []):
                for thread in flow.get("threadFlows", []):
                    for step in thread.get("locations", []):
                        pl = step["location"]["physicalLocation"]
                        steps.append("%s:%d" % (relative(pl["artifactLocation"]["uri"], root),
                                                pl.get("region", {}).get("startLine", 0)))
            rule = res["ruleId"]
            yield {
                "tool": "sink-php",
                "cwe": SINK_PHP_CLASSES.get(rule, "out"),
                "rule": rule,
                "file": relative(loc["artifactLocation"]["uri"], root),
                "line": region.get("startLine", 0),
                "end_line": region.get("endLine", region.get("startLine", 0)),
                "trace": " ".join(steps),
            }


def from_psalm(path, root):
    """Yields normalized findings from Psalm's JSON report, keeping only taint issues."""
    with open(path, encoding="utf-8") as fh:
        issues = json.load(fh)
    for issue in issues:
        kind = issue.get("type", "")
        if not kind.startswith("Tainted"):
            continue
        steps = ["%s:%d" % (relative(step.get("file_path", step.get("file_name", "")), root),
                            step.get("line_from", 0))
                 for step in issue.get("taint_trace") or [] if isinstance(step, dict)]
        yield {
            "tool": "psalm",
            "cwe": PSALM_CLASSES.get(kind, "out"),
            "rule": kind,
            "file": relative(issue.get("file_path", issue["file_name"]), root),
            "line": issue["line_from"],
            "end_line": issue.get("line_to", issue["line_from"]),
            "trace": " ".join(steps),
        }


def from_semgrep(path, root):
    """Yields normalized findings from Semgrep's JSON report."""
    with open(path, encoding="utf-8") as fh:
        report = json.load(fh)
    for res in report.get("results", []):
        rule = res["check_id"]
        # Rules loaded from a local file get the directory name as a prefix.
        if ".php." in "." + rule:
            rule = rule[rule.index("php."):]
        yield {
            "tool": "semgrep",
            "cwe": SEMGREP_CLASSES.get(rule, "out"),
            "rule": rule,
            "file": relative(res["path"], root),
            "line": res["start"]["line"],
            "end_line": res["end"]["line"],
            "trace": "",
        }


def main():
    """Parses arguments, reads the three reports and writes the findings CSV."""
    parser = argparse.ArgumentParser(description=__doc__.strip().splitlines()[1])
    parser.add_argument("--root", required=True, help="directory that was scanned")
    parser.add_argument("--sink-php", required=True)
    parser.add_argument("--psalm", required=True)
    parser.add_argument("--semgrep", required=True)
    parser.add_argument("-o", "--output", required=True)
    args = parser.parse_args()

    root = os.path.abspath(args.root)
    rows = []
    rows.extend(from_sink_php(args.sink_php, root))
    rows.extend(from_psalm(args.psalm, root))
    rows.extend(from_semgrep(args.semgrep, root))
    rows.sort(key=lambda r: (r["tool"], r["cwe"], r["file"], r["line"], r["rule"], r["trace"]))

    fields = ["tool", "cwe", "rule", "file", "line", "end_line", "trace"]
    with open(args.output, "w", newline="", encoding="utf-8") as fh:
        writer = csv.DictWriter(fh, fieldnames=fields)
        writer.writeheader()
        writer.writerows(rows)
    print("normalize: %d findings written to %s" % (len(rows), args.output), file=sys.stderr)


if __name__ == "__main__":
    main()
