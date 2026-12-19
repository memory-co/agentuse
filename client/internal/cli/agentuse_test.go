package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	harnessservice "github.com/memory-co/agentuse/client/internal/service/harness"
	"github.com/memory-co/agentuse/client/internal/service/setting"
	"github.com/memory-co/agentuse/internal/securews/securewstest"
)

func TestProfileRenameUpdatesSettings(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := filepath.Join(home, "profiles")
	peer := securewstest.New(t)
	if err := runRegister([]string{"--config", dir, "--profile", "work", "--server", peer.URL, "--server-pin", peer.Pin, "--token", peer.Code}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, "setting.yaml")
	if err := os.WriteFile(path, []byte("profiles: [work, lab]\ndisable_device_ports: [work]\nlocal_http:\n  port: 8000\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := runProfile([]string{"rename", "--config", dir, "work", "office"}); err != nil {
		t.Fatal(err)
	}
	settings, err := setting.New(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg := settings.Get()
	if cfg.Profiles == nil || !slices.Equal(*cfg.Profiles, []string{"office", "lab"}) || !slices.Equal(cfg.DisableDevicePorts, []string{"office"}) || cfg.LocalHTTP.Port != 8000 {
		t.Fatal("profile references or local settings lost", cfg)
	}
	if err := runStatus([]string{"--config", dir, "--profile", "office"}); err != nil {
		t.Fatal(err)
	}
}

func TestAgentuseCommands(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("AGENTUSE_UI_ADDR", "")
	peer := securewstest.New(t)
	d := struct{ ID, SetupToken string }{"dm_test", peer.Code}
	cfg := filepath.Join(t.TempDir(), "profiles")
	t.Setenv("PATH", t.TempDir()) // 本机没有 claude / codex
	run := func(args ...string) (int, string, string) {
		var code int
		out, errOut := capture(t, func() { code = Main(append(args, "-config", cfg)) })
		return code, out, errOut
	}

	// 没注册
	if code, _, errOut := run("status"); code != 1 || !strings.Contains(errOut, "还没注册") {
		t.Fatalf("status before register: %d %q", code, errOut)
	}
	if code, _, errOut := run("daemon"); code != 1 || !strings.Contains(errOut, "还没注册") {
		t.Fatalf("daemon before register: %d %q", code, errOut)
	}
	if code, _, _ := run("register", "-server", peer.URL); code != 2 {
		t.Fatalf("register without token: %d", code)
	}
	if code, _, errOut := run("register", "-server", peer.URL, "-server-pin", peer.Pin, "-token", "st_bad"); code != 1 || !strings.Contains(errOut, "注册失败") {
		t.Fatalf("register bad token: %d %q", code, errOut)
	}
	if code, out, _ := run("register", "-server", peer.URL, "-server-pin", peer.Pin, "-token", d.SetupToken); code != 0 || !strings.Contains(out, d.ID) {
		t.Fatalf("register: %d %q", code, out)
	}
	if code, out, _ := run("status"); code != 0 || !strings.Contains(out, "正常") || !strings.Contains(out, d.ID) {
		t.Fatalf("status: %d %q", code, out)
	}

	// A clean Client has no embedded adapter packages.
	var hs []harnessservice.HarnessInfo
	code, out, _ := run("harnesses", "-json")
	if err := json.Unmarshal([]byte(out), &hs); code != 0 || err != nil || len(hs) != 4 {
		t.Fatalf("harnesses -json: %d %q", code, out)
	}

	if code, out, _ := run("harnesses"); code != 0 || !strings.Contains(out, "名字") {
		t.Fatalf("harnesses: %d %q", code, out)
	}

	// 页面上删掉后，密钥失效
	peer.Revoked.Store(true)
	if code, out, _ := run("status"); code != 0 || !strings.Contains(out, "失败") {
		t.Fatalf("status after delete: %d %q", code, out)
	}
	if code, _, errOut := run("daemon"); code != 1 || !strings.Contains(errOut, "凭据") && !strings.Contains(errOut, "authentication") {
		t.Fatalf("daemon with deleted key: %d %q", code, errOut)
	}
}
