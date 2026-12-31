package golang

import (
	"go/ast"
	"go/token"
	"regexp"
	"strings"
)

var legacyMarkerRe = regexp.MustCompile(`(?i)\b(todo|fixme|hack|xxx|deprecated|legacy|workaround|shim)\b`)

// cyclomatic computes 1 + decision points in a function body. Nested function
// literals are not counted into the enclosing declaration.
func cyclomatic(body *ast.BlockStmt) int {
	if body == nil {
		return 1
	}
	count := 1
	v := &cycloVisitor{count: &count}
	ast.Walk(v, body)
	return count
}

type cycloVisitor struct {
	count *int
}

func (v *cycloVisitor) Visit(n ast.Node) ast.Visitor {
	if n == nil {
		return nil
	}
	switch x := n.(type) {
	case *ast.FuncLit:
		return nil
	case *ast.IfStmt, *ast.ForStmt, *ast.RangeStmt:
		*v.count++
	case *ast.CaseClause:
		if len(x.List) > 0 {
			*v.count++
		}
	case *ast.CommClause:
		if x.Comm != nil {
			*v.count++
		}
	case *ast.BinaryExpr:
		if x.Op == token.LAND || x.Op == token.LOR {
			*v.count++
		}
	}
	return v
}

// maxNesting returns the maximum nesting depth of control constructs in body.
func maxNesting(body *ast.BlockStmt) int {
	if body == nil {
		return 0
	}
	v := &nestingVisitor{}
	ast.Walk(v, body)
	return v.max
}

type nestingVisitor struct {
	depth int
	max   int
	stack []bool
}

func (v *nestingVisitor) Visit(n ast.Node) ast.Visitor {
	if n == nil {
		if len(v.stack) > 0 {
			inc := v.stack[len(v.stack)-1]
			v.stack = v.stack[:len(v.stack)-1]
			if inc {
				v.depth--
			}
		}
		return nil
	}
	if _, ok := n.(*ast.FuncLit); ok {
		return nil
	}
	inc := false
	switch n.(type) {
	case *ast.IfStmt, *ast.ForStmt, *ast.RangeStmt, *ast.SwitchStmt, *ast.TypeSwitchStmt, *ast.SelectStmt:
		inc = true
		v.depth++
		if v.depth > v.max {
			v.max = v.depth
		}
	}
	v.stack = append(v.stack, inc)
	return v
}

func fieldListCount(fl *ast.FieldList) int {
	if fl == nil {
		return 0
	}
	n := 0
	for _, f := range fl.List {
		if len(f.Names) == 0 {
			n++
		} else {
			n += len(f.Names)
		}
	}
	return n
}

func countBoolParams(fl *ast.FieldList) int {
	if fl == nil {
		return 0
	}
	n := 0
	for _, f := range fl.List {
		id, ok := f.Type.(*ast.Ident)
		if !ok || id.Name != "bool" {
			continue
		}
		if len(f.Names) == 0 {
			n++
		} else {
			n += len(f.Names)
		}
	}
	return n
}

// localBoolFlags counts `var x bool` declarations inside a function body,
// excluding nested function literals.
func localBoolFlags(body *ast.BlockStmt) int {
	if body == nil {
		return 0
	}
	n := 0
	ast.Inspect(body, func(node ast.Node) bool {
		switch x := node.(type) {
		case *ast.FuncLit:
			return false
		case *ast.DeclStmt:
			gd, ok := x.Decl.(*ast.GenDecl)
			if !ok || gd.Tok != token.VAR {
				return true
			}
			for _, spec := range gd.Specs {
				vs, ok := spec.(*ast.ValueSpec)
				if !ok {
					continue
				}
				id, ok := vs.Type.(*ast.Ident)
				if !ok || id.Name != "bool" {
					continue
				}
				if len(vs.Names) == 0 {
					n++
				} else {
					n += len(vs.Names)
				}
			}
		}
		return true
	})
	return n
}

func receiverName(recv *ast.FieldList) string {
	if recv == nil || len(recv.List) == 0 {
		return ""
	}
	return typeName(recv.List[0].Type)
}

func typeName(expr ast.Expr) string {
	switch t := expr.(type) {
	case *ast.Ident:
		return t.Name
	case *ast.StarExpr:
		return typeName(t.X)
	case *ast.IndexExpr:
		return typeName(t.X)
	case *ast.IndexListExpr:
		return typeName(t.X)
	case *ast.SelectorExpr:
		return t.Sel.Name
	}
	return ""
}

