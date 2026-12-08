package domain

import (
	"context"
	"strconv"
	"strings"
)

// CashRoundUnit membaca satuan pembulatan tunai dari pengaturan (SA 13 A). 0 = tanpa pembulatan.
// Belum diatur = 0 (nonaktif; pemilik membatalkan pembulatan otomatis 6 Des 2026).
func CashRoundUnit(ctx context.Context, q Q) int64 {
	var v string
	if err := q.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = 'cash_rounding_unit'`).Scan(&v); err != nil {
		return 0
	}
	n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
	if err != nil || n < 0 {
		return 0
	}
	return n
}

// RoundUpBy mengembalikan selisih pembulatan ke atas: bulat(x) - x, dengan 0 <= selisih < unit.
// Nilai kecil/negatif atau unit <= 1 tidak dibulatkan.
func RoundUpBy(x, unit int64) int64 {
	if unit <= 1 || x <= 0 {
		return 0
	}
	if r := x % unit; r != 0 {
		return unit - r
	}
	return 0
}
