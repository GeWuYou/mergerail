package domain_test

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/GeWuYou/mergerail/internal/domain"
)

var (
	runtimeEntryRe = regexp.MustCompile(`(?m)^\s*'([a-z0-9_.]+)'\s*:\s*\n?\s*('(?:\\.|[^'\\])*'|"(?:\\.|[^"\\])*")`)
	placeholderRe  = regexp.MustCompile(`\{([a-zA-Z0-9_]+)\}`)
)

func TestRuntimeLocalizedParamsParity(t *testing.T) {
	repoRoot := findRepoRoot(t)
	zhPath := filepath.Join(repoRoot, "frontend", "src", "locales", "runtime", "zh-CN.ts")
	enPath := filepath.Join(repoRoot, "frontend", "src", "locales", "runtime", "en.ts")

	zhTemplates := parseRuntimeCatalog(t, zhPath)
	enTemplates := parseRuntimeCatalog(t, enPath)

	registered := make(map[string]bool)
	for _, k := range domain.AllRuntimeMessageKeys() {
		registered[k] = true
		if _, ok := zhTemplates[k]; !ok {
			t.Errorf("registered runtime key %q missing from zh-CN.ts", k)
		}
		if _, ok := enTemplates[k]; !ok {
			t.Errorf("registered runtime key %q missing from en.ts", k)
		}
	}

	requiredPlaceholders := make(map[string][]string, len(enTemplates))
	for key, enTmpl := range enTemplates {
		if !registered[key] {
			t.Errorf("en.ts runtime key %q missing from domain.AllRuntimeMessageKeys()", key)
		}
		zhTmpl, ok := zhTemplates[key]
		if !ok {
			t.Errorf("en.ts runtime key %q missing from zh-CN.ts", key)
			continue
		}
		enPH := extractPlaceholders(enTmpl)
		zhPH := extractPlaceholders(zhTmpl)
		if !slices.Equal(enPH, zhPH) {
			t.Errorf("runtime key %q placeholder mismatch between en.ts %v and zh-CN.ts %v", key, enPH, zhPH)
		}
		requiredPlaceholders[key] = enPH
	}
	for key := range zhTemplates {
		if !registered[key] {
			t.Errorf("zh-CN.ts runtime key %q missing from domain.AllRuntimeMessageKeys()", key)
		}
		if _, ok := enTemplates[key]; !ok {
			t.Errorf("zh-CN.ts runtime key %q missing from en.ts", key)
		}
	}

	backendInternal := filepath.Join(repoRoot, "backend", "internal")
	violations, checkedSites := scanBackendRuntimeEmitters(t, backendInternal, requiredPlaceholders)
	if checkedSites < 80 {
		t.Fatalf("expected static scanner to inspect at least 80 runtime key emission sites, got %d", checkedSites)
	}
	for _, v := range violations {
		t.Error(v)
	}
}

func TestRuntimeLocalizedParamsParityCatchesBrokenEmitters(t *testing.T) {
	src := `package sample
type Ev struct {
	MessageKey string
	MessageParams map[string]string
}
func broken() {
	_ = Ev{MessageKey: "event_msg.enqueued", MessageParams: map[string]string{"pr": "1"}}
	queueEvidenceLocalized("queue", "msg", "diag.waiting_dependencies", nil)
	msgKey := "diag.terminal_state_reached"
	msgParams := map[string]string{"queue_state": "MERGED"}
	_ = msgKey
	_ = msgParams
}
`
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "sample.go", src, 0)
	if err != nil {
		t.Fatalf("parse synthetic source: %v", err)
	}
	required := map[string][]string{
		"event_msg.enqueued":          {"pr", "priority", "title"},
		"diag.waiting_dependencies":   {"deps"},
		"diag.terminal_state_reached": {"state"},
	}
	var violations []string
	for _, decl := range file.Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok && fn.Body != nil {
			v, _ := inspectFuncRuntimeEmitters(fset, "sample.go", fn.Body, required)
			violations = append(violations, v...)
		}
	}
	if len(violations) != 3 {
		t.Fatalf("expected 3 violations on broken emitters, got %d: %v", len(violations), violations)
	}
}

func findRepoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	for {
		if _, statErr := os.Stat(filepath.Join(dir, "openapi", "openapi.yaml")); statErr == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatalf("could not locate repository root from %s", dir)
		}
		dir = parent
	}
}

