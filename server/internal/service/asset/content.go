package asset

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/memory-co/agentuse/internal/skillbundle"
	"github.com/memory-co/agentuse/server/internal/service/file"
)

// External resources are versioned descriptors only. Reject inline credentials,
// extra fields and ambiguous duplicate keys before storing the original bytes.
var identifier = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,127}$`)

func validateConfig(kind string, src io.Reader) error {
	d := json.NewDecoder(src)
	first, err := d.Token()
	if err != nil || first != json.Delim('{') {
		return ErrInvalid
	}
	fields := map[string]string{}
	for d.More() {
		k, err := d.Token()
		if err != nil {
			return ErrInvalid
		}
		key := k.(string)
		if _, ok := fields[key]; ok {
			return ErrInvalid
		}
		if key == "port" && kind == "database" {
			var port int
			if d.Decode(&port) != nil || port < 1 || port > 65535 {
				return ErrInvalid
			}
			fields[key] = "set"
			continue
		}
		var v string
		if d.Decode(&v) != nil || strings.TrimSpace(v) == "" || strings.ContainsAny(v, "\r\n\x00") {
			return ErrInvalid
		}
		switch {
		case key == "credential_ref":
			if !identifier.MatchString(v) {
				return ErrInvalid
			}
		case kind == "database" && key == "host":
			if !identifier.MatchString(v) && net.ParseIP(v) == nil {
				return ErrInvalid
			}
		case kind == "database" && (key == "driver" || key == "database" || key == "username"):
			if !identifier.MatchString(v) {
				return ErrInvalid
			}
		case kind == "timeseries" && key == "driver":
			if v != "prometheus" {
				return ErrInvalid
			}
		case kind == "timeseries" && key == "url":
			u, e := url.Parse(v)
			if e != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || (u.Scheme != "https" && u.Scheme != "http") {
				return fmt.Errorf("%w: 请使用不含凭据和查询参数的 Prometheus 根地址", ErrInvalid)
			}
		case kind == "timeseries" && key == "timeout":
			t, e := time.ParseDuration(v)
			if e != nil || t <= 0 || t > 15*time.Second {
				return ErrInvalid
			}
		case kind == "repository" && key == "url":
			u, err := url.Parse(v)
			if err != nil || u.Hostname() == "" || len(u.Path) < 2 || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "https" && u.Scheme != "ssh") {
				return fmt.Errorf("%w: 请使用不含凭据的 HTTPS 或 SSH 仓库地址", ErrInvalid)
			}
		case kind == "repository" && key == "ref":
			if strings.HasPrefix(v, "-") {
				return ErrInvalid
			}
		default:
			return fmt.Errorf("%w: 请检查配置字段，凭据仅支持 credential_ref", ErrInvalid)
		}
		fields[key] = v
	}
	if _, err = d.Token(); err != nil || d.Decode(new(any)) != io.EOF {
		return ErrInvalid
	}
	if kind == "timeseries" && (fields["driver"] == "" || fields["url"] == "") {
		return ErrInvalid
	}
	if kind == "repository" && fields["url"] == "" || kind == "database" && (fields["host"] == "" || fields["driver"] == "" || fields["database"] == "" || fields["port"] == "") {
		return ErrInvalid
	}
	return nil
}

func inspect(kind string, src io.Reader, size int64) (skillbundle.Metadata, error) {
	var meta skillbundle.Metadata
	switch kind {
	case "file":
	case "skill":
		if size > skillbundle.MaxArchive {
			return meta, file.ErrTooLarge
		}
		data, err := io.ReadAll(src)
		if err != nil {
			return meta, err
		}
		meta, err = skillbundle.Inspect(data)
		if err != nil {
			return meta, fmt.Errorf("%w: %v", ErrInvalid, err)
		}
	case "repository", "database", "timeseries":
		if size > 64<<10 {
			return meta, file.ErrTooLarge
		}
		return meta, validateConfig(kind, src)
	default:
		return meta, ErrInvalid
	}
	return meta, nil
}
