package controller

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/memory-co/agentuse/server/internal/controller/kube"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/memory-co/agentuse/server/internal/hub"

	"github.com/coder/websocket"
	"github.com/google/uuid"
	"github.com/memory-co/agentuse/internal/protocol"
	"github.com/memory-co/agentuse/internal/securews"
	agentuse "github.com/memory-co/agentuse/sdk/golang"
)

func TestMessageProtocolPushAcceptanceAndReplay(t *testing.T) {
	f := attachmentEnv(t, 1024, 4096)
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	transport := hub.New(f.e.st, nil)
	f.e.st.SetNotifier(transport)
	endpoint := httptest.NewServer(transport)
	defer endpoint.Close()
	url := "ws" + strings.TrimPrefix(endpoint.URL, "http") + protocol.WSPath
	// Authentication and incompatible protocols are rejected before upgrading.
	_, response, err := websocket.Dial(ctx, url, nil)
	if err == nil || response == nil || response.StatusCode != 426 {
		t.Fatal("unauthenticated upgrade accepted", response, err)
	}
	_, response, err = websocket.Dial(ctx, url, &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": []string{"Bearer " + f.key}}})
	if err == nil || response == nil || response.StatusCode != 426 {
		t.Fatal("old protocol accepted", response, err)
	}
	channel, _, err := securews.Authenticate(ctx, endpoint.URL, f.credentials)
	if err != nil {
		t.Fatal(err)
	}
	conn := channel.WS
	defer conn.CloseNow()
	send := func(m protocol.Message) {
		t.Helper()
		if e := channel.Write(ctx, m); e != nil {
			t.Fatal(e)
		}
	}
	read := func() protocol.Message {
		t.Helper()
		var m protocol.Message
		if e := channel.Read(ctx, &m); e != nil {
			t.Fatal(e)
		}
		return m
	}
	send(protocol.Message{Type: protocol.TypeHeartbeat, ID: "h:first", FreeSessions: 1, Harnesses: []protocol.Harness{{Name: "claude", Revision: "revision"}}})
	ack := read()
	if ack.Type != protocol.TypeAck || ack.ID != "h:first" || ack.Status != protocol.AckOK {
		t.Fatal(ack)
	}
	client := agentuse.New(f.e.ts.URL, f.token)
	first, e := client.SendMessage(ctx, "", f.conversation.ID, agentuse.MessageRequest{Prompt: "first", ToAgentIDs: []string{f.agent}})
	if e != nil {
		t.Fatal(e)
	}
	second, e := client.SendMessage(ctx, "", f.conversation.ID, agentuse.MessageRequest{Prompt: "second", ToAgentIDs: []string{f.agent}})
	if e != nil {
		t.Fatal(e)
	}
	delivery := read()
	if delivery.Type != protocol.TypeMessage || delivery.Delivery.MessageID != first.Message.ID || delivery.Delivery.Content != "first" || delivery.ID != delivery.Delivery.Key() {
		t.Fatal("no direct message delivery", delivery)
	}
	frame, _ := json.Marshal(delivery)
	for _, field := range []string{"prompt_id", "task_id", "\"skills\"", "\"config\"", "\"model\"", "\"prompt\":"} {
		if strings.Contains(string(frame), field) {
			t.Fatal("extra task/config abstraction", field, string(frame))
		}
	}
	// Configuration is authorized before any accepted/run exists.
	device := agentuse.New(f.e.ts.URL, delivery.Delivery.Access.Token)
	version, e := device.GetAgentVersion(ctx, "", f.agent, delivery.Delivery.AgentVersionID)
	if e != nil || version.AgentID != f.agent {
		t.Fatal(version, e)
	}
	detail, e := client.GetConversation(ctx, "", f.conversation.ID)
	if e != nil || len(detail.Runs) != 0 {
		t.Fatal("run created before acceptance", detail, e)
	}
	run := uuid.NewString()
	public, _ := json.Marshal(map[string]any{"type": "accepted", "run_id": run, "input_id": "in-1", "text": delivery.Delivery.Text()})
	accepted := protocol.EventFrame(protocol.ClientEvent{AccessToken: delivery.Delivery.Access.Token, SessionID: "native-conversation", Seq: 10, MessageID: first.Message.ID, AgentID: f.agent, Event: public})
	send(accepted)
	// The next message can be pushed once acceptance is committed, even though
	// no additional conversation capacity or claim request was sent.
	ack = read()
	if ack.ID != accepted.ID || ack.Status != protocol.AckOK {
		t.Fatal(ack)
	}
	next := read()
	if next.Type != protocol.TypeMessage || next.Delivery.MessageID != second.Message.ID {
		t.Fatal(next)
	}
	// Replaying the same source under another conversation message must fail.
	conflict := accepted
	copyEvent := *accepted.ClientEvent
	copyEvent.MessageID = second.Message.ID
	conflict.ClientEvent = &copyEvent
	send(conflict)
	ack = read()
	if ack.ID != accepted.ID || ack.Status != protocol.AckError {
		t.Fatal("source rebound", ack)
	}
	send(accepted)
	ack = read()
	if ack.ID != accepted.ID || ack.Status != protocol.AckOK {
		t.Fatal("valid replay rejected", ack)
	}
	result, _ := json.Marshal(map[string]any{"type": "result", "run_id": run, "status": "completed", "input_ids": []string{"in-1"}, "output": "done"})
	done := protocol.EventFrame(protocol.ClientEvent{SessionID: "native-conversation", Seq: 20, Event: result})
	for i := 0; i < 2; i++ {
		send(done)
		ack = read()
		if ack.ID != done.ID || ack.Status != protocol.AckOK {
			t.Fatal(ack)
		}
	}
	send(protocol.Message{Type: protocol.TypeAck, ID: next.ID, Status: protocol.AckUnknown, Error: "send may have been accepted"})
	third, e := client.SendMessage(ctx, "", f.conversation.ID, agentuse.MessageRequest{Prompt: "third", ToAgentIDs: []string{f.agent}})
	if e != nil {
		t.Fatal(e)
	}
	detail, e = client.GetConversation(ctx, "", f.conversation.ID)
	if e != nil {
		t.Fatal(e)
	}
	if len(detail.Runs) != 1 || detail.Runs[0].ID != run || len(detail.Messages) != 4 {
		t.Fatal("replay duplicated execution or reply", detail)
	}
	for _, target := range detail.RunInputs {
		if target.MessageID == third.Message.ID {
			t.Fatal("unknown input did not block later send", target)
		}
	}
}

func TestDeviceNetworkHeartbeat(t *testing.T) {
	f := attachmentEnv(t, 1024, 4096)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	transport := hub.New(f.e.st, nil)
	f.e.st.SetNotifier(transport)
	endpoint := httptest.NewServer(transport)
	defer endpoint.Close()
	channel, _, err := securews.Authenticate(ctx, endpoint.URL, f.credentials)
	if err != nil {
		t.Fatal(err)
	}
	defer channel.WS.CloseNow()
	client := agentuse.New(f.e.ts.URL, f.token)

	var metrics *agentuse.DeviceMetrics
	var usage *agentuse.HarnessUsage
	var updates map[string]agentuse.HarnessUsage
	sn := "SN-first"
	wantSN := sn
	containerized := false
	report := func(id, hostname string, ips []string, v4, v6 string) {
		t.Helper()
		msg := protocol.Message{Type: protocol.TypeHeartbeat, ID: id, Metrics: metrics, UsageUpdates: updates, SN: sn, Containerized: containerized, Hostname: hostname, LocalIP: ips, PublicIPv4: v4, PublicIPv6: v6, Harnesses: []protocol.Harness{{Name: "claude"}}}
		if err := channel.Write(ctx, msg); err != nil {
			t.Fatal(err)
		}
		var ack protocol.Message
		if err := channel.Read(ctx, &ack); err != nil || ack.ID != id || ack.Status != protocol.AckOK {
			t.Fatal("heartbeat", id, err, ack.Status)
		}
		list, err := client.ListDevices(ctx, "")
		if err != nil || len(list) != 1 {
			t.Fatal("device list", len(list), err)
		}
		var detail agentuse.Device
		if code := f.e.req(f.token, "GET", "/api/workspaces/default/devices/"+f.d.ID, nil, &detail).StatusCode; code != http.StatusOK {
			t.Fatal("device detail", code)
		}
		var obj kube.Object
		if code := f.e.req(f.token, "GET", kube.Prefix+"/namespaces/default/devices/"+kube.DeviceName(f.d.ID), nil, &obj).StatusCode; code != 200 || obj.Status["sn"] != wantSN {
			t.Fatal("serial missing from device resource", code)
		}
		if (obj.Status["metrics"] != nil) != (metrics != nil) {
			t.Fatal("incorrect device resource metrics", obj.Status)
		}
		for _, device := range []agentuse.Device{list[0], detail} {
			if len(device.Harnesses) != 1 || !reflect.DeepEqual(device.Harnesses[0].Usage, usage) || (device.Harnesses[0].UsageUpdatedAt != 0) != (usage != nil) {
				t.Fatalf("%s: unexpected quota report %+v", id, device.Harnesses)
			}
			if !reflect.DeepEqual(device.Metrics, metrics) {
				t.Fatalf("metrics %s: got %+v want %+v", id, device.Metrics, metrics)
			}
			if device.Name != "laptop" || device.SN != wantSN || device.Hostname != hostname || device.LocalIP == nil || !slices.Equal(device.LocalIP, ips) ||
				device.PublicIPv4 != v4 || device.PublicIPv6 != v6 {
				t.Fatalf("%s got name %q hostname %q local %v IPv4 %q IPv6 %q", id, device.Name, device.Hostname, device.LocalIP, device.PublicIPv4, device.PublicIPv6)
			}
		}
	}
	ips := []string{"10.1.2.3", "fd00::4"}
	metrics = &agentuse.DeviceMetrics{SampledAt: time.Now().Unix(), Load: &agentuse.DeviceLoad{One: 1.2, Five: 2.1, Fifteen: 1.5}, CPU: &agentuse.DeviceCPU{UsedCores: 1.25, TotalCores: 4}, Memory: &agentuse.DeviceBytes{Used: 1 << 30, Total: 8 << 30}, Disk: &agentuse.DeviceBytes{Used: 10 << 30, Total: 100 << 30}}
	report("h:first", "build-02", ips, "", "")
	// Same serial, addresses and harnesses exercise the regular heartbeat write.
	metrics.CPU.UsedCores = 2.75
	metrics.SampledAt++
	report("h:cpu", "build-02", ips, "", "")
	// A quota-only heartbeat must persist even with no catalog or network change.
	remaining := 0.0
	usage = &agentuse.HarnessUsage{Limits: []agentuse.HarnessLimit{{Name: "burst", RemainingPercent: &remaining}}}
	updates = map[string]agentuse.HarnessUsage{"claude": *usage}
	report("h:quota", "build-02", ips, "", "")
	updates = nil
	metrics = nil
	report("h:legacy", "build-02", ips, "", "")
	report("h:ipv4", "build-02", ips, "203.0.113.23", "")
	report("h:both", "build-02", ips, "203.0.113.23", "2001:db8::3")
	report("h:unchanged", "build-02", ips, "203.0.113.23", "2001:db8::3")
	report("h:ipv6", "build-02", ips, "", "2001:db8::3")
	sn = ""
	report("h:empty", "", nil, "", "")
	sn = "To be filled by O.E.M."
	report("h:placeholder", "", nil, "", "")
	metrics = &agentuse.DeviceMetrics{SampledAt: time.Now().Unix(), CPU: &agentuse.DeviceCPU{TotalCores: 4}}
	sn = "container:dev_other"
	report("h:reserved", "", nil, "", "")
	containerized = true
	wantSN = "container:" + f.d.ID
	report("h:container", "", nil, "", "")
	sn = "shared-host"
	report("h:host-ignored", "", nil, "", "")
	containerized = false
	sn = "SN-updated"
	wantSN = sn
	report("h:updated", "build-03", ips, "203.0.113.42", "2001:db8::4")
	f.e.st.MetricService.Close() // drain the asynchronous writer
	history, err := f.e.st.MetricService.Query(ctx, []string{f.d.ID}, "max_over_time(agentuse_device_cpu_used_cores[1m])", time.Now().Add(2*time.Second))
	if err != nil || !strings.Contains(string(history.Value), `,"2.75"]`) {
		t.Fatal("heartbeat history missing", err, string(history.Value))
	}
	reset, err := client.ResetDevice(ctx, "", f.d.ID)
	if err != nil || reset.Metrics != nil || reset.SN != "" || reset.Hostname != "" || reset.PublicIPv4 != "" || reset.PublicIPv6 != "" || reset.LocalIP == nil || len(reset.LocalIP) != 0 {
		t.Fatal("reset must clear network details", err)
	}
}

func TestHarnessSelectionOnConnectAndExplicitSyncOnly(t *testing.T) {
	f := attachmentEnv(t, 1024, 4096)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	for _, row := range []any{
		&models.Harness{ID: "custom", Namespace: "default", Name: "team", SelectedVersionID: "v1"},
		&models.HarnessVersion{ID: "v1", HarnessID: "custom", Version: "1.0.0", Manifest: "{}"},
		&models.Harness{ID: "other", Namespace: "elsewhere", Name: "private", SelectedVersionID: "v2"},
		&models.HarnessVersion{ID: "v2", HarnessID: "other", Version: "2.0.0", Manifest: "{}"},
	} {
		if err := f.e.st.DB.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	transport := hub.New(f.e.st, nil)
	endpoint := httptest.NewServer(transport)
	defer endpoint.Close()
	channel, _, err := securews.Authenticate(ctx, endpoint.URL, f.credentials)
	if err != nil {
		t.Fatal(err)
	}
	defer channel.WS.CloseNow()
	beat := func(wantSelection bool) {
		t.Helper()
		m := protocol.Message{Type: protocol.TypeHeartbeat, ID: "h:" + uuid.NewString(), ManagedHarnesses: true}
		if err := channel.Write(ctx, m); err != nil {
			t.Fatal(err)
		}
		var ack protocol.Message
		if err := channel.Read(ctx, &ack); err != nil || ack.ID != m.ID || ack.Status != protocol.AckOK {
			t.Fatal(err, ack)
		}
		packages := ack.HarnessPackages
		if wantSelection {
			if len(packages) != 1 || packages[0].VersionID != "v1" {
				t.Fatal("wrong workspace selection", packages)
			}
		} else if len(packages) != 0 {
			t.Fatal("unexpected catalog on ordinary heartbeat", packages)
		}
	}
	beat(true)
	beat(false)
	transport.NotifyHarnessSelection("elsewhere")
	beat(false)
	transport.NotifyHarnessSelection("default")
	transport.NotifyHarnessSelection("default")
	beat(true)
	beat(false)
}
