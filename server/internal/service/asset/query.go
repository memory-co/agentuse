package asset

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/memory-co/agentuse/internal/workspace"
	sdk "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/service/metric"
)

// Grant pins the approved destination AND version content. Replacing a URL in
// an asset must never redirect a credential or turn the server into a proxy.
type Grant struct {
	SHA256        string   `yaml:"sha256"`
	CredentialRef string   `yaml:"credential_ref"`
	Secret        string   `yaml:"secret"`
	Queries       []string `yaml:"queries"`
	Insecure      bool     `yaml:"allow_insecure"`
}

type QueryEngine struct {
	Metrics *metric.Service
	Devices interface {
		VisibleIDs(context.Context, sdk.User) ([]string, error)
	}
	Grants map[string]Grant
	slots  chan struct{}
	mu     sync.Mutex
	pools  map[string]*sql.DB
}

func NewQueryEngine() *QueryEngine {
	return &QueryEngine{slots: make(chan struct{}, 8), pools: map[string]*sql.DB{}}
}

func (e *QueryEngine) Close() {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, pool := range e.pools {
		pool.Close()
	}
}

type descriptor struct {
	Driver, URL, Timeout, Host, Database, Username string
	Port                                           int
	Ref                                            string `json:"credential_ref"`
}

var ErrDenied = errors.New("数据源或查询尚未授权")
var ErrQuery = errors.New("查询失败，请检查连接配置、查询语句及结果大小")

func (s *Service) Resolve(ctx context.Context, u sdk.User, code string) (sdk.Asset, error) {
	var a sdk.Asset
	r := s.withHead(ctx, s.DB, u).Where("a.code=?", code).Scan(&a)
	if err := readResult(r); err != nil {
		return sdk.Asset{}, err
	}
	items := []sdk.Asset{a}
	err := s.decorate(ctx, u, items)
	if items[0].AccessRole == "viewer" && !u.IsAdmin() {
		return sdk.Asset{}, database.ErrNotFound
	}
	return items[0], err
}

// The caller resolves a page/agent pin first. Always recheck live asset access
// for the viewer and reject deleted or invisible sources, even for old pages.
func (s *Service) Query(ctx context.Context, u sdk.User, ref sdk.AssetRef, q sdk.DataQuery, preview bool) (frames []sdk.DataFrame, err error) {
	if len(q.Query) == 0 || len(q.Query) > 16384 || len(q.Params) > 32 || ref.AssetVersion < 1 {
		return nil, ErrInvalid
	}
	a, err := s.Get(ctx, u, ref.AssetID)
	if err != nil {
		return nil, err
	}
	if a.Code == "" || q.Datasource != "" && q.Datasource != a.Code {
		return nil, ErrInvalid
	}
	v, err := s.Version(ctx, s.DB, u, a.ID, ref.AssetVersion)
	if err != nil {
		return nil, err
	}
	start := time.Now()
	defer func() {
		log.Printf("data query namespace=%s user=%s asset=%s version=%d query=%x elapsed=%s success=%t", workspace.ID(ctx), u.ID, a.ID, v.Version, sha256.Sum256([]byte(q.Query)), time.Since(start), err == nil)
	}()
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	e := s.Engine
	select {
	case e.slots <- struct{}{}:
		defer func() { <-e.slots }()
	case <-ctx.Done():
		return nil, ErrQuery
	}
	if q.To == 0 {
		q.To = s.Now().Unix()
	}
	if q.To < 0 || q.To > 253402300799 || q.From < 0 || q.From > q.To || q.Step < 0 || q.Step > 86400*31 {
		return nil, ErrInvalid
	}
	if q.From > 0 && (q.To-q.From > 86400*31 || q.Step == 0 || (q.To-q.From)/q.Step >= 11000) {
		return nil, ErrInvalid
	}
	if a.Code == BuiltinCode {
		ids, err := e.Devices.VisibleIDs(ctx, u)
		if err != nil {
			return nil, err
		}
		var result metric.Result
		if q.From > 0 {
			result, err = e.Metrics.QueryRange(ctx, ids, q.Query, time.Unix(q.From, 0), time.Unix(q.To, 0), time.Duration(q.Step)*time.Second)
		} else {
			result, err = e.Metrics.Query(ctx, ids, q.Query, time.Unix(q.To, 0))
		}
		if err != nil {
			return nil, fmt.Errorf("%w: PromQL 查询失败", ErrInvalid)
		}
		return promFrames(result)
	}
	grant, ok := e.Grants[a.ID]
	if !ok || grant.SHA256 != v.SHA256 || !(preview && u.IsAdmin()) && !slices.Contains(grant.Queries, q.Query) {
		return nil, ErrDenied
	}
	stream, _, err := s.Open(ctx, v)
	if err != nil {
		return nil, ErrQuery
	}
	defer stream.Close()
	data, err := io.ReadAll(io.LimitReader(stream, 65537))
	if err != nil || fmt.Sprintf("%x", sha256.Sum256(data)) != v.SHA256 {
		return nil, ErrQuery
	}
	var d descriptor
	if json.Unmarshal(data, &d) != nil || d.Ref != grant.CredentialRef || grant.Secret != "" && d.Ref == "" {
		return nil, ErrDenied
	}
	switch a.Kind {
	case "database":
		return e.sqlFrames(ctx, a.ID, d, grant, q)
	case "timeseries":
		return remoteQuery(ctx, d, grant, q)
	default:
		return nil, database.ErrNotFound
	}
}

