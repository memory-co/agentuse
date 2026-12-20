package provider

import (
	"encoding/base64"
	"testing"

	"github.com/memory-co/agentuse/server/internal/database/models"
)

func TestCredentialScope(t *testing.T) {
	t.Setenv("AGENTUSE_PROVIDER_KEY", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	s := &Service{}
	a, err := s.encryption()
	if err != nil {
		t.Fatal(err)
	}
	row := models.Provider{Namespace: "dev", ID: "one", Type: "aws", Account: "12345", AuthType: "access_key"}
	row.Credentials = a.Seal(nil, nil, []byte(`{"accessKey":"key","secretKey":"secret"}`), aad(row))
	if c, err := s.openSecret(row); err != nil || c["secretKey"] != "secret" {
		t.Fatal(err)
	}
	for _, mutate := range []func(*models.Provider){
		func(p *models.Provider) { p.Namespace = "prod" },
		func(p *models.Provider) { p.ID = "two" },
		func(p *models.Provider) { p.Account = "54321" },
		func(p *models.Provider) { p.AuthType = "token" },
		func(p *models.Provider) { p.Type = "aliyun" },
	} {
		other := row
		mutate(&other)
		if _, err := s.openSecret(other); err == nil {
			t.Fatal("accepted copied ciphertext")
		}
	}
	t.Setenv("AGENTUSE_PROVIDER_KEY", "")
	if _, err := s.openSecret(row); err == nil {
		t.Fatal("missing key")
	}
}

func TestAmbientRequiresExplicitNamespaceGrant(t *testing.T) {
	s := &Service{}
	p := models.Provider{Namespace: "default", Type: "aws", Account: "12345", AuthType: "ambient"}
	t.Setenv("AGENTUSE_PROVIDER_AMBIENT", "dev/aws/12345,default/aws/54321")
	if _, err := s.openSecret(p); err == nil {
		t.Fatal("accepted a grant for another account or namespace")
	}
	t.Setenv("AGENTUSE_PROVIDER_AMBIENT", "dev/aws/12345,default/aws/12345")
	if c, err := s.openSecret(p); err != nil || c != nil {
		t.Fatal(err)
	}
}

func TestInstallationKey(t *testing.T) {
	t.Setenv("AGENTUSE_PROVIDER_KEY", "")
	root := make([]byte, 32)
	original := new(Service)
	if err := original.ConfigureKey(root); err != nil {
		t.Fatal(err)
	}
	a, err := original.encryption()
	if err != nil {
		t.Fatal(err)
	}
	row := models.Provider{ID: "p", Type: "aws", Namespace: "default", Account: "123", AuthType: "access_key"}
	row.Credentials = a.Seal(nil, nil, []byte(`{"accessKey":"a","secretKey":"b"}`), aad(row))
	restarted := new(Service)
	if err := restarted.ConfigureKey(root); err != nil {
		t.Fatal(err)
	}
	if _, err := restarted.openSecret(row); err != nil {
		t.Fatal(err)
	}
	root[0]++
	if err := restarted.ConfigureKey(root); err != nil {
		t.Fatal(err)
	}
	if _, err := restarted.openSecret(row); err == nil {
		t.Fatal("accepted another installation's key")
	}
	t.Setenv("AGENTUSE_PROVIDER_KEY", "invalid")
	if _, err := original.openSecret(row); err == nil {
		t.Fatal("ignored invalid explicit key")
	}
}
