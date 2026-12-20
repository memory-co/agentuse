// Package noderuntime defines the workload contract shared by Server and Client.
package noderuntime

import (
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"regexp"
	"strconv"
	"strings"
)

const (
	TypeProcess   = "process"
	TypeMachine   = "machine"
	TypeContainer = "container"
)

type Spec struct {
	// Observed runtime fields can only be set through the authenticated report path.
	PID            int32       `json:"pid,omitempty"`
	Command        string      `json:"command,omitempty"`
	Cwd            string      `json:"cwd,omitempty"`
	ContainerID    string      `json:"containerID,omitempty"`
	Type           string      `json:"type"`
	Provider       string      `json:"provider"`
	Management     string      `json:"management,omitempty"`
	ParentRef      string      `json:"parentRef,omitempty"`
	ProviderRef    string      `json:"providerRef,omitempty"`
	Region         string      `json:"region,omitempty"`
	DeletionPolicy string      `json:"deletionPolicy,omitempty"`
	DesiredState   string      `json:"desiredState,omitempty"`
	TTLMinutes     *int        `json:"ttlMinutes,omitempty"`
	RestartPolicy  string      `json:"restartPolicy,omitempty"`
	Grace          *int        `json:"terminationGracePeriodSeconds,omitempty"`
	Volumes        []Volume    `json:"volumes,omitempty"`
	Init           []Container `json:"initContainers,omitempty"`
	Apps           []Container `json:"containers,omitempty"`
	Ports          []Port      `json:"ports,omitempty"`
}

type Volume struct {
	Name     string    `json:"name"`
	EmptyDir *struct{} `json:"emptyDir"`
}

type Mount struct {
	Name     string `json:"name"`
	Path     string `json:"mountPath"`
	ReadOnly bool   `json:"readOnly,omitempty"`
}

type Port struct {
	Name     string `json:"name"`
	Port     int    `json:"containerPort"`
	Protocol string `json:"protocol,omitempty"`
}

type Env struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type Resources struct {
	Requests map[string]string `json:"requests,omitempty"`
	Limits   map[string]string `json:"limits,omitempty"`
}

type Container struct {
	Name          string     `json:"name"`
	Image         string     `json:"image"`
	RestartPolicy string     `json:"restartPolicy,omitempty"`
	Command       []string   `json:"command,omitempty"`
	Args          []string   `json:"args,omitempty"`
	Env           []Env      `json:"env,omitempty"`
	WorkingDir    string     `json:"workingDir,omitempty"`
	Ports         []Port     `json:"ports,omitempty"`
	Mounts        []Mount    `json:"volumeMounts,omitempty"`
	Startup       *Probe     `json:"startupProbe,omitempty"`
	Readiness     *Probe     `json:"readinessProbe,omitempty"`
	Liveness      *Probe     `json:"livenessProbe,omitempty"`
	Resources     *Resources `json:"resources,omitempty"`
}

type Probe struct {
	Exec *struct {
		Command []string `json:"command"`
	} `json:"exec,omitempty"`
	HTTP *struct {
		Path string `json:"path"`
		Port any    `json:"port"`
	} `json:"httpGet,omitempty"`
	TCP *struct {
		Port any `json:"port"`
	} `json:"tcpSocket,omitempty"`
	Period   int `json:"periodSeconds,omitempty"`
	Timeout  int `json:"timeoutSeconds,omitempty"`
	Failures int `json:"failureThreshold,omitempty"`
	Delay    int `json:"initialDelaySeconds,omitempty"`
}

type Command struct {
	InspectPort int    `json:"inspectPort,omitempty"`
	NodeID      string `json:"nodeID"`
	Action      string `json:"action"`
	Revision    int64  `json:"revision"`
	ExpiresAt   int64  `json:"expiresAt,omitempty"`
	Spec        Spec   `json:"spec"`
	Container   string `json:"container,omitempty"`
	Previous    bool   `json:"previous,omitempty"`
}

type Member struct {
	Name         string `json:"name"`
	ContainerID  string `json:"containerID,omitempty"`
	ImageDigest  string `json:"imageDigest,omitempty"`
	State        string `json:"state"`
	Ready        bool   `json:"ready"`
	RestartCount int    `json:"restartCount"`
	ExitCode     int    `json:"exitCode"`
}

