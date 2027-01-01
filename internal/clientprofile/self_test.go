package clientprofile

import (
	"path/filepath"
	"testing"
)

func TestSelfProfilePinnedToLoopback(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "self.yaml")
	p, hash, err := SelfProfile(dir, "http://127.0.0.1:8080", "pin")
	if err != nil || hash == "" {
		t.Fatal("generate identity", err)
	}
	p.DeviceID = "self-test"
	if err := p.Write(path); err != nil {
		t.Fatal(err)
	}
	next, key, err := SelfProfile(dir, "http://127.0.0.1:8081", "pin")
	if err != nil || key != hash || next.ServerURL == p.ServerURL {
		t.Fatal("port change should retain identity", err)
	}
	_, key, err = SelfProfile(dir, "http://127.0.0.1:8081", "another-pin")
	if err != nil || key == hash {
		t.Fatal("new Server must use its own key", err)
	}
	for _, address := range []string{"http://localhost:8080", "http://example.com", "http://127.0.0.1:8080/redirect"} {
		p.ServerURL = address
		if err := p.Write(path); err != nil {
			t.Fatal(err)
		}
		if _, err := Read(path); err == nil {
			t.Fatalf("accepted address %s", address)
		}
	}
	p.ServerURL = "http://127.0.0.1:80"
	if err := p.Write(path); err != nil {
		t.Fatal(err)
	}
	if _, err := Read(path); err != nil {
		t.Fatal(err)
	}
}
