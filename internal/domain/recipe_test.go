package domain

import (
	"database/sql"
	"testing"
)

// ---------- Racikan dan koin (SA 08: R1–R7, C1–C3) ----------

// kopi membuat bahan sachet & gelas lalu racikan kopi seduh Rp5.000 (1 sachet + 1 gelas per sajian).
func (f *fx) kopi() (kopiUnit, sachet, sachetU, gelas, gelasU int64) {
	sachet, sachetU = f.product("Kapal Api sachet", 1500)
	gelas, gelasU = f.product("Gelas plastik", 500)
	var kopi int64
	kopi, kopiUnit = f.product("Kopi seduh", 5000)
	f.exec(`UPDATE products SET kind = 'recipe', track_stock = 0 WHERE id = ?`, kopi)
	f.tx(func(tx *sql.Tx) error {
		return SaveRecipe(f.ctx, tx, kopi, []RecipeItem{
			{IngredientID: sachet, UnitID: sachetU, Mode: "per_serving", Qty: i64(1)},
			{IngredientID: gelas, UnitID: gelasU, Mode: "per_serving", Qty: i64(1)},
		}, 1)
	})
	return
}

func (f *fx) stock(pid int64) int64 { return f.val(`SELECT stock_qty FROM products WHERE id = ?`, pid) }

func TestR1RecipeSale(t *testing.T) {
	f := setup(t)
	k, sachet, sU, gelas, gU := f.kopi()
	f.receive(1, sachet, sU, 10, 1200)
	f.receive(1, gelas, gU, 10, 300)
	f.openShift(0)
	s := f.sell("cash", CartLine{UnitID: k, Qty: 2})
	if f.stock(sachet) != 8 || f.stock(gelas) != 8 {
		t.Fatalf("R1 stok sachet=%d gelas=%d", f.stock(sachet), f.stock(gelas))
	}
	cogs := f.val(`SELECT cogs FROM sale_items WHERE sale_id = ?`, s)
	net := f.val(`SELECT net FROM sale_items WHERE sale_id = ?`, s)
	if cogs != 3000 || net-cogs != 7000 {
		t.Fatalf("R1 hpp=%d laba=%d", cogs, net-cogs)
	}
	if k := f.val(`SELECT COUNT(*) FROM sale_items WHERE sale_id = ? AND product_kind = 'recipe'`, s); k != 1 {
		t.Fatal("R1 product_kind bukan recipe")
	}
	if n := f.val(`SELECT COUNT(*) FROM stock_movements WHERE type = 'sale'`); n != 2 {
		t.Fatalf("R1 movement=%d", n)
	}
}

func TestR2RecipeNegativeCorrected(t *testing.T) {
	f := setup(t)
	k, sachet, sU, gelas, gU := f.kopi()
	f.receive(1, sachet, sU, 10, 1200)
	f.exec(`UPDATE products SET last_cost_c = 30000 WHERE id = ?`, gelas)
	f.openShift(0)
	s := f.sell("cash", CartLine{UnitID: k, Qty: 1})
	if c := f.val(`SELECT cogs FROM sale_items WHERE sale_id = ?`, s); c != 1500 {
		t.Fatalf("R2 hpp awal=%d", c)
	}
	f.receive(1, gelas, gU, 50, 320)
	if c := f.val(`SELECT cogs FROM sale_items WHERE sale_id = ?`, s); c != 1200+320 {
		t.Fatalf("R2 hpp koreksi=%d", c)
	}
}

func TestR3RecipeReturnAlwaysDamaged(t *testing.T) {
	f := setup(t)
	k, sachet, sU, gelas, gU := f.kopi()
	f.receive(1, sachet, sU, 10, 1200)
	f.receive(1, gelas, gU, 10, 300)
	f.openShift(100000)
	s := f.sell("cash", CartLine{UnitID: k, Qty: 2})
	f.tx(func(tx *sql.Tx) error {
		_, err := CreateReturn(f.ctx, tx, ReturnInput{SaleID: s, Reason: "tumpah", Settlement: "refund_cash", UserID: 1, StationID: 1, StationCode: "K1",
			Items: []ReturnItemInput{{SaleItemID: f.item(s), Qty: 1, Condition: "sellable"}}})
		return err
	})
	if f.stock(sachet) != 8 || f.stock(gelas) != 8 {
		t.Fatalf("R3 stok sachet=%d gelas=%d (harus tetap 8)", f.stock(sachet), f.stock(gelas))
	}
	if v := f.val(`SELECT -SUM(value) FROM stock_movements WHERE type = 'damage'`); v != 1500 {
		t.Fatalf("R3 kerugian=%d", v)
	}
	if c := f.val(`SELECT condition = 'damaged' FROM customer_return_items`); c != 1 {
		t.Fatal("R3 kondisi bukan rusak")
	}
	if r := f.val(`SELECT COUNT(*) FROM stock_movements WHERE type = 'damage' AND reason LIKE 'Retur racikan: %'`); r != 2 {
		t.Fatalf("R3 alasan damage=%d", r)
	}
}

