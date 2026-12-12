package agentuse

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"strconv"
	"strings"
)

func (c *Client) PublishAgentVersion(ctx context.Context, user, id string, req PublishAgentVersionRequest) (*AgentVersion, error) {
	var v AgentVersion
	return &v, c.do(ctx, user, "POST", "/api/agents/"+esc(id)+"/versions", req, &v)
}

func (c *Client) ListAgentVersions(ctx context.Context, user, id string) ([]AgentVersion, error) {
	var vs []AgentVersion
	return vs, c.do(ctx, user, "GET", "/api/agents/"+esc(id)+"/versions", nil, &vs)
}

func (c *Client) GetAgentVersion(ctx context.Context, user, id, version string) (*AgentVersion, error) {
	var v AgentVersion
	return &v, c.do(ctx, user, "GET", "/api/agents/"+esc(id)+"/versions/"+esc(version), nil, &v)
}

func (c *Client) ListAssets(ctx context.Context, user string) ([]Asset, error) {
	var v []Asset
	return v, c.do(ctx, user, "GET", "/api/assets", nil, &v)
}

func (c *Client) GetAsset(ctx context.Context, user, id string) (*Asset, error) {
	var v Asset
	return &v, c.do(ctx, user, "GET", "/api/assets/"+esc(id), nil, &v)
}

func (c *Client) ListAssetVersions(ctx context.Context, user, id string) ([]AssetVersion, error) {
	var v []AssetVersion
	return v, c.do(ctx, user, "GET", "/api/assets/"+esc(id)+"/versions", nil, &v)
}

func (c *Client) GetAssetVersion(ctx context.Context, user, id string, version int64) (*AssetVersion, error) {
	var v AssetVersion
	return &v, c.do(ctx, user, "GET", "/api/assets/"+esc(id)+"/versions/"+strconv.FormatInt(version, 10), nil, &v)
}

func (c *Client) DeleteAsset(ctx context.Context, user, id string) error {
	return c.do(ctx, user, "DELETE", "/api/assets/"+esc(id), nil, nil)
}

// PublishAsset creates an asset or appends a revision to an existing one.
func (c *Client) PublishAsset(ctx context.Context, user, id string, base int64, input AssetUpload, source io.Reader) (*Asset, error) {
	if source == nil || input.Filename == "" || strings.ContainsAny(input.Filename, "\r\n") {
		return nil, errors.New("asset content and a valid filename are required")
	}
	path := "/api/assets/upload"
	fields := map[string]string{"code": input.Code, "kind": input.Kind, "name": input.Name, "description": input.Description, "visibility": input.Visibility}
	if input.Access != nil {
		if input.Visibility != "" || id != "" {
			return nil, errors.New("access is only supported on creation without visibility")
		}
		access, err := json.Marshal(input.Access)
		if err != nil {
			return nil, err
		}
		fields["access"] = string(access)
	}
	if id != "" {
		path = "/api/assets/" + esc(id) + "/versions"
		fields = map[string]string{"base_version": strconv.FormatInt(base, 10)}
	}
	pr, pw := io.Pipe()
	defer pr.Close()
	mw := multipart.NewWriter(pw)
	go func() {
		var err error
		for key, value := range fields {
			if value != "" {
				if err = mw.WriteField(key, value); err != nil {
					break
				}
			}
		}
		if err == nil {
			var part io.Writer
			part, err = mw.CreateFormFile("file", input.Filename)
			if err == nil {
				_, err = io.Copy(part, source)
			}
		}
		if err == nil {
			err = mw.Close()
		}
		_ = pw.CloseWithError(err)
	}()
	response, err := c.attachmentRequest(ctx, user, "POST", path, mw.FormDataContentType(), pr)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	var v Asset
	err = json.NewDecoder(response.Body).Decode(&v)
	return &v, err
}

// DownloadAssetVersion returns the immutable asset; the caller must close the stream.
func (c *Client) DownloadAssetVersion(ctx context.Context, user, id string, version int64) (io.ReadCloser, error) {
	response, err := c.attachmentRequest(ctx, user, "GET", "/api/assets/"+esc(id)+"/versions/"+strconv.FormatInt(version, 10)+"/content", "", nil)
	if err != nil {
		return nil, err
	}
	return response.Body, nil
}

// GetMessageContext asks Server to assemble the missing shared messages for the
// local conversation Client has selected. It does not create or submit native input.
func (c *Client) GetMessageContext(ctx context.Context, conversation, message, agent, localSession string) (*MessageContext, error) {
	var out MessageContext
	path := "/api/conversations/" + esc(conversation) + "/messages/" + esc(message) + "/agents/" + esc(agent) + "/context?session_id=" + esc(localSession)
	return &out, c.do(ctx, "", "GET", path, nil, &out)
}
