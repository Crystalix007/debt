package golang

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var moduleRe = regexp.MustCompile(`(?m)^\s*module\s+(\S+)`)

// Analyze runs the full deterministic Go analysis over the supplied files.
// Inputs are sorted by path so results do not depend on caller ordering.
func Analyze(files []InputFile) *RepoMetrics {
	in := make([]InputFile, len(files))
	copy(in, files)
	sort.Slice(in, func(i, j int) bool { return in[i].Path < in[j].Path })

	rm := &RepoMetrics{
		Files:          []FileMetrics{},
		Packages:       []PackageMetrics{},
		Functions:      []FunctionMetrics{},
		Artifacts:      []Artifact{},
		GeneratedFiles: []string{},
		OpsScripts:     []OpsScript{},
	}
	rm.ModulePath = findModulePath(in)

	parsedData := make(map[string][]byte)
	idCounts := make(map[string]int)
	cg := newCallGraph()

	for _, f := range in {
		if f.Binary || f.Large {
			reason := "large"
			if f.Binary {
				reason = "binary"
			}
			rm.Artifacts = append(rm.Artifacts, Artifact{Path: f.Path, Size: f.Size, Reason: reason})
			if f.Binary {
				rm.BinaryFiles++
			}
			if f.Large {
				rm.LargeFiles++
			}
		}
		head := f.Head
		if len(head) == 0 {
			head = f.Data
		}
		if bytes.Contains(head, []byte("Code generated")) && bytes.Contains(head, []byte("DO NOT EDIT")) {
			rm.GeneratedFiles = append(rm.GeneratedFiles, f.Path)
		}
		if isOpsScript(f.Path) {
			src := f.Data
			if src == nil {
				src = f.Head
			}
			rm.OpsScripts = append(rm.OpsScripts, OpsScript{Path: f.Path, Lines: countLines(src)})
		}
		if !strings.HasSuffix(f.Path, ".go") || f.Data == nil || f.Binary || f.Large {
			continue
		}
		rm.GoFiles++
		isTest := strings.HasSuffix(f.Path, "_test.go")
		if isTest {
			rm.TestGoFiles++
		}
		fm := analyzeGoFile(f.Path, f.Data, rm.ModulePath, isTest, &rm.ParseFailures, &idCounts, cg)
		if fm.ParseError == "" {
			parsedData[f.Path] = f.Data
		}
		if isTest {
			rm.TestLines += fm.CodeLines
		} else {
			rm.CodeLines += fm.CodeLines
		}
		for _, fn := range fm.Functions {
			rm.Functions = append(rm.Functions, fn)
		}
		rm.Files = append(rm.Files, fm)
	}

	rm.Packages = buildPackages(rm.Files, rm.ModulePath)
	rm.Duplication = analyzeDuplication(parsedData)
	cg.finalize(rm.Functions)
	rm.CallGraph = cg
	for i := range rm.Files {
		fm := &rm.Files[i]
		if fm.IsTest || fm.ParseError != "" {
			continue
		}
		if info, ok := rm.Duplication.fileStats[fm.Path]; ok {
			fm.DuplicatedTokens = info.tokens
			fm.DuplicationEvidence = info.evidence
		}
		fm.Tokens = rm.Duplication.fileTokens[fm.Path]
	}

	sort.Slice(rm.Artifacts, func(i, j int) bool { return rm.Artifacts[i].Path < rm.Artifacts[j].Path })
	sort.Strings(rm.GeneratedFiles)
	sort.Slice(rm.OpsScripts, func(i, j int) bool { return rm.OpsScripts[i].Path < rm.OpsScripts[j].Path })
	sort.Slice(rm.Functions, func(i, j int) bool { return rm.Functions[i].ID < rm.Functions[j].ID })
	sort.Slice(rm.Files, func(i, j int) bool { return rm.Files[i].Path < rm.Files[j].Path })
	sort.Slice(rm.Packages, func(i, j int) bool { return rm.Packages[i].Path < rm.Packages[j].Path })
	return rm
}

func findModulePath(files []InputFile) string {
	for _, f := range files {
		if f.Path != "go.mod" || f.Data == nil {
			continue
		}
		if m := moduleRe.FindSubmatch(f.Data); len(m) == 2 {
			return string(m[1])
		}
	}
	return ""
}

func isOpsScript(p string) bool {
	base := path.Base(p)
	ext := strings.ToLower(path.Ext(base))
	if base == "Makefile" || base == "GNUmakefile" || base == "Dockerfile" || base == "Containerfile" {
		return true
	}
	if strings.HasPrefix(base, "Dockerfile.") {
		return true
	}
	switch ext {
	case ".sh", ".bash", ".mk":
		return true
	}
	if strings.HasPrefix(p, ".github/workflows/") && (ext == ".yml" || ext == ".yaml") {
		return true
	}
	return false
}

