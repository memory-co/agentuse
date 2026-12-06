package controller

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"testing"

	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database/models"
)

func TestFileAssetVersionLifecycle(t *testing.T) {
	e := newEnv(t, Config{FilesDir: t.TempDir(), AttachmentMaxBytes: 128})
	owner, ownerToken := e.user("asset-owner", sdk.RoleUser)
	_, readerToken := e.user("asset-reader", sdk.RoleUser)
	basePath := "/api/workspaces/default/assets"
	upload := func(token, path, filename, content string, fields map[string]string, status int) sdk.Asset {
		t.Helper()
		var body bytes.Buffer
		writer := multipart.NewWriter(&body)
		for key, value := range fields {
			if err := writer.WriteField(key, value); err != nil {
				t.Fatal(err)
			}
		}
		part, err := writer.CreateFormFile("file", filename)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(part, content); err != nil {
			t.Fatal(err)
		}
		if err := writer.Close(); err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequest(http.MethodPost, e.ts.URL+path, &body)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", writer.FormDataContentType())
		resp, err := e.ts.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != status {
			data, _ := io.ReadAll(resp.Body)
			t.Fatalf("POST %s: got %d want %d, %s", path, resp.StatusCode, status, data)
		}
		var result sdk.Asset
		if status == 201 {
			if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
				t.Fatal(err)
			}
		}
		return result
	}
	item := upload(ownerToken, basePath+"/upload", "report.txt", "version one", map[string]string{"name": "Report"}, 201)
	if item.Owner != owner.ID || item.WorkspaceID != "default" || item.Kind != "artifact" ||
		item.Name != "Report" || item.CurrentVersion != 1 || item.Filename != "report.txt" {
		t.Fatal(item)
	}
	itemPath := basePath + "/" + item.ID
	var visible []sdk.Asset
	if code := e.req(readerToken, "GET", basePath, nil, &visible).StatusCode; code != 200 || len(visible) != 1 || visible[0].ID != item.ID {
		t.Fatal(code, visible)
	}
	fields := map[string]string{"base_version": "1"}
	upload(readerToken, itemPath+"/versions", "report.txt", "not allowed", fields, 404)
	update := upload(ownerToken, itemPath+"/versions", "updated.txt", "version two", fields, 201)
	if update.CurrentVersion != 2 || update.ID != item.ID || update.Filename != "updated.txt" || update.Name != item.Name {
		t.Fatal(update)
	}
	upload(ownerToken, itemPath+"/versions", "stale.txt", "not committed", fields, 409)
	upload(ownerToken, basePath+"/upload", "oversize.txt", string(bytes.Repeat([]byte{'x'}, 129)), nil, 413)

	var versions []sdk.AssetVersion
	if code := e.req(readerToken, "GET", itemPath+"/versions", nil, &versions).StatusCode; code != 200 || len(versions) != 2 ||
		versions[0].Version != 2 || versions[1].Version != 1 || versions[0].SHA256 == versions[1].SHA256 {
		t.Fatal(code, versions)
	}
	for _, v := range versions {
		req, err := http.NewRequest(http.MethodGet, e.ts.URL+v.DownloadPath, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+readerToken)
		resp, err := e.ts.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		content, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		expected := map[int64]string{1: "version one", 2: "version two"}
		if err != nil || resp.StatusCode != 200 || string(content) != expected[v.Version] || int64(len(content)) != v.SizeBytes ||
			resp.Header.Get("Content-Disposition") != fmt.Sprintf("attachment; filename=%s", v.Filename) {
			t.Fatal(resp.StatusCode, string(content), resp.Header.Get("Content-Disposition"), err)
		}
	}
	if status := e.code(readerToken, "DELETE", itemPath, nil); status != 404 {
		t.Fatal(status)
	}
	if status := e.code(ownerToken, "DELETE", itemPath, nil); status != 204 {
		t.Fatal(status)
	}
	if status := e.code(ownerToken, "GET", versions[0].DownloadPath, nil); status != 404 {
		t.Fatal(status)
	}
	var retained int64
	if err := e.st.DB.Model(&models.FileUse{}).Where("scope_kind=? AND scope_id=?", "asset", item.ID).Count(&retained).Error; err != nil || retained != 0 {
		t.Fatal(err, retained)
	}
}
