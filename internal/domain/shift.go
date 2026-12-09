package domain

import (
	"context"
	"database/sql"
	"encoding/json"
)

// Shift adalah shift kasir yang sedang terbuka (tanpa angka seharusnya).
type Shift struct {
	ID          int64  `json:"id"`
	StationID   int64  `json:"station_id"`
	StationName string `json:"station_name"`
	UserID      int64  `json:"user_id"`
	UserName    string `json:"user_name"`
	OpenedAt    string `json:"opened_at"`
	OpeningCash int64  `json:"opening_cash"`
	Status      string `json:"status"`  // open / closing
	Counted     bool   `json:"counted"` // hitungan pertama sudah diisi (angka seharusnya sudah pernah dilihat)
}

// OpenShiftOf mengembalikan shift terbuka milik pengguna (di meja mana pun), atau nil.
func OpenShiftOf(ctx context.Context, q Q, userID int64) (*Shift, error) {
	var s Shift
	err := q.QueryRowContext(ctx, `SELECT s.id, s.station_id, st.name, s.user_id, u.full_name, s.opened_at, s.opening_cash, s.status,
		s.first_counted_cash IS NOT NULL
		FROM shifts s JOIN stations st ON st.id = s.station_id JOIN users u ON u.id = s.user_id
		WHERE s.user_id = ? AND s.status <> 'closed'`, userID).
		Scan(&s.ID, &s.StationID, &s.StationName, &s.UserID, &s.UserName, &s.OpenedAt, &s.OpeningCash, &s.Status, &s.Counted)
	if isNoRows(err) {
		return nil, nil
	}
	return &s, err
}

// RequireShift memastikan pengguna punya shift terbuka (bukan sedang ditutup) di meja ini.
func RequireShift(ctx context.Context, q Q, userID, stationID int64) (*Shift, error) {
	s, err := OpenShiftOf(ctx, q, userID)
	if err != nil {
		return nil, err
	}
	if s == nil {
		return nil, Conflict("no_shift", "Shift belum dibuka. Buka shift dulu.")
	}
	if s.StationID != stationID {
		return nil, Conflict("no_shift", "Shift Anda terbuka di %s. Tutup dulu di sana.", s.StationName)
	}
	if s.Status == "closing" {
		return nil, Conflict("shift_closing", "Shift sedang ditutup. Pilih \"Lanjut melayani\" jika masih perlu bertransaksi.")
	}
	return s, nil
}

