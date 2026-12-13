// Package agentuse 是 agentuse HTTP API 的 Go 客户端，给网站后端嵌入 agentuse 用。
// 只依赖标准库。接口见 docs/server/conversations.md,用法见 sdk/golang/README.md。
package agentuse

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/memory-co/agentuse/internal/workspace"
	"github.com/memory-co/agentuse/sdk/golang/api"
)

// UserHeader 是代为某个用户调用时带的请求头，只有 admin 令牌能用。
const UserHeader = "X-Agentuse-User"

// Client 用令牌访问 AgentUse。仅管理员可在支持代用户操作的接口上
// 传入已加入当前空间的用户 ID。空用户 ID 表示以令牌持有人的身份执行。
type Client struct {
	localContext bool
	WorkspaceID  string
	Source       *ConversationSource
	RunID        string
	BaseURL      string
	Token        string
	HTTPClient   *http.Client // 为空时用 http.DefaultClient
}

// New 返回一个以 token 身份调用 baseURL 的客户端。
func New(baseURL, token string) *Client {
	return &Client{BaseURL: strings.TrimRight(baseURL, "/"), Token: token}
}

// NewContextClient calls the local daemon. Only the daemon may choose the upstream namespace.
func NewContextClient(hc *http.Client) *Client {
	return &Client{BaseURL: "http://context", HTTPClient: hc, localContext: true}
}

func (c *Client) path(path string) string {
	if c.localContext {
		return path
	}
	return workspace.ResourcePath(c.WorkspaceID, path)
}

// WithNamespace selects an AgentUse namespace for business resources.
func (c *Client) WithNamespace(name string) *Client { return c.WithWorkspace(name) }

// WithWorkspace returns a copy that uses explicit workspace routes for business resources.
func (c *Client) WithWorkspace(id string) *Client {
	scoped := *c
	scoped.WorkspaceID = id
	return &scoped
}

// Error 是非 2xx 响应。
type Error struct {
	Status  int
	Message string
}

func (e *Error) Error() string { return fmt.Sprintf("agentuse: %d %s", e.Status, e.Message) }

// IsStatus 判断 err 是不是状态码为 status 的 *Error。
func IsStatus(err error, status int) bool {
	e, ok := err.(*Error)
	return ok && e.Status == status
}

// API binds the generated Server API to this client's namespace and user.
// Pass an empty user to use the token's identity.
func (c *Client) API(user string) *api.Client {
	return api.New(workspace.OrDefault(c.WorkspaceID), func(ctx context.Context, method, path string, headers http.Header, body io.Reader) (*http.Response, error) {
		return c.send(ctx, user, method, path, headers, body)
	})
}

func (c *Client) do(ctx context.Context, user, method, path string, body, out any, extra ...http.Header) error {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	headers := make(http.Header)
	for _, h := range extra {
		for k, values := range h {
			headers[k] = values
		}
	}
	// Explicit resource URLs request Kubernetes objects. The generated
	// API and typed convenience methods use the DTO projection.
	if strings.HasPrefix(path, "/apis/") || strings.HasPrefix(path, "/api/v1/") {
		headers.Set("Accept", "application/json")
	}
	if body != nil {
		headers.Set("Content-Type", "application/json")
	}
	resp, err := c.send(ctx, user, method, c.path(path), headers, rd)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil || out == nil || len(raw) == 0 {
		return err
	}
	return json.Unmarshal(raw, out)
}

