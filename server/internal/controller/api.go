package controller

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/memory-co/agentuse/internal/protocol"
	"github.com/memory-co/agentuse/internal/securews"
	"github.com/memory-co/agentuse/internal/workspace"
	agentuse "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/hub"
	deviceservice "github.com/memory-co/agentuse/server/internal/service/device"
	userservice "github.com/memory-co/agentuse/server/internal/service/user"
)

const cookieName = "agentuse_token"

// actAsHeader:admin 令牌带上它，就按这个用户的身份执行(见 designs/v3/server-user.md)。
const actAsHeader = "X-Agentuse-User"

type userKey struct{}

func currentUser(r *http.Request) agentuse.User { return r.Context().Value(userKey{}).(agentuse.User) }

func requestToken(r *http.Request) string {
	if h := r.Header.Get("Authorization"); strings.HasPrefix(h, "Bearer ") {
		return strings.TrimPrefix(h, "Bearer ")
	}
	return ""
}

func cookieToken(r *http.Request) string {
	if c, err := r.Cookie(cookieName); err == nil {
		token, err := url.QueryUnescape(c.Value)
		if err == nil {
			return token
		}
	}
	return ""
}

func (s *Server) requestUser(r *http.Request) (agentuse.User, error) {
	if strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
		return s.service.UserService.UserByToken(r.Context(), requestToken(r))
	}
	return s.service.UserService.UserByBrowserSession(r.Context(), cookieToken(r))
}

// auth accepts a human user cookie/token; device execution has its own verifier.
func (s *Server) auth(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u, err := s.requestUser(r)
		if err != nil {
			writeErr(w, 401, "令牌无效")
			return
		}
		ctx := r.Context()
		if workspace.Bound(ctx) {
			role, err := s.service.WorkspaceService.Role(ctx, workspace.ID(ctx), u.ID)
			if err != nil {
				s.serviceErr(w, err)
				return
			}
			u.Role = role
		}
		if as := strings.TrimSpace(r.Header.Get(actAsHeader)); as != "" && as != u.ID {
			if !u.IsAdmin() || (!workspace.Bound(ctx) && r.URL.Path != "/api/me") {
				writeErr(w, 403, "只有工作区管理员可代为用户")
				return
			}
			u, err = s.service.UserService.GetUser(ctx, as)
			if err == nil && workspace.Bound(ctx) {
				u.Role, err = s.service.WorkspaceService.Role(ctx, workspace.ID(ctx), as)
			}
			if err != nil {
				s.serviceErr(w, err)
				return
			}
		}
		h(w, r.WithContext(context.WithValue(r.Context(), userKey{}, u)))
	}
}

func (s *Server) admin(h http.HandlerFunc) http.HandlerFunc {
	return s.auth(func(w http.ResponseWriter, r *http.Request) {
		if !currentUser(r).IsAdmin() {
			writeErr(w, http.StatusForbidden, "需要管理员")
			return
		}
		h(w, r)
	})
}

func (s *Server) setCookie(w http.ResponseWriter, token string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name: cookieName, Value: url.QueryEscape(token), Path: "/", MaxAge: maxAge,
		HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: strings.HasPrefix(s.cfg.PublicURL, "https://"),
	})
}

func (s *Server) handleLogout(w http.ResponseWriter, _ *http.Request) {
	s.setCookie(w, "", -1)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, currentUser(r))
}

func (s *Server) handleFilterPeople(w http.ResponseWriter, r *http.Request) {
	users, err := s.service.UserService.ListUsers(r.Context())
	if err != nil {
		s.serviceErr(w, err)
		return
	}
	people := make([]agentuse.ItemPerson, 0, len(users))
	for _, user := range users {
		people = append(people, agentuse.ItemPerson{UserID: user.ID, Name: user.Name})
	}
	writeJSON(w, http.StatusOK, people)
}

