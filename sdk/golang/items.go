package agentuse

import (
	"context"
	"fmt"
	"net/url"

	"github.com/google/uuid"
)

type Item struct {
	Category       string    `json:"category,omitempty" maxLength:"32"`
	Tags           []ItemTag `json:"tags" nullable:"false"`
	Owner          string    `json:"owner,omitempty"`
	CreatedBy      string    `json:"created_by"`
	Execution      string    `json:"execution,omitempty" enum:"idle,pending,running,waiting,resolved"`
	WorkspaceID    string    `json:"workspace_id,omitempty"`
	ID             int64     `json:"item_id"`
	ConversationID string    `json:"conversation_id,omitempty"`
	Title          string    `json:"title"`
	Status         string    `json:"status" enum:"open,closed"`
	Version        int64     `json:"version"`
	CreatedAt      int64     `json:"created_at"`
	UpdatedAt      int64     `json:"updated_at"`
}

type ItemPage struct {
	Items      []Item `json:"items" nullable:"false"`
	NextCursor int64  `json:"next_cursor,omitempty"`
}

type ItemDetail struct {
	Item Item        `json:"item"`
	Body ItemVersion `json:"body"`
}

type ItemTag struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type AddItemTagRequest struct {
	Name string `json:"name" maxLength:"64"`
}

func ValidItemTagID(value string) bool {
	id, err := uuid.Parse(value)
	return err == nil && id != uuid.Nil && id.String() == value
}

func (c *Client) ListItemTags(ctx context.Context) (out []ItemTag, err error) {
	err = c.do(ctx, "", "GET", "/api/items/tags", nil, &out)
	return
}

func (c *Client) AddItemTag(ctx context.Context, itemID int64, name string) (out ItemTag, err error) {
	err = c.do(ctx, "", "PUT", fmt.Sprintf("/api/items/%d/tags", itemID), AddItemTagRequest{Name: name}, &out)
	return
}

func (c *Client) RemoveItemTag(ctx context.Context, itemID int64, tagID string) error {
	return c.do(ctx, "", "DELETE", fmt.Sprintf("/api/items/%d/tags/%s", itemID, url.PathEscape(tagID)), nil, nil)
}

type ItemPerson struct {
	UserID string `json:"user_id"`
	Name   string `json:"name"`
}

type ItemFollowLevel string

const (
	ItemFollowUpdates      ItemFollowLevel = "updates"
	ItemFollowConversation ItemFollowLevel = "conversation"
)

type ItemFollower struct {
	ItemPerson
	Level ItemFollowLevel `json:"level" enum:"updates,conversation"`
}

type ItemFollowers struct {
	Creator    ItemPerson     `json:"creator"`
	Followers  []ItemFollower `json:"followers" nullable:"false"`
	Candidates []ItemPerson   `json:"candidates" nullable:"false"`
	CanManage  bool           `json:"can_manage"`
}

type SetItemFollowerRequest struct {
	Level ItemFollowLevel `json:"level" enum:"updates,conversation"`
}

type ItemInboxEntry struct {
	ItemID         int64           `json:"item_id"`
	Title          string          `json:"title"`
	ConversationID string          `json:"conversation_id,omitempty"`
	Kind           ItemFollowLevel `json:"kind" enum:"updates,conversation"`
	ActivityAt     int64           `json:"activity_at"`
	ActivitySeq    int64           `json:"activity_seq"`
	Unread         bool            `json:"unread"`
}

type ReadItemInboxRequest struct {
	Kind        ItemFollowLevel `json:"kind" enum:"updates,conversation"`
	ActivitySeq int64           `json:"activity_seq"`
}

type ItemVersion struct {
	WorkspaceID   string   `json:"workspace_id,omitempty"`
	Version       int64    `json:"version"`
	Body          string   `json:"body"`
	AuthorUserID  string   `json:"author_user_id,omitempty"`
	AuthorAgentID string   `json:"author_agent_id,omitempty"`
	CreatedAt     int64    `json:"created_at"`
	MessageIDs    []string `json:"message_ids" nullable:"false"`
}

type ItemVersionSummary struct {
	Version       int64  `json:"version"`
	AuthorUserID  string `json:"author_user_id,omitempty"`
	AuthorAgentID string `json:"author_agent_id,omitempty"`
	CreatedAt     int64  `json:"created_at"`
}

type ItemVersionPage struct {
	Items      []ItemVersionSummary `json:"items" nullable:"false"`
	NextCursor int64                `json:"next_cursor,omitempty"`
}

type BindItemConversation struct {
	ConversationID     string `json:"conversation_id,omitempty"`
	CreateConversation bool   `json:"create_conversation,omitempty"`
}

type CreateItemRequest struct {
	Category       string `json:"category,omitempty" maxLength:"32"`
	ConversationID string `json:"conversation_id,omitempty"`
	Title          string `json:"title"`
	Body           string `json:"body,omitempty"`
}