func (c *Client) send(ctx context.Context, user, method, path string, headers http.Header, body io.Reader) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(c.BaseURL, "/")+path, body)
	if err != nil {
		return nil, err
	}
	req.Header = headers
	if req.Header.Get("Accept") == "" {
		req.Header.Set("Accept", "application/vnd.agentuse.dto+json")
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	c.runHeaders(req)
	if user != "" {
		req.Header.Set(UserHeader, user)
	}
	hc := c.HTTPClient
	if hc == nil {
		hc = http.DefaultClient
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return resp, nil
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	var e struct{ Error string }
	msg := strings.TrimSpace(string(raw))
	if json.Unmarshal(raw, &e) == nil && e.Error != "" {
		msg = e.Error
	}
	if msg == "" {
		msg = http.StatusText(resp.StatusCode)
	}
	return nil, &Error{Status: resp.StatusCode, Message: msg}
}

func esc(s string) string { return url.PathEscape(s) }

// ---- auth / users ----

// Me 返回 user 对应的用户(user 为空时是 admin)。
func (c *Client) Me(ctx context.Context, user string) (*User, error) {
	var u User
	return &u, c.do(ctx, user, "GET", "/api/me", nil, &u)
}

func (c *Client) ListUsers(ctx context.Context) ([]User, error) {
	var us []User
	return us, c.do(ctx, "", "GET", "/api/users", nil, &us)
}

func (c *Client) CreateUser(ctx context.Context, req CreateUserRequest) (*CreatedUser, error) {
	var t CreatedUser
	return &t, c.do(ctx, "", "POST", "/api/users", req, &t)
}

func (c *Client) ResetUserToken(ctx context.Context, userID string) (*UserToken, error) {
	var t UserToken
	return &t, c.do(ctx, "", "POST", "/api/users/"+esc(userID)+"/token", nil, &t)
}

// ---- harnesses ----

func (c *Client) ListHarnesses(ctx context.Context, user string) ([]Harness, error) {
	var as []Harness
	return as, c.do(ctx, user, "GET", "/api/harnesses", nil, &as)
}

func (c *Client) ListAgents(ctx context.Context, user string) ([]Agent, error) {
	var as []Agent
	return as, c.do(ctx, user, "GET", "/api/agents", nil, &as)
}

func (c *Client) CreateAgent(ctx context.Context, user string, req CreateAgentRequest) (*Agent, error) {
	var a Agent
	return &a, c.do(ctx, user, "POST", "/api/agents", req, &a)
}

func (c *Client) GetAgent(ctx context.Context, user, agentID string) (*Agent, error) {
	var a Agent
	return &a, c.do(ctx, user, "GET", "/api/agents/"+esc(agentID), nil, &a)
}

func (c *Client) DeleteAgent(ctx context.Context, user, agentID string) error {
	return c.do(ctx, user, "DELETE", "/api/agents/"+esc(agentID), nil, nil)
}

// ---- devices ----

func (c *Client) ListDevices(ctx context.Context, user string) ([]Device, error) {
	var ds []Device
	return ds, c.do(ctx, user, "GET", "/api/devices", nil, &ds)
}

func (c *Client) LatestClientRelease(ctx context.Context, user string) (ClientRelease, error) {
	var release ClientRelease
	err := c.do(ctx, user, "GET", "/api/devices/latest-release", nil, &release)
	return release, err
}

func (c *Client) UpgradeDevice(ctx context.Context, user, deviceID string) (ClientUpgrade, error) {
	var upgrade ClientUpgrade
	err := c.do(ctx, user, "POST", "/api/devices/"+esc(deviceID)+"/upgrade", nil, &upgrade)
	return upgrade, err
}

// CreateDevice 添加一台 device,返回的 SetupCommand 给用户复制到自己电脑上跑。name 可为空。
func (c *Client) CreateDevice(ctx context.Context, user, name string) (*Device, error) {
	return c.CreateConfiguredDevice(ctx, user, CreateDeviceRequest{Name: name})
}

func (c *Client) CreateConfiguredDevice(ctx context.Context, user string, req CreateDeviceRequest) (*Device, error) {
	var d Device
	return &d, c.do(ctx, user, "POST", "/api/devices", req, &d)
}

func (c *Client) ResetDevice(ctx context.Context, user, deviceID string) (*Device, error) {
	var d Device
	return &d, c.do(ctx, user, "POST", "/api/devices/"+esc(deviceID)+"/reset", nil, &d)
}

func (c *Client) ListRuntimeDevices(ctx context.Context, user string) ([]RuntimeDevice, error) {
	var devices []RuntimeDevice
	err := c.do(ctx, user, "GET", "/api/devices/runtimes", nil, &devices)
	return devices, err
}

func (c *Client) ListRuntimeModels(ctx context.Context, user, deviceID, harness string) (*RuntimeModels, error) {
	var result RuntimeModels
	return &result, c.do(ctx, user, "GET", "/api/devices/"+esc(deviceID)+"/harnesses/"+esc(harness)+"/models", nil, &result)
}

func (c *Client) SetDeviceHarnessScope(ctx context.Context, user, deviceID, harness, scope string) (*Device, error) {
	var d Device
	return &d, c.do(ctx, user, "PUT", "/api/devices/"+esc(deviceID)+"/harnesses/"+esc(harness), map[string]string{"scope": scope}, &d)
}

func (c *Client) DeleteDevice(ctx context.Context, user, deviceID string) error {
	return c.do(ctx, user, "DELETE", "/api/devices/"+esc(deviceID), nil, nil)
}

// ---- conversations ----

func (c *Client) ListConversations(ctx context.Context, user string) ([]Conversation, error) {
	var ss []Conversation
	return ss, c.do(ctx, user, "GET", "/api/conversations", nil, &ss)
}

// CreateConversation 新建会话并发出第一条消息。
func (c *Client) CreateConversation(ctx context.Context, user string, req CreateConversationRequest) (*CreateConversationResponse, error) {
	var r CreateConversationResponse
	return &r, c.do(ctx, user, "POST", "/api/conversations", req, &r)
}

// SendMessage saves a message and freezes its recipient routes without allocating runs or inputs.
func (c *Client) SendMessage(ctx context.Context, user, conversationID string, req MessageRequest) (*Reply, error) {
	var reply Reply
	return &reply, c.do(ctx, user, "POST", "/api/conversations/"+esc(conversationID)+"/messages", req, &reply)
}

func (c *Client) GetConversation(ctx context.Context, user, conversationID string) (*ConversationDetail, error) {
	var d ConversationDetail
	return &d, c.do(ctx, user, "GET", "/api/conversations/"+esc(conversationID), nil, &d)
}

func (c *Client) DeleteConversation(ctx context.Context, user, conversationID string) error {
	return c.do(ctx, user, "DELETE", "/api/conversations/"+esc(conversationID), nil, nil)
}

// ResolveConversation 把 idle 的会话标记为已完成;再发消息就重新打开。
func (c *Client) ResolveConversation(ctx context.Context, user, conversationID string) (*Conversation, error) {
	var s Conversation
	return &s, c.do(ctx, user, "POST", "/api/conversations/"+esc(conversationID)+"/resolve", nil, &s)
}

// ResolveChildConversation marks a direct child resolved from its creating coordinator's active run.
func (c *Client) ResolveChildConversation(ctx context.Context, conversationID string, round int64) (*Conversation, error) {
	var s Conversation
	path := "/api/conversations/" + esc(conversationID) + "/resolve?round=" + strconv.FormatInt(round, 10)
	return &s, c.do(ctx, "", "POST", path, nil, &s)
}

// ReopenConversation 取消已完成，回到 idle。
func (c *Client) ReopenConversation(ctx context.Context, user, conversationID string) (*Conversation, error) {
	var s Conversation
	return &s, c.do(ctx, user, "POST", "/api/conversations/"+esc(conversationID)+"/reopen", nil, &s)
}

// ListChildren reads the direct children of an existing parent conversation.
func (c *Client) ListChildren(ctx context.Context, user, parent string) ([]Conversation, error) {
	out := []Conversation{}
	err := c.do(ctx, user, "GET", "/api/conversations?parent_conversation_id="+url.QueryEscape(parent), nil, &out)
	return out, err
}
func (c *Client) GetCoordinationPlan(ctx context.Context, conversation string) (CoordinationPlan, error) {
	var out CoordinationPlan
	err := c.do(ctx, "", "GET", "/api/conversations/"+esc(conversation)+"/plan", nil, &out)
	return out, err
}

func (c *Client) SetCoordinationPlan(ctx context.Context, conversation, markdown string) error {
	return c.do(ctx, "", "PUT", "/api/conversations/"+esc(conversation)+"/plan", SetCoordinationPlanRequest{Markdown: &markdown}, nil)
}

func (c *Client) ListCoordinationPlans(ctx context.Context, conversation string) ([]CoordinationPlan, error) {
	var out []CoordinationPlan
	err := c.do(ctx, "", "GET", "/api/conversations/"+esc(conversation)+"/plans", nil, &out)
	return out, err
}

func (c *Client) ListConversationExecutors(ctx context.Context, conversation string) ([]ConversationExecutor, error) {
	out := []ConversationExecutor{}
	err := c.do(ctx, "", "GET", "/api/conversations/"+esc(conversation)+"/executors", nil, &out)
	return out, err
}

func (c *Client) GetConversationRound(ctx context.Context, user, conversation string, seq int64) (*ConversationDetail, error) {
	var d ConversationDetail
	err := c.do(ctx, user, "GET", "/api/conversations/"+esc(conversation)+"?round="+strconv.FormatInt(seq, 10), nil, &d)
	return &d, err
}
func (c *Client) DeleteConversationTree(ctx context.Context, user, conversation string) error {
	return c.do(ctx, user, "DELETE", "/api/conversations/"+esc(conversation)+"?recursive=true", nil, nil)
}

func (c *Client) WaitConversation(ctx context.Context, user, conversationID string, interval time.Duration, opts ...WaitOptions) (*ConversationDetail, error) {
	if interval <= 0 {
		interval = 2 * time.Second
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		d, err := c.GetConversation(ctx, user, conversationID)
		if err != nil {
			return nil, err
		}
		if d.Conversation.Status == "idle" || d.Conversation.Status == "resolved" || (d.Conversation.Status == "waiting" && (len(opts) > 0 && opts[0].ReturnOnWaiting)) {
			return d, nil
		}
		select {
		case <-ctx.Done():
			return d, ctx.Err()
		case <-t.C:
		}
	}
}

// Request uses the same authenticated transport as the typed SDK methods.
func (c *Client) Request(ctx context.Context, user, method, path string, body, out any) error {
	return c.do(ctx, user, method, path, body, out)
}
func (c *Client) runHeaders(r *http.Request) {
	if c.Source != nil {
		r.Header.Set("X-Agentuse-Conversation", c.Source.ConversationID)
		r.Header.Set("X-Agentuse-Agent", c.Source.AgentID)
		r.Header.Set("X-Agentuse-Session", c.Source.SessionID)
		r.Header.Set("X-Agentuse-Run", c.Source.RunID)
	}
	if c.RunID != "" && (c.Source == nil || c.Source.RunID == "") {
		r.Header.Set("X-Agentuse-Run", c.RunID)
	}
}

func resourceAccessPath(resource, id string) (string, error) {
	switch resource {
	case "agents", "devices", "assets", "pages", "deviceports":
		return "/api/" + resource + "/" + esc(id) + "/access", nil
	default:
		return "", fmt.Errorf("unsupported access resource %q", resource)
	}
}

// GetResourceAccess returns explicit grants for a namespaced resource.
func (c *Client) GetResourceAccess(ctx context.Context, user, resource, id string) ([]AccessGrant, error) {
	path, err := resourceAccessPath(resource, id)
	if err != nil {
		return nil, err
	}
	var a ResourceAccess
	err = c.do(ctx, user, "GET", path, nil, &a)
	return a.Access, err
}

// SetResourceAccess replaces the complete grant list. An empty slice revokes sharing.
func (c *Client) SetResourceAccess(ctx context.Context, user, resource, id string, access []AccessGrant) error {
	path, err := resourceAccessPath(resource, id)
	if err != nil {
		return err
	}
	return c.do(ctx, user, "PUT", path, ResourceAccess{Access: access}, nil)
}
