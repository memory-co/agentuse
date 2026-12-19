package endpoint

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEndpointYAMLOnlyStoresAddressAndRegistration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "profiles")
	svc := Service{Path: path}
	for _, ep := range []Profile{{Name: "one", ServerURL: "https://Company.example.com:443/", Enabled: true, DeviceID: "d1", CredentialsFile: "key1"}, {Name: "two", ServerURL: "http://localhost:8090", Enabled: true, DeviceID: "d2", CredentialsFile: "key2"}} {
		if e := svc.Save(ep); e != nil {
			t.Fatal(e)
		}
	}
	all, e := svc.Registrations()
	if e != nil || len(all) != 2 || all[0].ID() != "https---company.example.com" || all[1].ID() != "http---localhost%3A8090" {
		t.Fatal(all, e)
	}
	b, err := os.ReadFile(filepath.Join(path, "one.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "endpoint_id:") || strings.Contains(string(b), "\n    id:") {
		t.Fatal(string(b))
	}
	ep := all[0]
	ep.CredentialsFile = "new-key"
	if e = svc.Save(ep); e != nil {
		t.Fatal(e)
	}
	all, _ = svc.Registrations()
	if len(all) != 2 || all[0].CredentialsFile != "new-key" {
		t.Fatal(all)
	}
}

func TestBuiltinLocalIsAnEndpointNotARegistration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "profiles")
	service := Service{Path: path}
	all, e := service.List()
	if e != nil || len(all) != 1 || all[0].ID() != LocalID || !all[0].IsLocal() {
		t.Fatal(all, e)
	}
	if _, e = os.Stat(path); !os.IsNotExist(e) {
		t.Fatal("listing local wrote a registration", e)
	}
	if e = service.Save(Local()); e == nil {
		t.Fatal("builtin local was saved")
	}
	if e = service.Remove(LocalID); e == nil {
		t.Fatal("builtin local was removed")
	}
	remote := Profile{Name: "platform", ServerURL: "https://example.com", Enabled: true, DeviceID: "d", CredentialsFile: "secret-key"}
	if e = service.Save(remote); e != nil {
		t.Fatal(e)
	}
	all, e = service.List()
	if e != nil || len(all) != 2 || all[1].IsLocal() {
		t.Fatal(all, e)
	}
	ep, e := service.GetByID(LocalID)
	if e != nil || !ep.IsLocal() {
		t.Fatal(ep, e)
	}
	views, e := service.Views()
	if e != nil {
		t.Fatal(e)
	}
	data, _ := json.Marshal(views)
	if strings.Contains(string(data), "secret-key") {
		t.Fatal("views exposed device credentials")
	}
	b, err := os.ReadFile(filepath.Join(path, "platform.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "本地调试") || strings.Contains(string(b), "mode:") {
		t.Fatal("builtin data persisted", string(b))
	}
}

func TestProfileIsolation(t *testing.T) {
	s := Service{Path: filepath.Join(t.TempDir(), "profiles")}
	a := Profile{Name: "work", ServerURL: "https://example.org", WorkspaceID: "one", Enabled: true, DeviceID: "one", CredentialsFile: "first"}
	b := Profile{Name: "home", ServerURL: a.ServerURL, WorkspaceID: "two", Enabled: true, DeviceID: "two", CredentialsFile: "second"}
	for _, p := range []Profile{a, b} {
		if err := s.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.ConfigureProfile("home", "work", nil); err == nil {
		t.Fatal("duplicate profile")
	}
	if err := s.ConfigureProfile("home", "local", nil); err == nil {
		t.Fatal("reserved profile")
	}
	if err := s.ConfigureProfile("unknown", "test", nil); err == nil {
		t.Fatal("unknown profile")
	}
	before, err := s.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	no := false
	if err = s.ConfigureProfile("work", "dev", &no); err != nil {
		t.Fatal(err)
	}
	a.Name = ""
	a.CredentialsFile = "updated"
	if _, err = s.save(a, func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	if old, err := before.GetProfile("work"); err != nil || !old.Enabled {
		t.Fatal(old, err)
	}
	if p, err := s.GetProfile("dev"); err != nil || p.Enabled || p.ID() != a.ID() || p.CredentialsFile != "updated" {
		t.Fatal(p, err)
	}
	if p, err := s.GetProfile("home"); err != nil || !p.Enabled || p.ID() != b.ID() || p.CredentialsFile != "second" {
		t.Fatal(p, err)
	}
	if _, err := s.GetProfile("work"); err == nil {
		t.Fatal("old profile name still active")
	}
}

func TestProfileFiles(t *testing.T) {
	s := Service{Path: filepath.Join(t.TempDir(), "profiles")}
	for _, name := range []string{"../a", "a/b", "a\\b", ".", "..", "con", "foo.", "-x", "local", ""} {
		if validName(name) {
			t.Errorf("accepted %q", name)
		}
	}
	p := Profile{ServerURL: "https://example.org", Enabled: true, DeviceID: "d1", CredentialsFile: "secret"}
	if err := s.Save(p); err != nil {
		t.Fatal(err)
	}
	file := s.path("example.org")
	content, err := os.ReadFile(file)
	if err != nil || strings.Contains(string(content), "name:") {
		t.Fatal(string(content), err)
	}
	if err = os.WriteFile(s.path("other"), content, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Registrations(); err == nil {
		t.Fatal("accepted duplicate connection")
	}
	if err = os.Remove(s.path("other")); err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(file, s.path("work")); err != nil {
		t.Fatal(err)
	}
	if got, err := s.GetProfile("work"); err != nil || got.ID() != p.ID() {
		t.Fatal(got, err)
	}
	if err = s.Remove(p.ID()); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(s.path("work")); !os.IsNotExist(err) {
		t.Fatal(err)
	}
}
