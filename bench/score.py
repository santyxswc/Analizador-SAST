#!/usr/bin/env python3
"""
@file score.py
@brief Scores normalized findings against the DVWA ground truth and prints the comparison tables.
@author Santiago Caicedo

Matching. A location is file:line or file:first-last. A finding matches a
truth entry when its class is one of the entry's classes and either
  * the finding's reported line range overlaps one of the entry's locations, or
  * it overlaps one of the entry's shared sinks and one step of its trace
    falls on one of the entry's locations.
Shared sinks are statements that many flows reach, such as the page renderer
of DVWA; there the trace tells the flows apart. A finding that matches no
truth entry must match an entry of the triage file (same rules, with the
trace column in place of the shared sinks) or it is reported as untriaged.

Counting. Each truth entry counts once per tool, however many findings hit
it. Entries marked low impact are neither true positives nor misses. Each
triage entry counts as one false positive per tool. Precision is
TP / (TP + FP); recall is TP / (entries of high impact).
"""

import argparse
import collections
import csv
import json
import os
import re
import statistics
import sys

CLASSES = ["89", "79", "78", "98", "22", "94", "502"]
CLASS_NAMES = {
    "89": "SQL injection (CWE-89)",
    "79": "XSS (CWE-79)",
    "78": "Command injection (CWE-78)",
    "98": "File inclusion (CWE-98)",
    "22": "Path traversal (CWE-22)",
    "94": "Code injection (CWE-94)",
    "502": "Deserialization (CWE-502)",
}
TOOLS = ["sink-php", "psalm", "semgrep"]


def parse_locations(text):
    """Parses a space-separated list of file:line or file:first-last into (file, first, last) tuples."""
    out = []
    for item in text.split():
        path, _, lines = item.rpartition(":")
        first, _, last = lines.partition("-")
        out.append((path, int(first), int(last or first)))
    return out


def overlaps(path, first, last, locations):
    """Reports whether the line range first..last of path overlaps one of the locations."""
    return any(path == p and first <= b and last >= a for p, a, b in locations)


def on_trace(trace, locations):
    """Reports whether one step of a trace falls on one of the locations."""
    for step in trace:
        path, _, line = step.rpartition(":")
        if overlaps(path, int(line), int(line), locations):
            return True
    return False


def load_truth(path):
    """Loads the ground truth file."""
    entries = []
    with open(path, newline="", encoding="utf-8") as fh:
        for row in csv.DictReader(fh):
            entries.append({
                "id": row["id"],
                "classes": row["cwe"].split("|"),
                "class": row["cwe"].split("|")[0],
                "locations": parse_locations(row["locations"]),
                "shared": parse_locations(row["shared_sinks"]),
                "impact": row["impact"],
                "unit": row["unit"],
                "origin": row["origin"],
            })
    return entries


def load_triage(path):
    """Loads the file of findings judged false positive."""
    entries = []
    with open(path, newline="", encoding="utf-8") as fh:
        for row in csv.DictReader(fh):
            entries.append({
                "id": row["id"],
                "class": row["cwe"],
                "locations": parse_locations(row["locations"]),
                "trace": parse_locations(row["trace"]),
                "reason": row["reason"],
            })
    return entries


def match_truth(finding, truth):
    """Returns the truth entries a finding matches."""
    path, first, last = finding["file"], int(finding["line"]), int(finding["end_line"])
    trace = finding["trace"].split()
    hits = []
    for entry in truth:
        if finding["cwe"] not in entry["classes"]:
            continue
        if overlaps(path, first, last, entry["locations"]):
            hits.append(entry)
        elif overlaps(path, first, last, entry["shared"]) and on_trace(trace, entry["locations"]):
            hits.append(entry)
    return hits


def match_triage(finding, triage):
    """Returns the triage entries a finding matches."""
    path, first, last = finding["file"], int(finding["line"]), int(finding["end_line"])
    trace = finding["trace"].split()
    return [e for e in triage
            if finding["cwe"] == e["class"]
            and overlaps(path, first, last, e["locations"])
            and (not e["trace"] or on_trace(trace, e["trace"]))]


