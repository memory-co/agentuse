package run

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	rt "github.com/memory-co/agentuse/internal/noderuntime"
)

func TestGroupOrderAndReplay(t *testing.T) {
	for _, provider := range []string{"docker", "podman"} {
		t.Run(provider, func(t *testing.T) {
			var sp rt.Spec
			err := json.Unmarshal([]byte(`{"management":"managed","parentRef":"host","type":"container","initContainers":[{"name":"init","image":"init"},{"name":"helper","image":"helper","restartPolicy":"Always","startupProbe":{"exec":{"command":["ready"]}}}],"containers":[{"name":"web","image":"nginx","ports":[{"name":"http","containerPort":80}],"resources":{"limits":{"cpu":"500m","memory":"256Mi"}}},{"name":"report","image":"report"}]}`), &sp)
			sp.Provider = provider
			if err != nil || sp.Validate() != nil {
				t.Fatal(err)
			}
			var order []string
			key := "test-" + provider
			defer groupLeases.Delete(key)
			g := group{prefix: key, cmd: rt.Command{NodeID: "test", Action: "start", Spec: sp, Revision: 1}}
			g.run = func(ctx context.Context, args ...string) (string, error) {
				str := strings.Join(args, " ")
				switch args[0] {
				case "ps", "volume":
					return "", nil
				case "run":
					order = append(order, args[len(args)-1])
					if len(order) == 1 {
						if !strings.Contains(str, "-p 127.0.0.1::80/tcp") {
							t.Fatal(str)
						}
						return "net-id", nil
					}
					if !strings.Contains(str, "--network container:net-id") {
						t.Fatal(str)
					}
					if slices.Contains(args, "nginx") && !strings.Contains(str, "--cpus 0.5 --memory 256M") {
						t.Fatal(str)
					}
					return args[len(args)-1] + "-id", nil
				case "wait", "exec":
					order = append(order, str)
					return "0", nil
				case "port":
					return "127.0.0.1:41888", nil
				case "inspect":
					if args[len(args)-1] == "init-id" {
						return `{"State":{"Status":"exited","ExitCode":0}}`, nil
					}
					return `{"State":{"Status":"running","Running":true}}`, nil
				}
				return "", errors.New(str)
			}
			for _, action := range []string{"start", "start", "renew"} {
				g.cmd.Action = action
				result, err := g.execute(t.Context())
				if err != nil || result.Phase != "Running" || result.Ports["http"] != 41888 || len(result.Members) != 4 {
					t.Fatal(err, result)
				}
			}
			if strings.Join(order, ",") != "registry.k8s.io/pause:3.10,init,wait init-id,helper,exec helper-id ready,nginx,report" {
				t.Fatal(order)
			}
			g.cmd.Action = "stop"
			if _, err := g.execute(t.Context()); err != nil {
				t.Fatal(err)
			}
			g.cmd.Action = "start"
			if _, err := g.execute(t.Context()); err == nil {
				t.Fatal("stale start after stop")
			}
		})
	}
}
