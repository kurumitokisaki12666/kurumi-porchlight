package store

import (
	"database/sql"
	"errors"
	"fmt"
	_ "modernc.org/sqlite"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type DB struct {
	*sql.DB
	Path string
}
type Row map[string]string

func (r Row) Int(k string) int64 { n, _ := strconv.ParseInt(r[k], 10, 64); return n }
func (r Row) On(k string) bool   { return r[k] == "1" }

const cache = `CREATE TABLE IF NOT EXISTS antispam_cache(
 user_id INTEGER NOT NULL, platform TEXT NOT NULL, banned INTEGER NOT NULL,
 checked_at INTEGER NOT NULL, PRIMARY KEY(user_id,platform));`

// Open applies both the schema and any missing legacy columns in one transaction.
func Open(file, schema string, columns map[string][]string, after string) (*DB, error) {
	if file != ":memory:" {
		if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
			return nil, err
		}
		f, err := os.OpenFile(file, os.O_CREATE|os.O_RDWR, 0600)
		if err != nil {
			return nil, err
		}
		f.Close()
	}
	db, err := sql.Open("sqlite", file)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	ok := false
	defer func() {
		if !ok {
			db.Close()
		}
	}()
	if _, err = db.Exec("PRAGMA busy_timeout=5000; PRAGMA journal_mode=WAL; PRAGMA temp_store=MEMORY"); err != nil {
		return nil, err
	}
	tx, err := db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err = tx.Exec(schema + cache); err != nil {
		return nil, err
	}
	for table, defs := range columns {
		for _, def := range defs {
			var n int
			if err = tx.QueryRow("SELECT count(*) FROM pragma_table_info(?) WHERE name=?", table, strings.Fields(def)[0]).Scan(&n); err != nil {
				return nil, err
			}
			if n == 0 {
				if _, err = tx.Exec("ALTER TABLE " + table + " ADD COLUMN " + def); err != nil {
					return nil, err
				}
			}
		}
	}
	if after != "" {
		if _, err = tx.Exec(after); err != nil {
			return nil, err
		}
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	ok = true
	return &DB{db, file}, nil
}

// Handler queries abort the current update on errors rather than interpreting
// failed reads as a missing ban or a missing account.
func (d *DB) Run(q string, args ...any) int64 {
	res, err := d.Exec(q, args...)
	if err != nil {
		panic(err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		panic(err)
	}
	return n
}
func (d *DB) Rows(q string, args ...any) []Row {
	rows, err := d.Query(q, args...)
	if err != nil {
		panic(err)
	}
	defer rows.Close()
	keys, err := rows.Columns()
	if err != nil {
		panic(err)
	}
	var out []Row
	values := make([]any, len(keys))
	p := make([]any, len(keys))
	for i := range values {
		p[i] = &values[i]
	}
	for rows.Next() {
		if err = rows.Scan(p...); err != nil {
			panic(err)
		}
		row := Row{}
		for i, k := range keys {
			if values[i] != nil {
				row[k] = fmt.Sprint(values[i])
			}
		}
		out = append(out, row)
	}
	if err = rows.Err(); err != nil {
		panic(err)
	}
	return out
}
func (d *DB) One(q string, args ...any) Row {
	rows := d.Rows(q, args...)
	if len(rows) > 0 {
		return rows[0]
	}
	return nil
}
func (d *DB) Setting(k, def string) string {
	var s string
	err := d.QueryRow("SELECT COALESCE(value,?) FROM settings WHERE key=?", def, k).Scan(&s)
	if errors.Is(err, sql.ErrNoRows) {
		return def
	}
	if err != nil {
		panic(err)
	}
	return s
}
func (d *DB) Set(k string, v any) {
	d.Run("INSERT OR REPLACE INTO settings(key,value) VALUES(?,?)", k, fmt.Sprint(v))
}
