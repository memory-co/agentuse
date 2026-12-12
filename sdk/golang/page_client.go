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
