package metric

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang/snappy"
	"github.com/memory-co/agentuse/internal/workspace"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/prometheus/prompb"
)

func TestPromQLStores(t *testing.T) {
	for _, mode := range []string{"database", "prometheus", "remote"} {
		t.Run(mode, func(t *testing.T) {
			db, err := database.Open(t.TempDir() + "/metrics.db")
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			now := time.Now().Truncate(time.Second)
			cfg := Config{Driver: mode}
			var saved prompb.WriteRequest
			if mode != "database" {
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.Header.Get("Authorization") != "Bearer test" || r.Header.Get("X-Scope-OrgID") != "tenant" {
						t.Error("missing remote credentials")
					}
					if r.URL.Path == "/api/v1/query" {
						expr := r.FormValue("query")
						if !strings.Contains(expr, `namespace="default"`) || !strings.Contains(expr, `agentuse_server="server"`) || strings.Contains(expr, "sum(") {
							t.Error(expr)
						}
						var result []any
						for _, ts := range saved.Timeseries {
							l := map[string]string{}
							for _, p := range ts.Labels {
								l[p.Name] = p.Value
							}
							var values []any
							for _, p := range ts.Samples {
								values = append(values, []any{p.Timestamp / 1000, fmt.Sprint(p.Value)})
							}
							result = append(result, map[string]any{"metric": l, "values": values})
						}
						json.NewEncoder(w).Encode(map[string]any{"status": "success", "data": map[string]any{"resultType": "matrix", "result": result}})
						return
					}
					raw, _ := io.ReadAll(r.Body)
					body, err := snappy.Decode(nil, raw)
					if err != nil || r.Header.Get("Content-Encoding") != "snappy" {
						t.Error("missing snappy")
						return
					}
					if r.URL.Path == "/write" {
						if saved.Unmarshal(body) != nil || r.Header.Get("X-Prometheus-Remote-Write-Version") != "0.1.0" {
							t.Error("bad write")
						}
						return
					}
					var req prompb.ReadRequest
					if req.Unmarshal(body) != nil || len(req.Queries) != 1 || len(req.Queries[0].Matchers) < 4 {
						t.Error("invalid read")
						return
					}
					result := &prompb.QueryResult{}
					// Return everything, including other namespaces and private devices.
					for i := range saved.Timeseries {
						result.Timeseries = append(result.Timeseries, &saved.Timeseries[i])
					}
					resp := prompb.ReadResponse{Results: []*prompb.QueryResult{result}}
					encoded, _ := resp.Marshal()
					w.Write(snappy.Encode(nil, encoded))
				}))
				defer srv.Close()
				cfg.WriteURL = srv.URL + "/write"
				cfg.Token, cfg.Tenant = "test", "tenant"
				if mode == "remote" {
					cfg.QueryURL = srv.URL
				} else {
					cfg.ReadURL = srv.URL + "/read"
				}
			}
			s, err := New(db.Connection(), cfg, "server")
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			ctx := t.Context()
			put := func(ctx context.Context, id string, at time.Time, v float64) {
				if err := s.Record(ctx, Sample{Name: "agentuse_device_load1", Labels: map[string]string{"device_id": id}, Timestamp: at, Value: v}); err != nil {
					t.Fatal(err)
				}
			}
			put(ctx, "a", now, 4)
			put(ctx, "a", now, 4)
			put(ctx, "a", now.Add(-time.Minute), 2)
			put(ctx, "private", now, 200)
			put(workspace.WithID(ctx, "other"), "a", now, 1000)
			s.Close()
			data, err := s.Query(ctx, []string{"a"}, `sum(avg_over_time(agentuse_device_load1[5m]))`, now)
			if err != nil || !strings.Contains(string(data.Value), `,"3"]`) {
				t.Fatal("query", string(data.Value), err)
			}
			data, err = s.QueryRange(ctx, []string{"a"}, `agentuse_device_load1{device_id=~"a|private"}`, now.Add(-time.Minute), now, time.Minute)
			if err != nil || !strings.Contains(string(data.Value), `,"2"],[`) || !strings.Contains(string(data.Value), `,"4"]`) || strings.Contains(string(data.Value), "private") {
				t.Fatal("range", string(data.Value), err)
			}
			data, err = s.Query(ctx, []string{"a"}, `agentuse_device_load1{namespace="other"}`, now)
			if err != nil || string(data.Value) != "[]" {
				t.Fatal("namespace leak", string(data.Value), err)
			}
			if _, err = s.QueryRange(ctx, nil, "vector(1)", now.Add(-time.Hour), now, time.Millisecond); err == nil {
				t.Fatal("accepted excessive resolution")
			}
			if mode == "database" {
				sql := s.store.(*sqlStore)
				if err := sql.prune(ctx, now.Add(7*24*time.Hour)); err != nil {
					t.Fatal(err)
				}
				var n int64
				if err := db.Connection().Model(&models.MetricSample{}).Count(&n).Error; err != nil || n != 3 {
					t.Fatal(n, err)
				}
			}
		})
	}
}

func TestRemoteFailure(t *testing.T) {
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { attempts.Add(1); w.WriteHeader(503) }))
	defer srv.Close()
	s, err := New(nil, Config{Driver: "remote", WriteURL: srv.URL, ReadURL: srv.URL}, "test")
	if err != nil {
		t.Fatal(err)
	}
	if s.Record(t.Context(), Sample{Name: "agentuse_test", Labels: map[string]string{"namespace": "other"}}) == nil {
		t.Error("accepted namespace override")
	}
	if err := s.Record(t.Context(), Sample{Name: "agentuse_test"}); err != nil {
		t.Fatal(err)
	}
	s.Close()
	if attempts.Load() != 3 {
		t.Fatal("retry", attempts.Load())
	}
}

func TestRegistry(t *testing.T) {
	db, err := database.Open(t.TempDir() + "/metrics.db")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s, err := New(db.Connection(), Config{}, "")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	registry := prometheus.NewRegistry()
	counter := prometheus.NewCounter(prometheus.CounterOpts{Name: "agentuse_runs_total", Help: "Runs"})
	gauge := prometheus.NewGauge(prometheus.GaugeOpts{Name: "agentuse_queue", Help: "Queued"})
	hist := prometheus.NewHistogram(prometheus.HistogramOpts{Name: "agentuse_duration_seconds", Help: "Duration", Buckets: []float64{1, 2}})
	registry.MustRegister(counter, gauge, hist)
	counter.Add(5)
	gauge.Set(3)
	hist.Observe(1.5)
	if err := s.Gather(t.Context(), registry); err != nil {
		t.Fatal(err)
	}
	s.Close()
	for expr, want := range map[string]string{"agentuse_runs_total": "5", "agentuse_queue": "3", "histogram_quantile(0.5, agentuse_duration_seconds_bucket)": "1.5"} {
		res, err := s.Query(t.Context(), nil, expr, time.Now())
		if err != nil || !strings.Contains(string(res.Value), `,"`+want+`"]`) {
			t.Error(expr, err, string(res.Value))
		}
	}
}
