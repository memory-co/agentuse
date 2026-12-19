// Package controller serves the HTTP API, management UI and installation endpoints.
package controller

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/hub"
	deviceproxy "github.com/memory-co/agentuse/server/internal/proxy"
	"github.com/memory-co/agentuse/server/internal/service"
	agentservice "github.com/memory-co/agentuse/server/internal/service/agent"
	conversationservice "github.com/memory-co/agentuse/server/internal/service/conversation"
	fileservice "github.com/memory-co/agentuse/server/internal/service/file"
	itemservice "github.com/memory-co/agentuse/server/internal/service/item"
	runservice "github.com/memory-co/agentuse/server/internal/service/run"
)

type Config struct {
	FileStore                      *fileservice.Service
	FilesDir                       string
	ClientHandler                  http.Handler
	Proxy                          *deviceproxy.Server
	AttachmentMaxBytes             int64
	AttachmentConversationMaxBytes int64
	// PublicURL 是启动层确定的公开访问地址，写进登录链接、安装命令和 setup.sh。
	PublicURL string
	// DistDir 放各平台的 agentuse 二进制(agentuse-<os>-<arch>),setup.sh 从这里下载。
	DistDir string
	Logger  *log.Logger
}

type Server struct {
	cfg              Config
	service          *service.Service
	log              *log.Logger
	mux              *http.ServeMux
	passwordAttempts passwordAttempts
	passwordChecks   chan struct{}
}

const (
	defaultAttachmentMaxBytes             = 100 << 20
	defaultAttachmentConversationMaxBytes = 1 << 30
)

func New(st *service.Service, cfg Config) *Server {
	if cfg.Logger == nil {
		cfg.Logger = log.Default()
	}

	if cfg.AttachmentMaxBytes <= 0 {
		cfg.AttachmentMaxBytes = defaultAttachmentMaxBytes
	}
	if cfg.AttachmentConversationMaxBytes <= 0 {
		cfg.AttachmentConversationMaxBytes = defaultAttachmentConversationMaxBytes
	}
	cfg.PublicURL = strings.TrimRight(cfg.PublicURL, "/")
	s := &Server{cfg: cfg, log: cfg.Logger, mux: http.NewServeMux(), passwordChecks: make(chan struct{}, 8)}
	s.service = st
	if st != nil {
		st.Log = cfg.Logger
		s.service.ConversationService.ConfigureConversationAttachments(cfg.AttachmentMaxBytes, cfg.AttachmentConversationMaxBytes, cfg.Logger)
	}
	if s.cfg.ClientHandler == nil {
		if st != nil {
			transport := hub.New(st, cfg.Logger)
			st.SetNotifier(transport)
			s.cfg.ClientHandler = transport
		} else {
			s.cfg.ClientHandler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { writeErr(w, 503, "device transport not configured") })
		}
	}
	if st != nil {
		files := cfg.FileStore
		if files == nil {
			dir := cfg.FilesDir
			if dir == "" {
				home, _ := os.UserHomeDir()
				dir = filepath.Join(home, ".agentuse", "files")
			}
			var err error
			files, err = fileservice.NewLocal(dir)
			if err != nil {
				cfg.Logger.Printf("file storage: %v", err)
			}
		}
		if files != st.Files {
			if err := st.ConfigureFiles(files); err != nil {
				cfg.Logger.Printf("initialize workspace assets: %v", err)
			}
		}
		st.IngressService.PortsChanged = s.refreshDevicePorts
		st.PermissionService.PortsChanged = s.refreshDevicePorts
		if s.cfg.Proxy != nil {
			st.WorkspaceService.MemberRemoved = s.cfg.Proxy.RevokeMember
		}
	}
	if transport, ok := s.cfg.ClientHandler.(*hub.Hub); ok {
		transport.PortsEnabled = s.cfg.Proxy != nil
		if st != nil && st.NodeService != nil {
			st.NodeService.Driver = transport
		}
	}
	if st != nil && st.NodeService != nil {
		st.NodeService.Run()
	}
	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Proxy != nil && s.cfg.Proxy.ServePreview(w, r) {
		return
	}
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.cloudRoutes()
	s.mux.HandleFunc("/", s.handleWeb)
	s.mux.HandleFunc("/api/", s.handleUnknownAPI)
	s.mux.HandleFunc("/api/workspaces/{workspace_id}/{item_code}", s.handleWorkspaceItemAlias)
	s.mux.HandleFunc("/api/workspaces/{workspace_id}/{item_code}/{rest...}", s.handleWorkspaceItemAlias)
	s.mux.HandleFunc("GET /setup.sh", s.handleSetupScript)
	s.mux.HandleFunc("GET /download/{file}", s.handleDownload)

	s.mux.HandleFunc("GET "+proxyDashboard, workspaceRoute(s.auth(s.handleProxyDashboard)))
	s.mux.HandleFunc("POST "+proxyDashboard, workspaceRoute(s.auth(s.handleProxyDashboard)))
	s.registerAPI()
}

// Keep missing resources at 404, including removed namespaces, while retaining
// 405 and Allow for a known resource requested with an unsupported method.
func (s *Server) handleUnknownAPI(w http.ResponseWriter, r *http.Request) {
	var allowed []string
	for _, method := range []string{"DELETE", "GET", "HEAD", "OPTIONS", "PATCH", "POST", "PUT", "TRACE"} {
		probe := r.Clone(r.Context())
		probe.Method = method
		_, pattern := s.mux.Handler(probe)
		if strings.HasPrefix(pattern, method+" ") || (method == "HEAD" && strings.HasPrefix(pattern, "GET ")) {
			allowed = append(allowed, method)
		}
	}
	if len(allowed) > 0 {
		w.Header().Set("Allow", strings.Join(allowed, ", "))
		writeErr(w, http.StatusMethodNotAllowed, "HTTP method not allowed")
		return
	}
	writeErr(w, http.StatusNotFound, "API endpoint not found")
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, apiErrorBody{Error: msg})
}

func (s *Server) serviceErr(w http.ResponseWriter, err error) {
	if errors.Is(err, itemservice.ErrItemOwner) || errors.Is(err, conversationservice.ErrConversationScope) || errors.Is(err, conversationservice.ErrConversationOwner) || errors.Is(err, runservice.ErrAccess) {
		writeErr(w, 403, err.Error())
		return
	}
	if errors.Is(err, conversationservice.ErrConversationChildren) {
		writeErr(w, 409, err.Error())
		return
	}
	if errors.Is(err, database.ErrNotFound) || errors.Is(err, os.ErrNotExist) {
		writeErr(w, http.StatusNotFound, "不存在")
		return
	}
	if (errors.Is(err, itemservice.ErrConflict) || errors.Is(err, itemservice.ErrBinding)) || errors.Is(err, agentservice.ErrConflict) || errors.Is(err, conversationservice.ErrConversationBusy) || errors.Is(err, runservice.ErrQuestionClosed) || errors.Is(err, conversationservice.ErrConversationState) || errors.Is(err, runservice.ErrRunState) || errors.Is(err, conversationservice.ErrAttachmentReferenced) || errors.Is(err, conversationservice.ErrAttachmentPathConflict) || errors.Is(err, fileservice.ErrExists) {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	writeErr(w, http.StatusBadRequest, err.Error())
}

func readJSON(r *http.Request, v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return errors.New("请求体不是合法 JSON")
	}
	return nil
}

func readMessageJSON(r *http.Request, v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		return errors.New("请求体必须是单个 JSON 对象")
	}
	return nil
}
