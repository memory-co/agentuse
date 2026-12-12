package asset

import (
	"context"
	"database/sql"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	sdk "github.com/memory-co/agentuse/sdk/golang"
)

func (e *QueryEngine) pool(id string, d descriptor, g Grant) (*sql.DB, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if db := e.pools[id]; db != nil {
		return db, nil
	}
	addr := net.JoinHostPort(d.Host, strconv.Itoa(d.Port))
	var db *sql.DB
	switch d.Driver {
	case "mysql":
		cfg := mysql.NewConfig()
		cfg.User, cfg.Passwd, cfg.Net, cfg.Addr, cfg.DBName = d.Username, g.Secret, "tcp", addr, d.Database
		cfg.ParseTime = true
		cfg.Timeout = 5 * time.Second
		if !g.Insecure {
			cfg.TLSConfig = "true"
		}
		connector, err := mysql.NewConnector(cfg)
		if err != nil {
			return nil, ErrQuery
		}
		db = sql.OpenDB(connector)
	case "postgres", "postgresql":
		mode := "verify-full"
		if g.Insecure {
			mode = "disable"
		}
		u := url.URL{Scheme: "postgresql", Host: addr, Path: "/" + d.Database, User: url.UserPassword(d.Username, g.Secret), RawQuery: "sslmode=" + mode + "&connect_timeout=5"}
		cfg, err := pgx.ParseConfig(u.String())
		if err != nil {
			return nil, ErrQuery
		}
		cfg.User, cfg.Password = d.Username, g.Secret
		db = stdlib.OpenDB(*cfg)
	default:
		return nil, ErrInvalid
	}
	db.SetMaxOpenConns(5)
	db.SetMaxIdleConns(2)
	db.SetConnMaxIdleTime(2 * time.Minute)
	e.pools[id] = db
	return db, nil
}

// Only bind values. Column identifiers and all SQL syntax stay in the approved
// template. The database principal must itself have SELECT-only grants.
var macro = regexp.MustCompile(`\$__timeFilter\(([a-zA-Z_][a-zA-Z0-9_.]*)\)|\$__timeFrom\(\)|\$__timeTo\(\)|\$[a-zA-Z_]\w*`)
var selectOnly = regexp.MustCompile(`(?i)^select\b`)

func bindSQL(q sdk.DataQuery, mysql bool) (string, []any, error) {
	text := strings.TrimSpace(q.Query)
	if !selectOnly.MatchString(text) || strings.ContainsAny(text, ";\x00") || strings.Contains(text, "/*") || strings.Contains(text, "--") {
		return "", nil, ErrInvalid
	}
	var args []any
	bind := func(v any) string {
		args = append(args, v)
		if mysql {
			return "?"
		}
		return fmt.Sprintf("$%d", len(args))
	}
	var err error
	from, to := time.Unix(q.From, 0).UTC(), time.Unix(q.To, 0).UTC()
	text = macro.ReplaceAllStringFunc(text, func(key string) string {
		switch key {
		case "$__timeFrom()":
			return bind(from)
		case "$__timeTo()":
			return bind(to)
		}
		if m := macro.FindStringSubmatch(key); m[1] != "" {
			return "(" + m[1] + " BETWEEN " + bind(from) + " AND " + bind(to) + ")"
		}
		value, ok := q.Params[key[1:]]
		if !ok || len(value) > 1024 {
			err = ErrInvalid
		}
		return bind(value)
	})
	return text, args, err
}

func (e *QueryEngine) sqlFrames(ctx context.Context, id string, d descriptor, g Grant, q sdk.DataQuery) ([]sdk.DataFrame, error) {
	text, args, err := bindSQL(q, d.Driver == "mysql")
	if err != nil {
		return nil, err
	}
	db, err := e.pool(id, d, g)
	if err != nil {
		return nil, err
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, ErrQuery
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, text, args...)
	if err != nil {
		return nil, ErrQuery
	}
	defer rows.Close()
	cols, err := rows.ColumnTypes()
	if err != nil || len(cols) > 128 {
		return nil, ErrQuery
	}
	fields := make([]sdk.DataField, len(cols))
	vals, ptrs := make([]any, len(cols)), make([]any, len(cols))
	for i, col := range cols {
		fields[i] = sdk.DataField{Name: col.Name(), Type: "string", Values: []any{}}
		ptrs[i] = &vals[i]
	}
	size := 0
	for n := 0; rows.Next(); n++ {
		if n >= 10000 || rows.Scan(ptrs...) != nil {
			return nil, ErrQuery
		}
		for i, value := range vals {
			f := &fields[i]
			if raw, ok := value.([]byte); ok {
				value = string(raw)
			}
			if str, ok := value.(string); ok {
				size += len(str)
				switch cols[i].DatabaseTypeName() {
				case "DECIMAL", "NUMERIC", "INT", "BIGINT", "DOUBLE", "FLOAT":
					if num, err := strconv.ParseFloat(str, 64); err == nil {
						value = num
					}
				}
			}
			size += 16
			if size > 4<<20 {
				return nil, ErrQuery
			}
			switch v := value.(type) {
			case time.Time:
				f.Type = "time"
				value = v.UnixMilli()
			case int64, float64, uint64:
				f.Type = "number"
			case bool:
				f.Type = "boolean"
			}
			f.Values = append(f.Values, value)
		}
	}
	if rows.Err() != nil {
		return nil, ErrQuery
	}
	return []sdk.DataFrame{{Name: d.Database, Fields: fields}}, nil
}
