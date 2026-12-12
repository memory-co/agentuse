package controller

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/service/file"
)

func previewUpload(t *testing.T, f *attachmentFixture, name, data string) string {
	t.Helper()
	status, a := rawUpload(t, f, f.token, name, data, nil)
	if status != 201 {
		t.Fatal(status)
	}
	return strings.TrimSuffix(a.DownloadPath, "/content") + "/preview"
}

func TestTextPreview(t *testing.T) {
	f := attachmentEnv(t, 2<<20, 4<<20)
	e := f.e
	p := previewUpload(t, f, "data.bin", "ab你好")
	var info file.PreviewInfo
	resp := e.req(f.token, "GET", p, nil, &info)
	if resp.StatusCode != 200 || !info.CanPreview || info.Kind != "text" || info.SizeBytes != 8 ||
		resp.Header.Get("Cache-Control") != "private, no-store" || resp.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal(resp.Status, resp.Header, info)
	}
	var chunk file.TextChunk
	if e.req(f.token, "GET", p+"/text?limit=6", nil, &chunk).StatusCode != 200 || chunk.Text != "ab你" || chunk.NextOffset == nil || *chunk.NextOffset != 5 {
		t.Fatal(chunk)
	}
	if e.req(f.token, "GET", p+"/text?limit=6&offset=5", nil, &chunk).StatusCode != 200 || chunk.Text != "好" || chunk.NextOffset != nil {
		t.Fatal(chunk)
	}
	for _, path := range []string{"/text?offset=3", "/text?offset=-1", "/text?offset=9", "/text?limit=3", "/text?limit=0", "/text?limit=262145", "/text?offset=0&offset=1", "/zip"} {
		if got := e.code(f.token, "GET", p+path, nil); got != 400 {
			t.Errorf("%s = %d", path, got)
		}
	}
	for _, path := range []string{p, p + "/text"} {
		if got := e.code("", "GET", path, nil); got != 401 {
			t.Fatal(got)
		}
		other, _, err := e.st.ConversationService.CreateConversation(context.Background(), f.u, "", "other", "", nil, nil, "", 0, nil)
		if err != nil {
			t.Fatal(err)
		}
		if got := e.code(f.token, "GET", strings.Replace(path, f.conversation.ID, other.ID, 1), nil); got != 404 {
			t.Fatal("scope", got)
		}
	}
	large := strings.Repeat("a", 8191) + "好" + strings.Repeat("b", 1<<20)
	path := previewUpload(t, f, "large", large)
	if e.req(f.token, "GET", path, nil, &info).StatusCode != 200 || !info.CanPreview {
		t.Fatal(info)
	}
	if e.req(f.token, "GET", path+"/text", nil, &chunk).StatusCode != 200 || chunk.Text != large[:65536] {
		t.Fatal("large first chunk")
	}
	if e.req(f.token, "GET", path+"/text?offset=65536", nil, &chunk).StatusCode != 200 || chunk.Text != large[65536:131072] {
		t.Fatal("large second chunk")
	}
	empty := previewUpload(t, f, "empty", "")
	if e.req(f.token, "GET", empty+"/text", nil, &chunk).StatusCode != 200 || chunk.Text != "" || chunk.NextOffset != nil {
		t.Fatal("empty", chunk)
	}
	bad := previewUpload(t, f, "binary.txt", "a\x00b")
	if e.req(f.token, "GET", bad, nil, &info).StatusCode != 200 || info.CanPreview || info.Reason != "unsupported_type" {
		t.Fatal(info)
	}
	late := previewUpload(t, f, "late.txt", strings.Repeat("a", 65536)+"\xff")
	if e.code(f.token, "GET", late+"/text?offset=65536", nil) != 422 {
		t.Fatal("invalid text")
	}
	if e.code(f.token, "DELETE", strings.TrimSuffix(p, "/preview"), nil) != 204 || e.code(f.token, "GET", p+"/text?offset=5", nil) != 404 {
		t.Fatal("deleted revision")
	}
}

