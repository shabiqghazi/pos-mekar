package domain

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
)

// Payment adalah cara bayar penjualan dari kasir.
type Payment struct {
	Method       string `json:"method"` // cash, qris, transfer, debt
	CashReceived int64  `json:"cash_received"`
	DebtCustomer string `json:"debt_customer"`
	DebtPhone    string `json:"debt_phone"`
	Donation     bool   `json:"donation"` // tunai: kelebihan bayar ke atas Rp100 dicatat sebagai donasi (SA 14)
}

// SaleInput adalah permintaan simpan penjualan.
type SaleInput struct {
	ClientRef     string     `json:"client_ref"`
	MemberID      *int64     `json:"member_id"`
	Lines         []CartLine `json:"lines"`
	Payment       Payment    `json:"payment"`
	ExpectedTotal *int64     `json:"expected_total"`
	UserID        int64      `json:"-"`
	StationID     int64      `json:"-"`
	StationCode   string     `json:"-"`
}

// SaleResult adalah hasil simpan penjualan.
type SaleResult struct {
	SaleID       int64
	PriceChanged bool
	Existing     bool
}

type saleHeader struct {
	stationID, shiftID, userID int64
	stationCode                string
	memberID                   *int64
	method                     string
	cashReceived               *int64
	change                     int64
	debtCustomer               string
	sourceReturnID             int64
	clientRef                  string
	cashRounding               int64
}

