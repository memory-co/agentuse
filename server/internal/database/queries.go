// SQL used by the server metadata services. Native execution facts are client-owned.
package database

const CheckRuntimeSelect = `SELECT 1 FROM device_harnesses WHERE device_id = ? AND harness = ? AND user_id = ? AND workspace_id = ?`

const RuntimeErrSelect = `SELECT available, enabled FROM device_harnesses WHERE device_id = ? AND harness = ?`

const AgentCols = `SELECT id,user_id,name,device_id,harness,description,created_at,updated_at,current_version_id,version,COALESCE(model,''),instructions,workspace_id FROM (SELECT a.workspace_id,a.id,a.user_id,v.name,v.device_id AS device_id,v.harness,v.description,a.created_at,a.updated_at,a.current_version_id,v.version,v.model,v.instructions FROM agents a JOIN agent_versions v ON v.id=a.current_version_id WHERE a.deleted_at IS NULL) AS agent_snapshot`
const GetAgentClause = ` WHERE id = ?`
const GetAgentClause2 = ` AND user_id = ?`
const ListAgentsClause = ` WHERE user_id = ?`
const ListAgentsClause2 = ` ORDER BY name, id`

const AttachmentConversationSelect3 = `SELECT u.id,m.role FROM users u JOIN workspace_members m ON m.user_id=u.id WHERE u.token_hash=? AND m.workspace_id=?`
const AttachmentBrowserSessionSelect = `SELECT s.user_id,m.role FROM browser_sessions s JOIN workspace_members m ON m.user_id=s.user_id WHERE s.token_hash=? AND m.workspace_id=? AND s.expires_at>?`

const CommitAttachmentSelect = `SELECT COALESCE(SUM(size_bytes),0) FROM attachments WHERE conversation_id=?`

const CommitAttachmentInsert = `INSERT INTO attachments(workspace_id,id,conversation_id,filename,content_type,size_bytes,sha256,created_by,source,device_id,created_at,created_by_run_id,relative_path,path_hash,legacy_storage) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,0)`

const AttachmentCols = `SELECT id,conversation_id,filename,content_type,size_bytes,sha256,created_by,source,COALESCE(device_id,''),created_at,COALESCE(created_by_run_id,''),COALESCE((SELECT agent_id FROM runs r WHERE r.id=attachments.created_by_run_id),''),relative_path,workspace_id,legacy_storage FROM attachments`

const GetAttachmentClause = ` WHERE workspace_id=? AND conversation_id=? AND id=?`

const ListAttachmentsClause = ` WHERE workspace_id=? AND conversation_id=? AND (?='' OR created_by_run_id=?) AND (created_at>? OR (created_at=? AND id>?)) ORDER BY created_at,id LIMIT ?`

const DeleteAttachmentDelete = `DELETE FROM attachments WHERE workspace_id=? AND conversation_id=? AND id=?`

const AttachmentExistsSelect = `SELECT COUNT(*) FROM attachments WHERE workspace_id=? AND conversation_id=? AND id=?`

const DeviceCapabilitiesSelect = `SELECT capability FROM device_capabilities WHERE device_id=? ORDER BY capability`

const CreateDeviceInsert = `INSERT INTO devices (workspace_id,id, user_id, name, public_key_hash, status, created_at) VALUES (?,?, ?, ?, ?, ?, ?)`

const ResetDeviceSetupSelect = `SELECT 1 FROM devices WHERE id=?`

const ResetDeviceSetupClause = ` AND user_id=?`

const ResetDeviceSetupUpdate = `UPDATE devices SET public_key_hash=?,setup_token=NULL,key_hash=NULL,status=?,client_version='' WHERE id=?`

const DeviceCols = `SELECT id, user_id, name, status, last_seen_at, created_at, client_version, workspace_id FROM devices`

const GetDeviceClause = ` WHERE id = ?`

const GetDeviceClause2 = ` AND user_id = ?`

const GetDeviceClause3 = `WHERE device_id = ?`

const ListDevicesClause = ` WHERE user_id = ?`

const ListDevicesClause2 = ` ORDER BY created_at`

const ListDevicesClause3 = `WHERE user_id = ?`

const DeviceHarnessesSelect = `SELECT device_id, user_id, harness, version, harness_revision, capabilities, available, enabled, updated_at FROM device_harnesses `

const DeviceHarnessesClause = ` ORDER BY harness`

const DeleteDeviceDelete = `DELETE FROM devices WHERE id = ?`