type Report struct {
	StartedAt  string         `json:"startedAt,omitempty"`
	Command    string         `json:"command,omitempty"`
	Cwd        string         `json:"cwd,omitempty"`
	Phase      string         `json:"phase"`
	Members    []Member       `json:"containers,omitempty"`
	Ports      map[string]int `json:"bindings,omitempty"`
	ExternalID string         `json:"externalID,omitempty"`
	Logs       string         `json:"logs,omitempty"`
}

var label = regexp.MustCompile("^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$")
var image = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9./_:@-]{0,510}$")
var envName = regexp.MustCompile("^[A-Za-z_][A-Za-z0-9_]*$")
var cpu = regexp.MustCompile("^[0-9]+([.][0-9]+)?m?$")
var memory = regexp.MustCompile("^[0-9]+(Mi|Gi|Ki)?$")

func (s Spec) Members() []Container { return append(append([]Container{}, s.Init...), s.Apps...) }

func (c Container) PortNumber(v any) int {
	for _, p := range c.Ports {
		if v == p.Name {
			return p.Port
		}
	}
	n, _ := strconv.Atoi(fmt.Sprint(v))
	return n
}

func (s *Spec) Validate() error {
	if s.PID != 0 || s.ContainerID != "" || s.Command != "" || s.Cwd != "" || s.Type == TypeProcess {
		return errors.New("use context node report for existing workloads")
	}
	if s.Management == "" {
		s.Management = "observed"
	}
	if s.DeletionPolicy == "" {
		s.DeletionPolicy = "restrict"
	}
	if s.DeletionPolicy != "restrict" && !(s.DeletionPolicy == "cascade" && s.Management == "managed" && s.ParentRef != "") {
		return errors.New("invalid deletionPolicy")
	}
	if s.Type != TypeMachine && s.Type != TypeContainer {
		return errors.New("node type must be machine or container")
	}
	if !label.MatchString(s.Provider) {
		return errors.New("invalid node provider")
	}
	if s.TTLMinutes != nil && (*s.TTLMinutes < 0 || *s.TTLMinutes > 525600) {
		return errors.New("invalid ttlMinutes")
	}
	if s.Management == "observed" {
		if s.TTLMinutes != nil || len(s.Apps)+len(s.Init)+len(s.Volumes) > 0 || s.DesiredState != "" || s.RestartPolicy != "" || s.Grace != nil {
			return errors.New("observed nodes cannot request workload execution")
		}
	} else if s.Management == "managed" {
		if s.Type != TypeContainer {
			return errors.New("managed workloads require a container node")
		}
		local := s.Provider == "docker" || s.Provider == "podman"
		if local {
			if s.ParentRef == "" || s.ProviderRef != "" || s.Region != "" {
				return errors.New("Docker and Podman require a container node and parentRef")
			}
		} else if (s.Provider != "aliyun" && s.Provider != "aws" && s.Provider != "gcp") || s.ParentRef != "" || s.ProviderRef == "" || s.Region == "" || len(s.Apps) != 1 || len(s.Init)+len(s.Volumes) > 0 {
			return errors.New("unsupported managed cloud specification")
		}
		if !local {
			c := s.Apps[0]
			if c.Startup != nil || c.Readiness != nil || c.Liveness != nil || len(c.Env)+len(c.Command)+len(c.Args) > 0 || c.WorkingDir != "" || c.Resources != nil || s.Grace != nil || s.RestartPolicy != "" && s.RestartPolicy != "Always" {
				return errors.New("cloud adapter accepts only image, name and ports")
			}
			if s.Provider == "gcp" && (len(c.Ports) != 1 || c.Ports[0].Protocol != "" && c.Ports[0].Protocol != "TCP") {
				return errors.New("Cloud Run requires one TCP port")
			}
		}
		if len(s.Apps) == 0 || len(s.Apps)+len(s.Init) > 32 || len(s.Ports) > 0 {
			return errors.New("managed groups require applications and member-level ports")
		}
		if s.RestartPolicy == "" {
			s.RestartPolicy = "Always"
		}
		if s.RestartPolicy != "Always" && s.RestartPolicy != "Never" && s.RestartPolicy != "OnFailure" {
			return errors.New("invalid restartPolicy")
		}
		if s.Grace != nil && (*s.Grace < 0 || *s.Grace > 120) {
			return errors.New("invalid termination grace period")
		}
		if s.DesiredState == "" {
			s.DesiredState = "Running"
		}
		if s.DesiredState != "Running" && s.DesiredState != "Stopped" {
			return errors.New("invalid desiredState")
		}
		if s.TTLMinutes == nil {
			n := 120
			s.TTLMinutes = &n
		}
	} else {
		return errors.New("invalid management")
	}
	volumes, names, ports, addresses := map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, v := range s.Volumes {
		if !label.MatchString(v.Name) || volumes[v.Name] || v.EmptyDir == nil {
			return errors.New("expected unique emptyDir volumes")
		}
		volumes[v.Name] = true
	}
	checkPorts := func(list []Port) error {
		for i, p := range list {
			if p.Protocol == "" {
				p.Protocol = "TCP"
				list[i] = p
			}
			key := fmt.Sprintf("%s/%d", p.Protocol, p.Port)
			if !label.MatchString(p.Name) || ports[p.Name] || p.Port < 1 || p.Port > 65535 || addresses[key] || p.Protocol != "TCP" && p.Protocol != "UDP" {
				return fmt.Errorf("invalid or conflicting port %q", p.Name)
			}
			ports[p.Name], addresses[key] = true, true
		}
		return nil
	}
	if err := checkPorts(s.Ports); err != nil {
		return err
	}
	for i, c := range s.Members() {
		if !label.MatchString(c.Name) || names[c.Name] || !image.MatchString(c.Image) || strings.Contains(c.Image, "..") {
			return errors.New("invalid member name or image")
		}
		names[c.Name] = true
		if c.RestartPolicy != "" && (c.RestartPolicy != "Always" || i >= len(s.Init)) {
			return errors.New("only sidecars accept restartPolicy Always")
		}
		if i < len(s.Init) && c.RestartPolicy == "" && (len(c.Ports) > 0 || c.Startup != nil || c.Readiness != nil || c.Liveness != nil) {
			return errors.New("regular init containers cannot declare ports or probes")
		}
		if err := checkPorts(c.Ports); err != nil {
			return err
		}
		for _, m := range c.Mounts {
			if !volumes[m.Name] || !path.IsAbs(m.Path) || path.Clean(m.Path) != m.Path || strings.ContainsAny(m.Path, ",:\n") || m.Path == "/" {
				return errors.New("invalid volume mount")
			}
		}
		for _, e := range c.Env {
			if e.Name == "AGENTUSE_NODE_SN" || !envName.MatchString(e.Name) {
				return errors.New("invalid environment variable")
			}
		}
		if c.Resources != nil {
			for _, values := range []map[string]string{c.Resources.Requests, c.Resources.Limits} {
				for k, v := range values {
					if k != "memory" && k != "cpu" || k == "memory" && !memory.MatchString(v) || k == "cpu" && !cpu.MatchString(v) {
						return errors.New("invalid resource quantity")
					}
				}
			}
		}
		for _, p := range []*Probe{c.Startup, c.Readiness, c.Liveness} {
			if p == nil {
				continue
			}
			count, port := 0, 1
			if p.Exec != nil && len(p.Exec.Command) > 0 {
				count++
			}
			if p.HTTP != nil {
				count++
				port = c.PortNumber(p.HTTP.Port)
			}
			if p.TCP != nil {
				count++
				port = c.PortNumber(p.TCP.Port)
			}
			if p.Exec != nil && len(p.Exec.Command) == 0 {
				return errors.New("empty exec probe")
			}
			if p.HTTP != nil || p.TCP != nil {
				valid := false
				for _, v := range c.Ports {
					if v.Port == port && v.Protocol == "TCP" {
						valid = true
					}
				}
				if !valid {
					return errors.New("probe requires a declared TCP port")
				}
			}
			if count != 1 || port < 1 || port > 65535 || p.Period < 0 || p.Period > 3600 || p.Timeout < 0 || p.Timeout > 120 || p.Failures < 0 || p.Failures > 100 || p.Delay < 0 || p.Delay > 3600 {
				return errors.New("invalid probe")
			}
		}
	}
	raw, _ := json.Marshal(s)
	if len(raw) > 128<<10 {
		return errors.New("node spec too large")
	}
	return nil
}
