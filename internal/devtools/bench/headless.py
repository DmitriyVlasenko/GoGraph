"""Optional paired Claude Code runs. stdout is JSONL with one record per trial."""

import json
import shutil
import subprocess
import sys


BASE = {"Glob", "Grep", "Read"}
MCP = {"mcp__graph__" + name for name in
       "overview search symbol trace implements refs package impact reindex".split()}
USAGE = ("input_tokens", "cache_creation_input_tokens", "cache_read_input_tokens", "output_tokens")


def prompt(case):
    return (
        "Answer using the current Go module. Use the available read-only tools. "
        "Ignore testdata, nested modules and build-excluded files. Include external test "
        "packages. Use module-relative directory paths, suffix the directory with _test "
        "for external test packages, and use the package name at the module root. "
        "Spell qualified names like dir/pkg.Func, dir/pkg.T.M or dir/pkg.(*T).M. "
        "Return only a JSON array of distinct strings, one per answer, with no Markdown. "
        + case.question
    )


def parse_trial(events, case, enabled):
    init = next((e for e in events if e.get("subtype") == "init"), {})
    result = next((e for e in events if e.get("type") == "result"), {})
    if not result or result.get("is_error") or result.get("api_error"):
        raise RuntimeError(f"Claude failed: {result.get('api_error')} {result.get('result')}")
    expected_tools = BASE | MCP if enabled else BASE
    if set(init.get("tools", [])) != expected_tools:
        raise RuntimeError(f"Unexpected tool list: {init.get('tools')}")
    calls = [block["name"] for event in events if event["type"] == "assistant"
             for block in event["message"]["content"] if block["type"] == "tool_use"]
    answer = result["result"]
    try:
        values = json.loads(answer)
    except json.JSONDecodeError:
        values = None
    correct = (isinstance(values, list) and all(isinstance(v, str) for v in values)
               and sorted(values) == sorted(case.expected))
    return dict(repo=case.repo, tool=case.tool, target=case.target, mcp=enabled,
                model=init["model"], calls=calls, answer=answer, correct=correct,
                usage={k: result["usage"][k] for k in USAGE},
                denials=len(result.get("permission_denials", [])))


def trial(exe, model, binary, root, index, case, enabled):
    servers = {}
    if enabled:
        servers["graph"] = dict(command=str(binary), args=["mcp", "--index-dir", str(index), str(root)])
    config = json.dumps({"mcpServers": servers})
    tools = ",".join(sorted(BASE))
    cmd = [exe, "-p", prompt(case), "--model", model, "--no-session-persistence",
           "--restricted", "--disable-slash-commands", "--permission-mode", "dontAsk",
           "--tools", tools, "--allowedTools", tools + (",mcp__graph" if enabled else ""),
           "--strict-mcp-config", "--mcp-config", config, "--output-format", "stream-json", "--verbose"]
    proc = subprocess.run(cmd, cwd=root, capture_output=True, text=True, encoding="utf-8", timeout=300)
    if not proc.stdout.strip():
        raise RuntimeError(f"Claude exited {proc.returncode}: {proc.stderr}")
    record = parse_trial([json.loads(line) for line in proc.stdout.splitlines()], case, enabled)
    proc.check_returncode()
    return record


def compare(exe, model, binary, questions, roots, tmp):
    pairs = []
    for i, case in enumerate(questions):
        pair = {}
        for enabled in (bool(i % 2), not bool(i % 2)):
            record = trial(exe, model, binary, roots[case.repo], tmp / ("index-" + case.repo),
                           case, enabled)
            print(json.dumps(record), flush=True)
            pair[enabled] = record
        if pair[False]["model"] != pair[True]["model"]:
            raise RuntimeError("Model changed within the pair")
        pairs.append(pair)
    print(json.dumps(summary(pairs)), file=sys.stderr)


def summary(pairs):
    both = [p for p in pairs if p[False]["correct"] and p[True]["correct"]]
    stats = {"pairs": len(pairs), "both_correct": len(both)}
    for enabled, arm in [(False, "baseline"), (True, "mcp")]:
        stats[arm] = {
            "correct": sum(p[enabled]["correct"] for p in pairs),
            "used_graph": sum(any(name in MCP for name in p[enabled]["calls"]) for p in pairs),
            "all_usage": {k: sum(p[enabled]["usage"][k] for p in pairs) for k in USAGE},
            "paired_correct_usage": {k: sum(p[enabled]["usage"][k] for p in both) for k in USAGE},
        }
    return stats


def isolate(root, repo, tmp):
    # Keep the answers, local instructions and project MCP registration out
    # of both arms. Preserve embedded assets needed by go list.
    if repo == "repo":
        dest = tmp / repo
        dest.mkdir()
        for file in ("go.mod", "go.sum"):
            shutil.copyfile(root / file, dest / file)
        for directory in ("cmd", "internal"):
            shutil.copytree(root / directory, dest / directory,
                            ignore=shutil.ignore_patterns("bench", "testdata"))
        return dest
    if repo == "fixture":
        return shutil.copytree(root, tmp / repo, ignore=shutil.ignore_patterns("EXPECTED.md"))
    return root
