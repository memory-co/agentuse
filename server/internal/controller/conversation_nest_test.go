package controller

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	rt "github.com/memory-co/agentuse/internal/noderuntime"
	"github.com/memory-co/agentuse/internal/protocol"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database/models"
	deviceproxy "github.com/memory-co/agentuse/server/internal/proxy"
	clientservice "github.com/memory-co/agentuse/server/internal/service/client"
)

type reportedRuntime struct{ start string }

func (d *reportedRuntime) ExecuteNode(_ context.Context, _ string, c rt.Command) (rt.Report, error) {
	if c.Action != "inspect" || c.Spec.PID != 88 || (c.InspectPort != 0 && c.InspectPort != 7788) {
		return rt.Report{Phase: "Stopped"}, nil
	}
	return rt.Report{Phase: "Running", StartedAt: d.start, Command: "web"}, nil
}

func TestNestedConversationAPISourceScopesAndIndependentFiles(t *testing.T) {
	e := newEnv(t, Config{FilesDir: t.TempDir()})
	ctx := context.Background()
	u, token := e.user("nested-owner", sdk.RoleUser)
	human := sdk.New(e.ts.URL, token)
	device := func(name string) (sdk.Device, *sdk.Client) {
		d, err := e.st.ClientService.CreateDevice(ctx, u.ID, name)
		if err != nil {
			t.Fatal(err)
		}
		d, err = enrollDevice(t, e.st, d.SetupToken, "")
		key := "dk_retired"
		if err != nil {
			t.Fatal(err)
		}
		if _, err = e.st.ClientService.DeviceConnected(ctx, d, []clientservice.ReportedHarness{{Name: "codex"}}); err != nil {
			t.Fatal(err)
		}
		return d, sdk.New(e.ts.URL, key)
	}
	d, parentClient := device("coordinator")
	other, childClient := device("executor")
	a, err := human.CreateAgent(ctx, "", sdk.CreateAgentRequest{AgentConfig: sdk.AgentConfig{Name: "Coordinator", Manager: sdk.AgentRuntime{DeviceID: d.ID, Harness: "codex", Model: "manager-model"}, Executors: []sdk.AgentRuntime{{DeviceID: other.ID, Harness: "codex", Model: "executor-model"}, {DeviceID: d.ID, Harness: "codex"}}}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = human.CreateAgent(ctx, "", sdk.CreateAgentRequest{AgentConfig: sdk.AgentConfig{Name: "Executor", Manager: sdk.AgentRuntime{DeviceID: other.ID, Harness: "codex"}, Executors: []sdk.AgentRuntime{{DeviceID: other.ID, Harness: "codex"}}}})
	if err != nil {
		t.Fatal(err)
	}
	parent, err := human.CreateConversation(ctx, "", sdk.CreateConversationRequest{Mode: "collaborative", Prompt: "coordinate", ToAgentIDs: []string{a.ID}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = parentClient.CreateConversation(ctx, "", sdk.CreateConversationRequest{ParentConversationID: parent.Conversation.ID}); !sdk.IsStatus(err, 401) {
		t.Fatal("unreported source allowed", err)
	}
	accept := func(d sdk.Device, c *sdk.Client, session, model string) {
		input, err := e.st.RunService.DispatchMessage(ctx, d)
		if err != nil {
			t.Fatal(err)
		}
		if input.AgentID != a.ID || input.Harness != "codex" || input.Model != model {
			t.Fatal("wrong runtime for "+session, input)
		}
		run := uuid.NewString()
		event, _ := json.Marshal(map[string]any{"type": "accepted", "run_id": run, "input_id": "initial", "text": input.Content})
		if err = e.st.ConversationService.ReportClientEvent(ctx, d.ID, protocol.ClientEvent{AccessToken: input.Access.Token, ConversationID: input.ConversationID, MessageID: input.MessageID, AgentID: input.AgentID, AgentVersionID: input.AgentVersionID, Revision: "test", SessionID: session, Seq: 1, Event: event}); err != nil {
			t.Fatal(err)
		}
		c.Token = input.Access.Token
		c.Source = &sdk.ConversationSource{ConversationID: input.ConversationID, AgentID: input.AgentID, SessionID: session, RunID: run}
	}
	accept(d, parentClient, "parent-session", "manager-model")
	executors, err := parentClient.ListConversationExecutors(ctx, parent.Conversation.ID)
	if err != nil || len(executors) != 2 || !executors[0].Available || executors[0].Model != "executor-model" {
		t.Fatal("manager executor pool", executors, err)
	}
	if _, err := parentClient.CreateConversation(ctx, "", sdk.CreateConversationRequest{ParentConversationID: parent.Conversation.ID, Executor: 3, Prompt: "invalid"}); !sdk.IsStatus(err, 400) {
		t.Fatal("invalid executor was accepted", err)
	}
	child, err := parentClient.CreateConversation(ctx, "", sdk.CreateConversationRequest{Mode: "single", ParentConversationID: parent.Conversation.ID, Prompt: "implement", Executor: 1})
	if err != nil {
		t.Fatal(err)
	}
	if child.Conversation.ParentAgentID != a.ID || child.Message.AuthorAgentID != a.ID || len(child.Message.ToAgentIDs) != 1 || child.Message.ToAgentIDs[0] != a.ID {
		t.Fatal(child)
	}
	accept(other, childClient, "child-session", "executor-model")
	t.Run("cross-device port lifecycle", func(t *testing.T) {
		proxy, err := deviceproxy.New(t.Context(), deviceproxy.Config{WindowMiB: 4, MaxStreams: 16}, e.st, nil)
		if err != nil {
			t.Fatal(err)
		}
		e.srv.cfg.Proxy = proxy
		defer func() { e.srv.cfg.Proxy = nil }()
		pid, cid := parent.Conversation.ID, child.Conversation.ID
		driver := &reportedRuntime{start: "first"}
		e.st.NodeService.Driver = driver
		report := sdk.ReportRunNodeRequest{Type: "process", PID: 88, Name: "web"}
		if _, err := human.ReportRunNode(ctx, cid, report); !sdk.IsStatus(err, 403) {
			t.Fatal("human reported node", err)
		}
		if _, err := childClient.ReportRunNode(ctx, pid, report); !sdk.IsStatus(err, 403) {
			t.Fatal("spoofed node parent", err)
		}
		n, err := childClient.ReportRunNode(ctx, cid, report)
		if err != nil || n.NodeID != other.SN+"-pid-88" || n.ParentNodeID != other.SN {
			t.Fatal(n, other.SN, err)
		}
		if again, err := childClient.ReportRunNode(ctx, cid, report); err != nil || again != n {
			t.Fatal(again, err)
		}
		req := sdk.OpenRunPortRequest{Port: 7788, Name: "demo", NodeID: n.NodeID}
		if _, err := parentClient.OpenRunPort(ctx, pid, req); err == nil {
			t.Fatal("cross-host workload used")
		}
		if _, err := childClient.OpenRunPort(ctx, cid, sdk.OpenRunPortRequest{Port: 7788}); err == nil {
			t.Fatal("missing workload")
		}
		if _, err := childClient.OpenRunPort(ctx, cid, sdk.OpenRunPortRequest{Port: 7789, NodeID: n.NodeID}); err == nil {
			t.Fatal("unrelated listener")
		}
		if _, err := human.OpenRunPort(ctx, cid, req); !sdk.IsStatus(err, 403) {
			t.Fatal("human used AI API", err)
		}
		if _, err := childClient.OpenRunPort(ctx, pid, req); !sdk.IsStatus(err, 403) {
			t.Fatal("spoofed parent", err)
		}
		if _, err := childClient.CreateDevicePort(ctx, other.ID, sdk.DevicePortRequest{Port: 7788}); err == nil {
			t.Fatal("AI used human API")
		}
		zero := 0
		if _, err := childClient.OpenRunPort(ctx, cid, sdk.OpenRunPortRequest{Port: 7788, NodeID: n.NodeID, TTLMinutes: &zero}); err == nil {
			t.Fatal("permanent AI port")
		}
		p, err := childClient.OpenRunPort(ctx, cid, req)
		if err != nil || p.NodeID != n.NodeID || p.ParentConversationID != pid || p.ConversationID != cid || p.DeviceID != other.ID || p.TTLMinutes != 60 || p.Shared {
			t.Fatal(p, err)
		}
		if _, err := childClient.OpenRunPort(ctx, cid, req); err != nil {
			t.Fatal(err)
		}
		ports, err := parentClient.ListRunPorts(ctx, pid)
		if err != nil || len(ports) != 1 || ports[0].ID != p.ID {
			t.Fatal(ports, err)
		}
		if _, err := parentClient.CloseRunPort(ctx, pid, p.ID); err != nil {
			t.Fatal(err)
		}
		events, err := human.DevicePortHistory(ctx, other.ID)
		if err != nil || len(events) != 3 {
			t.Fatal(events, err)
		}
		for i, action := range []string{"close", "renew", "open"} {
			actor, run, dev := cid, childClient.Source.RunID, other.ID
			if i == 0 {
				actor, run, dev = pid, parentClient.Source.RunID, d.ID
			}
			ev := events[i]
			var op models.Operation
			if err := e.st.DB.Take(&op, "id=?", ev.ID).Error; err != nil || op.ResourceType != "node_port" || op.ActorType != "agent" || op.ActorID != a.ID || op.RunID != run || op.CoordinatorConversationID != pid || op.Status != "succeeded" || op.FinishedAt == nil {
				t.Fatal("port operation", op, err)
			}
			if (i == 0 && op.ExecutorConversationID != "") || (i > 0 && op.ExecutorConversationID != cid) {
				t.Fatal("operator roles", op)
			}
			if ev.NodeID != n.NodeID || ev.Action != action || ev.ActorType != "ai" || ev.ActorConversationID != actor || ev.RunID != run || ev.ActorDeviceID != dev || ev.ConversationID != cid || ev.ParentConversationID != pid || ev.DeviceID != other.ID || ev.AgentID != a.ID || ev.UserID != u.ID {
				t.Fatal(ev)
			}
		}
		// Expiry releases the temporary mapping even without a live tunnel.
		temporary, err := childClient.OpenRunPort(ctx, cid, req)
		if err != nil {
			t.Fatal(err)
		}
		ds := e.st.IngressService
		clock := ds.Now
		ds.Now = func() time.Time { return time.Unix(temporary.ExpiresAt, 0) }
		err = ds.ExpirePorts(ctx)
		ds.Now = clock
		if err != nil {
			t.Fatal(err)
		}
		events, err = human.DevicePortHistory(ctx, other.ID)
		if err != nil || len(events) != 5 || events[0].Action != "expire" || events[0].ActorType != "system" || events[0].ConversationID != cid || events[0].ParentConversationID != pid {
			t.Fatal(events, err)
		}
		p, err = childClient.OpenRunPort(ctx, cid, req)
		if err != nil {
			t.Fatal(err)
		}
		driver.start = "reused"
		if ds.VerifyListener(ctx, other.ID, p.ID) == nil {
			t.Fatal("reused PID retained preview")
		}
		if err = e.st.NodeService.ReapReported(ctx); err != nil {
			t.Fatal(err)
		}
		if ports, err = childClient.ListRunPorts(ctx, cid); err != nil || len(ports) != 0 {
			t.Fatal(ports, err)
		}
		if _, err = childClient.ReportRunNode(ctx, cid, report); err != nil {
			t.Fatal(err)
		}
		manual, err := human.CreateDevicePort(ctx, other.ID, sdk.DevicePortRequest{Port: 7788})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := childClient.OpenRunPort(ctx, cid, req); err == nil {
			t.Fatal("AI stole human port")
		}
		if _, err := parentClient.CloseRunPort(ctx, pid, manual.ID); err == nil {
			t.Fatal("manager closed human port")
		}
	})

	renameBody := map[string]string{"title": "New child title"}
	childPath := "/api/conversations/" + child.Conversation.ID
	if code := e.code(childClient.Token, "PATCH", childPath, renameBody); code != 401 {
		t.Fatal("execution token can rename conversation", code)
	}
	if code := e.code(token, "PATCH", childPath, renameBody); code != 200 {
		t.Fatal("owner could not rename child conversation", code)
	}
	children, err := human.ListChildren(ctx, "", parent.Conversation.ID)
	if err != nil || len(children) != 1 || children[0].ID != child.Conversation.ID || children[0].Title != renameBody["title"] {
		t.Fatal("rename not reflected in children list", children, err)
	}
	for _, client := range []*sdk.Client{human, childClient} {
		if _, err = client.CreateConversation(ctx, "", sdk.CreateConversationRequest{ParentConversationID: parent.Conversation.ID}); !sdk.IsStatus(err, 403) {
			t.Fatal("source bypass", err)
		}
	}
	if _, err = childClient.CreateConversation(ctx, "", sdk.CreateConversationRequest{}); !sdk.IsStatus(err, 403) {
		t.Fatal("leaf created root", err)
	}
	if _, err = childClient.ListConversationExecutors(ctx, child.Conversation.ID); !sdk.IsStatus(err, 403) {
		t.Fatal("leaf exposed agent selection", err)
	}
	if list, err := parentClient.ListAgents(ctx, ""); err != nil || len(list) != 2 {
		t.Fatal(list, err)
	}
	if list, err := parentClient.ListChildren(ctx, "", parent.Conversation.ID); err != nil || len(list) != 1 {
		t.Fatal(list, err)
	}
	if _, err = parentClient.ListConversations(ctx, ""); !sdk.IsStatus(err, 403) {
		t.Fatal("device listed unrelated roots", err)
	}
	if _, err = childClient.GetConversation(ctx, "", parent.Conversation.ID); !sdk.IsStatus(err, 403) {
		t.Fatal("ordinary leaf parent read bypass", err)
	}
	if code := e.code(childClient.Token, "POST", "/api/conversations/"+child.Conversation.ID+"/parent/messages", map[string]any{"prompt": "removed"}); code != 404 {
		t.Fatal("manual parent endpoint remains", code)
	}
	round, err := parentClient.GetConversationRound(ctx, "", child.Conversation.ID, 1)
	if err != nil || len(round.Rounds) != 1 || round.Rounds[0].Seq != 1 || len(round.Messages) != 1 || len(round.Runs) != 1 {
		t.Fatal(round, err)
	}
	if _, err = childClient.GetConversationRound(ctx, "", parent.Conversation.ID, 1); !sdk.IsStatus(err, 403) {
		t.Fatal("round read escaped leaf scope", err)
	}
	for _, query := range []string{"round=0", "round=-1", "round=abc", "round=1&round=2", "round=", "unknown=1"} {
		if code := e.code(token, "GET", "/api/conversations/"+child.Conversation.ID+"?"+query, nil); code != 400 {
			t.Fatal(query, code)
		}
	}
	if _, err = human.GetConversationRound(ctx, "", child.Conversation.ID, 2); !sdk.IsStatus(err, 404) {
		t.Fatal("missing round", err)
	}
	if _, err = parentClient.SendMessage(ctx, "", child.Conversation.ID, sdk.MessageRequest{Prompt: "Use main", ToAgentIDs: []string{a.ID}}); err != nil {
		t.Fatal(err)
	}
	saved := *parentClient.Source
	parentClient.Source.SessionID = "forged"
	if _, err = parentClient.ListChildren(ctx, "", parent.Conversation.ID); !sdk.IsStatus(err, 403) {
		t.Fatal("forged session allowed", err)
	}
	parentClient.Source = &saved
	// Each conversation owns a separate file tree. Related reads need verified source.
	input, err := human.UploadAttachment(ctx, "", parent.Conversation.ID, "input.txt", bytes.NewBufferString("human input"))
	if err != nil {
		t.Fatal(err)
	}
	output, err := childClient.UploadAttachment(ctx, "", child.Conversation.ID, "report.txt", bytes.NewBufferString("child output"))
	if err != nil {
		t.Fatal(err)
	}
	if files, err := childClient.AllAttachments(ctx, "", parent.Conversation.ID); err != nil || len(files) != 1 || files[0].ID != input.ID {
		t.Fatal(files, err)
	}
	if files, err := parentClient.AllAttachments(ctx, "", child.Conversation.ID); err != nil || len(files) != 1 || files[0].ID != output.ID {
		t.Fatal(files, err)
	}
	body, err := parentClient.DownloadAttachment(ctx, "", child.Conversation.ID, output.ID)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(body)
	body.Close()
	if string(data) != "child output" {
		t.Fatal(string(data))
	}
	unrelated, err := human.CreateConversation(ctx, "", sdk.CreateConversationRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = parentClient.AllAttachments(ctx, "", unrelated.Conversation.ID); !sdk.IsStatus(err, 404) {
		t.Fatal("unrelated files read", err)
	}
	sibling, err := parentClient.CreateConversation(ctx, "", sdk.CreateConversationRequest{ParentConversationID: parent.Conversation.ID, Prompt: "sibling task", Executor: 1})
	if err != nil {
		t.Fatal(err)
	}
	for {
		input, e2 := e.st.RunService.DispatchMessage(ctx, other)
		if e2 != nil {
			t.Fatal(e2)
		}
		if input.ConversationID == sibling.Conversation.ID {
			break
		}
	}
	if _, err = childClient.AllAttachments(ctx, "", sibling.Conversation.ID); !sdk.IsStatus(err, 404) {
		t.Fatal("sibling files read", err)
	}
	otherExecutor, err := parentClient.CreateConversation(ctx, "", sdk.CreateConversationRequest{
		ParentConversationID: parent.Conversation.ID, Prompt: "different executor", Executor: 2,
	})
	if err != nil {
		t.Fatal(err)
	}
	p, err := e.st.RunService.DispatchMessage(ctx, d)
	if err != nil || p.ConversationID != otherExecutor.Conversation.ID || p.AgentID != a.ID || p.Model != "" {
		t.Fatal("second executor did not use its own runtime", p, err)
	}
	for _, path := range []string{"/api/works", "/api/works/example", "/api/agent-tools/work.py"} {
		if code := e.code(token, "GET", path, nil); code != 404 {
			t.Fatal("obsolete route exists", path, code)
		}
	}
	if code := e.code(token, "POST", "/api/conversations", map[string]any{"parent_conversation_id": parent.Conversation.ID, "parent_agent_id": a.ID}); code != 400 {
		t.Fatal("forged lineage field accepted", code)
	}
}

func TestCreatingCoordinatorResolvesLatestReportedChildRound(t *testing.T) {
	f := attachmentEnv(t, 4096, 16384)
	ctx := context.Background()
	human := sdk.New(f.e.ts.URL, f.token)
	peerAgent, err := human.CreateAgent(ctx, "", sdk.CreateAgentRequest{AgentConfig: sdk.AgentConfig{Name: "Peer", Manager: sdk.AgentRuntime{DeviceID: f.d.ID, Harness: "claude"}, Executors: []sdk.AgentRuntime{{DeviceID: f.d.ID, Harness: "claude"}}}})
	if err != nil {
		t.Fatal(err)
	}
	parent, err := human.CreateConversation(ctx, "", sdk.CreateConversationRequest{Mode: "collaborative", Prompt: "Coordinate", ToAgentIDs: []string{f.agent}})
	if err != nil {
		t.Fatal(err)
	}
	member, memberToken := f.e.user("child-inbox-member", sdk.RoleUser)
	parentPath := "/api/conversations/" + parent.Conversation.ID
	if code := f.e.code(f.token, "PUT", parentPath+"/members/"+member.ID, nil); code != 204 {
		t.Fatal("add parent member", code)
	}
	accept := func(message, session string) (*sdk.Client, func()) {
		t.Helper()
		input, err := f.e.st.RunService.DispatchMessage(ctx, f.d)
		if err != nil || input.MessageID != message {
			t.Fatal("unexpected dispatch", input.MessageID, err)
		}
		runID := uuid.NewString()
		report := func(seq int64, event map[string]any) {
			t.Helper()
			raw, err := json.Marshal(event)
			if err != nil {
				t.Fatal(err)
			}
			if err := f.e.st.ConversationService.ReportClientEvent(ctx, f.d.ID, protocol.ClientEvent{
				AccessToken: input.Access.Token, ConversationID: input.ConversationID, MessageID: input.MessageID,
				AgentID: input.AgentID, AgentVersionID: input.AgentVersionID, Revision: "test", SessionID: session, Seq: seq, Event: raw,
			}); err != nil {
				t.Fatal(err)
			}
		}
		report(1, map[string]any{"type": "accepted", "run_id": runID, "input_id": "one", "text": input.Content})
		client := sdk.New(f.e.ts.URL, input.Access.Token)
		client.Source = &sdk.ConversationSource{ConversationID: input.ConversationID, AgentID: input.AgentID, SessionID: session, RunID: runID}
		return client, func() {
			report(2, map[string]any{"type": "result", "run_id": runID, "input_ids": []string{"one"}, "status": "completed", "output": "Done"})
		}
	}
	coordinator, finishAssignment := accept(parent.Message.ID, "assigned")
	rootID := parent.Conversation.ID
	const plan = "## 交付计划\n\n- 验收子会话结果"
	if got, err := coordinator.GetCoordinationPlan(ctx, rootID); err != nil || got.AgentID != f.agent || got.Markdown != "" {
		t.Fatal("initial plan", got, err)
	}
	if err := human.SetCoordinationPlan(ctx, rootID, plan); !sdk.IsStatus(err, 403) {
		t.Fatal("human wrote manager plan", err)
	}
	if err := coordinator.SetCoordinationPlan(ctx, rootID, strings.Repeat("x", sdk.MaxCoordinationPlanBytes+1)); !sdk.IsStatus(err, 400) {
		t.Fatal("oversized plan", err)
	}
	if err := coordinator.SetCoordinationPlan(ctx, rootID, plan); err != nil {
		t.Fatal(err)
	}
	child, err := coordinator.CreateConversation(ctx, "", sdk.CreateConversationRequest{
		ParentConversationID: parent.Conversation.ID, Prompt: "Execute", Executor: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	id := child.Conversation.ID
	if _, err = coordinator.ResolveConversation(ctx, "", id); !sdk.IsStatus(err, 400) {
		t.Fatal("round is required for a coordinator", err)
	}
	if _, err = coordinator.ResolveChildConversation(ctx, id, 1); !sdk.IsStatus(err, 409) {
		t.Fatal("unfinished round can be resolved", err)
	}
	leaf, finishChild := accept(child.Message.ID, "child-first")
	for _, target := range []string{id, rootID} {
		if err := leaf.SetCoordinationPlan(ctx, target, "child"); !sdk.IsStatus(err, 403) {
			t.Fatal("child wrote plan", target, err)
		}
	}
	if _, err = leaf.ResolveChildConversation(ctx, id, 1); !sdk.IsStatus(err, 403) {
		t.Fatal("leaf can resolve itself with the creator's Agent ID", err)
	}
	peerInput, err := human.SendMessage(ctx, "", parent.Conversation.ID, sdk.MessageRequest{Prompt: "Review separately", ToAgentIDs: []string{peerAgent.ID}})
	if err != nil {
		t.Fatal(err)
	}
	peer, _ := accept(peerInput.Message.ID, "peer")
	if got, err := peer.GetCoordinationPlan(ctx, rootID); err != nil || got.AgentID != peerAgent.ID || got.Markdown != "" {
		t.Fatal("mixed plans", got, err)
	}
	if err := peer.SetCoordinationPlan(ctx, rootID, "Review"); err != nil {
		t.Fatal(err)
	}
	reader := sdk.New(f.e.ts.URL, memberToken)
	if plans, err := reader.ListCoordinationPlans(ctx, rootID); err != nil || len(plans) != 2 {
		t.Fatal("workspace plans", plans, err)
	}
	if err := peer.SetCoordinationPlan(ctx, rootID, ""); err != nil {
		t.Fatal(err)
	}
	if plans, err := reader.ListCoordinationPlans(ctx, rootID); err != nil || len(plans) != 1 || plans[0].AgentID != f.agent || plans[0].Markdown != plan {
		t.Fatal("clear peer plan", plans, err)
	}
	finishAssignment()
	var shared sdk.ConversationDetail
	if code := f.e.req(memberToken, "GET", parentPath, nil, &shared).StatusCode; code != 200 || len(shared.Messages) == 0 {
		t.Fatal("read shared parent", code)
	}
	if code := f.e.code(memberToken, "PUT", parentPath+"/read", sdk.ReadInboxRequest{MessageSeq: shared.Messages[len(shared.Messages)-1].Seq}); code != 204 {
		t.Fatal("read parent inbox", code)
	}
	if code := f.e.code(memberToken, "GET", "/api/conversations/"+id, nil); code != 200 {
		t.Fatal("child did not inherit parent members", code)
	}
	finishChild()
	var inbox []sdk.InboxEntry
	if r := f.e.req(memberToken, "GET", "/api/conversations/inbox", nil, &inbox); r.StatusCode != 200 || len(inbox) != 1 || inbox[0].Conversation.ID != parent.Conversation.ID || !inbox[0].Unread {
		t.Fatal("child report missing from parent's inbox", r.StatusCode, inbox)
	}
	first, err := human.GetConversationRound(ctx, "", id, 1)
	if err != nil || first.Conversation.Status != sdk.ConversationIdle || len(first.Rounds) != 1 || first.Rounds[0].ParentDelivery != "delivered" {
		t.Fatal("child should be idle when its notification is delivered", first, err)
	}
	var unreadChildren []string
	if code := f.e.req(memberToken, "GET", parentPath+"/unread-children", nil, &unreadChildren).StatusCode; code != 200 || len(unreadChildren) != 1 || unreadChildren[0] != id || inbox[0].UnreadCount != 1 {
		t.Fatal("expected one unread child result, without a duplicate parent report", code, unreadChildren, inbox)
	}
	if first.Rounds[0].EndMessageSeq == nil {
		t.Fatal("missing child result sequence")
	}
	if code := f.e.code(memberToken, "PUT", "/api/conversations/"+id+"/read", sdk.ReadInboxRequest{MessageSeq: *first.Rounds[0].EndMessageSeq}); code != 204 {
		t.Fatal("read child result", code)
	}
	if code := f.e.req(memberToken, "GET", parentPath+"/unread-children", nil, &unreadChildren).StatusCode; code != 200 || len(unreadChildren) != 0 {
		t.Fatal("child still unread", code, unreadChildren)
	}
	if r := f.e.req(memberToken, "GET", "/api/conversations/inbox", nil, &inbox); r.StatusCode != 200 || len(inbox) != 1 || inbox[0].Unread || inbox[0].UnreadCount != 0 {
		t.Fatal("read should leave a single read parent entry", r.StatusCode, inbox)
	}
	if _, err = peer.ResolveChildConversation(ctx, id, 1); !sdk.IsStatus(err, 403) {
		t.Fatal("Agent in the same parent can resolve a child it did not create", err)
	}
	if _, err = coordinator.ResolveChildConversation(ctx, id, 1); !sdk.IsStatus(err, 403) {
		t.Fatal("ended run can resolve a child", err)
	}
	reviewer, _ := accept(first.Rounds[0].ParentMessageID, "review-notice")
	if err := coordinator.SetCoordinationPlan(ctx, rootID, "stale"); !sdk.IsStatus(err, 403) {
		t.Fatal("ended run wrote plan", err)
	}
	if got, err := reviewer.GetCoordinationPlan(ctx, rootID); err != nil || got.Markdown != plan {
		t.Fatal("lost plan between runs", got, err)
	}
	if err := reviewer.SetCoordinationPlan(ctx, rootID, "Reviewed"); err != nil {
		t.Fatal(err)
	}
	executors, err := reviewer.ListConversationExecutors(ctx, parent.Conversation.ID)
	if err != nil || len(executors) != 1 || executors[0].Completed != 1 || executors[0].Failed != 0 {
		t.Fatal("manager did not see the completed executor run", executors, err)
	}
	if _, err = reviewer.ResolveChildConversation(ctx, parent.Conversation.ID, 1); !sdk.IsStatus(err, 403) {
		t.Fatal("coordinator can mark its parent resolved", err)
	}
	for range 2 {
		v, err := reviewer.ResolveChildConversation(ctx, id, 1)
		if err != nil || v.Status != sdk.ConversationResolved {
			t.Fatal("child resolution or retry failed", v, err)
		}
	}
	followUp, err := reviewer.SendMessage(ctx, "", id, sdk.MessageRequest{Prompt: "Continue original work", ToAgentIDs: []string{f.agent}})
	if err != nil || followUp.Round == nil || followUp.Round.Seq != 2 {
		t.Fatal("follow-up did not start round two", followUp, err)
	}
	_, finishFollowUp := accept(followUp.Message.ID, "child-second")
	finishFollowUp()
	if _, err = reviewer.ResolveChildConversation(ctx, id, 1); !sdk.IsStatus(err, 409) {
		t.Fatal("old report can resolve a newer finished round", err)
	}
	v, err := human.ResolveConversation(ctx, "", id)
	if err != nil || v.Status != sdk.ConversationResolved {
		t.Fatal("manual resolution failed", v, err)
	}
	v, err = human.ReopenConversation(ctx, "", id)
	if err != nil || v.Status != sdk.ConversationIdle {
		t.Fatal("manual reopening failed", v, err)
	}
}
