package workspace

import (
	"errors"

	"gorm.io/gorm"

	"github.com/memory-co/agentuse/internal/workspace"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/memory-co/agentuse/server/internal/service/router"
)

// Namespace clients can still edit the root menu, but all data lives in routerService.
func applyMenu(tx *gorm.DB, id string, req sdk.UpdateItemDefinitionRequest, now int64) ([]sdk.Route, error) {
	if req.ItemCode == "items" || !workspace.ValidItemCode(req.ItemCode) || req.ItemName == "" {
		return nil, errors.New("条目代码或名称无效")
	}
	if req.ItemIcon == "" {
		all, err := router.ListIn(tx, id)
		if err != nil {
			return nil, err
		}
		for _, route := range all[id] {
			if route.Module == "item" && route.Category == "" {
				req.ItemIcon = route.Icon
			}
		}
	}
	inputs := []sdk.RouteDefinition{{Module: "item", Name: req.ItemName, Path: req.ItemCode, Icon: req.ItemIcon}}
	if req.Navigation != nil {
		entries := map[string]sdk.NavigationAlias{}
		for _, a := range *req.Navigation {
			if _, ok := entries[a.ID]; ok {
				return nil, errors.New("导航菜单重复")
			}
			entries[a.ID] = a
		}
		for _, m := range router.MenuModules() {
			if m.Module == "item" {
				continue
			}
			a := entries[m.ID]
			delete(entries, m.ID)
			inputs = append(inputs, sdk.RouteDefinition{Module: m.Module, Name: a.Name, Icon: a.Icon, Path: a.Code})
		}
		if len(entries) > 0 {
			return nil, errors.New("未知的导航菜单")
		}
	}
	return router.ApplyIn(tx, id, inputs, now)
}

func workspaceView(record models.Namespace, routes []sdk.Route) sdk.Workspace {
	out := sdk.Workspace{ID: record.ID, Name: record.Name, CreatedAt: record.CreatedAt, Role: sdk.RoleAdmin, Routes: routes,
		ItemCode: workspace.DefaultItemCode, ItemName: workspace.DefaultItemName, ItemIcon: workspace.DefaultItemIcon}
	for _, r := range routes {
		if r.Category != "" {
			continue
		}
		if r.Module == "item" {
			out.ItemCode = r.Path
			if r.Name != "" {
				out.ItemName = r.Name
			}
			if r.Icon != "" {
				out.ItemIcon = r.Icon
			}
			continue
		}
		for _, m := range router.MenuModules() {
			if r.Module != m.Module {
				continue
			}
			code := r.Path
			if code == m.DefaultPath {
				code = ""
			}
			if r.Name != "" || code != "" || r.Icon != "" {
				out.Navigation = append(out.Navigation, sdk.NavigationAlias{ID: m.ID, Code: code, Name: r.Name, Icon: r.Icon})
			}
		}
	}
	return out
}
