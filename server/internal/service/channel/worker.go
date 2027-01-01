package channel

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"sync"
	"time"

	"github.com/memory-co/agentuse/internal/workspace"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/memory-co/agentuse/server/internal/service/conversation"
	"github.com/memory-co/agentuse/server/internal/service/node"
)

type stream struct {
	app, secret string
	rules       Rules
	ready       func()
	receive     func(conversation.ChannelMessage) error
}
type listener func(context.Context, stream) error

// The private pipe carries one configuration followed by acknowledgements.
// The child cannot supply a target channel, namespace, user or generation.
type workerConfig struct {
	ID, Platform, AppID, Secret string
	Rules                       Rules
}
type event struct {
	State   string                       `json:"state,omitempty"`
	Message *conversation.ChannelMessage `json:"message,omitempty"`
}

func (s *Service) ServeProcess(ctx context.Context, n models.Node, events io.Reader, commands io.Writer, mark func(string)) error {
	db := s.DB.Connection().WithContext(ctx)
	ref := n.Status.Process
	var row models.Channel
	if err := db.Where("namespace=? AND node_id=? AND id=?", workspace.ID(ctx), n.ID, ref.ID).Take(&row).Error; err != nil {
		return err
	}
	current, err := node.ProcessIn(ctx, db, n.ID, "channel", row.ID)
	if err != nil || current.Status.Generation != n.Status.Generation || node.Spec(current).DesiredState != "Running" {
		return database.ErrResourceConflict
	}
	var owner sdk.User
	if err := database.WorkspaceUsers(ctx, db).Where("u.id=?", row.CreatedBy).Take(&owner).Error; err != nil || !owner.IsAdmin() {
		return errors.New("channel owner unavailable")
	}
	secret, err := s.secrets.Open(nil, nil, row.Credentials, aad(row))
	if err != nil {
		return node.ErrProcessConfiguration
	}
	cfg := workerConfig{ID: row.ID, Platform: row.Platform, AppID: row.AppID, Secret: string(secret)}
	if err := json.Unmarshal([]byte(row.SyncRules), &cfg.Rules); err != nil || cfg.Rules.validate() != nil {
		return node.ErrProcessConfiguration
	}
	enc, dec := json.NewEncoder(commands), json.NewDecoder(events)
	if err := enc.Encode(cfg); err != nil {
		return err
	}
	version := resourceVersion(row, n)
	mark("connecting")
	for {
		var e event
		if err := dec.Decode(&e); err != nil {
			return err
		}
		if e.Message != nil {
			// Only acknowledge successful delivery after the transaction commits.
			err := s.Receive(ctx, row.ID, version, *e.Message)
			if err != nil {
				mark("sync_error")
			} else {
				mark("connected")
			}
			if err := enc.Encode(err == nil); err != nil {
				return err
			}
			continue
		}
		switch e.State {
		case "connecting", "connected", "retrying", "name_unavailable":
			mark(e.State)
		default:
			return errors.New("invalid channel event")
		}
	}
}

// RunWorker runs only in the child. Closing stdin terminates the worker even
// if the parent died without sending a shutdown command.
func RunWorker(id string, commands io.Reader, events io.Writer) error {
	return runWorker(id, commands, events, map[string]listener{"feishu": listenFeishu, "dingtalk": listenDingTalk})
}

func runWorker(id string, commands io.Reader, events io.Writer, adapters map[string]listener) error {
	var cfg workerConfig
	dec := json.NewDecoder(commands)
	if err := dec.Decode(&cfg); err != nil || cfg.ID != id || cfg.Secret == "" || cfg.AppID == "" || adapters[cfg.Platform] == nil || cfg.Rules.validate() != nil {
		return errors.New("invalid channel configuration")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	acks := make(chan bool)
	go func() {
		defer cancel()
		for {
			var ok bool
			if dec.Decode(&ok) != nil {
				return
			}
			select {
			case acks <- ok:
			case <-ctx.Done():
				return
			}
		}
	}()
	// Feishu can deliver events concurrently. Keep each send and its reply
	// together so one event never receives another event's acknowledgement.
	var pipe sync.Mutex
	enc := json.NewEncoder(events)
	send := func(e event) error {
		pipe.Lock()
		defer pipe.Unlock()
		if err := enc.Encode(e); err != nil {
			cancel()
			return err
		}
		if e.Message == nil {
			return nil
		}
		select {
		case ok := <-acks:
			if !ok {
				return errors.New("message rejected")
			}
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	mark := func(state string) { _ = send(event{State: state}) }
	active := stream{app: cfg.AppID, secret: cfg.Secret, rules: cfg.Rules, ready: func() { mark("connected") }, receive: func(m conversation.ChannelMessage) error {
		switch cfg.Rules.match(m.ChatType, m.ChatID, m.ChatName) {
		case excluded:
			return nil
		case needName:
			mark("name_unavailable")
			return errors.New("group name required by channel rules")
		}
		return send(event{Message: &m})
	}}
	delay := time.Second
	for ctx.Err() == nil {
		start := time.Now()
		_ = adapters[cfg.Platform](ctx, active)
		if ctx.Err() != nil {
			break
		}
		mark("retrying")
		if time.Since(start) > time.Minute {
			delay = time.Second
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(delay):
		}
		delay = min(delay*2, time.Minute)
	}
	return nil
}
