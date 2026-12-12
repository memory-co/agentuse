package metric

import (
	"context"
	"fmt"
	"maps"
	"math"
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
)

// Gather snapshots a producer's namespace-specific registry. Producers own
// their cumulative counters and choose the sampling cadence.
func (s *Service) Gather(ctx context.Context, g prometheus.Gatherer) error {
	families, err := g.Gather()
	if err != nil {
		return err
	}
	now := time.Now()
	for _, f := range families {
		for _, m := range f.Metric {
			l := make(map[string]string, len(m.Label))
			for _, p := range m.Label {
				l[p.GetName()] = p.GetValue()
			}
			var batch []Sample
			add := func(suffix string, labels map[string]string, v float64) {
				batch = append(batch, Sample{Name: f.GetName() + suffix, Labels: labels, Value: v, Timestamp: now})
			}
			switch f.GetType() {
			case dto.MetricType_GAUGE:
				add("", l, m.Gauge.GetValue())
			case dto.MetricType_COUNTER:
				add("", l, m.Counter.GetValue())
			case dto.MetricType_HISTOGRAM:
				h := m.Histogram
				if h.Schema != nil {
					return fmt.Errorf("native histogram unsupported: %s", f.GetName())
				}
				add("_sum", l, h.GetSampleSum())
				add("_count", l, float64(h.GetSampleCount()))
				bucket := func(bound string, count uint64) {
					bl := maps.Clone(l)
					bl["le"] = bound
					add("_bucket", bl, float64(count))
				}
				for _, b := range h.Bucket {
					if !math.IsInf(b.GetUpperBound(), 1) {
						bucket(strconv.FormatFloat(b.GetUpperBound(), 'g', -1, 64), b.GetCumulativeCount())
					}
				}
				bucket("+Inf", h.GetSampleCount())
			default:
				return fmt.Errorf("unsupported metric type: %s", f.GetType())
			}
			if err := s.Record(ctx, batch...); err != nil {
				return err
			}
		}
	}
	return nil
}
