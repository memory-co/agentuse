// Conversation attachment metadata, authorization and quotas belong to the conversation business layer.
package conversation

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"gorm.io/gorm"

	"github.com/memory-co/agentuse/internal/attachment"
	"github.com/memory-co/agentuse/internal/identity"
	"github.com/memory-co/agentuse/internal/workspace"
	agentuse "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	fileservice "github.com/memory-co/agentuse/server/internal/service/file"
	"github.com/memory-co/agentuse/server/internal/service/nodequery"
)

func (s *Service) attachmentConversation(ctx context.Context, q *gorm.DB, a AttachmentAccess, id string, upload bool) (agentuse.Conversation, error) {
	tq := database.MessageTargets(s.DB, "m", "t")

	u := a.User
	if a.DeviceID != "" {
		p, err := s.RunService.AccessForRequestIn(ctx, q, a.Token)
		if err != nil || p.Preparing || p.DeviceID != a.DeviceID || p.UserID != a.User.ID || p.Claims.ConversationID != a.SourceConversationID || p.Claims.AgentID != a.SourceAgentID || (upload && p.RunID != a.RunID) {
			return agentuse.Conversation{}, ErrAttachmentUnauthorized
		}
		u = agentuse.User{ID: p.UserID, Role: agentuse.RoleUser}
	}

	if a.DeviceID == "" {
		var authID, role string
		var err error
		if a.BrowserSession {
			authID, role, err = s.UserService.BrowserWorkspacePrincipal(ctx, q, a.Token)
		} else {
			err = database.WorkspaceUsers(ctx, q).Select("u.id,m.role").Where("u.token_hash=?", identity.HashSecret(a.Token)).Row().Scan(&authID, &role)
		}
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) || errors.Is(err, database.ErrNotFound) {
				return agentuse.Conversation{}, ErrAttachmentUnauthorized
			}
			return agentuse.Conversation{}, err
		}
		if authID != a.User.ID && role != agentuse.RoleAdmin {
			return agentuse.Conversation{}, ErrAttachmentUnauthorized
		}
		if authID == u.ID {
			u.Role = role
		} else if err := q.WithContext(ctx).Model(&models.NamespaceMember{}).Select("role").Where("namespace=? AND user_id=?", workspace.ID(ctx), u.ID).Row().Scan(&u.Role); err != nil {
			return agentuse.Conversation{}, ErrAttachmentUnauthorized
		}
	}
	ss, err := s.lookupConversation(ctx, q, u, id, upload)
	if err != nil {
		return ss, err
	}
	if a.DeviceID != "" {
		var allowed int64
		if err := q.WithContext(ctx).Table(tq.From).Where(tq.ForDevice(a.DeviceID)).Where("m.conversation_id=?", ss.ID).Where(tq.Dispatched).Count(&allowed).Error; err != nil {
			return ss, err
		}
		// An explicit execution source narrows even a device that also executes
		// other branches. Device grants alone must not bypass the relation check.
		if a.SourceConversationID != "" && a.SourceConversationID != ss.ID {
			allowed = 0
		}
		if allowed == 0 {
			if upload || a.SourceConversationID == "" {
				return ss, database.ErrNotFound
			}
			var valid int64
			err := q.WithContext(ctx).Table("v2_conversations c").Joins("JOIN v2_runs r ON r.conversation_id=c.id").
				Where("c.id=? AND c.user_id=? AND r.device_id=? AND r.agent_id=?", a.SourceConversationID, ss.UserID, a.DeviceID, a.SourceAgentID).
				Where("((c.mode='collaborative' AND c.parent_conversation_id IS NULL AND c.id=?) OR c.parent_conversation_id=?)", ss.ParentConversationID, ss.ID).Count(&valid).Error
			if err != nil {
				return ss, err
			}
			if valid == 0 {
				return ss, database.ErrNotFound
			}
		}
		if upload {
			if err := s.attachmentRun(ctx, q, a, ss.ID, a.RunID, true); err != nil {
				if errors.Is(err, database.ErrNotFound) {
					return ss, ErrAttachmentRun
				}
				return ss, err
			}
		}
	}

	return ss, nil
}

func (s *Service) AttachmentConversation(ctx context.Context, a AttachmentAccess, id string, upload bool) (agentuse.Conversation, error) {
	return s.attachmentConversation(ctx, s.DB, a, id, upload)
}

