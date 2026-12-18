package catalog

import (
	"context"
	"encoding/json"
	"sort"
	"time"

	"gorm.io/gorm"

	"github.com/memory-co/agentuse/internal/workspace"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
)

type Service struct {
	DB  *gorm.DB
	Now func() time.Time
}

const day = 86400
const overviewDays = 26 * 7

func boundedDay(now time.Time) int64 { return now.Unix() / day * day }

func sum(target **int64, value *int64) {
	if value == nil {
		return
	}
	if *target == nil {
		*target = new(int64)
	}
	**target += *value
}

type report struct {
	harness, agent, status string
	mine                   bool
	time                   int64
	model                  string
	usage                  *sdk.RunUsage
}

// Result summaries contain model and usage. Personal usage follows execution ownership.
func (s *Service) reports(ctx context.Context, user sdk.User, since int64, personal bool, read func(report)) error {
	query := s.DB.WithContext(ctx).Model(&models.Run{}).
		Select("v2_runs.harness,v2_runs.agent_id,v2_runs.status,v2_runs.updated_at,c.user_id,c.created_by,"+database.RunResultSummary(s.DB)).
		Joins("JOIN v2_conversations c ON c.id=v2_runs.conversation_id AND c.namespace=v2_runs.namespace").
		Where("v2_runs.namespace=? AND v2_runs.updated_at>=? AND v2_runs.result IS NOT NULL", workspace.ID(ctx), since)
	if personal || !user.IsAdmin() {
		query = query.Where("(c.user_id=? OR c.created_by=?)", user.ID, user.ID)
	}
	rows, err := query.Rows()
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var row report
		var owner, creator string
		var data []byte
		if err := rows.Scan(&row.harness, &row.agent, &row.status, &row.time, &owner, &creator, &data); err != nil {
			return err
		}
		var payload struct {
			Model string        `json:"model"`
			Usage *sdk.RunUsage `json:"usage"`
		}
		if err := json.Unmarshal(data, &payload); err != nil {
			return err
		}
		row.mine = owner == user.ID || creator == user.ID
		row.model, row.usage = payload.Model, payload.Usage
		read(row)
	}
	return rows.Err()
}

func (s *Service) Overview(ctx context.Context, user sdk.User) (sdk.ExploreOverview, error) {
	result := sdk.ExploreOverview{Conversations: map[string]int64{}, Activity: make([]sdk.TokenActivity, overviewDays)}
	var counts []struct {
		Status string
		Count  int64
	}
	err := s.DB.WithContext(ctx).Table("v2_conversations").Select("status,COUNT(*) AS count").
		Where("namespace=? AND parent_conversation_id IS NULL", workspace.ID(ctx)).
		Where(database.ConversationMembership, user.ID).
		Group("status").Scan(&counts).Error
	if err != nil {
		return result, err
	}
	for _, count := range counts {
		result.Conversations[count.Status] = count.Count
	}
	start := boundedDay(s.Now()) - (overviewDays-1)*day
	for i := range result.Activity {
		result.Activity[i].Day = start + int64(i)*day
	}
	err = s.reports(ctx, user, start, true, func(row report) {
		index := int((row.time - start) / day)
		if index < 0 || index >= len(result.Activity) || row.usage == nil {
			return
		}
		sum(&result.Activity[index].Input, row.usage.InputTokens)
		sum(&result.Activity[index].Output, row.usage.OutputTokens)
	})
	return result, err
}

func (s *Service) Models(ctx context.Context, user sdk.User) ([]sdk.ModelUsage, error) {
	type group struct {
		item   sdk.ModelUsage
		agents map[string]bool
	}
	groups := map[[2]string]*group{}
	err := s.reports(ctx, user, boundedDay(s.Now())-6*day, false, func(row report) {
		if row.model == "" {
			return
		}
		key := [2]string{row.model, row.harness}
		entry := groups[key]
		if entry == nil {
			entry = &group{item: sdk.ModelUsage{Model: row.model, Harness: row.harness, Agents: []string{}}, agents: map[string]bool{}}
			groups[key] = entry
		}
		entry.item.Runs++
		entry.item.Mine = entry.item.Mine || row.mine
		if !entry.agents[row.agent] {
			entry.agents[row.agent] = true
			entry.item.Agents = append(entry.item.Agents, row.agent)
		}
		if row.status == "failed" {
			entry.item.Failures++
			entry.item.LastFailed = max(entry.item.LastFailed, row.time)
		}
		if row.usage != nil {
			sum(&entry.item.Usage.InputTokens, row.usage.InputTokens)
			sum(&entry.item.Usage.OutputTokens, row.usage.OutputTokens)
			sum(&entry.item.Usage.CacheReadTokens, row.usage.CacheReadTokens)
			sum(&entry.item.Usage.CacheWriteTokens, row.usage.CacheWriteTokens)
		}
	})
	result := make([]sdk.ModelUsage, 0, len(groups))
	for _, group := range groups {
		sort.Strings(group.item.Agents)
		result = append(result, group.item)
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Model == result[j].Model {
			return result[i].Harness < result[j].Harness
		}
		return result[i].Model < result[j].Model
	})
	return result, err
}
