package file

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
)

func TestOSSStorage(t *testing.T) {
	const key = "/bucket/prefix/files/report.txt"
	const content = "report contents"
	var mu sync.Mutex
	stored := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if !strings.HasPrefix(r.Header.Get("Authorization"), "OSS4-HMAC-SHA256 ") {
			t.Error("unsigned OSS request")
		}
		if r.Header.Get("X-Oss-Security-Token") != "session" {
			t.Error("missing OSS session token")
		}
		if r.URL.Query().Get("list-type") == "2" {
			if r.URL.Query().Get("prefix") != "prefix/files/" {
				t.Errorf("wrong OSS prefix: %q", r.URL.RawQuery)
			}
			w.Header().Set("Content-Type", "application/xml")
			if r.URL.Query().Get("continuation-token") == "" {
				fmt.Fprint(w, "<ListBucketResult><IsTruncated>true</IsTruncated><NextContinuationToken>page2</NextContinuationToken></ListBucketResult>")
			} else {
				fmt.Fprint(w, "<ListBucketResult><IsTruncated>false</IsTruncated><Contents><Key>prefix/files/report.txt</Key><Size>15</Size></Contents></ListBucketResult>")
			}
			return
		}
		if r.URL.Path != key {
			t.Errorf("unexpected OSS path: %q", r.URL.Path)
		}
		switch r.Method {
		case http.MethodPut:
			if r.Header.Get("X-Oss-Forbid-Overwrite") != "true" {
				t.Error("OSS request allows overwrite")
			}
			if stored {
				w.Header().Set("Content-Type", "application/xml")
				w.WriteHeader(http.StatusConflict)
				fmt.Fprint(w, "<Error><Code>FileAlreadyExists</Code></Error>")
				return
			}
			body, _ := io.ReadAll(r.Body)
			if string(body) != content {
				t.Errorf("published %q", body)
			}
			stored = true
		case http.MethodGet:
			if !stored {
				w.Header().Set("Content-Type", "application/xml")
				w.WriteHeader(http.StatusNotFound)
				fmt.Fprint(w, "<Error><Code>NoSuchKey</Code></Error>")
				return
			}
			fmt.Fprint(w, content)
		case http.MethodDelete:
			stored = false
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	t.Cleanup(server.Close)
	service, err := NewOSS(OSSConfig{Endpoint: server.URL, Region: "cn-hangzhou", Bucket: "bucket", Prefix: "prefix", AccessKey: "test", SecretKey: "test", Token: "session"})
	if err != nil {
		t.Fatal(err)
	}
	if kind, path := service.backend.Location("files/report.txt"); kind != "oss" || path != "oss://bucket/prefix/files/report.txt" {
		t.Fatal("incorrect physical OSS location", kind, path)
	}
	ctx := context.Background()
	if err := service.Put(ctx, "files", "report.txt", strings.NewReader(content), true); err != nil {
		t.Fatal(err)
	}
	if err := service.Put(ctx, "files", "report.txt", strings.NewReader("changed"), true); !errors.Is(err, ErrExists) {
		t.Fatal(err)
	}
	stream, size, err := service.Get(ctx, "files", "report.txt")
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(stream)
	stream.Close()
	if err != nil || size != int64(len(content)) || string(body) != content {
		t.Fatal(size, string(body), err)
	}
	objects, err := service.List(ctx, "files", "")
	if err != nil || len(objects) != 1 || objects[0].Path != "report.txt" {
		t.Fatal(objects, err)
	}
	if err := service.Delete(ctx, "files", "report.txt"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := service.Get(ctx, "files", "report.txt"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
}
