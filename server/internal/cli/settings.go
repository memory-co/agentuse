package cli

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/gofrs/flock"
	"github.com/memory-co/agentuse/internal/privatefile"
	userservice "github.com/memory-co/agentuse/server/internal/service/user"
	"gopkg.in/yaml.v3"
)

type startSettings struct {
	PublicURL string        `yaml:"public_url"`
	JWTKey    jwtSigningKey `yaml:"jwtKey"`
	Security  struct {
		WSEncryption   *bool  `yaml:"ws_encryption"`
		PrepareTimeout string `yaml:"prepare_timeout"`
		RunTimeout     string `yaml:"run_timeout"`
	} `yaml:"security"`
}

type jwtSigningKey []byte

func (key *jwtSigningKey) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind == yaml.ScalarNode && node.Tag == "!!str" {
		if node.Value == "" {
			return nil
		}
		decoded, err := base64.RawURLEncoding.Strict().DecodeString(node.Value)
		if err == nil && len(decoded) == userservice.BrowserJWTKeySize {
			*key = decoded
			return nil
		}
	}
	return errors.New("jwtKey must be 32 bytes encoded as unpadded base64url")
}

func loadStartSettings(path string) (startSettings, error) {
	settings, _, err := readStartSettings(path)
	if err != nil || len(settings.JWTKey) != 0 {
		return settings, err
	}
	settings, err = initializeJWTKey(path)
	if err != nil {
		return startSettings{}, fmt.Errorf("%s: initialize jwtKey: %w", path, err)
	}
	return settings, nil
}

func readStartSettings(path string) (startSettings, []byte, error) {
	var settings startSettings
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return settings, nil, nil
	}
	if err != nil {
		return settings, nil, fmt.Errorf("%s: %w", path, err)
	}
	decoder := yaml.NewDecoder(bytes.NewReader(b))
	decoder.KnownFields(true)
	if err = decoder.Decode(&settings); err != nil && !errors.Is(err, io.EOF) {
		return settings, nil, fmt.Errorf("%s: %w", path, err)
	}
	var extra yaml.Node
	if err = decoder.Decode(&extra); err == nil {
		return settings, nil, fmt.Errorf("%s: expected one YAML document", path)
	}
	if !errors.Is(err, io.EOF) {
		return settings, nil, fmt.Errorf("%s: %w", path, err)
	}
	return settings, b, nil
}

func initializeJWTKey(path string) (startSettings, error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return startSettings{}, err
	}
	lock := flock.New(path+".lock", flock.SetPermissions(0o600))
	defer lock.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if locked, err := lock.TryLockContext(ctx, 25*time.Millisecond); !locked {
		if err == nil {
			err = errors.New("settings file is locked")
		}
		return startSettings{}, err
	}
	settings, contents, err := readStartSettings(path)
	if err != nil || len(settings.JWTKey) != 0 {
		return settings, err
	}
	settings.JWTKey = make(jwtSigningKey, userservice.BrowserJWTKeySize)
	if _, err := rand.Read(settings.JWTKey); err != nil {
		return startSettings{}, err
	}
	if err := saveJWTKey(path, contents, settings.JWTKey); err != nil {
		return startSettings{}, err
	}
	return settings, nil
}

func saveJWTKey(path string, contents []byte, key jwtSigningKey) error {
	var doc yaml.Node
	if err := yaml.Unmarshal(contents, &doc); err != nil {
		return err
	}
	if len(doc.Content) == 0 {
		doc = yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{{Kind: yaml.MappingNode}}}
	}
	root := doc.Content[0]
	root.Kind, root.Tag, root.Value = yaml.MappingNode, "!!map", ""
	encoded := base64.RawURLEncoding.EncodeToString(key)
	var value *yaml.Node
	for i := 0; i < len(root.Content); i += 2 {
		if root.Content[i].Value == "jwtKey" {
			value = root.Content[i+1]
			break
		}
	}
	if value == nil {
		value = &yaml.Node{}
		root.Content = append(root.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "jwtKey"}, value)
	}
	value.Kind, value.Tag, value.Value, value.Alias = yaml.ScalarNode, "!!str", encoded, nil

	f, err := os.CreateTemp(filepath.Dir(path), ".settings-*.yaml")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if err := privatefile.Protect(f.Name()); err != nil {
		return err
	}
	encoder := yaml.NewEncoder(f)
	encoder.SetIndent(2)
	if err := encoder.Encode(&doc); err != nil {
		return err
	}
	if err := encoder.Close(); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
