"""Offline checks for the benchmark answer and usage accounting."""

import json
import unittest

from bench import check
from cases import cases
from headless import BASE, MCP, USAGE, parse_trial, summary


CASES = {(q.repo, q.tool): q for q in cases("testbin")}


class ScriptTest(unittest.TestCase):
    def test_grid(self):
        self.assertEqual(set(CASES), {
            (repo, tool) for repo in ("repo", "fixture", "tools", "mod")
            for tool in ("search", "trace", "implements", "package", "impact")
        })

    def test_dispatch(self):
        case = CASES["fixture", "trace"]
        text = ("callers of cmd/demo.smaller (depth 1)\ncmd/demo.smaller\n"
                "  cmd/demo.pick  cmd/demo/values.go:7 [dyn]\n"
                "  cmd/demo.smallest  cmd/demo/values.go:18 [ref]\n")
        check(case, "pick smallest", text)
        for changed in (text.replace("[dyn]", ""), text.replace("[ref]", "[dyn]"),
                        text + "  cmd/demo.extra  foo.go:10\n"):
            with self.assertRaises(ValueError):
                check(case, "pick smallest", changed)
        with self.assertRaises(ValueError):
            check(case, "pick", text)

    def test_location(self):
        case = CASES["fixture", "search"]
        text = "func shapes.SumAreas  shapes/sum.go:6  [S Shape](xs []S) float64"
        check(case, "shapes/sum.go:6:func SumAreas", text)
        with self.assertRaises(ValueError):
            check(case, "shapes/sum.go:60:func SumAreas", text)


class LiveTest(unittest.TestCase):
    def trial(self, enabled, answer, tools=None):
        if tools is None:
            tools = BASE | MCP if enabled else BASE
        events = [
            dict(type="system", subtype="init", model="test", tools=list(tools)),
            dict(type="assistant", message={"content": [
                dict(type="tool_use", name="mcp__graph__search" if enabled else "Grep")]}),
            dict(type="result", result=answer, usage=dict(zip(USAGE, (1, 2, 3, 4)))),
        ]
        return parse_trial(events, CASES["fixture", "search"], enabled)

    def test_paired_usage(self):
        answer = json.dumps(["shapes/sum.go:6"])
        pair = {arm: self.trial(arm, answer) for arm in (False, True)}
        for bad in ("not JSON", '["shapes/sum.go:7"]', '["shapes/sum.go:6","extra"]'):
            stats = summary([pair, {False: self.trial(False, bad), True: pair[True]}])
            self.assertEqual(stats["both_correct"], 1)
            self.assertEqual(stats["mcp"]["used_graph"], 2)
            self.assertEqual(stats["baseline"]["correct"], 1)
            self.assertEqual(stats["mcp"]["paired_correct_usage"], dict(zip(USAGE, (1, 2, 3, 4))))
            self.assertEqual(stats["baseline"]["all_usage"]["cache_read_input_tokens"], 6)

    def test_invalid_trial(self):
        with self.assertRaises(RuntimeError):
            self.trial(False, "[]", BASE | MCP)
        with self.assertRaises(RuntimeError):
            self.trial(True, "[]", BASE)
        with self.assertRaises(RuntimeError):
            parse_trial([dict(type="result", is_error=True, api_error="no_credential")],
                        CASES["fixture", "search"], False)
