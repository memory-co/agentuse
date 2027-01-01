// infractl is an operator tool for exercising the same adapters as Server.
// It has no access to Server's database, inventory or credentials.
package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"

	"github.com/memory-co/agentuse/infractl"
	rt "github.com/memory-co/agentuse/internal/noderuntime"
	"gopkg.in/yaml.v3"
)

const usage = `agentuse infra info | capabilities [provider]
agentuse infra verify | regions
agentuse infra list machine|container
agentuse infra get machine|container ID
agentuse infra apply|start|restart|stop|delete -f container.yaml
agentuse infra run

Provider commands read a JSON profile on stdin. 'run' reads a full versioned request.
Use a new revision for each rollout or restart. Direct calls have no Server TTL.`

func Main(args []string) int {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		fmt.Println(usage)
		return 0
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	result, err := execute(ctx, args, os.Stdin)
	if err != nil {
		_ = json.NewEncoder(os.Stderr).Encode(map[string]string{"error": err.Error()})
		return 1
	}
	if json.NewEncoder(os.Stdout).Encode(result) != nil {
		return 1
	}
	return 0
}

func decode(r io.Reader, yamlFile bool, out any) error {
	invalid := errors.New("invalid or oversized input")
	raw, err := io.ReadAll(io.LimitReader(r, infractl.MaxRequest+1))
	if err != nil || len(raw) > infractl.MaxRequest {
		return invalid
	}
	if yamlFile {
		var document map[string]any
		d := yaml.NewDecoder(bytes.NewReader(raw))
		if d.Decode(&document) != nil || d.Decode(new(any)) != io.EOF {
			return invalid
		}
		raw, err = json.Marshal(document)
		if err != nil {
			return invalid
		}
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(out) != nil || d.Decode(new(any)) != io.EOF {
		return invalid
	}
	return nil
}

func workload(path string, req *infractl.Request) error {
	file, err := os.Open(path)
	if err != nil {
		return errors.New("cannot read workload file")
	}
	defer file.Close()
	var doc struct {
		APIVersion string `json:"apiVersion"`
		Kind       string `json:"kind"`
		Metadata   struct {
			Name     string `json:"name"`
			Revision int64  `json:"revision"`
		} `json:"metadata"`
		Spec struct {
			Region          string            `json:"region"`
			Containers      []rt.Container    `json:"containers"`
			ProviderOptions map[string]string `json:"providerOptions"`
			ExternalID      string            `json:"externalID"`
		} `json:"spec"`
	}
	if err := decode(file, true, &doc); err != nil {
		return err
	}
	if doc.APIVersion != infractl.Version || doc.Kind != "Container" || doc.Metadata.Name == "" || doc.Metadata.Revision < 1 {
		return errors.New("expected a versioned Container with metadata.name and positive metadata.revision")
	}
	p := &req.Profile
	if doc.Spec.Region != "" {
		if p.Region != "" && p.Region != doc.Spec.Region {
			return errors.New("region does not match profile")
		}
		p.Region = doc.Spec.Region
	}
	if p.Options == nil {
		p.Options = map[string]string{}
	}
	for key, value := range doc.Spec.ProviderOptions {
		if prior, ok := p.Options[key]; ok && prior != value {
			return errors.New("provider option conflicts with profile")
		}
		p.Options[key] = value
	}
	req.ExternalID = doc.Spec.ExternalID
	req.Command.NodeID = doc.Metadata.Name
	req.Command.Revision = doc.Metadata.Revision
	req.Command.Spec = rt.Spec{Type: "container", Management: "managed", Provider: p.Provider, ProviderRef: "stdin", Region: p.Region, Apps: doc.Spec.Containers}
	return nil
}

func execute(ctx context.Context, args []string, in io.Reader) (any, error) {
	if len(args) == 0 {
		return nil, errors.New(usage)
	}
	req := infractl.Request{APIVersion: infractl.Version}
	req.Command.Action = args[0]
	switch {
	case len(args) <= 2 && (args[0] == "info" || args[0] == "capabilities"):
		adapters := infractl.Adapters()
		if len(args) == 1 {
			return adapters, nil
		}
		for _, a := range adapters {
			if a.Name == args[1] {
				return a, nil
			}
		}
		return nil, errors.New("unknown adapter")
	case len(args) == 1 && args[0] == "run":
		req = infractl.Request{}
		if err := decode(in, false, &req); err != nil {
			return nil, err
		}
	case len(args) == 1 && (args[0] == "verify" || args[0] == "regions"):
	case len(args) == 2 && args[0] == "list":
		req.Command.Spec.Type = args[1]
	case len(args) == 3 && args[0] == "get":
		req.Command.Spec.Type = args[1]
		req.ExternalID = args[2]
	case len(args) == 3 && args[1] == "-f":
		switch args[0] {
		case "apply", "start", "restart", "stop", "delete":
		default:
			return nil, errors.New(usage)
		}
	default:
		return nil, errors.New(usage)
	}
	if args[0] != "run" {
		if err := decode(in, false, &req.Profile); err != nil {
			return nil, err
		}
		if len(args) == 3 && args[1] == "-f" && args[0] != "get" {
			if err := workload(args[2], &req); err != nil {
				return nil, err
			}
		}
	}
	var result json.RawMessage
	if err := infractl.Run(ctx, req, &result); err != nil {
		return nil, err
	}
	return result, nil
}
