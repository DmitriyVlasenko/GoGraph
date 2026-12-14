"""Benchmark questions, hand-checked answers and the complete grep/read scripts."""

from dataclasses import dataclass


@dataclass(frozen=True)
class Case:
    repo: str
    tool: str
    target: str
    args: dict
    question: str
    expected: list[str]
    steps: tuple


def grep(pattern, *paths, flags=()):
    return ("rg", *flags, pattern, *(paths or (".",)))


def read(path, start, end):
    return ("read", path, start, end)


def definition(repo, name, location):
    pkg, fn = name.rsplit(".", 1)
    return Case(repo, "search", name, dict(query=fn, package=pkg, kind="func", limit=1),
                f"Where is {name} declared? Give just relative/path.go:line.",
                [location], (grep(rf"^func {fn}\b", pkg),))


def callers(repo, name, expected, *steps):
    return Case(repo, "trace", name, dict(name=name, direction="in", depth=1, tests=True),
                f"Who calls {name} directly? Include tests. Also list possible function-value "
                "callers with the prefix dyn: and non-call references with ref:.",
                expected.split(), steps)


def implementations(repo, name, expected, *steps):
    return Case(repo, "implements", name, dict(name=name),
                f"Which concrete named types in this module implement {name}? Include tests. "
                "Prefix the qualified name with * only if the pointer is required.",
                expected.split(), steps)


def api(repo, pkg, expected, *reads):
    return Case(repo, "package", pkg, dict(path=pkg),
                f"List exported top-level names in {pkg}, excluding tests and methods. "
                "Use bare names only.",
                expected.split(),
                (grep(r"^((func|type|const|var) [A-Z]\w*|(type|const|var) \()", pkg,
                      flags=("-o", "-g", "!*_test.go")), *reads))


def impact(repo, name, depth, expected, *steps):
    return Case(repo, "impact", name, dict(names=[name], depth=depth),
                f"Which declarations are affected by changing {name} within {depth} reverse "
                "call/reference hops? Include required interface method implementations as "
                "direct hits. Count closures under their enclosing declaration. Prefix each "
                "name with direct: or transitive: for production, test: for runnable tests "
                "and benchmarks at any included depth, or helper: for other test code.",
                expected.split(), steps)


