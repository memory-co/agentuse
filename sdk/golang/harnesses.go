package agentuse

import (
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
)

type HarnessPackageVersion struct {
	ID        string   `json:"id"`
	Version   string   `json:"version"`
	Protocol  string   `json:"protocol"`
	Platforms []string `json:"platforms" nullable:"false"`
	SHA256    string   `json:"sha256"`
	Revision  string   `json:"revision"`
	SizeBytes int64    `json:"size_bytes"`
	CreatedAt int64    `json:"created_at"`
}

type HarnessPackage struct {
	ID                string                  `json:"id"`
	Name              string                  `json:"name"`
	Source            string                  `json:"source" enum:"builtin,custom"`
	SelectedVersionID string                  `json:"selected_version_id,omitempty"`
	Versions          []HarnessPackageVersion `json:"versions" nullable:"false"`
}

type SelectHarnessVersionRequest struct {
	VersionID string `json:"version_id"`
}

func (c *Client) ListHarnessPackages(ctx context.Context) ([]HarnessPackage, error) {
	var out []HarnessPackage
	err := c.do(ctx, "", "GET", "/api/harnesses/catalog", nil, &out)
	return out, err
}

func (c *Client) PublishHarnessPackage(ctx context.Context, source io.Reader) (*HarnessPackageVersion, error) {
	pr, pw := io.Pipe()
	defer pr.Close()
	mw := multipart.NewWriter(pw)
	go func() {
		part, err := mw.CreateFormFile("file", "harness.zip")
		if err == nil {
			_, err = io.Copy(part, source)
		}
		if err == nil {
			err = mw.Close()
		}
		_ = pw.CloseWithError(err)
	}()
	response, err := c.attachmentRequest(ctx, "", "POST", "/api/harnesses/catalog", mw.FormDataContentType(), pr)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	var version HarnessPackageVersion
	err = json.NewDecoder(response.Body).Decode(&version)
	return &version, err
}

func (c *Client) SelectHarnessVersion(ctx context.Context, harness, version string) error {
	return c.do(ctx, "", "PUT", "/api/harnesses/catalog/"+esc(harness)+"/selection", SelectHarnessVersionRequest{VersionID: version}, nil)
}

func (c *Client) DownloadHarnessPackage(ctx context.Context, version string) (io.ReadCloser, error) {
	response, err := c.attachmentRequest(ctx, "", "GET", "/api/harnesses/versions/"+esc(version)+"/archive", "", nil)
	if err != nil {
		return nil, err
	}
	return response.Body, nil
}
