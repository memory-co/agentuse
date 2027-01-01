package architecture

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// Sharing a SQL transaction does not transfer ownership of the affected tables.
// Check inline SQL and database constants so an orchestrator cannot quietly acquire
// another domain's writes when new cleanup/publication paths are added.
func TestServerServicesWriteTheirOwnTables(t *testing.T) {
	root := filepath.Join("..", "..", "server", "internal")
	constants := map[string]string{}
	databaseFiles, err := filepath.Glob(filepath.Join(root, "database", "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range databaseFiles {
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range f.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok || gen.Tok != token.CONST {
				continue
			}
			for _, spec := range gen.Specs {
				value := spec.(*ast.ValueSpec)
				if len(value.Names) == 1 && len(value.Values) == 1 {
					if literal, ok := value.Values[0].(*ast.BasicLit); ok && literal.Kind == token.STRING {
						constants[value.Names[0].Name], _ = strconv.Unquote(literal.Value)
					}
				}
			}
		}
	}
	owners := map[string]string{
		"channels": "channel", "providers": "provider", "nodes": "node", "node_closure": "node",
		"operations":           "operation",
		"resource_permissions": "permission",
		"pages":                "page", "page_assets": "page", "page_publications": "page", "metric_series": "metric", "metric_samples": "metric",
		"users":         "user",
		"node_pendings": "client", "node_harnesses": "client", "node_ports": "node", "ingresses": "ingress",
		"agents": "agent", "agent_versions": "agent", "agent_assets": "agent",
		"conversations": "conversation", "conversation_rounds": "conversation", "messages": "conversation",
		"conversation_member": "conversation",
		"inbox":               "inbox", "inbox_notification": "inbox",
		"conversation_agent_bindings": "conversation", "conversation_run_delegations": "conversation",
		"file": "file", "file_use": "file",
		"run_inputs": "run", "run_file_outputs": "run", "runs": "run", "run_events": "run", "decisions": "decision", "run_controls": "run",
		"server_exports": "export", "server_upgrades": "upgrade", "asset": "asset", "views": "view",
		"harnesses": "harness", "harness_versions": "harness", "workspace_harnesses": "harness",
		"items": "item", "item_relations": "item", "item_followers": "item", "item_versions": "item", "item_updates": "item", "item_update_messages": "item",
		"routers": "router", "namespaces": "workspace", "settings": "setting",
	}
	writes := regexp.MustCompile(`(?i)\b(?:INSERT(?:\s+OR\s+\w+)?\s+INTO|UPDATE|DELETE\s+FROM)\s+([a-z_]+)`)
	models := map[string]string{
		"Channel": "channels", "Provider": "providers", "Node": "nodes", "NodeClosure": "node_closure",
		"Operation":          "operations",
		"ResourcePermission": "resource_permissions",
		"Page":               "pages", "PageAsset": "page_assets", "PagePublication": "page_publications", "MetricSeries": "metric_series", "MetricSample": "metric_samples",
		"User": "users", "NodePending": "node_pendings", "DeviceHarness": "node_harnesses", "NodePort": "node_ports", "Ingress": "ingresses",
		"Agent": "agents", "AgentVersion": "agent_versions", "AgentAsset": "agent_assets",
		"Conversation": "conversations", "ConversationRound": "conversation_rounds", "Message": "messages",
		"ConversationMember": "conversation_member",
		"Inbox":              "inbox", "InboxNotification": "inbox_notification",
		"ConversationAgentBinding": "conversation_agent_bindings", "ConversationRunDelegation": "conversation_run_delegations",
		"File": "file", "FileUse": "file_use",
		"Run": "runs", "RunFileOutput": "run_file_outputs", "RunInput": "run_inputs", "RunEvent": "run_events", "Decision": "decisions", "RunControl": "run_controls",
		"Harness": "harnesses", "HarnessVersion": "harness_versions",
		"ServerExport": "server_exports", "ServerUpgrade": "server_upgrades", "Asset": "asset", "View": "views", "Router": "routers", "Namespace": "namespaces", "Setting": "settings",
		"Item": "items", "ItemRelation": "item_relations", "ItemFollower": "item_followers", "ItemVersion": "item_versions", "ItemUpdate": "item_updates", "ItemUpdateMessage": "item_update_messages",
	}
	serviceRoot := filepath.Join(root, "service")
	paths := []string{}
	err = filepath.WalkDir(serviceRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && strings.HasSuffix(path, ".go") {
			paths = append(paths, path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			rel, _ := filepath.Rel(serviceRoot, path)
			owner := strings.Split(filepath.ToSlash(rel), "/")[0]
			variables := map[string]string{}
			var modelTable func(ast.Expr) string
			modelTable = func(expr ast.Expr) string {
				switch value := expr.(type) {
				case *ast.UnaryExpr:
					return modelTable(value.X)
				case *ast.CompositeLit:
					return modelTable(value.Type)
				case *ast.ArrayType:
					return modelTable(value.Elt)
				case *ast.CallExpr:
					if fn, ok := value.Fun.(*ast.Ident); ok && fn.Name == "make" && len(value.Args) > 0 {
						return modelTable(value.Args[0])
					}
				case *ast.Ident:
					return variables[value.Name]
				case *ast.SelectorExpr:
					if id, ok := value.X.(*ast.Ident); ok && id.Name == "models" {
						return models[value.Sel.Name]
					}
				}
				return ""
			}
			ast.Inspect(fn.Body, func(node ast.Node) bool {
				if assignment, ok := node.(*ast.AssignStmt); ok {
					for i, right := range assignment.Rhs {
						if i < len(assignment.Lhs) {
							if name, ok := assignment.Lhs[i].(*ast.Ident); ok {
								variables[name.Name] = modelTable(right)
							}
						}
					}
				}
				if call, ok := node.(*ast.CallExpr); ok {
					if method, ok := call.Fun.(*ast.SelectorExpr); ok {
						switch method.Sel.Name {
						case "Create", "CreateInBatches", "Save", "Delete", "Update", "Updates", "UpdateColumn", "UpdateColumns":
							table := ""
							for _, arg := range call.Args {
								if candidate := modelTable(arg); candidate != "" {
									table = candidate
								}
							}
							for expr := method.X; expr != nil; {
								chain, ok := expr.(*ast.CallExpr)
								if !ok {
									break
								}
								selector, ok := chain.Fun.(*ast.SelectorExpr)
								if !ok {
									break
								}
								if selector.Sel.Name == "Model" && len(chain.Args) > 0 {
									table = modelTable(chain.Args[0])
								}
								if selector.Sel.Name == "Table" && len(chain.Args) > 0 {
									if literal, ok := chain.Args[0].(*ast.BasicLit); ok {
										table, _ = strconv.Unquote(literal.Value)
									}
								}
								expr = selector.X
							}
							if domain, ok := owners[strings.TrimPrefix(table, "v2_")]; ok && owner != domain {
								t.Errorf("%s: %s.%s writes %s through GORM; delegate to %s", path, owner, fn.Name, table, domain)
							}
						}
					}
				}
				var sql string
				switch n := node.(type) {
				case *ast.BasicLit:
					if n.Kind == token.STRING {
						sql, _ = strconv.Unquote(n.Value)
					}
				case *ast.SelectorExpr:
					if id, ok := n.X.(*ast.Ident); ok && id.Name == "database" {
						sql = constants[n.Sel.Name]
					}
				}
				for _, match := range writes.FindAllStringSubmatch(sql, -1) {
					table := strings.ToLower(match[1])
					if domain, ok := owners[strings.TrimPrefix(table, "v2_")]; ok && owner != domain {
						t.Errorf("%s: %s.%s writes %s; delegate to %s with the same transaction", path, owner, fn.Name, table, domain)
					}
				}
				return true
			})
		}
	}
}

// Domain packages depend on contracts and leaf services, never the root or an
// orchestration peer. Tests exercise the full composition from service/test/.
func TestServerServicePackageDependencies(t *testing.T) {
	root := filepath.Join("..", "..", "server", "internal", "service")
	const prefix = "github.com/memory-co/agentuse/server/internal/service"
	allowed := map[string]map[string]bool{
		"nodequery": {},
		"channel":   {"conversation": true, "permission": true, "node": true},
		"provider":  {"operation": true, "permission": true},
		"node":      {"nodequery": true, "router": true, "permission": true, "operation": true, "provider": true},
		"ingress":   {"nodequery": true, "operation": true, "permission": true}, "operation": {}, "router": {},
		"export": {"file": true}, "permission": {"nodequery": true}, "user": {}, "client": {"nodequery": true, "router": true, "permission": true}, "agent": {"router": true, "asset": true, "permission": true},
		"decision": {"inbox": true}, "inbox": {}, "conversation": {"nodequery": true, "permission": true, "run": true, "file": true, "client": true, "inbox": true},
		"run": {"nodequery": true, "decision": true, "asset": true, "permission": true, "file": true}, "item": {"router": true, "conversation": true, "run": true},
		"page": {"router": true, "permission": true, "file": true, "asset": true}, "asset": {"router": true, "permission": true, "file": true, "metric": true}, "harness": {"file": true}, "file": {}, "upgrade": {}, "workspace": {"router": true, "permission": true}, "catalog": {}, "view": {"router": true}, "metric": {}, "setting": {"asset": true, "file": true, "metric": true},
	}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") {
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		parts := strings.Split(filepath.ToSlash(rel), "/")
		if len(parts) == 1 {
			if d.Name() != "services.go" && !strings.HasSuffix(d.Name(), "_test.go") {
				t.Errorf("%s adds business implementation to the composition root", rel)
			}
			return nil
		}
		domain := parts[0]
		if domain == "test" {
			if !strings.HasSuffix(d.Name(), "_test.go") {
				t.Errorf("%s adds runtime implementation to the service test directory", rel)
			}
			return nil
		}
		peers, ok := allowed[domain]
		if !ok {
			t.Errorf("unexpected Server service package %s", domain)
			return nil
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, im := range f.Imports {
			value, _ := strconv.Unquote(im.Path.Value)
			if value == prefix {
				t.Errorf("%s imports the composition root", rel)
			}
			if !strings.HasPrefix(value, prefix+"/") {
				continue
			}
			target := strings.TrimPrefix(value, prefix+"/")
			peer := strings.Split(target, "/")[0]
			if peer != domain && !peers[peer] {
				t.Errorf("%s imports %s outside its allowed dependencies; use a narrow peer contract", rel, peer)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// Services declare the capabilities they consume. DTO aliases and an embedded
// dependency container would recreate the removed core layer under another name.
func TestServerServicesUseDirectModelsAndExplicitDependencies(t *testing.T) {
	root := filepath.Join("..", "..", "server", "internal")
	business := map[string]bool{"router": true, "decision": true, "inbox": true, "page": true, "metric": true, "user": true, "client": true, "agent": true, "asset": true, "conversation": true, "run": true, "upgrade": true, "item": true, "view": true}
	for _, directory := range []string{"service", "database"} {
		err := filepath.WalkDir(filepath.Join(root, directory), func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
			if err != nil {
				return err
			}
			ast.Inspect(f, func(node ast.Node) bool {
				typeSpec, ok := node.(*ast.TypeSpec)
				if !ok {
					return true
				}
				if typeSpec.Assign.IsValid() {
					t.Errorf("%s re-exports type %s; use its owning package directly", path, typeSpec.Name.Name)
				}
				if directory != "service" || !business[filepath.Base(filepath.Dir(path))] || typeSpec.Name.Name != "Service" {
					return true
				}
				if service, ok := typeSpec.Type.(*ast.StructType); ok {
					for _, field := range service.Fields.List {
						if len(field.Names) == 0 {
							t.Errorf("%s embeds a shared dependency container; declare each dependency", path)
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
}

func TestServerNotificationsDoNotQueryBusinessData(t *testing.T) {
	root := filepath.Join("..", "..", "server", "internal", "notification")
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") {
			return err
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, im := range f.Imports {
			value, _ := strconv.Unquote(im.Path.Value)
			if value == "database/sql" || strings.HasPrefix(value, "github.com/memory-co/agentuse/server/internal/") {
				t.Errorf("%s imports %s; notification audiences must be resolved by the business owner", path, value)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
