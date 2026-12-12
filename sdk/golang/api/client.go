// Package api contains the typed HTTP contract generated from the Server's
// OpenAPI document. Use agentuse.Client.API to bind credentials and namespace.
package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
)

// Transport sends an authenticated request and returns an open 2xx response.
type Transport func(context.Context, string, string, http.Header, io.Reader) (*http.Response, error)

type Client struct {
	namespace string
	send      Transport
}

func New(namespace string, send Transport) *Client {
	return &Client{namespace: namespace, send: send}
}

// Ptr makes optional fields explicit, including zero and false.
func Ptr[T any](v T) *T { return &v }

func optional[T any](v *T) any {
	if v == nil {
		return nil
	}
	return *v
}

type Upload struct {
	Filename string
	Reader   io.Reader
}

type values map[string]any

type request struct {
	path        map[string]string
	query, form values
	byteRange   string
	file        *Upload
	raw         io.Reader
	body        any
}

func (v values) encoded() url.Values {
	out := url.Values{}
	for k, value := range v {
		if value != nil {
			out.Set(k, fmt.Sprint(value))
		}
	}
	return out
}

// Only the envelope is buffered. The caller owns the file reader.
func (r request) encode(headers http.Header) (io.Reader, error) {
	switch {
	case r.file != nil:
		if r.file.Reader == nil || r.file.Filename == "" || strings.ContainsAny(r.file.Filename, "\r\n\"/\\") {
			return nil, fmt.Errorf("invalid upload")
		}
		var b bytes.Buffer
		w := multipart.NewWriter(&b)
		for k, v := range r.form.encoded() {
			if err := w.WriteField(k, v[0]); err != nil {
				return nil, err
			}
		}
		if _, err := w.CreateFormFile("file", r.file.Filename); err != nil {
			return nil, err
		}
		split := b.Len()
		if err := w.Close(); err != nil {
			return nil, err
		}
		headers.Set("Content-Type", w.FormDataContentType())
		return io.MultiReader(bytes.NewReader(b.Bytes()[:split]), r.file.Reader, bytes.NewReader(b.Bytes()[split:])), nil
	case r.raw != nil:
		headers.Set("Content-Type", "application/octet-stream")
		return r.raw, nil
	case r.body != nil:
		data, err := json.Marshal(r.body)
		if err != nil {
			return nil, err
		}
		headers.Set("Content-Type", "application/json")
		return bytes.NewReader(data), nil
	}
	return nil, nil
}

func stream(ctx context.Context, c *Client, method, path string, r request) (*http.Response, error) {
	if strings.Contains(path, "{namespace}") {
		if r.path == nil {
			r.path = map[string]string{}
		}
		r.path["namespace"] = c.namespace
	}
	for key, value := range r.path {
		parts := []string{value}
		if key == "path" {
			parts = strings.Split(parts[0], "/")
		}
		for i, part := range parts {
			if part == "" || part == "." || part == ".." {
				return nil, fmt.Errorf("invalid path parameter %q", key)
			}
			parts[i] = url.PathEscape(part)
		}
		path = strings.ReplaceAll(path, "{"+key+"}", strings.Join(parts, "/"))
	}
	if query := r.query.encoded().Encode(); query != "" {
		path += "?" + query
	}
	headers := make(http.Header)
	if r.byteRange != "" {
		headers.Set("Range", r.byteRange)
	}
	body, err := r.encode(headers)
	if err != nil {
		return nil, err
	}
	return c.send(ctx, method, path, headers, body)
}

func decode[T any](ctx context.Context, c *Client, method, path string, r request) (T, error) {
	var out T
	res, err := stream(ctx, c, method, path, r)
	if err != nil {
		return out, err
	}
	defer res.Body.Close()
	err = json.NewDecoder(res.Body).Decode(&out)
	return out, err
}

func noContent(ctx context.Context, c *Client, method, path string, r request) error {
	res, err := stream(ctx, c, method, path, r)
	if err != nil {
		return err
	}
	return res.Body.Close()
}