type patternCollector struct {
	fset         *token.FileSet
	path         string
	isTest       bool
	ignored      []Evidence
	panics       []Evidence
	nested       []Evidence
	polling      []Evidence
	gorouts      []Evidence
	legacy       []Evidence
	skips        []Evidence
	configs      []Evidence
	comments     []*ast.CommentGroup
	closureCyclo map[*ast.FuncDecl]int
	closureNest  map[*ast.FuncDecl]int
}

var flagDefMethods = map[string]bool{
	"String": true, "Bool": true, "Int": true, "Int64": true, "Uint": true,
	"Uint64": true, "Float64": true, "Duration": true, "Var": true,
	"StringVar": true, "BoolVar": true, "IntVar": true, "Int64Var": true,
	"UintVar": true, "Uint64Var": true, "Float64Var": true, "DurationVar": true,
	"TextVar": true, "StringP": true, "BoolP": true, "IntP": true,
}

var pollingFuncs = map[string]bool{
	"Sleep": true, "Tick": true, "NewTicker": true, "After": true,
	"NewTimer": true, "AfterFunc": true,
}

func (c *patternCollector) line(pos token.Pos) int {
	return c.fset.Position(pos).Line
}

func (c *patternCollector) ev(pos token.Pos, msg string) Evidence {
	return Evidence{Path: c.path, Line: c.line(pos), Message: msg}
}

func (c *patternCollector) collectFile(file *ast.File) {
	if c.closureCyclo == nil {
		c.closureCyclo = make(map[*ast.FuncDecl]int)
	}
	if c.closureNest == nil {
		c.closureNest = make(map[*ast.FuncDecl]int)
	}
	c.comments = file.Comments
	for _, cg := range file.Comments {
		for _, cm := range cg.List {
			for _, m := range legacyMarkerRe.FindAllString(cm.Text, -1) {
				c.legacy = append(c.legacy, c.ev(cm.Pos(), "legacy marker "+strings.ToUpper(m)))
			}
		}
	}
	ast.Inspect(file, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.AssignStmt:
			if ignoredAssignment(x) {
				c.ignored = append(c.ignored, c.ev(x.Pos(), "ignored result via blank identifier"))
			}
		case *ast.CallExpr:
			c.collectCall(x)
		case *ast.GoStmt:
			c.gorouts = append(c.gorouts, c.ev(x.Pos(), "goroutine spawn"))
		}
		return true
	})
	// Nested loops need lexical loop depth, so walk separately.
	c.collectNestedLoops(file)
}

func ignoredAssignment(x *ast.AssignStmt) bool {
	if x.Tok != token.ASSIGN && x.Tok != token.DEFINE {
		return false
	}
	hasBlank := false
	for _, lhs := range x.Lhs {
		if id, ok := lhs.(*ast.Ident); ok && id.Name == "_" {
			hasBlank = true
			break
		}
	}
	if !hasBlank {
		return false
	}
	for _, rhs := range x.Rhs {
		switch r := rhs.(type) {
		case *ast.CallExpr:
			return true
		case *ast.Ident:
			if strings.Contains(strings.ToLower(r.Name), "err") {
				return true
			}
		}
	}
	return false
}

func (c *patternCollector) collectCall(call *ast.CallExpr) {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		if id, ok := call.Fun.(*ast.Ident); ok && id.Name == "panic" {
			c.panics = append(c.panics, c.ev(call.Pos(), "panic call"))
		}
		return
	}
	pkg, ok := sel.X.(*ast.Ident)
	if !ok {
		return
	}
	method := sel.Sel.Name
	switch pkg.Name {
	case "time":
		if pollingFuncs[method] {
			c.polling = append(c.polling, c.ev(call.Pos(), "time."+method))
		}
	case "flag", "pflag":
		if flagDefMethods[method] {
			c.configs = append(c.configs, c.ev(call.Pos(), pkg.Name+"."+method+" flag definition"))
		}
	case "os":
		if method == "Getenv" || method == "LookupEnv" {
			c.configs = append(c.configs, c.ev(call.Pos(), "os."+method+" environment config"))
		}
	}
	if c.isTest && (method == "Skip" || method == "SkipNow" || method == "Skipf") {
		if id, ok := sel.X.(*ast.Ident); ok {
			switch id.Name {
			case "t", "b", "tb", "f":
				c.skips = append(c.skips, c.ev(call.Pos(), "skipped test: "+id.Name+"."+method))
			}
		}
	}
}

