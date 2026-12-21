package app

import (
	"fmt"
	"go/ast"
	"go/token"
	"regexp"
	"strconv"
	"strings"
	"text/scanner"
)

type route struct {
	key, location string
	owner         function
	handler       ast.Expr
}

var staticRoute = regexp.MustCompile(`^(GET|POST|DELETE|PUT|PATCH) /[a-zA-Z0-9_./-]*$`)

func (a *analysis) readRoutes(fn function) {
	ast.Inspect(fn.decl.Body, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok || len(call.Args) != 2 {
			return true
		}
		selector, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		literal, ok := call.Args[0].(*ast.BasicLit)
		if !ok || literal.Kind != token.STRING {
			return true
		}
		pattern, err := strconv.Unquote(literal.Value)
		if err != nil {
			return true
		}
		method := selector.Sel.Name
		if method != "HandleFunc" {
			pattern = method + " " + pattern
		}
		if staticRoute.MatchString(pattern) {
			a.routes = append(a.routes, route{pattern, a.location(fn, call), fn, call.Args[1]})
		}
		return true
	})
}

type clientEntry struct {
	location, request, key string
	guard, earlyReturn     FlowStep
}
type jsToken struct {
	text         string
	line, offset int
}

var jsName = regexp.MustCompile(`^[a-zA-Z_$][a-zA-Z0-9_$]*$`)

var scriptBlock = regexp.MustCompile(`(?is)<script\b[^>]*>(.*?)</script\s*>`)

// Only a direct request in a named function is a candidate. Never execute project JS.
func (a *analysis) readClient(file string, src []byte, ext string) {
	body := string(src)
	if !strings.Contains(body, a.entry) {
		return
	}
	if ext == ".vue" {
		for _, m := range scriptBlock.FindAllStringSubmatchIndex(body, -1) {
			a.script(file, body[m[2]:m[3]], strings.Count(body[:m[2]], "\n"))
		}
	} else {
		a.script(file, body, 0)
	}
}

func (a *analysis) script(file, body string, offset int) {
	var s scanner.Scanner
	s.Init(strings.NewReader(body))
	s.Mode = scanner.ScanIdents | scanner.ScanChars | scanner.ScanStrings | scanner.ScanRawStrings | scanner.ScanComments | scanner.SkipComments
	// JavaScript uses single quotes for strings of arbitrary length.
	s.Error = func(*scanner.Scanner, string) {}
	var tokens []jsToken
	for s.Scan() != scanner.EOF {
		tokens = append(tokens, jsToken{s.TokenText(), s.Line + offset, s.Offset})
	}
	at := func(i int) string {
		if i < 0 || i >= len(tokens) {
			return ""
		}
		return tokens[i].text
	}
	for i, t := range tokens {
		if t.text != a.entry {
			continue
		}
		j := i + 1
		arrow := at(i-1) == "const" || at(i-1) == "let"
		if arrow && at(j) == "=" {
			j++
			if at(j) == "async" {
				j++
			}
		} else if at(i-1) != "function" {
			continue
		}
		if at(j) != "(" {
			continue
		}
		depth := 1
		for j++; j < len(tokens) && depth > 0; j++ {
			switch at(j) {
			case "(":
				depth++
			case ")":
				depth--
			}
		}
		if arrow {
			if at(j) != "=" || at(j+1) != ">" {
				continue
			}
			j += 2
		}
		if at(j) != "{" {
			continue
		}
		c := clientEntry{location: fmt.Sprintf("%s:%d", file, t.line)}
		j++
		if at(j) == "if" && at(j+1) == "(" {
			start := j
			j += 2
			depth := 1
			for j < len(tokens) && j-start < 50 {
				switch at(j) {
				case "(":
					depth++
				case ")":
					depth--
				case "{", "}", ";":
					depth = -1
				}
				if depth <= 0 {
					break
				}
				j++
			}
			closeParen := j
			j++
			block := at(j) == "{"
			if block {
				j++
			}
			if depth != 0 || closeParen == start+2 || at(j) != "return" {
				a.clients = append(a.clients, c)
				continue
			}
			ret := j
			j++
			if at(j) != ";" && at(j) != "}" && j < len(tokens) && tokens[j].line == tokens[ret].line {
				if jsName.MatchString(at(j)) || jsLiteral(at(j)) != "" {
					j++
				}
			}
			end := j
			newStatement := !block && j < len(tokens) && tokens[j].line > tokens[ret].line && jsName.MatchString(at(j))
			if at(j) == ";" {
				j++
			} else if !newStatement && (!block || at(j) != "}") {
				a.clients = append(a.clients, c)
				continue
			}
			if block {
				if at(j) != "}" {
					a.clients = append(a.clients, c)
					continue
				}
				j++
			}
			condition := strings.TrimSpace(body[tokens[start+2].offset:tokens[closeParen].offset])
			c.guard = FlowStep{"判断 · " + condition, fmt.Sprintf("%s:%d", file, tokens[start].line), 0, ""}
			label := "返回"
			if end > ret+1 {
				label += " · " + at(ret+1)
			}
			c.earlyReturn = FlowStep{label, fmt.Sprintf("%s:%d", file, tokens[ret].line), 1, "成立"}
		}
		if (at(j) == "const" || at(j) == "let" || at(j) == "var") && jsName.MatchString(at(j+1)) && at(j+2) == "=" {
			j += 3
		} else if at(j) == "return" {
			if j+1 >= len(tokens) || tokens[j+1].line != tokens[j].line {
				a.clients = append(a.clients, c)
				continue
			}
			j++
		}
		if at(j) == "await" {
			j++
		}
		start := j
		method := ""
		if at(j) == "fetch" && at(j+1) == "(" {
			j += 2
			if at(j+1) == ")" {
				method = "GET"
			} else if at(j+1) == "," && at(j+2) == "{" {
				method = fetchMethod(tokens[j+3:])
			}
		} else if at(j) == "axios" && at(j+1) == "." && at(j+3) == "(" {
			method = strings.ToUpper(at(j + 2))
			j += 4
		}
		if j < len(tokens) && (at(j+1) == ")" || at(j+1) == ",") {
			key := method + " " + jsLiteral(at(j))
			if staticRoute.MatchString(key) {
				c.key = key
				c.request = fmt.Sprintf("%s:%d", file, tokens[start].line)
			}
		}
		a.clients = append(a.clients, c)
	}
}

