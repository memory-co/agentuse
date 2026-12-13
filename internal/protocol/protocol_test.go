package protocol

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func TestExecutionMessagesPreservePublicEventsAndOpaqueAnswers(t *testing.T) {
	event := json.RawMessage(`{"type":"result","run_id":"550e8400-e29b-41d4-a716-446655440000","input_ids":["input"],"status":"completed","output":"中文","usage":{"input_tokens":7}}`)
	messages := []Message{
		DeliveryFrame(ConversationMessage{ConversationID: "conversation", MessageID: "message", AgentID: "agent", AgentVersionID: "version", Content: "input", Attachments: nil}),
		EventFrame(ClientEvent{SessionID: "client-session", Seq: 99, Event: event}),
		{Type: TypeAnswer, ID: "a:control", Control: &SessionControl{SessionID: "s1", RunID: "r1", RequestID: "request", Answer: json.RawMessage(`{"q":["one","two"]}`)}},
	}
	for _, message := range messages {
		data, err := json.Marshal(message)
		if err != nil {
			t.Fatal(err)
		}
		for _, foreign := range []string{"attempt_id", "lease_until", "argv", "approvalPolicy", "sandbox", "prompt_id", "task_id", "client_event", "ack_seq", "\"seq\""} {
			if strings.Contains(string(data), foreign) {
				t.Fatal("legacy/native detail leaked", foreign)
			}
		}
		var roundtrip Message
		if err = json.Unmarshal(data, &roundtrip); err != nil {
			t.Fatal(err)
		}
		if roundtrip.Type != message.Type || roundtrip.ID != message.ID {
			t.Fatal(roundtrip)
		}
	}
	raw, _ := json.Marshal(messages[1])
	var decoded Message
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if string(decoded.ClientEvent.Event) != string(event) {
		t.Fatal("public event was translated")
	}
	if decoded.ClientEvent.Seq != 99 {
		t.Fatal("event identity lost")
	}
}
func TestRejectLegacyAndConflictingMessageIdentities(t *testing.T) {
	for _, raw := range []string{`{"type":"hello","id":"old"}`, `{"type":"message","id":"m:other:a","conversation_id":"c","message_id":"m","agent_id":"a","agent_version_id":"v","content":"hello"}`, `{"type":"event","id":"e:s:0","session_id":"s","event":{}}`, `{"type":"event","id":"e:other:2","session_id":"s","event":{}}`} {
		var m Message
		if json.Unmarshal([]byte(raw), &m) == nil {
			t.Fatal("invalid frame accepted", raw)
		}
	}
}

func TestHeartbeatRejectsInvalidNetworkData(t *testing.T) {
	for _, m := range []Message{
		{Hostname: "my\nhost"}, {Hostname: strings.Repeat("x", 256)},
		{LocalIP: []string{"127.0.0.1"}}, {LocalIP: []string{"not an address"}},
		{LocalIP: []string{"fe80::1%en0"}}, {LocalIP: make([]string, MaxLocalIPs+1)},
		{PublicIPv4: "localhost"}, {PublicIPv4: "10.0.0.1"}, {PublicIPv4: "100.64.1.1"},
		{PublicIPv6: "fc00::1"}, {PublicIPv6: "::ffff:192.168.1.1"}, {PublicIPv6: "2001:db8::1%eth0"},
		{PublicIPv4: "2001:db8::1"}, {PublicIPv6: "203.0.113.2"}, {PublicIPv6: "::ffff:203.0.113.1"},
	} {
		m.ID, m.Type = "h:1", TypeHeartbeat
		raw, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		var got Message
		if json.Unmarshal(raw, &got) == nil {
			t.Errorf("accepted invalid heartbeat %s", raw)
		}
	}
}

func TestDevicePortsSnapshot(t *testing.T) {
	for _, ports := range []string{`[0]`, `[-1]`, `[65536]`, `[80,80]`, `["localhost:80"]`, `[{"host":"somewhere","port":8080}]`} {
		var m Message
		if err := json.Unmarshal([]byte(`{"type":"device_ports","id":"p:1","ports":`+ports+`}`), &m); err == nil {
			t.Fatalf("accepted %s", ports)
		}
	}
	for _, ports := range [][]uint16{nil, {1, 443, 65535}} {
		raw, err := json.Marshal(Message{Type: TypeDevicePorts, ID: "p:1", Ports: ports})
		if err != nil {
			t.Fatal(err)
		}
		var decoded Message
		if err := json.Unmarshal(raw, &decoded); err != nil || !slices.Equal(ports, decoded.Ports) {
			t.Fatal("invalid port snapshot", err)
		}
	}
}

func TestInventorySerial(t *testing.T) {
	for _, raw := range []string{"", "unknown", "To Be Filled By O.E.M.", "System Serial Number", "0000000", "a\nb", "Default string"} {
		if got := SerialNumber(raw); got != "" {
			t.Errorf("placeholder %q passed through", got)
		}
	}
	if SerialNumber("  SN-1234\n") != "SN-1234" {
		t.Fatal("missing serial")
	}
}

func TestDeviceHeartbeatMetrics(t *testing.T) {
	for _, raw := range []string{
		`{"sampled_at":-1}`, `{"sampled_at":1,"load":{"one":-1}}`,
		`{"sampled_at":1,"cpu":{"total_cores":0}}`, `{"sampled_at":1,"cpu":{"used_cores":5,"total_cores":4}}`,
		`{"sampled_at":1,"memory":{"total":10,"used":11}}`, `{"sampled_at":1,"disk":{"used":1,"total":0}}`,
	} {
		var m Message
		if json.Unmarshal([]byte(`{"type":"heartbeat","id":"h:1","metrics":`+raw+"}"), &m) == nil {
			t.Fatal("accepted invalid metrics", raw)
		}
	}
}

func TestVoiceIsNotAReplayableEvent(t *testing.T) {
	m := VoiceFrame("call", Voice{Type: "voice.audio", Audio: make([]byte, VoiceBytes)})
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	var got Message
	if err = json.Unmarshal(b, &got); err != nil || got.Voice == nil || !got.Voice.ValidMedia() || got.ClientEvent != nil || got.Delivery != nil || got.Control != nil {
		t.Fatalf("invalid frame: %v", err)
	}
	m.Voice.Audio = make([]byte, VoiceBytes+1)
	b, _ = json.Marshal(m)
	if json.Unmarshal(b, &got) == nil {
		t.Fatal("oversized frame")
	}
}