func (c *patternCollector) collectNestedLoops(file *ast.File) {
	v := &loopVisitor{collector: c}
	ast.Walk(v, file)
}

const maxClosureFuncLitDepth = 8

type loopVisitor struct {
	collector    *patternCollector
	depth        int
	frames       []loopFrame
	currentFunc  *ast.FuncDecl
	funcStack    []*ast.FuncDecl
	funcLitDepth int
	funcLitBase  []int
	controlDepth int
}

type loopFrame struct {
	loopInc    bool
	controlInc bool
	funcDecl   *ast.FuncDecl
	funcLit    bool
}

func (v *loopVisitor) Visit(n ast.Node) ast.Visitor {
	if n == nil {
		if len(v.frames) > 0 {
			f := v.frames[len(v.frames)-1]
			v.frames = v.frames[:len(v.frames)-1]
			if f.loopInc {
				v.depth--
			}
			if f.controlInc {
				v.controlDepth--
			}
			if f.funcDecl != nil {
				if len(v.funcStack) > 0 {
					v.funcStack = v.funcStack[:len(v.funcStack)-1]
				}
				if len(v.funcStack) > 0 {
					v.currentFunc = v.funcStack[len(v.funcStack)-1]
				} else {
					v.currentFunc = nil
				}
			}
			if f.funcLit {
				v.funcLitDepth--
				if len(v.funcLitBase) > 0 {
					v.funcLitBase = v.funcLitBase[:len(v.funcLitBase)-1]
				}
			}
		}
		return nil
	}

	frame := loopFrame{}

	if fd, ok := n.(*ast.FuncDecl); ok {
		v.funcStack = append(v.funcStack, fd)
		v.currentFunc = fd
		frame.funcDecl = fd
	}

	if _, ok := n.(*ast.FuncLit); ok {
		v.funcLitDepth++
		v.funcLitBase = append(v.funcLitBase, v.controlDepth)
		frame.funcLit = true
	}

	if v.funcLitDepth > 0 && v.funcLitDepth <= maxClosureFuncLitDepth && v.currentFunc != nil {
		switch x := n.(type) {
		case *ast.IfStmt, *ast.ForStmt, *ast.RangeStmt:
			v.collector.closureCyclo[v.currentFunc]++
		case *ast.CaseClause:
			if len(x.List) > 0 {
				v.collector.closureCyclo[v.currentFunc]++
			}
		case *ast.CommClause:
			if x.Comm != nil {
				v.collector.closureCyclo[v.currentFunc]++
			}
		case *ast.BinaryExpr:
			if x.Op == token.LAND || x.Op == token.LOR {
				v.collector.closureCyclo[v.currentFunc]++
			}
		}
	}

	controlInc := false
	switch n.(type) {
	case *ast.IfStmt, *ast.ForStmt, *ast.RangeStmt, *ast.SwitchStmt, *ast.TypeSwitchStmt, *ast.SelectStmt:
		controlInc = true
		v.controlDepth++
		if v.funcLitDepth > 0 && v.funcLitDepth <= maxClosureFuncLitDepth && v.currentFunc != nil && len(v.funcLitBase) > 0 {
			rel := v.controlDepth - v.funcLitBase[len(v.funcLitBase)-1]
			if rel > v.collector.closureNest[v.currentFunc] {
				v.collector.closureNest[v.currentFunc] = rel
			}
		}
	}
	frame.controlInc = controlInc

	loopInc := false
	switch n.(type) {
	case *ast.ForStmt, *ast.RangeStmt:
		if v.depth > 0 {
			v.collector.nested = append(v.collector.nested, v.collector.ev(n.Pos(), "loop nested inside loop"))
		}
		loopInc = true
		v.depth++
	}
	frame.loopInc = loopInc

	v.frames = append(v.frames, frame)
	return v
}

// callRef is one syntactic call site extracted from a function body.
// Kind is "ident" for a bare identifier call, "selector" for a method or
// package-qualified call, and "pkg" for a package-qualified call whose
// qualifier resolves to an internal import path.
type callRef struct {
	Kind      string
	Name      string
	Qualifier string
	PkgPath   string
}

