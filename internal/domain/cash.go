package domain

import (
	"context"
	"database/sql"
	"strings"
	"time"
)

// Buku kas: pengeluaran, kas masuk lain, setoran modal, prive (SA 17).

// Sumber uang buku kas.
var CashSources = map[string]string{"drawer": "Kas laci", "safe": "Kas toko / brankas", "bank": "Rekening"}

// Jenis kategori kas → arah uang.
var cashKindDir = map[string]string{"expense": "out", "drawing": "out", "income": "in", "capital": "in"}

// CashKindDir mengembalikan arah (in/out) untuk jenis kategori.
func CashKindDir(kind string) string { return cashKindDir[kind] }

// CashTxnInput adalah data satu catatan kas.
type CashTxnInput struct {
	Date        string `json:"date"`      // YYYY-MM-DD; kosong = hari ini
	Direction   string `json:"direction"` // in / out
	CategoryID  int64  `json:"category_id"`
	Amount      int64  `json:"amount"`
	Source      string `json:"source"` // drawer / safe / bank
	Note        string `json:"note"`
	ShiftID     int64  `json:"shift_id"` // admin: shift terbuka untuk sumber kas laci
	RecurringID int64  `json:"recurring_id"`
	App         string `json:"-"`
	StationID   int64  `json:"-"`
	UserID      int64  `json:"-"`
}

// CashTxnResult adalah hasil simpan.
type CashTxnResult struct {
	ID     int64  `json:"id"`
	Number string `json:"number"`
}

func cashEntryKind(dir string) string {
	if dir == "out" {
		return "cash_out"
	}
	return "cash_in"
}

