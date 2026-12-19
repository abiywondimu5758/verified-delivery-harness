"""Offline checks for the selected Larkspur submission. Python 3.10+."""
import hashlib
import json
import math
import re
from collections import Counter
from datetime import datetime
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
RUN = "01a28f90-61e3-76fa-9e28-5fd1d4d041eb"


def check(condition, message):
    if not condition:
        raise ValueError(message)


def rows(path):
    data = [json.loads(line) for line in (ROOT / path).read_text().splitlines()]
    check(data and all(row["run_id"] == RUN for row in data), path)
    return data


def utc(value):
    base, fraction = value.rstrip("Z").split(".")
    return datetime.fromisoformat(base + "." + (fraction + "000000")[:6] + "+00:00")


def obj(path):
    return json.loads((ROOT / path).read_text())


def git_id(kind, raw):
    return hashlib.sha1(f"{kind} {len(raw)}\0".encode() + raw).hexdigest()


def tree(lines):
    entries = {}
    data = b""
    for line in lines:
        meta, path = line.split("\t")
        mode, _, sha = meta.split()
        data += (mode.lstrip("0") + " " + path).encode() + b"\0" + bytes.fromhex(sha)
        entries[path] = sha
    return git_id("tree", data), entries


releases = rows("ledger/releases.jsonl")
stages = rows("ledger/stages.jsonl")
attempts = rows("ledger/model-attempts.jsonl")
receipts = rows("deliveries/receipts.jsonl")
answers = rows("conversations/interviews.jsonl")
gates = rows("checks/coverage.jsonl")
debrief = (ROOT / "evidence/debrief.txt").read_text()
check([r["version"] for r in releases] == ["1.0.0", "1.1.0"], "release sequence")
check(len(gates) == 2 and len(answers) == 13, "missing gate or answer")
check(obj("evidence/ci.json")["conclusion"] == "success", "historical CI")
blobs = []
for r in releases:
    v, oid, sha = r["version"], r["order_id"], r["commit"]
    proof = obj(f"evidence/git-{v}.json")
    mold = obj(f"molds/{v}.json")
    check(git_id("commit", proof["commit"].encode()) == sha == proof["branch_tip"] == mold["commit"], v)
    check(proof["main_at_review"] == releases[-1]["commit"], "main")
    root, files = tree(proof["tree"])
    check(proof["commit"].startswith("tree " + root + "\n"), "tree")
    if v == "1.1.0":
        check("parent " + releases[0]["commit"] + "\n" in proof["commit"], "ancestry")
    issue_tree, issues = tree(proof["issues"])
    issue = hashlib.sha256(oid.encode()).hexdigest() + ".md"
    check(files["issues"] == issue_tree and proof["issue_path"] == "issues/" + issue, issue)
    check(issues[issue] == git_id("blob", proof["issue_text"].encode()), "issue blob")
    check(RUN in proof["issue_text"] and oid in proof["issue_text"], "issue trace")
    blobs.append(files["program.json"])
    ss = sorted((s for s in stages if s["order_id"] == oid), key=lambda s: s["started_at"])
    check([s["commit"] for s in ss if s["outcome"] == "passed" and s["stage"] == "build-and-gate"] == [sha], "stage commit")
    check(all(s["product_id"] == r["product_id"] for s in ss), "product")
    aa = [a for a in answers if a["order_id"] == oid]
    check(sorted(a["evidence_key"] for a in aa) == mold["interview_keys"], "interview keys")
    gate, = [g for g in gates if g["order_id"] == oid]
    rules = {q["id"]: q for q in gate["requirements"]}
    check(set(rules) == {c["requirement"] for c in gate["checks"]}, "uncovered rule")
    for c in gate["checks"]:
        rule = rules[c["requirement"]]
        check(all(c[k] == rule[k] for k in ("kind", "tools", "status")), c["name"])
        check(c["kind"] in mold["delivery_kinds"], "unknown kind")
    rr = [t for t in receipts if t["version"] == v]
    ms = sorted(t["elapsed_ms"] for t in rr)
    print(v, oid, sha, "interviews", len(aa), "checks", len(gate["checks"]))
    print("  receipts", len(rr), dict(Counter(t["kind"] for t in rr)), "p50/p95/max ms", *[ms[math.ceil(len(ms)*p)-1] for p in (.5,.95,1)])
    print("  first/last", min(t["recorded_at"] for t in rr), max(t["recorded_at"] for t in rr))
    delta = utc(r["acknowledged_at"]) - utc(ss[0]["started_at"])
    print("  discovery start to ack (s)", round(delta.total_seconds(),3))
    for stage in ("plan-discovery", "examine", "build-and-gate", "all"):
        group = [s for s in ss if stage in ("all", s["stage"])]
        print(" ",stage, "pass/fail", sum(s["outcome"]=="passed" for s in group),sum(s["outcome"]=="failed" for s in group), "ms",sum(s["elapsed_ms"] for s in group),"tokens",sum(s["tokens"]["total_tokens"] for s in group))
check(len(set(blobs)) == 1, "reported unchanged program differs")
print("Shared program blob", blobs[0])
check(len(receipts)==len({r["request_id"] for r in receipts})==306,"receipt count")
check(all(r["status"]=="handled" and r["version"] in ("1.0.0","1.1.0") for r in receipts),"receipt shape")
known = [a for a in attempts if a["attempt"]["usage"] is not None]
def usage_key(row, usage):
    return row["order_id"],row["stage"],row["provider"],row["model"],usage["total_tokens"]
check(Counter(usage_key(a,a["attempt"]["usage"]) for a in known)==Counter(usage_key(s,s["tokens"]) for s in stages),"usage reconciliation")
check(all(a["estimated_cost_usd"] is None for a in attempts),"price availability")
check(any(a["attempt"]["http_status"]==503 and any(b["call_id"]==a["call_id"] and b["attempt"]["number"]==2 and b["attempt"]["http_status"]==200 for b in attempts) for a in attempts),"retry")
print("HTTP",Counter(a["attempt"]["http_status"] for a in attempts),"distinct calls",len({a["call_id"] for a in attempts}))
print("Known usage", {k:sum(s["tokens"][k] for s in stages) for k in stages[0]["tokens"]})
asked = re.findall(r"^\d\d:\d\dAsked (.+)$",debrief,re.M)
print("Asked, unique, exported",len(asked),len(set(asked)),len(answers))
check(set(asked)=={a["interview"]["persona_id"]+": "+a["interview"]["question"] for a in answers},"question reconciliation")
misses = re.findall(r"^availability\t(\S+)\t\S+\t(.+)$",debrief,re.M)
print("Availability misses",misses,"with receipt",sorted({m[0] for m in misses}&{r["request_id"] for r in receipts}))
check("Score\n52\n" in debrief and "2 of 42 case(s) correct" in debrief and len(misses)==6,"debrief")
print("PASS — internal evidence checks only")
