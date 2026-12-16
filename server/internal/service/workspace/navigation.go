package workspace

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	scope "github.com/memory-co/agentuse/internal/workspace"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database/models"
)

func readNavigation(data *models.JSON) ([]sdk.NavigationAlias, error) {
	if data == nil {
		return nil, nil
	}
	var entries []sdk.NavigationAlias
	err := json.Unmarshal([]byte(*data), &entries)
	return entries, err
}

// The item code also identifies an API resource. Other aliases only affect web routes.
func setNavigation(record *models.Workspace, changes *[]sdk.NavigationAlias) ([]sdk.NavigationAlias, error) {
	var entries []sdk.NavigationAlias
	if changes == nil {
		var err error
		entries, err = readNavigation(record.Navigation)
		if err != nil {
			return nil, err
		}
	} else {
		entries = *changes
	}

	seen := map[string]bool{}
	used := map[string]bool{scope.DefaultItemCode: true, record.ItemCode: true}
	var nav []sdk.NavigationAlias
	for _, entry := range entries {
		switch entry.ID {
		case "explore", "agents", "devices", "models", "assets", "pages":
		default:
			return nil, errors.New("未知的导航菜单")
		}
		if seen[entry.ID] {
			return nil, errors.New("导航菜单重复")
		}
		seen[entry.ID] = true
		entry.Name = strings.TrimSpace(entry.Name)
		if !validMenuName(entry.Name) {
			return nil, errors.New("菜单名称最多 40 个可显示字符")
		}
		if entry.Icon != "" && !scope.ValidItemIcon(entry.Icon) {
			return nil, errors.New("菜单图标无效")
		}
		if entry.Code != "" {
			if !scope.ValidItemCode(entry.Code) || used[entry.Code] {
				return nil, errors.New("菜单路径无效或与已有路径冲突")
			}
			used[entry.Code] = true
		}
		if entry.Name != "" || entry.Code != "" || entry.Icon != "" {
			nav = append(nav, entry)
		}
	}
	record.Navigation = nil
	if len(nav) > 0 {
		data, err := json.Marshal(nav)
		if err != nil {
			return nil, err
		}
		value := models.JSON(data)
		record.Navigation = &value
	}
	return nav, nil
}

func (s *Service) MatchesWebCode(ctx context.Context, id, code string) bool {
	if !scope.ValidItemCode(code) {
		return false
	}
	var record models.Workspace
	if err := s.DB.WithContext(ctx).Select("item_code", "navigation").Take(&record, "id=?", id).Error; err != nil {
		return false
	}
	if record.ItemCode == code {
		return true
	}
	entries, err := readNavigation(record.Navigation)
	if err != nil {
		return false
	}
	for _, entry := range entries {
		if entry.Code == code {
			return true
		}
	}
	return false
}
