package file

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/aliyun/aliyun-oss-go-sdk/oss"
)

type OSSConfig struct {
	Endpoint, Region, Bucket, Prefix string
	AccessKey, SecretKey, Token      string
}

type OSS struct {
	bucket *oss.Bucket
	prefix string
}

func NewOSS(c OSSConfig) (*Service, error) {
	if c.Endpoint == "" || c.Region == "" || c.Bucket == "" || c.AccessKey == "" || c.SecretKey == "" {
		return nil, fmt.Errorf("OSS endpoint, region, bucket and credentials are required")
	}
	client, err := oss.New(c.Endpoint, c.AccessKey, c.SecretKey, oss.Region(c.Region), oss.AuthVersion(oss.AuthV4), oss.SecurityToken(c.Token))
	if err != nil {
		return nil, err
	}
	bucket, err := client.Bucket(c.Bucket)
	if err != nil {
		return nil, err
	}
	return New(&OSS{bucket, strings.Trim(c.Prefix, "/")}), nil
}

func (s *OSS) key(key string) string {
	if s.prefix == "" {
		return key
	}
	return s.prefix + "/" + key
}

func (s *OSS) Location(key string) (string, string) {
	return "oss", objectLocation("oss", s.bucket.BucketName, s.key(key))
}

func ossError(err error) error {
	var serviceErr oss.ServiceError
	if errors.As(err, &serviceErr) {
		switch serviceErr.Code {
		case "NoSuchKey":
			return os.ErrNotExist
		case "FileAlreadyExists":
			return ErrExists
		}
	}
	return err
}

func (s *OSS) Put(ctx context.Context, key string, source io.ReadSeeker, size int64, exclusive bool) error {
	options := []oss.Option{oss.WithContext(ctx), oss.ContentLength(size)}
	if exclusive {
		options = append(options, oss.ForbidOverWrite(true))
	}
	return ossError(s.bucket.PutObject(s.key(key), source, options...))
}

func (s *OSS) Get(ctx context.Context, key string) (io.ReadCloser, int64, error) {
	result, err := s.bucket.DoGetObject(&oss.GetObjectRequest{ObjectKey: s.key(key)}, []oss.Option{oss.WithContext(ctx)})
	if err != nil {
		return nil, 0, ossError(err)
	}
	size, err := strconv.ParseInt(result.Response.Headers.Get("Content-Length"), 10, 64)
	if err != nil || size < 0 {
		result.Response.Close()
		return nil, 0, fmt.Errorf("invalid OSS object size")
	}
	return result.Response, size, nil
}

func (s *OSS) GetRange(ctx context.Context, key string, offset, length int64) (io.ReadCloser, int64, error) {
	if !validRange(offset, length) {
		return nil, 0, ErrRange
	}
	result, err := s.bucket.DoGetObject(&oss.GetObjectRequest{ObjectKey: s.key(key)},
		[]oss.Option{oss.WithContext(ctx), oss.Range(offset, offset+length-1)})
	if err != nil {
		return nil, 0, ossError(err)
	}
	resp := result.Response
	n, _ := strconv.ParseInt(resp.Headers.Get("Content-Length"), 10, 64)
	return remoteRange(resp, resp.StatusCode, resp.Headers.Get("Content-Range"), n, offset, length)
}

func (s *OSS) List(ctx context.Context, prefix string) ([]Entry, error) {
	out := []Entry{}
	token := ""
	for {
		page, err := s.bucket.ListObjectsV2(oss.WithContext(ctx), oss.Prefix(s.key(prefix)), oss.ContinuationToken(token))
		if err != nil {
			return nil, err
		}
		for _, object := range page.Objects {
			key := object.Key
			if s.prefix != "" {
				key = strings.TrimPrefix(key, s.prefix+"/")
			}
			out = append(out, Entry{key, object.Size})
		}
		if !page.IsTruncated {
			return out, nil
		}
		if page.NextContinuationToken == "" || page.NextContinuationToken == token {
			return nil, fmt.Errorf("invalid OSS continuation token")
		}
		token = page.NextContinuationToken
	}
}

func (s *OSS) Delete(ctx context.Context, key string) error {
	err := ossError(s.bucket.DeleteObject(s.key(key), oss.WithContext(ctx)))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
