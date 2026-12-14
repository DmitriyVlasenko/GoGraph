package index

import (
	"errors"
	"fmt"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"golang.org/x/tools/go/packages"

	"github.com/DmitriyVlasenko/GoGraph/internal/graph"
)

// loadMode is what Build asks go/packages for. There is no NeedDeps:
// dependencies come from export data, and only module packages are
// type-checked from source.
const loadMode = packages.NeedName | packages.NeedFiles | packages.NeedSyntax |
	packages.NeedTypes | packages.NeedTypesInfo | packages.NeedImports |
	packages.NeedModule | packages.NeedForTest

// maxErrors caps how many load errors a Report keeps verbatim.
const maxErrors = 20

// Report describes one Build.
type Report struct {
	Module     string   // module path, e.g. "example.com/fixture"
	Root       string   // absolute module root directory
	Packages   int      // module packages extracted (an external test package counts separately)
	Files      []string // compiled Go files plus go.mod/go.sum, slash paths relative to Root
	Ignored    []string // Go files excluded by build constraints, tracked for staleness
	Errors     []string // load and type errors, at most maxErrors
	ErrorCount int      // total number of load and type errors
	Unresolved int      // uses of module symbols that have no node (e.g. after type errors)
	// UnresolvedSample holds up to maxErrors distinct QNames behind Unresolved.
	UnresolvedSample []string

	Dynamic DynamicStats // modeled gRPC dispatch and dynamic calls resolved by SSA + VTA

	Load, Extract, Implements, DynamicTime time.Duration
}

// Build loads the module containing dir, with its tests, and extracts its
// code graph. Load and type errors do not abort the build: whatever
// type-checked is indexed, and the errors are listed in the Report.
func Build(dir string) (*graph.Graph, *Report, error) {
	root, err := FindModuleRoot(dir)
	if err != nil {
		return nil, nil, err
	}
	rep := &Report{}

	start := time.Now()
	fset := token.NewFileSet()
	cfg := &packages.Config{Mode: loadMode, Dir: root, Tests: true, Fset: fset}
	all, err := packages.Load(cfg, "./...")
	if err != nil {
		return nil, nil, fmt.Errorf("load %s: %w", root, err)
	}
	rep.Load = time.Since(start)

	pkgs := selectPackages(all)
	var mod *packages.Module
	for _, p := range pkgs {
		if p.Module != nil {
			mod = p.Module
			break
		}
	}
	if mod == nil {
		return nil, nil, fmt.Errorf("no Go packages of a module found in %s", root)
	}
	rep.Module, rep.Root = mod.Path, mod.Dir

	for _, p := range pkgs {
		for _, e := range p.Errors {
			if rep.ErrorCount < maxErrors {
				rep.Errors = append(rep.Errors, e.Error())
			}
			rep.ErrorCount++
		}
	}

	b := newBuilder(fset, mod.Path, mod.Dir, pkgs)
	start = time.Now()
	rpcEdges := b.extract()
	rep.Extract = time.Since(start)
	start = time.Now()
	b.implements()
	rep.Implements = time.Since(start)
	start = time.Now()
	rep.Dynamic = b.dynamic(all) // last: it releases the packages' type info
	rep.Dynamic.Edges += rpcEdges
	rep.DynamicTime = time.Since(start)

	rep.Packages = len(b.pkgNode)
	rep.Unresolved, rep.UnresolvedSample = b.unresolved, b.unresolvedSample
	rep.Files, rep.Ignored = trackedFiles(mod.Dir, pkgs)
	return b.g, rep, nil
}

// FindModuleRoot returns the directory of the go.mod that governs dir.
func FindModuleRoot(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	// Canonical path: resolves symlinks and, on Windows, letter case, which
	// go list would otherwise echo back as given.
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		abs = real
	}
	for d := abs; ; {
		if _, err := os.Stat(filepath.Join(d, "go.mod")); err == nil {
			return d, nil
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		parent := filepath.Dir(d)
		if parent == d {
			return "", fmt.Errorf("%s is not inside a Go module (no go.mod found)", abs)
		}
		d = parent
	}
}

// selectPackages picks exactly one variant of every module package, so each
// file is extracted once:
//   - a package with in-package tests is taken from its test variant
//     "p [p.test]", which also contains the non-test files;
//   - an external test package "p_test [p.test]" is kept as its own package;
//   - synthesized test mains and packages recompiled for some other package's
//     tests are dropped.
func selectPackages(all []*packages.Package) []*packages.Package {
	hasTestVariant := map[string]bool{}
	for _, p := range all {
		if p.ForTest != "" && p.ForTest == p.PkgPath {
			hasTestVariant[p.PkgPath] = true
		}
	}
	var out []*packages.Package
	for _, p := range all {
		switch {
		case p.ForTest == "":
			if isTestMain(p) || hasTestVariant[p.PkgPath] {
				continue
			}
		case p.ForTest == p.PkgPath, p.ForTest+"_test" == p.PkgPath:
		default:
			continue
		}
		out = append(out, p)
	}
	slices.SortFunc(out, func(a, b *packages.Package) int { return strings.Compare(a.PkgPath, b.PkgPath) })
	return out
}

func isTestMain(p *packages.Package) bool {
	return p.Name == "main" && strings.HasSuffix(p.PkgPath, ".test")
}

// isExternalTest reports whether p is an external test package (p_test).
func isExternalTest(p *packages.Package) bool {
	return p.ForTest != "" && p.ForTest+"_test" == p.PkgPath
}

// trackedFiles lists the files whose changes make an index stale.
func trackedFiles(root string, pkgs []*packages.Package) (files, ignored []string) {
	seen := map[string]bool{}
	add := func(dst *[]string, abs string) {
		rel, ok := relPath(root, abs)
		if ok && !seen[rel] {
			seen[rel] = true
			*dst = append(*dst, rel)
		}
	}
	for _, name := range []string{"go.mod", "go.sum"} {
		if _, err := os.Stat(filepath.Join(root, name)); err == nil {
			add(&files, filepath.Join(root, name))
		}
	}
	for _, p := range pkgs {
		for _, f := range p.GoFiles {
			add(&files, f)
		}
		for _, f := range p.IgnoredFiles {
			add(&ignored, f)
		}
	}
	slices.Sort(files)
	slices.Sort(ignored)
	return files, ignored
}

// relPath returns path relative to root with forward slashes, or false if
// path lies outside root (e.g. cgo output in the build cache).
func relPath(root, path string) (string, bool) {
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return filepath.ToSlash(rel), true
}
