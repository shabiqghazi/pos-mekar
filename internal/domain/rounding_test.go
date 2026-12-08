package domain

import (
	"database/sql"
	"testing"
)

// Pembulatan tunai ke atas Rp100 (SA 13 A, kasus uji P1–P7).

func (f *fx) sellCash(received int64, lines ...CartLine) (int64, error) {
	var id int64
	err := f.txErr(func(tx *sql.Tx) error {
		r, err := CreateSale(f.ctx, tx, SaleInput{Lines: lines, Payment: Payment{Method: "cash", CashReceived: received}, UserID: 1, StationID: 1, StationCode: "K1"})
		if r != nil {
			id = r.SaleID
		}
		return err
	})
	return id, err
}

func (f *fx) txErr(fn func(tx *sql.Tx) error) error {
	tx, err := f.db.BeginTx(f.ctx, nil)
	if err != nil {
		f.t.Fatal(err)
	}
	if err := fn(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

func TestP1CashRoundedUp(t *testing.T) {
	f := setup(t)
	f.exec(`UPDATE settings SET value = '100' WHERE key = 'cash_rounding_unit'`) // pembulatan nonaktif secara default
	_, u := f.product("Barang", 11433)
	f.openShift(0)
	if _, err := f.sellCash(11433, CartLine{UnitID: u, Qty: 1}); err == nil {
		t.Fatal("P1: uang 11.433 seharusnya kurang dari total bayar 11.500")
	}
	id, err := f.sellCash(20000, CartLine{UnitID: u, Qty: 1})
	if err != nil {
		t.Fatal(err)
	}
	if r := f.val(`SELECT cash_rounding FROM sales WHERE id = ?`, id); r != 67 {
		t.Fatalf("P1 pembulatan=%d total=%d", r, f.val(`SELECT total FROM sales WHERE id = ?`, id))
	}
	if c := f.val(`SELECT change_amount FROM sales WHERE id = ?`, id); c != 8500 {
		t.Fatalf("P1 kembali=%d", c)
	}
	if a := f.val(`SELECT amount FROM cash_entries WHERE ref_id = ? AND kind = 'sale'`, id); a != 11500 {
		t.Fatalf("P1 kas=%d", a)
	}
	if tot := f.val(`SELECT total FROM sales WHERE id = ?`, id); tot != 11433 {
		t.Fatalf("P1 total barang berubah: %d", tot)
	}
	// P4: batalkan, uang keluar persis yang dibayar.
	f.tx(func(tx *sql.Tx) error { _, err := VoidSale(f.ctx, tx, id, "salah", 1, 1); return err })
	if a := f.val(`SELECT SUM(amount) FROM cash_entries WHERE kind = 'void_refund'`); a != -11500 {
		t.Fatalf("P4 refund=%d", a)
	}
}

func TestP2P3NonCashAndExact(t *testing.T) {
	f := setup(t)
	f.exec(`UPDATE settings SET value = '100' WHERE key = 'cash_rounding_unit'`) // pembulatan nonaktif secara default
	_, u := f.product("Barang", 11433)
	_, u2 := f.product("Bulat", 11400)
	f.openShift(0)
	q := f.sell("qris", CartLine{UnitID: u, Qty: 1})
	if r := f.val(`SELECT cash_rounding FROM sales WHERE id = ?`, q); r != 0 {
		t.Fatalf("P2 pembulatan=%d", r)
	}
	if a := f.val(`SELECT amount FROM cash_entries WHERE ref_id = ? AND kind = 'sale'`, q); a != 11433 {
		t.Fatalf("P2 nominal=%d", a)
	}
	c := f.sell("cash", CartLine{UnitID: u2, Qty: 1})
	if r := f.val(`SELECT cash_rounding FROM sales WHERE id = ?`, c); r != 0 {
		t.Fatalf("P3 pembulatan=%d", r)
	}
}

func TestP5ReturnRefundRounded(t *testing.T) {
	f := setup(t)
	f.exec(`UPDATE settings SET value = '100' WHERE key = 'cash_rounding_unit'`) // pembulatan nonaktif secara default
	_, u := f.product("Barang", 11433)
	f.openShift(0)
	id, err := f.sellCash(20000, CartLine{UnitID: u, Qty: 1})
	if err != nil {
		t.Fatal(err)
	}
	f.tx(func(tx *sql.Tx) error {
		_, err := CreateReturn(f.ctx, tx, ReturnInput{SaleID: id, Reason: "salah", Settlement: "refund_cash", UserID: 1, StationID: 1, StationCode: "K1",
			Items: []ReturnItemInput{{SaleItemID: f.item(id), Qty: 1, Condition: "sellable"}}})
		return err
	})
	if a := f.val(`SELECT amount FROM cash_entries WHERE kind = 'return_refund'`); a != -11500 {
		t.Fatalf("P5 refund=%d", a)
	}
	if r := f.val(`SELECT cash_rounding FROM customer_returns`); r != 67 {
		t.Fatalf("P5 pembulatan retur=%d", r)
	}
	if net := f.val(`SELECT (SELECT SUM(cash_rounding) FROM sales) - (SELECT SUM(cash_rounding) FROM customer_returns)`); net != 0 {
		t.Fatalf("P5 pembulatan bersih=%d", net)
	}
}

func TestP6DebtSettleRounded(t *testing.T) {
	f := setup(t)
	f.exec(`UPDATE settings SET value = '100' WHERE key = 'cash_rounding_unit'`) // pembulatan nonaktif secara default
	_, a := f.product("A", 5250)
	_, b := f.product("B", 3100)
	f.openShift(0)
	f.sell("debt", CartLine{UnitID: a, Qty: 1})
	f.sell("debt", CartLine{UnitID: b, Qty: 1})
	ids := []int64{f.val(`SELECT MIN(id) FROM customer_debts`), f.val(`SELECT MAX(id) FROM customer_debts`)}
	var res *DebtSettleResult
	f.tx(func(tx *sql.Tx) error {
		var err error
		res, err = SettleDebts(f.ctx, tx, DebtSettleInput{DebtIDs: ids, Method: "cash", CashReceived: 10000, UserID: 1, StationID: 1, StationCode: "K1"})
		return err
	})
	if res.Total != 8350 || res.Rounding != 50 || res.CashTotal != 8400 || res.Change != 1600 {
		t.Fatalf("P6 %+v", res)
	}
	if a := f.val(`SELECT amount FROM cash_entries WHERE kind = 'debt_payment'`); a != 8400 {
		t.Fatalf("P6 kas=%d", a)
	}
}

func TestP7RoundingOff(t *testing.T) {
	f := setup(t)
	f.exec(`UPDATE settings SET value = '0' WHERE key = 'cash_rounding_unit'`)
	_, u := f.product("Barang", 11433)
	f.openShift(0)
	id, err := f.sellCash(11433, CartLine{UnitID: u, Qty: 1})
	if err != nil {
		t.Fatal(err)
	}
	if r := f.val(`SELECT cash_rounding FROM sales WHERE id = ?`, id); r != 0 {
		t.Fatalf("P7 pembulatan=%d", r)
	}
	if a := f.val(`SELECT amount FROM cash_entries WHERE ref_id = ? AND kind = 'sale'`, id); a != 11433 {
		t.Fatalf("P7 kas=%d", a)
	}
}

func TestB2NewDebtExcludesVoid(t *testing.T) {
	f := setup(t)
	f.exec(`UPDATE settings SET value = '100' WHERE key = 'cash_rounding_unit'`) // pembulatan nonaktif secara default
	_, u := f.product("A", 10000)
	f.openShift(0)
	f.sell("debt", CartLine{UnitID: u, Qty: 1})
	v := f.sell("debt", CartLine{UnitID: u, Qty: 1})
	f.tx(func(tx *sql.Tx) error { _, err := VoidSale(f.ctx, tx, v, "salah", 1, 1); return err })
	shiftID := f.val(`SELECT id FROM shifts WHERE status = 'open'`)
	var s *ShiftSummary
	f.tx(func(tx *sql.Tx) error {
		var err error
		s, err = CountShift(f.ctx, tx, shiftID, 0, 1, 1)
		return err
	})
	if s.NewDebt != 10000 {
		t.Fatalf("B2 utang baru=%d", s.NewDebt)
	}
}

func TestExchangeDiffRounded(t *testing.T) {
	f := setup(t)
	f.exec(`UPDATE settings SET value = '100' WHERE key = 'cash_rounding_unit'`) // pembulatan nonaktif secara default
	_, a := f.product("Lama", 10000)
	_, b := f.product("Baru", 12350) // selisih 2.350 -> dibayar tunai 2.400
	f.openShift(0)
	id, err := f.sellCash(10000, CartLine{UnitID: a, Qty: 1})
	if err != nil {
		t.Fatal(err)
	}
	f.tx(func(tx *sql.Tx) error {
		_, err := CreateReturn(f.ctx, tx, ReturnInput{SaleID: id, Reason: "tukar", Settlement: "exchange", UserID: 1, StationID: 1, StationCode: "K1",
			Items: []ReturnItemInput{{SaleItemID: f.item(id), Qty: 1, Condition: "sellable"}},
			Exchange: &ExchangeInput{Lines: []CartLine{{UnitID: b, Qty: 1}}, Payment: &struct {
				Method       string `json:"method"`
				CashReceived int64  `json:"cash_received"`
			}{Method: "cash", CashReceived: 5000}}})
		return err
	})
	if a := f.val(`SELECT amount FROM cash_entries WHERE kind = 'exchange_diff'`); a != 2400 {
		t.Fatalf("tukar kas=%d", a)
	}
	if r := f.val(`SELECT cash_rounding FROM sales WHERE payment_method = 'exchange'`); r != 50 {
		t.Fatalf("tukar pembulatan=%d", r)
	}
	if c := f.val(`SELECT change_amount FROM sales WHERE payment_method = 'exchange'`); c != 2600 {
		t.Fatalf("tukar kembali=%d", c)
	}
}

func (f *fx) settle(method string, received int64, ids ...int64) *DebtSettleResult {
	var res *DebtSettleResult
	f.tx(func(tx *sql.Tx) error {
		var err error
		res, err = SettleDebts(f.ctx, tx, DebtSettleInput{DebtIDs: ids, Method: method, CashReceived: received, UserID: 1, StationID: 1, StationCode: "K1"})
		return err
	})
	return res
}

func (f *fx) voidSale(id int64) {
	f.tx(func(tx *sql.Tx) error { _, err := VoidSale(f.ctx, tx, id, "salah", 1, 1); return err })
}

// P8: utang 3.663 dilunasi tunai (3.700), lalu dibatalkan.
func TestP8VoidPaidDebtRefundsRounded(t *testing.T) {
	f := setup(t)
	f.exec(`UPDATE settings SET value = '100' WHERE key = 'cash_rounding_unit'`) // pembulatan nonaktif secara default
	_, u := f.product("A", 3663)
	f.openShift(0)
	s := f.sell("debt", CartLine{UnitID: u, Qty: 1})
	f.settle("cash", 5000, f.val(`SELECT id FROM customer_debts WHERE sale_id = ?`, s))
	f.voidSale(s)
	if a := f.val(`SELECT amount FROM cash_entries WHERE kind = 'void_refund'`); a != -3700 {
		t.Fatalf("P8 refund=%d", a)
	}
	if r := f.val(`SELECT void_cash_rounding FROM sales WHERE id = ?`, s); r != 37 {
		t.Fatalf("P8 void_cash_rounding=%d", r)
	}
	if k := f.val(`SELECT SUM(amount) FROM cash_entries WHERE method = 'cash'`); k != 0 {
		t.Fatalf("P8 kas bersih=%d", k)
	}
}

// P9/P10: 5.250 + 3.100 dibayar 8.400; batal 3.100 lalu 5.250.
func TestP9P10PartialVoidsOfOnePayment(t *testing.T) {
	f := setup(t)
	f.exec(`UPDATE settings SET value = '100' WHERE key = 'cash_rounding_unit'`) // pembulatan nonaktif secara default
	_, a := f.product("A", 5250)
	_, b := f.product("B", 3100)
	f.openShift(0)
	sa := f.sell("debt", CartLine{UnitID: a, Qty: 1})
	sb := f.sell("debt", CartLine{UnitID: b, Qty: 1})
	f.settle("cash", 10000, f.val(`SELECT id FROM customer_debts WHERE sale_id = ?`, sa), f.val(`SELECT id FROM customer_debts WHERE sale_id = ?`, sb))
	f.voidSale(sb)
	if r := f.val(`SELECT -SUM(amount) FROM cash_entries WHERE kind = 'void_refund'`); r != 3100 {
		t.Fatalf("P9 refund=%d", r)
	}
	f.voidSale(sa)
	if r := f.val(`SELECT -SUM(amount) FROM cash_entries WHERE kind = 'void_refund'`); r != 8400 {
		t.Fatalf("P10 total kembali=%d", r)
	}
	if r := f.val(`SELECT void_cash_rounding FROM sales WHERE id = ?`, sa); r != 50 {
		t.Fatalf("P10 void_cash_rounding=%d", r)
	}
}

// P11: pelunasan QRIS lalu batal: refund apa adanya lewat QRIS.
func TestP11VoidPaidDebtQris(t *testing.T) {
	f := setup(t)
	f.exec(`UPDATE settings SET value = '100' WHERE key = 'cash_rounding_unit'`) // pembulatan nonaktif secara default
	_, u := f.product("A", 3663)
	f.openShift(0)
	s := f.sell("debt", CartLine{UnitID: u, Qty: 1})
	f.settle("qris", 0, f.val(`SELECT id FROM customer_debts WHERE sale_id = ?`, s))
	f.voidSale(s)
	if a := f.val(`SELECT amount FROM cash_entries WHERE kind = 'void_refund' AND method = 'qris'`); a != -3663 {
		t.Fatalf("P11 refund=%d", a)
	}
	if r := f.val(`SELECT void_cash_rounding FROM sales WHERE id = ?`, s); r != 0 {
		t.Fatalf("P11 void_cash_rounding=%d", r)
	}
}

// Default: pembulatan nonaktif, total tunai persis seperti total (keputusan pemilik 6 Des 2026).
func TestRoundingOffByDefault(t *testing.T) {
	f := setup(t)
	if u := f.val(`SELECT CAST(value AS INTEGER) FROM settings WHERE key = 'cash_rounding_unit'`); u != 0 {
		t.Fatalf("unit default=%d", u)
	}
	_, u := f.product("Barang", 11433)
	f.openShift(0)
	id, err := f.sellCash(11433, CartLine{UnitID: u, Qty: 1})
	if err != nil {
		t.Fatal(err)
	}
	if a := f.val(`SELECT amount FROM cash_entries WHERE ref_id = ? AND kind = 'sale'`, id); a != 11433 {
		t.Fatalf("kas=%d", a)
	}
}
