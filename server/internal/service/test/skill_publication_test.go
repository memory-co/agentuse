package test

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/memory-co/agentuse/internal/testdb"

	"github.com/memory-co/agentuse/server/internal/database"

	agentuse "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/service/file"
)

func skillZIP(t *testing.T, name, body string) []byte {
	t.Helper()
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	f, _ := w.Create("SKILL.md")
	fmt.Fprintf(f, "---\nname: %s\ndescription: Test skill\n---\n%s", name, body)
	if e := w.Close(); e != nil {
		t.Fatal(e)
	}
	return b.Bytes()
}

func TestFailedSkillPublicationRollsBackReferences(t *testing.T) {
	s, u, _, _ := runFixture(t)
	ctx := context.Background()
	files, e := file.NewLocal(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	s.ConfigureFiles(files)
	_ = testdb.RejectWrite(t, s.DB, "file_use", "INSERT", "true", "forced publication failure")
	if _, e = s.AssetService.Upload(ctx, u, "", 0, agentuse.AssetUpload{Kind: "skill", Filename: "skill.zip"}, bytes.NewReader(skillZIP(t, "test", "body")), 1<<20); e == nil {
		t.Fatal("database failure ignored")
	}
	var refs int64
	if e = s.DB.Table("file_use").Where("scope_kind=?", "asset").Count(&refs).Error; e != nil || refs != 0 {
		t.Fatal("unpublished reference leaked", refs, e)
	}
	var count int
	if e = database.Row(context.Background(), s.DB, `SELECT count(*) FROM asset`).Scan(&count); e != nil || count != 0 {
		t.Fatal(count, e)
	}
}

func TestConcurrentSkillPublicationHasOneWinner(t *testing.T) {
	s, u, _, _ := runFixture(t)
	ctx := context.Background()
	files, e := file.NewLocal(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	s.ConfigureFiles(files)
	first, e := s.AssetService.Upload(ctx, u, "", 0, agentuse.AssetUpload{Kind: "skill", Filename: "skill.zip"}, bytes.NewReader(skillZIP(t, "review", "v1")), 1<<20)
	if e != nil {
		t.Fatal(e)
	}
	start := make(chan struct{})
	results := make(chan error, 2)
	for _, body := range []string{"v2a", "v2b"} {
		data := skillZIP(t, "review", body)
		go func() {
			<-start
			_, err := s.AssetService.Upload(ctx, u, first.ID, first.CurrentVersion, agentuse.AssetUpload{Kind: "skill", Filename: "skill.zip"}, bytes.NewReader(data), 1<<20)
			results <- err
		}()
	}
	close(start)
	wins, conflicts := 0, 0
	for i := 0; i < 2; i++ {
		e := <-results
		if e == nil {
			wins++
		} else if errors.Is(e, file.ErrVersionConflict) {
			conflicts++
		} else {
			t.Fatal(e)
		}
	}
	if wins != 1 || conflicts != 1 {
		t.Fatal(wins, conflicts)
	}
	var blobs int64
	if e = s.DB.Table("file").Count(&blobs).Error; e != nil || blobs != 2 {
		t.Fatal("losing upload leaked", blobs, e)
	}
	history, e := s.AssetService.Versions(ctx, u, first.ID)
	if e != nil || len(history) != 2 || history[0].Version != 2 {
		t.Fatal(history, e)
	}
}