func remoteQuery(ctx context.Context, d descriptor, g Grant, q sdk.DataQuery) ([]sdk.DataFrame, error) {
	if d.Driver != "prometheus" || !g.Insecure && !strings.HasPrefix(d.URL, "https://") {
		return nil, ErrDenied
	}
	if d.Timeout != "" {
		t, _ := time.ParseDuration(d.Timeout)
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, t)
		defer cancel()
	}
	path := "/api/v1/query"
	values := url.Values{"query": {q.Query}}
	if q.From > 0 {
		path += "_range"
		values.Set("start", fmt.Sprint(q.From))
		values.Set("end", fmt.Sprint(q.To))
		values.Set("step", fmt.Sprint(q.Step))
	} else {
		values.Set("time", fmt.Sprint(q.To))
	}
	req, err := http.NewRequestWithContext(ctx, "POST", strings.TrimRight(d.URL, "/")+path, strings.NewReader(values.Encode()))
	if err != nil {
		return nil, ErrInvalid
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if g.Secret != "" {
		req.Header.Set("Authorization", "Bearer "+g.Secret)
	}
	client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return nil, ErrQuery
	}
	defer resp.Body.Close()
	var out struct {
		Status string
		Data   metric.Result
	}
	if resp.StatusCode != 200 || json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&out) != nil || out.Status != "success" {
		return nil, ErrQuery
	}
	return promFrames(out.Data)
}

func promFrames(result metric.Result) ([]sdk.DataFrame, error) {
	type series struct {
		Metric map[string]string
		Value  []any
		Values [][]any
	}
	var rows []series
	if len(result.Value) > 4<<20 {
		return nil, ErrQuery
	}
	switch result.Type {
	case "vector", "matrix":
		if json.Unmarshal(result.Value, &rows) != nil {
			return nil, ErrQuery
		}
	case "scalar", "string":
		var one series
		if json.Unmarshal(result.Value, &one.Value) != nil {
			return nil, ErrQuery
		}
		rows = []series{one}
	default:
		return nil, ErrQuery
	}
	frames := []sdk.DataFrame{}
	count := 0
	for _, r := range rows {
		keys := []string{}
		for k, v := range r.Metric {
			if k != "__name__" {
				keys = append(keys, k+"="+v)
			}
		}
		slices.Sort(keys)
		name := strings.TrimSpace(r.Metric["__name__"] + " " + strings.Join(keys, ", "))
		fields := []sdk.DataField{{Name: "time", Type: "time", Values: []any{}}, {Name: "value", Type: "number", Values: []any{}}}
		if r.Value != nil {
			r.Values = [][]any{r.Value}
		}
		count += len(r.Values)
		if count > 50000 || len(frames) >= 1000 {
			return nil, ErrQuery
		}
		for _, point := range r.Values {
			if len(point) != 2 {
				return nil, ErrQuery
			}
			stamp, ok := point[0].(float64)
			raw, valid := point[1].(string)
			if !ok || !valid {
				return nil, ErrQuery
			}
			var value any
			if result.Type == "string" {
				fields[1].Type = "string"
				value = raw
			} else if n, err := strconv.ParseFloat(raw, 64); err == nil && !math.IsInf(n, 0) && !math.IsNaN(n) {
				value = n
			}
			fields[0].Values = append(fields[0].Values, int64(stamp*1000))
			fields[1].Values = append(fields[1].Values, value)
		}
		frames = append(frames, sdk.DataFrame{Name: name, Labels: r.Metric, Fields: fields})
	}
	return frames, nil
}
