// Package export generates administrator-requested snapshots across all workspaces.
package export

import (
	"context"
	"errors"
	"io"
	"log"
	"sync"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	agentuse "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/memory-co/agentuse/server/internal/service/file"
)

const (
	namespace    = "exports"
	leaseTimeout = 5 * time.Minute
	running      = "running"
	completed    = "completed"
	failed       = "failed"
)

var ErrConflict = errors.New("export is running or unavailable for this operation")

type ArchiveReader interface {
	WalkArchivedEvents(context.Context, models.Run, func(models.RunEvent) error) error
}

type Service struct {
	database *database.DB
	Files    *file.Service
	db       *gorm.DB
	runs     ArchiveReader
	now      func() time.Time
	ctx      context.Context
	cancel   context.CancelFunc
	mu       sync.Mutex
	workers  sync.WaitGroup
}

func New(db *database.DB, runs ArchiveReader, now func() time.Time) *Service {
	ctx, cancel := context.WithCancel(context.Background())
	return &Service{database: db, db: db.Connection(), runs: runs, now: now, ctx: ctx, cancel: cancel}
}

func (s *Service) Close() {
	s.mu.Lock()
	s.cancel()
	s.mu.Unlock()
	s.workers.Wait()
}

func describe(j models.ServerExport) agentuse.ServerExport {
	return agentuse.ServerExport{
		ID: j.ID, RequestedBy: j.RequestedBy, IncludeAttachments: j.IncludeAttachments,
		Phase: j.Phase, PhaseCurrent: j.PhaseCurrent, PhaseTotal: j.PhaseTotal, UpdatedAt: j.UpdatedAt,
		Status: j.Status, CreatedAt: j.CreatedAt, CompletedAt: j.CompletedAt,
		SizeBytes: j.SizeBytes, SHA256: j.SHA256, RowCount: j.RowCount, FileCount: j.FileCount, Error: j.Error,
	}
}

// A lost worker must not hold the unique slot indefinitely. A server restart
// alone does not prove that a worker on another replica has stopped.
func (s *Service) expire(ctx context.Context) error {
	now := s.now()
	return s.db.WithContext(ctx).Model(&models.ServerExport{}).
		Where("active_marker = 1 AND updated_at <= ?", now.Add(-leaseTimeout).Unix()).
		Updates(map[string]any{
			"status": failed, "error": "export interrupted", "active_marker": nil,
			"completed_at": now.Unix(), "updated_at": now.Unix(),
		}).Error
}

func (s *Service) Start(ctx context.Context, user string, include bool) (agentuse.ServerExport, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ctx.Err() != nil || s.Files == nil {
		return agentuse.ServerExport{}, errors.New("export service unavailable")
	}
	if err := s.expire(ctx); err != nil {
		return agentuse.ServerExport{}, err
	}
	active := int16(1)
	now := s.now().Unix()
	j := models.ServerExport{
		ID: uuid.NewString(), RequestedBy: user, CreatedAt: now, UpdatedAt: now, IncludeAttachments: include,
		Status: running, ActiveMarker: &active, Phase: "tables", PhaseTotal: int64(len(database.DataModels())),
	}
	if err := s.db.WithContext(ctx).Create(&j).Error; err != nil {
		if errors.Is(err, gorm.ErrDuplicatedKey) {
			err = ErrConflict
		}
		return agentuse.ServerExport{}, err
	}
	s.workers.Add(1)
	go s.generate(j)
	return describe(j), nil
}

func (s *Service) generate(j models.ServerExport) {
	defer s.workers.Done()
	ctx, cancel := context.WithCancel(s.ctx)
	p := &progress{phase: j.Phase, total: j.PhaseTotal}
	done := make(chan struct{})
	go s.report(ctx, cancel, j.ID, p, done)
	err := s.Files.PutGenerated(ctx, namespace, j.ID+".zip", true, func(w io.Writer) error {
		return s.archive(ctx, &j, w, p)
	})
	cancel()
	<-done
	now := s.now().Unix()
	fields := p.fields(now)
	fields["completed_at"], fields["active_marker"] = now, nil
	if err != nil {
		log.Printf("export %s: %v", j.ID, err)
		fields["status"], fields["error"] = failed, "export failed"
	} else {
		fields["status"], fields["size_bytes"], fields["sha256"] = completed, j.SizeBytes, j.SHA256
		fields["phase"], fields["phase_current"], fields["phase_total"] = completed, 1, 1
	}
	result := s.db.Model(&models.ServerExport{}).Where("id=? AND status=?", j.ID, running).Updates(fields)
	if result.Error != nil {
		log.Printf("finalize export %s: %v", j.ID, result.Error)
	}
	if err == nil && result.RowsAffected == 0 && result.Error == nil {
		_ = s.Files.Delete(context.Background(), namespace, j.ID+".zip")
	}
}

func (s *Service) List(ctx context.Context) ([]agentuse.ServerExport, error) {
	var jobs []models.ServerExport
	if err := s.db.WithContext(ctx).Order("created_at DESC, id DESC").Find(&jobs).Error; err != nil {
		return nil, err
	}
	out := make([]agentuse.ServerExport, len(jobs))
	for i, j := range jobs {
		if s.stale(j) {
			var err error
			out[i], err = s.Get(ctx, j.ID)
			if err != nil {
				return nil, err
			}
		} else {
			out[i] = describe(j)
		}
	}
	return out, nil
}

func (s *Service) stale(j models.ServerExport) bool {
	return j.Status == running && j.UpdatedAt <= s.now().Add(-leaseTimeout).Unix()
}

func (s *Service) Get(ctx context.Context, id string) (agentuse.ServerExport, error) {
	var j models.ServerExport
	err := s.db.WithContext(ctx).Take(&j, "id=?", id).Error
	if err == nil && s.stale(j) {
		if err = s.expire(ctx); err == nil {
			err = s.db.WithContext(ctx).Take(&j, "id=?", id).Error
		}
	}
	return describe(j), database.RecordError(err)
}

func (s *Service) Download(ctx context.Context, id string) (io.ReadCloser, int64, error) {
	j, err := s.Get(ctx, id)
	if err != nil {
		return nil, 0, err
	}
	if j.Status != completed {
		return nil, 0, ErrConflict
	}
	stream, size, err := s.Files.Get(ctx, namespace, j.ID+".zip")
	if err == nil && size != j.SizeBytes {
		stream.Close()
		return nil, 0, errors.New("export size mismatch")
	}
	return stream, size, err
}

func (s *Service) Delete(ctx context.Context, id string) error {
	j, err := s.Get(ctx, id)
	if err != nil {
		return err
	}
	if j.Status == running {
		return ErrConflict
	}
	if err = s.Files.Delete(ctx, namespace, j.ID+".zip"); err != nil {
		return err
	}
	return s.db.WithContext(ctx).Delete(&models.ServerExport{}, "id=?", j.ID).Error
}
