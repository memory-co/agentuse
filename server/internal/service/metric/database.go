package metric

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"time"

	"github.com/prometheus/prometheus/model/labels"
	"github.com/prometheus/prometheus/prompb"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/memory-co/agentuse/server/internal/database/models"
)

type sqlStore struct {
	db        *gorm.DB
	retention time.Duration
	ids       map[string]int64
}

func (s *sqlStore) write(ctx context.Context, batch []prompb.TimeSeries) error {
	fresh := map[string]int64{}
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		rows := make([]models.MetricSample, 0, len(batch))
		for _, ts := range batch {
			ls := ts.ToLabels(&labels.ScratchBuilder{}, nil)
			hash := sha256.Sum256([]byte(ls.String()))
			key := hex.EncodeToString(hash[:])
			id, ok := s.ids[key]
			if !ok {
				data, err := json.Marshal(ls)
				if err != nil {
					return err
				}
				series := models.MetricSeries{Namespace: ls.Get("namespace"), Name: ls.Get("__name__"), Fingerprint: key, Labels: models.JSON(data)}
				if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&series).Error; err != nil {
					return err
				}
				if err := tx.Model(&models.MetricSeries{}).Select("id").Where("fingerprint=?", key).Take(&id).Error; err != nil {
					return err
				}
				fresh[key] = id
			}
			for _, p := range ts.Samples {
				rows = append(rows, models.MetricSample{SeriesID: id, TimestampMS: p.Timestamp, Value: p.Value})
			}
		}
		return tx.Clauses(clause.OnConflict{DoNothing: true}).CreateInBatches(rows, 250).Error
	})
	if err == nil {
		if len(s.ids)+len(fresh) > 32768 {
			clear(s.ids)
		}
		for key, id := range fresh {
			s.ids[key] = id
		}
	}
	return err
}

// Delete in short transactions to avoid holding the SQLite writer for the whole backlog.
func (s *sqlStore) prune(ctx context.Context, now time.Time) error {
	db := s.db.WithContext(ctx)
	cutoff := now.Add(-s.retention).UnixMilli()
	for i := 0; i < 64; i++ {
		var oldest []int64
		if err := db.Model(&models.MetricSample{}).Where("timestamp_ms < ?", cutoff).Order("timestamp_ms").Limit(2000).Pluck("timestamp_ms", &oldest).Error; err != nil {
			return err
		}
		if len(oldest) == 0 {
			break
		}
		if err := db.Where("timestamp_ms <= ?", oldest[len(oldest)-1]).Delete(&models.MetricSample{}).Error; err != nil {
			return err
		}
		if len(oldest) < 2000 {
			break
		}
	}
	res := db.Where("created_at < ? AND NOT EXISTS (SELECT 1 FROM v2_metric_samples WHERE series_id=v2_metric_series.id)", cutoff/1000).Delete(&models.MetricSeries{})
	if res.RowsAffected > 0 || res.Error != nil {
		clear(s.ids)
	}
	return res.Error
}

func (s *sqlStore) read(ctx context.Context, q selection) ([]prompb.TimeSeries, error) {
	db := s.db.WithContext(ctx)
	query := db.Where("namespace=?", q.namespace)
	for _, m := range q.matchers {
		if m.Type == labels.MatchEqual && m.Name == "__name__" {
			query = query.Where("name=?", m.Value)
		}
	}
	var series []models.MetricSeries
	if err := query.Limit(maxSeries + 1).Find(&series).Error; err != nil {
		return nil, err
	}
	if len(series) > maxSeries {
		return nil, errLimit
	}
	var ids []int64
	byID := map[int64]*prompb.TimeSeries{}
	for _, row := range series {
		var ls labels.Labels
		if err := json.Unmarshal([]byte(row.Labels), &ls); err != nil {
			return nil, err
		}
		if !q.allowed(ls) {
			continue
		}
		ids = append(ids, row.ID)
		byID[row.ID] = &prompb.TimeSeries{Labels: prompb.FromLabels(ls, nil)}
	}
	remaining := q.limit
	for len(ids) > 0 {
		n := min(len(ids), 500)
		var rows []models.MetricSample
		if err := db.Where("series_id IN ? AND timestamp_ms BETWEEN ? AND ?", ids[:n], q.start, q.end).Order("series_id,timestamp_ms").Limit(remaining + 1).Find(&rows).Error; err != nil {
			return nil, err
		}
		if len(rows) > remaining {
			return nil, errLimit
		}
		remaining -= len(rows)
		for _, p := range rows {
			ts := byID[p.SeriesID]
			ts.Samples = append(ts.Samples, prompb.Sample{Timestamp: p.TimestampMS, Value: p.Value})
		}
		ids = ids[n:]
	}
	out := make([]prompb.TimeSeries, 0, len(byID))
	for _, ts := range byID {
		if len(ts.Samples) > 0 {
			out = append(out, *ts)
		}
	}
	return out, nil
}
