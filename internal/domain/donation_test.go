package domain

import (
	"database/sql"
	"testing"
)

// Donasi (SA v1.12 §3–7): kasus uji D1–D10.

func (f *fx) sellDon(received int64, donation bool, lines ...CartLine) (int64, error) {
	var id int64
	err := f.txErr(func(tx *sql.Tx) error {
		r, err := CreateSale(f.ctx, tx, SaleInput{Lines: lines, Payment: Payment{Method: "cash", CashReceived: received, Donation: donation}, UserID: 1, StationID: 1, StationCode: "K1"})
		if r != nil {
			id = r.SaleID
		}
		return err
	})
	return id, err
}

func TestDonationFor(t *testing.T) {
	for in, want := range map[int64]int64{11433: 67, 11400: 0, 11499: 1, 11401: 99, 0: 0} {
		if got := DonationFor(in); got != want {
			t.Fatalf("DonationFor(%d)=%d want %d", in, got, want)
		}
	}
}

// D1: tunai dengan donasi: total 11.433, donasi 67, dibayar 11.500.
func TestD1CashWithDonation(t *testing.T) {
	f := setup(t)
	_, u := f.product("Barang", 11433)
	f.openShift(0)
	if _, err := f.sellDon(11433, true, CartLine{UnitID: u, Qty: 1}); err == nil {
		t.Fatal("D1: uang 11.433 kurang dari 11.500 seharusnya ditolak")
	}
	id, err := f.sellDon(20000, true, CartLine{UnitID: u, Qty: 1})
	if err != nil {
		t.Fatal(err)
	}
	if v := f.val(`SELECT change_amount FROM sales WHERE id = ?`, id); v != 8500 {
		t.Fatalf("D1 kembali=%d", v)
	}
	if v := f.val(`SELECT amount FROM sale_payments WHERE sale_id = ? AND method = 'cash'`, id); v != 11433 {
		t.Fatalf("D1 sale_payments=%d (tanpa donasi)", v)
	}
	if v := f.val(`SELECT total FROM sales WHERE id = ?`, id); v != 11433 {
		t.Fatalf("D1 total=%d", v)
	}
	if v := f.val(`SELECT amount FROM donations WHERE ref_table = 'sales' AND ref_id = ?`, id); v != 67 {
		t.Fatalf("D1 donasi=%d", v)
	}
	if v := f.val(`SELECT SUM(amount) FROM cash_entries WHERE method = 'cash'`); v != 11500 {
		t.Fatalf("D1 kas=%d", v)
	}
}

