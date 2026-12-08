package domain

import (
	"context"
	"database/sql"
	"strings"
)

// DebtSettleInput adalah pelunasan utang pembeli di kasir.
type DebtSettleInput struct {
	DebtIDs      []int64 `json:"debt_ids"`
	Method       string  `json:"method"`
	CashReceived int64   `json:"cash_received"`
	Donation     bool    `json:"donation"`
	UserID       int64   `json:"-"`
	StationID    int64   `json:"-"`
	StationCode  string  `json:"-"`
}

// DebtSettleResult adalah hasil pelunasan.
type DebtSettleResult struct {
	PaymentID int64  `json:"payment_id"`
	Number    string `json:"number"`
	Total     int64  `json:"total"`
	Change    int64  `json:"change"`
	Rounding  int64  `json:"cash_rounding"`
	CashTotal int64  `json:"cash_total"`
}

// DebtorKey adalah kunci pengelompokan pengutang: nama (huruf kecil) + HP.
func DebtorKey(name, phone string) string {
	return strings.ToLower(strings.TrimSpace(name)) + "|" + phone
}

// SettleDebts melunasi ≥1 utang milik satu pengutang, masing-masing penuh (05 §9).
func SettleDebts(ctx context.Context, tx *sql.Tx, in DebtSettleInput) (*DebtSettleResult, error) {
	if len(in.DebtIDs) == 0 {
		return nil, Bad("Pilih utang yang dilunasi")
	}
	if in.Method != "cash" && in.Method != "qris" && in.Method != "transfer" {
		return nil, Bad("Pelunasan dibayar tunai, QRIS, atau transfer")
	}
	shift, err := RequireShift(ctx, tx, in.UserID, in.StationID)
	if err != nil {
		return nil, err
	}
	var total int64
	key, name := "", ""
	for _, id := range in.DebtIDs {
		var n, status string
		var phone sql.NullString
		var amount int64
		if err := tx.QueryRowContext(ctx, `SELECT customer_name, phone, amount, status FROM customer_debts WHERE id = ?`, id).Scan(&n, &phone, &amount, &status); err != nil {
			if isNoRows(err) {
				return nil, NotFound("Utang tidak ditemukan")
			}
			return nil, err
		}
		if status != "open" {
			return nil, Conflict("debt_closed", "Ada utang yang sudah lunas atau dibatalkan. Muat ulang daftar.")
		}
		k := DebtorKey(n, phone.String)
		if key == "" {
			key, name = k, n
		} else if k != key {
			return nil, Bad("Pelunasan hanya untuk satu pengutang sekaligus")
		}
		total += amount
	}
	var cash any
	var change, rounding int64
	due := total
	var donation int64
	if in.Method == "cash" {
		rounding = RoundUpBy(total, CashRoundUnit(ctx, tx))
		if in.Donation {
			donation = DonationFor(total + rounding)
		}
		due = total + rounding + donation
		if in.CashReceived < due {
			return nil, Bad("Uang kurang %s", Rupiah(due-in.CashReceived))
		}
		cash = in.CashReceived
		change = in.CashReceived - due
	}
	number, err := docNumber(ctx, tx, "debtpay", in.StationCode, "LN", 3)
	if err != nil {
		return nil, err
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO debt_payments (number, shift_id, station_id, user_id, customer_name, total, method, cash_received, change_amount, created_at, cash_rounding)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, number, shift.ID, in.StationID, in.UserID, name, total, in.Method, cash, change, nowStr(), rounding)
	if err != nil {
		return nil, err
	}
	payID, _ := res.LastInsertId()
	for _, id := range in.DebtIDs {
		if _, err := tx.ExecContext(ctx, `UPDATE customer_debts SET status = 'paid', payment_id = ? WHERE id = ?`, payID, id); err != nil {
			return nil, err
		}
	}
	if err := cashEntry(ctx, tx, shift.ID, "debt_payment", in.Method, total+rounding, "debt_payments", payID); err != nil {
		return nil, err
	}
	if err := recordDonation(ctx, tx, shift.ID, in.StationID, in.UserID, donation, "debt_payments", payID); err != nil {
		return nil, err
	}
	return &DebtSettleResult{PaymentID: payID, Number: number, Total: total, Change: change, Rounding: rounding, CashTotal: due}, nil
}
