package controller

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	agentuse "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/memory-co/agentuse/server/internal/service/file"
)

func startAndWaitExport(t *testing.T, e *env, admin string, include bool) agentuse.ServerExport {
	t.Helper()
	var job agentuse.ServerExport
	resp := e.req(admin, "POST", "/api/exports", agentuse.CreateServerExportRequest{IncludeAttachments: include}, &job)
	if resp.StatusCode != 202 || job.Status != "running" || job.ID == "" || job.IncludeAttachments != include {
		t.Fatal(resp.StatusCode, job)
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if e.req(admin, "GET", resp.Header.Get("Location"), nil, &job).StatusCode != 200 {
			t.Fatal("poll")
		}
		if job.Status != "running" {
			return job
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("export did not finish")
	return job
}

func TestServerExport(t *testing.T) {
	e := newEnv(t, Config{FilesDir: t.TempDir()})
	user, admin := e.user("admin", agentuse.RoleAdmin)
	_, member := e.user("member", agentuse.RoleUser)
	for _, route := range [][2]string{{"GET", ""}, {"POST", ""}, {"GET", "/id"}, {"DELETE", "/id"}, {"GET", "/id/download"}} {
		if c := e.code(member, route[0], "/api/exports"+route[1], nil); c != 403 {
			t.Fatal(route, c)
		}
		if c := e.code("", route[0], "/api/exports"+route[1], nil); c != 401 {
			t.Fatal(route, c)
		}
	}
	secret := "test-secret"
	for _, record := range []any{
		&models.Namespace{ID: "second", Name: "Second"},
		&models.Setting{Key: models.ServerSecuritySettingKey, Value: []byte(secret)},
		&models.Run{ID: "done", Namespace: "second", ConversationID: "conv", DeviceID: "dev", SessionID: "session", AgentID: "agent", AgentVersionID: "version", Status: "completed", AccessTokenHash: &secret},
		&models.RunEvent{RunID: "done", Namespace: "second", ConversationID: "conv", DeviceID: "dev", SessionID: "session", AgentID: "agent", AgentVersionID: "version", EventSeq: 1, Payload: `{"from":"archive"}`, Kind: "message"},
		&models.RunEvent{RunID: "live", DeviceID: "another", EventSeq: 2, Payload: `{"from":"live"}`, Kind: "message"},
	} {
		if err := e.st.DB.Create(record).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := e.st.RunService.ArchivePending(t.Context()); err != nil {
		t.Fatal(err)
	}
	var live int64
	if err := e.st.DB.Model(&models.RunEvent{}).Count(&live).Error; err != nil || live != 1 {
		t.Fatal(live, err)
	}
	const content = "attachment-only-content"
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(content)))
	for _, name := range []string{"a", "b"} {
		use := models.FileUse{ID: name, Path: models.Text(name), Filename: name}
		if err := e.st.Files.PutUse(t.Context(), e.st.DB, file.Scope{WorkspaceID: "second", Kind: "conversation", ID: "conv"}, &use, strings.NewReader(content), digest, int64(len(content)), nil); err != nil {
			t.Fatal(err)
		}
	}
	for _, include := range []bool{false, true} {
		job := startAndWaitExport(t, e, admin, include)
		if job.Status != "completed" || job.RequestedBy != user.ID || job.CompletedAt == nil {
			t.Fatal(job)
		}
		path := "/api/exports/" + job.ID
		req, _ := http.NewRequest("GET", e.ts.URL+path+"/download", nil)
		req.Header.Set("Authorization", "Bearer "+admin)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil || resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "application/zip" || int64(len(raw)) != job.SizeBytes || fmt.Sprintf("%x", sha256.Sum256(raw)) != job.SHA256 {
			t.Fatal(err, resp.StatusCode, job)
		}
		z, err := zip.NewReader(bytes.NewReader(raw), job.SizeBytes)
		if err != nil {
			t.Fatal(err)
		}
		entries := map[string][]byte{}
		var rows, files int64
		for _, f := range z.File {
			r, err := f.Open()
			if err != nil {
				t.Fatal(err)
			}
			data, err := io.ReadAll(r)
			r.Close()
			if err != nil || entries[f.Name] != nil {
				t.Fatal(f.Name, err)
			}
			entries[f.Name] = data
			if f.Name == "manifest.json" {
				var manifest struct {
					DatabaseMajor int `json:"database_major"`
				}
				if json.Unmarshal(data, &manifest) != nil || manifest.DatabaseMajor != models.DatabaseMajor {
					t.Fatal("invalid manifest")
				}
			} else if strings.HasPrefix(f.Name, "data/") {
				var records []map[string]any
				if !strings.HasSuffix(f.Name, ".json") || json.Unmarshal(data, &records) != nil || records == nil {
					t.Fatal(f.Name)
				}
				rows += int64(len(records))
				for _, needle := range []string{secret, "password_hash", "token_hash", "server.security", content} {
					if bytes.Contains(data, []byte(needle)) {
						t.Fatalf("unexpected %s in %s", needle, f.Name)
					}
				}
			} else if !include || !strings.HasPrefix(f.Name, "files/") {
				t.Fatal(f.Name)
			} else {
				files++
			}
		}
		if files != job.FileCount || rows != job.RowCount || rows == 0 || entries["manifest.json"] == nil {
			t.Fatal(files, rows, job)
		}
		if got := string(entries["files/second/"+digest]); (include && got != content) || (!include && got != "") {
			t.Fatal(got)
		}
		if !bytes.Contains(entries["data/namespaces/000001.json"], []byte("Second")) {
			t.Fatal("missing namespace")
		}
		events := string(entries["data/run_events/000001.json"])
		if strings.Count(events, "archive") != 1 || !strings.Contains(events, "live") {
			t.Fatal(events)
		}
		var jobs []agentuse.ServerExport
		if e.req(admin, "GET", "/api/exports", nil, &jobs).StatusCode != 200 || len(jobs) != 1 || jobs[0].ID != job.ID {
			t.Fatal(jobs)
		}
		if e.code(admin, "DELETE", path, nil) != 204 || e.code(admin, "GET", path+"/download", nil) != 404 {
			t.Fatal("delete failed")
		}
		if _, _, err = e.st.Files.Get(t.Context(), "exports", job.ID+".zip"); err == nil {
			t.Fatal("object not removed")
		}
	}
}

func TestExportExclusiveAndExpired(t *testing.T) {
	e := newEnv(t, Config{FilesDir: t.TempDir()})
	_, admin := e.user("admin", agentuse.RoleAdmin)
	marker := int16(1)
	j := models.ServerExport{ID: "busy", Status: "running", CreatedAt: 1, UpdatedAt: time.Now().Unix(), ActiveMarker: &marker}
	if err := e.st.DB.Create(&j).Error; err != nil {
		t.Fatal(err)
	}
	if c := e.code(admin, "POST", "/api/exports", "{}"); c != 409 {
		t.Fatal(c)
	}
	if c := e.code(admin, "DELETE", "/api/exports/busy", nil); c != 409 {
		t.Fatal(c)
	}
	if err := e.st.DB.Model(&j).Update("updated_at", 1).Error; err != nil {
		t.Fatal(err)
	}
	if j := startAndWaitExport(t, e, admin, false); j.Status != "completed" {
		t.Fatal(j)
	}
	var old agentuse.ServerExport
	if e.req(admin, "GET", "/api/exports/busy", nil, &old).StatusCode != 200 || old.Status != "failed" {
		t.Fatal(old)
	}
}

// Pause after a few bytes to exercise persisted progress independently of
// request lifetime and to ensure no partial ZIP is available on failure.
type pausedStorage struct {
	file.Backend
	release chan struct{}
}

func (b pausedStorage) Get(ctx context.Context, key string) (io.ReadCloser, int64, error) {
	r, n, err := b.Backend.Get(ctx, key)
	if err != nil {
		return nil, 0, err
	}
	return &pausedReader{ReadCloser: r, ctx: ctx, release: b.release}, n, nil
}

type pausedReader struct {
	io.ReadCloser
	ctx     context.Context
	release chan struct{}
	read    bool
}

func (r *pausedReader) Read(buf []byte) (int, error) {
	if !r.read {
		r.read = true
		return r.ReadCloser.Read(buf[:min(1, len(buf))])
	}
	select {
	case <-r.ctx.Done():
		return 0, r.ctx.Err()
	case <-r.release:
		return 0, errors.New("injected failure")
	}
}

func TestExportProgressAndFailure(t *testing.T) {
	root := t.TempDir()
	e := newEnv(t, Config{FilesDir: root})
	_, admin := e.user("admin", agentuse.RoleAdmin)
	storage := pausedStorage{Backend: file.Local{Root: root}, release: make(chan struct{})}
	e.st.ExportService.Files = file.New(storage)
	content := "attachment"
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(content)))
	use := models.FileUse{ID: "example", Path: "x", Filename: "x"}
	if err := e.st.Files.PutUse(t.Context(), e.st.DB, file.Scope{WorkspaceID: "default", Kind: "conversation", ID: "conv"}, &use, strings.NewReader(content), digest, int64(len(content)), nil); err != nil {
		t.Fatal(err)
	}
	var j agentuse.ServerExport
	resp := e.req(admin, "POST", "/api/exports", agentuse.CreateServerExportRequest{IncludeAttachments: true}, &j)
	if resp.StatusCode != 202 || j.Phase != "tables" || j.PhaseTotal == 0 {
		t.Fatal(resp.StatusCode, j)
	}
	path := resp.Header.Get("Location")
	wait := func(ready func() bool) {
		t.Helper()
		deadline := time.Now().Add(6 * time.Second)
		for time.Now().Before(deadline) {
			if e.req(admin, "GET", path, nil, &j).StatusCode != 200 {
				t.Fatal("poll failed")
			}
			if ready() {
				return
			}
			time.Sleep(40 * time.Millisecond)
		}
		t.Fatal("timeout", j)
	}
	wait(func() bool { return j.Phase == "attachments" && j.PhaseCurrent == 1 })
	if j.Status != "running" || j.RowCount == 0 || j.PhaseTotal < int64(len(content)) || e.code(admin, "GET", path+"/download", nil) != 409 {
		t.Fatal(j)
	}
	close(storage.release)
	wait(func() bool { return j.Status == "failed" })
	if j.Error == "" || j.SHA256 != "" || j.SizeBytes != 0 || e.code(admin, "GET", path+"/download", nil) != 409 {
		t.Fatal(j)
	}
	if e.code(admin, "DELETE", path, nil) != 204 {
		t.Fatal("failed job not removable")
	}
	if job := startAndWaitExport(t, e, admin, false); job.Status != "completed" {
		t.Fatal(job)
	}
}
