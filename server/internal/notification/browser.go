// Package notification distributes change hints without querying business data.
package notification

import (
	"sync"

	"github.com/memory-co/agentuse/internal/workspace"
)

// Change invalidates a resource; it never contains message content or credentials.
type Change struct {
	WorkspaceID          string `json:"workspace_id,omitempty"`
	Resource             string `json:"resource"`
	ID                   string `json:"id,omitempty"`
	ParentConversationID string `json:"parent_conversation_id,omitempty"`
	IssueID              int64  `json:"issue_id,omitempty"`
	DetailOnly           bool   `json:"detail_only,omitempty"`
}

type Subscription struct {
	Wake        chan struct{}
	mu          sync.Mutex
	pending     map[string]Change
	userID      string
	workspaceID string
	admin       bool
}

type Broker struct {
	mu          sync.Mutex
	subscribers map[*Subscription]struct{}
}

func (b *Broker) Subscribe(userID string, admin bool) (*Subscription, func()) {
	return b.SubscribeWorkspace(workspace.DefaultID, userID, admin)
}

func (b *Broker) SubscribeWorkspace(id, userID string, admin bool) (*Subscription, func()) {
	sub := &Subscription{workspaceID: id, Wake: make(chan struct{}, 1), pending: map[string]Change{}, userID: userID, admin: admin}
	b.mu.Lock()
	if b.subscribers == nil {
		b.subscribers = map[*Subscription]struct{}{}
	}
	b.subscribers[sub] = struct{}{}
	b.mu.Unlock()
	return sub, func() { b.mu.Lock(); delete(b.subscribers, sub); b.mu.Unlock() }
}
func (sub *Subscription) Drain() []Change {
	sub.mu.Lock()
	defer sub.mu.Unlock()
	out := make([]Change, 0, len(sub.pending))
	for _, change := range sub.pending {
		out = append(out, change)
	}
	clear(sub.pending)
	return out
}
func (b *Broker) HasSubscribers() bool {
	if b == nil {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.subscribers) > 0
}

// Publish is visible to admins and the supplied owners. No owners means admin-only.
// The caller determines the audience after its business transaction commits.
func (b *Broker) Publish(change Change, owners ...string) {
	b.publish(change, false, true, owners)
}

func (b *Broker) PublishUser(change Change, user string) {
	b.PublishUsers(change, user)
}

// PublishUsers sends a change only to the specified users, without implicit admin access.
func (b *Broker) PublishUsers(change Change, users ...string) {
	b.publish(change, false, false, users)
}

func (b *Broker) PublishWorkspace(change Change) {
	b.publish(change, true, true, nil)
}

func (b *Broker) publish(change Change, wholeWorkspace, includeAdmins bool, owners []string) {
	if b == nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if change.WorkspaceID == "" {
		change.WorkspaceID = workspace.DefaultID
	}
	for sub := range b.subscribers {
		if sub.workspaceID != change.WorkspaceID {
			continue
		}
		allowed := wholeWorkspace || (includeAdmins && sub.admin)
		for _, owner := range owners {
			if owner == sub.userID {
				allowed = true
			}
		}
		if !allowed {
			continue
		}
		sub.mu.Lock()
		if _, reset := sub.pending["reset"]; !reset {
			key := change.Resource + ":" + change.ID
			if previous, exists := sub.pending[key]; exists {
				if !change.DetailOnly || previous.DetailOnly {
					sub.pending[key] = change
				}
			} else if len(sub.pending) >= 128 {
				clear(sub.pending)
				sub.pending["reset"] = Change{Resource: "reset"}
			} else {
				sub.pending[key] = change
			}
		}
		sub.mu.Unlock()
		select {
		case sub.Wake <- struct{}{}:
		default:
		}
	}
}
