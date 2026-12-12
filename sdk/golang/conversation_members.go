package agentuse

type ConversationPerson struct {
	UserID string `json:"user_id"`
	Name   string `json:"name"`
}

type ConversationMember struct {
	ConversationPerson
	Role     string `json:"role" enum:"owner,member"`
	JoinedAt int64  `json:"joined_at"`
}

type InboxEntry struct {
	Conversation   Conversation `json:"conversation"`
	LastActivityAt int64        `json:"last_activity_at"`
	Unread         bool         `json:"unread"`
	UnreadCount    int64        `json:"unread_count" doc:"Number of distinct pending notifications for this entry."`
}

type ReadInboxRequest struct {
	MessageSeq int64 `json:"message_seq" minimum:"1"`
}
