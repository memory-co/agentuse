package architecture

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// Endpoint discovery, task orchestration and native execution must have separate
// package boundaries. A new endpoint mode cannot bypass these owners in the CLI.
func TestClientServiceDependencies(t *testing.T) {
	root := filepath.Join("..", "..", "client", "internal", "service")
	const prefix = "github.com/memory-co/agentuse/client/internal/service"
	allowed := map[string]map[string]bool{
		"endpoint": {}, "setting": {}, "session": {"endpoint": true, "setting": true}, "harness": {}, "run": {"endpoint": true, "setting": true, "session": true, "harness": true},
	}
	e := filepath.WalkDir(root, func(path string, d fs.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") {
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		parts := strings.Split(filepath.ToSlash(rel), "/")
		if len(parts) == 1 {
			if d.Name() != "services.go" && !strings.HasSuffix(d.Name(), "_test.go") {
				t.Errorf("top-level service file %s must belong to one of the five service packages", rel)
			}
			return nil
		}
		owner := parts[0]
		deps, ok := allowed[owner]
		if !ok {
			t.Errorf("unexpected service package %s", owner)
			return nil
		}
		file, e := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if e != nil {
			return e
		}
		for _, im := range file.Imports {
			value, _ := strconv.Unquote(im.Path.Value)
			if strings.HasPrefix(value, "github.com/memory-co/agentuse/internal/harness") {
				t.Errorf("%s reintroduces native adapter logic into client", rel)
			}
			if value == prefix {
				t.Errorf("%s imports the composition layer", rel)
			}
			if strings.HasPrefix(value, prefix+"/") {
				peer := strings.Split(strings.TrimPrefix(value, prefix+"/"), "/")[0]
				if peer != owner && !deps[peer] {
					t.Errorf("%s imports service %s outside its responsibility", rel, peer)
				}
			}
		}
		if owner == "harness" && !strings.HasSuffix(d.Name(), "_test.go") {
			ast.Inspect(file, func(node ast.Node) bool {
				if selector, ok := node.(*ast.SelectorExpr); ok && (selector.Sel.Name == "WorkToken" || selector.Sel.Name == "WorkRole" || selector.Sel.Name == "AttemptID" || selector.Sel.Name == "Dispatch") {
					t.Errorf("%s inspects work identity inside the execution adapter; business policy belongs to server", rel)
				}
				return true
			})
		}
		for _, decl := range file.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok {
				continue
			}
			for _, spec := range gen.Specs {
				if ts, ok := spec.(*ast.TypeSpec); ok && ts.Name.Name == "LocalService" {
					t.Errorf("%s reintroduces a standalone service for an endpoint mode", rel)
				}
			}
		}
		return nil
	})
	if e != nil {
		t.Fatal(e)
	}
}

func TestClientFileUtilitiesHaveNoBusinessLayer(t *testing.T) {
	root := filepath.Join("..", "..", "client", "internal")
	if _, err := os.Stat(filepath.Join(root, "store")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("client store layer must not be reintroduced", err)
	}
	err := filepath.WalkDir(filepath.Join(root, "fileutil"), func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") {
			return nil
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, im := range file.Imports {
			value, _ := strconv.Unquote(im.Path.Value)
			if strings.HasPrefix(value, "github.com/memory-co/agentuse/") {
				t.Errorf("generic file utility %s imports business package %s", path, value)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// Server owns business inputs and projections, never the local adapter runtime.
func TestServerDoesNotImportHarnessExecution(t *testing.T) {
	root := filepath.Join("..", "..", "server")
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == "node_modules" || d.Name() == "dist" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, im := range f.Imports {
			value, _ := strconv.Unquote(im.Path.Value)
			for _, prefix := range []string{"github.com/memory-co/agentuse/internal/harness", "github.com/memory-co/agentuse/client/internal/service/harness"} {
				if strings.HasPrefix(value, prefix) {
					t.Errorf("server %s imports local execution %s", path, value)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// File storage owns immutable objects and path versions. Its callers own
// permissions, quotas, and when to remove business references.
func TestServerFileStorageDoesNotImportBusinessLayers(t *testing.T) {
	root := filepath.Join("..", "..", "server", "internal", "service", "file")
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") {
			return err
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, im := range file.Imports {
			value, _ := strconv.Unquote(im.Path.Value)
			switch value {
			case "github.com/memory-co/agentuse/internal/attachment",
				"github.com/memory-co/agentuse/server/internal/database",
				"github.com/memory-co/agentuse/server/internal/database/models":
				continue
			}
			if value == "database/sql" || strings.HasPrefix(value, "github.com/memory-co/agentuse/") {
				t.Errorf("file storage %s imports a business dependency %s", path, value)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// Work is Server business policy. The Client may carry opaque instructions and
// credentials, but must not choose work roles or implement work tool commands.
func TestClientDoesNotInterpretWorkBusinessPolicy(t *testing.T) {
	root := filepath.Join("..", "..", "client", "internal")
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			return err
		}
		ast.Inspect(file, func(node ast.Node) bool {
			switch value := node.(type) {
			case *ast.SelectorExpr:
				switch value.Sel.Name {
				case "WorkID", "WorkToken", "WorkRole", "HasWork", "WorkClient":
					t.Errorf("%s interprets Server Work policy: %s", path, value.Sel.Name)
				}
			case *ast.FuncDecl:
				if value.Name.Name == "runWork" {
					t.Errorf("%s owns a Work CLI", path)
				}
			case *ast.BasicLit:
				if value.Kind == token.STRING {
					literal, _ := strconv.Unquote(value.Value)
					for _, business := range []string{"AGENTUSE_WORK", "context work", "agentuse work"} {
						if strings.Contains(literal, business) {
							t.Errorf("%s embeds Work-specific runtime behavior", path)
						}
					}
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