func TestR4RecipeVoid(t *testing.T) {
	f := setup(t)
	k, sachet, sU, gelas, gU := f.kopi()
	f.receive(1, sachet, sU, 3, 1000)
	f.receive(1, sachet, sU, 10, 1200)
	f.receive(1, gelas, gU, 10, 300)
	f.openShift(0)
	s := f.sell("cash", CartLine{UnitID: k, Qty: 2})
	f.tx(func(tx *sql.Tx) error { _, err := VoidSale(f.ctx, tx, s, "salah input", 1, 1); return err })
	var got string
	f.db.QueryRow(`SELECT group_concat(qty_remaining) FROM (SELECT qty_remaining FROM stock_batches WHERE product_id = ? ORDER BY id)`, sachet).Scan(&got)
	if got != "3,10" || f.stock(sachet) != 13 || f.stock(gelas) != 10 {
		t.Fatalf("R4 batch sachet=%s stok sachet=%d gelas=%d", got, f.stock(sachet), f.stock(gelas))
	}
}

// renteng membuat kopi sachet dengan satuan renteng isi 10.
func (f *fx) renteng() (pid, pcs, rtg int64) {
	pid, pcs = f.product("Kopi bubuk sachet", 1500)
	res, err := f.db.Exec(`INSERT INTO product_units (product_id, name, factor, price, is_base) VALUES (?, 'renteng', 10, 14000, 0)`, pid)
	if err != nil {
		f.t.Fatal(err)
	}
	rtg, _ = res.LastInsertId()
	return
}

func (f *fx) open(pid, uid, qty int64) *OpeningResult {
	var out *OpeningResult
	f.tx(func(tx *sql.Tx) error {
		var err error
		out, err = OpenIngredient(f.ctx, tx, OpeningInput{ProductID: pid, UnitID: uid, Qty: qty, App: "admin", UserID: 1})
		return err
	})
	return out
}

func TestR5OpenIngredientFIFO(t *testing.T) {
	f := setup(t)
	pid, pcs, rtg := f.renteng()
	f.receive(1, pid, pcs, 15, 1000)
	f.receive(1, pid, pcs, 20, 1100)
	o := f.open(pid, rtg, 2)
	if f.stock(pid) != 15 || o.Value != 20500 || o.Number[:3] != "BB-" {
		t.Fatalf("R5 stok=%d nilai=%d nomor=%s", f.stock(pid), o.Value, o.Number)
	}
	if v := f.val(`SELECT value FROM ingredient_openings WHERE id = ?`, o.ID); v != 20500 {
		t.Fatalf("R5 nilai tersimpan=%d", v)
	}
}

func TestR6OpenWhileNegativeCorrected(t *testing.T) {
	f := setup(t)
	pid, pcs, rtg := f.renteng()
	f.exec(`UPDATE products SET last_cost_c = 100000 WHERE id = ?`, pid)
	o := f.open(pid, rtg, 1)
	if o.Value != 10000 || !o.Negative {
		t.Fatalf("R6 nilai awal=%d minus=%v", o.Value, o.Negative)
	}
	f.receive(1, pid, pcs, 20, 1100)
	if v := f.val(`SELECT value FROM ingredient_openings WHERE id = ?`, o.ID); v != 11000 {
		t.Fatalf("R6 nilai koreksi=%d", v)
	}
	if f.stock(pid) != 10 {
		t.Fatalf("R6 stok=%d", f.stock(pid))
	}
}

func TestR7CancelOpening(t *testing.T) {
	f := setup(t)
	pid, pcs, rtg := f.renteng()
	f.receive(1, pid, pcs, 15, 1000)
	o := f.open(pid, rtg, 1)
	f.tx(func(tx *sql.Tx) error { return CancelOpening(f.ctx, tx, o.ID, "salah barang", 1) })
	if f.stock(pid) != 15 || f.val(`SELECT qty_remaining FROM stock_batches WHERE product_id = ?`, pid) != 15 {
		t.Fatalf("R7 stok=%d", f.stock(pid))
	}
	if n := f.val(`SELECT COUNT(*) FROM ingredient_openings WHERE status = 'posted'`); n != 0 {
		t.Fatal("R7 masih posted")
	}
	tx, _ := f.db.Begin()
	defer tx.Rollback()
	if err := CancelOpening(f.ctx, tx, o.ID, "lagi", 1); err == nil {
		t.Fatal("R7 batal dua kali diterima")
	}
}

