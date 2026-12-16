package export

import (
	"context"
	"log"
	"sync"
	"time"

	"github.com/memory-co/agentuse/server/internal/database/models"
)

// The worker only updates counters in memory. One reporter persists progress
// independently, even when object storage is busy or the DB snapshot is open.
type progress struct {
	mu             sync.Mutex
	phase          string
	current, total int64
	rows, files    int64
}

func (p *progress) begin(phase string, total int64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.phase, p.current, p.total = phase, 0, total
}

func (p *progress) advance(units, rows, files int64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.current += units
	p.rows += rows
	p.files += files
}

func (p *progress) Write(b []byte) (int, error) {
	p.advance(int64(len(b)), 0, 0)
	return len(b), nil
}

func (p *progress) fields(now int64) map[string]any {
	p.mu.Lock()
	defer p.mu.Unlock()
	return map[string]any{
		"updated_at": now, "phase": p.phase, "phase_current": p.current, "phase_total": p.total,
		"row_count": p.rows, "file_count": p.files,
	}
}

func (s *Service) report(ctx context.Context, cancel context.CancelFunc, id string, p *progress, done chan struct{}) {
	defer close(done)
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			result := s.db.WithContext(ctx).Model(&models.ServerExport{}).Where("id=? AND status=?", id, running).Updates(p.fields(s.now().Unix()))
			if result.Error != nil {
				if ctx.Err() == nil {
					log.Printf("export progress %s: %v", id, result.Error)
				}
			} else if result.RowsAffected == 0 {
				cancel()
				return
			}
		}
	}
}
