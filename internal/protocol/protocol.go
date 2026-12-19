// Package protocol transports conversation messages and unchanged harnessctl events.
package protocol

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/memory-co/agentuse/internal/version"
	sdk "github.com/memory-co/agentuse/sdk/golang"
)

const (
	RegisterPath               = "/api/client/register"
	WSPath                     = "/api/client/ws"
	MePath                     = "/api/client/me"
	ProtocolHeader             = "AgentUse-Protocol"
	ExecutionProtocol          = "agentuse-client/3"
	TypeAccess                 = "access"
	TypeCredential             = "credential"
	TypeHeartbeat              = "heartbeat"
	TypeNode                   = "node"
	TypeNodeResult             = "node_result"
	TypeDevicePorts            = "device_ports"
	CapabilityDevicePorts      = "device-ports-v1"
	MaxDevicePorts             = 32
	TypeHarnessPackage         = "harness_package"
	CapabilityManagedHarnesses = "managed-harnesses-v1"
	TypeClientUpgrade          = "client_upgrade"
	CapabilityClientUpgrade    = "client-upgrade-v1"
	UpgradeDownloading         = "downloading"
	UpgradeRestarting          = "restarting"
	UpgradeSucceeded           = "succeeded"
	UpgradeFailed              = "failed"
	TypeMessage                = "message"
	TypeEvent                  = "event"
	TypeAnswer                 = "answer"
	TypeCancel                 = "cancel"
	TypeAck                    = "ack"
	AckOK                      = "ok"
	AckError                   = "error"
	AckUnknown                 = "unknown"
)

type MeResponse struct {
	DeviceID string `json:"device_id"`
	Name     string `json:"name"`
	UserID   string `json:"user_id"`
	Status   string `json:"status"`
}
type Harness struct {
	Capabilities []string `json:"capabilities,omitempty"`
	Name         string   `json:"name"`
	Version      string   `json:"version,omitempty"`
	Revision     string   `json:"revision,omitempty"`
}

// Message is a flat WebSocket envelope. The pointers are typed in-memory views,
// not additional wire envelopes or independent delivery identities.
type Message struct {
	NodeDrivers []string        `json:"nodeDrivers,omitempty"`
	NodePayload json.RawMessage `json:"nodePayload,omitempty"`
	Voice       *Voice          `json:"voice,omitempty"`
	// Send changed catalogs and every successful quota probe. Omission preserves the last report.
	ModelUpdates     map[string]sdk.RuntimeModels `json:"model_updates,omitempty"`
	UsageUpdates     map[string]sdk.HarnessUsage  `json:"usage_updates,omitempty"`
	Metrics          *sdk.DeviceMetrics           `json:"metrics,omitempty"`
	ManagedPorts     bool                         `json:"managed_ports,omitempty"`
	Ports            []uint16                     `json:"ports,omitempty"`
	ManagedHarnesses bool                         `json:"managed_harnesses,omitempty"`
	HarnessPackages  []HarnessPackage             `json:"harness_packages,omitempty"`
	HarnessVersionID string                       `json:"harness_version_id,omitempty"`
	HarnessArchive   []byte                       `json:"harness_archive,omitempty"`
	CSR              []byte                       `json:"csr,omitempty"`
	Certificate      []byte                       `json:"certificate,omitempty"`
	Access           *Access                      `json:"access,omitempty"`
	RunID            string                       `json:"run_id,omitempty"`
	Operation        string                       `json:"op,omitempty"`
	Type             string                       `json:"type"`
	ID               string                       `json:"id"`
	Status           string                       `json:"status,omitempty"`
	Error            string                       `json:"error,omitempty"`
	FreeSessions     int                          `json:"free_sessions,omitempty"`
	ActiveStreams    []StreamRef                  `json:"active,omitempty"`
	Harnesses        []Harness                    `json:"harnesses,omitempty"`
	SN               string                       `json:"sn,omitempty"`
	Containerized    bool                         `json:"containerized,omitempty"`
	Hostname         string                       `json:"hostname,omitempty"`
	LocalIP          []string                     `json:"local_ip,omitempty"`
	PublicIPv4       string                       `json:"public_ipv4,omitempty"`
	PublicIPv6       string                       `json:"public_ipv6,omitempty"`
	ClientVersion    string                       `json:"client_version,omitempty"`
	ClientUpgrade    bool                         `json:"client_upgrade,omitempty"`
	TargetVersion    string                       `json:"target_version,omitempty"`
	Delivery         *ConversationMessage         `json:"-"`
	ClientEvent      *ClientEvent                 `json:"-"`
	Control          *SessionControl              `json:"-"`
}
type messageFields Message