func parseRuntimeCatalog(t *testing.T, filePath string) map[string]string {
	t.Helper()
	raw, err := os.ReadFile(filePath)
	if err != nil {
		t.Fatalf("read %s: %v", filePath, err)
	}
	matches := runtimeEntryRe.FindAllStringSubmatch(string(raw), -1)
	if len(matches) == 0 {
		t.Fatalf("parsed 0 runtime messages from %s", filePath)
	}
	out := make(map[string]string, len(matches))
	for _, m := range matches {
		key := m[1]
		quoted := m[2]
		out[key] = unquoteTSString(quoted)
	}
	return out
}

func unquoteTSString(q string) string {
	if len(q) < 2 {
		return q
	}
	inner := q[1 : len(q)-1]
	inner = strings.ReplaceAll(inner, `\'`, `'`)
	inner = strings.ReplaceAll(inner, `\"`, `"`)
	return inner
}

func extractPlaceholders(tmpl string) []string {
	matches := placeholderRe.FindAllStringSubmatch(tmpl, -1)
	set := make(map[string]struct{}, len(matches))
	for _, m := range matches {
		set[m[1]] = struct{}{}
	}
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func scanBackendRuntimeEmitters(t *testing.T, root string, required map[string][]string) ([]string, int) {
	t.Helper()
	fset := token.NewFileSet()
	var violations []string
	checked := 0

	walkErr := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == "generated" || d.Name() == "testdata" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") || filepath.Base(p) == "localized_keys.go" {
			return nil
		}
		v, c, parseErr := inspectGoFileRuntimeEmitters(fset, root, p, required)
		if parseErr != nil {
			return parseErr
		}
		violations = append(violations, v...)
		checked += c
		return nil
	})
	if walkErr != nil {
		t.Fatalf("walk %s: %v", root, walkErr)
	}
	sort.Strings(violations)
	return violations, checked
}

func inspectGoFileRuntimeEmitters(fset *token.FileSet, root, path string, required map[string][]string) ([]string, int, error) {
	file, err := parser.ParseFile(fset, path, nil, 0)
	if err != nil {
		return nil, 0, err
	}
	rel, _ := filepath.Rel(root, path)
	var violations []string
	checked := 0
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		v, c := inspectFuncRuntimeEmitters(fset, filepath.ToSlash(rel), fn.Body, required)
		violations = append(violations, v...)
		checked += c
	}
	return violations, checked, nil
}

type emitterInspector struct {
	fset       *token.FileSet
	relPath    string
	required   map[string][]string
	localMaps  map[string]map[string]bool
	violations []string
	checked    int
}

func inspectFuncRuntimeEmitters(fset *token.FileSet, relPath string, body *ast.BlockStmt, required map[string][]string) ([]string, int) {
	ins := &emitterInspector{
		fset:      fset,
		relPath:   relPath,
		required:  required,
		localMaps: make(map[string]map[string]bool),
	}
	ins.collectLocalMaps(body)
	ins.inspectBlock(body)
	return ins.violations, ins.checked
}

func (ins *emitterInspector) collectLocalMaps(body *ast.BlockStmt) {
	ast.Inspect(body, func(n ast.Node) bool {
		switch stmt := n.(type) {
		case *ast.AssignStmt:
			ins.collectAssignLocalMaps(stmt)
		case *ast.ValueSpec:
			ins.collectValueSpecLocalMaps(stmt)
		}
		return true
	})
}

func (ins *emitterInspector) collectAssignLocalMaps(stmt *ast.AssignStmt) {
	for i, lhs := range stmt.Lhs {
		if i >= len(stmt.Rhs) {
			continue
		}
		switch target := lhs.(type) {
		case *ast.Ident:
			if keys, ok := ins.extractStaticMapKeys(stmt.Rhs[i]); ok {
				ins.recordLocalMapKeys(target.Name, keys)
			}
		case *ast.IndexExpr:
			id, okID := target.X.(*ast.Ident)
			k, okKey := stringLiteralValue(target.Index)
			if okID && okKey {
				ins.recordLocalMapKeys(id.Name, map[string]bool{k: true})
			}
		}
	}
}

func (ins *emitterInspector) collectValueSpecLocalMaps(stmt *ast.ValueSpec) {
	for i, name := range stmt.Names {
		if i >= len(stmt.Values) {
			continue
		}
		if keys, ok := ins.extractStaticMapKeys(stmt.Values[i]); ok {
			ins.recordLocalMapKeys(name.Name, keys)
		}
	}
}