// CreateCashTxn menyimpan satu catatan kas. Dari kasir (App = "kasir") sumber
// selalu laci dan terikat shift kasir itu; dari admin sumber laci wajib memilih
// shift yang sedang berjalan. Catatan laci ikut menghitung uang seharusnya di laci.
func CreateCashTxn(ctx context.Context, tx *sql.Tx, in CashTxnInput) (*CashTxnResult, error) {
	in.Note = strings.TrimSpace(in.Note)
	if in.Direction != "in" && in.Direction != "out" {
		return nil, Bad("Pilih kas keluar atau kas masuk")
	}
	if in.Amount <= 0 {
		return nil, &Error{Status: 400, Msg: "Jumlah harus lebih dari 0", Fields: map[string]string{"amount": "Jumlah harus lebih dari 0"}}
	}
	if in.Amount > 1_000_000_000_000 {
		return nil, &Error{Status: 400, Msg: "Jumlah terlalu besar", Fields: map[string]string{"amount": "Jumlah terlalu besar"}}
	}
	var kind, catName string
	var active int
	err := tx.QueryRowContext(ctx, `SELECT kind, name, active FROM cash_categories WHERE id = ?`, in.CategoryID).Scan(&kind, &catName, &active)
	if isNoRows(err) || (err == nil && active == 0) {
		return nil, &Error{Status: 400, Msg: "Pilih kategori", Fields: map[string]string{"category_id": "Pilih kategori"}}
	} else if err != nil {
		return nil, err
	}
	if cashKindDir[kind] != in.Direction {
		return nil, &Error{Status: 400, Msg: "Kategori " + catName + " tidak cocok dengan arah uang", Fields: map[string]string{"category_id": "Kategori tidak cocok dengan arah uang"}}
	}
	if strings.EqualFold(catName, "Lain-lain") && in.Note == "" {
		return nil, &Error{Status: 400, Msg: "Kategori Lain-lain wajib diberi catatan", Fields: map[string]string{"note": "Tulis untuk apa uang ini"}}
	}
	todayS := Now().Format("2006-01-02")
	if in.Date == "" {
		in.Date = todayS
	}
	d, err := time.ParseInLocation("2006-01-02", in.Date, time.Local)
	if err != nil {
		return nil, &Error{Status: 400, Msg: "Tanggal tidak valid", Fields: map[string]string{"date": "Tanggal tidak valid"}}
	}
	if in.Date > todayS {
		return nil, &Error{Status: 400, Msg: "Tanggal tidak boleh setelah hari ini", Fields: map[string]string{"date": "Tanggal tidak boleh setelah hari ini"}}
	}
	if d.Before(Now().AddDate(-2, 0, 0)) {
		return nil, &Error{Status: 400, Msg: "Tanggal terlalu lama", Fields: map[string]string{"date": "Tanggal terlalu lama"}}
	}
	var shiftID any
	if in.App == "kasir" {
		in.Source = "drawer"
		sh, err := RequireShift(ctx, tx, in.UserID, in.StationID)
		if err != nil {
			return nil, err
		}
		in.ShiftID = sh.ID
	}
	if _, ok := CashSources[in.Source]; !ok {
		return nil, &Error{Status: 400, Msg: "Pilih sumber uang", Fields: map[string]string{"source": "Pilih sumber uang"}}
	}
	if in.Source == "drawer" {
		if in.ShiftID == 0 {
			return nil, &Error{Status: 400, Msg: "Pilih laci kasir (shift yang sedang berjalan)", Fields: map[string]string{"shift_id": "Pilih laci kasir"}}
		}
		var status string
		var station int64
		err := tx.QueryRowContext(ctx, `SELECT status, station_id FROM shifts WHERE id = ?`, in.ShiftID).Scan(&status, &station)
		if isNoRows(err) {
			return nil, NotFound("Shift tidak ditemukan")
		} else if err != nil {
			return nil, err
		}
		if status != "open" {
			return nil, Conflict("shift_not_open", "Shift laci ini sedang ditutup atau sudah ditutup. Pilih sumber lain.")
		}
		in.Date = todayS // uang laci selalu hari ini
		if in.StationID == 0 {
			in.StationID = station
		}
		shiftID = in.ShiftID
	}
	var recurring any
	if in.RecurringID > 0 {
		var rc int64
		if err := tx.QueryRowContext(ctx, `SELECT category_id FROM cash_recurring WHERE id = ?`, in.RecurringID).Scan(&rc); err != nil {
			if isNoRows(err) {
				return nil, NotFound("Biaya rutin tidak ditemukan")
			}
			return nil, err
		}
		recurring = in.RecurringID
	}
	prefix, counter := "KK", "cash_out"
	if in.Direction == "in" {
		prefix, counter = "KM", "cash_in"
	}
	number, err := docNumber(ctx, tx, counter, "", prefix, 3)
	if err != nil {
		return nil, err
	}
	if err := CheckOpenDate(ctx, tx, in.Date); err != nil {
		return nil, err
	}
	app := in.App
	if app == "" {
		app = "admin"
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO cash_txns (number, txn_date, direction, category_id, amount, source, note, shift_id, recurring_id, app, station_id, user_id, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		number, in.Date, in.Direction, in.CategoryID, in.Amount, in.Source, nullStr(in.Note), shiftID, recurring, app, nullID(in.StationID), in.UserID, nowStr())
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	if in.Source == "drawer" {
		amt := in.Amount
		if in.Direction == "out" {
			amt = -amt
		}
		if err := cashEntry(ctx, tx, in.ShiftID, cashEntryKind(in.Direction), "cash", amt, "cash_txns", id); err != nil {
			return nil, err
		}
	}
	if err := Audit(ctx, tx, in.UserID, in.StationID, "cash.create", "cash_txns", id, map[string]any{"number": number, "amount": in.Amount, "direction": in.Direction, "category": catName, "source": in.Source}); err != nil {
		return nil, err
	}
	return &CashTxnResult{ID: id, Number: number}, nil
}

// CancelCashTxn membatalkan catatan kas. Catatan laci hanya bisa dibatalkan
// selama shift-nya belum ditutup (uang laci dikembalikan ke hitungan).
func CancelCashTxn(ctx context.Context, tx *sql.Tx, id, userID int64, reason string) error {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return Bad("Alasan wajib diisi")
	}
	var status, dir, number string
	var amount int64
	var shiftID sql.NullInt64
	err := tx.QueryRowContext(ctx, `SELECT status, direction, amount, shift_id, number FROM cash_txns WHERE id = ?`, id).Scan(&status, &dir, &amount, &shiftID, &number)
	if isNoRows(err) {
		return NotFound("Catatan kas tidak ditemukan")
	} else if err != nil {
		return err
	}
	if status != "posted" {
		return Conflict("already_cancelled", "Catatan ini sudah dibatalkan")
	}
	if shiftID.Valid {
		var ss string
		if err := tx.QueryRowContext(ctx, `SELECT status FROM shifts WHERE id = ?`, shiftID.Int64).Scan(&ss); err != nil {
			return err
		}
		if ss != "open" {
			return Conflict("shift_closed", "Shift laci ini sudah ditutup atau sedang ditutup, jadi catatan laci tidak bisa dibatalkan. Catat kas kebalikannya sebagai koreksi.")
		}
		amt := amount // kebalikan dari entri awal
		if dir == "in" {
			amt = -amount
		}
		if err := cashEntry(ctx, tx, shiftID.Int64, cashEntryKind(dir), "cash", amt, "cash_txns", id); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE cash_txns SET status = 'cancelled', cancel_reason = ?, cancelled_by = ?, cancelled_at = ? WHERE id = ?`,
		reason, userID, nowStr(), id); err != nil {
		return err
	}
	return Audit(ctx, tx, userID, 0, "cash.cancel", "cash_txns", id, map[string]any{"number": number, "reason": reason})
}
