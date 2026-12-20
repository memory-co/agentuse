package infractl

import (
	"testing"

	rt "github.com/memory-co/agentuse/internal/noderuntime"
)

func TestManifestContract(t *testing.T) {
	for _, name := range []string{"aws", "aliyun", "gcp"} {
		m, ok := Lookup(name)
		if !ok || !m.Supports("machine", "list") || m.Supports("machine", "apply") || !m.Supports("container", "apply") || m.Supports("container", "logs") {
			t.Fatal(name, m)
		}
		if _, err := files.ReadFile("adapters/" + name + "/adapter.py"); err != nil {
			t.Fatal(err)
		}
		if err := m.ValidateSettings("acct", "ambient", nil, nil, true); err == nil {
			t.Fatal("missing provisioning options", name)
		}
		if err := m.ValidateSettings("acct", "ambient", nil, map[string]string{"accessKey": "ak"}, false); err == nil {
			t.Fatal("ambient credentials", name)
		}
		if err := m.ValidateSettings("acct", "ambient", map[string]string{"endpoint": "other"}, nil, false); err == nil {
			t.Fatal("arbitrary endpoint", name)
		}
	}
	for _, req := range []Request{
		{APIVersion: "v2", Profile: Profile{Provider: "aws"}, Command: rt.Command{Action: "verify"}},
		{APIVersion: Version, Profile: Profile{Provider: "../aws"}, Command: rt.Command{Action: "verify"}},
		{APIVersion: Version, Profile: Profile{Provider: "gcp", AuthType: "access_key"}, Command: rt.Command{Action: "verify"}},
		{APIVersion: Version, Profile: Profile{Provider: "aws", AuthType: "ambient", Account: "acct", Region: "us-east-1"}, Command: rt.Command{Action: "delete", Spec: rt.Spec{Type: "machine"}}},
	} {
		if _, err := req.validate(); err == nil {
			t.Fatal(req)
		}
	}
}