// OpenShift membuka shift baru.
func OpenShift(ctx context.Context, tx *sql.Tx, userID, stationID, openingCash int64) (*Shift, error) {
	if openingCash < 0 {
		return nil, Bad("Uang modal tidak boleh minus")
	}
	if s, err := OpenShiftOf(ctx, tx, userID); err != nil {
		return nil, err
	} else if s != nil {
		if s.StationID == stationID {
			return s, nil
		}
		return nil, Conflict("shift_other_station", "Anda masih punya shift terbuka di %s. Tutup dulu di sana.", s.StationName)
	}
	var other, station string
	err := tx.QueryRowContext(ctx, `SELECT u.full_name, st.name FROM shifts s JOIN users u ON u.id = s.user_id
		JOIN stations st ON st.id = s.station_id WHERE s.station_id = ? AND s.status <> 'closed'`, stationID).Scan(&other, &station)
	if err == nil {
		return nil, Conflict("station_busy", "%s sedang dipakai %s.", station, other)
	} else if !isNoRows(err) {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO shifts (station_id, user_id, opened_at, opening_cash) VALUES (?, ?, ?, ?)`,
		stationID, userID, nowStr(), openingCash); err != nil {
		return nil, err
	}
	return OpenShiftOf(ctx, tx, userID)
}

// ShiftSummary adalah rekap shift (05 §6).
type ShiftSummary struct {
	ShiftID         int64  `json:"shift_id"`
	Station         string `json:"station"`
	Cashier         string `json:"cashier"`
	OpenedAt        string `json:"opened_at"`
	ClosedAt        string `json:"closed_at"`
	OpeningCash     int64  `json:"opening_cash"`
	CashSales       int64  `json:"cash_sales"`
	CashDebtPayment int64  `json:"cash_debt_payment"`
	CashRefunds     int64  `json:"cash_refunds"` // nilai positif (keluar)
	Donation        int64  `json:"donation"`     // donasi bersih shift ini (sisihkan dari laci), sudah termasuk di ExpectedCash
	CashIn          int64  `json:"cash_in"`      // kas masuk lain ke laci (buku kas, SA 17)
	CashOut         int64  `json:"cash_out"`     // kas keluar dari laci (buku kas, SA 17), nilai positif
	ExpectedCash    int64  `json:"expected_cash"`
	CountedCash     int64  `json:"counted_cash"`
	CashDiff        int64  `json:"cash_diff"`
	Qris            int64  `json:"qris"`
	Transfer        int64  `json:"transfer"`
	NewDebt         int64  `json:"new_debt"`
	DebtPayments    int64  `json:"debt_payments"` // semua cara bayar
	SalesCount      int64  `json:"sales_count"`
	SalesTotal      int64  `json:"sales_total"`
	VoidCount       int64  `json:"void_count"`
	ReturnCount     int64  `json:"return_count"`
	Forced          bool   `json:"forced"`
	ClosedBy        string `json:"closed_by,omitempty"`
	Note            string `json:"note,omitempty"`
	// Hitungan pertama (hitung buta) dan waktunya; CountedCash = hitungan akhir.
	FirstCountedCash *int64 `json:"first_counted_cash,omitempty"`
	CountedAt        string `json:"counted_at,omitempty"`
}

// computeSummary menghitung rekap dari cash_entries dan dokumen shift.
func computeSummary(ctx context.Context, q Q, shiftID int64) (*ShiftSummary, error) {
	s := &ShiftSummary{ShiftID: shiftID}
	var closed sql.NullString
	if err := q.QueryRowContext(ctx, `SELECT st.name, u.full_name, s.opened_at, s.closed_at, s.opening_cash FROM shifts s
		JOIN stations st ON st.id = s.station_id JOIN users u ON u.id = s.user_id WHERE s.id = ?`, shiftID).
		Scan(&s.Station, &s.Cashier, &s.OpenedAt, &closed, &s.OpeningCash); err != nil {
		if isNoRows(err) {
			return nil, NotFound("Shift tidak ditemukan")
		}
		return nil, err
	}
	s.ClosedAt = closed.String
	rows, err := q.QueryContext(ctx, `SELECT kind, method, SUM(amount) FROM cash_entries WHERE shift_id = ? GROUP BY kind, method`, shiftID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var kind, method string
		var amt int64
		if err := rows.Scan(&kind, &method, &amt); err != nil {
			rows.Close()
			return nil, err
		}
		switch method {
		case "cash":
			switch {
			case kind == "debt_payment":
				s.CashDebtPayment += amt
			case amt < 0:
				s.CashRefunds += -amt
			default:
				s.CashSales += amt
			}
		case "qris":
			s.Qris += amt
		case "transfer":
			s.Transfer += amt
		}
		if kind == "debt_payment" {
			s.DebtPayments += amt
		}
	}
	rows.Close()
	// Pengembalian tunai dan penjualan tunai perlu dipisah per tanda, bukan per grup.
	if err := q.QueryRowContext(ctx, `SELECT COALESCE(SUM(CASE WHEN amount > 0 AND kind NOT IN ('debt_payment','donation','cash_in','cash_out') THEN amount END),0),
		COALESCE(SUM(CASE WHEN amount < 0 AND kind NOT IN ('donation_void','cash_in','cash_out') THEN -amount END),0),
		COALESCE(SUM(CASE WHEN kind IN ('donation','donation_void') THEN amount END),0),
		COALESCE(SUM(CASE WHEN kind = 'cash_in' THEN amount END),0),
		COALESCE(-SUM(CASE WHEN kind = 'cash_out' THEN amount END),0) FROM cash_entries WHERE shift_id = ? AND method = 'cash'`, shiftID).
		Scan(&s.CashSales, &s.CashRefunds, &s.Donation, &s.CashIn, &s.CashOut); err != nil {
		return nil, err
	}
	s.ExpectedCash = s.OpeningCash + s.CashSales + s.CashDebtPayment + s.Donation - s.CashRefunds + s.CashIn - s.CashOut
	_ = q.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(total),0) FROM sales WHERE shift_id = ? AND status = 'completed'`, shiftID).Scan(&s.SalesCount, &s.SalesTotal)
	_ = q.QueryRowContext(ctx, `SELECT COUNT(*) FROM sales WHERE voided_shift_id = ?`, shiftID).Scan(&s.VoidCount)
	_ = q.QueryRowContext(ctx, `SELECT COUNT(*) FROM customer_returns WHERE shift_id = ?`, shiftID).Scan(&s.ReturnCount)
	_ = q.QueryRowContext(ctx, `SELECT COALESCE(SUM(d.original),0) FROM customer_debts d JOIN sales x ON x.id = d.sale_id WHERE x.shift_id = ? AND x.status = 'completed'`, shiftID).Scan(&s.NewDebt)
	return s, nil
}

