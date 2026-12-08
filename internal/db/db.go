// Package db membuka database SQLite, menjalankan migrasi, dan membuat backup.
package db

import (
	"database/sql"
	"embed"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/pressly/goose/v3"
	_ "modernc.org/sqlite" // driver "sqlite", pure Go tanpa CGO
)

//go:embed migrations/*.sql
var migrations embed.FS

// Open membuka (atau membuat) file database dan menerapkan pragma:
// WAL, busy_timeout, foreign_keys. _txlock=immediate membuat transaksi tulis
// langsung mengambil kunci tulis sehingga beberapa kasir tidak saling deadlock.
func Open(path string) (*sql.DB, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	dsn := "file:" + filepath.ToSlash(path) +
		"?_pragma=journal_mode(WAL)" +
		"&_pragma=busy_timeout(10000)" +
		"&_pragma=foreign_keys(1)" +
		"&_pragma=synchronous(NORMAL)" +
		"&_txlock=immediate"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(8)
	db.SetConnMaxIdleTime(5 * time.Minute)
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

// Migrate menjalankan semua migrasi goose yang belum diterapkan.
func Migrate(db *sql.DB) error {
	goose.SetBaseFS(migrations)
	goose.SetLogger(goose.NopLogger())
	if err := goose.SetDialect("sqlite3"); err != nil {
		return err
	}
	return goose.Up(db, "migrations")
}

// Backup menyalin database secara konsisten memakai VACUUM INTO.
// Aman dipanggil saat kasir sedang bertransaksi.
func Backup(db *sql.DB, dir string) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	name := fmt.Sprintf("posmekar-%s.db", time.Now().Format("20060102-150405"))
	dst := filepath.Join(dir, name)
	_, err := db.Exec("VACUUM INTO '" + strings.ReplaceAll(filepath.ToSlash(dst), "'", "''") + "'")
	if err != nil {
		return "", err
	}
	return dst, nil
}