def parse_time(path):
    """Reads wall seconds and peak resident memory in MB from GNU or BusyBox `time -v` output."""
    wall = rss = None
    with open(path, encoding="utf-8") as fh:
        for line in fh:
            line = line.strip()
            if line.startswith("Elapsed (wall clock) time"):
                value = line.rsplit(": ", 1)[1]
                m = re.fullmatch(r"(\d+)m ([\d.]+)s", value)
                if m:
                    wall = int(m.group(1)) * 60 + float(m.group(2))
                else:
                    parts = [float(p) for p in value.split(":")]
                    wall = sum(p * 60 ** i for i, p in enumerate(reversed(parts)))
            elif line.startswith("Maximum resident set size"):
                rss = int(line.rsplit(": ", 1)[1]) / 1024
    return wall, rss


def timings(directory):
    """Returns, per tool, the number of runs and the median wall time and peak memory."""
    out = {}
    if not directory or not os.path.isdir(directory):
        return out
    runs = collections.defaultdict(list)
    for name in sorted(os.listdir(directory)):
        tool = name.split(".")[0]
        runs[tool].append(parse_time(os.path.join(directory, name)))
    for tool, values in runs.items():
        out[tool] = {
            "runs": len(values),
            "wall_s": [v[0] for v in values],
            "peak_mb": [v[1] for v in values],
            "median_wall_s": statistics.median(v[0] for v in values),
            "median_peak_mb": statistics.median(v[1] for v in values),
        }
    return out


def pct(num, den):
    """Formats a ratio as a percentage, or a dash when the denominator is zero."""
    return "%.1f%%" % (100.0 * num / den) if den else "-"


def table(header, rows):
    """Prints a Markdown table."""
    print("| " + " | ".join(header) + " |")
    print("|" + "|".join("---" for _ in header) + "|")
    for row in rows:
        print("| " + " | ".join(str(c) for c in row) + " |")
    print()


