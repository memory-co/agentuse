package catalog

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/memory-co/agentuse/internal/workspace"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"gorm.io/gorm"
)

var ErrInvalid = errors.New("invalid catalog entry")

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

// Result summaries contain model/usage only. Access uses the same workspace
// and owner/creator rules as the conversation detail APIs.
func (s *Service) reports(ctx context.Context, user sdk.User, since int64, personal bool, read func(report)) error {
	query := "SELECT runs.harness,runs.agent_id,runs.status,runs.updated_at,c.user_id,c.created_by," + database.RunResultSummary(s.DB) +
		" FROM runs JOIN conversations c ON c.id=runs.conversation_id AND c.workspace_id=runs.workspace_id WHERE runs.workspace_id=? AND runs.updated_at>=? AND runs.result IS NOT NULL"
	args := []any{workspace.ID(ctx), since}
	if personal || !user.IsAdmin() {
		query += " AND (c.user_id=? OR c.created_by=?)"
		args = append(args, user.ID, user.ID)
	}
	rows, err := database.Rows(ctx, s.DB, query, args...)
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
	err := s.DB.WithContext(ctx).Table("conversations").Select("status,COUNT(*) AS count").
		Where("workspace_id=? AND parent_conversation_id IS NULL AND (user_id=? OR created_by=?)", workspace.ID(ctx), user.ID, user.ID).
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

func (s *Service) Assets(ctx context.Context, user sdk.User) ([]sdk.AssetReference, error) {
	result := []sdk.AssetReference{}
	query := s.DB.WithContext(ctx).Table("asset_references a").
		Select("a.id,a.kind,a.name,a.owner,a.url,a.conversation_id,a.attachment_id,a.created_at,COALESCE(f.filename,'') AS filename").
		Joins("LEFT JOIN conversations c ON a.conversation_id=c.id AND a.workspace_id=c.workspace_id").
		Joins("LEFT JOIN file_use f ON f.id=a.attachment_id AND f.scope_kind='conversation' AND f.scope_id=c.id AND f.workspace_id=a.workspace_id AND f.file_sha256 IS NOT NULL").
		Where("a.workspace_id=?", workspace.ID(ctx))
	if user.IsAdmin() {
		query = query.Where("(a.kind='repository' OR f.id IS NOT NULL)")
	} else {
		query = query.Where("(a.kind='repository' OR (f.id IS NOT NULL AND (c.user_id=? OR c.created_by=?)))", user.ID, user.ID)
	}
	err := query.Order("a.created_at DESC,a.id DESC").Scan(&result).Error
	return result, err
}

func (s *Service) AddAsset(ctx context.Context, user sdk.User, input sdk.CreateAssetReference) (sdk.AssetReference, error) {
	item := sdk.AssetReference{ID: uuid.NewString(), Kind: input.Kind, Name: strings.TrimSpace(input.Name), Owner: user.ID, CreatedAt: s.Now().Unix()}
	tx, err := database.Begin(ctx, s.DB)
	if err != nil {
		return item, err
	}
	defer tx.Rollback()
	switch input.Kind {
	case "repository":
		value, err := url.Parse(strings.TrimSpace(input.URL))
		if err != nil || value.Hostname() == "" || value.User != nil || (value.Scheme != "https" && value.Scheme != "http") || len(input.URL) > 4096 || input.ConversationID != "" || input.AttachmentID != "" {
			return item, ErrInvalid
		}
		item.URL = value.String()
	case "artifact":
		if input.URL != "" {
			return item, ErrInvalid
		}
		query := tx.WithContext(ctx).Table("file_use f").Select("f.filename").
			Joins("JOIN conversations c ON c.id=f.scope_id AND c.workspace_id=f.workspace_id").
			Where("f.workspace_id=? AND f.scope_id=? AND f.id=? AND f.scope_kind='conversation' AND f.file_sha256 IS NOT NULL", workspace.ID(ctx), input.ConversationID, input.AttachmentID)
		if !user.IsAdmin() {
			query = query.Where("(c.user_id=? OR c.created_by=?)", user.ID, user.ID)
		}
		if err := query.Row().Scan(&item.Filename); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return item, database.ErrNotFound
			}
			return item, err
		}
		item.ConversationID, item.AttachmentID = input.ConversationID, input.AttachmentID
		if item.Name == "" {
			item.Name = item.Filename
		}
	default:
		return item, ErrInvalid
	}
	if item.Name == "" || utf8.RuneCountInString(item.Name) > 191 {
		return item, ErrInvalid
	}
	row := models.AssetReference{ID: item.ID, WorkspaceID: workspace.ID(ctx), Kind: item.Kind, Name: item.Name, Owner: item.Owner, URL: models.Text(item.URL), ConversationID: item.ConversationID, AttachmentID: item.AttachmentID, CreatedAt: item.CreatedAt}
	if err := tx.WithContext(ctx).Create(&row).Error; err != nil {
		return item, err
	}
	return item, tx.Commit().Error
}

func (s *Service) DropAsset(ctx context.Context, user sdk.User, id string) error {
	query := s.DB.WithContext(ctx).Where("workspace_id=? AND id=?", workspace.ID(ctx), id)
	if !user.IsAdmin() {
		query = query.Where("owner=?", user.ID)
	}
	result := query.Delete(&models.AssetReference{})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return database.ErrNotFound
	}
	return nil
}

func (s *Service) ReferencesAttachment(ctx context.Context, tx *gorm.DB, conversation, id string) (bool, error) {
	var count int64
	err := tx.WithContext(ctx).Model(&models.AssetReference{}).
		Where("workspace_id=? AND conversation_id=? AND attachment_id=?", workspace.ID(ctx), conversation, id).
		Count(&count).Error
	return count > 0, err
}

func (s *Service) RemoveConversationAssets(ctx context.Context, tx *gorm.DB, conversation string) error {
	return tx.WithContext(ctx).
		Where("workspace_id=? AND conversation_id=?", workspace.ID(ctx), conversation).
		Delete(&models.AssetReference{}).Error
}