func shiftState(ctx context.Context, tx *sql.Tx, shiftID int64) (status string, first sql.NullInt64, countedAt sql.NullString, err error) {
	err = tx.QueryRowContext(ctx, `SELECT status, first_counted_cash, counted_at FROM shifts WHERE id = ?`, shiftID).Scan(&status, &first, &countedAt)
	if isNoRows(err) {
		err = NotFound("Shift tidak ditemukan")
	}
	return
}

func withCounts(s *ShiftSummary, counted int64, first sql.NullInt64, countedAt sql.NullString) {
	s.CountedCash = counted
	s.CashDiff = counted - s.ExpectedCash
	if first.Valid {
		v := first.Int64
		s.FirstCountedCash = &v
	}
	s.CountedAt = countedAt.String
}

// CountShift menyimpan hitungan pertama (hitung buta) lalu baru mengembalikan
// angka seharusnya. Shift menjadi 'closing': transaksi ditolak sampai ditutup
// atau dilanjutkan (05 §6). Hanya sekali per shift.
func CountShift(ctx context.Context, tx *sql.Tx, shiftID, counted, userID, stationID int64) (*ShiftSummary, error) {
	if counted < 0 {
		return nil, Bad("Hasil hitung tidak boleh minus")
	}
	status, first, _, err := shiftState(ctx, tx, shiftID)
	if err != nil {
		return nil, err
	}
	if status != "open" || first.Valid {
		return nil, Conflict("already_counted", "Hitungan pertama shift ini sudah diisi")
	}
	now := nowStr()
	if _, err := tx.ExecContext(ctx, `UPDATE shifts SET first_counted_cash = ?, counted_at = ?, status = 'closing' WHERE id = ?`, counted, now, shiftID); err != nil {
		return nil, err
	}
	s, err := computeSummary(ctx, tx, shiftID)
	if err != nil {
		return nil, err
	}
	withCounts(s, counted, sql.NullInt64{Int64: counted, Valid: true}, sql.NullString{String: now, Valid: true})
	if err := Audit(ctx, tx, userID, stationID, "shift.count", "shifts", shiftID, map[string]any{"counted": counted, "expected": s.ExpectedCash}); err != nil {
		return nil, err
	}
	return s, nil
}

// ClosingSummary adalah rekap shift yang sedang 'closing' (untuk layar rekap kasir).
func ClosingSummary(ctx context.Context, tx *sql.Tx, shiftID int64) (*ShiftSummary, error) {
	_, first, at, err := shiftState(ctx, tx, shiftID)
	if err != nil {
		return nil, err
	}
	s, err := computeSummary(ctx, tx, shiftID)
	if err != nil {
		return nil, err
	}
	withCounts(s, first.Int64, first, at)
	return s, nil
}

