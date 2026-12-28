package golang

import (
	"sort"
	"strings"
)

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
