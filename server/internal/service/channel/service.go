// Package channel receives chat events from namespace-authorized applications.
package channel

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/memory-co/agentuse/internal/workspace"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/memory-co/agentuse/server/internal/service/conversation"
	"github.com/memory-co/agentuse/server/internal/service/node"
	"github.com/memory-co/agentuse/server/internal/service/permission"
)

type Config struct {
	AppID string `json:"appId"`
}
type Spec struct {
	Platform  string `json:"platform"`
	Config    Config `json:"config"`
	SyncRules Rules  `json:"syncRules"`
	Enabled   bool   `json:"enabled"`
}
type Input struct {
	Spec
	Credentials struct {
		AppSecret string `json:"appSecret"`
	} `json:"credentials,omitempty"`
}
type Channel struct {
	ID, Namespace, Name    string
	CreatedAt, Version     int64
	Spec                   Spec
	State, NodeName, Phase string
}
type Service struct {
	DB            *database.DB
	Conversations *conversation.Service
	Now           func() time.Time
	secrets       cipher.AEAD
	Nodes         *node.Service
}

func New(db *database.DB, conversations *conversation.Service, nodes *node.Service, now func() time.Time) *Service {
	return &Service{DB: db, Conversations: conversations, Now: now, Nodes: nodes}
}

func (s *Service) ConfigureKey(root []byte) error {
	if len(root) != 32 {
		return errors.New("missing server security material")
	}
	key, err := hkdf.Key(sha256.New, root, nil, "agentuse/channel-credentials/v1", 32)
	if err != nil {
		return err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return err
	}
	s.secrets, err = cipher.NewGCMWithRandomNonce(block)
	return err
}

func aad(row models.Channel) []byte {
	return []byte(strings.Join([]string{row.Namespace, row.ID, row.Platform, row.AppID}, "\x00"))
}

// Node actions also invalidate stale settings forms and stream callbacks.
func resourceVersion(row models.Channel, n models.Node) int64 {
	return row.UpdatedAt + n.Status.Generation - 1
}

func (s *Service) view(row models.Channel, n models.Node) (Channel, error) {
	enabled := node.Spec(n).DesiredState == "Running"
	state := "disabled"
	if enabled {
		state = s.Nodes.ProcessState(n)
		if state == "" {
			state = "connecting"
		}
		if n.Phase == "Failed" && state != "invalid" {
			state = "retrying"
		}
	}
	v := Channel{ID: row.ID, Namespace: row.Namespace, Name: row.Name, CreatedAt: row.CreatedAt, Version: resourceVersion(row, n),
		NodeName: n.Name, Phase: n.Phase, Spec: Spec{Platform: row.Platform, Config: Config{AppID: row.AppID}, Enabled: enabled}, State: state}
	err := json.Unmarshal([]byte(row.SyncRules), &v.Spec.SyncRules)
	return v, err
}

func (s *Service) List(ctx context.Context, user sdk.User, name string) ([]Channel, error) {
	if !user.IsAdmin() {
		return nil, permission.ErrForbidden
	}
	q := s.DB.Connection().WithContext(ctx).Model(&models.Channel{}).
		Select("v2_channels.id, v2_channels.name, v2_channels.namespace, v2_channels.node_id, v2_channels.created_at, v2_channels.updated_at, v2_channels.app_id, v2_channels.platform, v2_channels.sync_rules, n.name AS node_name, n.phase, n.status AS node_status, n.spec AS node_spec").
		Joins("JOIN v2_nodes n ON n.id=v2_channels.node_id AND n.namespace=v2_channels.namespace").
		Where("v2_channels.namespace = ?", workspace.ID(ctx))
	if name != "" {
		q = q.Where("v2_channels.name = ?", name)
	}
	var rows []struct {
		models.Channel
		NodeName, Phase string
		NodeStatus      models.NodeStatus
		NodeSpec        *models.JSON
	}
	if err := q.Order("v2_channels.name").Find(&rows).Error; err != nil {
		return nil, err
	}
	result := make([]Channel, 0, len(rows))
	for _, row := range rows {
		n := models.Node{ID: row.NodeID, Name: row.NodeName, Phase: row.Phase, Status: row.NodeStatus, Spec: row.NodeSpec}
		if n.Status.Process == nil || n.Status.Process.ID != row.ID || n.Status.Process.Kind != "channel" {
			return nil, database.ErrResourceConflict
		}
		v, err := s.view(row.Channel, n)
		if err != nil {
			return nil, err
		}
		result = append(result, v)
	}
	return result, nil
}

