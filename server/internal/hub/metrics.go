package hub

import (
	"context"
	"time"

	"github.com/memory-co/agentuse/internal/protocol"
	"github.com/memory-co/agentuse/server/internal/service/metric"
)

// Connection state uses the Server clock. Host counters keep the Client sample time.
func (h *Hub) recordDevice(ctx context.Context, id string, online bool, m protocol.Message) {
	labels := map[string]string{"device_id": id}
	now := time.Now()
	samples := make([]metric.Sample, 0, 11)
	add := func(name string, v float64, at time.Time) {
		samples = append(samples, metric.Sample{Name: "agentuse_device_" + name, Labels: labels, Value: v, Timestamp: at})
	}
	var up float64
	if online {
		up = 1
	}
	add("online", up, now)
	add("active_runs", float64(len(m.ActiveStreams)), now)
	if v := m.Metrics; v != nil {
		at := time.Unix(v.SampledAt, 0)
		if v.Load != nil {
			add("load1", v.Load.One, at)
			add("load5", v.Load.Five, at)
			add("load15", v.Load.Fifteen, at)
		}
		if v.CPU != nil {
			add("cpu_used_cores", v.CPU.UsedCores, at)
			add("cpu_total_cores", float64(v.CPU.TotalCores), at)
		}
		if v.Memory != nil {
			add("memory_used_bytes", float64(v.Memory.Used), at)
			add("memory_total_bytes", float64(v.Memory.Total), at)
		}
		if v.Disk != nil {
			add("disk_used_bytes", float64(v.Disk.Used), at)
			add("disk_total_bytes", float64(v.Disk.Total), at)
		}
	}
	if err := h.service.MetricService.Record(ctx, samples...); err != nil {
		h.log.Printf("device metrics: %v", err)
	}
}
