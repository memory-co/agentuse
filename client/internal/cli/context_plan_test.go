package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	sdk "github.com/memory-co/agentuse/sdk/golang"
)

func TestReadCoordinationPlan(t *testing.T) {
	root := t.TempDir()
	workspace := filepath.Join(root, "workspace")
	if err := os.Mkdir(workspace, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "outside"), []byte("outside"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readCoordinationPlan(workspace, "../outside"); err == nil {
		t.Fatal("read outside workspace")
	}
	for _, tc := range []struct {
		text  string
		valid bool
	}{
		{"", true}, {"## 进展", true}, {strings.Repeat("x", sdk.MaxCoordinationPlanBytes), true},
		{strings.Repeat("x", sdk.MaxCoordinationPlanBytes+1), false}, {"\x00", false}, {"\xff", false},
	} {
		if err := os.WriteFile(filepath.Join(workspace, "plan.md"), []byte(tc.text), 0600); err != nil {
			t.Fatal(err)
		}
		got, err := readCoordinationPlan(workspace, "plan.md")
		if (err == nil) != tc.valid || tc.valid && got != tc.text {
			t.Fatalf("plan of %d bytes, valid=%t, err=%v", len(tc.text), tc.valid, err)
		}
	}
}
