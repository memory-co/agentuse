package metric

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/golang/snappy"
	"github.com/prometheus/common/model"
	"github.com/prometheus/prometheus/model/labels"
	"github.com/prometheus/prometheus/prompb"
)

type remoteStore struct {
	cfg      Config
	serverID string
	client   *http.Client
}

func newRemote(c Config, id string) (*remoteStore, error) {
	if id == "" || c.WriteURL == "" || (c.ReadURL == "") == (c.QueryURL == "") {
		return nil, errors.New("metric requires remote_write_url and exactly one of remote_read_url or query_url")
	}
	for _, raw := range []string{c.WriteURL, c.ReadURL, c.QueryURL} {
		if raw == "" {
			continue
		}
		u, err := url.Parse(raw)
		if err != nil || u.Host == "" || u.User != nil || u.Fragment != "" || (u.Scheme != "http" && u.Scheme != "https") {
			return nil, errors.New("invalid metric endpoint")
		}
	}
	return &remoteStore{cfg: c, serverID: id, client: &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

const maxRemoteBytes = 32 << 20

func (s *remoteStore) post(ctx context.Context, endpoint, op string, body []byte) ([]byte, error) {
	if op != "query" {
		body = snappy.Encode(nil, body)
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, errors.New("invalid metric endpoint")
	}
	if op == "query" {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	} else {
		r.Header.Set("Content-Encoding", "snappy")
		r.Header.Set("Content-Type", "application/x-protobuf")
		r.Header.Set("X-Prometheus-Remote-"+op+"-Version", "0.1.0")
		if op == "Read" {
			r.Header.Set("Accept-Encoding", "snappy")
		}
	}
	if s.cfg.Token != "" {
		r.Header.Set("Authorization", "Bearer "+s.cfg.Token)
	}
	if s.cfg.Tenant != "" {
		r.Header.Set("X-Scope-OrgID", s.cfg.Tenant)
	}
	resp, err := s.client.Do(r)
	if err != nil {
		return nil, errors.New("metric endpoint unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return nil, fmt.Errorf("metric backend HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxRemoteBytes+1))
	if err != nil || len(data) > maxRemoteBytes {
		return nil, errors.New("invalid or oversized metric response")
	}
	if op != "Read" {
		return data, nil
	}
	if n, err := snappy.DecodedLen(data); err != nil || n > maxRemoteBytes {
		return nil, errors.New("invalid metric remote read block")
	}
	return snappy.Decode(nil, data)
}

func (s *remoteStore) write(ctx context.Context, batch []prompb.TimeSeries) error {
	req := prompb.WriteRequest{Timeseries: make([]prompb.TimeSeries, len(batch))}
	for i, ts := range batch {
		b := labels.NewBuilder(ts.ToLabels(&labels.ScratchBuilder{}, nil))
		ts.Labels = prompb.FromLabels(b.Set("agentuse_server", s.serverID).Labels(), nil)
		req.Timeseries[i] = ts
	}
	raw, err := req.Marshal()
	if err != nil {
		return err
	}
	_, err = s.post(ctx, s.cfg.WriteURL, "Write", raw)
	return err
}

func (s *remoteStore) read(ctx context.Context, q selection) ([]prompb.TimeSeries, error) {
	ms := []*labels.Matcher{labels.MustNewMatcher(labels.MatchEqual, "agentuse_server", s.serverID), labels.MustNewMatcher(labels.MatchEqual, "namespace", q.namespace), labels.MustNewMatcher(labels.MatchRegexp, "__name__", "agentuse_.+")}
	for _, m := range q.matchers {
		// The transport partition is absent from logical series on every backend.
		if m.Name != "agentuse_server" {
			ms = append(ms, m)
		}
	}
	var series []prompb.TimeSeries
	if s.cfg.QueryURL != "" {
		rows, err := s.rangeVector(ctx, q, ms)
		if err != nil {
			return nil, err
		}
		series = rows
	} else {
		query := &prompb.Query{StartTimestampMs: q.start, EndTimestampMs: q.end}
		for _, m := range ms {
			kind := map[labels.MatchType]prompb.LabelMatcher_Type{labels.MatchEqual: prompb.LabelMatcher_EQ, labels.MatchNotEqual: prompb.LabelMatcher_NEQ, labels.MatchRegexp: prompb.LabelMatcher_RE, labels.MatchNotRegexp: prompb.LabelMatcher_NRE}[m.Type]
			query.Matchers = append(query.Matchers, &prompb.LabelMatcher{Type: kind, Name: m.Name, Value: m.Value})
		}
		req := prompb.ReadRequest{Queries: []*prompb.Query{query}}
		raw, err := req.Marshal()
		if err != nil {
			return nil, err
		}
		data, err := s.post(ctx, s.cfg.ReadURL, "Read", raw)
		if err != nil {
			return nil, err
		}
		var resp prompb.ReadResponse
		if err = resp.Unmarshal(data); err != nil || len(resp.Results) != 1 {
			return nil, errors.New("invalid remote read response")
		}
		for _, ts := range resp.Results[0].Timeseries {
			series = append(series, *ts)
		}
	}
	if len(series) > maxSeries {
		return nil, errLimit
	}
	out := series[:0]
	for _, ts := range series {
		l := ts.ToLabels(&labels.ScratchBuilder{}, nil)
		if l.Get("agentuse_server") != s.serverID {
			continue
		}
		// Strip the storage partition label before evaluating user matchers.
		l = labels.NewBuilder(l).Del("agentuse_server").Labels()
		if !q.allowed(l) {
			continue
		}
		ts.Labels = prompb.FromLabels(l, nil)
		out = append(out, ts)
	}
	return out, nil
}

// A backend with the Prometheus HTTP query API can supply raw points via
// a single range selector. Never forward the caller's expression for evaluation.
func (s *remoteStore) rangeVector(ctx context.Context, q selection, ms []*labels.Matcher) ([]prompb.TimeSeries, error) {
	parts := make([]string, len(ms))
	for i, m := range ms {
		parts[i] = m.String()
	}
	expr := fmt.Sprintf("{%s}[%dms]", strings.Join(parts, ","), q.end-q.start+1)
	values := url.Values{"query": {expr}, "time": {strconv.FormatFloat(float64(q.end)/1000, 'f', 3, 64)}}
	data, err := s.post(ctx, strings.TrimRight(s.cfg.QueryURL, "/")+"/api/v1/query", "query", []byte(values.Encode()))
	if err != nil {
		return nil, err
	}
	var resp struct {
		Status string
		Data   struct {
			ResultType string
			Result     model.Matrix
		}
	}
	if json.Unmarshal(data, &resp) != nil || resp.Status != "success" || resp.Data.ResultType != "matrix" {
		return nil, errors.New("invalid metric query response")
	}
	out := make([]prompb.TimeSeries, 0, len(resp.Data.Result))
	for _, stream := range resp.Data.Result {
		if stream == nil {
			return nil, errors.New("empty metric stream")
		}
		l := map[string]string{}
		for k, v := range stream.Metric {
			l[string(k)] = string(v)
		}
		ts := prompb.TimeSeries{Labels: prompb.FromLabels(labels.FromMap(l), nil)}
		for _, p := range stream.Values {
			ts.Samples = append(ts.Samples, prompb.Sample{Timestamp: int64(p.Timestamp), Value: float64(p.Value)})
		}
		out = append(out, ts)
	}
	return out, nil
}
