package noderuntime

import (
	"errors"
	"regexp"
)

var containerID = regexp.MustCompile("^[0-9a-f]{12,64}$")

func (s Spec) ValidObservation() bool {
	switch s.Type {
	case TypeProcess:
		return s.PID > 0 && s.Provider == "local" && s.ContainerID == ""
	case TypeContainer:
		return s.PID == 0 && (s.Provider == "docker" || s.Provider == "podman") && containerID.MatchString(s.ContainerID)
	}
	return false
}

func ValidateReportName(name string) error {
	if name != "" && !label.MatchString(name) {
		return errors.New("node name must be a DNS label")
	}
	return nil
}
