package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// englishTexts collects the English texts from the source code.
func englishTexts(t *testing.T) map[string]bool {
	texts := map[string]bool{}
	files, _ := filepath.Glob("*.go")
	text := func(e ast.Expr) (string, bool) {
		l, ok := e.(*ast.BasicLit)
		if !ok || l.Kind != token.STRING {
			return "", false
		}
		s, err := strconv.Unquote(l.Value)
		return strings.Trim(s, "\n"), err == nil
	}
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		pair := func(list []ast.Expr) {
			for i := 0; i+1 < len(list); i++ {
				a, ok1 := text(list[i])
				b, ok2 := text(list[i+1])
				if ok1 && ok2 && (a != b || strings.ContainsAny(b, "abcdefghijklmnopqrstuvwxyz")) {
					texts[b] = true
					return
				}
			}
		}
		ast.Inspect(f, func(n ast.Node) bool {
			switch v := n.(type) {
			case *ast.CallExpr:
				name := ""
				switch f := v.Fun.(type) {
				case *ast.Ident:
					name = f.Name
				case *ast.SelectorExpr: // methods of builder
					name = f.Sel.Name
				}
				switch name {
				case "tr", "label", "note", "button", "toggle", "stepper", "color":
					pair(v.Args)
				}
			case *ast.CompositeLit: // {{"Polish", "English"}, ...}
				a, ok := v.Type.(*ast.ArrayType)
				if !ok {
					break
				}
				_, pairs := a.Elt.(*ast.ArrayType)
				if id, ok := a.Elt.(*ast.Ident); pairs || ok && id.Name == "segment" {
					for _, e := range v.Elts {
						if c, ok := e.(*ast.CompositeLit); ok {
							pair(c.Elts)
						}
					}
				}
			}
			return true
		})
	}
	return texts
}

func TestTranslations(t *testing.T) {
	verb := regexp.MustCompile(`%(\[\d\])?([dsv%])`)
	verbs := func(s string) string {
		var l []string
		for _, m := range verb.FindAllStringSubmatch(s, -1) {
			l = append(l, m[2])
		}
		sort.Strings(l)
		return strings.Join(l, "")
	}
	texts := englishTexts(t)
	if len(texts) < 100 {
		t.Fatal("too few texts found:", len(texts))
	}
	for _, l := range languages {
		if l.code == "en" || l.code == "pl" {
			continue
		}
		m, err := loadTranslation(l.code)
		if err != nil {
			t.Fatal(l.code, err)
		}
		for s := range texts {
			if m[s] == "" && s != appName {
				t.Errorf("%s: missing %q", l.code, s)
			}
		}
		for en, s := range m {
			if !texts[en] {
				t.Errorf("%s: unused %q", l.code, en)
			}
			if verbs(en) != verbs(s) {
				t.Errorf("%s: placeholders differ in %q", l.code, en)
			}
		}
	}
}