func (s *Server) handleListUsers(w http.ResponseWriter, r *http.Request) {
	users, err := s.service.UserService.ListUsers(r.Context())
	if err != nil {
		s.serviceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, users)
}

func (s *Server) handleCreateUser(w http.ResponseWriter, r *http.Request) {
	var req agentuse.CreateUserRequest
	if err := readJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.Role == "" {
		req.Role = agentuse.RoleUser
	}
	ctx := r.Context()
	if r.PathValue("workspace_id") == "" {
		if principal, err := s.requestUser(r); err == nil && principal.IsAdmin() {
			ctx = workspace.WithID(ctx, "")
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	u, token, password, err := s.service.UserService.CreateUser(ctx, req.ID, req.Name, req.Email, req.Role)
	if errors.Is(err, userservice.ErrEmailInUse) {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	if err != nil {
		s.serviceErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, agentuse.CreatedUser{
		UserToken:       agentuse.UserToken{User: u, Token: token},
		OneTimePassword: password,
		LoginURL:        userservice.ActivationURL(s.cfg.PublicURL+"/"+workspace.ID(ctx)+"/explorer", u.Email, password),
	})
}

func (s *Server) handleResetUserToken(w http.ResponseWriter, r *http.Request) {
	principal, err := s.requestUser(r)
	if err != nil || !principal.IsAdmin() {
		writeErr(w, 403, "requires instance administrator")
		return
	}
	if _, err := s.service.WorkspaceService.Role(r.Context(), workspace.ID(r.Context()), r.PathValue("id")); err != nil {
		s.serviceErr(w, err)
		return
	}
	u, token, err := s.service.UserService.ResetUserToken(r.Context(), r.PathValue("id"))
	if err != nil {
		s.serviceErr(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, agentuse.UserToken{User: u, Token: token})
}

func (s *Server) handleListHarnesses(w http.ResponseWriter, r *http.Request) {
	harnesses, err := s.service.DeviceService.ListHarnesses(r.Context(), currentUser(r))
	if err != nil {
		s.serviceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, harnesses)
}

func (s *Server) handleListAgents(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	source := currentSource(r)
	if source != nil {
		v, err := s.service.ConversationService.GetConversation(r.Context(), source.User, source.ConversationID)
		if err != nil {
			s.serviceErr(w, err)
			return
		}
		if v.ParentConversationID != "" || v.Mode != agentuse.ConversationModeCollaborative {
			writeErr(w, 403, "agent selection is only available to the top-level coordinator")
			return
		}
		if source.DeviceUserID != user.ID {
			user.ID = ""
		}
	}
	filters, ok := readFilterGroups[agentuse.AgentFilterGroups](w, r)
	if !ok {
		return
	}
	var agents []agentuse.Agent
	var err error
	if source != nil {
		agents, err = s.service.AgentService.ListUsableAgents(r.Context(), user.ID, filters)
	} else {
		agents, err = s.service.AgentService.ListAgents(r.Context(), user, filters)
	}
	if err != nil {
		s.serviceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, agents)
}

func (s *Server) handleCreateAgent(w http.ResponseWriter, r *http.Request) {
	var req agentuse.CreateAgentRequest
	if err := readMessageJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	a, err := s.service.AgentService.CreateConfiguredAgentResource(r.Context(), currentUser(r).ID, req, nil)
	if err != nil {
		s.serviceErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, a)
}

func (s *Server) handleGetAgent(w http.ResponseWriter, r *http.Request) {
	a, err := s.service.AgentService.GetAgent(r.Context(), currentUser(r), r.PathValue("id"))
	if err != nil {
		s.serviceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, a)
}

func (s *Server) handleAgentRuns(w http.ResponseWriter, r *http.Request) {
	rows, err := s.service.AgentService.RecentRuns(r.Context(), currentUser(r), r.PathValue("id"))
	if err != nil {
		s.serviceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rows)
}

func (s *Server) handleDeleteAgent(w http.ResponseWriter, r *http.Request) {
	if err := s.service.AgentService.DeleteAgent(r.Context(), currentUser(r), r.PathValue("id")); err != nil {
		s.serviceErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Only create/reset responses carry private key material.
type deviceView = agentuse.Device

func (s *Server) writeDeviceSetup(w http.ResponseWriter, status int, device agentuse.Device) {
	device.SetupServerPin = securews.ServerID(s.service.Security.Identity.CA)
	device.SetupCommand = deviceSetupCommand(s.cfg.PublicURL, device.SetupServerPin, device.SetupToken, device.WorkspaceID)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, status, device)
}

func (s *Server) handleListDevices(w http.ResponseWriter, r *http.Request) {
	filters, ok := readFilterGroups[agentuse.DeviceFilterGroups](w, r)
	if !ok {
		return
	}
	ds, err := s.service.DeviceService.VisibleDevices(r.Context(), currentUser(r), "", filters)
	if err != nil {
		s.serviceErr(w, err)
		return
	}
	s.addDeviceUpgrades(r, ds)
	writeJSON(w, http.StatusOK, ds)
}

func (s *Server) handleDeviceDetail(w http.ResponseWriter, r *http.Request) {
	ds, err := s.service.DeviceService.VisibleDevices(r.Context(), currentUser(r), r.PathValue("id"), nil)
	if err != nil {
		s.serviceErr(w, err)
		return
	}
	if len(ds) == 0 {
		writeErr(w, http.StatusNotFound, "设备不存在")
		return
	}
	s.addDeviceUpgrades(r, ds)
	writeJSON(w, http.StatusOK, ds[0])
}

func (s *Server) addDeviceUpgrades(r *http.Request, ds []agentuse.Device) {
	u := currentUser(r)
	if transport, ok := s.cfg.ClientHandler.(*hub.Hub); ok {
		for i := range ds {
			if u.IsAdmin() || ds[i].UserID == u.ID {
				ds[i].ClientUpgrade = transport.ClientUpgrade(ds[i].ID)
			}
		}
	}
}

func (s *Server) handleLatestClientRelease(w http.ResponseWriter, r *http.Request) {
	release, err := s.service.UpgradeService.LatestClient(r.Context())
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, release)
}

func (s *Server) handleUpgradeDevice(w http.ResponseWriter, r *http.Request) {
	d, err := s.service.DeviceService.GetDevice(r.Context(), currentUser(r), r.PathValue("id"))
	if err != nil {
		s.serviceErr(w, err)
		return
	}
	transport, ok := s.cfg.ClientHandler.(*hub.Hub)
	if !ok || d.Status != agentuse.DeviceOnline || !slices.Contains(d.Capabilities, protocol.CapabilityClientUpgrade) {
		writeErr(w, http.StatusConflict, "设备离线或 Client 不支持远程升级")
		return
	}
	release, err := s.service.UpgradeService.LatestClient(r.Context())
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	upgrade, err := transport.UpgradeClient(r.Context(), d.ID, release.Version)
	if err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, upgrade)
}

func (s *Server) handleCreateDevice(w http.ResponseWriter, r *http.Request) {
	var req agentuse.CreateDeviceRequest
	if r.ContentLength != 0 {
		if err := readMessageJSON(r, &req); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	d, err := s.service.DeviceService.CreateConfiguredDevice(r.Context(), currentUser(r).ID, req)
	if err != nil {
		s.serviceErr(w, err)
		return
	}
	s.writeDeviceSetup(w, http.StatusCreated, d)
}

func (s *Server) handleDeleteDevice(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.service.DeviceService.DeleteDevice(r.Context(), currentUser(r), id); err != nil {
		s.serviceErr(w, err)
		return
	}
	if s.cfg.Proxy != nil {
		s.cfg.Proxy.DropDevice(workspace.ID(r.Context()), id, true)
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleResetDevice(w http.ResponseWriter, r *http.Request) {
	d, err := s.service.DeviceService.ResetDeviceSetup(r.Context(), currentUser(r), r.PathValue("id"))
	if err != nil {
		s.serviceErr(w, err)
		return
	}
	if s.cfg.Proxy != nil {
		s.cfg.Proxy.DropDevice(workspace.ID(r.Context()), d.ID, false)
	}
	s.writeDeviceSetup(w, http.StatusOK, d)
}

func (s *Server) handleListRuntimeModels(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, harness := r.PathValue("id"), r.PathValue("harness")
	if err := s.service.DeviceService.CheckRuntime(ctx, s.service.DB, currentUser(r).ID, id, harness); err != nil {
		if errors.Is(err, deviceservice.ErrRuntimeUnavailable) {
			writeErr(w, http.StatusNotFound, "执行器不可用")
			return
		}
		s.serviceErr(w, err)
		return
	}
	transport, ok := s.cfg.ClientHandler.(*hub.Hub)
	if !ok {
		writeErr(w, http.StatusServiceUnavailable, "设备连接不可用")
		return
	}
	models, err := transport.RuntimeModels(ctx, id, harness)
	if err != nil {
		writeErr(w, http.StatusServiceUnavailable, "无法获取模型列表，可手动输入模型 ID")
		return
	}
	writeJSON(w, http.StatusOK, models)
}

func (s *Server) handleListRuntimeDevices(w http.ResponseWriter, r *http.Request) {
	devices, err := s.service.DeviceService.ListRuntimeDevices(r.Context(), currentUser(r))
	if err != nil {
		s.serviceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, devices)
}

// A namespace administrator must not share another member's local services
// or harnesses by acting as the device owner.
func (s *Server) directUser(r *http.Request) bool {
	if r.Header.Get(actAsHeader) == "" {
		return true
	}
	actor, err := s.requestUser(r)
	return err == nil && actor.ID == currentUser(r).ID
}

func (s *Server) handleSetHarnessScope(w http.ResponseWriter, r *http.Request) {
	if !s.directUser(r) {
		writeErr(w, http.StatusForbidden, "only the device owner can share a harness")
		return
	}
	var req harnessScopeBody
	if err := readJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	u := currentUser(r)
	id := r.PathValue("id")
	if err := s.service.DeviceService.SetDeviceHarnessScope(r.Context(), u, id, r.PathValue("harness"), req.Scope); err != nil {
		s.serviceErr(w, err)
		return
	}
	d, err := s.service.DeviceService.VisibleDevice(r.Context(), u, id)
	if err != nil {
		s.serviceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

func (s *Server) handleListConversations(w http.ResponseWriter, r *http.Request) {
	for key := range r.URL.Query() {
		if key != "parent_conversation_id" {
			writeErr(w, 400, "unknown query parameter: "+key)
			return
		}
	}
	parent := r.URL.Query().Get("parent_conversation_id")
	if source := currentSource(r); source != nil {
		own, err := s.service.ConversationService.GetConversation(r.Context(), source.User, source.ConversationID)
		if err != nil {
			s.serviceErr(w, err)
			return
		}
		if own.ParentConversationID != "" || own.Mode != agentuse.ConversationModeCollaborative || parent != own.ID {
			writeErr(w, 403, "only a top-level execution may list its direct children")
			return
		}
	}
	var out []agentuse.Conversation
	var err error
	if parent != "" {
		out, err = s.service.ConversationService.ListChildren(r.Context(), currentUser(r), parent, 100)
	} else {
		out, err = s.service.ConversationService.ListConversations(r.Context(), currentUser(r), 100)
	}
	if err != nil {
		s.serviceErr(w, err)
		return
	}
	writeJSON(w, 200, out)
}
func (s *Server) handleCreateConversation(w http.ResponseWriter, r *http.Request) {
	var req agentuse.CreateConversationRequest
	if err := readMessageJSON(r, &req); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	v, reply, err := s.service.ConversationService.CreateConversation(r.Context(), currentUser(r), req.ParentConversationID, req.Title, req.Prompt, req.ToAgentIDs, req.ToUserIDs, req.Mode, req.Executor, currentSource(r))
	if err != nil {
		s.serviceErr(w, err)
		return
	}
	out := agentuse.CreateConversationResponse{Conversation: v, Runs: []agentuse.Run{}, RunInputs: []agentuse.RunInput{}}
	if reply != nil {
		out.Round = reply.Round
		out.Message = reply.Message
		out.Runs = reply.Runs
		out.RunInputs = reply.RunInputs
	}
	writeJSON(w, 201, out)
}
func (s *Server) handleListCoordinationPlans(w http.ResponseWriter, r *http.Request) {
	plans, err := s.service.ConversationService.ListCoordinationPlans(r.Context(), currentUser(r), r.PathValue("id"))
	if err != nil {
		s.serviceErr(w, err)
		return
	}
	writeJSON(w, 200, plans)
}

func (s *Server) handleCoordinationPlan(w http.ResponseWriter, r *http.Request) {
	source := currentSource(r)
	if source == nil {
		writeErr(w, 403, "active coordinator required")
		return
	}
	var in agentuse.SetCoordinationPlanRequest
	if r.Method == http.MethodPut {
		if readMessageJSON(r, &in) != nil || in.Markdown == nil {
			writeErr(w, 400, "markdown is required")
			return
		}
	}
	plan, err := s.service.ConversationService.CoordinationPlan(r.Context(), *source, r.PathValue("id"), in.Markdown)
	if err != nil {
		s.serviceErr(w, err)
		return
	}
	if r.Method == http.MethodPut {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	writeJSON(w, 200, plan)
}

func (s *Server) handleConversationExecutors(w http.ResponseWriter, r *http.Request) {
	source := currentSource(r)
	if source == nil {
		writeErr(w, http.StatusForbidden, "executors are available to the running manager")
		return
	}
	out, err := s.service.ConversationService.Executors(r.Context(), *source, r.PathValue("id"))
	if err != nil {
		s.serviceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleAddMessage(w http.ResponseWriter, r *http.Request) {
	var req agentuse.MessageRequest
	if err := readMessageJSON(r, &req); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	var reply agentuse.Reply
	var err error
	if source := currentSource(r); source != nil {
		reply, err = s.service.ConversationService.SendAgentMessage(r.Context(), *source, r.PathValue("id"), req.Prompt, req.ToAgentIDs, req.ToUserIDs, req.AttachmentIDs, req.ReplyToMessageID)
	} else {
		reply, err = s.service.ConversationService.SendMessage(r.Context(), currentUser(r), r.PathValue("id"), req.Prompt, req.ToAgentIDs, req.ToUserIDs, req.AttachmentIDs, req.ReplyToMessageID)
	}
	if err != nil {
		s.serviceErr(w, err)
		return
	}
	writeJSON(w, 201, reply)
}
func (s *Server) handleGetConversation(w http.ResponseWriter, r *http.Request) {
	if p := currentExecution(r); p != nil && p.Preparing {
		v, err := s.service.ConversationService.GetConversation(r.Context(), currentUser(r), p.Claims.ConversationID)
		if err != nil {
			s.serviceErr(w, err)
			return
		}
		writeJSON(w, 200, agentuse.ConversationDetail{Conversation: v})
		return
	}
	if !s.conversationInScope(w, r, r.PathValue("id"), false) {
		return
	}
	params := r.URL.Query()
	for key := range params {
		if key != "round" && key != "view" {
			writeErr(w, 400, "unknown query parameter: "+key)
			return
		}
	}
	var v agentuse.ConversationDetail
	var err error
	summary := false
	if view, ok := params["view"]; ok {
		if len(view) != 1 || view[0] != "summary" {
			writeErr(w, 400, "view must be summary")
			return
		}
		summary = true
	}
	var round int64
	if raw, ok := params["round"]; ok {
		if len(raw) != 1 {
			writeErr(w, 400, "round must be a positive integer")
			return
		}
		seq, e := strconv.ParseInt(raw[0], 10, 64)
		if e != nil || seq <= 0 {
			writeErr(w, 400, "round must be a positive integer")
			return
		}
		round = seq
	}
	id := r.PathValue("id")
	if summary {
		v, err = s.service.ConversationService.ReadConversationSummary(r.Context(), currentUser(r), id, round)
	} else if round != 0 {
		v, err = s.service.ConversationService.ReadRound(r.Context(), currentUser(r), id, round)
	} else {
		v, err = s.service.ConversationService.ReadConversation(r.Context(), currentUser(r), r.PathValue("id"))
	}
	if err != nil {
		s.serviceErr(w, err)
		return
	}
	writeJSON(w, 200, v)
}
func (s *Server) conversationInScope(w http.ResponseWriter, r *http.Request, id string, write bool) bool {
	if source := currentSource(r); source != nil {
		if err := s.service.ConversationService.CheckAgentAccess(r.Context(), *source, id, write); err != nil {
			s.serviceErr(w, err)
			return false
		}
	}
	return true
}
func (s *Server) handleRenameConversation(w http.ResponseWriter, r *http.Request) {
	var req renameConversationBody
	if err := readMessageJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	conversation, err := s.service.ConversationService.RenameConversation(r.Context(), currentUser(r), r.PathValue("id"), req.Title)
	if err != nil {
		s.serviceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, conversation)
}

func (s *Server) handleResolveConversation(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var v agentuse.Conversation
	var err error
	if source := currentSource(r); source != nil {
		raw := r.URL.Query()["round"]
		if len(raw) != 1 {
			writeErr(w, http.StatusBadRequest, "round must be a positive integer")
			return
		}
		seq, parseErr := strconv.ParseInt(raw[0], 10, 64)
		if parseErr != nil || seq <= 0 {
			writeErr(w, http.StatusBadRequest, "round must be a positive integer")
			return
		}
		v, err = s.service.ConversationService.ResolveChildConversation(r.Context(), *source, id, seq)
	} else {
		v, err = s.service.ConversationService.ResolveConversation(r.Context(), currentUser(r), id)
	}
	if err != nil {
		s.serviceErr(w, err)
		return
	}
	writeJSON(w, 200, v)
}
func (s *Server) handleReopenConversation(w http.ResponseWriter, r *http.Request) {
	v, err := s.service.ConversationService.ReopenConversation(r.Context(), currentUser(r), r.PathValue("id"))
	if err != nil {
		s.serviceErr(w, err)
		return
	}
	writeJSON(w, 200, v)
}
func (s *Server) handleDeleteConversation(w http.ResponseWriter, r *http.Request) {
	recursive := r.URL.Query().Get("recursive")
	if recursive != "" && recursive != "true" && recursive != "false" {
		writeErr(w, 400, "recursive must be true or false")
		return
	}
	var err error
	if recursive == "true" {
		err = s.service.ConversationService.DeleteTree(r.Context(), currentUser(r), r.PathValue("id"))
	} else {
		err = s.service.ConversationService.DeleteConversation(r.Context(), currentUser(r), r.PathValue("id"))
	}
	if err != nil {
		s.serviceErr(w, err)
		return
	}
	w.WriteHeader(204)
}

func firstRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

// handleDeviceMe retires the old device HTTP bearer identity exchange.
func (s *Server) handleDeviceMe(w http.ResponseWriter, r *http.Request) {
	writeErr(w, http.StatusUpgradeRequired, "device authentication requires the secure WebSocket protocol")
}

func (s *Server) handleRegister(w http.ResponseWriter, r *http.Request) {
	w.Header().Set(protocol.ProtocolHeader, protocol.ExecutionProtocol)
	writeErr(w, http.StatusUpgradeRequired, "import an Ed25519 device private key using the current Client")
}