func (ins *emitterInspector) recordLocalMapKeys(name string, keys map[string]bool) {
	if ins.localMaps[name] == nil {
		ins.localMaps[name] = make(map[string]bool)
	}
	for k := range keys {
		ins.localMaps[name][k] = true
	}
}

func (ins *emitterInspector) inspectBlock(block *ast.BlockStmt) {
	if block == nil {
		return
	}
	ins.inspectStmtList(block.List)
}

func (ins *emitterInspector) inspectStmtList(stmts []ast.Stmt) {
	// Check adjacent assignment pairs in this statement list (e.g. `msgKey = "diag.x"` + `msgParams = map...`
	// or `it.LastCISummaryKey = "ci.x"` + `it.LastCISummaryParams = map...`).
	for i, stmt := range stmts {
		ins.checkAssignmentPair(stmts, i, stmt)
		// Inspect nested nodes inside this statement.
		ast.Inspect(stmt, func(n ast.Node) bool {
			if n != stmt {
				switch sub := n.(type) {
				case *ast.BlockStmt:
					ins.inspectBlock(sub)
					return false
				case *ast.CaseClause:
					ins.inspectStmtList(sub.Body)
					return false
				case *ast.CommClause:
					ins.inspectStmtList(sub.Body)
					return false
				}
			}
			switch node := n.(type) {
			case *ast.CompositeLit:
				ins.checkCompositeLit(node)
			case *ast.CallExpr:
				ins.checkCallExpr(node)
			}
			return true
		})
	}
}

func (ins *emitterInspector) checkCompositeLit(lit *ast.CompositeLit) {
	fields := make(map[string]ast.Expr)
	fieldPos := make(map[string]token.Pos)
	for _, elt := range lit.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		id, ok := kv.Key.(*ast.Ident)
		if !ok {
			continue
		}
		fields[id.Name] = kv.Value
		fieldPos[id.Name] = kv.Pos()
	}

	for name, valExpr := range fields {
		if !strings.HasSuffix(name, "Key") {
			continue
		}
		key, ok := extractRuntimeKeyExpr(valExpr)
		if !ok {
			continue
		}
		req, known := ins.required[key]
		if !known {
			ins.addViolation(fieldPos[name], fmt.Sprintf("emits unregistered runtime key %q", key))
			continue
		}
		paramsField := strings.TrimSuffix(name, "Key") + "Params"
		paramsExpr := fields[paramsField]
		ins.verifyParams(fieldPos[name], key, req, paramsExpr)
	}
}

func (ins *emitterInspector) checkCallExpr(call *ast.CallExpr) {
	for i, arg := range call.Args {
		key, ok := extractRuntimeKeyExpr(arg)
		if !ok {
			continue
		}
		// Skip single-arg wrapper calls like strPtrOrNil("rec.foo.title") handled at struct level.
		if isSingleStringWrapper(call) {
			continue
		}
		req, known := ins.required[key]
		if !known {
			ins.addViolation(arg.Pos(), fmt.Sprintf("passes unregistered runtime key %q", key))
			continue
		}
		var paramsExpr ast.Expr
		if i+1 < len(call.Args) {
			paramsExpr = call.Args[i+1]
		}
		ins.verifyParams(arg.Pos(), key, req, paramsExpr)
	}
}

func (ins *emitterInspector) checkAssignmentPair(stmts []ast.Stmt, idx int, stmt ast.Stmt) {
	assign, ok := stmt.(*ast.AssignStmt)
	if !ok || len(assign.Lhs) != 1 || len(assign.Rhs) != 1 {
		return
	}
	lhsName, ok := exprKeyTargetName(assign.Lhs[0])
	if !ok || !strings.HasSuffix(lhsName, "Key") {
		return
	}
	key, ok := extractRuntimeKeyExpr(assign.Rhs[0])
	if !ok {
		return
	}
	req, known := ins.required[key]
	if !known {
		ins.addViolation(assign.Pos(), fmt.Sprintf("assigns unregistered runtime key %q", key))
		return
	}
	wantParamsTarget := strings.TrimSuffix(lhsName, "Key") + "Params"
	var paramsExpr ast.Expr
	for j := idx + 1; j < len(stmts) && j <= idx+4; j++ {
		nextAssign, ok := stmts[j].(*ast.AssignStmt)
		if !ok || len(nextAssign.Lhs) != 1 || len(nextAssign.Rhs) != 1 {
			continue
		}
		if nextName, ok := exprKeyTargetName(nextAssign.Lhs[0]); ok && nextName == wantParamsTarget {
			paramsExpr = nextAssign.Rhs[0]
			break
		}
	}
	ins.verifyParams(assign.Pos(), key, req, paramsExpr)
}

