package noderuntime

import (
	"encoding/json"
	"testing"
)

func TestSpecValidation(t *testing.T) {
	for _, raw := range []string{
		`{"type":"vm","provider":"manual","desiredState":"Running"}`,
		`{"type":"container","provider":"docker","management":"managed","containers":[{"name":"app","image":"alpine"}]}`,
		`{"type":"container","provider":"docker","management":"managed","parentRef":"a","containers":[{"name":"app","image":"--privileged"}]}`,
		`{"type":"container","provider":"docker","management":"managed","parentRef":"a","containers":[{"name":"a","image":"a","ports":[{"name":"one","containerPort":80}]},{"name":"b","image":"b","ports":[{"name":"two","containerPort":80}]}]}`,
		`{"type":"container","provider":"podman","management":"managed","parentRef":"a","containers":[{"name":"a","image":"a","volumeMounts":[{"name":"missing","mountPath":"/tmp"}]}]}`,
		`{"type":"container","provider":"docker","management":"managed","parentRef":"a","containers":[{"name":"app","image":"alpine","readinessProbe":{"tcpSocket":{"port":"missing"}}}]}`,
		`{"type":"service","provider":"gcp","management":"managed","cloudProfileRef":"test","containers":[{"name":"app","image":"image"}]}`,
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
