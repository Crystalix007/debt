package golang

import (
	"sort"
	"strings"
)

// CallGraph is a deterministic intra-repository call graph over Go function
// declarations. Edges are resolved by name within a package and by import
// path for package-qualified calls. Reachability from entry points determines
// which functions are transitively unreferenced.
type CallGraph struct {
	funcs          map[string]FunctionMetrics
	byPkgName      map[string][]string
	byPkgRecvName  map[string][]string
	byPkgMethod    map[string][]string
	byPkgFunc      map[string][]string
	byPkgPathName  map[string][]string
	edges          map[string]map[string]bool
	roots          map[string]bool
	rootRefs       []rootRef
	interfaceNames map[string]bool
	reachable      map[string]bool
}

type rootRef struct {
	pkgPath string
	pkgName string
	ref     callRef
}

func newCallGraph() *CallGraph {
	return &CallGraph{
		funcs:          make(map[string]FunctionMetrics),
		byPkgName:      make(map[string][]string),
		byPkgRecvName:  make(map[string][]string),
		byPkgMethod:    make(map[string][]string),
		byPkgFunc:      make(map[string][]string),
		byPkgPathName:  make(map[string][]string),
		edges:          make(map[string]map[string]bool),
		roots:          make(map[string]bool),
		interfaceNames: make(map[string]bool),
		reachable:      make(map[string]bool),
	}
}

func (g *CallGraph) addInterfaceMethods(names map[string]bool) {
	for n := range names {
		g.interfaceNames[n] = true
	}
}

func (g *CallGraph) addFunction(fn FunctionMetrics, isTest bool, ifaceMethods map[string]bool) {
	g.funcs[fn.ID] = fn
	pkgKey := fn.PackagePath + "\x00" + fn.PackageName
	g.byPkgName[pkgKey] = append(g.byPkgName[pkgKey], fn.ID)
	if fn.Receiver != "" {
		g.byPkgRecvName[pkgKey+"\x00"+fn.Receiver+"\x00"+fn.Name] = append(g.byPkgRecvName[pkgKey+"\x00"+fn.Receiver+"\x00"+fn.Name], fn.ID)
		g.byPkgMethod[pkgKey+"\x00"+fn.Name] = append(g.byPkgMethod[pkgKey+"\x00"+fn.Name], fn.ID)
	} else {
		g.byPkgFunc[pkgKey+"\x00"+fn.Name] = append(g.byPkgFunc[pkgKey+"\x00"+fn.Name], fn.ID)
	}
	g.byPkgPathName[fn.PackagePath+"\x00"+fn.Name] = append(g.byPkgPathName[fn.PackagePath+"\x00"+fn.Name], fn.ID)

	if isRootFunction(fn, isTest, ifaceMethods) {
		g.roots[fn.ID] = true
	}
}

func isRootFunction(fn FunctionMetrics, isTest bool, ifaceMethods map[string]bool) bool {
	if fn.Name == "main" || fn.Name == "init" {
		return true
	}
	if fn.Receiver == "" && isExportedName(fn.Name) {
		return true
	}
	if fn.Receiver != "" && isExportedName(fn.Name) {
		return true
	}
	if isTest && isTestEntryName(fn.Name) {
		return true
	}
	if ifaceMethods[fn.Name] {
		return true
	}
	return false
}

func isExportedName(name string) bool {
	if name == "" {
		return false
	}
	r := rune(name[0])
	return r >= 'A' && r <= 'Z'
}