// D2: tanpa donasi (default) dan kelipatan Rp100: tidak ada donasi.
func TestD2NoDonation(t *testing.T) {
	f := setup(t)
	_, u := f.product("Barang", 11433)
	_, v := f.product("Pas", 5000)
	f.openShift(0)
	if _, err := f.sellDon(20000, false, CartLine{UnitID: u, Qty: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.sellDon(5000, true, CartLine{UnitID: v, Qty: 1}); err != nil {
		t.Fatal(err)
	}
	if n := f.val(`SELECT COUNT(*) FROM donations`); n != 0 {
		t.Fatalf("D2 donasi=%d", n)
	}
	if k := f.val(`SELECT SUM(amount) FROM cash_entries WHERE method = 'cash'`); k != 16433 {
		t.Fatalf("D2 kas=%d", k)
	}
}

// D3: QRIS tidak membuat donasi walau diminta.
func TestD3QrisIgnoresDonation(t *testing.T) {
	f := setup(t)
	_, u := f.product("Barang", 11433)
	f.openShift(0)
	f.txErr(func(tx *sql.Tx) error {
		_, err := CreateSale(f.ctx, tx, SaleInput{Lines: []CartLine{{UnitID: u, Qty: 1}}, Payment: Payment{Method: "qris", Donation: true}, UserID: 1, StationID: 1, StationCode: "K1"})
		return err
	})
	if n := f.val(`SELECT COUNT(*) FROM donations`); n != 0 {
		t.Fatalf("D3 donasi=%d", n)
	}
}

// D4: batal penjualan tunai berdonasi: uang keluar = total + donasi, donasi void.
func TestD4VoidCashSaleWithDonation(t *testing.T) {
	f := setup(t)
	_, u := f.product("Barang", 11433)
	f.openShift(0)
	id, _ := f.sellDon(20000, true, CartLine{UnitID: u, Qty: 1})
	f.voidSale(id)
	if st := f.val(`SELECT COUNT(*) FROM donations WHERE status = 'void'`); st != 1 {
		t.Fatalf("D4 donasi void=%d", st)
	}
	if k := f.val(`SELECT SUM(amount) FROM cash_entries WHERE method = 'cash'`); k != 0 {
		t.Fatalf("D4 kas bersih=%d", k)
	}
	if v := f.val(`SELECT -SUM(amount) FROM cash_entries WHERE kind = 'void_refund'`); v != 11433 {
		t.Fatalf("D4 void_refund=%d", v)
	}
	if v := f.val(`SELECT -SUM(amount) FROM cash_entries WHERE kind = 'donation_void'`); v != 67 {
		t.Fatalf("D4 donation_void=%d", v)
	}
}

// D5: retur tunai tidak mengembalikan donasi.
func TestD5ReturnKeepsDonation(t *testing.T) {
	f := setup(t)
	_, u := f.product("Barang", 11433)
	f.openShift(0)
	id, _ := f.sellDon(20000, true, CartLine{UnitID: u, Qty: 1})
	f.tx(func(tx *sql.Tx) error {
		_, err := CreateReturn(f.ctx, tx, ReturnInput{SaleID: id, Reason: "rusak", Settlement: "refund_cash",
			Items: []ReturnItemInput{{SaleItemID: f.item(id), Qty: 1, Condition: "sellable"}}, UserID: 1, StationID: 1, StationCode: "K1"})
		return err
	})
	if v := f.val(`SELECT -SUM(amount) FROM cash_entries WHERE kind = 'return_refund'`); v != 11433 {
		t.Fatalf("D5 refund=%d", v)
	}
	if n := f.val(`SELECT COUNT(*) FROM donations WHERE status = 'active'`); n != 1 {
		t.Fatalf("D5 donasi aktif=%d", n)
	}
}

// D6: pelunasan utang tunai dengan donasi.
func TestD6DebtSettleDonation(t *testing.T) {
	f := setup(t)
	_, u := f.product("A", 3663)
	f.openShift(0)
	s := f.sell("debt", CartLine{UnitID: u, Qty: 1})
	var res *DebtSettleResult
	f.tx(func(tx *sql.Tx) error {
		var err error
		res, err = SettleDebts(f.ctx, tx, DebtSettleInput{DebtIDs: []int64{f.val(`SELECT id FROM customer_debts WHERE sale_id = ?`, s)}, Method: "cash", CashReceived: 5000, Donation: true, UserID: 1, StationID: 1, StationCode: "K1"})
		return err
	})
	if res == nil {
		t.Fatal("D6 hasil kosong")
	}
	if v := f.val(`SELECT total FROM debt_payments`); v != 3663 {
		t.Fatalf("D6 debt_payments.total=%d", v)
	}
	if v := f.val(`SELECT amount FROM donations WHERE ref_table = 'debt_payments'`); v != 37 {
		t.Fatalf("D6 donasi=%d", v)
	}
	if v := f.val(`SELECT SUM(amount) FROM cash_entries WHERE method = 'cash'`); v != 3700 {
		t.Fatalf("D6 kas=%d", v)
	}
}

// D7: batal utang lunas (satu pelunasan, satu utang): refund nilai utang + donasi dikembalikan.
func TestD7VoidPaidDebtReturnsDonation(t *testing.T) {
	f := setup(t)
	_, u := f.product("A", 3663)
	f.openShift(0)
	s := f.sell("debt", CartLine{UnitID: u, Qty: 1})
	f.tx(func(tx *sql.Tx) error {
		_, err := SettleDebts(f.ctx, tx, DebtSettleInput{DebtIDs: []int64{f.val(`SELECT id FROM customer_debts WHERE sale_id = ?`, s)}, Method: "cash", CashReceived: 5000, Donation: true, UserID: 1, StationID: 1, StationCode: "K1"})
		return err
	})
	f.voidSale(s)
	if v := f.val(`SELECT -SUM(amount) FROM cash_entries WHERE kind = 'void_refund'`); v != 3663 {
		t.Fatalf("D7 refund=%d", v)
	}
	if n := f.val(`SELECT COUNT(*) FROM donations WHERE status = 'void'`); n != 1 {
		t.Fatalf("D7 donasi void=%d", n)
	}
	if k := f.val(`SELECT SUM(amount) FROM cash_entries WHERE method = 'cash'`); k != 0 {
		t.Fatalf("D7 kas bersih=%d", k)
	}
}

// D8: dua utang satu pelunasan: donasi baru kembali pada pembatalan terakhir.
func TestD8PartialVoidsDonationLast(t *testing.T) {
	f := setup(t)
	_, a := f.product("A", 5250)
	_, b := f.product("B", 3140)
	f.openShift(0)
	sa := f.sell("debt", CartLine{UnitID: a, Qty: 1})
	sb := f.sell("debt", CartLine{UnitID: b, Qty: 1})
	f.tx(func(tx *sql.Tx) error {
		_, err := SettleDebts(f.ctx, tx, DebtSettleInput{DebtIDs: []int64{f.val(`SELECT id FROM customer_debts WHERE sale_id = ?`, sa), f.val(`SELECT id FROM customer_debts WHERE sale_id = ?`, sb)}, Method: "cash", CashReceived: 9000, Donation: true, UserID: 1, StationID: 1, StationCode: "K1"})
		return err
	})
	if v := f.val(`SELECT amount FROM donations`); v != 10 {
		t.Fatalf("D8 donasi=%d", v)
	}
	f.voidSale(sb)
	if n := f.val(`SELECT COUNT(*) FROM donations WHERE status = 'active'`); n != 1 {
		t.Fatalf("D8 donasi masih aktif setelah batal pertama=%d", n)
	}
	f.voidSale(sa)
	if n := f.val(`SELECT COUNT(*) FROM donations WHERE status = 'void'`); n != 1 {
		t.Fatalf("D8 donasi void setelah batal terakhir=%d", n)
	}
	if k := f.val(`SELECT SUM(amount) FROM cash_entries WHERE method = 'cash'`); k != 0 {
		t.Fatalf("D8 kas bersih=%d", k)
	}
}

// D9: struk menampilkan donasi dan dibayar.
func TestD9ReceiptShowsDonation(t *testing.T) {
	f := setup(t)
	_, u := f.product("Barang", 11433)
	f.openShift(0)
	id, _ := f.sellDon(20000, true, CartLine{UnitID: u, Qty: 1})
	r, err := SaleReceipt(f.ctx, f.db, id, false)
	if err != nil {
		t.Fatal(err)
	}
	if r.Totals.Total != 11433 || r.Totals.Donation != 67 || r.Totals.Paid != 11500 {
		t.Fatalf("D9 totals=%+v", r.Totals)
	}
}

// D10: ringkasan shift: donasi bersih terpisah, laci seharusnya sudah memuatnya.
func TestD10ShiftSummary(t *testing.T) {
	f := setup(t)
	_, u := f.product("Barang", 11433)
	f.openShift(100000)
	f.sellDon(20000, true, CartLine{UnitID: u, Qty: 1})
	s, err := computeSummary(f.ctx, f.db, f.val(`SELECT id FROM shifts LIMIT 1`))
	if err != nil {
		t.Fatal(err)
	}
	if s.Donation != 67 || s.CashSales != 11433 || s.ExpectedCash != 111500 {
		t.Fatalf("D10 %+v", s)
	}
}
