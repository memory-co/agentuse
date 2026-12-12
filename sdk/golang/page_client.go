package agentuse

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/url"
)

// RenderPage returns the rendered document. The caller closes the response.
func (c *Client) RenderPage(ctx context.Context, request RenderRequest, format string) (io.ReadCloser, error) {
	b, err := json.Marshal(request)
	if err != nil {
		return nil, err
	}
	resp, err := c.attachmentRequest(ctx, "", "POST", "/api/pages/render?format="+url.QueryEscape(format), "application/json", bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	return resp.Body, nil
}

// ListPages returns only pages in the caller's scope (the originating conversation for a run).
func (c *Client) ListPages(ctx context.Context) ([]Page, error) {
	var rows []Page
	err := c.do(ctx, "", "GET", "/api/pages", nil, &rows)
	return rows, err
}

// SavePage creates a page or writes a new revision against its exact base version.
func (c *Client) SavePage(ctx context.Context, in PageInput) (Page, error) {
	method, path := "POST", "/api/pages"
	if in.BaseVersion != 0 {
		method, path = "PUT", "/api/pages/"+url.PathEscape(in.Name)+"/source"
	}
	var out Page
	err := c.do(ctx, "", method, path, in, &out)
	return out, err
}
