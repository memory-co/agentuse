package setting

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/memory-co/agentuse/internal/securews"
	"github.com/memory-co/agentuse/server/internal/security"
)

func securityKey(driver string) ([]byte, error) {
	encoded, configured := os.LookupEnv("AGENTUSE_SECURITY_KEY")
	if !configured {
		if driver == "mysql" || driver == "postgres" {
			return nil, errors.New("AGENTUSE_SECURITY_KEY is required with MySQL or PostgreSQL")
		}
		return nil, nil
	}
	return decodeSecurityKey(encoded, "AGENTUSE_SECURITY_KEY")
}

func decodeSecurityKey(encoded, name string) ([]byte, error) {
	key, err := base64.RawURLEncoding.Strict().DecodeString(encoded)
	if err != nil || len(key) != security.KeySize {
		return nil, fmt.Errorf("%s must be 32 bytes encoded as unpadded base64url", name)
	}
	return key, nil
}

// Read legacy files only when the database has no security record. Import must
// never create files, change permissions or regenerate an identity in place.
func loadLegacySecurity(directory string) (security.Material, error) {
	var material security.Material
	settings, err := loadStartSettings(filepath.Join(directory, "settings.yaml"))
	if err != nil {
		return material, err
	}
	if settings.JWTKey != "" {
		material.BrowserKey, err = decodeSecurityKey(settings.JWTKey, "legacy jwtKey")
		if err != nil {
			return material, err
		}
	}
	identityPath := filepath.Join(directory, "security", "identity.json")
	raw, err := os.ReadFile(identityPath)
	if err == nil {
		var identity securews.Identity
		if err = json.Unmarshal(raw, &identity); err != nil {
			return material, fmt.Errorf("%s: invalid legacy Server identity", identityPath)
		}
		material.Identity = &identity
	} else if !errors.Is(err, os.ErrNotExist) {
		return material, err
	}
	keyPath := filepath.Join(directory, "security", "access-signing.key")
	material.ExecutionKey, err = os.ReadFile(keyPath)
	if errors.Is(err, os.ErrNotExist) {
		return material, nil
	}
	return material, err
}