// extractCallRefs walks a function body and returns every call expression
// that could refer to a function or method. Nested function literals are
// included because they execute as part of the enclosing declaration.
func extractCallRefs(body *ast.BlockStmt, importAliases map[string]string) []callRef {
	if body == nil {
		return nil
	}
	var refs []callRef
	ast.Inspect(body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		switch fun := call.Fun.(type) {
		case *ast.Ident:
			refs = append(refs, callRef{Kind: "ident", Name: fun.Name})
		case *ast.SelectorExpr:
			name := fun.Sel.Name
			if id, ok := fun.X.(*ast.Ident); ok {
				if pkgPath, ok := importAliases[id.Name]; ok {
					refs = append(refs, callRef{Kind: "pkg", Name: name, Qualifier: id.Name, PkgPath: pkgPath})
				} else {
					refs = append(refs, callRef{Kind: "selector", Name: name, Qualifier: id.Name})
				}
			} else {
				refs = append(refs, callRef{Kind: "selector", Name: name})
			}
		}
		return true
	})
	return refs
}

// importAliases maps the local name of each import in a file to its import
// path. The explicit alias wins; otherwise the last path segment is used.
func importAliases(file *ast.File) map[string]string {
	aliases := make(map[string]string)
	for _, spec := range file.Imports {
		impPath := strings.Trim(spec.Path.Value, `"`)
		if impPath == "" {
			continue
		}
		name := ""
		if spec.Name != nil {
			name = spec.Name.Name
		} else {
			parts := strings.Split(impPath, "/")
			name = parts[len(parts)-1]
		}
		if name == "" || name == "_" || name == "." {
			continue
		}
		aliases[name] = impPath
	}
	return aliases
}

// interfaceMethodNames returns the set of method names declared by interface
// types in a file. These names are treated as call-graph roots because
// interface dispatch is resolved dynamically.
func interfaceMethodNames(file *ast.File) map[string]bool {
	names := make(map[string]bool)
	for _, decl := range file.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.TYPE {
			continue
		}
		for _, spec := range gd.Specs {
			ts, ok := spec.(*ast.TypeSpec)
			if !ok {
				continue
			}
			it, ok := ts.Type.(*ast.InterfaceType)
			if !ok || it.Methods == nil {
				continue
			}
			for _, f := range it.Methods.List {
				for _, n := range f.Names {
					if n != nil && n.Name != "" {
						names[n.Name] = true
					}
				}
			}
		}
	}
	return names
}

// packageVarInitRefs returns call references found in package-level variable
// initializers. Package-level initializers run before main and therefore act
// as entry points for reachability.
func packageVarInitRefs(file *ast.File, importAliases map[string]string) []callRef {
	var refs []callRef
	for _, decl := range file.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.VAR {
			continue
		}
		for _, spec := range gd.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			for _, value := range vs.Values {
				ast.Inspect(value, func(n ast.Node) bool {
					call, ok := n.(*ast.CallExpr)
					if !ok {
						return true
					}
					switch fun := call.Fun.(type) {
					case *ast.Ident:
						refs = append(refs, callRef{Kind: "ident", Name: fun.Name})
					case *ast.SelectorExpr:
						name := fun.Sel.Name
						if id, ok := fun.X.(*ast.Ident); ok {
							if pkgPath, ok := importAliases[id.Name]; ok {
								refs = append(refs, callRef{Kind: "pkg", Name: name, Qualifier: id.Name, PkgPath: pkgPath})
							} else {
								refs = append(refs, callRef{Kind: "selector", Name: name, Qualifier: id.Name})
							}
						} else {
							refs = append(refs, callRef{Kind: "selector", Name: name})
						}
					}
					return true
				})
			}
		}
	}
	return refs
}

func countExportedDecls(file *ast.File) int {
	n := 0
	for _, decl := range file.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			if d.Name != nil && d.Name.IsExported() {
				n++
			}
		case *ast.GenDecl:
			for _, spec := range d.Specs {
				switch s := spec.(type) {
				case *ast.TypeSpec:
					if s.Name != nil && s.Name.IsExported() {
						n++
					}
				case *ast.ValueSpec:
					for _, name := range s.Names {
						if name.IsExported() {
							n++
						}
					}
				}
			}
		}
	}
	return n
}

func countInterfaces(file *ast.File) (interfaces int, methods int) {
	for _, decl := range file.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.TYPE {
			continue
		}
		for _, spec := range gd.Specs {
			ts, ok := spec.(*ast.TypeSpec)
			if !ok {
				continue
			}
			it, ok := ts.Type.(*ast.InterfaceType)
			if !ok {
				continue
			}
			interfaces++
			if it.Methods != nil {
				for _, f := range it.Methods.List {
					if len(f.Names) == 0 {
						methods++
					} else {
						methods += len(f.Names)
					}
				}
			}
		}
	}
	return interfaces, methods
}
