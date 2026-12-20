package controller

import (
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"sync"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"

	"github.com/memory-co/agentuse/internal/protocol"
	"github.com/memory-co/agentuse/internal/proxywire"
	"github.com/memory-co/agentuse/internal/workspace"
	agentuse "github.com/memory-co/agentuse/sdk/golang"
	deviceproxy "github.com/memory-co/agentuse/server/internal/proxy"
	"github.com/memory-co/agentuse/server/internal/service/file"
)

// Huma registers documentation routes through the same router as business routes.
// Protect its generated HTML, specifications, and schemas with normal user auth.
type documentationRouter struct {
	server *Server
	mu     sync.Mutex
}

func (m *documentationRouter) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	m.server.mux.ServeHTTP(w, r)
}
func (m *documentationRouter) HandleFunc(pattern string, handler func(http.ResponseWriter, *http.Request)) {
	if pattern == "GET /api/docs" || strings.HasPrefix(pattern, "GET /api/openapi") || strings.HasPrefix(pattern, "GET /api/schemas/") {
		render := handler
		next := m.server.auth(func(w http.ResponseWriter, r *http.Request) {
			// Huma v2.34 lazily caches the serialized specifications without a lock.
			m.mu.Lock()
			defer m.mu.Unlock()
			render(w, r)
		})
		handler = func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			next(w, r)
		}
	}
	m.server.mux.HandleFunc(pattern, handler)
}

type apiAccess struct {
	wrap        func(http.HandlerFunc) http.HandlerFunc
	security    []map[string][]string
	description string
}

// OpenAPIDocument exports the default Server contract without starting a server.
func OpenAPIDocument() *huma.OpenAPI {
	s := &Server{mux: http.NewServeMux(), cfg: Config{
		ClientHandler:                  http.NotFoundHandler(),
		AttachmentMaxBytes:             defaultAttachmentMaxBytes,
		AttachmentConversationMaxBytes: defaultAttachmentConversationMaxBytes,
	}}
	return s.registerAPI()
}

