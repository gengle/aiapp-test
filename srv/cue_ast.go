package srv

import (
	"encoding/json"
	"fmt"
	"reflect"

	"cuelang.org/go/cue/ast"
	"cuelang.org/go/cue/parser"
	"cuelang.org/go/cue/token"
)

// parseCueAST parses CUE source and returns a JSON representation of the AST.
func parseCueAST(src string) (string, error) {
	f, err := parser.ParseFile("input.cue", src, parser.ParseComments)
	if err != nil {
		return "", err
	}
	tree := nodeToMap(f)
	data, err := json.MarshalIndent(tree, "", "  ")
	if err != nil {
		return "", fmt.Errorf("marshal AST: %w", err)
	}
	return string(data) + "\n", nil
}

// nodeToMap recursively converts an ast.Node into a JSON-friendly map.
func nodeToMap(n ast.Node) map[string]any {
	if n == nil || reflect.ValueOf(n).IsNil() {
		return nil
	}

	m := map[string]any{
		"type": typeName(n),
	}

	// Add position info
	if p := n.Pos(); p.IsValid() {
		m["pos"] = p.String()
	}

	switch x := n.(type) {
	case *ast.File:
		m["decls"] = nodeSlice(x.Decls)

	case *ast.Field:
		m["label"] = nodeToMap(x.Label)
		m["value"] = nodeToMap(x.Value)
		if x.Token != token.ILLEGAL {
			m["token"] = x.Token.String()
		}
		if len(x.Attrs) > 0 {
			attrs := make([]any, len(x.Attrs))
			for i, a := range x.Attrs {
				attrs[i] = nodeToMap(a)
			}
			m["attrs"] = attrs
		}

	case *ast.StructLit:
		m["elts"] = nodeSlice(x.Elts)

	case *ast.ListLit:
		m["elts"] = exprSlice(x.Elts)

	case *ast.BinaryExpr:
		m["op"] = x.Op.String()
		m["x"] = nodeToMap(x.X)
		m["y"] = nodeToMap(x.Y)

	case *ast.UnaryExpr:
		m["op"] = x.Op.String()
		m["x"] = nodeToMap(x.X)

	case *ast.SelectorExpr:
		m["x"] = nodeToMap(x.X)
		m["sel"] = nodeToMap(x.Sel)

	case *ast.IndexExpr:
		m["x"] = nodeToMap(x.X)
		m["index"] = nodeToMap(x.Index)

	case *ast.CallExpr:
		m["fun"] = nodeToMap(x.Fun)
		m["args"] = exprSlice(x.Args)

	case *ast.ParenExpr:
		m["x"] = nodeToMap(x.X)

	case *ast.Ident:
		m["name"] = x.Name

	case *ast.BasicLit:
		m["kind"] = x.Kind.String()
		m["value"] = x.Value

	case *ast.Interpolation:
		parts := make([]any, len(x.Elts))
		for i, e := range x.Elts {
			parts[i] = nodeToMap(e)
		}
		m["elts"] = parts

	case *ast.Comprehension:
		clauses := make([]any, len(x.Clauses))
		for i, c := range x.Clauses {
			clauses[i] = nodeToMap(c)
		}
		m["clauses"] = clauses
		m["value"] = nodeToMap(x.Value)

	case *ast.ForClause:
		if x.Key != nil {
			m["key"] = nodeToMap(x.Key)
		}
		m["value"] = nodeToMap(x.Value)
		m["source"] = nodeToMap(x.Source)

	case *ast.IfClause:
		m["condition"] = nodeToMap(x.Condition)

	case *ast.LetClause:
		m["ident"] = nodeToMap(x.Ident)
		m["expr"] = nodeToMap(x.Expr)

	case *ast.Attribute:
		m["text"] = x.Text

	case *ast.CommentGroup:
		var lines []string
		for _, c := range x.List {
			lines = append(lines, c.Text)
		}
		m["lines"] = lines

	case *ast.ImportDecl:
		specs := make([]any, len(x.Specs))
		for i, s := range x.Specs {
			specs[i] = nodeToMap(s)
		}
		m["specs"] = specs

	case *ast.ImportSpec:
		if x.Name != nil {
			m["name"] = nodeToMap(x.Name)
		}
		m["path"] = nodeToMap(x.Path)

	case *ast.Ellipsis:
		if x.Type != nil {
			m["type"] = nodeToMap(x.Type)
		}

	case *ast.BottomLit:
		// _|_ literal, no extra fields

	case *ast.Func:
		m["args"] = exprSlice(x.Args)
		m["ret"] = nodeToMap(x.Ret)
	}

	return m
}

func nodeSlice(nodes []ast.Decl) []any {
	result := make([]any, 0, len(nodes))
	for _, n := range nodes {
		result = append(result, nodeToMap(n))
	}
	return result
}

func exprSlice(exprs []ast.Expr) []any {
	result := make([]any, 0, len(exprs))
	for _, e := range exprs {
		result = append(result, nodeToMap(e))
	}
	return result
}

func typeName(n ast.Node) string {
	t := fmt.Sprintf("%T", n)
	// Strip package prefix: *ast.Field -> Field
	for i := len(t) - 1; i >= 0; i-- {
		if t[i] == '.' {
			return t[i+1:]
		}
	}
	return t
}