func (s *Service) commitAttachment(ctx context.Context, a AttachmentAccess, v *attachment.Attachment, src io.ReadSeeker, suffix bool, expected *int64) error {
	if s.Files == nil {
		return fmt.Errorf("file storage unavailable")
	}
	scope := conversationFileScope(ctx, v.ConversationID)
	err := s.Database.Tx(ctx, func(tx *gorm.DB) error {
		if _, err := s.attachmentConversation(ctx, tx, a, v.ConversationID, true); err != nil {
			return err
		}
		if err := assignAttachmentPath(ctx, tx, scope, v, suffix); err != nil {
			return err
		}
		used, err := scope.UsedBytes(ctx, tx)
		if err != nil {
			return err
		}
		max := s.conversationAttachmentLimits.ConversationMaxBytes
		if v.SizeBytes > max || used > max-v.SizeBytes {
			return ErrAttachmentQuota
		}
		use := models.FileUse{
			ID: v.ID, Path: models.Text(v.RelativePath), Filename: v.Filename, ContentType: v.ContentType,
			CreatedBy: v.CreatedBy, CreatedAt: v.CreatedAt,
		}
		if err := s.Files.PutUse(ctx, tx, scope, &use, src, v.SHA256, v.SizeBytes, expected); err != nil {
			return err
		}
		if _, err := s.attachmentConversation(ctx, tx, a, v.ConversationID, true); err != nil {
			return err
		}
		if a.DeviceID != "" {
			if err := s.RunService.AddFileOutput(ctx, tx, a.RunID, v.ID); err != nil {
				return err
			}
		}
		v.Version = use.Version
		return nil
	})
	if err == nil {
		v.Source = "user"
		if a.DeviceID != "" {
			v.Source = "device"
			v.DeviceID, v.CreatedByRunID, v.CreatedByAgentID = a.DeviceID, a.RunID, a.SourceAgentID
		}
		s.publishAttachmentsChanged(ctx, v.ConversationID)
	}
	return err
}

func (s *Service) publishAttachmentsChanged(ctx context.Context, conversation string) {
	if record, err := s.GetConversation(ctx, agentuse.User{Role: agentuse.RoleAdmin}, conversation); err == nil {
		s.PublishConversationChange(ctx, record, "attachments")
	}
}

func (s *Service) NewAttachmentID() string { return identity.NewID("at_") }

func attachments(ctx context.Context, db *gorm.DB, conversation string) *gorm.DB {
	return db.WithContext(ctx).Table("v2_file_use f").Joins(database.FileUseBlobJoin).
		Joins("LEFT JOIN v2_run_file_outputs o ON o.file_use_id=f.id AND o.namespace=f.namespace").
		Joins("LEFT JOIN v2_runs r ON r.id=o.run_id AND r.namespace=o.namespace AND r.conversation_id=f.scope_id").
		Joins("LEFT JOIN (?) d ON d.id=r.device_id AND d.namespace=r.namespace", nodequery.Clients(db, workspace.ID(ctx)).Select("id,namespace")).
		Where("f.namespace=? AND f.scope_kind='conversation' AND f.scope_id=? AND f.file_sha256 IS NOT NULL", workspace.ID(ctx), conversation).
		Select(`f.id,f.scope_id AS conversation_id,f.filename,f.content_type,storage_file.size_bytes,f.file_sha256 AS sha256,f.created_by,
 CASE WHEN r.id IS NULL THEN 'user' ELSE 'device' END AS source,d.id AS device_id,f.created_at,
 r.id AS created_by_run_id,r.agent_id AS created_by_agent_id,f.path AS relative_path,f.namespace AS workspace_id,f.version`)
}

func setDownloadPath(a *attachment.Attachment) {
	a.DownloadPath = workspace.PublicPath(a.WorkspaceID, "/api/conversations/"+a.ConversationID+"/attachments/"+a.ID+"/content")
}

func lookupAttachment(ctx context.Context, db *gorm.DB, conversation, id string) (attachment.Attachment, error) {
	var file attachment.Attachment
	if err := attachments(ctx, db, conversation).Where("f.id=?", id).Take(&file).Error; err != nil {
		return file, database.RecordError(err)
	}
	setDownloadPath(&file)
	return file, nil
}

func readAttachments(q *gorm.DB) ([]attachment.Attachment, error) {
	var files []attachment.Attachment
	if err := q.Order("f.created_at,f.id").Find(&files).Error; err != nil {
		return nil, err
	}
	for i := range files {
		setDownloadPath(&files[i])
	}
	return files, nil
}

func (s *Service) GetAttachment(ctx context.Context, conversation, id string) (attachment.Attachment, error) {
	return lookupAttachment(ctx, s.DB, conversation, id)
}

