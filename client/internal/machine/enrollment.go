package machine

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/google/uuid"
	"github.com/memory-co/agentuse/client/internal/fileutil"
	"github.com/memory-co/agentuse/internal/protocol"
	"github.com/memory-co/agentuse/internal/securews"
)

// A single installation shares its identity across Server profiles. Never
// inherit the host firmware serial from inside a container.
func Enrollment(ctx context.Context, dir, namespace string) (securews.Enrollment, error) {
	info := securews.Enrollment{Namespace: namespace, Container: RunningInContainer()}
	if dir == "" {
		return info, errors.New("missing profile directory")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return info, err
	}
	unlock, err := fileutil.Lock(filepath.Join(dir, ".lock"))
	if err != nil {
		return info, err
	}
	defer unlock()
	path := filepath.Join(dir, ".node-sn")
	configured := os.Getenv("AGENTUSE_NODE_SN")
	if configured != "" {
		info.SN = protocol.CanonicalSN(configured, info.Container)
		if info.SN == "" {
			return info, errors.New("invalid AGENTUSE_NODE_SN")
		}
		return info, nil
	}
	b, err := os.ReadFile(path)
	if err == nil {
		if json.Unmarshal(b, &info.SN) != nil || info.SN == "" || protocol.CanonicalSN(info.SN, info.Container) != info.SN {
			return info, errors.New("invalid stored node serial")
		}
		return info, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return info, err
	}
	if !info.Container {
		serial, _ := MachineSerial(ctx)
		info.SN = protocol.CanonicalSN(DeviceSerial(serial, os.Getenv("AGENTUSE_DEVICE_SN")), false)
	}
	if info.SN == "" {
		info.SN = protocol.CanonicalSN(uuid.NewString(), info.Container)
	}
	return info, fileutil.WriteJSON(path, info.SN)
}
