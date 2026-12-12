package controller

import (
	"errors"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/memory-co/agentuse/server/internal/service/metric"
	"github.com/prometheus/common/model"
)

func metricTime(raw string) (time.Time, error) {
	if sec, err := strconv.ParseFloat(raw, 64); err == nil && sec >= 0 && sec <= 253402300799 {
		return time.UnixMilli(int64(math.Round(sec * 1000))), nil
	}
	return time.Parse(time.RFC3339Nano, raw)
}

func metricStep(raw string) time.Duration {
	if sec, err := strconv.ParseFloat(raw, 64); err == nil && sec > 0 && sec <= 31*86400 {
		return time.Duration(math.Round(sec*1000)) * time.Millisecond
	}
	d, err := model.ParseDuration(raw)
	if err != nil {
		return 0
	}
	return time.Duration(d)
}

func (s *Server) metricQuery(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		w.Header().Set("Allow", "GET, POST")
		writeErr(w, 405, "GET or POST required")
		return
	}
	fail := func(code int, kind string, err error) {
		writeJSON(w, code, map[string]string{"status": "error", "errorType": kind, "error": err.Error()})
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := r.ParseForm(); err != nil || r.Form.Get("query") == "" {
		fail(400, "bad_data", errors.New("PromQL query required"))
		return
	}
	expr := r.Form.Get("query")
	ctx := r.Context()
	devices, err := s.service.DeviceService.VisibleIDs(ctx, currentUser(r))
	if err != nil {
		s.serviceErr(w, err)
		return
	}
	var result metric.Result
	if r.PathValue("name") == "query_range" {
		start, err1 := metricTime(r.Form.Get("start"))
		end, err2 := metricTime(r.Form.Get("end"))
		step := metricStep(r.Form.Get("step"))
		if err1 != nil || err2 != nil || step <= 0 || end.Before(start) {
			fail(400, "bad_data", errors.New("invalid start, end or step"))
			return
		}
		result, err = s.service.MetricService.QueryRange(ctx, devices, expr, start, end, step)
	} else {
		at := time.Now()
		if raw := r.Form.Get("time"); raw != "" {
			at, err = metricTime(raw)
			if err != nil {
				fail(400, "bad_data", errors.New("invalid time"))
				return
			}
		}
		result, err = s.service.MetricService.Query(ctx, devices, expr, at)
	}
	if err != nil {
		fail(422, "execution", err)
		return
	}
	writeJSON(w, 200, map[string]any{"status": "success", "data": result})
}
