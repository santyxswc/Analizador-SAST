#!/usr/bin/env python3
"""
@file cves.py
@brief Reports which tool finds the flow of each advisory in the vulnerable reproductions of testdata/cves.
@author Santiago Caicedo

Each vulnerable/ directory marks the sink of the advisory with a trailing
comment "expect: <rule>" on the sink line, or "expect-above: <rule>" on the
line after it (the grammar of TestPublishedVulnerabilities in
cmd/sink-php/cli_test.go). A tool reports the flow when one of its findings
has the class of that rule and a line range that includes the marked line.
Findings of the same class on other lines are listed next to the verdict.
"""

import argparse
import csv
import json
import os
import re

RULE_CLASSES = {
    "php/sql-injection": "89",
    "php/reflected-xss": "79",
    "php/command-injection": "78",
    "php/file-inclusion": "98",
    "php/path-traversal": "22",
    "php/code-injection": "94",
    "php/unsafe-deserialization": "502",
}
MARKER = re.compile(r"(expect|expect-above):\s*([a-z0-9/-]+)")
TOOLS = ["sink-php", "psalm", "semgrep"]


def markers(directory):
    """Returns (file, line, class) for every expect marker under directory."""
    out = []
    for base, _, files in os.walk(directory):
        for name in sorted(files):
            path = os.path.join(base, name)
            with open(path, encoding="utf-8", errors="replace") as fh:
                for number, text in enumerate(fh, start=1):
                    for kind, rule in MARKER.findall(text):
                        line = number - 1 if kind == "expect-above" else number
                        out.append((os.path.relpath(path, directory), line, RULE_CLASSES[rule]))
    return out


def main():
    """Prints one row per advisory and writes the verdicts as JSON."""
    parser = argparse.ArgumentParser(description=__doc__.strip().splitlines()[1])
    parser.add_argument("--corpus", required=True, help="testdata/cves")
    parser.add_argument("--results", required=True, help="directory with one findings.csv per advisory")
    parser.add_argument("--json")
    args = parser.parse_args()

    rows, summary = [], {}
    found = {t: 0 for t in TOOLS}
    ids = sorted(d for d in os.listdir(args.corpus) if os.path.isdir(os.path.join(args.corpus, d, "vulnerable")))
    for cve in ids:
        marks = markers(os.path.join(args.corpus, cve, "vulnerable"))
        with open(os.path.join(args.results, cve, "findings.csv"), newline="", encoding="utf-8") as fh:
            findings = list(csv.DictReader(fh))
        summary[cve] = {}
        cells = []
        for tool in TOOLS:
            mine = [f for f in findings if f["tool"] == tool]
            hit = any(f["cwe"] == c and f["file"] == p and int(f["line"]) <= line <= int(f["end_line"])
                      for p, line, c in marks for f in mine)
            others = sorted({"%s:%s" % (f["file"], f["line"]) for f in mine
                             if f["cwe"] in {c for _, _, c in marks}
                             and not any(f["file"] == p and int(f["line"]) <= line <= int(f["end_line"])
                                         for p, line, _ in marks)})
            found[tool] += hit
            summary[cve][tool] = {"reports_flow": hit, "same_class_elsewhere": others}
            cell = "yes" if hit else "no"
            if others:
                cell += " (also " + ", ".join(others) + ")"
            cells.append(cell)
        sink = ", ".join("%s:%d" % (p, line) for p, line, _ in marks)
        cwe = ", ".join(sorted({"CWE-" + c for _, _, c in marks}))
        rows.append([cve, cwe, sink] + cells)

    print("## Flow of the advisory reported at the marked sink (testdata/cves/*/vulnerable)\n")
    print("| Advisory | Class | Marked sink | " + " | ".join(TOOLS) + " |")
    print("|---|---|---|" + "---|" * len(TOOLS))
    for row in rows:
        print("| " + " | ".join(row) + " |")
    print("| Total | | | " + " | ".join("%d / %d" % (found[t], len(rows)) for t in TOOLS) + " |")
    print()

    if args.json:
        with open(args.json, "w", encoding="utf-8") as fh:
            json.dump(summary, fh, indent=2, sort_keys=True)


if __name__ == "__main__":
    main()