func previewArchive(t *testing.T, names ...string) []byte {
	t.Helper()
	var buf bytes.Buffer
	writer := zip.NewWriter(&buf)
	if err := writer.SetComment("archive comment"); err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		w, err := writer.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasSuffix(name, "/") {
			if _, err := io.WriteString(w, "data"); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestZIPPreview(t *testing.T) {
	f := attachmentEnv(t, 1<<20, 4<<20)
	e := f.e
	archive := previewArchive(t, "README", "src/lib/z", "src/b", "empty/", "src/c")
	p := previewUpload(t, f, "archive.dat", string(archive))
	var info file.PreviewInfo
	if e.req(f.token, "GET", p, nil, &info).StatusCode != 200 || info.Kind != "zip" {
		t.Fatal(info)
	}
	var page file.ZIPPage
	get := func(q string) {
		t.Helper()
		if status := e.req(f.token, "GET", p+"/zip"+q, nil, &page).StatusCode; status != 200 {
			t.Fatal(q, status)
		}
	}
	get("?limit=2")
	if len(page.Entries) != 2 || page.Entries[0].Name != "empty" || page.Entries[1].Name != "src" || page.Entries[1].Kind != "directory" || page.NextCursor == nil {
		t.Fatal(page)
	}
	cursor := *page.NextCursor
	get("?cursor=" + cursor)
	if len(page.Entries) != 1 || page.Entries[0].Name != "README" || *page.Entries[0].SizeBytes != 4 || page.Entries[0].CompressedBytes == nil || page.NextCursor != nil {
		t.Fatal(page)
	}
	get("?dir=src")
	if len(page.Entries) != 3 || page.Entries[0].Name != "lib" || page.Entries[1].Name != "b" {
		t.Fatal(page)
	}
	get("?dir=empty")
	if page.Entries == nil || len(page.Entries) != 0 {
		t.Fatal("empty directory", page)
	}
	for _, q := range []string{"dir=src&cursor=" + cursor, "dir=..", "dir=/src", "dir=README", "limit=0", "limit=201", "cursor=bad"} {
		if got := e.code(f.token, "GET", p+"/zip?"+q, nil); got != 400 {
			t.Fatal(q, got)
		}
	}
	other := previewUpload(t, f, "other.zip", string(archive))
	if e.code(f.token, "GET", other+"/zip?cursor="+cursor, nil) != 400 {
		t.Fatal("cross-version cursor")
	}
	for i, names := range [][]string{{"../bad"}, {"/abs"}, {"C:/bad"}, {`a\b`}, {"a", "a/"}, {"a", "a"}, {"a", "a/child"}} {
		path := previewUpload(t, f, fmt.Sprintf("bad%d", i), string(previewArchive(t, names...)))
		if got := e.code(f.token, "GET", path+"/zip", nil); got != 422 {
			t.Fatal(names, got)
		}
	}
	empty := previewUpload(t, f, "empty.zip", string(previewArchive(t)))
	if e.req(f.token, "GET", empty+"/zip", nil, &page).StatusCode != 200 || len(page.Entries) != 0 {
		t.Fatal(page)
	}
	broken := previewUpload(t, f, "broken.zip", "PK\x03\x04broken")
	if e.req(f.token, "GET", broken, nil, &info).StatusCode != 200 || info.CanPreview || info.Reason != "invalid_format" {
		t.Fatal(info)
	}
	end := bytes.LastIndex(archive, []byte("PK\x05\x06"))
	binary.LittleEndian.PutUint16(archive[end+10:], 10001)
	huge := previewUpload(t, f, "huge.zip", string(archive))
	if e.req(f.token, "GET", huge, nil, &info).StatusCode != 200 || info.CanPreview || info.Reason != "limit_exceeded" || e.code(f.token, "GET", huge+"/zip", nil) != 422 {
		t.Fatal(info)
	}
}

func TestPDFPreview(t *testing.T) {
	f := attachmentEnv(t, 2<<20, 4<<20)
	data := "%PDF-1.7\n" + strings.Repeat("x", 1<<20) + "%%EOF"
	path := previewUpload(t, f, "report", data)
	var info file.PreviewInfo
	if f.e.req(f.token, "GET", path, nil, &info).StatusCode != 200 || info.Kind != "pdf" {
		t.Fatal(info)
	}
	for _, span := range []string{"", "bytes=1-", "bytes=-10", "bytes=0-1,5-6", "bytes=0-1048576", "bytes=6-5", "bytes=0-x", "items=1-2"} {
		if code := f.e.req(f.token, "GET", path+"/pdf", nil, nil, "Range", span).StatusCode; code != 400 {
			t.Error(span, code)
		}
	}
	resp := f.e.req(f.token, "GET", path+"/pdf", nil, nil, "Range", "bytes=2000000-2000001")
	if resp.StatusCode != 416 || resp.Header.Get("Content-Range") != fmt.Sprintf("bytes */%d", len(data)) {
		t.Fatal(resp.Status, resp.Header)
	}
	start := len(data) - 5
	req, _ := http.NewRequest("GET", f.e.ts.URL+path+"/pdf", nil)
	req.AddCookie(f.e.browserSession(f.u))
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", start, len(data)+2))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil || string(body) != "%%EOF" || resp.StatusCode != 206 || resp.ContentLength != 5 || resp.Header.Get("Content-Type") != "application/pdf" ||
		resp.Header.Get("Content-Range") != fmt.Sprintf("bytes %d-%d/%d", start, len(data)-1, len(data)) {
		t.Fatal(resp.Status, resp.Header, string(body), err)
	}
}

func TestAssetPreviewPinsAuthorizedRevision(t *testing.T) {
	e := newEnv(t, Config{FilesDir: t.TempDir()})
	_, owner := e.user("owner", sdk.RoleUser)
	_, reader := e.user("reader", sdk.RoleUser)
	client := sdk.New(e.ts.URL, owner)
	spec := sdk.AssetUpload{Kind: "file", Filename: "notes.txt", Visibility: "private"}
	asset, err := client.PublishAsset(context.Background(), "", "", 0, spec, strings.NewReader("original"))
	if err != nil {
		t.Fatal(err)
	}
	path := "/apis/agentuse.net/v1/namespaces/default/assets/" + asset.ID + "/versions/1/preview"
	if e.code(owner, "GET", path, nil) != 200 || e.code(reader, "GET", path, nil) != 404 {
		t.Fatal("asset scope")
	}
	if _, err = client.PublishAsset(context.Background(), "", asset.ID, 1, spec, strings.NewReader("updated")); err != nil {
		t.Fatal(err)
	}
	var got file.TextChunk
	if e.req(owner, "GET", path+"/text?offset=2", nil, &got).StatusCode != 200 || got.Text != "iginal" {
		t.Fatal(got)
	}
	if e.code(reader, "GET", path+"/text", nil) != 404 {
		t.Fatal("unauthorized continuation")
	}
}
