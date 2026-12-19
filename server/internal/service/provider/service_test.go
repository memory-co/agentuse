package provider

import (
	"encoding/base64"
	"testing"

	"github.com/memory-co/agentuse/server/internal/database/models"
)

func TestCredentialScope(t *testing.T) {
	t.Setenv("AGENTUSE_PROVIDER_KEY", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	a, err := encryption()
	if err != nil {
		t.Fatal(err)
	}
	row := models.Provider{Namespace: "dev", ID: "one", Type: "aws", Account: "12345", AuthType: "access_key"}
	row.Credentials = a.Seal(nil, nil, []byte(`{"accessKey":"key","secretKey":"secret"}`), aad(row))
	if c, err := openSecret(row); err != nil || c.SecretKey != "secret" {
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
		if _, err := openSecret(other); err == nil {
			t.Fatal("accepted copied ciphertext")
		}
	}
	t.Setenv("AGENTUSE_PROVIDER_KEY", "")
	if _, err := openSecret(row); err == nil {
		t.Fatal("missing key")
	}
}

func TestAmbientRequiresExplicitNamespaceGrant(t *testing.T) {
	p := models.Provider{Namespace: "default", Type: "aws", Account: "12345", AuthType: "ambient"}
	t.Setenv("AGENTUSE_PROVIDER_AMBIENT", "dev/aws/12345,default/aws/54321")
	if _, err := openSecret(p); err == nil {
		t.Fatal("accepted a grant for another account or namespace")
	}
	t.Setenv("AGENTUSE_PROVIDER_AMBIENT", "dev/aws/12345,default/aws/12345")
	if c, err := openSecret(p); err != nil || c != nil {
		t.Fatal(err)
	}
}