func isTestEntryName(name string) bool {
	for _, prefix := range []string{"Test", "Benchmark", "Example", "Fuzz"} {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

func (g *CallGraph) addRootRef(pkgPath, pkgName string, ref callRef) {
	g.rootRefs = append(g.rootRefs, rootRef{pkgPath: pkgPath, pkgName: pkgName, ref: ref})
}

func (g *CallGraph) addEdge(fromID, pkgPath, pkgName string, ref callRef) {
	if g.edges[fromID] == nil {
		g.edges[fromID] = make(map[string]bool)
	}
	for _, target := range g.resolve(pkgPath, pkgName, ref) {
		if target != fromID {
			g.edges[fromID][target] = true
		}
	}
}

func (g *CallGraph) resolve(pkgPath, pkgName string, ref callRef) []string {
	pkgKey := pkgPath + "\x00" + pkgName
	switch ref.Kind {
	case "ident":
		if ids := g.byPkgFunc[pkgKey+"\x00"+ref.Name]; len(ids) > 0 {
			return ids
		}
		if ids := g.byPkgMethod[pkgKey+"\x00"+ref.Name]; len(ids) > 0 {
			return ids
		}
		return nil
	case "selector":
		if ref.Qualifier != "" {
			if ids := g.byPkgRecvName[pkgKey+"\x00"+ref.Qualifier+"\x00"+ref.Name]; len(ids) > 0 {
				return ids
			}
		}
		if ids := g.byPkgMethod[pkgKey+"\x00"+ref.Name]; len(ids) > 0 {
			return ids
		}
		return nil
	case "pkg":
		if ref.PkgPath != "" {
			if ids := g.byPkgPathName[ref.PkgPath+"\x00"+ref.Name]; len(ids) > 0 {
				return ids
			}
		}
		return nil
	}
	return nil
}

func (g *CallGraph) finalize(functions []FunctionMetrics) {
	// Resolve package-level variable initializer roots now that all functions
	// are registered.
	for _, rr := range g.rootRefs {
		for _, target := range g.resolve(rr.pkgPath, rr.pkgName, rr.ref) {
			g.roots[target] = true
		}
	}
	g.rootRefs = nil

	// Deterministic BFS from all roots.
	queue := make([]string, 0, len(g.roots))
	for id := range g.roots {
		queue = append(queue, id)
	}
	sort.Strings(queue)
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		if g.reachable[id] {
			continue
		}
		g.reachable[id] = true
		next := make([]string, 0, len(g.edges[id]))
		for to := range g.edges[id] {
			if !g.reachable[to] {
				next = append(next, to)
			}
		}
		sort.Strings(next)
		queue = append(queue, next...)
	}

	for i := range functions {
		if _, ok := g.funcs[functions[i].ID]; !ok {
			continue
		}
		functions[i].TransitivelyUnreferenced = !g.reachable[functions[i].ID]
	}
}

// IsReachable reports whether the function ID is reachable from a root.
func (g *CallGraph) IsReachable(id string) bool {
	if g == nil {
		return true
	}
	return g.reachable[id]
}

// buildPackages aggregates per-file metrics into packages and computes the
// internal import graph (fan-in, fan-out, instability) plus layer violations.
func buildPackages(files []FileMetrics, modulePath string) []PackageMetrics {
	byPath := make(map[string]*PackageMetrics)
	for _, fm := range files {
		if fm.ParseError != "" || fm.PackageName == "" {
			continue
		}
		pm, ok := byPath[fm.PackagePath]
		if !ok {
			pm = &PackageMetrics{Path: fm.PackagePath, Name: fm.PackageName}
			byPath[fm.PackagePath] = pm
		}
		pm.Files = append(pm.Files, fm.Path)
		if fm.IsTest {
			pm.TestFiles = append(pm.TestFiles, fm.Path)
			pm.TestLines += fm.CodeLines
		} else {
			pm.CodeLines += fm.CodeLines
		}
		pm.ExportedDecls += fm.ExportedDecls
		pm.InterfaceCount += fm.Interfaces
		pm.InterfaceMethods += fm.InterfaceMethods
	}

	pkgPaths := make([]string, 0, len(byPath))
	for p := range byPath {
		pkgPaths = append(pkgPaths, p)
	}
	sort.Strings(pkgPaths)

	fanIn := make(map[string]map[string]bool)
	fanOut := make(map[string]map[string]bool)

	for _, fm := range files {
		if fm.ParseError != "" {
			continue
		}
		src, ok := byPath[fm.PackagePath]
		if !ok {
			continue
		}
		for _, imp := range fm.Imports {
			if !imp.Internal {
				continue
			}
			target := resolveInternalTarget(imp.Path, modulePath)
			if target == "" {
				continue
			}
			if target != fm.PackagePath {
				if _, exists := byPath[target]; exists {
					if fanOut[fm.PackagePath] == nil {
						fanOut[fm.PackagePath] = make(map[string]bool)
					}
					fanOut[fm.PackagePath][target] = true
					if fanIn[target] == nil {
						fanIn[target] = make(map[string]bool)
					}
					fanIn[target][fm.PackagePath] = true
				}
			}
			if rule := boundaryRule(fm.PackagePath, target); rule != "" {
				src.BoundaryViolations = append(src.BoundaryViolations, BoundaryViolation{
					From:       fm.PackagePath,
					To:         target,
					ImportPath: imp.Path,
					Path:       fm.Path,
					Line:       imp.Line,
					Rule:       rule,
				})
			}
		}
	}

	out := make([]PackageMetrics, 0, len(pkgPaths))
	for _, p := range pkgPaths {
		pm := byPath[p]
		sort.Strings(pm.Files)
		sort.Strings(pm.TestFiles)
		pm.FanIn = len(fanIn[p])
		pm.FanOut = len(fanOut[p])
		if pm.FanIn+pm.FanOut > 0 {
			pm.HasEdges = true
			pm.Instability = float64(pm.FanOut) / float64(pm.FanIn+pm.FanOut)
		}
		sort.Slice(pm.BoundaryViolations, func(i, j int) bool {
			a, b := pm.BoundaryViolations[i], pm.BoundaryViolations[j]
			if a.Path != b.Path {
				return a.Path < b.Path
			}
			if a.Line != b.Line {
				return a.Line < b.Line
			}
			return a.To < b.To
		})
		out = append(out, *pm)
	}
	return out
}

// resolveInternalTarget maps an internal import path to its package directory
// using the module path parsed from go.mod.
func resolveInternalTarget(importPath, modulePath string) string {
	if modulePath == "" {
		return ""
	}
	if importPath == modulePath {
		return "."
	}
	prefix := modulePath + "/"
	if strings.HasPrefix(importPath, prefix) {
		return strings.TrimPrefix(importPath, prefix)
	}
	return ""
}

// boundaryRule encodes declared architecture rules:
//   - packages under internal/ must not import cmd/ (reverse dependency);
//   - packages under internal/ other than internal/app must not import the
//     composition root internal/app.
func boundaryRule(from, to string) string {
	fromInternal := from == "internal" || strings.HasPrefix(from, "internal/")
	toCmd := to == "cmd" || strings.HasPrefix(to, "cmd/")
	if fromInternal && toCmd {
		return "internal_must_not_import_cmd"
	}
	if fromInternal && from != "internal/app" && (to == "internal/app" || strings.HasPrefix(to, "internal/app/")) {
		return "layer_must_not_import_composition_root"
	}
	return ""
}
