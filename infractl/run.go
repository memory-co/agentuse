package infractl

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	rt "github.com/memory-co/agentuse/internal/noderuntime"
)

const MaxRequest = 1 << 20
const maxResponse = 8 << 20

type Profile struct {
	Provider    string            `json:"provider"`
	Account     string            `json:"account"`
	Region      string            `json:"region"`
	AuthType    string            `json:"authType"`
	Options     map[string]string `json:"options,omitempty"`
	Credentials map[string]string `json:"credentials,omitempty"`
}
type Request struct {
	APIVersion string     `json:"apiVersion"`
	Profile    Profile    `json:"profile"`
	Command    rt.Command `json:"command"`
	ExternalID string     `json:"externalID,omitempty"`
}

func (r *Request) validate() (Manifest, error) {
	p, c := &r.Profile, &r.Command
	m, ok := Lookup(p.Provider)
	if !ok || r.APIVersion != Version {
		return m, errors.New("unknown adapter or protocol version")
	}
	if p.Region == "" && (c.Action == "verify" || c.Action == "regions") {
		p.Region = m.DefaultRegion
	}
	if !label.MatchString(p.Region) || c.Action != "verify" && p.Account == "" {
		return m, errors.New("account and region required")
	}
	manage := false
	switch c.Action {
	case "verify", "regions":
	case "list", "get", "apply", "start", "restart", "stop", "delete":
		if !m.Supports(c.Spec.Type, c.Action) {
			return m, errors.New("unsupported adapter action for resource")
		}
		if c.Action == "get" && r.ExternalID == "" {
			return m, errors.New("resource id required")
		}
		if c.Action != "list" && c.Action != "get" {
			manage = true
			if c.NodeID == "" || c.Revision < 0 || c.Spec.Management != "managed" || c.Spec.Provider != p.Provider || c.Spec.Region != p.Region || c.Spec.ParentRef != "" {
				return m, errors.New("invalid managed resource target")
			}
			if err := c.Spec.Validate(); err != nil {
				return m, err
			}
			if err := ValidateWorkload(c.Spec); err != nil {
				return m, err
			}
		}
	default:
		return m, errors.New("unsupported adapter action")
	}
	return m, m.ValidateSettings(p.Account, p.AuthType, p.Options, p.Credentials, manage)
}

// Run invokes a single adapter with bounded I/O. Never forward subprocess
// diagnostics: cloud tools can include tokens or raw requests in errors.
func Run(ctx context.Context, r Request, out any) error {
	m, err := r.validate()
	if err != nil {
		return err
	}
	raw, err := json.Marshal(r)
	if err != nil || len(raw) > MaxRequest {
		return errors.New("invalid or oversized infractl request")
	}
	var program strings.Builder
	for _, file := range []string{"runtime.py", "adapters/" + m.Name + "/adapter.py", "main.py"} {
		source, err := files.ReadFile(file)
		if err != nil {
			return errors.New("incomplete infrastructure adapter")
		}
		program.Write(source)
		program.WriteByte('\n')
	}
	if _, err := exec.LookPath(m.Executable); err != nil {
		return fmt.Errorf("install %s on Server for %s", m.Executable, m.DisplayName)
	}
	call, cancel := context.WithTimeout(ctx, 4*time.Minute)
	defer cancel()
	proc := exec.CommandContext(call, "python3", "-I", "-B", "-c", program.String())
	if proc.Err != nil {
		return errors.New("install python3 on Server for infractl")
	}
	isolate(proc)
	proc.Stdin = bytes.NewReader(raw)
	proc.Env = []string{"PATH=" + os.Getenv("PATH"), "LANG=C.UTF-8"}
	ambient := r.Profile.AuthType == "ambient"
	home, err := os.MkdirTemp("", "agentuse-infra-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(home)
	proc.Dir = home
	proc.Env = append(proc.Env, "TMPDIR="+home)
	if !ambient {
		proc.Env = append(proc.Env, "HOME="+home)
	}
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if k == "SSL_CERT_FILE" || k == "SSL_CERT_DIR" || ambient && (k == "HOME" || strings.HasPrefix(k, "AWS_") || strings.HasPrefix(k, "ALIBABA_CLOUD_") || strings.HasPrefix(k, "GOOGLE_") || strings.HasPrefix(k, "CLOUDSDK_")) {
			proc.Env = append(proc.Env, kv)
		}
	}
	stdout, err := proc.StdoutPipe()
	if err != nil {
		return err
	}
	if proc.Start() != nil {
		return errors.New("cannot start infractl adapter")
	}
	buf, err := io.ReadAll(io.LimitReader(stdout, maxResponse+1))
	stdout.Close()
	if err != nil || len(buf) > maxResponse {
		cancel()
	}
	waitErr := proc.Wait()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil || len(buf) > maxResponse || waitErr != nil || bytes.Equal(bytes.TrimSpace(buf), []byte("null")) || json.Unmarshal(buf, out) != nil {
		if m.Name == "local" {
			return errors.New("local Docker request failed; check Server socket access, engine identity and image")
		}
		return errors.New("cloud request failed; check identity, permissions, region and server tools")
	}
	return nil
}
