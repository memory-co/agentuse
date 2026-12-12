// Package metric records namespace-scoped time series and evaluates PromQL over them.
package metric

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log"
	"math"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/prometheus/common/model"
	"github.com/prometheus/prometheus/model/labels"
	"github.com/prometheus/prometheus/prompb"
	"github.com/prometheus/prometheus/promql"
	"gorm.io/gorm"

	"github.com/memory-co/agentuse/internal/workspace"
)

type Config struct {
	Driver    string `yaml:"driver"`
	Retention string `yaml:"retention"`
	WriteURL  string `yaml:"remote_write_url"`
	ReadURL   string `yaml:"remote_read_url"`
	QueryURL  string `yaml:"query_url"`
	Token     string `yaml:"-"`
	Tenant    string `yaml:"tenant"`
}

type backend interface {
	write(context.Context, []prompb.TimeSeries) error
	read(context.Context, selection) ([]prompb.TimeSeries, error)
}

type Service struct {
	store   backend
	engine  *promql.Engine
	queries chan struct{}
	mu      sync.RWMutex
	queue   chan []prompb.TimeSeries
	closed  bool
	done    chan struct{}
	cancel  context.CancelFunc
}

func New(db *gorm.DB, cfg Config, serverID string) (*Service, error) {
	var store backend
	switch cfg.Driver {
	case "", "database":
		if cfg.WriteURL != "" || cfg.ReadURL != "" || cfg.QueryURL != "" {
			return nil, errors.New("metric.driver must be prometheus or remote when endpoints are configured")
		}
		if cfg.Retention == "" {
			cfg.Retention = "7d"
		}
		d, err := model.ParseDuration(cfg.Retention)
		if err != nil || time.Duration(d) < time.Minute {
			return nil, errors.New("invalid metric.retention (minimum 1m)")
		}
		store = &sqlStore{db: db, retention: time.Duration(d), ids: make(map[string]int64)}
	case "prometheus", "remote":
		r, err := newRemote(cfg, serverID)
		if err != nil {
			return nil, err
		}
		store = r
	default:
		return nil, fmt.Errorf("unknown metric.driver %q", cfg.Driver)
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &Service{
		store: store, cancel: cancel,
		queue:   make(chan []prompb.TimeSeries, 1024),
		done:    make(chan struct{}),
		queries: make(chan struct{}, 4),
		engine: promql.NewEngine(promql.EngineOpts{
			Timeout: 10 * time.Second, MaxSamples: maxSamples, LookbackDelta: 5 * time.Minute,
			EnableAtModifier: true, EnableNegativeOffset: true,
			NoStepSubqueryIntervalFn: func(int64) int64 { return time.Minute.Milliseconds() },
		}),
	}
	go s.writer(ctx)
	return s, nil
}

// Sample is a gauge or a cumulative counter value at a point in time.
// Histogram buckets use Prometheus classic cumulative counters.
type Sample struct {
	Name      string
	Labels    map[string]string
	Value     float64
	Timestamp time.Time
}

var metricName = regexp.MustCompile("^agentuse_[a-zA-Z0-9_]+$")
var labelName = regexp.MustCompile("^[a-zA-Z_][a-zA-Z0-9_]*$")

// Record copies one batch atomically into the bounded queue. Producers never wait on storage.
func (s *Service) Record(ctx context.Context, samples ...Sample) error {
	if len(samples) == 0 {
		return nil
	}
	if len(samples) > 256 {
		return errors.New("metric batch too large")
	}
	now := time.Now()
	batch := make([]prompb.TimeSeries, 0, len(samples))
	for _, p := range samples {
		if !metricName.MatchString(p.Name) || len(p.Name) > 128 || math.IsNaN(p.Value) || math.IsInf(p.Value, 0) || len(p.Labels) > 16 {
			return errors.New("invalid metric sample")
		}
		l := map[string]string{"namespace": workspace.ID(ctx), "__name__": p.Name}
		for k, v := range p.Labels {
			if !labelName.MatchString(k) || strings.HasPrefix(k, "__") || k == "namespace" || k == "agentuse_server" || len(k) > 64 || len(v) > 256 || !utf8.ValidString(v) {
				return errors.New("invalid metric label")
			}
			if v != "" {
				l[k] = v
			}
		}
		if strings.HasPrefix(p.Name, "agentuse_device_") && l["device_id"] == "" {
			return errors.New("device metrics require device_id")
		}
		if p.Timestamp.IsZero() {
			p.Timestamp = now
		}
		batch = append(batch, prompb.TimeSeries{Labels: prompb.FromLabels(labels.FromMap(l), nil), Samples: []prompb.Sample{{Timestamp: p.Timestamp.UnixMilli(), Value: p.Value}}})
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.closed {
		return errors.New("metrics closed")
	}
	select {
	case s.queue <- batch:
		return nil
	default:
		return errors.New("metric queue full")
	}
}

func (s *Service) Close() {
	s.mu.Lock()
	if !s.closed {
		s.closed = true
		close(s.queue)
		// Bound shutdown even if an unavailable store has a full backlog.
		time.AfterFunc(10*time.Second, s.cancel)
	}
	s.mu.Unlock()
	<-s.done
}

// A single writer preserves order across retries and owns the SQL ID cache.
func (s *Service) writer(ctx context.Context) {
	defer s.cancel()
	defer close(s.done)
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	nextGC := time.Now()
	pending := map[string]*prompb.TimeSeries{}
	count := 0
	for {
		select {
		case <-ctx.Done():
			log.Printf("metric shutdown deadline reached with %d queued batches", len(s.queue))
			return
		case batch, ok := <-s.queue:
			if !ok {
				s.flush(ctx, pending)
				return
			}
			for i := range batch {
				ts := &batch[i]
				key := ts.ToLabels(&labels.ScratchBuilder{}, nil).String()
				if p := pending[key]; p != nil {
					p.Samples = append(p.Samples, ts.Samples...)
				} else {
					pending[key] = ts
				}
			}
			count += len(batch)
			if count < 512 {
				continue
			}
		case <-tick.C:
		}
		s.flush(ctx, pending)
		clear(pending)
		count = 0
		if db, ok := s.store.(*sqlStore); ok && time.Now().After(nextGC) {
			nextGC = time.Now().Add(time.Minute)
			ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
			if err := db.prune(ctx, time.Now()); err != nil {
				log.Printf("metric retention: %v", err)
			}
			cancel()
		}
	}
}

func (s *Service) flush(ctx context.Context, pending map[string]*prompb.TimeSeries) {
	if len(pending) == 0 {
		return
	}
	batch := make([]prompb.TimeSeries, 0, len(pending))
	for _, ts := range pending {
		slices.SortStableFunc(ts.Samples, func(a, b prompb.Sample) int { return cmp.Compare(a.Timestamp, b.Timestamp) })
		ts.Samples = slices.CompactFunc(ts.Samples, func(a, b prompb.Sample) bool { return a.Timestamp == b.Timestamp })
		batch = append(batch, *ts)
	}
	var err error
	for attempt := 0; attempt < 3; attempt++ {
		if ctx.Err() != nil {
			break
		}
		if attempt > 0 {
			time.Sleep(time.Duration(attempt) * 100 * time.Millisecond)
		}
		ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		err = s.store.write(ctx, batch)
		cancel()
		if err == nil {
			return
		}
	}
	log.Printf("metric batch dropped after retries (%d series): %v", len(batch), err)
}