// ResumeShift membatalkan penutupan: shift 'closing' kembali 'open'. Hitungan pertama tetap tersimpan.
func ResumeShift(ctx context.Context, tx *sql.Tx, shiftID, userID, stationID int64) error {
	status, _, _, err := shiftState(ctx, tx, shiftID)
	if err != nil {
		return err
	}
	if status != "closing" {
		return Conflict("not_closing", "Shift tidak sedang ditutup")
	}
	if _, err := tx.ExecContext(ctx, `UPDATE shifts SET status = 'open' WHERE id = ?`, shiftID); err != nil {
		return err
	}
	return Audit(ctx, tx, userID, stationID, "shift.resume", "shifts", shiftID, nil)
}

// CloseShift menyimpan hitungan akhir dan menutup shift. Kasir harus sudah
// mengisi hitungan pertama (CountShift); tutup paksa admin boleh langsung.
func CloseShift(ctx context.Context, tx *sql.Tx, shiftID, counted, closedBy int64, forced bool, note string) (*ShiftSummary, error) {
	if counted < 0 {
		return nil, Bad("Hasil hitung tidak boleh minus")
	}
	status, first, countedAt, err := shiftState(ctx, tx, shiftID)
	if err != nil {
		return nil, err
	}
	if status == "closed" {
		return nil, Conflict("shift_closed", "Shift ini sudah ditutup")
	}
	if !first.Valid {
		if !forced {
			return nil, Conflict("count_first", "Hitung uang di laci dulu")
		}
		first = sql.NullInt64{Int64: counted, Valid: true}
		countedAt = sql.NullString{String: nowStr(), Valid: true}
	}
	now := nowStr()
	if _, err := tx.ExecContext(ctx, `UPDATE shifts SET first_counted_cash = ?, counted_at = ?, counted_cash = ?, closed_at = ?, closed_by = ? WHERE id = ?`,
		first.Int64, countedAt.String, counted, now, closedBy, shiftID); err != nil {
		return nil, err
	}
	s, err := computeSummary(ctx, tx, shiftID)
	if err != nil {
		return nil, err
	}
	withCounts(s, counted, first, countedAt)
	s.Forced = forced
	s.Note = note
	if forced {
		_ = tx.QueryRowContext(ctx, `SELECT full_name FROM users WHERE id = ?`, closedBy).Scan(&s.ClosedBy)
	}
	js, _ := json.Marshal(s)
	if _, err := tx.ExecContext(ctx, `UPDATE shifts SET expected_cash = ?, cash_diff = ?, summary = ?, status = 'closed' WHERE id = ?`,
		s.ExpectedCash, s.CashDiff, string(js), shiftID); err != nil {
		return nil, err
	}
	action := "shift.close"
	if forced {
		action = "shift.force_close"
	}
	if err := Audit(ctx, tx, closedBy, 0, action, "shifts", shiftID, map[string]any{"first_counted": first.Int64, "counted": counted, "expected": s.ExpectedCash, "note": note}); err != nil {
		return nil, err
	}
	return s, nil
}

// LiveSummary menghitung rekap shift yang masih terbuka (untuk admin, bukan kasir).
func LiveSummary(ctx context.Context, q Q, shiftID int64) (*ShiftSummary, error) {
	var js sql.NullString
	if err := q.QueryRowContext(ctx, `SELECT summary FROM shifts WHERE id = ?`, shiftID).Scan(&js); err != nil {
		if isNoRows(err) {
			return nil, NotFound("Shift tidak ditemukan")
		}
		return nil, err
	}
	if js.Valid && js.String != "" {
		var s ShiftSummary
		if err := json.Unmarshal([]byte(js.String), &s); err == nil {
			return &s, nil
		}
	}
	return computeSummary(ctx, q, shiftID)
}

// LastClosedShift mengembalikan id shift terakhir yang ditutup pengguna (0 jika tidak ada).
func LastClosedShift(ctx context.Context, q Q, userID int64) (int64, error) {
	var id int64
	err := q.QueryRowContext(ctx, `SELECT id FROM shifts WHERE user_id = ? AND status = 'closed' ORDER BY closed_at DESC, id DESC LIMIT 1`, userID).Scan(&id)
	if isNoRows(err) {
		return 0, nil
	}
	return id, err
}
