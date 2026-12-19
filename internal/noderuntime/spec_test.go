package noderuntime

import (
	"encoding/json"
	"testing"
)

func TestSpecValidation(t *testing.T) {
	for _, raw := range []string{
		`{"type":"machine","provider":"manual","desiredState":"Running"}`,
		`{"type":"container","provider":"docker","management":"managed","containers":[{"name":"app","image":"alpine"}]}`,
		`{"type":"container","provider":"docker","management":"managed","parentRef":"a","containers":[{"name":"app","image":"--privileged"}]}`,
		`{"type":"container","provider":"docker","management":"managed","parentRef":"a","containers":[{"name":"a","image":"a","ports":[{"name":"one","containerPort":80}]},{"name":"b","image":"b","ports":[{"name":"two","containerPort":80}]}]}`,
		`{"type":"container","provider":"podman","management":"managed","parentRef":"a","containers":[{"name":"a","image":"a","volumeMounts":[{"name":"missing","mountPath":"/tmp"}]}]}`,
		`{"type":"container","provider":"docker","management":"managed","parentRef":"a","containers":[{"name":"app","image":"alpine","readinessProbe":{"tcpSocket":{"port":"missing"}}}]}`,
		`{"type":"container","provider":"gcp","management":"managed","providerRef":"test","region":"us-central1","containers":[{"name":"app","image":"image"}]}`,
	} {
		var s Spec
		if err := json.Unmarshal([]byte(raw), &s); err != nil {
			t.Fatal(err)
		}
		if err := s.Validate(); err == nil {
			t.Error(raw)
		}
	}
}

func TestNodeTypes(t *testing.T) {
	for _, kind := range []string{"machine", "container", "vm", "physical", "service", ""} {
		s := Spec{Type: kind, Provider: "manual"}
		if err := s.Validate(); (err == nil) != (kind == "machine" || kind == "container") {
			t.Errorf("type %q: %v", kind, err)
		}
	}
	for _, provider := range []string{"gcp", "aws", "aliyun"} {
		s := Spec{Type: "container", Provider: provider, Management: "managed", ProviderRef: "dev", Region: "us-east-1", Apps: []Container{{Name: "app", Image: "image", Ports: []Port{{Name: "http", Port: 8080}}}}}
		if err := s.Validate(); err != nil {
			t.Fatal(provider, err)
		}
		s.Type = "machine"
		if err := s.Validate(); err == nil {
			t.Error("machine accepted a managed container workload", provider)
		}
	}
}
