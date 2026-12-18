// Package database owns the Server metadata database, ORM models and migrations.
package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"time"

	mysqldriver "github.com/go-sql-driver/mysql"
	"github.com/jackc/pgx/v5"
	sqlite3 "github.com/ncruces/go-sqlite3"
	"github.com/ncruces/go-sqlite3/gormlite"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"

	"github.com/memory-co/agentuse/internal/privatefile"
	"github.com/memory-co/agentuse/server/internal/database/models"
)

// ErrNotFound 表示要找的行不存在(或不属于当前用户)。
var ErrNotFound = errors.New("database: not found")

// RecordError preserves the service error contract for single-record lookups.
func RecordError(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrNotFound
	}
	return err
}

// Config selects the metadata backend. SQLite is the default; DSN is its file
// path or a MySQL/PostgreSQL connection string, depending on Driver.
type Config struct {
	Driver string
	DSN    string
}

type DB struct {
	sqliteReaderDSN string
	db              *gorm.DB
}

func Open(path string) (*DB, error) { return OpenConfig(Config{Driver: "sqlite", DSN: path}) }

func OpenConfig(config Config) (*DB, error) {
	store, err := connect(config, false)
	if err != nil {
		return nil, err
	}
	if err = migrate(store.db); err != nil {
		store.Close()
		return nil, fmt.Errorf("database: migrate: %w", err)
	}
	return store, nil
}

// connect deliberately skips schema initialization for offline transfers.
func connect(config Config, readOnly bool) (*DB, error) {
	if config.Driver == "" {
		config.Driver = "sqlite"
	}
	var dialector gorm.Dialector
	var readerDSN string
	switch config.Driver {
	case "sqlite":
		path := config.DSN
		if path == "" {
			return nil, errors.New("sqlite database path is required")
		}
		dsn := "file::memory:"
		if path != ":memory:" {
			absolute, err := filepath.Abs(path)
			if err != nil {
				return nil, err
			}
			dsn = (&url.URL{Scheme: "file", Path: filepath.ToSlash(absolute)}).String()
			readerDSN = dsn + "?mode=ro&_pragma=busy_timeout(5000)"
			if readOnly {
				// A legacy source must already exist. Do not create it, change
				// its permissions or switch its journal mode during export.
				dialector = gormlite.Open(readerDSN)
				readerDSN = ""
				break
			}
			if err := protectSQLiteFiles(absolute); err != nil {
				return nil, fmt.Errorf("database: secure SQLite files: %w", err)
			}
		}
		dsn += "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_txlock=immediate"
		dialector = gormlite.Open(dsn)
	case "mysql":
		parsed, err := mysqldriver.ParseDSN(config.DSN)
		if err != nil || parsed.DBName == "" {
			return nil, errors.New("invalid MySQL DSN: a database name is required")
		}
		parsed.ClientFoundRows = true
		dialector = mysql.Open(parsed.FormatDSN())
	case "postgres":
		if config.DSN == "" {
			return nil, errors.New("PostgreSQL DSN is required")
		}
		if _, err := pgx.ParseConfig(config.DSN); err != nil {
			return nil, errors.New("invalid PostgreSQL DSN")
		}
		dialector = postgres.Open(config.DSN)
	default:
		return nil, fmt.Errorf("unsupported database driver %q (use sqlite, mysql, or postgres)", config.Driver)
	}
	var db *gorm.DB
	var err error
	deadline := time.Now().Add(5 * time.Second)
	for {
		db, err = gorm.Open(dialector, &gorm.Config{Logger: logger.Default.LogMode(logger.Silent), SkipDefaultTransaction: true, TranslateError: true})
		if err == nil {
			break
		}
		if db != nil {
			if pool, e := db.DB(); e == nil {
				pool.Close()
			}
		}
		// SQLite cannot run its busy handler for every journal-mode transition.
		// Concurrent first opens may therefore fail before migration can lock.
		if config.Driver != "sqlite" || !(errors.Is(err, sqlite3.BUSY) || errors.Is(err, sqlite3.LOCKED)) || time.Now().After(deadline) {
			return nil, fmt.Errorf("database: connect %s: %w", config.Driver, err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	pool, err := db.DB()
	if err != nil {
		return nil, err
	}
	pool.SetMaxOpenConns(16)
	pool.SetMaxIdleConns(4)
	pool.SetConnMaxLifetime(30 * time.Minute)
	if config.Driver == "sqlite" {
		pool.SetMaxOpenConns(1)
		pool.SetMaxIdleConns(1)
		pool.SetConnMaxLifetime(0)
	}
	return &DB{db: db, sqliteReaderDSN: readerDSN}, nil
}

func protectSQLiteFiles(path string) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	if err = privatefile.Protect(path); err != nil {
		return err
	}
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		if err := privatefile.Protect(path + suffix); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

func (s *DB) Close() error {
	pool, err := s.db.DB()
	if err != nil {
		return err
	}
	return pool.Close()
}

// Connection supplies the ORM executor for service-owned transactions.
func (s *DB) Connection() *gorm.DB { return s.db }

// Begin preserves the serialized metadata transaction boundary previously
// provided by SQLite IMMEDIATE. The database row lock also covers separate
// connections/processes; correctness never depends on a Go mutex.
func Begin(ctx context.Context, db *gorm.DB) (*gorm.DB, error) {
	tx := db.WithContext(ctx).Begin()
	if tx.Error != nil {
		return nil, tx.Error
	}
	if db.Dialector.Name() != "sqlite" {
		var lock models.TransactionLock
		if err := tx.Session(&gorm.Session{NewDB: true}).Clauses(clause.Locking{Strength: "UPDATE"}).Take(&lock, "id=?", 1).Error; err != nil {
			tx.Rollback()
			return nil, err
		}
	}
	return tx.Session(&gorm.Session{NewDB: true}), nil
}

func (s *DB) Tx(ctx context.Context, fn func(*gorm.DB) error) error {
	tx, err := Begin(ctx, s.db)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = fn(tx); err != nil {
		return err
	}
	return tx.Commit().Error
}

// ReadSnapshot gives long reads a consistent view without taking the shared
// metadata writer lock. File-backed SQLite has a single application connection,
// so use a separate WAL reader for the lifetime of the snapshot.
func (s *DB) ReadSnapshot(ctx context.Context, fn func(*gorm.DB) error) error {
	db := s.db
	opts := &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead}
	if db.Dialector.Name() == "sqlite" {
		opts.Isolation = sql.LevelDefault
	}
	if s.sqliteReaderDSN != "" {
		reader, err := gorm.Open(gormlite.Open(s.sqliteReaderDSN), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
		if err != nil {
			return err
		}
		pool, err := reader.DB()
		if err != nil {
			return err
		}
		defer pool.Close()
		db = reader
	}
	return db.WithContext(ctx).Transaction(fn, opts)
}
