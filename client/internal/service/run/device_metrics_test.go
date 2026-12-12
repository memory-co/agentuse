package run

import (
	"context"
	"testing"
	"time"
)

func TestDeviceMetricsSnapshot(t *testing.T) {
	before := time.Now().Unix()
	metrics := readDeviceMetrics(t.Context(), t.TempDir())
	if metrics == nil || metrics.SampledAt < before || metrics.Disk == nil || metrics.Disk.Total == 0 || metrics.Disk.Used > metrics.Disk.Total {
		t.Fatal("missing device disk metrics", metrics)
	}
	if metrics.CPU != nil && (metrics.CPU.UsedCores < 0 || metrics.CPU.UsedCores > float64(metrics.CPU.TotalCores)) {
		t.Fatal("invalid CPU usage", metrics.CPU)
	}
	s := &Service{metrics: metrics}
	for _, id := range []string{"one", "two"} {
		conn := endpointConnection{cfg: Config{EndpointID: id, RunService: s}}
		if conn.heartbeat().Metrics != metrics {
			t.Fatal("endpoint did not use the shared sample")
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if readDeviceMetrics(ctx, t.TempDir()) != nil {
		t.Fatal("published sample after cancellation")
	}
}
