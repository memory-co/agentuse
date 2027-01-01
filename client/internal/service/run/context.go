package run

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
	"github.com/memory-co/agentuse/client/internal/fileutil"
	"github.com/memory-co/agentuse/client/internal/service/harness"
	"github.com/memory-co/agentuse/client/internal/service/session"
	sdk "github.com/memory-co/agentuse/sdk/golang"
)

const ContextInstructions = `# Execution context tools

When a human must choose, clarify or authorize an action, you must use your runtime's native structured question or approval tool when available. This includes choosing among proposed plans after a report. Do not ask the user to reply with a letter or number in plain text when a structured tool is available. Group related questions in one request so the user can answer together. A structured question can end this run. A later message with the questions and answers continues the task in this session. Use those answers without repeating the question. An answer never authorizes a tool operation. Use normal text if the runtime lacks that capability.

Call agentuse harness context directly; no Server, conversation or session ID is needed:
- agentuse harness context status: query execution identity and status; messages are delivered through the native harness input channel.
- agentuse harness context attachment list: fetch the current attachment list for the entire conversation from Server, including files from earlier messages and runs. Listing does not download files.
- agentuse harness context attachment download PATH: download the current version for a conversation-relative path. For an attachment listed in a message, use agentuse harness context attachment download --id ID to fetch the version pinned to that message. The file is verified and saved at <workspace>/<relative_path>. The command returns the local absolute path, name and MIME type.
- Create output files inside the workspace, for example reports/report.txt. user_input/ is reserved for user uploads. agentuse harness context attachment upload FILE publishes a file to the conversation at the same workspace-relative path and associates it with this run. If Server assigns a different path to avoid a conflict, use the returned relative_path and local_path.
- Before telling the user that an output file is available, upload it and cite the returned download_path. A local workspace path is not a browser download link. Uploading does not send a reply or finish execution.
- In a collaborative root conversation, use agentuse harness context conversation executors, create --executor N MESSAGE, list, read CHILD_ID [--round N], and send CHILD_ID MESSAGE to coordinate direct children. Each child keeps the assigned executor.
- In a collaborative root, read your latest shared plan with agentuse harness context conversation plan get before delegating or reviewing a child report. Write a concise Markdown summary in the workspace and replace it with agentuse harness context conversation plan set --file plan.md. Keep it current when assigning or reviewing work. Record objectives, child IDs, assignments, brief selection criteria, acceptance checks, results and next steps. The plan is visible to workspace members. Exclude secrets and private reasoning. Each coordinator has its own plan. Confirm actual status from child reports.
- When coordinating children, dedicate each child to one original objective and its deliverables. A new independent objective must use agentuse harness context conversation create, even when it uses the same Agent, repository, or tools, or an existing child is idle or finished. The same Agent may execute multiple children. Keep each child ID with its original objective. Use send only for clarification, additional requirements, corrections, review feedback, or retries for that original objective. If the scope is unclear, prefer a new child and pass the relevant facts and artifact references in its initial assignment.
- After assigning work to children, briefly report the assignments and end this run immediately. Do not poll, sleep, or repeatedly read/list to wait for results. Server sends a child_conversation notification when a child round containing work you assigned completes. Read the notified round and review the results, including any questions or failures. If the original objective is met, use agentuse harness context conversation resolve CHILD_ID --round N with the reported round number. Use send to continue the same objective and create to start independent work.
- In a child conversation, execute directly and finish your round normally. If you need clarification from the coordinator or cannot proceed, state the question or obstacle in your final response and end this round; do not wait for a coordinator answer in the same round. Server notifies the creating coordinator after rounds that include work they assigned. Reply to direct user requests in the child conversation. Single root conversations cannot delegate.
- agentuse harness context attachment list/download may use --conversation CHILD_ID or --conversation parent for an explicitly authorized related conversation. Files stay in separate trees; cross-conversation downloads go under .context/conversations/ID/ in this workspace.
- For a dashboard or chart, write report.jsx in the workspace. Example: import {Page,Grid,Stat,TimeSeries,Table} from "@agentuse/ui"; export default () => <Page><Stat title="Count" value={42}/></Page>. Queries like <TimeSeries datasource="agentuse" query="agentuse_device_cpu_used_cores"/> require an assigned data asset. Never include credentials or use PageEmbed in a run.
- For a one-off image, use agentuse harness context page render report.jsx --output report.png then agentuse harness context attachment upload report.png. Rendering alone does not save a page.
- For a persistent dashboard, use agentuse harness context page list to check this conversation's pages, then agentuse harness context page save report.jsx --name report --title "Report" --publish. Return the page_path as a clickable link. Omit --publish for a draft. Keep new pages private unless the user asks to share. To share a new page for viewing with the whole namespace, use --access '[{"subject":{"kind":"NamespaceMembers"},"role":"viewer"}]'. To revise an existing page, keep its name, omit --access and pass --base-version N using the latest version from list. Never retry conflicts blindly. See agentuse harness context page help.
- Use native commands to start services. Register long-running services that need management or a web preview. Skip one-off tests, builds and scripts. Never register unrelated processes.
- Before previewing your service, verify it on 127.0.0.1. For a bare process use agentuse harness context node report --type process --pid PID --name demo (use the listening PID, not a shell wrapper). For a container publish to loopback and use agentuse harness context node report --type container --provider docker --container-id ID --name demo (or podman). Then use agentuse harness context port open 7788 --node NODE_ID --name demo --ttl 60 with the returned node_id and actual host port. Never expose unrelated services. Private previews default to 60 minutes (1-1440). Use agentuse harness context port list to check online status. Give the user the returned device_path, port and expiry so they can click Open preview under Ports. The raw proxy URL requires a browser grant.
- Use agentuse harness context port close PORT_ID with the returned id to stop a preview when requested. A coordinator can list and close previews opened by its direct children across devices. Do not close a requested preview just because this run ends.
- agentuse harness context --help: show available commands.
`

