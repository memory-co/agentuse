package channel

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/memory-co/agentuse/internal/workspace"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/memory-co/agentuse/server/internal/service/conversation"
)

type connectionState struct {
	version int64
	phase   string
	cancel  context.CancelFunc
}

func (s *Service) state(row models.Channel) string {
	if !row.Enabled {
		return "disabled"
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.states[row.ID]
	if !ok || v.version != row.UpdatedAt {
		return "connecting"
	}
	return v.phase
}

func (s *Service) refresh() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

type stream struct {
	app, secret string
	rules       Rules
	ready       func()
	receive     func(conversation.ChannelMessage) error
}
type listener func(context.Context, stream) error

func (s *Service) Run(ctx context.Context) {
	s.run(ctx, map[string]listener{"feishu": listenFeishu, "dingtalk": listenDingTalk})
}

func (s *Service) run(ctx context.Context, adapters map[string]listener) {
	var wg sync.WaitGroup
	tick := time.NewTicker(30 * time.Second)
	defer tick.Stop()
	defer func() {
		wg.Wait()
		s.mu.Lock()
		clear(s.states)
		s.mu.Unlock()
	}()
	for ctx.Err() == nil {
		var rows []models.Channel
		err := s.DB.Connection().WithContext(ctx).Where("enabled=?", true).Find(&rows).Error
		if err == nil {
			s.mu.Lock()
			live := make(map[string]bool, len(rows))
			for _, row := range rows {
				live[row.ID] = true
				if prev, ok := s.states[row.ID]; ok {
					if prev.version == row.UpdatedAt {
						continue
					}
					prev.cancel()
				}
				child, cancel := context.WithCancel(ctx)
				s.states[row.ID] = connectionState{row.UpdatedAt, "connecting", cancel}
				wg.Go(func() { s.listen(child, row, adapters[row.Platform]) })
			}
			for id, old := range s.states {
				if !live[id] {
					old.cancel()
					delete(s.states, id)
				}
			}
			s.mu.Unlock()
		}
		select {
		case <-ctx.Done():
			return
		case <-s.wake:
		case <-tick.C:
		}
	}
}

func (s *Service) listen(ctx context.Context, row models.Channel, connect listener) {
	ctx = workspace.WithID(ctx, row.Namespace)
	mark := func(phase string) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if v, ok := s.states[row.ID]; ok && v.version == row.UpdatedAt {
			v.phase = phase
			s.states[row.ID] = v
		}
	}
	secret, err := s.secrets.Open(nil, nil, row.Credentials, aad(row))
	var rules Rules
	if err != nil || connect == nil || json.Unmarshal([]byte(row.SyncRules), &rules) != nil {
		mark("invalid")
		return
	}
	receive := func(msg conversation.ChannelMessage) error {
		// Unrelated groups should never take the metadata write lock.
		switch rules.match(msg.ChatType, msg.ChatID, msg.ChatName) {
		case excluded:
			return nil
		case needName:
			mark("name_unavailable")
			return errors.New("group name required by channel rules")
		}
		err := s.Receive(ctx, row.ID, row.UpdatedAt, msg)
		if err != nil {
			mark("sync_error")
		} else {
			mark("connected")
		}
		return err
	}
	active := stream{app: row.AppID, secret: string(secret), rules: rules, ready: func() { mark("connected") }, receive: receive}
	delay := time.Second
	for ctx.Err() == nil {
		// Never expose SDK error bodies, access tokens or connection URLs.
		start := time.Now()
		_ = connect(ctx, active)
		if ctx.Err() != nil {
			return
		}
		mark("retrying")
		if time.Since(start) > time.Minute {
			delay = time.Second
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
		delay = min(2*delay, time.Minute)
	}
}