const DeleteDeviceClause = ` AND user_id = ?`

const DeleteDeviceDelete2 = "DELETE FROM"

const DeleteDeviceSelect = "SELECT 1 FROM"

const DeviceConnectedDelete = `DELETE FROM device_capabilities WHERE device_id=?`

const DeviceConnectedUpdate = `UPDATE devices SET status = ?, last_seen_at = ?, client_version = ? WHERE id = ?`

const DeviceConnectedUpdate2 = `UPDATE device_harnesses SET available = 0, updated_at = ? WHERE device_id = ?`

const DeviceDisconnectedUpdate = `UPDATE devices SET status = ?, last_seen_at = ? WHERE id = ? AND status = ?`

const TouchDeviceUpdate = `UPDATE devices SET last_seen_at = ? WHERE id = ?`

const MarkAllDevicesOfflineUpdate = `UPDATE devices SET status = ? WHERE status = ?`

const SetDeviceHarnessEnabledUpdate = `UPDATE device_harnesses SET enabled = ?, updated_at = ? WHERE device_id = ? AND harness = ?`

const SetDeviceHarnessEnabledClause = ` AND user_id = ?`

const InsertConversationInsert = `INSERT INTO conversations(workspace_id,id,user_id,created_by,parent_conversation_id,parent_agent_id,mode,title,status,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,'idle',?,?)`

const InsertMessageInsert = `INSERT INTO messages (workspace_id,id,seq,conversation_id,author_role,content,created_at) VALUES (?,?,?,?,?,?,?)`

const ConversationCols = `SELECT id,user_id,created_by,COALESCE(parent_conversation_id,''),COALESCE(parent_agent_id,''),mode,title,status,created_at,updated_at, COALESCE((SELECT issue_id FROM issues WHERE conversation_id=conversations.id),0),COALESCE((SELECT status FROM issues WHERE conversation_id=conversations.id),'') ,workspace_id FROM conversations`

const MessageCols = `SELECT id,conversation_id,author_role,content,created_at,COALESCE(author_agent_id,''),CASE WHEN author_role='agent' THEN COALESCE((SELECT name FROM agent_versions WHERE id=messages.author_agent_version_id),'') WHEN author_role='child_conversation' THEN COALESCE((SELECT title FROM conversations WHERE id=messages.author_conversation_id),'') ELSE COALESCE((SELECT name FROM users WHERE id=messages.author_user_id),'') END,to_agent_ids,to_user_ids,COALESCE(author_user_id,''),COALESCE(reply_to_message_id,''),COALESCE(author_agent_version_id,''),seq,attachments,COALESCE(author_conversation_id,''),COALESCE(author_round_seq,0),agent_targets,workspace_id FROM messages`

const GetConversationClause = ` WHERE id = ?`

const GetConversationClause2 = ` AND (user_id = ? OR created_by = ?)`

const ListConversationsClause = ` WHERE parent_conversation_id IS NULL`

const ListConversationsClause2 = ` AND (user_id = ? OR created_by = ?)`

const ListConversationsClause3 = ` ORDER BY updated_at DESC, id DESC LIMIT ?`

const DeleteConversationDelete = `DELETE FROM conversations WHERE id = ?`

const MessagesClause = ` WHERE conversation_id = ? ORDER BY seq`

const ResetUserTokenUpdate = `UPDATE users SET token_hash = ? WHERE id = ?`

const GetUserSelect = `SELECT id, name, role, created_at, email FROM users WHERE id = ?`

const FirstAdminSelect = `SELECT id, name, role, created_at, email FROM users WHERE role = ? ORDER BY created_at, id LIMIT 1`

const UserByTokenSelect = `SELECT id, name, role, created_at, email FROM users WHERE token_hash = ?`

const UserByBrowserSessionSelect = `SELECT u.id, u.name, u.role, u.created_at, u.email FROM browser_sessions s
JOIN users u ON u.id = s.user_id WHERE s.token_hash = ? AND s.expires_at > ?`

const CountUsersSelect = `SELECT COUNT(*) FROM users`

const RenameConversationUpdate = `UPDATE conversations SET title = ? WHERE id = ?`

const SetResolvedUpdate = `UPDATE conversations SET status = ?, updated_at = ? WHERE id = ?`

type Scanner interface{ Scan(...any) error }

func NullIfEmpty(value string) any {
	if value == "" {
		return nil
	}
	return value
}
