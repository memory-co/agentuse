package harness

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/memory-co/agentuse/internal/protocol"
	agentuse "github.com/memory-co/agentuse/sdk/golang"
)

type queryOutput []byte

func (b *queryOutput) Write(p []byte) (int, error) {
	if len(*b)+len(p) > 1<<20 {
		return 0, io.ErrShortBuffer
	}
	*b = append(*b, p...)
	return len(p), nil
}

// Standalone read-only queries have no event address or run credentials.
func (a Adapter) query(ctx context.Context, command string, result any) error {
	if !slices.Contains(a.Manifest.Commands, command) {
		return errors.New("adapter does not support " + command)
	}
	if err := available(a); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 18*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, a.Path, command)
	cmd.Env = append(os.Environ(), a.Env...)
	cmd.Env = append(cmd.Env, "AGENTUSE_TOKEN=", "AGENTUSE_CONTEXT=", "AGENTUSE_RUN=")
	cmd.WaitDelay = time.Second
	var out queryOutput
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return err
	}
	return json.Unmarshal(out, result)
}

func (a Adapter) Usage(ctx context.Context) (*agentuse.HarnessUsage, error) {
	var result agentuse.HarnessUsage
	if err := a.query(ctx, "usage", &result); err != nil {
		return nil, err
	}
	if !protocol.ValidUsage(&result) {
		return nil, errors.New("invalid account quota snapshot")
	}
	return &result, nil
}

func (a Adapter) Models(ctx context.Context) (*agentuse.RuntimeModels, error) {
	var result agentuse.RuntimeModels
	if err := a.query(ctx, "models", &result); err != nil {
		return nil, err
	}
	if result.Models == nil {
		return nil, errors.New("missing model list")
	}
	seen := map[string]bool{}
	models := result.Models[:0]
	for _, model := range result.Models {
		if strings.TrimSpace(model.ID) == "" || seen[model.ID] {
			continue
		}
		seen[model.ID] = true
		if model.Name == "" {
			model.Name = model.ID
		}
		models = append(models, model)
	}
	result.Models = models
	return &result, nil
}
