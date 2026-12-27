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
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/memory-co/agentuse/internal/workspace"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/memory-co/agentuse/server/internal/service/conversation"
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
	ID, Namespace, Name string
	CreatedAt, Version  int64
	Spec                Spec
	State               string
}
type Service struct {
	DB            *database.DB
	Conversations *conversation.Service
	Now           func() time.Time
	secrets       cipher.AEAD
	wake          chan struct{}
	mu            sync.Mutex
	states        map[string]connectionState
}

func New(db *database.DB, conversations *conversation.Service, now func() time.Time) *Service {
	return &Service{DB: db, Conversations: conversations, Now: now, wake: make(chan struct{}, 1), states: make(map[string]connectionState)}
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

func (s *Service) view(row models.Channel) (Channel, error) {
	v := Channel{ID: row.ID, Namespace: row.Namespace, Name: row.Name, CreatedAt: row.CreatedAt, Version: row.UpdatedAt,
		Spec: Spec{Platform: row.Platform, Config: Config{AppID: row.AppID}, Enabled: row.Enabled}, State: s.state(row)}
	err := json.Unmarshal([]byte(row.SyncRules), &v.Spec.SyncRules)
	return v, err
}

func (s *Service) List(ctx context.Context, user sdk.User, name string) ([]Channel, error) {
	if !user.IsAdmin() {
		return nil, permission.ErrForbidden
	}
	q := s.DB.Connection().WithContext(ctx).Omit("Credentials").Where("namespace = ?", workspace.ID(ctx))
	if name != "" {
		q = q.Where("name = ?", name)
	}
	var rows []models.Channel
	if err := q.Order("name").Find(&rows).Error; err != nil {
		return nil, err
	}
	result := make([]Channel, 0, len(rows))
	for _, row := range rows {
		v, err := s.view(row)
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
			if version != row.UpdatedAt {
				return database.ErrResourceConflict
			}
			if row.Platform != in.Platform || row.AppID != app {
				return errors.New("platform and app ID cannot change")
			}
		}
		row.SyncRules = models.JSON(raw)
		row.Enabled = in.Enabled
		row.UpdatedAt = max(now.UnixMilli(), version+1)
		if secret != "" {
			row.Credentials = s.secrets.Seal(nil, nil, []byte(secret), aad(row))
		}
		if len(row.Credentials) == 0 {
			return errors.New("credentials required")
		}
		if version == 0 {
			return tx.Create(&row).Error
		}
		return tx.Model(&models.Channel{}).Where("namespace=? AND id=?", ns, row.ID).
			Select("Credentials", "SyncRules", "Enabled", "UpdatedAt").Updates(&row).Error
	})
	if err != nil {
		return Channel{}, err
	}
	s.refresh()
	return s.view(row)
}

func (s *Service) Delete(ctx context.Context, user sdk.User, name, uid string) error {
	if !user.IsAdmin() {
		return permission.ErrForbidden
	}
	err := s.DB.Tx(ctx, func(tx *gorm.DB) error {
		var row models.Channel
		if err := tx.Select("id").Where("namespace=? AND name=?", workspace.ID(ctx), name).Take(&row).Error; err != nil {
			return database.RecordError(err)
		}
		if uid != "" && row.ID != uid {
			return database.ErrResourceConflict
		}
		return tx.Delete(&row).Error
	})
	if err == nil {
		s.refresh()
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
		err := tx.Select("id", "created_by", "sync_rules").
			Where("namespace=? AND id=? AND enabled=? AND updated_at=?", workspace.ID(ctx), channelID, true, version).Take(&row).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		if err != nil {
			return err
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
