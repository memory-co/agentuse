package database

import (
	"context"

	"gorm.io/gorm"

	"github.com/memory-co/agentuse/internal/workspace"
)

// WorkspaceUsers returns public user fields with their workspace role.
func WorkspaceUsers(ctx context.Context, db *gorm.DB) *gorm.DB {
	return db.WithContext(ctx).Table("users u").Joins("JOIN workspace_members m ON m.user_id=u.id").
		Where("m.workspace_id=?", workspace.ID(ctx)).Select("u.id,u.name,m.role,u.created_at,u.email")
}

const FileUseBlobJoin = `JOIN file storage_file ON storage_file.workspace_id=f.workspace_id AND storage_file.sha256=f.file_sha256`

// ConversationMembership uses the root's membership for inherited child access.
const ConversationMembership = `EXISTS (SELECT 1 FROM conversation_member cm
	JOIN workspace_members wm ON wm.workspace_id=cm.workspace_id AND wm.user_id=cm.user_id
	WHERE cm.workspace_id=conversations.workspace_id AND cm.conversation_id=COALESCE(conversations.parent_conversation_id,conversations.id) AND cm.user_id=?)`

// ConversationLinkedItem is evaluated against the conversation root.
const ConversationLinkedItem = `EXISTS (SELECT 1 FROM issues i
	WHERE i.workspace_id=conversations.workspace_id AND i.deleted_at IS NULL
	AND i.conversation_id=COALESCE(conversations.parent_conversation_id,conversations.id))`