// Only accept explicit object properties. A spread or computed key can override method.
func fetchMethod(options []jsToken) string {
	method := ""
	for len(options) >= 3 {
		key := options[0].text
		if !jsName.MatchString(key) {
			key = jsLiteral(key)
		}
		if key == "" || strings.Contains(key, "\\") || options[1].text != ":" {
			return ""
		}
		options = options[2:]
		depth := 0
		i := 0
		for ; i < len(options); i++ {
			t := options[i].text
			if depth == 0 && (t == "," || t == "}") {
				break
			}
			switch t {
			case "(", "[", "{":
				depth++
			case ")", "]", "}":
				depth--
			}
			if depth < 0 {
				return ""
			}
		}
		if i == 0 || i >= len(options) {
			return ""
		}
		if key == "method" {
			if i != 1 || method != "" {
				return ""
			}
			method = strings.ToUpper(jsLiteral(options[0].text))
			if method == "" {
				return ""
			}
		}
		if options[i].text == "}" || i+1 < len(options) && options[i+1].text == "}" {
			return method
		}
		options = options[i+1:]
	}
	return ""
}

func jsLiteral(s string) string {
	if len(s) < 2 || s[0] != s[len(s)-1] || (s[0] != '\'' && s[0] != '"' && s[0] != '`') {
		return ""
	}
	return s[1 : len(s)-1]
}

func (a *analysis) traceClient(c clientEntry) {
	r := a.result
	r.Steps = append(r.Steps, FlowStep{Label: a.entry, Evidence: c.location, Parent: -1})
	parent, condition := 0, ""
	if c.guard.Label != "" {
		r.Steps = append(r.Steps, c.guard, c.earlyReturn)
		parent, condition = 1, "不成立"
	}
	if c.key == "" {
		r.Steps = append(r.Steps, FlowStep{"待核实 · 后续请求不明确", c.location, parent, condition})
		r.warn("未识别入口开头的明确静态请求，后续路径待核实")
		return
	}
	r.Steps = append(r.Steps, FlowStep{Label: "发起请求 · " + c.key, Evidence: c.request, Parent: parent, Condition: condition})
	request := len(r.Steps) - 1
	var matched []route
	for _, item := range a.routes {
		if item.key == c.key {
			matched = append(matched, item)
		}
	}
	if len(matched) != 1 {
		r.warn("没有唯一匹配的 Go 路由，请核对服务、前缀和授权范围")
		return
	}
	item := matched[0]
	fn, ok := a.resolve(item.owner, &ast.CallExpr{Fun: item.handler})
	if !ok {
		r.warn("匹配到路由，但无法唯一定位处理函数：" + item.location)
		return
	}
	r.warn("跨端连接为静态候选，请核对实际部署、路由前缀和请求配置")
	r.Steps = append(r.Steps, FlowStep{Label: "候选路由 · " + fn.decl.Name.Name, Evidence: c.request + " → " + item.location + " → " + a.location(fn, fn.decl), Parent: request, Condition: "待核实"})
	a.walk(fn, fn.decl.Body.List, request+1, "", 0)
}
