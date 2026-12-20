// Package infractl runs trusted, stateless infrastructure adapters on Server.
package infractl

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"slices"

	rt "github.com/memory-co/agentuse/internal/noderuntime"
)

const Version = "infra.agentuse.net/v1"

//go:embed adapters/*/manifest.json adapters/*/adapter.py runtime.py main.py
var files embed.FS

type Option struct {
	Name      string `json:"name"`
	Required  bool   `json:"required"`
	Discovery bool   `json:"discovery"`
}
type Authorization struct {
	Name   string   `json:"name"`
	Fields []string `json:"fields"`
}
type Manifest struct {
	Name            string              `json:"name"`
	DisplayName     string              `json:"displayName"`
	Version         string              `json:"version"`
	ProtocolVersion string              `json:"protocolVersion"`
	Executable      string              `json:"executable"`
	DefaultRegion   string              `json:"defaultRegion"`
	AccountRequired bool                `json:"accountRequired"`
	AuthTypes       []Authorization     `json:"authTypes"`
	Options         []Option            `json:"options"`
	Resources       map[string][]string `json:"resources"`
	ZonalMachines   bool                `json:"zonalMachines,omitempty"`
	SingleTCPPort   bool                `json:"singleTCPPort,omitempty"`
}

var label = regexp.MustCompile("^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$")
var identifier = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9._:/@-]{0,127}$")

// Embedded manifests are the allowlist. No request supplies a path or code.
var catalog = load()

func load() []Manifest {
	dirs, err := files.ReadDir("adapters")
	if err != nil {
		panic(err)
	}
	var entries []Manifest
	for _, d := range dirs {
		var m Manifest
		raw, err := files.ReadFile("adapters/" + d.Name() + "/manifest.json")
		if err != nil || json.Unmarshal(raw, &m) != nil || m.Name != d.Name() || !label.MatchString(m.Name) || m.ProtocolVersion != Version || !label.MatchString(m.Executable) || !label.MatchString(m.DefaultRegion) || len(m.AuthTypes) == 0 || len(m.Resources) == 0 {
			panic("invalid embedded infractl manifest: " + d.Name())
		}
		entries = append(entries, m)
	}
	return entries
}

func Lookup(name string) (Manifest, bool) {
	for _, m := range catalog {
		if m.Name == name {
			return m, true
		}
	}
	return Manifest{}, false
}

type Adapter struct {
	Manifest
	Missing []string `json:"missing,omitempty"`
}

func Adapters() []Adapter {
	out := make([]Adapter, 0, len(catalog))
	for _, m := range catalog {
		a := Adapter{Manifest: m}
		for _, cmd := range []string{"python3", m.Executable} {
			if _, err := exec.LookPath(cmd); err != nil {
				a.Missing = append(a.Missing, cmd)
			}
		}
		out = append(out, a)
	}
	return out
}
func (m Manifest) Supports(kind, action string) bool {
	return slices.Contains(m.Resources[kind], action)
}

func (m Manifest) ValidateSettings(account, auth string, options, credentials map[string]string, manage bool) error {
	if !identifier.MatchString(account) && (account != "" || m.AccountRequired || auth == "ambient") {
		return errors.New("invalid cloud account")
	}
	if manage && !m.Supports("container", "apply") {
		return errors.New("adapter does not manage containers")
	}
	for key, value := range options {
		if !slices.ContainsFunc(m.Options, func(o Option) bool { return key == o.Name }) || !identifier.MatchString(value) {
			return errors.New("invalid provider option")
		}
	}
	for _, o := range m.Options {
		if manage && o.Required && options[o.Name] == "" {
			return errors.New("managed containers require option " + o.Name)
		}
	}
	for _, a := range m.AuthTypes {
		if a.Name != auth {
			continue
		}
		if len(credentials) != len(a.Fields) || len(a.Fields) == 0 && credentials != nil {
			return errors.New("invalid credential fields")
		}
		for _, field := range a.Fields {
			value := credentials[field]
			if value == "" || field == "roleArn" && !identifier.MatchString(value) || field == "serviceAccount" && !json.Valid([]byte(value)) {
				return fmt.Errorf("missing or invalid %s", field)
			}
		}
		return nil
	}
	return errors.New("unsupported authorization method")
}

// ValidateWorkload checks vendor constraints after the common Node validation.
func ValidateWorkload(sp rt.Spec) error {
	m, ok := Lookup(sp.Provider)
	if !ok || !m.Supports(sp.Type, "apply") || len(sp.Apps) != 1 {
		return errors.New("unsupported cloud workload")
	}
	ports := sp.Apps[0].Ports
	if m.SingleTCPPort && (len(ports) != 1 || ports[0].Protocol != "TCP") {
		return errors.New("cloud adapter requires one TCP port")
	}
	return nil
}
