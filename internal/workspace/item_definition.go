package workspace

import (
	_ "embed"
	"regexp"
	"slices"
	"strings"
)

const (
	DefaultItemCode   = "issue"
	DefaultItemName   = "问题"
	DefaultItemIcon   = "list-checks"
	ItemCodePattern   = "^[a-z][a-z0-9]*(-[a-z0-9]+)*$"
	MaxItemCodeLength = 32
	MaxItemNameLength = 40
)

var itemCodePattern = regexp.MustCompile(ItemCodePattern)

func ValidItemCode(code string) bool {
	if len(code) > MaxItemCodeLength || !itemCodePattern.MatchString(code) {
		return false
	}
	switch code {
	case "agents", "assets", "pages", "attachments", "browser", "conversations", "devices", "deviceports", "explore", "explorer",
		"files", "harnesses", "issues", "item-definition", "members", "metrics", "models", "more", "node", "nodes", "provideradapters", "providers", "runs", "settings",
		"skills", "upgrades", "users", "views":
		return false
	}
	return true
}

//go:embed item_icons.txt
var itemIconCatalog string

var itemIconNames = strings.Fields(itemIconCatalog)

func ValidItemIcon(icon string) bool {
	_, found := slices.BinarySearch(itemIconNames, icon)
	return found
}

// A category is a stable identifier, independent of any web path.
func ValidCategory(id string) bool { return len(id) <= 32 && itemCodePattern.MatchString(id) }
