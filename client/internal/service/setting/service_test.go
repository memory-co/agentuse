package setting

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSettingsFilesValidateAndRetainLastValidSnapshot(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	path := filepath.Join(home, ".agentuse", "setting.yaml")
	s, e := New(path)
	if e != nil {
		t.Fatal(e)
	}
	v := s.Get()
	if v.LocalHTTP.Port != 7801 || v.Session.Quota != nil {
		t.Fatal(v)
	}
	v.Session.Quota = &Quota{MaxBytes: 0}
	if e = s.Save(v); e == nil {
		t.Fatal("invalid quota accepted")
	}
	if s.Get().Session.Quota != nil {
		t.Fatal("invalid setting applied")
	}
	os.WriteFile(path, []byte("execution:\n  max_running_runs: 1\n"), 0600)
	if _, e = New(path); e == nil {
		t.Fatal("obsolete setting accepted")
	}
	if s.Get().LocalHTTP.Port != 7801 {
		t.Fatal("last valid setting lost")
	}
	v = Defaults()
	for _, root := range []string{home, "/", filepath.Join(home, ".agentuse", "harness"), filepath.Join(home, ".claude", "sessions")} {
		v.Session.WorkRoot = root
		if e = v.Validate(); e == nil {
			t.Fatal("unsafe root accepted", root)
		}
	}
}

func TestProfileSelection(t *testing.T) {
	for _, tc := range []struct {
		yaml      string
		work, lab bool
	}{
		{"{}", true, true}, {"profiles: []", false, false}, {"profiles: [work]", true, false},
	} {
		path := filepath.Join(t.TempDir(), "setting.yaml")
		if err := os.WriteFile(path, []byte(tc.yaml), 0600); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			service, err := New(path)
			if err != nil {
				t.Fatal(err)
			}
			v := service.Get()
			if v.Selects("work") != tc.work || v.Selects("lab") != tc.lab {
				t.Fatal(tc.yaml)
			}
			if err = service.Save(v); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestFirstStartProfiles(t *testing.T) {
	for _, registered := range []bool{false, true} {
		dir := t.TempDir()
		path := filepath.Join(dir, "setting.yaml")
		profiles := filepath.Join(dir, "profiles")
		if err := os.Mkdir(profiles, 0700); err != nil {
			t.Fatal(err)
		}
		work := filepath.Join(profiles, "work.yaml")
		if registered {
			if err := os.WriteFile(work, []byte("server: https://example.com"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		for range 2 {
			service, err := New(path)
			if err != nil {
				t.Fatal(err)
			}
			cfg := service.Get()
			if cfg.Server.Enabled == registered || cfg.Selects("self") != cfg.Server.Enabled || !cfg.Selects("work") {
				t.Fatalf("unexpected default for registered=%t", registered)
			}
			if registered {
				if err := os.Remove(work); err != nil && !os.IsNotExist(err) {
					t.Fatal(err)
				}
			} else if err := os.WriteFile(work, []byte("server: https://example.com"), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
}
