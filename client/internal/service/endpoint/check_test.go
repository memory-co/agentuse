package endpoint

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/memory-co/agentuse/internal/securews"
	"github.com/memory-co/agentuse/internal/securews/securewstest"
	"gopkg.in/yaml.v3"
)

func TestCheckKey(t *testing.T) {
	peer := securewstest.New(t)
	svc := Service{Path: filepath.Join(t.TempDir(), "profiles")}
	ep, err := svc.Register(context.Background(), peer.URL, peer.Pin, peer.Code)
	if err != nil {
		t.Fatal(err)
	}
	me, err := CheckKey(context.Background(), ep)
	if err != nil || me.DeviceID != ep.DeviceID {
		t.Fatal(me, err)
	}
	peer.Revoked.Store(true)
	if _, err = CheckKey(context.Background(), ep); err == nil {
		t.Fatal("revoked certificate accepted")
	}
	if _, err = CheckKey(context.Background(), Profile{ServerURL: peer.URL}); !errors.Is(err, ErrUnauthorized) {
		t.Fatal("legacy bearer accepted", err)
	}
	if _, err = svc.Register(context.Background(), peer.URL, peer.Pin, "st_good"); err == nil {
		t.Fatal("plaintext installation token accepted")
	}
}

func TestProfileRejectsPlaintextKey(t *testing.T) {
	peer := securewstest.New(t)
	path := filepath.Join(t.TempDir(), "profiles")
	if err := os.MkdirAll(path, 0700); err != nil {
		t.Fatal(err)
	}
	bad := filepath.Join(path, "old.yaml")
	legacy := fmt.Sprintf("server_url: %s\nenabled: true\ndevice_id: old-device\ndevice_key: dk_legacy\n", peer.URL)
	if err := os.WriteFile(bad, []byte(legacy), 0600); err != nil {
		t.Fatal(err)
	}
	svc := Service{Path: path}
	if _, err := svc.Registrations(); err == nil {
		t.Fatal("legacy key enabled runtime fallback")
	}
	if _, err := svc.Register(context.Background(), peer.URL, peer.Pin, peer.Code); err == nil {
		t.Fatal("rewrote invalid profile file")
	}
	if err := os.Remove(bad); err != nil {
		t.Fatal(err)
	}
	ep, err := svc.Register(context.Background(), peer.URL, peer.Pin, peer.Code)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = svc.Registrations(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(svc.path(ep.Name))
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"device_key:", "dk_legacy", "private_key", "BEGIN PRIVATE KEY"} {
		if strings.Contains(string(raw), secret) {
			t.Fatal("registration YAML persisted secret", secret)
		}
	}
	credentials, err := ep.Credentials()
	if err != nil || len(credentials.PrivateKey) == 0 {
		t.Fatal("private credential file unavailable", err)
	}
	info, err := os.Stat(svc.path(ep.Name))
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("private material permissions", info, err)
	}
}

func TestPortableProfileAndRenewal(t *testing.T) {
	peer := securewstest.New(t)
	ctx := context.Background()
	s := Service{Path: t.TempDir()}
	draft := fmt.Sprintf("server: %s\nnamespace: default\ncertificate-authority-data: %s\n", peer.URL, base64.StdEncoding.EncodeToString(peer.Identity.CA))
	if err := os.WriteFile(s.path("work"), []byte(draft), 0644); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []struct{ server, pin, ns string }{{"https://other.example", "", ""}, {"", strings.Repeat("0", 64), ""}, {"", "", "other"}} {
		if _, err := s.RegisterProfile(ctx, "work", bad.server, bad.pin, peer.Code, bad.ns); err == nil {
			t.Fatal("conflicting registration accepted")
		}
	}
	profile, err := s.RegisterProfile(ctx, "work", "", "", peer.Code)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(s.path("work"))
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]string
	if err := yaml.Unmarshal(raw, &fields); err != nil || len(fields) != 6 {
		t.Fatal("expected six top-level profile fields")
	}
	original, err := securews.ImportDeviceKey(peer.Code)
	if err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{
		"server": peer.URL, "namespace": "default", "client-id": profile.DeviceID,
		"certificate-authority-data": base64.StdEncoding.EncodeToString(peer.Identity.CA),
		"client-key-data":            base64.StdEncoding.EncodeToString(original.PrivateKey),
		"client-certificate-data":    profile.Auth.Certificate,
	} {
		if want == "" || fields[key] != want {
			t.Fatalf("incorrect profile field %s", key)
		}
	}
	summary, err := json.Marshal(profile)
	if err != nil || bytes.Contains(summary, []byte(profile.Auth.PrivateKey)) || strings.Contains(fmt.Sprintf("%+v", profile), profile.Auth.PrivateKey) {
		t.Fatal("profile secret in diagnostics")
	}
	other := Service{Path: t.TempDir()}
	if err = os.WriteFile(other.path("lab"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	p, err := other.GetProfile("lab")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = CheckKey(ctx, p); err != nil {
		t.Fatal(err)
	}
	old, err := p.Credentials()
	if err != nil {
		t.Fatal(err)
	}
	csr, err := old.CSR()
	if err != nil {
		t.Fatal(err)
	}
	cert, err := peer.Identity.Issue(csr, p.DeviceID, 1, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	next := *old
	next.Certificate = cert
	if err = other.RenameProfile("lab", "renamed"); err != nil {
		t.Fatal(err)
	}
	if err = other.Renew(p.ID(), old, &next); err != nil {
		t.Fatal(err)
	}
	if err = other.Renew(p.ID(), old, old); err == nil {
		t.Fatal("stale renewal replaced newer credentials")
	}
	fresh, err := other.GetProfile("renamed")
	if err != nil || fresh.Auth.Certificate == p.Auth.Certificate || fresh.Auth.PrivateKey != p.Auth.PrivateKey {
		t.Fatal("incorrect credential rotation", err)
	}
	if _, err = CheckKey(ctx, fresh); err != nil {
		t.Fatal(err)
	}
	if err = other.Remove(fresh.ID()); err != nil {
		t.Fatal(err)
	}
	if err = other.Renew(p.ID(), &next, old); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("revived deleted profile", err)
	}
}
