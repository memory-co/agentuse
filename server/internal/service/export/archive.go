package export

import (
	"archive/zip"
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/gob"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"reflect"
	"slices"
	"strings"

	"gorm.io/gorm"

	"github.com/memory-co/agentuse/internal/workspace"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/database/models"
	"github.com/memory-co/agentuse/server/internal/service/file"
)

const rowsPerPart = 10000

var excludedColumns = map[string][]string{
	"users":               {"password_hash", "one_time_password_hash", "token_hash"},
	"devices":             {"setup_token", "key_hash"},
	"device_certificates": {"key_hash"},
	"runs":                {"access_token_hash"},
}

type manifest struct {
	DatabaseMajor      int                   `json:"database_major"`
	Format             string                `json:"format"`
	CreatedAt          int64                 `json:"created_at"`
	IncludeAttachments bool                  `json:"include_attachments"`
	ExcludedColumns    map[string][]string   `json:"excluded_columns"`
	ExcludedSettings   []string              `json:"excluded_settings"`
	Tables             map[string]*tableInfo `json:"tables"`
	FileCount          int64                 `json:"file_count"`
}
type tableInfo struct {
	Rows  int64    `json:"rows"`
	Parts []string `json:"parts"`
}

type tableWriter struct {
	progress *progress
	zip      *zip.Writer
	name     string
	info     *tableInfo
	dst      io.Writer
	enc      *json.Encoder
}

func (t *tableWriter) nextPart() error {
	if t.dst != nil {
		if _, err := io.WriteString(t.dst, "]\n"); err != nil {
			return err
		}
	}
	name := fmt.Sprintf("data/%s/%06d.json", t.name, len(t.info.Parts)+1)
	w, err := t.zip.Create(name)
	if err != nil {
		return err
	}
	t.info.Parts = append(t.info.Parts, name)
	t.dst = w
	t.enc = json.NewEncoder(w)
	t.enc.SetEscapeHTML(false)
	_, err = io.WriteString(w, "[\n")
	return err
}

func (t *tableWriter) add(record any) error {
	if t.info.Rows%rowsPerPart == 0 {
		if err := t.nextPart(); err != nil {
			return err
		}
	} else if _, err := io.WriteString(t.dst, ","); err != nil {
		return err
	}
	if err := t.enc.Encode(record); err != nil {
		return err
	}
	t.info.Rows++
	t.progress.advance(0, 1, 0)
	return nil
}

func (t *tableWriter) finish() error {
	if t.dst == nil {
		if err := t.nextPart(); err != nil {
			return err
		}
	}
	_, err := io.WriteString(t.dst, "]\n")
	return err
}

// Scan only published columns. Typed destinations preserve numbers and booleans
// even with MySQL's byte-valued driver results. The extra pointer retains NULL.
func writeTable(tx *gorm.DB, z *zip.Writer, m *manifest, model any, p *progress) (*tableWriter, error) {
	stmt := &gorm.Statement{DB: tx}
	if err := stmt.Parse(model); err != nil {
		return nil, err
	}
	name := strings.TrimPrefix(stmt.Schema.Table, models.TablePrefix)
	t := &tableWriter{progress: p, zip: z, name: name, info: &tableInfo{}}
	m.Tables[name] = t.info
	record := map[string]any{}
	var columns []string
	var dest []any
	for _, col := range stmt.Schema.DBNames {
		if slices.Contains(excludedColumns[name], col) {
			continue
		}
		ptr := reflect.New(reflect.PointerTo(stmt.Schema.FieldsByDBName[col].IndirectFieldType)).Interface()
		columns = append(columns, col)
		dest = append(dest, ptr)
		record[col] = ptr
	}
	q := tx.Model(model).Unscoped().Select(columns)
	if name == "settings" {
		q = q.Where("setting_key <> ?", models.ServerSecuritySettingKey)
	}
	rows, err := q.Rows()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		if err = rows.Scan(dest...); err != nil {
			return nil, err
		}
		if err = t.add(record); err != nil {
			return nil, err
		}
	}
	return t, rows.Err()
}

type snapshot struct {
	archives, files, fileBytes int64
	events                     *tableWriter
}

// Spool just the immutable references. Holding every file and archived run
// in memory makes even a JSON-only export grow with all historical runs.
func spoolRefs[T any](query *gorm.DB, enc *gob.Encoder, count func(*T)) error {
	rows, err := query.Model(new(T)).Rows()
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var ref T
		if err = query.ScanRows(rows, &ref); err != nil {
			return err
		}
		if err = enc.Encode(&ref); err != nil {
			return err
		}
		count(&ref)
	}
	return rows.Err()
}

