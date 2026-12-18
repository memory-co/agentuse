package operation

import (
	"context"
	"encoding/json"
	"errors"
	"gorm.io/gorm"
	"testing"
	"time"

	"github.com/memory-co/agentuse/internal/access"
	"github.com/memory-co/agentuse/internal/workspace"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
)

type tickets map[string]access.Principal

func (v tickets) AccessForRequestIn(_ context.Context, _ *gorm.DB, token string) (access.Principal, error) {
	if p, ok := v[token]; ok {
		return p, nil
	}
	return access.Principal{}, access.ErrAccess
}

func TestOperationActorsAndLifecycle(t *testing.T) {
	store, err := database.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	db := store.Connection()
	ctx := workspace.WithID(context.Background(), "demo")
	user := sdk.User{ID: "owner"}
	parent, manager := "P", "manager"
	runs := tickets{}
	s := Service{Runs: runs, Now: time.Now}
	for _, c := range []models.Conversation{
		{ID: "P", Mode: "collaborative"}, {ID: "C", Mode: "single", ParentConversationID: &parent, ParentAgentID: &manager}, {ID: "single", Mode: "single"},
	} {
		c.WorkspaceID, c.UserID = "demo", user.ID
		if err := db.Create(&c).Error; err != nil {
			t.Fatal(err)
		}
		runs[c.ID] = access.Principal{UserID: user.ID, RunID: "run-" + c.ID, Claims: access.Claims{WorkspaceID: "demo", ConversationID: c.ID, AgentID: "agent-" + c.ID}}
	}
	for _, tc := range []struct{ token, coordinator, executor string }{{"P", "P", ""}, {"C", "P", "C"}, {"single", "", "single"}, {"", "", ""}} {
		t.Run("actor-"+tc.token, func(t *testing.T) {
			req := Input{ResourceType: "ingress", ResourceID: "route", Action: "open", IdempotencyKey: "key-" + tc.token, Request: json.RawMessage(`{"version":1,"port":80}`)}
			caller := access.WithCredential(ctx, tc.token)
			op, err := s.Begin(caller, db, user, req)
			if err != nil {
				t.Fatal(err)
			}
			if op.CoordinatorConversationID != tc.coordinator || op.ExecutorConversationID != tc.executor {
				t.Fatal(op)
			}
			if tc.token == "" {
				if op.ActorType != "user" || op.ActorID != user.ID || op.RunID != "" {
					t.Fatal(op)
				}
			} else if op.ActorType != "agent" || op.ActorID != "agent-"+tc.token || op.RunID != "run-"+tc.token {
				t.Fatal(op)
			}
			if err := s.Start(workspace.WithID(ctx, "other"), db, op.ID); !errors.Is(err, ErrState) {
				t.Fatal(err)
			}
			if err := s.Start(ctx, db, op.ID); err != nil {
				t.Fatal(err)
			}
			if err := s.Start(ctx, db, op.ID); !errors.Is(err, ErrState) {
				t.Fatal(err)
			}
			if err := s.Finish(ctx, db, op.ID, json.RawMessage(`{"ok":true}`), ""); err != nil {
				t.Fatal(err)
			}
			if err := s.Finish(ctx, db, op.ID, nil, "other"); !errors.Is(err, ErrState) {
				t.Fatal(err)
			}
			req.Request = json.RawMessage(`{"port":80, "version":1}`)
			replay, err := s.Begin(caller, db, user, req)
			if err != nil || replay.ID != op.ID || replay.Status != "succeeded" || replay.FinishedAt == nil || replay.Result == nil {
				t.Fatal(replay, err)
			}
			req.Action = "close"
			if _, err := s.Begin(caller, db, user, req); !errors.Is(err, ErrConflict) {
				t.Fatal(err)
			}
		})
	}
	req := Input{ResourceType: "ingress", ResourceID: "route", Action: "expire", IdempotencyKey: "expire"}
	invalid := access.WithCredential(ctx, "invalid")
	if _, err := s.Begin(invalid, db, user, req); !errors.Is(err, access.ErrAccess) {
		t.Fatal(err)
	}
	if _, err := s.BeginSystem(invalid, db, "ttl-controller", req); !errors.Is(err, access.ErrAccess) {
		t.Fatal(err)
	}
	if _, err := s.Begin(access.WithCredential(workspace.WithID(ctx, "other"), "C"), db, user, req); !errors.Is(err, access.ErrAccess) {
		t.Fatal(err)
	}
	op, err := s.BeginSystem(ctx, db, "ttl-controller", req)
	if err != nil || op.ActorID != "ttl-controller" || op.ActorType != "system" || op.RunID != "" || op.CoordinatorConversationID != "" || op.ExecutorConversationID != "" {
		t.Fatal(op, err)
	}
	if _, err := s.Begin(ctx, db, user, req); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	if err := s.Start(ctx, db, op.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.Finish(ctx, db, op.ID, nil, "timeout"); err != nil {
		t.Fatal(err)
	}
	if ops, err := s.History(ctx, db, "ingress", "route", 10); err != nil || len(ops) != 5 {
		t.Fatal(ops, err)
	}
	if ops, err := s.History(workspace.WithID(ctx, "other"), db, "ingress", "route", 10); err != nil || len(ops) != 0 {
		t.Fatal(ops, err)
	}
}
