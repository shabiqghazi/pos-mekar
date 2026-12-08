package domain

import (
	"context"
	"database/sql"
)

// DonationUnit: donasi = kelebihan bayar tunai bila dibulatkan ke atas ke Rp100 (SA 14 §3).
const DonationUnit = 100

// DonationFor menghitung nilai donasi untuk total tertentu (0 bila total kelipatan Rp100).
func DonationFor(total int64) int64 { return RoundUpBy(total, DonationUnit) }

// recordDonation mencatat donasi aktif + uang masuk laci (kind 'donation').
func recordDonation(ctx context.Context, tx *sql.Tx, shiftID, stationID, userID, amount int64, refTable string, refID int64) error {
	if amount <= 0 {
		return nil
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO donations (shift_id, station_id, user_id, amount, ref_table, ref_id, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		shiftID, stationID, userID, amount, refTable, refID, nowStr())
	if err != nil {
		return err
	}
	id, _ := res.LastInsertId()
	return cashEntry(ctx, tx, shiftID, "donation", "cash", amount, "donations", id)
}

// voidDonation membatalkan donasi aktif untuk transaksi, mengeluarkan uangnya dari laci di shift pembatal.
// Mengembalikan nilai donasi yang dibatalkan (0 bila tidak ada).
func voidDonation(ctx context.Context, tx *sql.Tx, refTable string, refID, shiftID int64) (int64, error) {
	var id, amount int64
	err := tx.QueryRowContext(ctx, `SELECT id, amount FROM donations WHERE ref_table = ? AND ref_id = ? AND status = 'active'`, refTable, refID).Scan(&id, &amount)
	if isNoRows(err) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE donations SET status = 'void', voided_at = ?, void_shift_id = ? WHERE id = ?`, nowStr(), shiftID, id); err != nil {
		return 0, err
	}
	return amount, cashEntry(ctx, tx, shiftID, "donation_void", "cash", -amount, "donations", id)
}

// SaleDonation mengembalikan donasi aktif sebuah penjualan (0 bila tidak ada).
func SaleDonation(ctx context.Context, q Q, refTable string, refID int64) int64 {
	var a int64
	_ = q.QueryRowContext(ctx, `SELECT amount FROM donations WHERE ref_table = ? AND ref_id = ? AND status = 'active'`, refTable, refID).Scan(&a)
	return a
}
