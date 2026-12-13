package run

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/memory-co/agentuse/client/internal/service/harness"
)

func TestModelReportsFollowInstallationChanges(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell fixture")
	}
	a := harness.Adapter{Name: "custom", Path: filepath.Join(t.TempDir(), "harnessctl"), Revision: "one"}
	a.Manifest.Commands = []string{"models"}
	if err := os.WriteFile(a.Path, []byte("#!/bin/sh\nprintf x >> \"$0.calls\"\nprintf '%s' \"$RESULT\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	d := endpointConnection{cfg: Config{RunService: &Service{}}, adapters: map[string]harness.Adapter{a.Name: a}}
	refresh := func(all, wantUpdate bool) {
		t.Helper()
		d.harnesses = harnessReport(nil, d.adapters)
		d.refreshModels(t.Context(), all)
		_, got := d.heartbeat().ModelUpdates[a.Name]
		if got != wantUpdate || len(d.heartbeat().ModelUpdates) != 0 {
			t.Fatalf("model update = %v, want %v exactly once", got, wantUpdate)
		}
	}
	const result = `{"models":[{"id":"fast"}],"default_model":"fast"}`
	t.Setenv("RESULT", result)
	refresh(true, true)
	refresh(false, false)
	if calls, err := os.ReadFile(a.Path + ".calls"); err != nil || string(calls) != "x" {
		t.Fatal("unchanged installation was re-probed", string(calls), err)
	}
	t.Setenv("RESULT", "invalid")
	refresh(true, false)
	t.Setenv("RESULT", result)
	refresh(true, false)
	t.Setenv("RESULT", `{"models":[{"id":"fast"}]}`)
	refresh(true, true)
	a.Revision = "two"
	d.adapters[a.Name] = a
	refresh(false, true)
	delete(d.adapters, a.Name)
	refresh(false, false)
	d.adapters[a.Name] = a
	refresh(false, true)
}