// insertSale menyimpan sales + sale_items + stok keluar. Pembayaran diurus pemanggil.
func insertSale(ctx context.Context, tx *sql.Tx, h saleHeader, pc *PricedCart) (int64, string, error) {
	number, err := docNumber(ctx, tx, "sale", h.stationCode, "", 4)
	if err != nil {
		return 0, "", err
	}
	var memberName any
	if h.memberID != nil {
		var n string
		if err := tx.QueryRowContext(ctx, `SELECT name FROM members WHERE id = ?`, *h.memberID).Scan(&n); err == nil {
			memberName = n
		}
	}
	var memberID any
	if h.memberID != nil {
		memberID = *h.memberID
	}
	var cash any
	if h.cashReceived != nil {
		cash = *h.cashReceived
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO sales (number, station_id, shift_id, user_id, member_id, member_name, gross_total,
		promo_discount, member_discount, total, payment_method, cash_received, change_amount, debt_customer, source_return_id, client_ref, created_at,
		vat_amount, vat_rate_bp, cash_rounding)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		number, h.stationID, h.shiftID, h.userID, memberID, memberName, pc.GrossTotal, pc.PromoDiscount, pc.MemberDiscount, pc.Total,
		h.method, cash, h.change, nullStr(h.debtCustomer), nullID(h.sourceReturnID), nullStr(h.clientRef), nowStr(),
		pc.VatAmount, pc.VatRateBP, h.cashRounding)
	if err != nil {
		return 0, "", err
	}
	saleID, _ := res.LastInsertId()
	for _, l := range pc.Lines {
		note, _ := json.Marshal(map[string]any{"rule": l.Rule, "promo_id": l.PromoID, "badges": l.Badges, "free_qty": l.FreeQty, "bundle_qty": l.BundleQty, "bundle_disc": l.BundleDiscount})
		var bundleID, bundleSets any
		if l.BundleID != nil {
			bundleID, bundleSets = *l.BundleID, l.BundleSets
		}
		openPrice := 0
		var pricePer any
		if l.OpenPrice {
			openPrice = 1
			pricePer = l.PricePer
			note, _ = json.Marshal(map[string]any{"rule": l.Rule, "input": l.OpenInput, "badges": l.Badges})
		}
		kind := l.Kind
		if kind == "" {
			kind = KindGoods
		}
		r, err := tx.ExecContext(ctx, `INSERT INTO sale_items (sale_id, line_no, item_type, product_id, unit_id, name, unit_name, factor, qty, base_qty,
			unit_price, open_price, price_per, gross, promo_discount, member_discount, net, bundle_id, bundle_sets, pricing_note, product_kind, vat_rate_bp, vat_amount)
			VALUES (?, ?, 'product', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			saleID, l.LineNo, l.ProductID, l.UnitID, l.Name, l.UnitName, l.Factor, l.Qty, l.BaseQty, l.UnitPrice, openPrice, pricePer,
			l.Gross, l.PromoDiscount, l.MemberDiscount, l.Net, bundleID, bundleSets, string(note), kind, l.VatRateBP, l.VatAmount)
		if err != nil {
			return 0, "", err
		}
		itemID, _ := r.LastInsertId()
		switch {
		case kind == KindRecipe:
			// Racikan: bahan "per sajian" keluar FIFO, satu movement per bahan (SA 08 §2.2).
			ings, err := recipeServings(ctx, tx, l.ProductID)
			if err != nil {
				return 0, "", err
			}
			var costC int64
			for _, g := range ings {
				_, c, err := StockOut(ctx, tx, StockOutParams{ProductID: g.productID, BaseQty: l.BaseQty * g.basePer, Type: "sale",
					RefTable: "sale_items", RefID: itemID, UserID: h.userID})
				if err != nil {
					return 0, "", err
				}
				costC += c
			}
			if _, err := tx.ExecContext(ctx, `UPDATE sale_items SET cogs = ? WHERE id = ?`, centsToRp(costC), itemID); err != nil {
				return 0, "", err
			}
		case kind == KindCoin:
			// Koin: tanpa movement stok, HPP 0 (SA 08 §3.2).
		case l.TrackStock:
			_, costC, err := StockOut(ctx, tx, StockOutParams{ProductID: l.ProductID, BaseQty: l.BaseQty, Type: "sale",
				RefTable: "sale_items", RefID: itemID, UserID: h.userID})
			if err != nil {
				return 0, "", err
			}
			if _, err := tx.ExecContext(ctx, `UPDATE sale_items SET cogs = ? WHERE id = ?`, centsToRp(costC), itemID); err != nil {
				return 0, "", err
			}
		}
	}
	return saleID, number, nil
}

func cashEntry(ctx context.Context, tx *sql.Tx, shiftID int64, kind, method string, amount int64, refTable string, refID int64) error {
	if amount == 0 {
		return nil
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO cash_entries (shift_id, kind, method, amount, ref_table, ref_id, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		shiftID, kind, method, amount, refTable, refID, nowStr())
	return err
}

// CreateSale menyimpan penjualan dari kasir (05 §2).
func CreateSale(ctx context.Context, tx *sql.Tx, in SaleInput) (*SaleResult, error) {
	if in.ClientRef != "" {
		var id int64
		err := tx.QueryRowContext(ctx, `SELECT id FROM sales WHERE client_ref = ?`, in.ClientRef).Scan(&id)
		if err == nil {
			return &SaleResult{SaleID: id, Existing: true}, nil
		} else if !isNoRows(err) {
			return nil, err
		}
	}
	shift, err := RequireShift(ctx, tx, in.UserID, in.StationID)
	if err != nil {
		return nil, err
	}
	if len(in.Lines) == 0 {
		return nil, Bad("Keranjang masih kosong")
	}
	pc, err := PriceCart(ctx, tx, in.Lines, in.MemberID)
	if err != nil {
		return nil, err
	}
	changed := in.ExpectedTotal != nil && *in.ExpectedTotal != pc.Total

	h := saleHeader{stationID: in.StationID, shiftID: shift.ID, userID: in.UserID, stationCode: in.StationCode,
		memberID: in.MemberID, method: in.Payment.Method, clientRef: in.ClientRef}
	if h.memberID != nil && *h.memberID == 0 {
		h.memberID = nil
	}
	p := in.Payment
	var donation int64
	switch p.Method {
	case "cash":
		if p.Donation {
			donation = DonationFor(pc.CashTotal)
		}
		due := pc.CashTotal + donation // total + pembulatan tunai + donasi
		if p.CashReceived < due {
			if changed {
				return nil, &Error{Status: 409, Code: "price_changed", Msg: "Harga berubah. Total baru " + Rupiah(due) + ". Uang diterima kurang."}
			}
			return nil, Bad("Uang kurang %s", Rupiah(due-p.CashReceived))
		}
		v := p.CashReceived
		h.cashReceived = &v
		h.change = p.CashReceived - due
		h.cashRounding = pc.CashRounding
	case "qris", "transfer":
	case "debt":
		p.DebtCustomer = strings.TrimSpace(p.DebtCustomer)
		if p.DebtCustomer == "" {
			return nil, &Error{Status: 400, Msg: "Nama pembeli wajib diisi untuk utang", Fields: map[string]string{"debt_customer": "Wajib diisi"}}
		}
		h.debtCustomer = p.DebtCustomer
	default:
		return nil, Bad("Cara bayar tidak dikenal")
	}

	saleID, _, err := insertSale(ctx, tx, h, pc)
	if err != nil {
		return nil, err
	}
	paid := pc.Total
	if p.Method == "cash" {
		paid = pc.CashTotal
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO sale_payments (sale_id, method, amount) VALUES (?, ?, ?)`, saleID, p.Method, paid); err != nil {
		return nil, err
	}
	if p.Method == "debt" {
		if _, err := tx.ExecContext(ctx, `INSERT INTO customer_debts (sale_id, customer_name, phone, member_id, amount, original, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?)`, saleID, p.DebtCustomer, nullStr(NormalizePhone(p.DebtPhone)), h.memberID, pc.Total, pc.Total, nowStr()); err != nil {
			return nil, err
		}
	} else if err := cashEntry(ctx, tx, shift.ID, "sale", p.Method, paid, "sales", saleID); err != nil {
		return nil, err
	}
	if err := recordDonation(ctx, tx, shift.ID, in.StationID, in.UserID, donation, "sales", saleID); err != nil {
		return nil, err
	}
	return &SaleResult{SaleID: saleID, PriceChanged: changed}, nil
}

type saleMov struct{ id, productID, qty int64 }

// saleMovements mencari semua movement stok penjualan untuk satu baris
// (barang biasa: satu; racikan: satu per bahan per sajian).
func saleMovements(ctx context.Context, tx *sql.Tx, saleItemID int64) ([]saleMov, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id, product_id, -qty_change FROM stock_movements
		WHERE type = 'sale' AND ref_table = 'sale_items' AND ref_id = ? ORDER BY id`, saleItemID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []saleMov
	for rows.Next() {
		var m saleMov
		if err := rows.Scan(&m.id, &m.productID, &m.qty); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// reverseSaleItem membalik stok sebagian/seluruh baris penjualan secara sebanding per movement:
// base_balik = movement.qty × back / itemBase. damageReason tidak kosong = barang langsung
// dikeluarkan lagi sebagai rusak. Mengembalikan HPP yang dibalik (sen).
func reverseSaleItem(ctx context.Context, tx *sql.Tx, saleItemID, itemBase, back int64, typ, refTable string, refID, userID int64, damageReason string) (int64, error) {
	movs, err := saleMovements(ctx, tx, saleItemID)
	if err != nil {
		return 0, err
	}
	var total int64
	for _, m := range movs {
		b := m.qty
		if back != itemBase && itemBase > 0 {
			b = m.qty * back / itemBase
		}
		if b <= 0 {
			continue
		}
		c, err := StockReverse(ctx, tx, StockReverseParams{OrigMovementID: m.id, BaseQty: b, Type: typ, RefTable: refTable, RefID: refID, UserID: userID})
		if err != nil {
			return 0, err
		}
		total += c
		if damageReason != "" {
			if _, _, err := StockOut(ctx, tx, StockOutParams{ProductID: m.productID, BaseQty: b, Type: "damage",
				RefTable: refTable, RefID: refID, Reason: damageReason, UserID: userID}); err != nil {
				return 0, err
			}
		}
	}
	return total, nil
}

// VoidResult adalah hasil pembatalan.
type VoidResult struct {
	CashOut int64  `json:"cash_out"`
	Method  string `json:"method"`
	Effect  string `json:"effect"`
}

// VoidSale membatalkan transaksi (05 §4).
func VoidSale(ctx context.Context, tx *sql.Tx, saleID int64, reason string, userID, stationID int64) (*VoidResult, error) {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return nil, &Error{Status: 400, Msg: "Alasan pembatalan wajib diisi", Fields: map[string]string{"reason": "Wajib diisi"}}
	}
	shift, err := RequireShift(ctx, tx, userID, stationID)
	if err != nil {
		return nil, err
	}
	var status, method, number string
	var total, rounding int64
	if err := tx.QueryRowContext(ctx, `SELECT status, payment_method, total, number, cash_rounding FROM sales WHERE id = ?`, saleID).Scan(&status, &method, &total, &number, &rounding); err != nil {
		if isNoRows(err) {
			return nil, NotFound("Transaksi tidak ditemukan")
		}
		return nil, err
	}
	if status == "void" {
		return nil, Conflict("already_void", "Transaksi %s sudah dibatalkan", number)
	}
	if method == "exchange" {
		return nil, Conflict("exchange", "Transaksi hasil tukar barang tidak bisa dibatalkan. Gunakan retur.")
	}
	var nret int
	_ = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM customer_returns WHERE sale_id = ?`, saleID).Scan(&nret)
	if nret > 0 {
		return nil, Conflict("has_return", "Transaksi %s sudah ada retur, tidak bisa dibatalkan.", number)
	}

	// Balik stok semua baris.
	rows, err := tx.QueryContext(ctx, `SELECT id, base_qty FROM sale_items WHERE sale_id = ?`, saleID)
	if err != nil {
		return nil, err
	}
	type it struct{ id, base int64 }
	var items []it
	for rows.Next() {
		var x it
		if err := rows.Scan(&x.id, &x.base); err != nil {
			rows.Close()
			return nil, err
		}
		items = append(items, x)
	}
	rows.Close()
	for _, x := range items {
		if _, err := reverseSaleItem(ctx, tx, x.id, x.base, x.base, "sale_void", "sale_items", x.id, userID, ""); err != nil {
			return nil, err
		}
	}

	res := &VoidResult{Method: method}
	var voidRounding int64
	switch method {
	case "cash":
		don, derr := voidDonation(ctx, tx, "sales", saleID, shift.ID)
		if derr != nil {
			return nil, derr
		}
		res.CashOut = total + rounding + don // persis yang dibayar, termasuk donasi
		res.Effect = "Kembalikan uang tunai " + Rupiah(total+rounding+don) + " ke pembeli"
		err = cashEntry(ctx, tx, shift.ID, "void_refund", "cash", -(total + rounding), "sales", saleID)
	case "qris", "transfer":
		res.Effect = "Uang " + MethodLabel(method) + " " + Rupiah(total) + " dikembalikan di luar aplikasi"
		err = cashEntry(ctx, tx, shift.ID, "void_refund", method, -total, "sales", saleID)
	case "debt":
		var debtID, amount int64
		var dstatus, name string
		var payID sql.NullInt64
		if err := tx.QueryRowContext(ctx, `SELECT id, amount, status, customer_name, payment_id FROM customer_debts WHERE sale_id = ?`, saleID).Scan(&debtID, &amount, &dstatus, &name, &payID); err != nil {
			return nil, err
		}
		if dstatus == "paid" { // sudah lunas: kembalikan persis yang dibayar (SA 13 A.7)
			var refund int64
			var pMethod string
			refund, voidRounding, pMethod, err = PaidDebtRefund(ctx, tx, saleID, amount, payID)
			if err != nil {
				return nil, err
			}
			var donBack int64
			if pMethod == "cash" && payID.Valid {
				var remaining int64
				_ = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM customer_debts d JOIN sales x ON x.id = d.sale_id WHERE d.payment_id = ? AND x.status = 'completed' AND x.id <> ?`, payID.Int64, saleID).Scan(&remaining)
				if remaining == 0 { // pembatalan terakhir pada pelunasan itu: donasinya ikut kembali
					if donBack, err = voidDonation(ctx, tx, "debt_payments", payID.Int64, shift.ID); err != nil {
						return nil, err
					}
				}
			}
			if pMethod == "cash" {
				res.CashOut = refund + donBack
				res.Effect = "Utang sudah lunas. Kembalikan uang tunai " + Rupiah(refund+donBack) + " ke " + name
			} else {
				res.Effect = "Utang sudah lunas lewat " + MethodLabel(pMethod) + ". Uang " + Rupiah(refund) + " dikembalikan di luar aplikasi ke " + name
			}
			err = cashEntry(ctx, tx, shift.ID, "void_refund", pMethod, -refund, "sales", saleID)
		} else {
			res.Effect = "Utang " + name + " " + Rupiah(amount) + " dihapus"
			_, err = tx.ExecContext(ctx, `UPDATE customer_debts SET status = 'void' WHERE id = ?`, debtID)
		}
	}
	if err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE sales SET status = 'void', void_reason = ?, voided_by = ?, voided_shift_id = ?, voided_at = ?, void_cash_rounding = ? WHERE id = ?`,
		reason, userID, shift.ID, nowStr(), voidRounding, saleID); err != nil {
		return nil, err
	}
	if err := Audit(ctx, tx, userID, stationID, "sale.void", "sales", saleID, map[string]any{"number": number, "reason": reason, "total": total, "method": method}); err != nil {
		return nil, err
	}
	return res, nil
}

// PaidDebtRefund menghitung uang kembali saat membatalkan transaksi utang yang sudah lunas (SA 13 A.7):
// persis yang dibayar, termasuk pembulatan pelunasan tunai, tidak lebih dari sisa uang pelunasan itu.
// Mengembalikan refund, selisih pembulatan (untuk sales.void_cash_rounding), dan cara bayar pelunasan.
func PaidDebtRefund(ctx context.Context, q Q, saleID, amount int64, payID sql.NullInt64) (refund, rounding int64, method string, err error) {
	method = "cash"
	refund = amount
	if !payID.Valid {
		return
	}
	var pTotal, pRound int64
	if err = q.QueryRowContext(ctx, `SELECT total, cash_rounding, method FROM debt_payments WHERE id = ?`, payID.Int64).Scan(&pTotal, &pRound, &method); err != nil {
		return
	}
	if method != "cash" {
		return
	}
	var others int64
	_ = q.QueryRowContext(ctx, `SELECT COALESCE(-SUM(ce.amount), 0) FROM cash_entries ce JOIN customer_debts d ON d.sale_id = ce.ref_id
		WHERE ce.kind = 'void_refund' AND ce.ref_table = 'sales' AND d.payment_id = ? AND ce.ref_id <> ?`, payID.Int64, saleID).Scan(&others)
	refund = amount + RoundUpBy(amount, CashRoundUnit(ctx, q))
	if sisa := pTotal + pRound - others; sisa < refund {
		refund = sisa
	}
	rounding = refund - amount
	return
}
