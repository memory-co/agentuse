package setting

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/memory-co/agentuse/server/internal/service/asset"
	"github.com/memory-co/agentuse/server/internal/service/metric"
	"gopkg.in/yaml.v3"
)

type PreviewSecurity struct {
	Sandbox    bool `yaml:"sandbox"`
	NoReferrer bool `yaml:"no_referrer"`
}

type startSettings struct {
	AssetAccess map[string]asset.Grant `yaml:"asset_access"`
	Metric      metric.Config          `yaml:"metric"`
	Addr        string                 `yaml:"addr"`
	PublicURL   string                 `yaml:"public_url"`
	JWTKey      string                 `yaml:"jwtKey"` // Imported from older installations.
	Database    struct {
		Driver string `yaml:"driver"`
		DSN    string `yaml:"dsn"`
	} `yaml:"database"`
	Proxy struct {
		PreviewDomain   string `yaml:"preview_domain"`
		StreamWindowMiB *int   `yaml:"stream_window_mib"`
		MaxStreams      *int   `yaml:"max_streams"`
	} `yaml:"proxy"`
	Security struct {
		Preview        PreviewSecurity `yaml:"preview"`
		WSEncryption   *bool           `yaml:"ws_encryption"`
		PrepareTimeout string          `yaml:"prepare_timeout"`
		RunTimeout     string          `yaml:"run_timeout"`
	} `yaml:"security"`
}

func loadStartSettings(path string) (startSettings, error) {
	var settings startSettings
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return settings, nil
	}
	if err != nil {
		return settings, fmt.Errorf("%s: %w", path, err)
	}
	decoder := yaml.NewDecoder(bytes.NewReader(b))
	decoder.KnownFields(true)
	if err = decoder.Decode(&settings); err != nil && !errors.Is(err, io.EOF) {
		return startSettings{}, fmt.Errorf("%s: %w", path, err)
	}
	var extra yaml.Node
	if err = decoder.Decode(&extra); err == nil {
		return startSettings{}, fmt.Errorf("%s: expected one YAML document", path)
	}
	if !errors.Is(err, io.EOF) {
		return startSettings{}, fmt.Errorf("%s: %w", path, err)
	}
	return settings, nil
}
