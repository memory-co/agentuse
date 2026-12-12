package file

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPreviewBackendRanges(t *testing.T) {
	const data = "0123456789"
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") != "bytes=7-9" || r.Header.Get("Authorization") == "" {
			t.Errorf("unexpected range request %v", r.Header.Get("Range"))
		}
		switch {
		case strings.HasSuffix(r.URL.Path, "/ignored"):
			fmt.Fprint(w, data)
			return
		case strings.HasSuffix(r.URL.Path, "/wrong"):
			w.Header().Set("Content-Range", "bytes 0-2/10")
		default:
			w.Header().Set("Content-Range", "bytes 7-9/10")
		}
		w.WriteHeader(http.StatusPartialContent)
		fmt.Fprint(w, data[7:])
	}))
	defer ts.Close()
	s3, err := NewS3(S3Config{Endpoint: ts.URL, Bucket: "bucket", AccessKey: "test", SecretKey: "test"})
	if err != nil {
		t.Fatal(err)
	}
	oss, err := NewOSS(OSSConfig{Endpoint: ts.URL, Region: "cn-hangzhou", Bucket: "bucket", AccessKey: "test", SecretKey: "test"})
	if err != nil {
		t.Fatal(err)
	}
	local, err := NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := local.Put(ctx, "files", "pdf", strings.NewReader(data), true); err != nil {
		t.Fatal(err)
	}
	for name, service := range map[string]*Service{"s3": s3, "oss": oss, "local": local} {
		t.Run(name, func(t *testing.T) {
			r, size, err := service.backend.GetRange(ctx, "files/pdf", 7, 3)
			if err != nil {
				t.Fatal(err)
			}
			b, err := io.ReadAll(r)
			r.Close()
			if err != nil || size != 10 || string(b) != "789" {
				t.Fatal(size, string(b), err)
			}
			for _, q := range [][2]int64{{-1, 1}, {0, 0}, {math.MaxInt64, 2}} {
				if _, _, err := service.backend.GetRange(ctx, "files/pdf", q[0], q[1]); !errors.Is(err, ErrRange) {
					t.Errorf("accepted %v", q)
				}
			}
			if name != "local" {
				for _, key := range []string{"ignored", "wrong"} {
					if r, _, err := service.backend.GetRange(ctx, "files/"+key, 7, 3); err == nil {
						r.Close()
						t.Errorf("accepted %s range", key)
					}
				}
			}
		})
	}
}
