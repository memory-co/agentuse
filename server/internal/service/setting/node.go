package setting

import (
	"encoding/json"
	"errors"
	"os"

	"github.com/memory-co/agentuse/server/internal/database/models"
	"gorm.io/gorm"
)

// NodeProfile names a preconfigured provider identity. Never accept credentials
// or executable paths from a Node manifest.
type NodeProfile struct {
	Name          string            `json:"name"`
	Namespace     string            `json:"namespace"`
	Owner         string            `json:"owner"`
	Provider      string            `json:"provider"`
	Account       string            `json:"account"`
	Region        string            `json:"region"`
	CredentialRef string            `json:"credentialRef"`
	Options       map[string]string `json:"options"`
}

func NodeProfiles(tx *gorm.DB, ns, owner string) ([]NodeProfile, error) {
	raw := []byte(os.Getenv("AGENTUSE_NODE_CLOUD_PROFILES"))
	var row models.Setting
	err := tx.Where("setting_key=?", "node.cloudProfiles").Take(&row).Error
	if err == nil {
		raw = row.Value
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	var all, out []NodeProfile
	if len(raw) > 0 && json.Unmarshal(raw, &all) != nil {
		return nil, errors.New("invalid node.cloudProfiles")
	}
	seen := map[string]bool{}
	for _, p := range all {
		if p.Namespace != ns || p.Owner != owner {
			continue
		}
		if seen[p.Name] || p.Name == "" || p.Region == "" || p.Account == "" || p.CredentialRef == "" || p.Provider != "aws" && p.Provider != "aliyun" && p.Provider != "gcp" {
			return nil, errors.New("invalid or duplicate cloud profile")
		}
		seen[p.Name] = true
		out = append(out, p)
	}
	return out, nil
}
