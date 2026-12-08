package domain

import (
	"database/sql"
	"testing"
)

// ---------- Diskon nota & PPN (SA 09: D1–D4, V1–V5) ----------

func bp(v bool) *bool { return &v }

func (f *fx) receiveIn(in ReceiptInput) (*ReceiptResult, error) {
	tx, err := f.db.Begin()
	if err != nil {
		f.t.Fatal(err)
	}
	if in.SupplierID == 0 {
		in.SupplierID = 1
	}
	if in.Payment == "" {
		in.Payment, in.DueDate = "credit", "2026-12-31"
	}
	in.UserID = 1
	out, err := CreateReceipt(f.ctx, tx, in)
	if err != nil {
		tx.Rollback()
		return nil, err
	}
	return out, tx.Commit()
}

func TestD1ReceiptDiscountVat(t *testing.T) {
	f := setup(t)
	a, au := f.product("A", 15000)
	b, bu := f.product("B", 25000)
	f.exec(`UPDATE products SET vat_taxable = 0 WHERE id = ?`, b)
	r, err := f.receiveIn(ReceiptInput{Discount: &ReceiptDiscount{Kind: "percent", Value: 500}, VatAmount: 10450,
		Items: []ReceiptItemInput{{ProductID: a, UnitID: au, Qty: 10, UnitPrice: 10000}, {ProductID: b, UnitID: bu, Qty: 5, UnitPrice: 20000}}})
	if err != nil {
		t.Fatal(err)
	}
	if r.Subtotal != 200000 || r.DiscountAmount != 10000 || r.Total != 200450 {
		t.Fatalf("D1 nota %+v", r)
	}
	if ca := f.val(`SELECT last_cost_c FROM products WHERE id = ?`, a); ca != 1054500 {
		t.Fatalf("D1 A cost_c=%d", ca)
	}
	if cb := f.val(`SELECT last_cost_c FROM products WHERE id = ?`, b); cb != 1900000 {
		t.Fatalf("D1 B cost_c=%d", cb)
	}
	if v := f.val(`SELECT unit_cost_c FROM stock_batches WHERE product_id = ?`, a); v != 1054500 {
		t.Fatalf("D1 batch A=%d", v)
	}
	if v := f.val(`SELECT total FROM receipts WHERE id = ?`, r.ReceiptID); v != 200450 {
		t.Fatalf("D1 utang=%d", v)
	}
	if v := f.val(`SELECT SUM(net_total) FROM receipt_items WHERE receipt_id = ?`, r.ReceiptID); v != 200450 {
		t.Fatalf("D1 Σnet=%d", v)
	}
}

func TestD2DiscountSplit(t *testing.T) {
	got := SplitProportional(1000, []int64{100, 200, 300})
	if got[0] != 167 || got[1] != 333 || got[2] != 500 {
		t.Fatalf("D2 %v", got)
	}
}

func TestD3VatWithoutTaxableRejected(t *testing.T) {
	f := setup(t)
	a, au := f.product("A", 15000)
	_, err := f.receiveIn(ReceiptInput{VatAmount: 500, Items: []ReceiptItemInput{{ProductID: a, UnitID: au, Qty: 1, UnitPrice: 1000, VatApplicable: bp(false)}}})
	if err == nil {
		t.Fatal("D3 harus ditolak")
	}
}

func TestD4CoinCostAfterDiscount(t *testing.T) {
	f := setup(t)
	c, cu := f.product("Koin", 2000)
	f.exec(`UPDATE products SET kind = 'coin', track_stock = 0 WHERE id = ?`, c)
	r, err := f.receiveIn(ReceiptInput{Discount: &ReceiptDiscount{Kind: "percent", Value: 1000},
		Items: []ReceiptItemInput{{ProductID: c, UnitID: cu, Qty: 100, UnitPrice: 1500}}})
	if err != nil {
		t.Fatal(err)
	}
	if v := f.val(`SELECT net_total FROM receipt_items WHERE receipt_id = ?`, r.ReceiptID); v != 135000 {
		t.Fatalf("D4 biaya permainan=%d", v)
	}
}