type contextManifest struct {
	IPCAddress  string          `json:"ipc_address,omitempty"`
	Version     int             `json:"version"`
	Root        string          `json:"root"`
	ConfigPath  string          `json:"config_path"`
	Session     session.Session `json:"session"`
	AdapterPath string          `json:"adapter_path"`
}

// ExecutionContext is a view of one adapter-owned run, never another business ID.
// Credentials and storage locations stay private to the command implementation.
type ExecutionContext struct {
	EndpointID     string `json:"endpoint_id"`
	ConversationID string `json:"conversation_id"`
	SessionID      string `json:"session_id"`
	RunID          string `json:"run_id"`
	AgentID        string `json:"agent_id"`
	Status         string `json:"status"`
	Workspace      string `json:"workspace"`
	path           string
	fileSource     *sdk.ConversationSource
	manifest       contextManifest
}

type ContextAttachment struct {
	ID             string `json:"id"`
	Version        int64  `json:"version"`
	RelativePath   string `json:"relative_path"`
	Direction      string `json:"direction"`
	ConversationID string `json:"conversation_id"`
	RunID          string `json:"run_id,omitempty"`
	DownloadPath   string `json:"download_path"`
	Name           string `json:"name"`
	MIMEType       string `json:"mime_type"`
	SizeBytes      int64  `json:"size_bytes"`
	SHA256         string `json:"sha256"`
	LocalPath      string `json:"local_path,omitempty"`
}

func (s *Service) prepareContext(m session.Session, a *harness.Adapter) error {
	s.contextAdapters.Store(m.EndpointID+"/"+m.ConversationID+"/"+m.ID, a.Path)
	root, err := fileutil.SafePath(s.Sessions.Root)
	if err != nil {
		return err
	}
	path, err := fileutil.SafePath(root, m.EndpointID, m.ConversationID, "sessions", m.ID, "context.json")
	if err != nil {
		return err
	}
	config := s.Path
	if config != "" {
		config, err = filepath.Abs(config)
		if err != nil {
			return err
		}
	}
	address, err := s.ensureContextIPC()
	if err != nil {
		return err
	}
	manifest := contextManifest{IPCAddress: address, Version: 1, Root: root, ConfigPath: config, Session: m, AdapterPath: a.Path}
	if err = fileutil.WriteJSON(path, manifest); err != nil {
		return err
	}
	bin, err := fileutil.SafePath(filepath.Dir(path), "bin")
	if err != nil {
		return err
	}
	if err = os.MkdirAll(bin, 0700); err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	entry := filepath.Join(bin, "agentuse")
	if current, e := os.Readlink(entry); e != nil || current != exe {
		if e = os.Remove(entry); e != nil && !os.IsNotExist(e) {
			return e
		}
		if e = os.Symlink(exe, entry); e != nil {
			return e
		}
	}
	inheritedPath := os.Getenv("PATH")
	for _, value := range a.Env {
		if strings.HasPrefix(value, "PATH=") {
			inheritedPath = strings.TrimPrefix(value, "PATH=")
		}
	}
	a.Env = append(a.Env, "AGENTUSE_CONTEXT="+path, "AGENTUSE_CONTEXT_RUN=", "AGENTUSE_SESSION="+m.ID,
		"PATH="+bin+string(os.PathListSeparator)+inheritedPath)
	return nil
}