func (m Message) MarshalJSON() ([]byte, error) {
	base, err := json.Marshal(messageFields(m))
	if err != nil {
		return nil, err
	}
	var fields map[string]json.RawMessage
	if err = json.Unmarshal(base, &fields); err != nil {
		return nil, err
	}
	var payload any
	switch m.Type {
	case TypeMessage:
		payload = m.Delivery
	case TypeEvent:
		payload = m.ClientEvent
	case TypeAnswer, TypeCancel:
		payload = m.Control
	}
	if payload != nil {
		raw, e := json.Marshal(payload)
		if e != nil {
			return nil, e
		}
		var extra map[string]json.RawMessage
		if e = json.Unmarshal(raw, &extra); e != nil {
			return nil, e
		}
		for k, v := range extra {
			fields[k] = v
		}
	}
	return json.Marshal(fields)
}
func (m *Message) UnmarshalJSON(data []byte) error {
	var fields messageFields
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	*m = Message(fields)
	if m.ID == "" {
		return fmt.Errorf("message id required")
	}
	switch m.Type {
	case TypeVoice:
		if m.Voice == nil || len(m.ID) > 128 || len(m.Voice.Audio) > VoiceBytes {
			return fmt.Errorf("invalid voice frame")
		}
	case TypeNode, TypeNodeResult:
		if !strings.HasPrefix(m.ID, "n:") || len(m.ID) > 64 || len(m.NodePayload) > 256<<10 || len(m.Error) > 1024 {
			return fmt.Errorf("invalid node message")
		}
	case TypeCredential:
		if m.Operation != "renew" {
			return fmt.Errorf("unsupported credential operation")
		}
	case TypeAccess:
		if m.RunID == "" {
			return fmt.Errorf("access recovery requires run")
		}
	case TypeHeartbeat:
		if err := m.validateDeviceMetrics(); err != nil {
			return err
		}
		if err := m.validateDeviceNetwork(); err != nil {
			return err
		}
		if m.FreeSessions < 0 {
			return fmt.Errorf("negative capacity")
		}
		if len(m.ClientVersion) > 128 {
			return fmt.Errorf("invalid client version")
		}
	case TypeDevicePorts:
		if len(m.Ports) > MaxDevicePorts {
			return fmt.Errorf("too many device ports")
		}
		seen := map[uint16]bool{}
		for _, port := range m.Ports {
			if port == 0 || seen[port] {
				return fmt.Errorf("invalid device port")
			}
			seen[port] = true
		}
	case TypeHarnessPackage:
		if m.Operation != "list" && m.Operation != "download" || len(m.HarnessVersionID) > 36 {
			return fmt.Errorf("invalid harness package operation")
		}
	case TypeClientUpgrade:
		if !strings.HasPrefix(m.ID, "u:") || len(m.TargetVersion) > 128 || !version.Stable(m.TargetVersion) || len(m.Error) > 4096 ||
			(m.Status != "" && m.Status != UpgradeRestarting && m.Status != UpgradeFailed) {
			return fmt.Errorf("invalid client upgrade")
		}
	case TypeAck:
		if m.Status != AckOK && m.Status != AckError && m.Status != AckUnknown {
			return fmt.Errorf("invalid ACK status")
		}
	case TypeMessage:
		m.Delivery = &ConversationMessage{}
		if err := json.Unmarshal(data, m.Delivery); err != nil {
			return err
		}
		if !m.Delivery.Valid() || m.ID != m.Delivery.Key() {
			return fmt.Errorf("invalid conversation message")
		}
	case TypeEvent:
		m.ClientEvent = &ClientEvent{}
		if err := json.Unmarshal(data, m.ClientEvent); err != nil {
			return err
		}
		session, pos, err := ParseEventID(m.ID)
		if err != nil || session != m.ClientEvent.SessionID {
			return fmt.Errorf("invalid event id")
		}
		m.ClientEvent.Seq = pos
	case TypeAnswer, TypeCancel:
		m.Control = &SessionControl{}
		if err := json.Unmarshal(data, m.Control); err != nil {
			return err
		}
		m.Control.ID = m.ID
		prefix := "c:"
		if m.Type == TypeAnswer {
			prefix = "a:"
		}
		if !strings.HasPrefix(m.ID, prefix) || m.Control.SessionID == "" || m.Control.RunID == "" {
			return fmt.Errorf("invalid control")
		}
	default:
		return fmt.Errorf("unknown protocol message %q", m.Type)
	}
	return nil
}

// Access is ephemeral transport metadata and must never enter a dispatch,
// execution event, receipt, adapter input or public API response.
type Access struct {
	Token      string `json:"token"`
	BindBefore int64  `json:"bind_before,omitempty"`
	ExpiresAt  int64  `json:"expires_at,omitempty"`
}

func DeliveryFrame(m ConversationMessage) Message {
	return Message{Type: TypeMessage, ID: m.Key(), Delivery: &m}
}
func EventFrame(e ClientEvent) Message {
	return Message{Type: TypeEvent, ID: EventID(e.SessionID, e.Seq), ClientEvent: &e}
}
func EventID(session string, pos int64) string {
	return "e:" + session + ":" + strconv.FormatInt(pos, 10)
}
func ParseEventID(id string) (string, int64, error) {
	if !strings.HasPrefix(id, "e:") {
		return "", 0, fmt.Errorf("invalid event id")
	}
	split := strings.LastIndexByte(id, ':')
	if split <= 2 {
		return "", 0, fmt.Errorf("invalid event id")
	}
	pos, err := strconv.ParseInt(id[split+1:], 10, 64)
	if err != nil || pos <= 0 || strconv.FormatInt(pos, 10) != id[split+1:] {
		return "", 0, fmt.Errorf("invalid event position")
	}
	return id[2:split], pos, nil
}

type PromptInput struct {
	Prompt string `json:"prompt"`
}

func ParseMessageID(id string) (string, string, error) {
	if !strings.HasPrefix(id, "m:") {
		return "", "", fmt.Errorf("invalid message id")
	}
	message, agent, ok := strings.Cut(strings.TrimPrefix(id, "m:"), ":")
	if !ok || message == "" || agent == "" {
		return "", "", fmt.Errorf("invalid message target")
	}
	return message, agent, nil
}
