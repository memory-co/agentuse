package database

import (
	"context"

	"gorm.io/gorm"

	"github.com/memory-co/agentuse/internal/workspace"
)

// WorkspaceUsers returns public user fields with their workspace role.
func WorkspaceUsers(ctx context.Context, db *gorm.DB) *gorm.DB {
	return db.WithContext(ctx).Table("v2_users u").Joins("JOIN v2_namespace_members m ON m.user_id=u.id").
		Where("m.namespace=?", workspace.ID(ctx)).Select("u.id,u.name,m.role,u.created_at,u.email")
}

const FileUseBlobJoin = `JOIN v2_file storage_file ON storage_file.namespace=f.namespace AND storage_file.sha256=f.file_sha256`

// ConversationMembership uses the root's membership for inherited child access.
const ConversationMembership = `EXISTS (SELECT 1 FROM v2_conversation_member cm
	JOIN v2_namespace_members wm ON wm.namespace=cm.namespace AND wm.user_id=cm.user_id
	WHERE cm.namespace=v2_conversations.namespace AND cm.conversation_id=COALESCE(v2_conversations.parent_conversation_id,v2_conversations.id) AND cm.user_id=?)`