// A resource version of zero creates an installation. Rotation never changes
// the application identity associated with existing conversations.
func (s *Service) Save(ctx context.Context, user sdk.User, name string, in Input, version int64) (Channel, error) {
	if !user.IsAdmin() {
		return Channel{}, permission.ErrForbidden
	}
	if in.Platform != "feishu" && in.Platform != "dingtalk" {
		return Channel{}, errors.New("invalid channel platform")
	}
	app := strings.TrimSpace(in.Config.AppID)
	secret := strings.TrimSpace(in.Credentials.AppSecret)
	if name == "" || len(name) > 63 || app == "" || len(app) > 128 || strings.ContainsAny(app, " \n\t\r\x00") || len(secret) > 4096 || (version == 0 && secret == "") {
		return Channel{}, errors.New("invalid channel name or credentials")
	}
	if err := in.SyncRules.validate(); err != nil {
		return Channel{}, err
	}
	if in.SyncRules == nil {
		in.SyncRules = Rules{}
	}
	raw, err := json.Marshal(in.SyncRules)
	if err != nil {
		return Channel{}, err
	}
	ns, now := workspace.ID(ctx), s.Now()
	var n models.Node
	row := models.Channel{Namespace: ns, Name: name, Platform: in.Platform, AppID: app}
	err = s.DB.Tx(ctx, func(tx *gorm.DB) error {
		if version == 0 {
			row.ID = uuid.NewString()
			row.CreatedAt = now.Unix()
			row.CreatedBy = user.ID
		} else {
			if err := tx.Where("namespace=? AND name=?", ns, name).Take(&row).Error; err != nil {
				return database.RecordError(err)
			}
			var lookupErr error
			n, lookupErr = node.ProcessIn(ctx, tx, row.NodeID, "channel", row.ID)
			if lookupErr != nil {
				return lookupErr
			}
			if version != resourceVersion(row, n) {
				return database.ErrResourceConflict
			}
			if row.Platform != in.Platform || row.AppID != app {
				return errors.New("platform and app ID cannot change")
			}
		}
		row.SyncRules = models.JSON(raw)
		row.UpdatedAt = max(now.UnixMilli(), row.UpdatedAt+1)
		if secret != "" {
			row.Credentials = s.secrets.Seal(nil, nil, []byte(secret), aad(row))
		}
		if len(row.Credentials) == 0 {
			return errors.New("credentials required")
		}
		var saveErr error
		n, saveErr = s.Nodes.SaveProcessIn(ctx, tx, user, n, models.ProcessRef{Kind: "channel", ID: row.ID, Name: row.Name}, in.Enabled)
		if saveErr != nil {
			return saveErr
		}
		row.NodeID = n.ID
		if version == 0 {
			return tx.Create(&row).Error
		}
		return tx.Model(&models.Channel{}).Where("namespace=? AND id=?", ns, row.ID).
			Select("Credentials", "SyncRules", "UpdatedAt").Updates(&row).Error
	})
	if err != nil {
		return Channel{}, err
	}
	s.Nodes.RefreshProcesses()
	return s.view(row, n)
}

func (s *Service) Delete(ctx context.Context, user sdk.User, name, uid string) error {
	if !user.IsAdmin() {
		return permission.ErrForbidden
	}
	err := s.DB.Tx(ctx, func(tx *gorm.DB) error {
		var row models.Channel
		if err := tx.Select("id", "node_id").Where("namespace=? AND name=?", workspace.ID(ctx), name).Take(&row).Error; err != nil {
			return database.RecordError(err)
		}
		if uid != "" && row.ID != uid {
			return database.ErrResourceConflict
		}
		n, err := node.ProcessIn(ctx, tx, row.NodeID, "channel", row.ID)
		if err != nil {
			return err
		}
		if err = s.Nodes.DeleteProcessIn(ctx, tx, user, n); err != nil {
			return err
		}
		return tx.Delete(&row).Error
	})
	if err == nil {
		s.Nodes.RefreshProcesses()
	}
	return err
}

// Receive imports a group message from an authenticated stream. Recheck
// the installation in the transaction to reject callbacks from old streams.
func (s *Service) Receive(ctx context.Context, channelID string, version int64, msg conversation.ChannelMessage) error {
	if msg.ChatType != "group" || strings.TrimSpace(msg.Text) == "" {
		return nil
	}
	for _, v := range []string{msg.ChatID, msg.ID, msg.SenderID} {
		if len(v) == 0 || len(v) > 256 || strings.ContainsAny(v, "\r\n\x00") {
			return errors.New("invalid external identifier")
		}
	}
	for _, v := range []string{msg.Text, msg.ChatName, msg.SenderName} {
		if !utf8.ValidString(v) || strings.ContainsRune(v, 0) || len(v) > 1<<20 {
			return errors.New("invalid external text")
		}
	}
	var id string
	err := s.DB.Tx(ctx, func(tx *gorm.DB) error {
		var row models.Channel
		err := tx.Select("id", "created_by", "sync_rules", "node_id", "updated_at").
			Where("namespace=? AND id=?", workspace.ID(ctx), channelID).Take(&row).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		n, err := node.ProcessIn(ctx, tx, row.NodeID, "channel", row.ID)
		if err != nil {
			return err
		}
		if version != resourceVersion(row, n) || node.Spec(n).DesiredState != "Running" {
			return nil
		}
		var rules Rules
		if err = json.Unmarshal([]byte(row.SyncRules), &rules); err != nil {
			return err
		}
		if rules.match(msg.ChatType, msg.ChatID, msg.ChatName) != included {
			return nil
		}
		var owner sdk.User
		if err = database.WorkspaceUsers(ctx, tx).Where("u.id=?", row.CreatedBy).Take(&owner).Error; err != nil {
			return database.RecordError(err)
		}
		if !owner.IsAdmin() {
			return permission.ErrForbidden
		}
		id, err = s.Conversations.ReceiveChannelMessageIn(ctx, tx, owner, row.ID, msg)
		return err
	})
	if err == nil && id != "" {
		s.Conversations.NotifyConversation(ctx, id)
	}
	return err
}
