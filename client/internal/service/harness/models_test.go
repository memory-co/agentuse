package harness

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestAdapterModels(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell fixture")
	}
	dir := t.TempDir()
	a := Adapter{Path: filepath.Join(dir, "harnessctl")}
	script := `#!/bin/sh
[ "$#" = 1 ] && [ "$1" = models ] && [ -z "$AGENTUSE_TOKEN" ] || exit 1
printf '%s' "$RESULT"
`
	if err := os.WriteFile(a.Path, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	t.Setenv("AGENTUSE_TOKEN", "not-for-model-discovery")
	t.Setenv("RESULT", `{"models":[{"id":"provider/one"},{"id":"provider/one","name":"duplicate"},{"id":"two","name":"Two"}],"default_model":"two"}`)
	if _, err := a.Models(ctx); err == nil {
		t.Fatal("queried an unsupported adapter")
	}
	a.Manifest.Commands = []string{"models"}
	list, err := a.Models(ctx)
	if err != nil || len(list.Models) != 2 || list.Models[0].Name != "provider/one" || list.Models[1].Name != "Two" || list.DefaultModel == nil || *list.DefaultModel != "two" {
		t.Fatal(list, err)
	}
	t.Setenv("RESULT", `{"models":[],"default_model":null}`)
	if list, err = a.Models(ctx); err != nil || list.Models == nil || len(list.Models) != 0 || list.DefaultModel != nil {
		t.Fatal(list, err)
	}
	for _, bad := range []string{"{", "{}", `{"models":null}`} {
		t.Setenv("RESULT", bad)
		if _, err = a.Models(ctx); err == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
}