func (s *Service) ListAttachments(ctx context.Context, conversation, cursor string, limit int, run string) (attachment.Page, error) {
	out := attachment.Page{Attachments: []attachment.Attachment{}}
	var after struct {
		Conversation string
		Run          string
		Time         int64
		ID           string
	}
	if cursor != "" {
		b, e := base64.RawURLEncoding.DecodeString(cursor)
		if e != nil || json.Unmarshal(b, &after) != nil || after.Conversation != conversation || after.Run != run || !attachment.ValidID(after.ID, "at_") || after.Time < 0 {
			return out, ErrAttachmentCursor
		}
	}
	q := attachments(ctx, s.DB, conversation)
	if run != "" {
		q = q.Where("r.id=?", run)
	} else {
		q = q.Where(fileservice.CurrentVersion)
	}
	files, err := readAttachments(q.Where("(f.created_at>? OR (f.created_at=? AND f.id>?))", after.Time, after.Time, after.ID).Limit(limit + 1))
	if err != nil {
		return out, err
	}
	out.Attachments = files
	if len(out.Attachments) > limit {
		out.Attachments = out.Attachments[:limit]
		last := out.Attachments[limit-1]
		b, _ := json.Marshal(struct {
			Conversation string
			Run          string
			Time         int64
			ID           string
		}{conversation, run, last.CreatedAt, last.ID})
		c := base64.RawURLEncoding.EncodeToString(b)
		out.NextCursor = &c
	}
	return out, nil
}

func (s *Service) DeleteAttachment(ctx context.Context, a AttachmentAccess, conversation, id string) error {
	scope := conversationFileScope(ctx, conversation)
	err := s.Database.Tx(ctx, func(tx *gorm.DB) error {
		if _, err := s.attachmentConversation(ctx, tx, a, conversation, true); err != nil {
			return err
		}
		v, err := lookupAttachment(ctx, tx, conversation, id)
		if err != nil {
			return err
		}
		var referenced int64
		if err := database.AttachmentReferences(tx, conversation, id).Count(&referenced).Error; err != nil {
			return err
		}
		if referenced > 0 {
			return ErrAttachmentReferenced
		}
		pinned, err := s.AssetReferences.ReferencesAttachment(ctx, tx, conversation, id)
		if err != nil {
			return err
		}
		if pinned {
			return ErrAttachmentReferenced
		}
		head, err := scope.Resolve(ctx, tx, v.RelativePath, 0)
		if err != nil && !errors.Is(err, database.ErrNotFound) {
			return err
		}
		if head.ID == id {
			if err := scope.DeletePath(ctx, tx, s.fileDeletion(a, v.RelativePath), nil); err != nil {
				return err
			}
		}
		if v.CreatedByRunID != "" {
			if err := s.RunService.RemoveFileOutput(ctx, tx, id); err != nil {
				return err
			}
		}
		return scope.RemoveUse(ctx, tx, id)
	})
	if err == nil {
		s.publishAttachmentsChanged(ctx, conversation)
	}
	return err
}

func (s *Service) AttachmentExists(ctx context.Context, conversation, id string) (bool, error) {
	var n int64
	err := conversationFileScope(ctx, conversation).Uses(ctx, s.DB).Where("id=? AND file_sha256 IS NOT NULL", id).Count(&n).Error
	return n > 0, err
}

// AttachmentRun checks attribution without changing the general conversation read scope.
func (s *Service) AttachmentRun(ctx context.Context, a AttachmentAccess, conversation, run string) error {
	return s.attachmentRun(ctx, s.DB, a, conversation, run, false)
}

func (s *Service) attachmentRun(ctx context.Context, q *gorm.DB, a AttachmentAccess, conversation, run string, active bool) error {
	var count int64
	query := q.WithContext(ctx).Model(&models.Run{}).Where("namespace=? AND id=? AND conversation_id=?", workspace.ID(ctx), run, conversation)
	if a.DeviceID != "" {
		query = query.Where("device_id=?", a.DeviceID)
	}
	if active {
		query = query.Where("status IN ('running','waiting')")
	}
	err := query.Count(&count).Error
	if err != nil {
		return err
	}
	if count == 0 {
		return database.ErrNotFound
	}
	return nil
}

// AttachmentAccess is revalidated inside the upload transaction.
type AttachmentAccess struct {
	BrowserSession                      bool
	User                                agentuse.User
	DeviceID, Token                     string
	SourceConversationID, SourceAgentID string
	RunID                               string
}