def main():
    """Scores every tool, prints the tables and writes the JSON summary and the verdict of each finding."""
    parser = argparse.ArgumentParser(description=__doc__.strip().splitlines()[1])
    parser.add_argument("--truth", required=True)
    parser.add_argument("--triage", required=True)
    parser.add_argument("--findings", required=True)
    parser.add_argument("--times")
    parser.add_argument("--json")
    parser.add_argument("--verdicts")
    args = parser.parse_args()

    truth = load_truth(args.truth)
    triage = load_triage(args.triage)
    with open(args.findings, newline="", encoding="utf-8") as fh:
        findings = list(csv.DictReader(fh))

    tp = {t: set() for t in TOOLS}
    low = {t: set() for t in TOOLS}
    fp = {t: set() for t in TOOLS}
    raw = collections.Counter()
    untriaged = []
    out_of_scope = {t: collections.Counter() for t in TOOLS}
    verdicts = []
    fp_class = {e["id"]: e["class"] for e in triage}

    for f in findings:
        tool = f["tool"]
        if f["cwe"] == "out":
            out_of_scope[tool][f["rule"]] += 1
            continue
        raw[tool] += 1
        hits = match_truth(f, truth)
        if hits:
            for e in hits:
                (tp if e["impact"] == "high" else low)[tool].add(e["id"])
            verdict = "TP" if any(e["impact"] == "high" for e in hits) else "low impact"
            ids = [e["id"] for e in hits]
        else:
            fps = match_triage(f, triage)
            if fps:
                verdict, ids = "FP", [e["id"] for e in fps]
                fp[tool].update(ids)
            else:
                verdict, ids = "untriaged", []
                untriaged.append(f)
        verdicts.append(dict(f, verdict=verdict, entries=" ".join(ids)))

    high = [e for e in truth if e["impact"] == "high"]
    summary = {"tools": {}, "classes": {}, "units": {}, "out_of_scope": {}, "timings": timings(args.times)}

    print("## Totals (seven classes, distinct locations)\n")
    rows = []
    for t in TOOLS:
        n_tp, n_fp = len(tp[t]), len(fp[t])
        misses = len(high) - n_tp
        summary["tools"][t] = {
            "findings": raw[t], "tp": n_tp, "fp": n_fp, "low_impact": len(low[t]),
            "misses": misses, "precision": n_tp / (n_tp + n_fp) if n_tp + n_fp else None,
            "recall": n_tp / len(high) if high else None,
            "tp_entries": sorted(tp[t]), "fp_entries": sorted(fp[t]),
            "missed_entries": sorted(e["id"] for e in high if e["id"] not in tp[t]),
        }
        rows.append([t, raw[t], n_tp, n_fp, len(low[t]), misses,
                     pct(n_tp, n_tp + n_fp), pct(n_tp, len(high))])
    table(["Tool", "Findings", "TP", "FP", "Low impact", "Misses", "Precision", "Recall"], rows)

    print("## Per class (TP / FP / misses; %d truth entries of high impact)\n" % len(high))
    rows = []
    for c in CLASSES:
        entries = [e for e in high if e["class"] == c]
        row = [CLASS_NAMES[c], len(entries)]
        summary["classes"][c] = {"entries": len(entries)}
        for t in TOOLS:
            n_tp = sum(1 for e in entries if e["id"] in tp[t])
            n_fp = sum(1 for i in fp[t] if fp_class[i] == c)
            summary["classes"][c][t] = {"tp": n_tp, "fp": n_fp, "misses": len(entries) - n_tp}
            row.append("%d / %d / %d" % (n_tp, n_fp, len(entries) - n_tp))
        rows.append(row)
    table(["Class", "Entries"] + TOOLS, rows)

    print("## Intended weaknesses detected (module/level units of docs/evaluation.md)\n")
    units = collections.OrderedDict()
    for e in high:
        if e["unit"] != "side":
            units.setdefault(e["unit"], []).append(e["id"])
    rows = []
    for t in TOOLS:
        found = [u for u, ids in units.items() if any(i in tp[t] for i in ids)]
        summary["units"][t] = {"detected": len(found), "total": len(units),
                               "missed": [u for u in units if u not in found]}
        rows.append([t, "%d / %d" % (len(found), len(units)), pct(len(found), len(units)),
                     ", ".join(u for u in units if u not in found) or "-"])
    table(["Tool", "Detected", "Recall", "Missed units"], rows)

    print("## Truth entries and which tool reports them\n")
    rows = []
    for e in truth:
        marks = ["yes" if e["id"] in tp[t] or e["id"] in low[t] else "-" for t in TOOLS]
        rows.append([e["id"], "|".join(e["classes"]), e["impact"], e["origin"]] + marks)
    table(["Entry", "CWE", "Impact", "Origin"] + TOOLS, rows)

    print("## Reported outside the seven classes (not scored; findings per rule)\n")
    rows = []
    for t in TOOLS:
        summary["out_of_scope"][t] = dict(out_of_scope[t])
        for rule, count in sorted(out_of_scope[t].items()):
            rows.append([t, rule, count])
    table(["Tool", "Rule", "Findings"], rows or [["-", "-", 0]])

    if summary["timings"]:
        print("## Time and memory on DVWA (median of runs)\n")
        rows = []
        for t in TOOLS:
            tm = summary["timings"].get(t)
            if tm:
                rows.append([t, tm["runs"], "%.2f s" % tm["median_wall_s"], "%.0f MB" % tm["median_peak_mb"]])
        table(["Tool", "Runs", "Wall time", "Peak RSS"], rows)

    if args.json:
        with open(args.json, "w", encoding="utf-8") as fh:
            json.dump(summary, fh, indent=2, sort_keys=True)
    if args.verdicts:
        with open(args.verdicts, "w", newline="", encoding="utf-8") as fh:
            writer = csv.DictWriter(fh, fieldnames=list(verdicts[0].keys()) if verdicts else ["tool"])
            writer.writeheader()
            writer.writerows(verdicts)

    if untriaged:
        print("score: %d findings match neither the truth nor the triage file:" % len(untriaged), file=sys.stderr)
        for f in untriaged:
            print("  %s %s %s:%s-%s trace=%s" % (f["tool"], f["rule"], f["file"], f["line"], f["end_line"],
                                                  f["trace"]), file=sys.stderr)
        sys.exit(1)


if __name__ == "__main__":
    main()
