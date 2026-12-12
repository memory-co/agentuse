package run

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/google/uuid"
	"github.com/memory-co/agentuse/client/internal/fileutil"
	"github.com/memory-co/agentuse/client/internal/service/endpoint"
	sdk "github.com/memory-co/agentuse/sdk/golang"
)

// ConversationInfo is also available during preparation, before native acceptance.
func (c *ExecutionContext) ConversationInfo(ctx context.Context) (*sdk.ConversationDetail, error) {
	if c.EndpointID == endpoint.LocalID {
		return nil, fmt.Errorf("本地调试没有 Server conversation")
	}
	client, err := c.client()
	if err != nil {
		return nil, err
	}
	return client.GetConversation(ctx, "", c.ConversationID)
}

// ConversationClient waits only for the read-only source check. Mutation requests
// are never retried blindly when their outcome is unknown.
func (c *ExecutionContext) ConversationClient(ctx context.Context) (*sdk.Client, error) {
	client, err := c.executionSourceClient()
	if err != nil {
		return nil, err
	}
	_, err = waitForExecutionRead(ctx, func() (*sdk.ConversationDetail, error) {
		return client.GetConversation(ctx, "", c.ConversationID)
	})
	return client, err
}

// PlanClient verifies the manager against its own plan without fetching chat history.
// As with other context commands, only the initial read can be retried.
func (c *ExecutionContext) PlanClient(ctx context.Context) (*sdk.Client, sdk.CoordinationPlan, error) {
	client, err := c.executionSourceClient()
	if err != nil {
		return nil, sdk.CoordinationPlan{}, err
	}
	plan, err := waitForExecutionRead(ctx, func() (sdk.CoordinationPlan, error) {
		return client.GetCoordinationPlan(ctx, c.ConversationID)
	})
	return client, plan, err
}

func (c *ExecutionContext) IssueClient(ctx context.Context) (*sdk.Client, sdk.IssueDetail, error) {
	client, err := c.executionSourceClient()
	if err != nil {
		return nil, sdk.IssueDetail{}, err
	}
	detail, err := waitForExecutionRead(ctx, func() (sdk.IssueDetail, error) {
		return client.GetConversationIssue(ctx, c.ConversationID)
	})
	return client, detail, err
}

func (c *ExecutionContext) executionSourceClient() (*sdk.Client, error) {
	if c.EndpointID == endpoint.LocalID {
		return nil, fmt.Errorf("本地调试没有 Server，无法协调 conversation")
	}
	if c.RunID == "" {
		return nil, fmt.Errorf("协作命令需要实际执行的 run")
	}
	client, err := c.client()
	if err != nil {
		return nil, err
	}
	client.Source = &sdk.ConversationSource{ConversationID: c.ConversationID, AgentID: c.AgentID, SessionID: c.SessionID, RunID: c.RunID}
	return client, nil
}

func waitForExecutionRead[T any](ctx context.Context, read func() (T, error)) (T, error) {
	deadline := time.Now().Add(3 * time.Second)
	for {
		result, err := read()
		if err == nil {
			return result, nil
		}
		var apiErr *sdk.Error
		if !errors.As(err, &apiErr) || apiErr.Status != 403 || time.Now().After(deadline) {
			return result, err
		}
		select {
		case <-ctx.Done():
			return result, ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// RelatedFiles keeps namespaces separate and downloads into an isolated directory.
// The Server remains authoritative about the allowed parent/child relationship.
func (c *ExecutionContext) RelatedFiles(ctx context.Context, target string) (*ExecutionContext, error) {
	client, err := c.ConversationClient(ctx)
	if err != nil {
		return nil, err
	}
	if target == "parent" {
		d, e := client.GetConversation(ctx, "", c.ConversationID)
		if e != nil {
			return nil, e
		}
		target = d.Conversation.ParentConversationID
	}
	if uuid.Validate(target) != nil {
		return nil, fmt.Errorf("需要相关 conversation ID 或 parent")
	}
	if target == c.ConversationID {
		return c, nil
	}
	workspace, err := fileutil.SafePath(c.Workspace, ".context", "conversations", target)
	if err != nil {
		return nil, err
	}
	out := *c
	out.ConversationID = target
	out.Workspace = filepath.Clean(workspace)
	out.fileSource = client.Source
	return &out, nil
}