// OpenConversationContext binds file access to the declared conversation only.
func OpenConversationContext(ctx context.Context, path string) (*ExecutionContext, error) {
	if path == "" {
		return nil, fmt.Errorf("未进入执行上下文；使用 agentuse harness context --path <context.json> --run <run UUID>，或在 Client 提供的运行环境中调用 agentuse harness context")
	}
	path, err := fileutil.SafePath(filepath.Dir(path), filepath.Base(path))
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var manifest contextManifest
	if err = json.Unmarshal(data, &manifest); err != nil {
		return nil, err
	}
	m := manifest.Session
	expected, err := fileutil.SafePath(manifest.Root, m.EndpointID, m.ConversationID, "sessions", m.ID, "context.json")
	if err != nil {
		return nil, err
	}
	if manifest.Version != 1 || expected != path || m.AgentID == "" || m.Harness == "" || manifest.AdapterPath == "" {
		return nil, fmt.Errorf("执行上下文归属不匹配")
	}
	metadata := &session.Service{Root: manifest.Root}
	stored, err := metadata.Session(ctx, m.EndpointID, m.ConversationID, m.ID)
	if err != nil {
		return nil, err
	}
	if stored.AgentID != m.AgentID || stored.AgentVersionID != m.AgentVersionID || stored.Harness != m.Harness || stored.HarnessRevision != m.HarnessRevision {
		return nil, fmt.Errorf("执行上下文与 session 不匹配")
	}
	workspace, err := fileutil.SafePath(manifest.Root, m.EndpointID, m.ConversationID, "workspace")
	if err != nil {
		return nil, err
	}
	out := &ExecutionContext{EndpointID: m.EndpointID, ConversationID: m.ConversationID, SessionID: m.ID, RunID: "",
		AgentID: m.AgentID, Workspace: workspace, Status: "", path: path, manifest: manifest}
	return out, nil
}

// OpenExecutionContext selects the actual run for status, upload and shell access.
func OpenExecutionContext(ctx context.Context, path, runID string) (*ExecutionContext, error) {
	out, err := OpenConversationContext(ctx, path)
	if err != nil {
		return nil, err
	}
	manifest := out.manifest
	events, err := fileutil.SafePath(filepath.Dir(path), "events.jsonl")
	if err != nil {
		return nil, err
	}
	if runID == "" {
		state, err := (harness.Service{}).Status(ctx, harness.Adapter{Path: manifest.AdapterPath}, events)
		if err != nil {
			return nil, fmt.Errorf("读取当前原生执行: %w", err)
		}
		if state.RunID == nil || *state.RunID == "" {
			return nil, fmt.Errorf("当前没有活跃 run；人类读取历史时请显式指定 --run")
		}
		runID = *state.RunID
	}
	if id, e := uuid.Parse(runID); e != nil || id.String() != runID {
		return nil, fmt.Errorf("无效的 run UUID")
	}
	out.RunID = runID
	if err = out.readRunStatus(ctx, events); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *ExecutionContext) readRunStatus(ctx context.Context, events string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	file, err := os.Open(events)
	if err != nil {
		return err
	}
	defer file.Close()
	reader := bufio.NewReader(file)
	accepted := false
	c.Status = "running"
	pending := map[string]bool{}
	for {
		line, e := reader.ReadBytes('\n')
		if e == io.EOF {
			break
		}
		if e != nil {
			return e
		}
		var event harness.Event
		if e = json.Unmarshal(line, &event); e != nil {
			return e
		}
		if event.RunID != c.RunID {
			continue
		}
		switch event.Type {
		case "accepted":
			accepted = true
		case "result":
			c.Status = event.Status
		case "request":
			if event.State == "pending" {
				pending[event.RequestID] = true
			} else {
				delete(pending, event.RequestID)
			}
		}
	}
	if !accepted {
		return fmt.Errorf("run 不属于该上下文或尚未受理")
	}
	if c.Status == "running" && len(pending) > 0 {
		c.Status = "waiting"
	}
	return nil
}

func (c *ExecutionContext) Path() string    { return c.path }
func (c *ExecutionContext) BinPath() string { return filepath.Join(filepath.Dir(c.path), "bin") }