// Each binding is the single definition of the runtime route and its OpenAPI
// operation. Existing handlers keep their HTTP parsing, streaming, and errors.
func (s *Server) registerAPI() *huma.OpenAPI {
	config := huma.DefaultConfig("AgentUse Server API", "1.0.0")
	config.OpenAPIPath = "/api/openapi"
	config.DocsPath = "/api/docs"
	config.SchemasPath = "/api/schemas"
	// The HTTP handlers write their own response bodies without Huma's $schema field.
	config.CreateHooks = nil
	config.Info.Description = "AgentUse Server API。登录管理页面后可使用 cookie 在文档中调试，也可通过 Authorize 输入 Bearer token。Server 对话统一使用 /api/conversations 和 conversation_id；session_id 表示 Client 本地执行会话。设备入口使用 device 命名。消息用 to_agent_ids 和 to_user_ids 指定收件人；只有 Agent 收件人触发执行，实际 run_id 由 Client accepted 返回。"
	config.Components.SecuritySchemes = map[string]*huma.SecurityScheme{
		"cookieAuth":      {Type: "apiKey", In: "cookie", Name: cookieName, Description: "邮箱登录时设置的 HttpOnly cookie"},
		"bearerAuth":      {Type: "http", Scheme: "bearer", Description: "API 用户令牌 ut_…"},
		"executionAccess": {Type: "http", Scheme: "bearer", Description: "Server 经认证 WS 下发的 at1 输入／run 票据；准备期仅固定配置和源消息，accepted 后限活动 run，终态或超时失效"},
	}
	config.Security = []map[string][]string{{"cookieAuth": {}}, {"bearerAuth": {}}}
	api := humago.New(&documentationRouter{server: s}, config)
	// Huma cannot mark an object reference nullable via a field tag.
	api.OpenAPI().Components.Schemas.Schema(reflect.TypeOf(agentuse.RunUsage{}), false, "").Nullable = true
	upgradeState := api.OpenAPI().Components.Schemas.Schema(reflect.TypeOf(agentuse.ServerUpgradeState{}), false, "")
	active := upgradeState.Properties["active"]
	active.OneOf = []*huma.Schema{{Ref: active.Ref}, {Type: "object", Nullable: true, Enum: []any{nil}}}
	active.Ref = ""
	schema := func(v any) *huma.Schema { return api.OpenAPI().Components.Schemas.Schema(reflect.TypeOf(v), true, "") }
	listConfigs := []*huma.Schema{schema(agentuse.ItemViewConfig{}), schema(agentuse.AgentViewConfig{}), schema(agentuse.AssetViewConfig{}), schema(agentuse.PageViewConfig{}), schema(agentuse.NodeViewConfig{}), schema(agentuse.DeviceViewConfig{}), schema(agentuse.DecisionViewConfig{})}
	var filterTypes []*huma.Schema
	for _, config := range listConfigs {
		filters := api.OpenAPI().Components.Schemas.SchemaFromRef(config.Ref).Properties["filters"]
		filters.Items.Nullable = false
		filterTypes = append(filterTypes, filters)
	}
	patch := api.OpenAPI().Components.Schemas.SchemaFromRef(schema(agentuse.UpdateViewFilters{}).Ref)
	patch.Properties["filters"] = &huma.Schema{AnyOf: filterTypes}
	// Several view kinds can have empty or access-only filters.
	viewConfig := &huma.Schema{AnyOf: append(listConfigs, schema(agentuse.NavigationViewConfig{}))}
	for _, dto := range []any{agentuse.View{}, agentuse.SaveView{}} {
		component := api.OpenAPI().Components.Schemas.SchemaFromRef(schema(dto).Ref)
		component.Properties["config"] = viewConfig
	}
	jsonResponse := func(status int, v any) *huma.Response {
		r := &huma.Response{Description: http.StatusText(status)}
		if v != nil {
			body := schema(v)
			if sample := reflect.ValueOf(v); sample.Kind() == reflect.Slice && !sample.IsNil() {
				body.Nullable = false
			}
			r.Content = map[string]*huma.MediaType{"application/json": {Schema: body}}
		}
		return r
	}
	public := apiAccess{security: []map[string][]string{}}
	user := apiAccess{wrap: s.auth, security: config.Security}
	admin := apiAccess{wrap: s.admin, security: config.Security, description: "仅管理员可调用。"}
	resource := apiAccess{wrap: s.resourceAuth, security: []map[string][]string{{"cookieAuth": {}}, {"bearerAuth": {}}, {"executionAccess": {}}}, description: "设备只能读取分配给自己的固定资源版本。"}
	conversation := apiAccess{wrap: s.conversationAuth, security: resource.security, description: "设备协作请求须携带已验证执行来源，仅顶层可创建直接子对话；parent_agent_id 由来源确定。"}
	attachment := apiAccess{wrap: s.attachmentAuth, security: resource.security, description: "设备密钥只能访问已授权的会话文件。设备上传必须通过 X-Agentuse-Run 指定本设备在该会话的活动 run。"}
	attachmentDelete := apiAccess{wrap: s.attachmentAuth, security: user.security, description: "仅用户可删除附件，设备密钥不能删除。"}

	type workspaceOperation struct {
		operation *huma.Operation
		path      string
		handler   http.HandlerFunc
	}
	var scopedOperations []workspaceOperation
	bind := func(method, path, id, summary, tag string, access apiAccess, input, output any, status int, handler http.HandlerFunc, params ...*huma.Param) *huma.Operation {
		op := &huma.Operation{Method: method, Path: strings.ReplaceAll(path, "...}", "}"), OperationID: id, Summary: summary, Description: access.description, Tags: []string{tag}, Security: access.security, Parameters: append([]*huma.Param{}, params...), Responses: map[string]*huma.Response{}}
		for _, part := range strings.Split(op.Path, "/") {
			if strings.HasPrefix(part, "{") {
				op.Parameters = append(op.Parameters, &huma.Param{Name: strings.Trim(part, "{}"), In: "path", Required: true, Schema: &huma.Schema{Type: "string"}})
			}
		}
		for _, credentials := range access.security {
			if _, ok := credentials["executionAccess"]; ok {
				for _, header := range []string{"X-Agentuse-Conversation", "X-Agentuse-Agent", "X-Agentuse-Session", "X-Agentuse-Run"} {
					exists := false
					for _, p := range op.Parameters {
						if p.In == "header" && p.Name == header {
							exists = true
						}
					}
					if exists {
						continue
					}
					op.Parameters = append(op.Parameters, &huma.Param{Name: header, In: "header", Description: "设备对话协作的实际执行来源；资源准备及本会话文件读取可省略", Schema: &huma.Schema{Type: "string"}})
				}
				break
			}
		}
		for _, credentials := range access.security {
			if _, ok := credentials["bearerAuth"]; ok && tag != "export" && tag != "view" && tag != "proxy" && !strings.HasPrefix(path, "/api/devices/{id}/harnesses/") && !strings.HasPrefix(path, "/api/devices/{id}/ports") && !strings.HasPrefix(path, "/api/deviceports") {
				op.Parameters = append(op.Parameters, &huma.Param{Name: actAsHeader, In: "header", Description: "仅管理员用户令牌可代为此用户执行；目标必须是已有成员。设备不支持代为用户。", Schema: &huma.Schema{Type: "string"}})
				break
			}
		}
		if method == "GET" {
			switch path {
			case "/api/items", "/api/agents", "/api/devices", "/api/assets", "/api/pages", "/api/views":
				op.Parameters = append(op.Parameters, &huma.Param{Name: "category", In: "query", Description: "注册的分类标识", Schema: &huma.Schema{Type: "string"}})
				handler = categoryScope(tag, handler)
			}
		}
		if access.wrap != nil {
			handler = access.wrap(handler)
		}
		for _, code := range []int{400, 401, 403, 404, 409, 500} {
			op.Responses[strconv.Itoa(code)] = jsonResponse(code, apiErrorBody{})
		}
		op.Responses[strconv.Itoa(status)] = jsonResponse(status, output)
		if input != nil {
			op.RequestBody = &huma.RequestBody{Required: true, Content: map[string]*huma.MediaType{"application/json": {Schema: schema(input)}}}
		}
		// SDKs use the same DTO routes as the CLI. Keep the namespace mapping
		// here so generators never maintain their own list of scoped resources.
		if strings.HasPrefix(op.Path, "/api/workspaces") {
			op.Extensions = map[string]any{"x-agentuse-resource-path": workspace.ResourcePath("", op.Path)}
		}
		api.OpenAPI().AddOperation(op)
		switch tag {
		case "browser", "user", "harness", "agent", "file", "device", "conversation", "attachment", "run", "item", "catalog", "asset", "page", "view":
			if !strings.HasPrefix(path, "/api/client/") {
				scopedOperations = append(scopedOperations, workspaceOperation{op, path, handler})
				handler = workspaceRoute(handler)
			}
		}
		// OpenAPI uses {path}; ServeMux needs {path...} to capture nested files.
		route := *op
		route.Path = path
		api.Adapter().Handle(&route, func(ctx huma.Context) {
			r, w := humago.Unwrap(ctx)
			handler(w, r)
		})
		return op
	}
	query := func(name, description string, schemas ...*huma.Schema) *huma.Param {
		schema := &huma.Schema{Type: "string"}
		if len(schemas) > 0 {
			schema = schemas[0]
		}
		return &huma.Param{Name: name, In: "query", Description: description, Schema: schema}
	}
	one := 1.0
	positiveInteger := &huma.Schema{Type: "integer", Minimum: &one}
	binary := &huma.Schema{Type: "string", Format: "binary"}
	binaryResponse := func(op *huma.Operation, mediaType string) {
		op.Responses["200"] = &huma.Response{Description: "文件内容", Content: map[string]*huma.MediaType{mediaType: {Schema: binary}}}
		op.Responses["503"] = jsonResponse(503, apiErrorBody{})
	}
	multipart := func(op *huma.Operation, properties map[string]*huma.Schema) {
		op.RequestBody = &huma.RequestBody{Required: true, Content: map[string]*huma.MediaType{"multipart/form-data": {Schema: &huma.Schema{Type: "object", Properties: properties, Required: []string{"file"}}}}}
		op.Responses["413"] = jsonResponse(413, apiErrorBody{})
		op.Responses["415"] = jsonResponse(415, apiErrorBody{})
	}

	bindPreview := func(base, tag, label string, access apiAccess) {
		preview := func(kind, summary string, model any, status int, params ...*huma.Param) *huma.Operation {
			path, id := base+"/preview", "preview-"+tag
			if kind != "" {
				path += "/" + kind
				id += "-" + kind
			}
			op := bind("GET", path, id, label+summary, tag, access, nil, model, status, s.filePreview(kind), params...)
			if kind == "text" || kind == "zip" {
				op.Responses["422"] = jsonResponse(422, apiErrorBody{})
			}
			op.Responses["503"] = jsonResponse(503, apiErrorBody{})
			return op
		}
		zero, four, textMax, zipMax := 0.0, 4.0, float64(file.MaxTextLimit), float64(file.MaxZIPLimit)
		preview("", "预览能力", file.PreviewInfo{}, 200)
		preview("text", "分段读取 UTF-8 文本", file.TextChunk{}, 200,
			query("offset", "从 0 开始的字节偏移，续读使用 next_offset", &huma.Schema{Type: "integer", Minimum: &zero, Default: 0}),
			query("limit", "本段最多读取的字节数，4 到 262144", &huma.Schema{Type: "integer", Minimum: &four, Maximum: &textMax, Default: file.DefaultTextLimit}))
		preview("zip", "分页浏览 ZIP 目录", file.ZIPPage{}, 200,
			query("dir", "包内相对目录，默认根目录"), query("cursor", "同版本同目录的 next_cursor"),
			query("limit", "每页 1 到 200 条", &huma.Schema{Type: "integer", Minimum: &one, Maximum: &zipMax, Default: file.DefaultZIPLimit}))
		pdf := preview("pdf", "读取 PDF 字节范围", nil, 206,
			&huma.Param{Name: "Range", In: "header", Required: true, Description: "bytes=start-end，最多 1 MiB", Schema: &huma.Schema{Type: "string"}})
		pdf.Responses["206"].Content = map[string]*huma.MediaType{"application/pdf": {Schema: binary}}
		pdf.Responses["206"].Headers = map[string]*huma.Header{
			"Accept-Ranges":  {Schema: &huma.Schema{Type: "string", Enum: []any{"bytes"}}},
			"Content-Length": {Schema: positiveInteger},
			"Content-Range":  {Schema: &huma.Schema{Type: "string"}, Description: "bytes start-end/size"},
		}
		pdf.Responses["416"] = jsonResponse(416, apiErrorBody{})
		pdf.Responses["416"].Headers = map[string]*huma.Header{"Content-Range": {Schema: &huma.Schema{Type: "string"}, Description: "bytes */size"}}
	}
	bindPreview("/api/conversations/{id}/attachments/{attachment_id}", "attachment", "会话附件", attachment)
	bindPreview("/api/assets/{id}/versions/{version}", "asset", "资产版本", resource)

	emailLogin := bind("POST", "/api/login/email", "email-login", "使用邮箱和密码登录，或完成首次改密", "auth", public, emailLoginBody{}, emailLoginResult{}, 200, s.handleEmailLogin)
	emailLogin.Description = "首次使用一次性密码时返回 password_change_required，不建立会话。带同一凭据及 new_password 再提交后，一次性密码失效，Server 设置 HttpOnly 会话 Cookie。未预设邮箱的初始管理员使用 setup=true，并在设置密码时提交 email。"
	emailLogin.Responses["409"] = jsonResponse(409, apiErrorBody{})
	emailLogin.Responses["415"] = jsonResponse(415, apiErrorBody{})
	emailLogin.Responses["429"] = jsonResponse(429, apiErrorBody{})
	bind("POST", "/api/logout", "logout", "清除登录 cookie", "auth", public, nil, nil, 204, s.handleLogout)
	bind("GET", "/api/browser/ws", "browser-notifications", "Browser change notifications over WebSocket; fetch data through HTTP APIs", "browser", apiAccess{security: config.Security}, nil, nil, 101, s.handleBrowserWS, query("as", "Acting user ID; administrators only. Authentication uses the login cookie."))
	bind("GET", "/api/me/decisions", "list-my-decisions", "跨工作区查询我的决策", "auth", user, nil, agentuse.PersonalDecisions{}, 200, s.handleMyDecisions, query("view", "pending、replied、all 或 count"), query("filters", "按 workspace_id 和 status 分组筛选"), query("page", "从 1 开始，每页 20 条", positiveInteger))
	bind("GET", "/api/me", "get-current-user", "读取当前用户", "auth", user, nil, agentuse.User{}, 200, s.handleMe)
	bind("GET", "/api/exports", "list-server-exports", "列出实例数据导出记录", "export", admin, nil, []agentuse.ServerExport{}, 200, s.handleListExports)
	bind("POST", "/api/exports", "create-server-export", "异步导出全部工作区数据", "export", admin, agentuse.CreateServerExportRequest{}, agentuse.ServerExport{}, 202, s.handleCreateExport)
	bind("GET", "/api/exports/{id}", "get-server-export", "查看导出状态", "export", admin, nil, agentuse.ServerExport{}, 200, s.handleGetExport)
	bind("DELETE", "/api/exports/{id}", "delete-server-export", "删除导出包和记录", "export", admin, nil, nil, 204, s.handleDeleteExport)
	binaryResponse(bind("GET", "/api/exports/{id}/download", "download-server-export", "下载导出 ZIP", "export", admin, nil, nil, 200, s.handleDownloadExport), "application/zip")

	bind("GET", "/api/upgrades", "list-server-upgrades", "查看 Server 版本、当前升级及历史记录", "upgrade", admin, nil, agentuse.ServerUpgradeState{}, 200, s.handleUpgradeState, query("cursor", "上一页的 next_cursor"), query("limit", "每页记录数，1–100，默认 20", positiveInteger))
	bind("GET", "/api/upgrades/latest", "latest-server-release", "查询 GitHub 最新正式版本", "upgrade", admin, nil, agentuse.ServerRelease{}, 200, s.handleLatestUpgrade)
	bind("GET", "/api/upgrades/{id}", "get-server-upgrade", "查看异步升级进度和结果", "upgrade", admin, nil, agentuse.ServerUpgrade{}, 200, s.handleGetUpgrade)
	startUpgrade := bind("POST", "/api/upgrades", "start-server-upgrade", "异步下载、校验、替换并重启 Server", "upgrade", admin, nil, agentuse.ServerUpgrade{}, 202, s.handleStartUpgrade)
	startUpgrade.Responses["503"] = jsonResponse(503, apiErrorBody{})
	startUpgrade.Description = "仅管理员可调用。立即返回升级记录；升级独立于请求运行，同一实例同时只执行一个升级。轮询记录查看状态，新版本成功启动后确认成功。"
	bind("GET", "/api/users/filter-people", "filter-people", "列出筛选可用的工作区成员 ID 和显示名称", "user", user, nil, []agentuse.ItemPerson{}, 200, s.handleFilterPeople)
	bind("GET", "/api/users", "list-users", "列出用户", "user", admin, nil, []agentuse.User{}, 200, s.handleListUsers)
	bind("POST", "/api/users", "create-user", "按邮箱创建用户并返回 API 令牌和一次性密码", "user", admin, agentuse.CreateUserRequest{}, agentuse.CreatedUser{}, 201, s.handleCreateUser)
	inviteUser := bind("POST", "/api/users/invitations", "invite-user", "按邮箱创建工作区成员并返回一次性密码", "user", admin, inviteUserBody{}, userInvitation{}, 201, s.handleInviteUser)
	inviteUser.Responses["415"] = jsonResponse(415, apiErrorBody{})
	bind("POST", "/api/users/{id}/token", "reset-user-token", "重置用户 API 令牌", "user", admin, nil, agentuse.UserToken{}, 200, s.handleResetUserToken)
	bind("GET", "/api/harnesses", "list-harnesses", "列出设备上报的 harness", "harness", user, nil, []agentuse.Harness{}, 200, s.handleListHarnesses)
	bind("GET", "/api/harnesses/catalog", "list-harness-packages", "查看运行框架与版本历史", "harness", user, nil, []agentuse.HarnessPackage{}, 200, s.handleHarnessCatalog)
	publishHarness := bind("POST", "/api/harnesses/catalog", "publish-harness-package", "上传工作区运行框架 ZIP", "harness", admin, nil, agentuse.HarnessPackageVersion{}, 201, s.handlePublishHarness)
	multipart(publishHarness, map[string]*huma.Schema{"file": binary})
	bind("PUT", "/api/harnesses/catalog/{id}/selection", "select-harness-version", "选择或回退工作区运行框架版本", "harness", admin, agentuse.SelectHarnessVersionRequest{}, nil, 204, s.handleSelectHarness)
	harnessArchive := bind("GET", "/api/harnesses/versions/{version_id}/archive", "download-harness-archive", "下载固定的运行框架 ZIP", "harness", user, nil, nil, 200, s.handleHarnessArchive)
	binaryResponse(harnessArchive, "application/zip")
	for _, kind := range []string{"agent", "device", "asset", "page", "deviceport"} {
		tag := kind
		if kind == "deviceport" {
			tag = "device"
		}
		path := "/api/" + kind + "s/{id}/access"
		handler := s.resourceAccess(kind + "s")
		bind("GET", path, "get-"+kind+"-access", "读取资源的共享授权", tag, user, nil, agentuse.ResourceAccess{}, 200, handler)
		bind("PUT", path, "set-"+kind+"-access", "替换资源的共享授权，空数组取消共享", tag, user, agentuse.ResourceAccess{}, nil, 204, handler)
	}
	bind("GET", "/api/agents", "list-agents", "列出可见的 Agent", "agent", conversation, nil, []agentuse.Agent{}, 200, s.handleListAgents,
		query("filters", "智能体条件组的 JSON 数组，支持 user_id、access（private、shared、namespace）和 harness。组内全部满足，组间满足任一组即可。执行器只在调用者有权读取配置时匹配"))
	bind("POST", "/api/agents", "create-agent", "创建 Agent 及其首个配置版本", "agent", user, agentuse.CreateAgentRequest{}, agentuse.Agent{}, 201, s.handleCreateAgent)
	bind("GET", "/api/agents/{id}", "get-agent", "读取 Agent 当前版本", "agent", user, nil, agentuse.Agent{}, 200, s.handleGetAgent)
	bind("GET", "/api/agents/{id}/runs", "recent-agent-runs", "按开始时间倒序列出智能体最近 10 次运行", "agent", user, nil, []agentuse.AgentRun{}, 200, s.handleAgentRuns)
	publish := bind("POST", "/api/agents/{id}/versions", "publish-agent-version", "发布固定 Agent 配置版本", "agent", user, agentuse.PublishAgentVersionRequest{}, agentuse.AgentVersion{}, 201, s.handlePublishAgentVersion)
	publish.Responses["200"] = jsonResponse(200, agentuse.AgentVersion{})
	publish.Description = "base_version_id 必须匹配当前版本，冲突返回 409；内容没有变化时返回现有版本及 200，否则创建新版本并返回 201。"
	bind("GET", "/api/agents/{id}/versions", "list-agent-versions", "列出 Agent 配置版本", "agent", user, nil, []agentuse.AgentVersion{}, 200, s.handleAgentVersions)
	bind("GET", "/api/agents/{id}/versions/{version_id}", "get-agent-version", "读取固定 Agent 配置版本", "agent", resource, nil, agentuse.AgentVersion{}, 200, s.handleAgentVersion)
	bind("DELETE", "/api/agents/{id}", "delete-agent", "删除 Agent，保留历史版本和署名", "agent", user, nil, nil, 204, s.handleDeleteAgent)

	getFile := bind("GET", "/api/conversations/{id}/files/{path...}", "download-conversation-file", "读取当前或指定版本的会话文件", "file", attachment, nil, nil, 200, s.handleConversationFile, versionQuery("version", "读取指定的路径版本，省略时读取当前版本", 1))
	binaryResponse(getFile, "application/octet-stream")
	expectedVersion := versionQuery("expected_version", "要求当前路径版本匹配；0 表示从未创建，省略时不检查版本", 0)
	putFile := bind("PUT", "/api/conversations/{id}/files/{path...}", "upload-conversation-file", "在指定会话路径追加文件版本", "file", attachment, nil, nil, 204, s.handleConversationFile, expectedVersion)
	putFile.RequestBody = &huma.RequestBody{Required: true, Content: map[string]*huma.MediaType{"application/octet-stream": {Schema: binary}}}
	deleteFile := bind("DELETE", "/api/conversations/{id}/files/{path...}", "delete-conversation-file", "隐藏会话文件路径并保留历史版本", "file", attachmentDelete, nil, nil, 204, s.handleConversationFile, expectedVersion)
	for _, operation := range []*huma.Operation{putFile, deleteFile} {
		operation.Responses["204"].Headers = map[string]*huma.Param{"X-File-Version": {Description: "新写入的路径版本", Schema: &huma.Schema{Type: "integer"}}}
		operation.Responses["409"] = jsonResponse(409, apiErrorBody{})
		operation.Responses["503"] = jsonResponse(503, apiErrorBody{})
	}
	putFile.Responses["413"] = jsonResponse(413, apiErrorBody{})

	bind("GET", "/api/explore/overview", "get-explore-overview", "Personal conversation and token activity", "catalog", user, nil, agentuse.ExploreOverview{}, 200, s.handleOverview)
	bind("GET", "/api/models", "list-model-usage", "Observed model usage in the current workspace", "catalog", user, nil, []agentuse.ModelUsage{}, 200, s.handleModels)
	pageAccess := conversation
	pageAccess.description = "活动 Run 只能列出和保存当前对话创建的页面，渲染临时 JSX 时仅可查询已分配的数据源。"
	bind("GET", "/api/pages", "list-pages", "列出页面", "page", pageAccess, nil, []agentuse.Page{}, 200, s.handlePages, query("filters", "按创建人 owner、共享范围 access、发布状态 status 分组筛选，组内全部满足，组间满足任一组"))
	bind("GET", "/api/pages/{name}", "get-page-metadata", "读取页面元数据", "page", user, nil, agentuse.Page{}, 200, s.handlePages)
	bind("POST", "/api/pages", "create-page", "创建页面", "page", pageAccess, agentuse.PageInput{}, agentuse.Page{}, 201, s.handlePages)
	bind("PUT", "/api/pages/{name}/source", "save-page", "保存 JSX", "page", pageAccess, agentuse.PageInput{}, agentuse.Page{}, 200, s.handlePages)
	bind("GET", "/api/pages/{name}/source", "get-page", "读取 JSX", "page", user, nil, agentuse.PageSource{}, 200, s.handlePages, query("version", "版本号"))
	bind("GET", "/api/pages/{name}/versions", "page-versions", "列出页面历史", "page", user, nil, []agentuse.PageVersion{}, 200, s.handlePages)
	bind("POST", "/api/pages/{name}/publish", "publish-page", "发布或回退到指定版本", "page", user, agentuse.PageRevision{}, agentuse.Page{}, 200, s.handlePages)
	bind("DELETE", "/api/pages/{name}", "delete-page", "删除页面", "page", user, nil, nil, 204, s.handlePages)
	renderJSX := bind("POST", "/api/pages/render", "render-jsx", "临时渲染 JSX 或已发布页面", "page", pageAccess, agentuse.RenderRequest{}, agentuse.PageRender{}, 200, s.handleRender, query("format", "json / png / svg / pdf"))
	renderPage := bind("GET", "/api/pages/{name}/render", "render-page", "渲染已发布页面", "page", user, nil, agentuse.PageRender{}, 200, s.handleRender, query("format", "json / png / svg / pdf"))
	renderPage.Parameters = append(renderPage.Parameters, query("version", "已发布版本号"), query("from", "起始 Unix 秒"), query("to", "结束 Unix 秒"), query("width", "导出宽度，320 至 2400 像素"))
	for _, op := range []*huma.Operation{renderPage, renderJSX} {
		for _, typ := range []string{"image/png", "image/svg+xml", "application/pdf"} {
			op.Responses["200"].Content[typ] = &huma.MediaType{Schema: binary}
		}
	}
	bind("POST", "/api/assets/{id}/query", "query-asset", "查询固定版本的数据资产", "asset", user, agentuse.DataQuery{}, []agentuse.DataFrame{}, 200, s.handleDataQuery)
	bind("POST", "/api/assets/{id}/test", "test-asset", "测试数据源连接", "asset", admin, agentuse.DataQuery{}, []agentuse.DataFrame{}, 200, s.handleDataQuery)
	bind("GET", "/api/assets", "list-assets", "列出当前工作区可见的资产", "asset", user, nil, []agentuse.Asset{}, 200, s.handleAssets,
		query("filters", "资产筛选条件组的 JSON 数组，支持 kind、owner、access（private、shared、namespace、conversation）。组内全部满足，组间满足任一组。"))
	bind("POST", "/api/assets", "collect-asset", "从会话收录固定附件版本", "asset", user, agentuse.CreateAsset{}, agentuse.Asset{}, 201, s.handleAssets)
	uploadAsset := bind("POST", "/api/assets/upload", "upload-asset", "上传文件并创建资产", "asset", user, nil, agentuse.Asset{}, 201, s.handleAssetUpload)
	multipart(uploadAsset, map[string]*huma.Schema{"file": binary, "category": {Type: "string"},
		"code":        {Type: "string"},
		"kind":        {Type: "string", Enum: []any{"file", "skill", "database", "timeseries", "repository"}},
		"access":      {Type: "string", Description: "共享授权数组的 JSON 字符串，仅在创建时提供"},
		"description": {Type: "string"}, "name": {Type: "string", Description: "可选，默认使用文件名"}})
	uploadAsset.Responses["503"] = jsonResponse(503, apiErrorBody{})
	bind("GET", "/api/assets/{id}", "get-asset", "读取资产及当前版本", "asset", user, nil, agentuse.Asset{}, 200, s.handleAsset)
	bind("DELETE", "/api/assets/{id}", "delete-asset", "隐藏资产，保留历史版本", "asset", user, nil, nil, 204, s.handleAsset)
	bind("GET", "/api/assets/{id}/versions", "list-asset-versions", "列出固定资产版本", "asset", user, nil, []agentuse.AssetVersion{}, 200, s.handleAssetVersions)
	publishAsset := bind("POST", "/api/assets/{id}/versions", "publish-asset-version", "发布资产的新版本", "asset", user, nil, agentuse.Asset{}, 201, s.handleAssetVersions)
	multipart(publishAsset, map[string]*huma.Schema{"file": binary, "base_version": {Type: "integer", Description: "必须匹配当前版本，否则返回 409"}})
	publishAsset.RequestBody.Content["multipart/form-data"].Schema.Required = []string{"file", "base_version"}
	publishAsset.Responses["503"] = jsonResponse(503, apiErrorBody{})
	bind("GET", "/api/assets/{id}/versions/{version}", "get-asset-version", "读取固定资产版本", "asset", resource, nil, agentuse.AssetVersion{}, 200, s.handleAssetVersion)
	assetContent := bind("GET", "/api/assets/{id}/versions/{version}/content", "download-asset-version", "下载指定版本的资产文件", "asset", resource, nil, nil, 200, s.handleAssetContent)
	binaryResponse(assetContent, "*/*")
	viewKind := query("kind", "视图类型", &huma.Schema{Type: "string", Enum: []any{agentuse.ViewKindItem, agentuse.ViewKindAgent, agentuse.ViewKindAsset, agentuse.ViewKindPage, agentuse.ViewKindDevice, agentuse.ViewKindNode, agentuse.ViewKindDecision, agentuse.ViewKindNavigation}})
	viewKind.Required = true
	viewActor := &huma.Param{Name: actAsHeader, In: "header", Description: "工作区管理员可代为成员操作问题、智能体、设备、资产和页面视图。决策和导航视图仅限当前登录者。", Schema: &huma.Schema{Type: "string"}}
	bind("GET", "/api/views", "list-views", "按类型读取工作区视图", "view", user, nil, []agentuse.View{}, 200, s.handleListViews,
		viewKind, query("key", "可选视图键，例如 mobile 或 desktop"), viewActor)
	saveView := bind("POST", "/api/views", "save-view", "创建问题、智能体、设备、资产或页面视图，或保存个人导航配置", "view", user, agentuse.SaveView{}, agentuse.View{}, 200, s.handleSaveView, viewActor)
	saveView.Description = "保存问题、智能体、设备、资产或页面视图时提交 name 和 config.filters 条件组，问题视图还需提交 config.layout。Server 分配 key。决策视图仅本人可见，跨工作区使用。导航通过 mobile 或 desktop 定位当前账号的配置。"
	saveView.Responses["201"] = jsonResponse(201, agentuse.View{})
	bind("PATCH", "/api/views/{key}", "update-view-filters", "更新本人保存的问题、智能体、设备、资产或页面视图的筛选条件", "view", user,
		agentuse.UpdateViewFilters{}, agentuse.View{}, 200, s.handleUpdateViewFilters, viewActor)
	bind("DELETE", "/api/views/{key}", "delete-view", "删除当前用户保存的问题、智能体、设备、资产或页面视图", "view", user, nil, nil, 204, s.handleDeleteView, viewActor)

	bind("GET", "/api/devices", "list-devices", "列出设备", "device", user, nil, []deviceView{}, 200, s.handleListDevices,
		query("filters", "设备筛选条件组的 JSON 数组，支持 status、user_id 和 access（private、shared、namespace）。组内全部满足，组间满足任一组。"))
	bind("GET", "/api/devices/{id}", "get-device", "读取可见的设备详情", "device", user, nil, deviceView{}, 200, s.handleDeviceDetail)
	bind("GET", "/api/deviceports", "list-namespace-device-ports", "列出本人拥有或获授权的端口", "device", user, nil, agentuse.DevicePorts{}, 200, s.handleDevicePorts)
	bind("GET", "/api/devices/{id}/ports", "list-device-ports", "列出设备端口与隧道状态", "device", user, nil, agentuse.DevicePorts{}, 200, s.handleDevicePorts)
	bind("GET", "/api/devices/{id}/ports/history", "device-port-history", "设备登记人查看最近 100 条端口操作", "device", user, nil, []agentuse.DevicePortEvent{}, 200, s.handleDevicePortHistory)
	portRunAccess := apiAccess{wrap: s.conversationAuth, security: []map[string][]string{{"executionAccess": {}}}, description: "仅活动 Run 可操作，协调者可以查看和关闭直接子会话的临时端口。"}
	bind("POST", "/api/conversations/{id}/nodes/report", "report-run-node", "登记当前执行节点上的进程或容器", "conversation", portRunAccess, agentuse.ReportRunNodeRequest{}, agentuse.ReportedNode{}, 200, s.handleReportRunNode)
	bind("GET", "/api/conversations/{id}/ports", "list-run-ports", "列出执行会话可管理的临时端口", "conversation", portRunAccess, nil, []agentuse.DevicePort{}, 200, s.handleRunPorts)
	bind("POST", "/api/conversations/{id}/ports", "open-run-port", "在当前执行设备开启或续期私有端口", "conversation", portRunAccess, agentuse.OpenRunPortRequest{}, agentuse.DevicePort{}, 200, s.handleRunPorts)
	bind("POST", "/api/conversations/{id}/ports/{port_id}/close", "close-run-port", "关闭执行会话的临时端口", "conversation", portRunAccess, nil, agentuse.DevicePort{}, 200, s.handleRunPorts)
	bind("POST", "/api/devices/{id}/ports", "create-device-port", "添加设备本机 HTTP 端口", "device", user, agentuse.DevicePortRequest{}, agentuse.DevicePort{}, 201, s.handleChangeDevicePort)
	bind("PUT", "/api/devices/{id}/ports/{port_id}", "update-device-port", "修改设备端口配置", "device", user, agentuse.DevicePortRequest{}, agentuse.DevicePort{}, 200, s.handleChangeDevicePort)
	bind("DELETE", "/api/devices/{id}/ports/{port_id}", "delete-device-port", "移除设备端口", "device", user, nil, nil, 204, s.handleChangeDevicePort)
	bind("GET", "/api/devices/runtimes", "list-runtime-devices", "列出可用于配置智能体的设备及执行器，不含设备详情", "device", user, nil, []agentuse.RuntimeDevice{}, 200, s.handleListRuntimeDevices)
	bind("GET", "/api/devices/latest-release", "latest-client-release", "查询最新 Client 正式版本", "device", user, nil, agentuse.ClientRelease{}, 200, s.handleLatestClientRelease)
	bind("POST", "/api/devices/{id}/upgrade", "upgrade-device", "请求在线设备升级 Client", "device", user, nil, agentuse.ClientUpgrade{}, 202, s.handleUpgradeDevice)
	createDevice := bind("POST", "/api/devices", "create-device", "创建设备并返回私钥正文和注册命令", "device", user, agentuse.CreateDeviceRequest{}, deviceView{}, 201, s.handleCreateDevice)
	createDevice.RequestBody.Required = false
	bind("DELETE", "/api/devices/{id}", "delete-device", "删除设备并断开连接", "device", user, nil, nil, 204, s.handleDeleteDevice)
	bind("POST", "/api/devices/{id}/reset", "reset-device-setup", "撤销旧设备凭据并返回新私钥", "device", user, nil, deviceView{}, 200, s.handleResetDevice)
	bind("PUT", "/api/devices/{id}/harnesses/{harness}", "set-device-harness-scope", "设置设备执行器的使用范围", "device", user, harnessScopeBody{}, deviceView{}, 200, s.handleSetHarnessScope)
	itemPageCursor := &huma.Param{Name: "before", In: "query", Description: "上一页的 next_cursor", Schema: &huma.Schema{Type: "integer"}}
	bind("GET", "/api/items", "list-items", "分页读取条目", "item", user, nil, agentuse.ItemPage{}, 200, s.handleItemList,
		itemPageCursor, query("scope", "all, mine, participating（本人创建或关注）"), query("status", "all, open, closed"),
		query("search", "按标题或编号搜索条目，可在编号前加 #"), query("unbound", "仅列出未绑定会话的条目", &huma.Schema{Type: "boolean"}),
		query("filters", "条目条件组的 JSON 数组，支持 created_by、follower、status 和 tag。组内全部满足，组间满足任一组即可"),
		query("created_by", "创建人的账号 ID"), query("follower", "关注人的账号 ID"),
		query("match_any_person", "任一人员条件匹配即可，缺省时要求全部匹配", &huma.Schema{Type: "boolean"}))
	bind("GET", "/api/items/tags", "list-item-tags", "列出当前工作区可复用的条目标签", "item", user, nil, []agentuse.ItemTag{}, 200, s.handleItemTags)
	bind("PUT", "/api/items/{item_id}/tags", "add-item-tag", "按名称复用或创建标签并添加到条目", "item", user, agentuse.AddItemTagRequest{}, agentuse.ItemTag{}, 200, s.handleItemTagAssignment)
	bind("DELETE", "/api/items/{item_id}/tags/{tag_id}", "remove-item-tag", "从条目移除标签", "item", user, nil, nil, 204, s.handleItemTagAssignment)
	bind("GET", "/api/items/filter-people", "item-filter-people", "列出当前工作区成员的 ID 和显示名称", "item", user, nil, []agentuse.ItemPerson{}, 200, s.handleFilterPeople)
	bind("POST", "/api/items", "create-item", "创建条目。获用户指定的运行仅可创建并绑定当前会话", "item", conversation, agentuse.CreateItemRequest{}, agentuse.ItemDetail{}, 201, s.handleCreateItem)
	bind("GET", "/api/items/{item_id}", "get-item", "读取条目及当前正文", "item", conversation, nil, agentuse.ItemDetail{}, 200, s.handleItem)
	bind("DELETE", "/api/items/{item_id}", "delete-item", "归档条目，清理绑定会话", "item", user, nil, nil, 204, s.handleItem, query("recursive", "删除会话及执行子会话", &huma.Schema{Type: "boolean"}))
	bind("PUT", "/api/items/{item_id}/conversation", "bind-item-conversation", "Bind a conversation and item once", "item", user, agentuse.BindItemConversation{}, agentuse.ItemDetail{}, 200, s.handleItem)
	bind("POST", "/api/items/{item_id}/close", "close-item", "关闭条目", "item", user, nil, agentuse.ItemDetail{}, 200, s.handleItem)
	bind("POST", "/api/items/{item_id}/reopen", "reopen-item", "重开条目", "item", user, nil, agentuse.ItemDetail{}, 200, s.handleItem)
	bind("PATCH", "/api/items/{item_id}/body", "edit-item-body", "基于当前正文版本修改正文", "item", conversation, agentuse.ItemBodyRequest{}, agentuse.ItemVersion{}, 200, s.handleItem)
	bind("GET", "/api/items/{item_id}/versions", "list-item-versions", "分页读取条目正文历史", "item", conversation, nil, agentuse.ItemVersionPage{}, 200, s.handleItem, itemPageCursor)
	bind("GET", "/api/items/{item_id}/versions/{version}", "get-item-version", "读取指定条目正文版本", "item", conversation, nil, agentuse.ItemVersion{}, 200, s.handleItem)
	bind("GET", "/api/conversations/{id}/item", "get-conversation-item", "读取会话绑定的问题", "item", conversation, nil, agentuse.ItemDetail{}, 200, s.handleConversationItem)
	bind("GET", "/api/items/{item_id}/relations", "list-item-relations", "列出可见的关联条目", "item", user, nil, []agentuse.Item{}, 200, s.handleItemRelations)
	bind("PUT", "/api/items/{item_id}/relations/{related_id}", "link-item", "关联两个条目", "item", user, nil, nil, 204, s.handleItemRelations)
	bind("DELETE", "/api/items/{item_id}/relations/{related_id}", "unlink-item", "解除两个条目的关联", "item", user, nil, nil, 204, s.handleItemRelations)

	bind("GET", "/api/items/{item_id}/followers", "list-item-followers", "读取条目的创建人和关注人", "item", user, nil, agentuse.ItemFollowers{}, 200, s.handleItemFollowers)
	bind("PUT", "/api/items/{item_id}/followers/{user_id}", "set-item-follower", "添加关注人或更新通知范围", "item", user, agentuse.SetItemFollowerRequest{}, nil, 204, s.handleItemFollowers)
	bind("DELETE", "/api/items/{item_id}/followers/{user_id}", "remove-item-follower", "取消条目关注", "item", user, nil, nil, 204, s.handleItemFollowers)
	bind("GET", "/api/items/inbox", "list-item-inbox", "读取我关注的条目动态", "item", user, nil, []agentuse.ItemInboxEntry{}, 200, s.handleItemInbox)
	bind("PUT", "/api/items/{item_id}/inbox/read", "read-item-inbox", "标记已查看的条目动态", "item", user, agentuse.ReadItemInboxRequest{}, nil, 204, s.handleReadItemInbox)

	bind("POST", "/api/items/{item_id}/comments", "create-item-comment", "发布条目评论并可在绑定对话中调用智能体", "item", user, agentuse.CreateItemCommentRequest{}, agentuse.ItemUpdate{}, 201, s.handleItemComment)
	bind("GET", "/api/items/{item_id}/messages", "list-item-source-messages", "读取最近会话消息 ID 和简短预览", "item", conversation, nil, []agentuse.ItemUpdateSource{}, 200, s.handleItem)
	bind("GET", "/api/items/{item_id}/updates", "list-item-updates", "分页读取条目动态", "item", conversation, nil, agentuse.ItemUpdatePage{}, 200, s.handleItem, itemPageCursor)
	bind("GET", "/api/items/{item_id}/updates/{update_id}", "get-item-update", "读取指定条目动态", "item", conversation, nil, agentuse.ItemUpdate{}, 200, s.handleItem)
	itemCoordinator := apiAccess{wrap: s.conversationAuth, security: []map[string][]string{{"executionAccess": {}}}, description: "仅绑定会话的协调 Agent 可调用。"}
	bind("POST", "/api/items/{item_id}/updates", "publish-item-update", "发布条目更新并引用原消息", "item", itemCoordinator, agentuse.ItemUpdateRequest{}, agentuse.ItemUpdate{}, 201, s.handleItem)
	bind("PATCH", "/api/items/{item_id}/updates/{update_id}", "edit-item-update", "修改原条目更新", "item", itemCoordinator, agentuse.ItemUpdateRequest{}, agentuse.ItemUpdate{}, 200, s.handleItem)

	bind("GET", "/api/conversations", "list-conversations", "列出顶层对话或指定父对话的直接子对话", "conversation", conversation, nil, []agentuse.Conversation{}, 200, s.handleListConversations, query("parent_conversation_id", "父对话 ID；由 Agent 创建子对话，返回的 parent_agent_id 固定记录发起者"))
	bind("POST", "/api/conversations", "create-conversation", "创建会话，可同时发送首条消息", "conversation", conversation, agentuse.CreateConversationRequest{}, agentuse.CreateConversationResponse{}, 201, s.handleCreateConversation)
	bind("GET", "/api/conversations/inbox", "list-inbox", "按最近活动列出我的会话与未读状态", "conversation", user, nil, []agentuse.InboxEntry{}, 200, s.handleInbox)
	bind("GET", "/api/conversations/{id}/unread-children", "list-unread-children", "列出当前用户尚未查看结果的子会话 ID", "conversation", user, nil, []string{}, 200, s.handleUnreadChildren)
	bind("PUT", "/api/conversations/{id}/read", "mark-inbox-read", "把当前用户已查看的消息序号标记为已读", "conversation", user, agentuse.ReadInboxRequest{}, nil, 204, s.handleReadInbox)
	bind("GET", "/api/conversations/{id}/members", "list-conversation-members", "列出会话成员，子会话继承顶层成员", "conversation", user, nil, []agentuse.ConversationMember{}, 200, s.handleConversationMembers)
	bind("GET", "/api/conversations/{id}/member-candidates", "list-conversation-member-candidates", "会话所有者列出可加入的当前工作区成员", "conversation", user, nil, []agentuse.ConversationPerson{}, 200, s.handleConversationMemberCandidates)
	bind("PUT", "/api/conversations/{id}/members/{user_id}", "add-conversation-member", "添加会话成员", "conversation", user, nil, nil, 204, s.handleSetConversationMember)
	bind("DELETE", "/api/conversations/{id}/members/{user_id}", "remove-conversation-member", "移除会话成员", "conversation", user, nil, nil, 204, s.handleSetConversationMember)
	contextRoute := bind("GET", "/api/conversations/{id}/messages/{message_id}/agents/{agent_id}/context", "get-message-context", "为本地 session 补齐尚未提供的共享消息", "conversation", apiAccess{security: []map[string][]string{{"executionAccess": {}}}}, nil, agentuse.MessageContext{}, 200, s.handleMessageContext)
	contextRoute.Parameters = append(contextRoute.Parameters, query("session_id", "Client 实际选择的本地 session ID"))
	bind("GET", "/api/conversations/{id}", "get-conversation", "读取会话快照", "conversation", conversation, nil, agentuse.ConversationDetail{}, 200, s.handleGetConversation, query("round", "可选的正整数会话内轮次；固定返回该轮的消息范围、执行和结果，不混入后续轮次", positiveInteger), query("view", "summary 返回消息和运行摘要，省略时返回完整快照", &huma.Schema{Type: "string", Enum: []any{"summary"}}))
	bind("DELETE", "/api/conversations/{id}", "delete-conversation", "删除无活跃执行的会话", "conversation", user, nil, nil, 204, s.handleDeleteConversation, query("recursive", "true 时同时删除直接子对话；所有节点须无活跃执行及对外待通知轮次", &huma.Schema{Type: "boolean"}))
	bind("GET", "/api/conversations/{id}/plans", "list-coordination-plans", "查看父会话中各协调者的计划", "conversation", user, nil, []agentuse.CoordinationPlan{}, 200, s.handleListCoordinationPlans)
	bind("GET", "/api/conversations/{id}/plan", "get-coordination-plan", "当前协调者读取自己的计划", "conversation", conversation, nil, agentuse.CoordinationPlan{}, 200, s.handleCoordinationPlan)
	bind("PUT", "/api/conversations/{id}/plan", "set-coordination-plan", "当前协调者替换自己的 Markdown 计划，最多 64 KiB", "conversation", conversation, agentuse.SetCoordinationPlanRequest{}, nil, 204, s.handleCoordinationPlan)
	bind("GET", "/api/conversations/{id}/executors", "list-conversation-executors", "列出当前管理者的执行者与运行记录", "conversation", conversation, nil, []agentuse.ConversationExecutor{}, 200, s.handleConversationExecutors)
	bind("POST", "/api/conversations/{id}/messages", "send-message", "发送消息，明确指定 Agent 和用户收件人", "conversation", conversation, agentuse.MessageRequest{}, agentuse.Reply{}, 201, s.handleAddMessage)
	bind("PATCH", "/api/conversations/{id}", "rename-conversation", "重命名会话", "conversation", user, renameConversationBody{}, agentuse.Conversation{}, 200, s.handleRenameConversation)
	resolve := bind("POST", "/api/conversations/{id}/resolve", "resolve-conversation", "标记会话已完成", "conversation", conversation, nil, agentuse.Conversation{}, 200, s.handleResolveConversation,
		query("round", "协调者必填，指定自己创建的子会话最新且已回报的轮次", positiveInteger))
	resolve.Description = "用户可标记有权限的空闲会话。协调者可使用活动 run 的执行票据标记自己创建的直接子会话，需要指定最新且已回报的轮次。"
	bind("POST", "/api/conversations/{id}/reopen", "reopen-conversation", "重新打开会话", "conversation", user, nil, agentuse.Conversation{}, 200, s.handleReopenConversation)
	bind("GET", "/api/conversations/{id}/runs/{run_id}", "get-run", "读取 Client 上报的 run", "run", conversation, nil, agentuse.RunDetail{}, 200, s.handleGetRun, query("view", "metadata 返回运行输出、输入及问题，事件另行分页；省略时返回原有的运行和完整事件", &huma.Schema{Type: "string", Enum: []any{"metadata"}}))
	bind("GET", "/api/conversations/{id}/runs/{run_id}/events", "list-run-events", "按游标分页读取某次运行的事件", "run", conversation, nil, agentuse.RunEventPage{}, 200, s.handleRunEvents,
		query("cursor", "上一页的 next_cursor"), query("limit", "1–50，每页默认 20 条", positiveInteger),
		query("view", "process 只读取思考摘要、可读操作和正文事件", &huma.Schema{Type: "string", Enum: []any{"process"}}))
	eventPayload := bind("GET", "/api/conversations/{id}/runs/{run_id}/events/{event_id}", "download-run-event", "下载单条运行事件的完整 JSON", "run", conversation, nil, nil, 200, s.handleRunEventPayload)
	binaryResponse(eventPayload, "application/json")
	bind("POST", "/api/conversations/{id}/runs/{run_id}/cancel", "cancel-run", "发送取消请求，等待 Client 上报结果", "run", user, nil, agentuse.Run{}, 200, s.handleCancelRun)
	bind("POST", "/api/conversations/{id}/runs/{run_id}/requests/{request_id}/reply", "answer-run-request", "回答执行中的交互请求", "run", user, answerRunBody{}, answerRunResponse{}, 202, s.handleAnswerRun)

	runHeader := &huma.Param{Name: "X-Agentuse-Run", In: "header", Description: "设备上传必填，Server 校验本会话活动 run 的归属", Schema: &huma.Schema{Type: "string"}}
	upload := bind("POST", "/api/conversations/{id}/attachments", "upload-attachment", "上传会话附件", "attachment", attachment, nil, agentuse.Attachment{}, 201, s.handleUploadAttachment, runHeader)
	multipart(upload, map[string]*huma.Schema{"file": binary, "filename": {Type: "string", Description: "可选的显示文件名，覆盖 file 自带的文件名"}, "path": {Type: "string", Description: "conversation 内的相对文件路径；用户上传固定归入 user_input/"}})
	upload.Description += " 单文件最大 " + strconv.FormatInt(s.cfg.AttachmentMaxBytes, 10) + " 字节，会话附件总量最大 " + strconv.FormatInt(s.cfg.AttachmentConversationMaxBytes, 10) + " 字节。"
	min, max := float64(1), float64(100)
	bind("GET", "/api/conversations/{id}/attachments", "list-attachments", "分页读取会话附件", "attachment", attachment, nil, agentuse.AttachmentPage{}, 200, s.handleListAttachments, runHeader, &huma.Param{Name: "limit", In: "query", Schema: &huma.Schema{Type: "integer", Minimum: &min, Maximum: &max, Default: 100}}, query("cursor", "上一页的 next_cursor"), query("run_id", "只列出该 run 上传到本会话的输出附件"))
	bind("GET", "/api/conversations/{id}/attachments/{attachment_id}", "get-attachment", "读取附件元数据", "attachment", attachment, nil, agentuse.Attachment{}, 200, s.handleGetAttachment, runHeader)
	content := bind("GET", "/api/conversations/{id}/attachments/{attachment_id}/content", "download-attachment", "下载附件内容", "attachment", attachment, nil, nil, 200, s.handleAttachmentContent, runHeader)
	binaryResponse(content, "*/*")
	bind("DELETE", "/api/conversations/{id}/attachments/{attachment_id}", "delete-attachment", "删除附件", "attachment", attachmentDelete, nil, nil, 204, s.handleDeleteAttachment)
	ws := bind("GET", protocol.WSPath, "connect-client", "升级为 Client 双向 WebSocket 连接", "client", public, nil, nil, 101, s.cfg.ClientHandler.ServeHTTP, &huma.Param{Name: protocol.ProtocolHeader, In: "header", Required: true, Schema: &huma.Schema{Type: "string", Enum: []any{protocol.ExecutionProtocol}}})
	ws.Description = "HTTP 升级不携带 bearer；随后进行固定 CA、双向挑战、签名策略和默认 TLS 1.3 握手，以本地私钥证明设备身份。Ed25519 公钥认证、注册和 run 授权恢复均走安全通道，业务报文为 agentuse-client/4 的长度前缀 JSON。完整报文和恢复规则见仓库 designs/v3/protocol.md。"
	ws.Extensions = map[string]any{"x-websocket-protocol": protocol.ExecutionProtocol}
	ws.Responses = map[string]*huma.Response{"101": {Description: "Switching Protocols"}, "503": jsonResponse(503, apiErrorBody{})}
	for _, code := range []int{400, 401, 403, 426} {
		ws.Responses[strconv.Itoa(code)] = &huma.Response{Description: http.StatusText(code), Content: map[string]*huma.MediaType{"text/plain": {Schema: &huma.Schema{Type: "string"}}}}
	}
	proxyData := bind("GET", proxywire.Path, "connect-device-proxy", "建立独立的设备代理 WebSocket", "proxy", public, nil, nil, 101, s.handleProxyData, &huma.Param{Name: protocol.ProtocolHeader, In: "header", Required: true, Schema: &huma.Schema{Type: "string", Enum: []any{proxywire.Protocol}}})
	proxyData.Extensions = map[string]any{"x-websocket-protocol": proxywire.Protocol}
	proxyData.Description = "通过 TLS 1.3 验证 Server，使用 Ed25519 公钥认证 Client，再用 yamux 转发本地 HTTP 端口。"
	proxyAccess := apiAccess{wrap: func(h http.HandlerFunc) http.HandlerFunc { return workspaceRoute(s.auth(h)) }, security: user.security}
	bind("GET", proxyDashboard+"/forwards", "list-device-forwards", "列出可用的设备转发与预览", "proxy", proxyAccess, nil, []deviceproxy.Forward{}, 200, s.handleProxyForwards)
	bind("POST", proxyDashboard+"/previews", "save-device-preview", "创建设备预览或更新其可见性", "proxy", proxyAccess, deviceproxy.SavePreview{}, deviceproxy.Preview{}, 200, s.handleSavePreview)
	bind("DELETE", proxyDashboard+"/previews/{id}", "remove-device-preview", "关闭设备预览", "proxy", proxyAccess, nil, nil, 204, s.handleRemovePreview)
	launch := bind("POST", proxyDashboard+"/previews/{id}/open", "open-device-preview", "生成一次性预览启动页", "proxy", proxyAccess, nil, nil, 200, s.handleOpenPreview)
	launch.Responses["200"].Content = map[string]*huma.MediaType{"text/html": {Schema: &huma.Schema{Type: "string"}}}
	for _, m := range []struct{ module, param string }{{"item", "item_id"}, {"agent", "id"}, {"device", "id"}, {"asset", "id"}, {"page", "name"}} {
		bind("PUT", "/api/"+m.module+"s/{"+m.param+"}/category", "set-"+m.module+"-category", "设置分类，空字符串表示移出分类", m.module, user, agentuse.SetCategory{}, nil, 204, s.handleSetCategory(m.module, m.param))
	}
	for _, item := range scopedOperations {
		op := *item.operation
		op.Path = "/api/workspaces/{workspace_id}" + strings.TrimPrefix(op.Path, "/api")
		item.operation.Extensions = map[string]any{"x-agentuse-resource-path": workspace.ResourcePath("", strings.Replace(op.Path, "{workspace_id}", "{namespace}", 1))}
		op.OperationID = "workspace-" + op.OperationID
		if strings.HasPrefix(item.path, "/api/items") {
			op.Description += " 工作区 URL 可用其 item_code 代替 items，例如 /api/workspaces/default/requirement。"
		}
		op.Parameters = append(append([]*huma.Param{}, op.Parameters...), &huma.Param{Name: "workspace_id", In: "path", Required: true, Schema: &huma.Schema{Type: "string"}})
		api.OpenAPI().AddOperation(&op)
		route := op
		route.Path = "/api/workspaces/{workspace_id}" + strings.TrimPrefix(item.path, "/api")
		handler := workspaceRoute(item.handler)
		api.Adapter().Handle(&route, func(ctx huma.Context) {
			r, w := humago.Unwrap(ctx)
			handler(w, r)
		})
	}
	bind("GET", "/api/workspaces", "list-workspaces", "列出账号加入的工作区", "workspace", user, nil, []agentuse.Workspace{}, 200, s.handleListWorkspaces)
	bind("POST", "/api/workspaces", "create-workspace", "创建工作区", "workspace", admin, agentuse.CreateWorkspaceRequest{}, agentuse.Workspace{}, 201, s.handleCreateWorkspace)
	bind("GET", "/api/workspaces/{workspace_id}/routers", "list-routes", "列出模块和分类路由", "router", apiAccess{security: config.Security}, nil, []agentuse.Route{}, 200, workspaceRoute(s.auth(s.handleRoutes)))
	bind("PUT", "/api/workspaces/{workspace_id}/routers", "update-routes", "按模块和分类保存路由", "router", apiAccess{security: config.Security}, agentuse.UpdateRoutes{}, []agentuse.Route{}, 200, workspaceRoute(s.admin(s.handleRoutes)))
	bind("DELETE", "/api/workspaces/{workspace_id}/routers/{module}/{category}", "delete-category", "删除空分类", "router", apiAccess{security: config.Security}, nil, nil, 204, workspaceRoute(s.admin(s.handleRoutes)))
	bind("PUT", "/api/workspaces/{workspace_id}/item-definition", "update-item-definition", "修改工作区条目定义与导航菜单的名称、路径和图标", "workspace", apiAccess{security: config.Security}, agentuse.UpdateItemDefinitionRequest{}, agentuse.Workspace{}, 200, workspaceRoute(s.admin(s.handleUpdateItemDefinition)))
	bind("PUT", "/api/workspaces/{workspace_id}/members/{id}", "set-workspace-member", "添加成员或修改角色", "workspace", apiAccess{security: config.Security}, agentuse.WorkspaceMemberRequest{}, nil, 204, workspaceRoute(s.admin(s.handleWorkspaceMember)))
	bind("DELETE", "/api/workspaces/{workspace_id}/members/{id}", "remove-workspace-member", "移除成员", "workspace", apiAccess{security: config.Security}, nil, nil, 204, workspaceRoute(s.admin(s.handleWorkspaceMember)))
	return api.OpenAPI()
}

func versionQuery(name, description string, minimum float64) *huma.Param {
	return &huma.Param{Name: name, In: "query", Description: description, Schema: &huma.Schema{Type: "integer", Minimum: &minimum}}
}