type ItemBodyRequest struct {
	BaseVersion int64    `json:"base_version"`
	Body        string   `json:"body"`
	MessageIDs  []string `json:"message_ids,omitempty"`
}

type ItemUpdateRequest struct {
	Summary    string   `json:"summary"`
	MessageIDs []string `json:"message_ids"`
}

type ItemUpdateSource struct {
	MessageID  string `json:"message_id"`
	AuthorName string `json:"author_name,omitempty"`
	Preview    string `json:"preview,omitempty"`
}

type CreateItemCommentRequest struct {
	ID         string   `json:"id,omitempty" format:"uuid"`
	Body       string   `json:"body"`
	ToAgentIDs []string `json:"to_agent_ids,omitempty"`
}

type ItemCommentReply struct {
	AgentID   string `json:"agent_id"`
	AgentName string `json:"agent_name"`
	Status    string `json:"status" enum:"pending,running,waiting,completed,failed,cancelled"`
	MessageID string `json:"message_id,omitempty"`
	Body      string `json:"body,omitempty"`
	Error     string `json:"error,omitempty"`
	CreatedAt int64  `json:"created_at,omitempty"`
}

type ItemUpdate struct {
	Kind                  string             `json:"kind" enum:"update,comment"`
	AuthorName            string             `json:"author_name,omitempty"`
	ConversationMessageID string             `json:"conversation_message_id,omitempty"`
	Replies               []ItemCommentReply `json:"replies,omitempty"`
	WorkspaceID           string             `json:"workspace_id,omitempty"`
	ID                    string             `json:"update_id"`
	Seq                   int64              `json:"seq"`
	Summary               string             `json:"summary"`
	PublishedBy           string             `json:"published_by"`
	UpdatedBy             string             `json:"updated_by"`
	PublishedAt           int64              `json:"published_at"`
	UpdatedAt             int64              `json:"updated_at"`
	Sources               []ItemUpdateSource `json:"sources" nullable:"false"`
}

type ItemUpdatePage struct {
	Items      []ItemUpdate `json:"items" nullable:"false"`
	NextCursor int64        `json:"next_cursor,omitempty"`
}

func (c *Client) CreateItem(ctx context.Context, request CreateItemRequest) (out ItemDetail, err error) {
	err = c.do(ctx, "", "POST", "/api/items", request, &out)
	return
}

func (c *Client) BindItem(ctx context.Context, id int64, request BindItemConversation) (out ItemDetail, err error) {
	err = c.do(ctx, "", "PUT", fmt.Sprintf("/api/items/%d/conversation", id), request, &out)
	return
}

func (c *Client) GetItem(ctx context.Context, id int64) (out ItemDetail, err error) {
	err = c.do(ctx, "", "GET", fmt.Sprintf("/api/items/%d", id), nil, &out)
	return
}

func (c *Client) GetItemVersion(ctx context.Context, id, version int64) (out ItemVersion, err error) {
	err = c.do(ctx, "", "GET", fmt.Sprintf("/api/items/%d/versions/%d", id, version), nil, &out)
	return
}

func (c *Client) ListItemVersions(ctx context.Context, id, before int64) (out ItemVersionPage, err error) {
	err = c.do(ctx, "", "GET", fmt.Sprintf("/api/items/%d/versions?before=%d", id, before), nil, &out)
	return
}

func (c *Client) EditItemBody(ctx context.Context, id int64, input ItemBodyRequest) (out ItemVersion, err error) {
	err = c.do(ctx, "", "PATCH", fmt.Sprintf("/api/items/%d/body", id), input, &out)
	return
}

func (c *Client) CreateItemComment(ctx context.Context, itemID int64, request CreateItemCommentRequest) (out ItemUpdate, err error) {
	err = c.do(ctx, "", "POST", fmt.Sprintf("/api/items/%d/comments", itemID), request, &out)
	return
}

func (c *Client) ListItemUpdates(ctx context.Context, id, before int64) (out ItemUpdatePage, err error) {
	err = c.do(ctx, "", "GET", fmt.Sprintf("/api/items/%d/updates?before=%d", id, before), nil, &out)
	return
}

func (c *Client) PublishItemUpdate(ctx context.Context, id int64, updateID string, input ItemUpdateRequest) (out ItemUpdate, err error) {
	path := fmt.Sprintf("/api/items/%d/updates", id)
	method := "POST"
	if updateID != "" {
		path += "/" + url.PathEscape(updateID)
		method = "PATCH"
	}
	err = c.do(ctx, "", method, path, input, &out)
	return
}

func (c *Client) GetConversationItem(ctx context.Context, id string) (out ItemDetail, err error) {
	err = c.do(ctx, "", "GET", "/api/conversations/"+url.PathEscape(id)+"/item", nil, &out)
	return
}

func (c *Client) ListItemMessages(ctx context.Context, id int64) (out []ItemUpdateSource, err error) {
	err = c.do(ctx, "", "GET", fmt.Sprintf("/api/items/%d/messages", id), nil, &out)
	return
}
