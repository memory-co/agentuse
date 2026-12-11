package harness

import (
	"archive/zip"
	"bytes"
	"testing"
)

func TestImportRevisionMatchesInstalledDirectory(t *testing.T) {
	var raw bytes.Buffer
	archive := zip.NewWriter(&raw)
	for name, data := range map[string]string{
		"manifest.json": `{"name":"example","version":"0.1.0","protocol":"harnessctl/3","entrypoint":"harnessctl"}`,
		"harnessctl":    "#!/bin/sh\nexit 0\n",
		"lib/driver.py": "# implementation\n",
		"lib.txt":       "distribution notes\n",
	} {
		entry, err := archive.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write([]byte(data)); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}

	service := Service{Root: t.TempDir()}
	adapter, err := service.Import(bytes.NewReader(raw.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	got, err := service.ResolveRevision("example", adapter.Revision, "")
	if err != nil || got.Path != adapter.Path {
		t.Fatalf("resolve installed revision = %q, %v, want %q", got.Path, err, adapter.Path)
	}
}