func (ins *emitterInspector) verifyParams(pos token.Pos, key string, required []string, paramsExpr ast.Expr) {
	ins.checked++
	if len(required) == 0 {
		return
	}
	if paramsExpr == nil || isNilIdent(paramsExpr) {
		ins.addViolation(pos, fmt.Sprintf("runtime key %q requires placeholders %v but supplies nil/missing params", key, required))
		return
	}
	provided, ok := ins.extractStaticMapKeys(paramsExpr)
	if !ok {
		// Unresolvable dynamic expression (e.g. forwarded map parameter from caller); skip false positive.
		return
	}
	var missing []string
	for _, ph := range required {
		if !provided[ph] {
			missing = append(missing, ph)
		}
	}
	if len(missing) > 0 {
		got := make([]string, 0, len(provided))
		for k := range provided {
			got = append(got, k)
		}
		sort.Strings(got)
		ins.addViolation(pos, fmt.Sprintf("runtime key %q missing required placeholder(s) %v (provided=%v, required=%v)", key, missing, got, required))
	}
}

func (ins *emitterInspector) extractStaticMapKeys(expr ast.Expr) (map[string]bool, bool) {
	if expr == nil || isNilIdent(expr) {
		return map[string]bool{}, true
	}
	switch v := expr.(type) {
	case *ast.CompositeLit:
		out := make(map[string]bool)
		for _, elt := range v.Elts {
			kv, ok := elt.(*ast.KeyValueExpr)
			if !ok {
				continue
			}
			if k, ok := stringLiteralValue(kv.Key); ok {
				out[k] = true
			}
		}
		return out, true
	case *ast.Ident:
		if keys, ok := ins.localMaps[v.Name]; ok {
			return keys, true
		}
		return nil, false
	case *ast.CallExpr:
		name := callName(v)
		switch name {
		case "rawDetailParams":
			return map[string]bool{"detail": true}, true
		case "localizedParamsPtr", "CloneMessageParams":
			if len(v.Args) == 1 {
				return ins.extractStaticMapKeys(v.Args[0])
			}
		}
		return nil, false
	default:
		return nil, false
	}
}

func (ins *emitterInspector) addViolation(pos token.Pos, msg string) {
	line := ins.fset.Position(pos).Line
	ins.violations = append(ins.violations, fmt.Sprintf("%s:%d: %s", ins.relPath, line, msg))
}

func isRuntimeKeyPrefix(s string) bool {
	for _, prefix := range []string{"audit_summary.", "ci.", "diag.", "event_msg.", "queue_err.", "rec."} {
		if strings.HasPrefix(s, prefix) {
			return true
		}
	}
	return false
}

func extractRuntimeKeyExpr(expr ast.Expr) (string, bool) {
	if s, ok := stringLiteralValue(expr); ok && isRuntimeKeyPrefix(s) {
		return s, true
	}
	if call, ok := expr.(*ast.CallExpr); ok && isSingleStringWrapper(call) && len(call.Args) == 1 {
		if s, ok := stringLiteralValue(call.Args[0]); ok && isRuntimeKeyPrefix(s) {
			return s, true
		}
	}
	return "", false
}

func isSingleStringWrapper(call *ast.CallExpr) bool {
	switch callName(call) {
	case "strPtrOrNil", "strPtr", "string":
		return true
	default:
		return false
	}
}

func callName(call *ast.CallExpr) string {
	switch fn := call.Fun.(type) {
	case *ast.Ident:
		return fn.Name
	case *ast.SelectorExpr:
		return fn.Sel.Name
	default:
		return ""
	}
}

func stringLiteralValue(expr ast.Expr) (string, bool) {
	lit, ok := expr.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return "", false
	}
	val, err := strconv.Unquote(lit.Value)
	if err != nil {
		return "", false
	}
	return val, true
}

func isNilIdent(expr ast.Expr) bool {
	id, ok := expr.(*ast.Ident)
	return ok && id.Name == "nil"
}

func exprKeyTargetName(expr ast.Expr) (string, bool) {
	switch v := expr.(type) {
	case *ast.Ident:
		return v.Name, true
	case *ast.SelectorExpr:
		base, ok := exprKeyTargetName(v.X)
		if !ok {
			return "", false
		}
		return base + "." + v.Sel.Name, true
	default:
		return "", false
	}
}