func analyzeGoFile(filePath string, data []byte, modulePath string, isTest bool, parseFailures *int, idCounts *map[string]int, cg *CallGraph) FileMetrics {
	fset := token.NewFileSet()
	fm := FileMetrics{
		Path:        filePath,
		PackagePath: path.Dir(filePath),
		IsTest:      isTest,
		Lines:       countLines(data),
		CodeLines:   countCodeLines(data),
		Functions:   []FunctionMetrics{},
		Imports:     []Import{},
	}
	file, err := parser.ParseFile(fset, filePath, data, parser.ParseComments|parser.AllErrors)
	if err != nil {
		*parseFailures++
		fm.ParseError = err.Error()
		return fm
	}
	fm.PackageName = file.Name.Name

	for _, spec := range file.Imports {
		impPath := strings.Trim(spec.Path.Value, `"`)
		imp := Import{Path: impPath, Line: fset.Position(spec.Pos()).Line}
		switch {
		case modulePath != "" && (impPath == modulePath || strings.HasPrefix(impPath, modulePath+"/")):
			imp.Internal = true
		case impPath != "" && !strings.Contains(strings.SplitN(impPath, "/", 2)[0], "."):
			imp.Stdlib = true
		default:
			imp.External = true
		}
		fm.Imports = append(fm.Imports, imp)
	}

	pc := &patternCollector{fset: fset, path: filePath, isTest: isTest}
	pc.collectFile(file)
	aliases := importAliases(file)
	ifaceMethods := interfaceMethodNames(file)
	if cg != nil {
		cg.addInterfaceMethods(ifaceMethods)
		for _, ref := range packageVarInitRefs(file, aliases) {
			cg.addRootRef(fm.PackagePath, fm.PackageName, ref)
		}
	}

	for _, decl := range file.Decls {
		fd, ok := decl.(*ast.FuncDecl)
		if !ok || fd.Name == nil {
			continue
		}
		recv := receiverName(fd.Recv)
		display := fd.Name.Name
		if recv != "" {
			display = recv + "." + fd.Name.Name
		}
		baseID := "function:" + filePath + ":" + display
		id := baseID
		if n := (*idCounts)[baseID]; n > 0 {
			id = baseID + "#" + strconv.Itoa(n+1)
		}
		(*idCounts)[baseID]++

		start := fset.Position(fd.Pos()).Line
		end := fset.Position(fd.End()).Line
		boolFlags := countBoolParams(fd.Type.Params) + localBoolFlags(fd.Body)
		cyclo := cyclomatic(fd.Body) + pc.closureCyclo[fd]
		nest := maxNesting(fd.Body)
		if closureNest := pc.closureNest[fd]; closureNest > nest {
			nest = closureNest
		}
		fn := FunctionMetrics{
			ID:           id,
			File:         filePath,
			PackagePath:  fm.PackagePath,
			PackageName:  fm.PackageName,
			Name:         display,
			Receiver:     recv,
			StartLine:    start,
			EndLine:      end,
			Lines:        end - start + 1,
			Cyclomatic:   cyclo,
			Nesting:      nest,
			Params:       fieldListCount(fd.Type.Params),
			Returns:      fieldListCount(fd.Type.Results),
			BooleanFlags: boolFlags,
		}
		fm.Functions = append(fm.Functions, fn)
		if cg != nil {
			cg.addFunction(fn, isTest, ifaceMethods)
			for _, ref := range extractCallRefs(fd.Body, aliases) {
				cg.addEdge(fn.ID, fm.PackagePath, fm.PackageName, ref)
			}
		}
	}

	fm.ExportedDecls = countExportedDecls(file)
	fm.Interfaces, fm.InterfaceMethods = countInterfaces(file)

	fm.IgnoredErrors = pc.ignored
	fm.Panics = pc.panics
	fm.NestedLoops = pc.nested
	fm.PollingCalls = pc.polling
	fm.GoroutineSpawns = pc.gorouts
	fm.LegacyMarkers = pc.legacy
	fm.SkipCalls = pc.skips
	fm.ConfigSurface = pc.configs
	return fm
}

func countLines(data []byte) int {
	if len(data) == 0 {
		return 0
	}
	n := bytes.Count(data, []byte{'\n'})
	if data[len(data)-1] != '\n' {
		n++
	}
	return n
}

// countCodeLines counts non-blank lines that are not only line or block
// comments. It is a fast lexical approximation, documented as such.
func countCodeLines(data []byte) int {
	if len(data) == 0 {
		return 0
	}
	lines := bytes.Split(data, []byte{'\n'})
	inBlock := false
	n := 0
	for _, raw := range lines {
		line := strings.TrimSpace(string(raw))
		if line == "" {
			continue
		}
		if inBlock {
			if idx := strings.Index(line, "*/"); idx >= 0 {
				inBlock = false
				rest := strings.TrimSpace(line[idx+2:])
				if rest != "" && !strings.HasPrefix(rest, "//") {
					n++
				}
			}
			continue
		}
		if strings.HasPrefix(line, "//") {
			continue
		}
		if strings.HasPrefix(line, "/*") {
			if idx := strings.Index(line[2:], "*/"); idx >= 0 {
				rest := strings.TrimSpace(line[2+idx+2:])
				if rest != "" && !strings.HasPrefix(rest, "//") {
					n++
				}
			} else {
				inBlock = true
			}
			continue
		}
		n++
	}
	return n
}