func (snap *snapshot) writeDatabase(tx *gorm.DB, z *zip.Writer, m *manifest, p *progress, refs io.Writer) error {
	for _, model := range database.DataModels() {
		if _, events := model.(*models.RunEvent); events {
			continue
		}
		t, err := writeTable(tx, z, m, model, p)
		if err != nil {
			return fmt.Errorf("export %T: %w", model, err)
		}
		if err = t.finish(); err != nil {
			return err
		}
		p.advance(1, 0, 0)
	}
	enc := gob.NewEncoder(refs)
	runs := tx.Select("id,namespace,conversation_id,agent_id,agent_version_id,device_id,session_id,event_archive_id").
		Where("event_archive_id IS NOT NULL")
	if err := spoolRefs(runs, enc, func(*models.Run) { snap.archives++ }); err != nil {
		return err
	}
	if m.IncludeAttachments {
		uses := tx.Model(&models.FileUse{}).Select("1").
			Where("v2_file_use.namespace=v2_file.namespace AND v2_file_use.file_sha256=v2_file.sha256").
			Where("v2_file_use.scope_kind <> ?", "run_events")
		if err := spoolRefs(tx.Where("EXISTS (?)", uses), enc, func(f *models.File) {
			snap.files++
			snap.fileBytes += f.SizeBytes
		}); err != nil {
			return err
		}
	}
	var err error
	snap.events, err = writeTable(tx, z, m, &models.RunEvent{}, p)
	return err
}

func (s *Service) archive(ctx context.Context, j *models.ServerExport, w io.Writer, p *progress) error {
	refs, err := os.CreateTemp("", "agentuse-export-refs-*")
	if err != nil {
		return err
	}
	defer os.Remove(refs.Name())
	defer refs.Close()
	m := manifest{
		DatabaseMajor: models.DatabaseMajor,
		Format:        "agentuse.export.v1", CreatedAt: j.CreatedAt, IncludeAttachments: j.IncludeAttachments,
		ExcludedColumns: excludedColumns, ExcludedSettings: []string{models.ServerSecuritySettingKey},
		Tables: map[string]*tableInfo{},
	}
	hash := sha256.New()
	size := new(counter)
	z := zip.NewWriter(io.MultiWriter(w, hash, size))
	var snap snapshot
	buf := bufio.NewWriter(refs)
	err = s.database.ReadSnapshot(ctx, func(tx *gorm.DB) error {
		return snap.writeDatabase(tx, z, &m, p, buf)
	})
	if err != nil {
		return err
	}
	if err = buf.Flush(); err != nil {
		return err
	}
	if _, err = refs.Seek(0, io.SeekStart); err != nil {
		return err
	}
	dec := gob.NewDecoder(refs)
	p.begin("archives", snap.archives)
	for range snap.archives {
		var r models.Run
		if err = dec.Decode(&r); err != nil {
			return err
		}
		err = s.runs.WalkArchivedEvents(workspace.WithID(ctx, r.Namespace), r, func(e models.RunEvent) error {
			return snap.events.add(map[string]any{
				"namespace": e.Namespace, "id": e.ID, "conversation_id": e.ConversationID,
				"session_id": e.SessionID, "run_id": e.RunID, "agent_id": e.AgentID, "agent_version_id": e.AgentVersionID,
				"device_id": e.DeviceID, "event_seq": e.EventSeq, "message_id": e.MessageID, "kind": e.Kind,
				"payload": e.Payload, "created_at": e.CreatedAt,
			})
		})
		if err != nil {
			return fmt.Errorf("read run archive %s: %w", r.ID, err)
		}
		p.advance(1, 0, 0)
	}
	if err = snap.events.finish(); err != nil {
		return err
	}
	p.begin("attachments", snap.fileBytes)
	for range snap.files {
		var blob models.File
		if err = dec.Decode(&blob); err != nil {
			return err
		}
		if err = writeFile(ctx, s.Files, z, blob, p); err != nil {
			return fmt.Errorf("export blob %s: %w", blob.SHA256, err)
		}
		m.FileCount++
		p.advance(0, 0, 1)
	}
	p.begin("publishing", 0)
	dst, err := z.Create("manifest.json")
	if err != nil {
		return err
	}
	if err = json.NewEncoder(dst).Encode(m); err != nil {
		return err
	}
	if err = z.Close(); err != nil {
		return err
	}
	j.SizeBytes, j.SHA256 = int64(*size), hex.EncodeToString(hash.Sum(nil))
	return nil
}

type counter int64

func (c *counter) Write(p []byte) (int, error) { *c += counter(len(p)); return len(p), nil }

func writeFile(ctx context.Context, files *file.Service, z *zip.Writer, blob models.File, p *progress) error {
	src, size, err := files.OpenBlob(ctx, blob)
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := z.Create("files/" + blob.Namespace + "/" + blob.SHA256)
	if err != nil {
		return err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(dst, h, p), src)
	if err != nil {
		return err
	}
	if n != size || hex.EncodeToString(h.Sum(nil)) != blob.SHA256 {
		return fmt.Errorf("attachment integrity check failed")
	}
	return nil
}
