// Package domain berisi aturan bisnis POS Mekar (harga, stok FIFO, shift,
// penjualan, retur, utang, gudang). Semua fungsi tulis menerima *sql.Tx agar
// satu aksi tersimpan bersama atau gagal bersama.
package domain

import (
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Error adalah galat untuk pengguna (pesan bahasa Indonesia) dengan status HTTP.
type Error struct {
	Status int
	Code   string
	Msg    string
	Fields map[string]string
}

func (e *Error) Error() string { return e.Msg }

// Bad = 400 data salah.
func Bad(format string, a ...any) *Error {
	return &Error{Status: 400, Msg: fmt.Sprintf(format, a...)}
}

// Conflict = 409.
func Conflict(code, format string, a ...any) *Error {
	return &Error{Status: 409, Code: code, Msg: fmt.Sprintf(format, a...)}
}

// NotFound = 404.
func NotFound(format string, a ...any) *Error {
	return &Error{Status: 404, Msg: fmt.Sprintf(format, a...)}
}

// AsError mengembalikan *Error jika err adalah galat domain.
func AsError(err error) (*Error, bool) {
	var e *Error
	if errors.As(err, &e) {
		return e, true
	}
	return nil, false
}

// TimeFormat adalah format waktu di database (waktu lokal server).
const TimeFormat = "2006-01-02 15:04:05"

// Now mengembalikan waktu sekarang. Bisa diganti di test.
var Now = time.Now

func nowStr() string { return Now().Format(TimeFormat) }

func isNoRows(err error) bool { return errors.Is(err, sql.ErrNoRows) }

// OpenPriceTracksStock: keputusan klien P1 (5 Des 2026) — barang "harga diisi kasir"
// TETAP dihitung stoknya dan punya harga beli. Set false untuk kembali ke asumsi lama.
var OpenPriceTracksStock = true
