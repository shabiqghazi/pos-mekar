package domain

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"unicode"
)

// NextCounter menaikkan counter dokumen dan mengembalikan nilai baru.
func NextCounter(ctx context.Context, tx *sql.Tx, key string) (int64, error) {
	// Tanpa RETURNING: SQLite di build windows/386 (modernc v1.18.2) adalah 3.33,
	// sedangkan RETURNING baru ada sejak 3.35.
	if _, err := tx.ExecContext(ctx, `INSERT INTO counters (key, value) VALUES (?, 1)
		ON CONFLICT(key) DO UPDATE SET value = value + 1`, key); err != nil {
		return 0, err
	}
	var v int64
	err := tx.QueryRowContext(ctx, `SELECT value FROM counters WHERE key = ?`, key).Scan(&v)
	return v, err
}

func today() string { return Now().Format("20060102") }

// docNumber membuat nomor dokumen: prefix-YYYYMMDD-NNN (digits angka urut).
func docNumber(ctx context.Context, tx *sql.Tx, counterKind, station, prefix string, digits int) (string, error) {
	d := today()
	key := counterKind + ":" + d
	if station != "" {
		key = counterKind + ":" + station + ":" + d
	}
	n, err := NextCounter(ctx, tx, key)
	if err != nil {
		return "", err
	}
	parts := []string{}
	if prefix != "" {
		parts = append(parts, prefix)
	}
	if station != "" {
		parts = append(parts, station)
	}
	parts = append(parts, d, fmt.Sprintf("%0*d", digits, n))
	return strings.Join(parts, "-"), nil
}

// Audit menulis jejak audit.
func Audit(ctx context.Context, q Q, userID, stationID int64, action, entity string, entityID int64, data any) error {
	var js any
	if data != nil {
		b, _ := json.Marshal(data)
		js = string(b)
	}
	_, err := q.ExecContext(ctx, `INSERT INTO audit_log (at, user_id, station_id, action, entity, entity_id, data) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		nowStr(), nullID(userID), nullID(stationID), action, entity, nullID(entityID), js)
	return err
}

// NormalizePhone: hanya angka, awalan 62 -> 0.
func NormalizePhone(s string) string {
	var b strings.Builder
	for _, r := range s {
		if unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	p := b.String()
	if strings.HasPrefix(p, "62") {
		p = "0" + p[2:]
	}
	return p
}

// MethodLabel menerjemahkan cara bayar untuk struk/laporan.
func MethodLabel(m string) string {
	switch m {
	case "cash":
		return "Tunai"
	case "qris":
		return "QRIS"
	case "transfer":
		return "Transfer"
	case "debt":
		return "Utang"
	case "exchange", "exchange_credit":
		return "Tukar barang"
	}
	return m
}
