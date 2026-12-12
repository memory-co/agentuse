package metric

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/prometheus/prometheus/model/labels"
	"github.com/prometheus/prometheus/promql"
	"github.com/prometheus/prometheus/promql/parser"
	"github.com/prometheus/prometheus/storage"
	"github.com/prometheus/prometheus/util/annotations"

	"github.com/memory-co/agentuse/internal/workspace"
)

const (
	maxSamples = 1000000
	maxSeries  = 10000
	maxRange   = 31 * 24 * time.Hour
)

var errLimit = errors.New("metric query exceeds sample, series or time limit")

type selection struct {
	namespace  string
	devices    map[string]bool
	matchers   []*labels.Matcher
	start, end int64
	limit      int
}

func (q selection) allowed(l labels.Labels) bool {
	name, id := l.Get("__name__"), l.Get("device_id")
	if l.Get("namespace") != q.namespace || !metricName.MatchString(name) {
		return false
	}
	if (id != "" || strings.HasPrefix(name, "agentuse_device_")) && !q.devices[id] {
		return false
	}
	for _, m := range q.matchers {
		if !m.Matches(l.Get(m.Name)) {
			return false
		}
	}
	return true
}

type querier struct {
	store backend
	scope selection
}

func (q *querier) Close() error { return nil }
func (q *querier) LabelNames(context.Context, *storage.LabelHints, ...*labels.Matcher) ([]string, annotations.Annotations, error) {
	return nil, nil, errors.New("label discovery unsupported")
}
func (q *querier) LabelValues(context.Context, string, *storage.LabelHints, ...*labels.Matcher) ([]string, annotations.Annotations, error) {
	return nil, nil, errors.New("label discovery unsupported")
}

func (q *querier) Select(ctx context.Context, sorted bool, h *storage.SelectHints, ms ...*labels.Matcher) storage.SeriesSet {
	filter := q.scope
	filter.matchers = ms
	if h != nil {
		filter.start, filter.end = h.Start, h.End
	}
	if filter.end < filter.start || filter.end-filter.start > (maxRange+24*time.Hour).Milliseconds() {
		return storage.ErrSeriesSet(errLimit)
	}
	data, err := q.store.read(ctx, filter)
	if err != nil {
		return storage.ErrSeriesSet(err)
	}
	set := &seriesSet{}
	for _, ts := range data {
		q.scope.limit -= len(ts.Samples)
		if q.scope.limit < 0 {
			return storage.ErrSeriesSet(errLimit)
		}
		series := promql.Series{Metric: ts.ToLabels(&labels.ScratchBuilder{}, nil), Floats: make([]promql.FPoint, 0, len(ts.Samples))}
		for _, p := range ts.Samples {
			if p.Timestamp >= filter.start && p.Timestamp <= filter.end {
				series.Floats = append(series.Floats, promql.FPoint{T: p.Timestamp, F: p.Value})
			}
		}
		if len(series.Floats) > 0 {
			set.rows = append(set.rows, promql.NewStorageSeries(series))
		}
	}
	if sorted {
		slices.SortFunc(set.rows, func(a, b storage.Series) int { return labels.Compare(a.Labels(), b.Labels()) })
	}
	return set
}

type seriesSet struct {
	rows  []storage.Series
	index int
}

func (s *seriesSet) Next() bool                        { s.index++; return s.index <= len(s.rows) }
func (s *seriesSet) At() storage.Series                { return s.rows[s.index-1] }
func (s *seriesSet) Err() error                        { return nil }
func (s *seriesSet) Warnings() annotations.Annotations { return nil }

type Result struct {
	Type  parser.ValueType `json:"resultType"`
	Value json.RawMessage  `json:"result"`
}

func (s *Service) Query(ctx context.Context, devices []string, expr string, at time.Time) (Result, error) {
	return s.evaluate(ctx, devices, expr, at, at, 0)
}

func (s *Service) QueryRange(ctx context.Context, devices []string, expr string, start, end time.Time, step time.Duration) (Result, error) {
	if step < time.Millisecond || end.Before(start) || end.Sub(start) > maxRange || end.Sub(start)/step >= 11000 {
		return Result{}, errLimit
	}
	return s.evaluate(ctx, devices, expr, start, end, step)
}

func (s *Service) evaluate(ctx context.Context, devices []string, expr string, start, end time.Time, step time.Duration) (Result, error) {
	if len(expr) > 8192 {
		return Result{}, errLimit
	}
	select {
	case s.queries <- struct{}{}:
		defer func() { <-s.queries }()
	default:
		return Result{}, errors.New("too many concurrent metric queries")
	}
	allowed := map[string]bool{}
	for _, id := range devices {
		allowed[id] = true
	}
	source := storage.QueryableFunc(func(mint, maxt int64) (storage.Querier, error) {
		return &querier{store: s.store, scope: selection{namespace: workspace.ID(ctx), devices: allowed, start: mint, end: maxt, limit: maxSamples}}, nil
	})
	var query promql.Query
	var err error
	if step == 0 {
		query, err = s.engine.NewInstantQuery(ctx, source, nil, expr, end)
	} else {
		query, err = s.engine.NewRangeQuery(ctx, source, nil, expr, start, end, step)
	}
	if err != nil {
		return Result{}, err
	}
	defer query.Close()
	// Bound intermediate subquery resolutions before the evaluator allocates them.
	tooLarge := false
	parser.Inspect(query.Statement().(*parser.EvalStmt).Expr, func(n parser.Node, path []parser.Node) error {
		if sub, ok := n.(*parser.SubqueryExpr); ok {
			interval := sub.Step
			if interval == 0 {
				interval = time.Minute
			}
			span := end.Sub(start)
			for _, parent := range path {
				if p, ok := parent.(*parser.SubqueryExpr); ok {
					if p.Range > maxRange || span > maxRange {
						tooLarge = true
						return errLimit
					}
					span += p.Range
				}
			}
			if interval < time.Millisecond || sub.Range > maxRange || (sub.Range+span)/interval > 11000 {
				tooLarge = true
			}
		}
		return nil
	})
	if tooLarge {
		return Result{}, errLimit
	}
	result := query.Exec(ctx)
	if result.Err != nil {
		return Result{}, result.Err
	}
	// The engine pools result buffers when Close is called.
	encoded, err := json.Marshal(result.Value)
	return Result{Type: result.Value.Type(), Value: encoded}, err
}
