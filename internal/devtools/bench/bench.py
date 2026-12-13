"""Run the M5 benchmark from a checkout. See docs/BENCHMARKS.md."""

import argparse
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys
import tempfile

from cases import cases


ROOT = Path(__file__).resolve().parents[3]
MODULES = {"tools": "golang.org/x/tools@v0.54.0", "mod": "golang.org/x/mod@v0.44.0"}


def run(cmd, cwd, allowed=(0,)):
    p = subprocess.run(cmd, cwd=cwd, capture_output=True, text=True, encoding="utf-8")
    if p.returncode not in allowed or p.stderr.strip():
        raise RuntimeError(f"{cmd} exited {p.returncode}\n{p.stderr}\n{p.stdout}")
    return p.stdout


def module(repo, tmp):
    if repo == "repo":
        return ROOT
    if repo == "fixture":
        return ROOT / "testdata/fixture"
    # Copy only into a fresh temporary directory. Leave the module cache read-only.
    info = json.loads(run(["go", "mod", "download", "-json", MODULES[repo]], tmp))
    return shutil.copytree(info["Dir"], tmp / repo, copy_function=shutil.copyfile,
                           ignore=shutil.ignore_patterns("gopls") if repo == "tools" else None)


def baseline(root, step):
    if step[0] == "read":
        _, path, start, end = step
        lines = (root / path).read_text(encoding="utf-8").splitlines(keepends=True)
        if not 1 <= start <= end <= len(lines):
            raise ValueError(step)
        return "".join(lines[start - 1:end])
    return run(["rg", "--no-config", "-nH", "--no-heading", "--sort", "path",
                "--path-separator", "/", "-g", "*.go", "-g", "!**/testdata/**",
                "-g", "!examples/bookshop/**", "-g", "!examples/login/**",
                "-g", "!examples/checkout/**", *step[1:]], root, (0, 1))


def facts(case, text):
    """Extract just the requested facts. Preserve duplicates and dispatch markers."""
    lines = text.splitlines()
    if case.tool == "search":
        return [loc for name, loc in re.findall(r"^func (\S+) +(\S+)", text, re.M)
                if name == case.target]
    if case.tool == "implements":
        return [line.split()[0] for line in lines if line.startswith("  ")]
    if case.tool == "trace":
        result = []
        for line in lines[2:]:
            prefix = "".join(k + ":" for k in ("dyn", "ref", "iface") if f"[{k}]" in line)
            result.append(prefix + line.split()[0])
        return result
    if case.tool == "impact":
        answer = []
        labels = {"direct": "direct", "transitive": "transitive",
                  "tests to run": "test", "test helpers": "helper"}
        for line in lines[1:]:
            key, values = line.split(":", 1)
            key = key.split(" (")[0]
            if key in labels and not values.startswith(" none"):
                answer.extend(labels[key] + ":" + v for v in values.strip().split(", "))
        return answer
    if case.tool == "package":
        answer = []
        for line in lines:
            m = re.match(r"(interfaces|structs|types|funcs|vars|consts) \((\d+)\): (.*)", line)
            if not m:
                continue
            kind, count, body = m.groups()
            if kind in ("structs", "interfaces"):
                names = re.findall(r"(\w+)(?:\[[^]]+\])?\{[^}]*\}", body)
            else:
                names = re.findall(r"(?:^|; )(\w+)", body)
            if len(names) != int(count):
                raise ValueError(line)
            answer.extend(names)
        return answer
    raise ValueError(case.tool)


def check(case, evidence, response):
    got = facts(case, response)
    if sorted(got) != sorted(case.expected):
        raise ValueError(f"{case.target}: expected {case.expected}, got {got}\n{response}")
    # Grep returns evidence, not a structured answer. Catch stale read windows
    # and missing candidates. Receiver, package and flow still need manual review.
    for fact in case.expected:
        name = fact.split(".")[-1]
        pattern = rf"\b{re.escape(name)}\b"
        if case.tool == "search":
            pattern = re.escape(fact) + ":func " + case.args["query"] + r"\b"
        if not re.search(pattern, evidence):
            raise ValueError(f"{case.target}: no grep/read evidence for {fact}")


def scripted(binary, questions, roots, tmp, show):
    import tiktoken
    enc = tiktoken.get_encoding("o200k_base")
    rows = []
    print("module\ttool\ttarget\tsteps\tgrep\tgraph")
    for case in questions:
        root = roots[case.repo]
        steps = [baseline(root, s) for s in case.steps]
        output = run([binary, "call", "-C", root, "--index-dir", tmp / ("index-" + case.repo),
                      case.tool, json.dumps(case.args)], tmp)
        if show:
            for step, result in zip(case.steps, steps):
                print(step, result, sep="\n")
            print(case.tool, case.args, output, sep="\n")
        check(case, "\n".join(steps), output)
        a = sum(len(enc.encode_ordinary(s)) for s in steps)
        b = len(enc.encode_ordinary(output))
        rows.append((a, b))
        print(case.repo, case.tool, case.target, len(steps), a, b, sep="\t")
    a, b = map(sum, zip(*rows))
    print(f"Total {a} vs {b} ({a/b:.2f}x), graph wins {sum(x > y for x, y in rows)}/{len(rows)}")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--show", action="store_true", help="print every script step and result")
    parser.add_argument("--repo", choices=["repo", "fixture", *MODULES])
    parser.add_argument("--tool", choices=["search", "trace", "implements", "package", "impact"])
    parser.add_argument("--claude", metavar="EXE", help="run live, metered A/B instead of scripts")
    parser.add_argument("--model", default="sonnet")
    args = parser.parse_args()
    with tempfile.TemporaryDirectory() as d:
        tmp = Path(d).resolve()
        binary = tmp / ("graph.exe" if os.name == "nt" else "graph")
        subprocess.run(["go", "build", "-o", binary, "./cmd/..."], cwd=ROOT, check=True)
        product = run([binary, "version"], tmp).split()[0]
        questions = [q for q in cases(product) if (not args.repo or q.repo == args.repo)
                     and (not args.tool or q.tool == args.tool)]
        if args.claude:
            from headless import compare, isolate
        roots = {}
        for repo in dict.fromkeys(q.repo for q in questions):
            roots[repo] = module(repo, tmp)
            if args.claude:
                roots[repo] = isolate(roots[repo], repo, tmp)
            run([binary, "index", "--index-dir", tmp / ("index-" + repo), roots[repo]], tmp)
        if args.claude:
            compare(args.claude, args.model, binary, questions, roots, tmp)
        else:
            scripted(binary, questions, roots, tmp, args.show)


if __name__ == "__main__":
    try:
        main()
    except RuntimeError as err:
        sys.exit(str(err))
