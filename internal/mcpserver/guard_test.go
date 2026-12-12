package mcpserver

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// mcpserverDir is the only directory under internal/ that may import net/http.
const mcpserverDir = "internal/mcpserver"

// bannedSelector reports whether pkgPath.name breaks a hard rule from AGENTS.md section 2.
func bannedSelector(pkgPath, name string) bool {
	switch pkgPath {
	case "fmt":
		return strings.HasPrefix(name, "Print")
	case "log":
		return strings.HasPrefix(name, "Print") || strings.HasPrefix(name, "Fatal") || strings.HasPrefix(name, "Panic")
	case "os":
		return name == "Stdout"
	case "net":
		return strings.HasPrefix(name, "Dial")
	case "net/http":
		switch name {
		case "DefaultClient", "Client", "Get", "Head", "Post", "PostForm",
			"DefaultServeMux", "Handle", "HandleFunc":
			return true
		}
		return strings.HasPrefix(name, "NewRequest") || strings.HasPrefix(name, "ListenAndServe")
	}
	return false
}

// checkSource parses one file and returns its violations. dir is the slash-separated
// directory of the file relative to the repo root, such as internal/engine.
func checkSource(t *testing.T, filename, dir string, src any) []string {
	t.Helper()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, filename, src, parser.SkipObjectResolution)
	if err != nil {
		t.Fatalf("parse %s: %v", filename, err)
	}

	var found []string
	report := func(pos token.Pos, msg string) {
		found = append(found, fset.Position(pos).String()+": "+msg)
	}

	// Map each local import name to its path so a renamed import is still caught.
	locals := make(map[string]string)
	for _, spec := range file.Imports {
		importPath, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			t.Fatalf("unquote import in %s: %v", filename, err)
		}
		if importPath == "net/http" && dir != mcpserverDir {
			report(spec.Pos(), "net/http may only be imported in "+mcpserverDir)
		}
		name := path.Base(importPath)
		if spec.Name != nil {
			name = spec.Name.Name
		}
		switch name {
		case "_":
			continue
		case ".":
			// A dot import hides the package name from every check below.
			switch importPath {
			case "fmt", "log", "os", "net", "net/http":
				report(spec.Pos(), "dot import of "+importPath)
			}
			continue
		}
		locals[name] = importPath
	}

	ast.Inspect(file, func(n ast.Node) bool {
		switch v := n.(type) {
		case *ast.SelectorExpr:
			ident, ok := v.X.(*ast.Ident)
			if !ok {
				return true
			}
			if pkgPath, ok := locals[ident.Name]; ok && bannedSelector(pkgPath, v.Sel.Name) {
				report(v.Pos(), "forbidden "+pkgPath+"."+v.Sel.Name)
			}
		case *ast.CallExpr:
			ident, ok := v.Fun.(*ast.Ident)
			if ok && (ident.Name == "print" || ident.Name == "println") {
				report(v.Pos(), "forbidden builtin "+ident.Name)
			}
		}
		return true
	})
	return found
}

// TestCheckSource proves the guard fails on the violations it exists to catch.
func TestCheckSource(t *testing.T) {
	tests := []struct {
		name string
		dir  string
		src  string
		want int
	}{
		{"clean", "internal/engine", "package x\nimport \"log/slog\"\nvar _ = slog.Info\n", 0},
		{"fmt print", "internal/engine", "package x\nimport \"fmt\"\nfunc f() { fmt.Println() }\n", 1},
		{"renamed fmt", "internal/engine", "package x\nimport out \"fmt\"\nfunc f() { out.Printf(\"\") }\n", 1},
		{"log fatal", "internal/engine", "package x\nimport \"log\"\nfunc f() { log.Fatalf(\"\") }\n", 1},
		{"builtin println", "internal/engine", "package x\nfunc f() { println() }\n", 1},
		{"renamed os stdout", "internal/engine", "package x\nimport sys \"os\"\nvar _ = sys.Stdout\n", 1},
		{"net dial", "internal/engine", "package x\nimport \"net\"\nvar _ = net.DialTimeout\n", 1},
		{"http outside mcpserver", "internal/engine", "package x\nimport \"net/http\"\nvar _ http.Handler\n", 1},
		{"renamed http client in mcpserver", mcpserverDir, "package x\nimport h \"net/http\"\nvar _ = h.DefaultClient\n", 1},
		{"http server in mcpserver", mcpserverDir, "package x\nimport \"net/http\"\nvar _ http.Handler\nvar _ = http.NewServeMux\n", 0},
		{"dot import of http", "internal/engine", "package x\nimport . \"net/http\"\n", 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := checkSource(t, "x.go", tt.dir, tt.src)
			if len(got) != tt.want {
				t.Errorf("checkSource() = %v; want %d violations", got, tt.want)
			}
		})
	}
}

// TestInternalPackagesFollowHardRules scans every non-test file under internal/.
func TestInternalPackagesFollowHardRules(t *testing.T) {
	root := filepath.Join("..", "..")
	var violations []string
	checked := 0
	err := filepath.WalkDir(filepath.Join(root, "internal"), func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return nil
		}
		rel, err := filepath.Rel(root, filepath.Dir(p))
		if err != nil {
			return err
		}
		checked++
		violations = append(violations, checkSource(t, p, filepath.ToSlash(rel), nil)...)
		return nil
	})
	if err != nil {
		t.Fatalf("walk internal: %v", err)
	}
	if checked == 0 {
		t.Fatal("no source files found under internal/")
	}
	sort.Strings(violations)
	for _, v := range violations {
		t.Error(v)
	}
}
