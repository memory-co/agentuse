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

	agentuse "github.com/memory-co/agentuse/sdk/golang"
)

type modelOutput []byte

func (b *modelOutput) Write(p []byte) (int, error) {
	if len(*b)+len(p) > 1<<20 {
		return 0, io.ErrShortBuffer
	}
	*b = append(*b, p...)
	return len(p), nil
}

// Models is a standalone read-only query. It has no event address or run credentials.
func (a Adapter) Models(ctx context.Context) (*agentuse.RuntimeModels, error) {
	if !slices.Contains(a.Manifest.Commands, "models") {
		return nil, errors.New("adapter does not support models")
	}
	if err := available(a); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 18*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, a.Path, "models")
	cmd.Env = append(os.Environ(), a.Env...)
	cmd.Env = append(cmd.Env, "AGENTUSE_TOKEN=", "AGENTUSE_CONTEXT=", "AGENTUSE_RUN=")
	cmd.WaitDelay = time.Second
	var out modelOutput
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return nil, err
	}
	var result agentuse.RuntimeModels
	if err := json.Unmarshal(out, &result); err != nil {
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