func TestRecipeRules(t *testing.T) {
	f := setup(t)
	k, sachet, sU, _, _ := f.kopi()
	kopi := f.val(`SELECT product_id FROM product_units WHERE id = ?`, k)
	tx, _ := f.db.Begin()
	defer tx.Rollback()
	if err := SaveRecipe(f.ctx, tx, kopi, []RecipeItem{{IngredientID: kopi, UnitID: k, Mode: "opened"}}, 1); err == nil {
		t.Fatal("racikan berisi dirinya sendiri diterima")
	}
	if err := SaveRecipe(f.ctx, tx, kopi, []RecipeItem{{IngredientID: sachet, UnitID: sU, Mode: "per_serving"}}, 1); err == nil {
		t.Fatal("per sajian tanpa jumlah diterima")
	}
	if err := SaveRecipe(f.ctx, tx, kopi, nil, 1); err == nil {
		t.Fatal("racikan tanpa bahan diterima")
	}
	if _, err := RecordStockOut(f.ctx, tx, StockOutInput{ProductID: kopi, UnitID: k, Qty: 1, ReasonKind: "rusak", UserID: 1}); err == nil {
		t.Fatal("barang keluar racikan diterima")
	}
	if _, err := CreateReceipt(f.ctx, tx, ReceiptInput{SupplierID: 1, Payment: "paid", UserID: 1, Items: []ReceiptItemInput{{ProductID: kopi, UnitID: k, Qty: 1, UnitPrice: 1}}}); err == nil {
		t.Fatal("barang datang racikan diterima")
	}
}

func (f *fx) coin() (pid, uid int64) {
	pid, uid = f.product("Koin", 2000)
	f.exec(`UPDATE products SET kind = 'coin', track_stock = 0, ref_cost_c = 0 WHERE id = ?`, pid)
	return
}

func TestC1CoinSale(t *testing.T) {
	f := setup(t)
	pid, uid := f.coin()
	f.exec(`UPDATE products SET stock_qty = 200 WHERE id = ?`, pid)
	f.openShift(0)
	s := f.sell("cash", CartLine{UnitID: uid, Qty: 5})
	if n := f.val(`SELECT COUNT(*) FROM stock_movements`); n != 0 {
		t.Fatalf("C1 movement=%d", n)
	}
	if c := f.val(`SELECT cogs FROM sale_items WHERE sale_id = ?`, s); c != 0 || f.stock(pid) != 200 {
		t.Fatalf("C1 hpp=%d stok=%d", c, f.stock(pid))
	}
	if f.val(`SELECT total FROM sales WHERE id = ?`, s) != 10000 {
		t.Fatal("C1 total")
	}
}

func TestC2CoinCount(t *testing.T) {
	f := setup(t)
	pid, _ := f.coin()
	f.exec(`UPDATE products SET stock_qty = 200 WHERE id = ?`, pid)
	var r *CoinCountResult
	f.tx(func(tx *sql.Tx) error { var err error; r, err = CountCoins(f.ctx, tx, pid, 188, "", 1); return err })
	if r.LostQty != 12 || f.stock(pid) != 188 {
		t.Fatalf("C2 hilang=%d stok=%d", r.LostQty, f.stock(pid))
	}
	if m := f.val(`SELECT qty_change FROM stock_movements WHERE type = 'coin_count'`); m != -12 {
		t.Fatalf("C2 movement=%d", m)
	}
}

func TestC3CoinReceipt(t *testing.T) {
	f := setup(t)
	pid, uid := f.coin()
	r := f.receive(1, pid, uid, 100, 1500)
	if f.stock(pid) != 100 || r.Total != 150000 {
		t.Fatalf("C3 koin=%d total=%d", f.stock(pid), r.Total)
	}
	if n := f.val(`SELECT COUNT(*) FROM stock_batches`); n != 0 {
		t.Fatal("C3 ada batch")
	}
	if v := f.val(`SELECT COUNT(*) FROM stock_movements WHERE type = 'coin_in' AND qty_change = 100 AND value = 0`); v != 1 {
		t.Fatal("C3 movement coin_in")
	}
	var out int64
	f.tx(func(tx *sql.Tx) error {
		var err error
		out, err = ReceiptOutstanding(f.ctx, tx, r.ReceiptID)
		return err
	})
	if out != 150000 {
		t.Fatalf("C3 utang=%d", out)
	}
	// Pembatalan ditolak jika koin di aplikasi sudah lebih kecil.
	f.tx(func(tx *sql.Tx) error { _, err := CountCoins(f.ctx, tx, pid, 90, "", 1); return err })
	tx, _ := f.db.Begin()
	defer tx.Rollback()
	if err := CancelReceipt(f.ctx, tx, r.ReceiptID, "salah", 1); err == nil {
		t.Fatal("C3 batal nota koin diterima walau koin kurang")
	}
	if _, err := CreateSupplierReturn(f.ctx, tx, SupplierReturnInput{SupplierID: 1, Reason: "x", Settlement: "money", Items: []SupplierReturnItem{{ProductID: pid, UnitID: uid, Qty: 1}}, UserID: 1}); err == nil {
		t.Fatal("C3 retur supplier koin diterima")
	}
}

func TestKindLocked(t *testing.T) {
	f := setup(t)
	pid, uid := f.product("Gula", 15000)
	if err := CanChangeKind(f.ctx, f.db, pid); err != nil {
		t.Fatal(err)
	}
	f.receive(1, pid, uid, 1, 10000)
	if err := CanChangeKind(f.ctx, f.db, pid); err == nil {
		t.Fatal("ubah jenis diterima walau sudah ada transaksi")
	}
}
