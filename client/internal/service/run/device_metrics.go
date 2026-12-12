package run

import (
	"context"
	"math"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/load"
	"github.com/shirou/gopsutil/v4/mem"

	sdk "github.com/memory-co/agentuse/sdk/golang"
)

// All endpoints share this sampler. Heartbeat comparisons run much more often
// than we need to read host counters, and must never wait for CPU sampling.
func (s *Service) sampleDeviceMetrics() {
	tick := time.NewTicker(10 * time.Second)
	defer tick.Stop()
	for {
		snapshot := readDeviceMetrics(s.localCtx, s.Sessions.Root)
		s.localMu.Lock()
		s.metrics = snapshot
		s.localMu.Unlock()
		select {
		case <-s.localCtx.Done():
			return
		case <-tick.C:
		}
	}
}

func readDeviceMetrics(ctx context.Context, root string) *sdk.DeviceMetrics {
	m := &sdk.DeviceMetrics{}
	if pct, err := cpu.PercentWithContext(ctx, time.Second, false); err == nil && len(pct) == 1 && pct[0] >= 0 && pct[0] <= 100 {
		if cores, err := cpu.CountsWithContext(ctx, true); err == nil && cores > 0 {
			used := pct[0] / 100 * float64(cores)
			m.CPU = &sdk.DeviceCPU{UsedCores: math.Round(used*1000) / 1000, TotalCores: cores}
		}
	}
	if ctx.Err() != nil {
		return nil
	}
	if l, err := load.AvgWithContext(ctx); err == nil && l.Load1 >= 0 && l.Load5 >= 0 && l.Load15 >= 0 {
		m.Load = &sdk.DeviceLoad{One: l.Load1, Five: l.Load5, Fifteen: l.Load15}
	}
	if v, err := mem.VirtualMemoryWithContext(ctx); err == nil && v.Total > 0 && v.Available <= v.Total {
		m.Memory = &sdk.DeviceBytes{Used: v.Total - v.Available, Total: v.Total}
	}
	if d, err := disk.UsageWithContext(ctx, root); err == nil && d.Total > 0 && d.Used <= d.Total {
		m.Disk = &sdk.DeviceBytes{Used: d.Used, Total: d.Total}
	}
	m.SampledAt = time.Now().Unix()
	return m
}
