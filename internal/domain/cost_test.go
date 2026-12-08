package domain

import "testing"

// ---------- Biaya lainnya di nota (SA 09 §1.3: B1–B3) ----------

func TestB1OtherCosts(t *testing.T) {
	f := setup(t)
	a, au := f.product("A", 15000)
	b, bu := f.product("B", 25000)
	f.exec(`UPDATE products SET vat_taxable = 0 WHERE id = ?`, b)
	r, err := f.receiveIn(ReceiptInput{Discount: &ReceiptDiscount{Kind: "percent", Value: 500}, VatAmount: 10450,
		OtherCosts: []ReceiptCost{{Description: "Ongkir", Amount: 20000, BilledTo: "supplier"}, {Description: "Bongkar", Amount: 4000, BilledTo: "other", Payee: "Kuli"}},
		Items:      []ReceiptItemInput{{ProductID: a, UnitID: au, Qty: 10, UnitPrice: 10000}, {ProductID: b, UnitID: bu, Qty: 5, UnitPrice: 20000}}})
	if err != nil {
		t.Fatal(err)
	}
	if r.Lines[0].CostAlloc != 12626 || r.Lines[1].CostAlloc != 11374 {
		t.Fatalf("B1 alloc %d/%d", r.Lines[0].CostAlloc, r.Lines[1].CostAlloc)
	}
	if r.Total != 220450 || r.InventoryTotal != 224450 {
		t.Fatalf("B1 total=%d inv=%d", r.Total, r.InventoryTotal)
	}
	if v := f.val(`SELECT total FROM receipts WHERE id = ?`, r.ReceiptID); v != 220450 {
		t.Fatalf("B1 utang=%d", v)
	}
	if v := f.val(`SELECT inventory_total FROM receipts WHERE id = ?`, r.ReceiptID); v != 224450 {
		t.Fatalf("B1 inventory_total=%d", v)
	}
	if v := f.val(`SELECT other_cost_supplier * 100000 + other_cost_other FROM receipts WHERE id = ?`, r.ReceiptID); v != 20000*100000+4000 {
		t.Fatalf("B1 header biaya=%d", v)
	}
	if v := f.val(`SELECT COUNT(*) FROM receipt_costs WHERE receipt_id = ? AND (billed_to = 'other' AND payee = 'Kuli' OR billed_to = 'supplier' AND payee IS NULL)`, r.ReceiptID); v != 2 {
		t.Fatalf("B1 receipt_costs=%d", v)
	}
	if v := f.val(`SELECT last_cost_c FROM products WHERE id = ?`, a); v != 1180760 {
		t.Fatalf("B1 A cost_c=%d", v)
	}
	if v := f.val(`SELECT unit_cost_c FROM stock_batches WHERE product_id = ?`, b); v != 2127480 {
		t.Fatalf("B1 batch B=%d", v)
	}
	if v := f.val(`SELECT SUM(net_total) FROM receipt_items WHERE receipt_id = ?`, r.ReceiptID); v != 224450 {
		t.Fatalf("B1 Σnet=%d", v)
	}
}

func TestB2OtherCostOnlyOtherPaid(t *testing.T) {
	f := setup(t)
	a, au := f.product("A", 15000)
	b, bu := f.product("B", 25000)
	r, err := f.receiveIn(ReceiptInput{Payment: "paid", OtherCosts: []ReceiptCost{{Description: "Ongkir ojek", Amount: 5000, BilledTo: "other"}},
		Items: []ReceiptItemInput{{ProductID: a, UnitID: au, Qty: 10, UnitPrice: 1000}, {ProductID: b, UnitID: bu, Qty: 10, UnitPrice: 4000}}})
	if err != nil {
		t.Fatal(err)
	}
	if r.Total != 50000 || r.InventoryTotal != 55000 {
		t.Fatalf("B2 total=%d inv=%d", r.Total, r.InventoryTotal)
	}
	// A 10.000 + 1.000, B 40.000 + 4.000 → harga beli naik 10%
	if v := f.val(`SELECT last_cost_c FROM products WHERE id = ?`, a); v != 110000 {
		t.Fatalf("B2 A cost_c=%d", v)
	}
	if v := f.val(`SELECT last_cost_c FROM products WHERE id = ?`, b); v != 440000 {
		t.Fatalf("B2 B cost_c=%d", v)
	}
}

func TestB3OtherCostValidation(t *testing.T) {
	f := setup(t)
	a, au := f.product("A", 15000)
	items := []ReceiptItemInput{{ProductID: a, UnitID: au, Qty: 1, UnitPrice: 1000}}
	for _, c := range []ReceiptCost{{Description: " ", Amount: 1000, BilledTo: "supplier"}, {Description: "Ongkir", Amount: 0, BilledTo: "supplier"}, {Description: "Ongkir", Amount: 100, BilledTo: "x"}} {
		if _, err := f.receiveIn(ReceiptInput{OtherCosts: []ReceiptCost{c}, Items: items}); err == nil {
			t.Fatalf("B3 harus ditolak: %+v", c)
		}
	}
	many := make([]ReceiptCost, 11)
	for i := range many {
		many[i] = ReceiptCost{Description: "x", Amount: 1, BilledTo: "other"}
	}
	if _, err := f.receiveIn(ReceiptInput{OtherCosts: many, Items: items}); err == nil {
		t.Fatal("B3 maks 10 baris")
	}
	if _, err := f.receiveIn(ReceiptInput{OtherCosts: []ReceiptCost{{Description: "Ongkir", Amount: 1000, BilledTo: "supplier"}}}); err == nil {
		t.Fatal("B3 nota tanpa barang")
	}
}