func (f *fx) vatOn(rate int64) {
	f.exec(`UPDATE settings SET value = '1' WHERE key = 'vat_enabled'`)
	f.exec(`UPDATE settings SET value = ? WHERE key = 'vat_rate_bp'`, rate)
}

func TestV1VatDisabled(t *testing.T) {
	f := setup(t)
	_, su := f.product("Sabun", 10000)
	pc, err := PriceCart(f.ctx, f.db, []CartLine{{UnitID: su, Qty: 1}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if pc.VatAmount != 0 || pc.Total != 10000 {
		t.Fatalf("V1 %+v", pc)
	}
}

func TestV2VatSale(t *testing.T) {
	f := setup(t)
	_, su := f.product("Sabun", 10000)
	beras, bu := f.product("Beras", 50000)
	f.exec(`UPDATE products SET vat_taxable = 0 WHERE id = ?`, beras)
	f.vatOn(1100)
	pc, err := PriceCart(f.ctx, f.db, []CartLine{{UnitID: su, Qty: 1}, {UnitID: bu, Qty: 1}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if pc.VatAmount != 1100 || pc.Total != 61100 || pc.Lines[0].VatAmount != 1100 || pc.Lines[1].VatAmount != 0 {
		t.Fatalf("V2 %+v", pc)
	}
	f.openShift(0)
	s := f.sell("cash", CartLine{UnitID: su, Qty: 1}, CartLine{UnitID: bu, Qty: 1})
	if v := f.val(`SELECT total FROM sales WHERE id = ?`, s); v != 61100 {
		t.Fatalf("V2 sales.total=%d", v)
	}
	if v := f.val(`SELECT vat_amount FROM sales WHERE id = ?`, s); v != 1100 {
		t.Fatalf("V2 sales.vat=%d", v)
	}
	if v := f.val(`SELECT SUM(net) FROM sale_items WHERE sale_id = ?`, s); v != 60000 {
		t.Fatalf("V2 Σnet=%d", v)
	}
}

func TestV3MemberThenVat(t *testing.T) {
	c := baseCat()
	addUnit(c, 1, 250000, nil)
	c.Units[1].VatTaxable = true
	c.Tiers = tiers()
	c.VatRateBP = 1100
	pc, _ := Price(c, []CartLine{{UnitID: 1, Qty: 1}}, true)
	if pc.MemberDiscount != 5000 || pc.VatAmount != 26950 || pc.Total != 271950 {
		t.Fatalf("V3 disc=%d vat=%d total=%d", pc.MemberDiscount, pc.VatAmount, pc.Total)
	}
}

func TestV4V5ReturnIncludesStoredVat(t *testing.T) {
	f := setup(t)
	sp, su := f.product("Sabun", 10000)
	f.receive(1, sp, su, 10, 7000)
	f.vatOn(1100)
	f.openShift(100000)
	s := f.sell("cash", CartLine{UnitID: su, Qty: 3})
	f.vatOn(1200) // V5: tarif berubah setelah transaksi
	f.tx(func(tx *sql.Tx) error {
		r, err := CreateReturn(f.ctx, tx, ReturnInput{SaleID: s, Reason: "salah beli", Settlement: "refund_cash", UserID: 1, StationID: 1, StationCode: "K1",
			Items: []ReturnItemInput{{SaleItemID: f.item(s), Qty: 1, Condition: "sellable"}}})
		if err == nil && (r.Preview.ReturnTotal != 11100 || r.Preview.Lines[0].VatAmount != 1100) {
			t.Fatalf("V4 refund=%d vat=%d", r.Preview.ReturnTotal, r.Preview.Lines[0].VatAmount)
		}
		return err
	})
	if v := f.val(`SELECT vat_amount FROM customer_return_items`); v != 1100 {
		t.Fatalf("V4 vat tersimpan=%d", v)
	}
}