def cases(product):
    yield definition("repo", "internal/render.EstimateTokens", "internal/render/budget.go:14")
    yield callers("repo", "internal/graph.(*Graph).AddNode",
                  " ".join("internal/index.(*builder)." + m for m in
                           "declare declareFields declareFunc declareInterfaceMethods declarePackage "
                           "declareType declareValues errorNode imports nodeFor".split()) +
                  " internal/graph.TestAddNodeIsIdempotentByQName internal/graph.TestSameDisplayNameDifferentIdentity"
                  " internal/graph.shapes internal/query.TestDispatchConfidenceAlongPaths internal/store.sampleGraph",
                  grep(r"\.AddNode\(", flags=("-o",)),
                  grep(r"^func (\([^)]+\) )?\w+", "internal/index/extract.go",
                       "internal/graph/graph_test.go", "internal/query/program_test.go",
                       "internal/store/store_test.go", flags=("-o",)))
    yield implementations("repo", "io.Writer", f"*cmd/{product}.lockedBuffer",
                          grep(r"^func \(.*\) Write\(|^\s+\*?(\w+\.)?(Writer|Buffer)$"),
                          read(f"cmd/{product}/mcp_test.go", 73, 83))
    yield api("repo", "internal/live", "Consumer Event Index Lens LensNode New WaitLimit",
              read("internal/live/lens.go", 26, 29))
    yield impact("repo", "internal/live.(*Lens).Publish", 3,
                 "direct:internal/mcpserver.(*Server).publish transitive:internal/mcpserver.add "
                 "transitive:internal/mcpserver.registerTools transitive:internal/mcpserver.(*Server).MCP "
                 "test:internal/live.TestLensHistoryLiveAndSlowSubscriber test:internal/live.TestLensOffByDefault "
                 "test:internal/viz.TestEventStream",
                 grep(r"\.Publish\("),
                 grep(r"^func (\([^)]+\) )?\w+", "internal/live/lens_test.go", "internal/viz/events_test.go",
                      "internal/mcpserver/lens.go", flags=("-o",)),
                 grep(r"\.publish\(|^func (\([^)]+\) )?\w+|registerTools\(|\badd\(",
                      "internal/mcpserver/tools.go", "internal/mcpserver/server.go", flags=("-o",)))

    yield definition("fixture", "shapes.SumAreas", "shapes/sum.go:6")
    yield callers("fixture", "cmd/demo.smaller", "dyn:cmd/demo.pick ref:cmd/demo.smallest",
                  grep(r"\bsmaller\b"), read("cmd/demo/values.go", 3, 12))
    yield implementations("fixture", "shapes.Shape",
                          "fixture.Measure shapes.Circle *shapes.Square shapes_test.stamp",
                          grep("^type Shape interface", flags=("-A", "4")),
                          grep(r"^func \(.*\) (Area|Perimeter)\(|^\s+(shapes\.)?Shape$"),
                          grep("^package ", "shapes/example_test.go", "fixture.go"))
    yield api("fixture", "shapes",
              "Named Shape Visitor Circle ErrNegative Handle List Registry Square "
              "Depth Drain Largest Map SumAreas Total Walk")
    yield impact("fixture", "shapes.Visitor.Visit", 2,
                 "direct:cmd/demo.(*printer).Visit direct:shapes.Walk test:shapes.TestWalk "
                 "helper:shapes.(*mockVisitor).Visit",
                 grep(r"\bVisit\("), read("shapes/visit.go", 6, 17),
                 grep(r"\bWalk\(", flags=("-B", "2")))

    yield definition("tools", "go/ssa/ssautil.AllFunctions", "go/ssa/ssautil/visit.go:51")
    yield callers("tools", "go/ssa.WriteFunction",
                  "go/ssa.(*Function).WriteTo go/ssa.(*sanity).checkFunction go/ssa_test.logFunction",
                  grep(r"\bWriteFunction\("), read("go/ssa/func.go", 608, 611),
                  read("go/ssa/sanity.go", 510, 523), read("go/ssa/builder_generic_test.go", 846, 849),
                  grep("^package ", "go/ssa/builder_generic_test.go"))
    yield implementations("tools", "go/analysis.Fact",
                          " ".join("*go/analysis/passes/" + t for t in
                                   "ctrlflow.noReturn findcall.foundFact inline.goFixInlineAliasFact "
                                   "inline.goFixInlineConstFact inline.goFixInlineFuncFact modernize.newLike "
                                   "pkgfact.pairsFact printf.isWrapper usesgenerics.featuresFact".split()) +
                          " *go/analysis/checker_test.pkgdeclsFact *go/analysis/internal/checker_test.EmptyFact"
                          " *internal/facts_test.myFact *internal/facts_test.otherFact",
                          grep("^type Fact interface", "go/analysis/analysis.go", flags=("-A", "2")),
                          grep(r"^func \(.*\) AFact\(|^\s+\*?(analysis\.)?Fact$"),
                          grep("^package ", "go/analysis/checker/example_test.go",
                               "go/analysis/internal/checker/checker_test.go", "internal/facts/facts_test.go"))
    yield api("tools", "txtar", "Archive File FS Format Parse ParseFile ErrModified",
              read("txtar/archive.go", 90, 94), read("txtar/fs.go", 35, 38))
    yield impact("tools", "go/callgraph/vta.CallGraph", 2,
                 "direct:cmd/callgraph.doCallgraph transitive:cmd/callgraph.main test:cmd/callgraph.TestCallgraph "
                 "test:go/callgraph/vta.TestVTACallGraph test:go/callgraph/vta.TestVTACallGraphGenerics "
                 "test:go/callgraph/vta.TestVTAPanicMissingDefinitions test:go/callgraph/vta.TestVTAProgVsFuncSet "
                 "test:go/callgraph_test.BenchmarkVTA test:go/callgraph_test.BenchmarkVTA2 "
                 "test:go/callgraph_test.BenchmarkVTA3 test:go/callgraph_test.BenchmarkVTAAlt "
                 "test:go/callgraph_test.BenchmarkVTAAlt2",
                 grep(r"\bvta\.CallGraph\(", flags=("-o",)),
                 grep(r"^func Test\w+|[^.]CallGraph\(", "go/callgraph/vta", flags=("-o", "--max-depth", "1")),
                 grep(r"^package \w+|^func Benchmark\w+", "go/callgraph/callgraph_test.go", flags=("-o",)),
                 grep(r"^func \w+\(|\bdoCallgraph\(", "cmd/callgraph"))

    yield definition("mod", "module.EscapeVersion", "module/module.go:697")
    yield callers("mod", "semver.Canonical",
                  "module.CanonicalVersion module.PseudoVersion semver.Max semver.TestCanonical semver.TestMax",
                  grep(r"\bCanonical\("), read("module/module.go", 648, 650),
                  read("module/pseudo.go", 54, 60), read("semver/semver.go", 148, 151),
                  read("semver/semver_test.go", 62, 65), read("semver/semver_test.go", 210, 217))
    yield implementations("mod", "modfile.Expr",
                          "*modfile.CommentBlock *modfile.FileSyntax *modfile.LParen *modfile.Line "
                          "*modfile.LineBlock *modfile.RParen",
                          grep("^type Expr interface", "modfile", flags=("-A", "9")),
                          grep(r"^func \(.*\) (Span|Comment)\("),
                          grep(r"^\s+Comments$", "modfile/read.go", flags=("-B", "2")))
    yield api("mod", "semver",
              "ByVersion Build Canonical Compare IsValid Major MajorMinor Max Prerelease Sort")
    yield impact("mod", "semver.Prerelease", 2,
                 "direct:module.PseudoVersion direct:module.PseudoVersionBase transitive:module.ZeroPseudoVersion "
                 "test:module.TestInvalidPseudoVersionBase test:module.TestPseudoVersion "
                 "test:module.TestPseudoVersionBase test:semver.TestPrerelease",
                 grep(r"\bPrerelease\("), read("semver/semver_test.go", 111, 114),
                 grep(r"^func \w+|\bPseudoVersion(Base)?\(", "module/pseudo.go", "module/pseudo_test.go",
                      flags=("-o",)),
                 grep(r"\bPseudoVersion(Base)?\(", flags=("-g", "!pseudo*.go")))
