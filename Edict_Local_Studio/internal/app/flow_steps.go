package app

import (
	"fmt"
	"go/ast"
	"go/token"
	"path"
	"strconv"
	"strings"
	"unicode/utf8"
)

func (a *analysis) location(fn function, n ast.Node) string {
	return fmt.Sprintf("%s:%d", fn.path, a.files.PositionFor(n.Pos(), false).Line)
}

func (a *analysis) source(fn function, n ast.Node) string {
	start := a.files.PositionFor(n.Pos(), false).Offset
	end := a.files.PositionFor(n.End(), false).Offset
	text := strings.Join(strings.Fields(string(fn.src[start:end])), " ")
	if utf8.RuneCountInString(text) > 110 {
		return string([]rune(text)[:110]) + "…"
	}
	return text
}

func (a *analysis) resolve(fn function, call *ast.CallExpr) (function, bool) {
	var name, pkg string
	switch callee := call.Fun.(type) {
	case *ast.Ident:
		if callee.Obj != nil && callee.Obj.Kind != ast.Fun {
			return function{}, false
		}
		name = callee.Name
	case *ast.SelectorExpr:
		name = callee.Sel.Name
		alias, ok := callee.X.(*ast.Ident)
		if !ok || alias.Obj != nil {
			return function{}, false
		}
		for _, imp := range fn.file.Imports {
			value, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				continue
			}
			local := path.Base(value)
			if imp.Name != nil {
				local = imp.Name.Name
			}
			if local == alias.Name {
				pkg = value
				break
			}
		}
		if pkg == "" {
			return function{}, false
		}
	default:
		return function{}, false
	}
	var target function
	for _, candidate := range a.functions[name] {
		if candidate.decl.Recv != nil {
			continue
		}
		if pkg == "" && (candidate.dir != fn.dir || candidate.file.Name.Name != fn.file.Name.Name) || pkg != "" && candidate.pkg != pkg {
			continue
		}
		if target.decl != nil {
			return function{}, false
		}
		target = candidate
	}
	return target, target.decl != nil
}

// walk follows explicit alternatives. A return ends only its own path.
func (a *analysis) walk(fn function, stmts []ast.Stmt, parent int, condition string, depth int) {
	a.trace(fn, stmts, parent, condition, depth, nil)
}

func (a *analysis) trace(fn function, stmts []ast.Stmt, parent int, condition string, depth int, resume func(int)) {
	r := a.result
	add := func(label string, n ast.Node) int {
		if len(r.Steps) >= 100 {
			r.warn("部分路径达到展开上限，待核实")
			return parent
		}
		r.Steps = append(r.Steps, FlowStep{label, a.location(fn, n), parent, condition})
		return len(r.Steps) - 1
	}
	for len(stmts) > 0 {
		if len(r.Steps) >= 100 || depth > 10 {
			r.warn("部分路径达到展开上限，待核实")
			return
		}
		stmt := stmts[0]
		stmts = stmts[1:]
		switch s := stmt.(type) {
		case *ast.SwitchStmt:
			if s.Init != nil {
				parent = add(a.source(fn, s.Init), s.Init)
				condition = ""
			}
			tag := "按条件匹配"
			if s.Tag != nil {
				tag = a.source(fn, s.Tag)
			}
			parent = add("判断 · "+tag, s)
			hasDefault := false
			for _, clause := range s.Body.List {
				if len(r.Steps) >= 100 {
					r.warn("部分路径达到展开上限，待核实")
					return
				}
				c := clause.(*ast.CaseClause)
				label := "其他情况"
				if c.List == nil {
					hasDefault = true
				} else {
					var values []string
					for _, expr := range c.List {
						values = append(values, a.source(fn, expr))
					}
					label = "匹配 · " + strings.Join(values, "、")
				}
				condition = ""
				branch := add(label, c)
				body := c.Body
				for i, item := range body {
					if b, ok := item.(*ast.BranchStmt); ok && b.Tok == token.BREAK && b.Label == nil {
						body = body[:i]
						break
					}
				}
				a.trace(fn, append(body[:len(body):len(body)], stmts...), branch, "", depth+1, resume)
			}
			if !hasDefault {
				a.trace(fn, stmts, parent, "未命中", depth+1, resume)
			}
			return
		case *ast.IfStmt:
			if s.Init != nil {
				parent = add(a.source(fn, s.Init), s.Init)
				condition = ""
			}
			parent = add("判断 · "+a.source(fn, s.Cond), s.Cond)
			yes := append([]ast.Stmt{}, s.Body.List...)
			var no []ast.Stmt
			if block, ok := s.Else.(*ast.BlockStmt); ok {
				no = append(no, block.List...)
			} else if s.Else != nil {
				no = append(no, s.Else)
			}
			a.trace(fn, append(yes, stmts...), parent, "成立", depth+1, resume)
			a.trace(fn, append(no, stmts...), parent, "不成立", depth+1, resume)
			return
		case *ast.ReturnStmt:
			if len(s.Results) == 1 {
				if call, ok := s.Results[0].(*ast.CallExpr); ok {
					if next, found := a.resolve(fn, call); found {
						parent = add("返回调用结果 · "+a.source(fn, call), s)
						a.trace(next, next.decl.Body.List, parent, "", depth+1, resume)
						return
					}
				}
			}
			label := "返回"
			if len(s.Results) > 0 {
				label += " · " + strings.TrimPrefix(a.source(fn, s), "return ")
			}
			index := add(label, s)
			if resume != nil {
				resume(index)
			}
			return
		case *ast.ExprStmt, *ast.AssignStmt, *ast.IncDecStmt, *ast.DeclStmt:
		default:
			add("待核实 · 当前控制流未展开", s)
			r.warn("遇到未支持的控制流，已在对应位置停止")
			return
		}
		var call *ast.CallExpr
		switch s := stmt.(type) {
		case *ast.ExprStmt:
			call, _ = s.X.(*ast.CallExpr)
		case *ast.AssignStmt:
			if len(s.Rhs) == 1 {
				call, _ = s.Rhs[0].(*ast.CallExpr)
			}
		}
		if call != nil {
			if id, ok := call.Fun.(*ast.Ident); ok && id.Name == "panic" {
				add(a.source(fn, stmt), stmt)
				return
			}
			if next, found := a.resolve(fn, call); found {
				parent = add("调用 · "+a.source(fn, stmt), stmt)
				r.Steps[parent].Evidence += " → " + a.location(next, next.decl)
				continuation := resume
				if len(stmts) > 0 {
					continuation = func(last int) { a.trace(fn, stmts, last, "", depth, resume) }
				}
				a.trace(next, next.decl.Body.List, parent, "", depth+1, continuation)
				return
			}
		}
		label := a.source(fn, stmt)
		for _, comment := range fn.file.Comments {
			if a.files.PositionFor(comment.End(), false).Line+1 == a.files.PositionFor(stmt.Pos(), false).Line {
				if note := strings.TrimSpace(comment.Text()); note != "" && len(note) < 180 {
					label = note + " · " + label
				}
			}
		}
		parent = add(label, stmt)
		condition = ""
	}
	if resume != nil {
		if condition != "" {
			parent = add("返回调用方", fn.decl.Body)
		}
		resume(parent)
		return
	}
	add("待核实 · 未定位显式结果", fn.decl.Body)
	r.warn("部分路径未定位显式结果，请核对后续业务处理")
}
