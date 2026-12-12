package agentuse

import (
	"context"
	"fmt"
	"net/url"

	"github.com/google/uuid"
)

type Issue struct {
	Tags           []ItemTag `json:"tags" nullable:"false"`
	Owner          string    `json:"owner,omitempty"`
	CreatedBy      string    `json:"created_by"`
	Execution      string    `json:"execution,omitempty" enum:"idle,pending,running,waiting,resolved"`
	WorkspaceID    string    `json:"workspace_id,omitempty"`
	ID             int64     `json:"issue_id"`
	ConversationID string    `json:"conversation_id,omitempty"`
	Title          string    `json:"title"`
	Status         string    `json:"status" enum:"open,closed"`
	Version        int64     `json:"version"`
	CreatedAt      int64     `json:"created_at"`
	UpdatedAt      int64     `json:"updated_at"`
}

type IssuePage struct {
	Items      []Issue `json:"items" nullable:"false"`
	NextCursor int64   `json:"next_cursor,omitempty"`
}

type IssueDetail struct {
	Issue Issue        `json:"issue"`
	Body  IssueVersion `json:"body"`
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
	err = c.do(ctx, "", "GET", "/api/issues/tags", nil, &out)
	return
}

func (c *Client) AddItemTag(ctx context.Context, itemID int64, name string) (out ItemTag, err error) {
	err = c.do(ctx, "", "PUT", fmt.Sprintf("/api/issues/%d/tags", itemID), AddItemTagRequest{Name: name}, &out)
	return
}

func (c *Client) RemoveItemTag(ctx context.Context, itemID int64, tagID string) error {
	return c.do(ctx, "", "DELETE", fmt.Sprintf("/api/issues/%d/tags/%s", itemID, url.PathEscape(tagID)), nil, nil)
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

type IssueVersion struct {
	WorkspaceID   string   `json:"workspace_id,omitempty"`
	Version       int64    `json:"version"`
	Body          string   `json:"body"`
	AuthorUserID  string   `json:"author_user_id,omitempty"`
	AuthorAgentID string   `json:"author_agent_id,omitempty"`
	CreatedAt     int64    `json:"created_at"`
	MessageIDs    []string `json:"message_ids" nullable:"false"`
}

type IssueVersionSummary struct {
	Version       int64  `json:"version"`
	AuthorUserID  string `json:"author_user_id,omitempty"`
	AuthorAgentID string `json:"author_agent_id,omitempty"`
	CreatedAt     int64  `json:"created_at"`
}

type IssueVersionPage struct {
	Items      []IssueVersionSummary `json:"items" nullable:"false"`
	NextCursor int64                 `json:"next_cursor,omitempty"`
}

type BindIssueConversation struct {
	ConversationID     string `json:"conversation_id,omitempty"`
	CreateConversation bool   `json:"create_conversation,omitempty"`
}

type CreateIssueRequest struct {
	ConversationID string `json:"conversation_id,omitempty"`
	Title          string `json:"title"`
	Body           string `json:"body,omitempty"`
}

type IssueBodyRequest struct {
	BaseVersion int64    `json:"base_version"`
	Body        string   `json:"body"`
	MessageIDs  []string `json:"message_ids,omitempty"`
}

type IssueUpdateRequest struct {
	Summary    string   `json:"summary"`
	MessageIDs []string `json:"message_ids"`
}

type IssueUpdateSource struct {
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

type IssueUpdate struct {
	Kind                  string              `json:"kind" enum:"update,comment"`
	AuthorName            string              `json:"author_name,omitempty"`
	ConversationMessageID string              `json:"conversation_message_id,omitempty"`
	Replies               []ItemCommentReply  `json:"replies,omitempty"`
	WorkspaceID           string              `json:"workspace_id,omitempty"`
	ID                    string              `json:"update_id"`
	Seq                   int64               `json:"seq"`
	Summary               string              `json:"summary"`
	PublishedBy           string              `json:"published_by"`
	UpdatedBy             string              `json:"updated_by"`
	PublishedAt           int64               `json:"published_at"`
	UpdatedAt             int64               `json:"updated_at"`
	Sources               []IssueUpdateSource `json:"sources" nullable:"false"`
}

type IssueUpdatePage struct {
	Items      []IssueUpdate `json:"items" nullable:"false"`
	NextCursor int64         `json:"next_cursor,omitempty"`
}

func (c *Client) CreateIssue(ctx context.Context, request CreateIssueRequest) (out IssueDetail, err error) {
	err = c.do(ctx, "", "POST", "/api/issues", request, &out)
	return
}

func (c *Client) BindIssue(ctx context.Context, id int64, request BindIssueConversation) (out IssueDetail, err error) {
	err = c.do(ctx, "", "PUT", fmt.Sprintf("/api/issues/%d/conversation", id), request, &out)
	return
}

func (c *Client) GetIssue(ctx context.Context, id int64) (out IssueDetail, err error) {
	err = c.do(ctx, "", "GET", fmt.Sprintf("/api/issues/%d", id), nil, &out)
	return
}

func (c *Client) GetIssueVersion(ctx context.Context, id, version int64) (out IssueVersion, err error) {
	err = c.do(ctx, "", "GET", fmt.Sprintf("/api/issues/%d/versions/%d", id, version), nil, &out)
	return
}

func (c *Client) ListIssueVersions(ctx context.Context, id, before int64) (out IssueVersionPage, err error) {
	err = c.do(ctx, "", "GET", fmt.Sprintf("/api/issues/%d/versions?before=%d", id, before), nil, &out)
	return
}

func (c *Client) EditIssueBody(ctx context.Context, id int64, input IssueBodyRequest) (out IssueVersion, err error) {
	err = c.do(ctx, "", "PATCH", fmt.Sprintf("/api/issues/%d/body", id), input, &out)
	return
}

func (c *Client) CreateItemComment(ctx context.Context, itemID int64, request CreateItemCommentRequest) (out IssueUpdate, err error) {
	err = c.do(ctx, "", "POST", fmt.Sprintf("/api/issues/%d/comments", itemID), request, &out)
	return
}

func (c *Client) ListIssueUpdates(ctx context.Context, id, before int64) (out IssueUpdatePage, err error) {
	err = c.do(ctx, "", "GET", fmt.Sprintf("/api/issues/%d/updates?before=%d", id, before), nil, &out)
	return
}

func (c *Client) PublishIssueUpdate(ctx context.Context, id int64, updateID string, input IssueUpdateRequest) (out IssueUpdate, err error) {
	path := fmt.Sprintf("/api/issues/%d/updates", id)
	method := "POST"
	if updateID != "" {
		path += "/" + url.PathEscape(updateID)
		method = "PATCH"
	}
	err = c.do(ctx, "", method, path, input, &out)
	return
}

func (c *Client) GetConversationIssue(ctx context.Context, id string) (out IssueDetail, err error) {
	err = c.do(ctx, "", "GET", "/api/conversations/"+url.PathEscape(id)+"/issue", nil, &out)
	return
}

func (c *Client) ListIssueMessages(ctx context.Context, id int64) (out []IssueUpdateSource, err error) {
	err = c.do(ctx, "", "GET", fmt.Sprintf("/api/issues/%d/messages", id), nil, &out)
	return
}
