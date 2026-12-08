package domain

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"posmekar/internal/db"
)

// ---------- Mesin harga (H1–H6) ----------

func i64(v int64) *int64 { return &v }

func baseCat() *Catalog {
	return &Catalog{Units: map[int64]*UnitInfo{}, Promos: map[int64][]Promo{}}
}

func addUnit(c *Catalog, id, price int64, member *int64) {
	c.Units[id] = &UnitInfo{UnitID: id, ProductID: id, Name: "Barang", UnitName: "pcs", Factor: 1, IsBase: true, Price: price, MemberPrice: member, TrackStock: true, Active: true}
}

func TestH1PromoVsMemberCheapest(t *testing.T) {
	c := baseCat()
	addUnit(c, 1, 6000, i64(4500))
	c.Promos[1] = []Promo{{ID: 9, Type: "period", Discount: 2000}}
	pc, err := Price(c, []CartLine{{UnitID: 1, Qty: 1}}, true)
	if err != nil {
		t.Fatal(err)
	}
	l := pc.Lines[0]
	if l.Net != 4000 || l.Rule != "period" || l.Badges[0] != "PROMO" {
		t.Fatalf("H1: net=%d rule=%s badges=%v", l.Net, l.Rule, l.Badges)
	}
}

func TestH2BuyXGetY(t *testing.T) {
	c := baseCat()
	addUnit(c, 1, 3000, nil)
	c.Promos[1] = []Promo{{ID: 1, Type: "bxgy", BuyQty: 2, FreeQty: 1}}
	pc, _ := Price(c, []CartLine{{UnitID: 1, Qty: 7}}, false)
	l := pc.Lines[0]
	if l.FreeQty != 2 || l.Net != 5*3000 {
		t.Fatalf("H2: free=%d net=%d", l.FreeQty, l.Net)
	}
}

func TestH3Wholesale(t *testing.T) {
	c := baseCat()
	addUnit(c, 1, 3500, nil)
	c.Promos[1] = []Promo{{ID: 1, Type: "wholesale", MinQty: 12, Price: i64(3300)}, {ID: 2, Type: "wholesale", MinQty: 24, Price: i64(3200)}}
	pc, _ := Price(c, []CartLine{{UnitID: 1, Qty: 12}}, false)
	if pc.Total != 12*3300 || pc.Lines[0].Badges[0] != "GROSIR" {
		t.Fatalf("H3: total=%d", pc.Total)
	}
}

func TestH4Bundle(t *testing.T) {
	c := baseCat()
	addUnit(c, 1, 15000, nil)                                                                                        // minyak
	addUnit(c, 2, 30000, nil)                                                                                        // beras
	addUnit(c, 3, 15000, nil)                                                                                        // terigu
	addUnit(c, 4, 4000, i64(3500))                                                                                   // indomie, harga member
	c.Bundles = []Bundle{{ID: 1, Name: "Paket", Price: 95000, Items: []BundleItem{{1, 1}, {2, 1}, {3, 1}, {4, 10}}}} // normal 100.000
	pc, err := Price(c, []CartLine{{UnitID: 1, Qty: 2}, {UnitID: 2, Qty: 2}, {UnitID: 3, Qty: 2}, {UnitID: 4, Qty: 23}}, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(pc.Bundles) != 1 || pc.Bundles[0].Sets != 2 || pc.Bundles[0].Discount != 10000 {
		t.Fatalf("H4: bundles=%+v", pc.Bundles)
	}
	d := pc.Lines[3]
	if d.BundleQty != 20 || d.Rule != "member" {
		t.Fatalf("H4: indomie bundle_qty=%d rule=%s", d.BundleQty, d.Rule)
	}
	// 2 set × 95.000 + 3 × 3.500 (harga member)
	if pc.Subtotal != 2*95000+3*3500 {
		t.Fatalf("H4: subtotal=%d", pc.Subtotal)
	}
}

func tiers() []Tier {
	return []Tier{{100000, "percent", 200}, {200000, "amount", 5000}, {500000, "amount", 10000}}
}

func TestH5MemberTier(t *testing.T) {
	c := baseCat()
	addUnit(c, 1, 250000, nil)
	c.Tiers = tiers()
	pc, _ := Price(c, []CartLine{{UnitID: 1, Qty: 1}}, true)
	if pc.MemberDiscount != 5000 || pc.Total != 245000 {
		t.Fatalf("H5: disc=%d total=%d", pc.MemberDiscount, pc.Total)
	}
	if pc.MemberHint == nil || pc.MemberHint.NeedMore != 250000 || pc.MemberHint.NextBenefit != "diskon Rp10.000" {
		t.Fatalf("H5: hint=%+v", pc.MemberHint)
	}
}

func TestH6MemberAllocation(t *testing.T) {
	c := baseCat()
	addUnit(c, 1, 33333, nil)
	addUnit(c, 2, 44444, nil)
	addUnit(c, 3, 55557, nil)
	c.Tiers = tiers()
	pc, _ := Price(c, []CartLine{{UnitID: 1, Qty: 1}, {UnitID: 2, Qty: 1}, {UnitID: 3, Qty: 1}}, true)
	var sum int64
	for _, l := range pc.Lines {
		sum += l.MemberDiscount
	}
	if pc.MemberDiscount != 133334*200/10000 || sum != pc.MemberDiscount {
		t.Fatalf("H6: disc=%d sum=%d", pc.MemberDiscount, sum)
	}
}

// ---------- Stok, shift (S1–S7, K1–K2) ----------

type fx struct {
	t   *testing.T
	db  *sql.DB
	ctx context.Context
}

func setup(t *testing.T) *fx {
	conn, err := db.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(conn); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	f := &fx{t, conn, context.Background()}
	f.exec(`INSERT INTO users (id, username, full_name, password_hash, role) VALUES (1, 'sri', 'Sri', 'x', 'kasir')`)
	f.exec(`INSERT INTO suppliers (id, name) VALUES (1, 'PT Sumber'), (2, 'CV Lain')`)
	return f
}

func (f *fx) exec(q string, args ...any) {
	if _, err := f.db.Exec(q, args...); err != nil {
		f.t.Fatalf("%s: %v", q, err)
	}
}

func (f *fx) val(q string, args ...any) int64 {
	var v sql.NullInt64
	if err := f.db.QueryRow(q, args...).Scan(&v); err != nil {
		f.t.Fatalf("%s: %v", q, err)
	}
	return v.Int64
}

func (f *fx) tx(fn func(tx *sql.Tx) error) {
	f.t.Helper()
	tx, err := f.db.Begin()
	if err != nil {
		f.t.Fatal(err)
	}
	if err := fn(tx); err != nil {
		tx.Rollback()
		f.t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		f.t.Fatal(err)
	}
}

// product membuat barang satu satuan (pcs) dan mengembalikan (product_id, unit_id).
func (f *fx) product(name string, price int64) (int64, int64) {
	res, err := f.db.Exec(`INSERT INTO products (name, search_name) VALUES (?, lower(?))`, name, name)
	if err != nil {
		f.t.Fatal(err)
	}
	pid, _ := res.LastInsertId()
	res, err = f.db.Exec(`INSERT INTO product_units (product_id, name, factor, price, is_base) VALUES (?, 'pcs', 1, ?, 1)`, pid, price)
	if err != nil {
		f.t.Fatal(err)
	}
	uid, _ := res.LastInsertId()
	return pid, uid
}

func (f *fx) receive(supplier, pid, uid, qty, price int64) *ReceiptResult {
	var out *ReceiptResult
	f.tx(func(tx *sql.Tx) error {
		var err error
		out, err = CreateReceipt(f.ctx, tx, ReceiptInput{SupplierID: supplier, Payment: "credit", DueDate: "2026-12-31",
			Items: []ReceiptItemInput{{ProductID: pid, UnitID: uid, Qty: qty, UnitPrice: price}}, UserID: 1})
		return err
	})
	return out
}

func (f *fx) openShift(cash int64) {
	f.tx(func(tx *sql.Tx) error { _, err := OpenShift(f.ctx, tx, 1, 1, cash); return err })
}

func (f *fx) sell(method string, lines ...CartLine) int64 {
	var id int64
	f.tx(func(tx *sql.Tx) error {
		pc, err := PriceCart(f.ctx, tx, lines, nil)
		if err != nil {
			return err
		}
		pay := Payment{Method: method, CashReceived: pc.Total, DebtCustomer: "Ibu Ratna"}
		r, err := CreateSale(f.ctx, tx, SaleInput{Lines: lines, Payment: pay, UserID: 1, StationID: 1, StationCode: "K1"})
		if r != nil {
			id = r.SaleID
		}
		return err
	})
	return id
}

func (f *fx) item(saleID int64) int64 {
	return f.val(`SELECT id FROM sale_items WHERE sale_id = ? ORDER BY id LIMIT 1`, saleID)
}

func TestS1FIFO(t *testing.T) {
	f := setup(t)
	pid, uid := f.product("Indomie", 3500)
	f.receive(1, pid, uid, 10, 2800)
	f.receive(1, pid, uid, 10, 3000)
	f.openShift(0)
	s := f.sell("cash", CartLine{UnitID: uid, Qty: 12})
	if c := f.val(`SELECT cogs FROM sale_items WHERE sale_id = ?`, s); c != 10*2800+2*3000 {
		t.Fatalf("S1 cogs=%d", c)
	}
}

func TestS2NegativeThenCorrect(t *testing.T) {
	f := setup(t)
	pid, uid := f.product("Teh", 4000)
	f.exec(`UPDATE products SET last_cost_c = 290000 WHERE id = ?`, pid)
	f.openShift(0)
	s := f.sell("cash", CartLine{UnitID: uid, Qty: 5})
	if c := f.val(`SELECT cogs FROM sale_items WHERE sale_id = ?`, s); c != 14500 {
		t.Fatalf("S2 cogs awal=%d", c)
	}
	r := f.receive(1, pid, uid, 20, 3000)
	if c := f.val(`SELECT cogs FROM sale_items WHERE sale_id = ?`, s); c != 15000 {
		t.Fatalf("S2 cogs koreksi=%d", c)
	}
	if rem := f.val(`SELECT qty_remaining FROM stock_batches WHERE product_id = ?`, pid); rem != 15 {
		t.Fatalf("S2 sisa batch=%d", rem)
	}
	if st := f.val(`SELECT stock_qty FROM products WHERE id = ?`, pid); st != 15 {
		t.Fatalf("S2 stok=%d", st)
	}
	if len(r.Corrections) != 1 || r.Corrections[0].Qty != 5 {
		t.Fatalf("S2 info koreksi=%+v", r.Corrections)
	}
}

func TestS3PartialCorrection(t *testing.T) {
	f := setup(t)
	pid, uid := f.product("Teh", 4000)
	f.exec(`UPDATE products SET ref_cost_c = 290000 WHERE id = ?`, pid)
	f.openShift(0)
	f.sell("cash", CartLine{UnitID: uid, Qty: 5})
	f.receive(1, pid, uid, 3, 3000)
	if p := f.val(`SELECT SUM(qty) FROM stock_consumptions WHERE product_id = ? AND pending = 1`, pid); p != 2 {
		t.Fatalf("S3 pending=%d", p)
	}
	if c := f.val(`SELECT SUM(qty) FROM stock_consumptions WHERE product_id = ? AND pending = 0 AND batch_id IS NOT NULL`, pid); c != 3 {
		t.Fatalf("S3 dikoreksi=%d", c)
	}
	if st := f.val(`SELECT stock_qty FROM products WHERE id = ?`, pid); st != -2 {
		t.Fatalf("S3 stok=%d", st)
	}
}

func TestS4VoidRestoresBatches(t *testing.T) {
	f := setup(t)
	pid, uid := f.product("Kopi", 2000)
	f.receive(1, pid, uid, 3, 1000)
	f.receive(1, pid, uid, 10, 1200)
	f.openShift(0)
	s := f.sell("cash", CartLine{UnitID: uid, Qty: 5})
	f.tx(func(tx *sql.Tx) error { _, err := VoidSale(f.ctx, tx, s, "salah input", 1, 1); return err })
	var got string
	f.db.QueryRow(`SELECT group_concat(qty_remaining) FROM (SELECT qty_remaining FROM stock_batches WHERE product_id = ? ORDER BY id)`, pid).Scan(&got)
	if got != "3,10" {
		t.Fatalf("S4 batch=%s", got)
	}
	if st := f.val(`SELECT stock_qty FROM products WHERE id = ?`, pid); st != 13 {
		t.Fatalf("S4 stok=%d", st)
	}
}

func TestS5DamagedReturn(t *testing.T) {
	f := setup(t)
	pid, uid := f.product("Sabun", 6000)
	f.receive(1, pid, uid, 10, 4000)
	f.openShift(100000)
	s := f.sell("cash", CartLine{UnitID: uid, Qty: 2})
	f.tx(func(tx *sql.Tx) error {
		_, err := CreateReturn(f.ctx, tx, ReturnInput{SaleID: s, Reason: "cacat", Settlement: "refund_cash", UserID: 1, StationID: 1, StationCode: "K1",
			Items: []ReturnItemInput{{SaleItemID: f.item(s), Qty: 1, Condition: "damaged"}}})
		return err
	})
	if st := f.val(`SELECT stock_qty FROM products WHERE id = ?`, pid); st != 8 {
		t.Fatalf("S5 stok=%d (harus tetap 8)", st)
	}
	if c := f.val(`SELECT cogs FROM customer_return_items`); c != 4000 {
		t.Fatalf("S5 HPP dibalik=%d", c)
	}
	if v := f.val(`SELECT -SUM(value) FROM stock_movements WHERE type = 'damage'`); v != 4000 {
		t.Fatalf("S5 kerugian=%d", v)
	}
}

func TestS6SupplierReturnOriginalCost(t *testing.T) {
	f := setup(t)
	pid, uid := f.product("Susu", 5000)
	f.receive(1, pid, uid, 10, 2800)
	f.openShift(0)
	f.sell("cash", CartLine{UnitID: uid, Qty: 8})
	f.receive(1, pid, uid, 10, 3000)
	riA := f.val(`SELECT MIN(id) FROM receipt_items`)
	var res *SupplierReturnResult
	f.tx(func(tx *sql.Tx) error {
		var err error
		res, err = CreateSupplierReturn(f.ctx, tx, SupplierReturnInput{SupplierID: 1, Reason: "rusak", Settlement: "money", UserID: 1,
			Items: []SupplierReturnItem{{ProductID: pid, ReceiptItemID: riA, UnitID: uid, Qty: 5}}})
		return err
	})
	if res.TotalValue != 14000 {
		t.Fatalf("S6 nilai=%d", res.TotalValue)
	}
	var got string
	f.db.QueryRow(`SELECT group_concat(qty_remaining) FROM (SELECT qty_remaining FROM stock_batches WHERE product_id = ? ORDER BY id)`, pid).Scan(&got)
	if got != "0,7" {
		t.Fatalf("S6 batch=%s", got)
	}
	if d := f.val(`SELECT value FROM stock_movements WHERE type = 'adjust_value'`); d != 14000-(2*2800+3*3000) {
		t.Fatalf("S6 selisih=%d", d)
	}
}

func TestS7SupplierExchangeProportional(t *testing.T) {
	f := setup(t)
	pid, uid := f.product("Rusak", 9000)
	a, ua := f.product("Ganti A", 5000)
	b, ub := f.product("Ganti B", 9000)
	f.exec(`UPDATE products SET ref_cost_c = 300000 WHERE id = ?`, a) // harga beli biasa 3.000
	f.exec(`UPDATE products SET ref_cost_c = 600000 WHERE id = ?`, b) // 6.000
	f.receive(1, pid, uid, 20, 6000)                                  // nilai retur 120.000
	ri := f.val(`SELECT id FROM receipt_items WHERE product_id = ?`, pid)
	var res *SupplierReturnResult
	f.tx(func(tx *sql.Tx) error {
		var err error
		res, err = CreateSupplierReturn(f.ctx, tx, SupplierReturnInput{SupplierID: 1, Reason: "kedaluwarsa", Settlement: "exchange", UserID: 1,
			Items:         []SupplierReturnItem{{ProductID: pid, ReceiptItemID: ri, UnitID: uid, Qty: 20}},
			ExchangeItems: []SupplierReturnItem{{ProductID: a, UnitID: ua, Qty: 30}, {ProductID: b, UnitID: ub, Qty: 10}}})
		return err
	})
	if len(res.Shares) != 2 || res.Shares[0].Value != 72000 || res.Shares[1].Value != 48000 || res.EqualSplit {
		t.Fatalf("S7 pembagian=%+v", res.Shares)
	}
	ca := f.val(`SELECT unit_cost_c FROM stock_batches WHERE product_id = ?`, a)
	cb := f.val(`SELECT unit_cost_c FROM stock_batches WHERE product_id = ?`, b)
	if ca != 240000 || cb != 480000 {
		t.Fatalf("S7 harga pengganti a=%d b=%d", ca, cb)
	}
}

func TestSplitExchangeRemainder(t *testing.T) {
	// Sisa terbesar: Σ persis sama dengan nilai.
	got, eq := SplitExchange(100, []int64{1, 1, 1}, []int64{5, 5, 5})
	if got[0]+got[1]+got[2] != 100 || eq {
		t.Fatalf("split=%v", got)
	}
	// Semua bobot 0 → rata per satuan dasar.
	got, eq = SplitExchange(9000, []int64{1, 2}, []int64{0, 0})
	if !eq || got[0] != 3000 || got[1] != 6000 {
		t.Fatalf("split rata=%v %v", got, eq)
	}
}

func TestK1ExpectedCash(t *testing.T) {
	f := setup(t)
	_, u1 := f.product("Besar", 1830000) // + 20.000 yang dibatalkan = tunai 1.850.000
	_, u2 := f.product("Kecil", 20000)
	_, u3 := f.product("Utang", 75000)
	f.openShift(200000)
	f.sell("cash", CartLine{UnitID: u1, Qty: 1})
	d := f.sell("debt", CartLine{UnitID: u3, Qty: 1})
	v := f.sell("cash", CartLine{UnitID: u2, Qty: 1})
	f.tx(func(tx *sql.Tx) error { _, err := VoidSale(f.ctx, tx, v, "batal", 1, 1); return err })
	debtID := f.val(`SELECT id FROM customer_debts WHERE sale_id = ?`, d)
	f.tx(func(tx *sql.Tx) error {
		_, err := SettleDebts(f.ctx, tx, DebtSettleInput{DebtIDs: []int64{debtID}, Method: "cash", CashReceived: 75000, UserID: 1, StationID: 1, StationCode: "K1"})
		return err
	})
	shiftID := f.val(`SELECT id FROM shifts WHERE status = 'open'`)
	var s *ShiftSummary
	f.tx(func(tx *sql.Tx) error {
		var err error
		s, err = CountShift(f.ctx, tx, shiftID, 2100000, 1, 1)
		return err
	})
	if s.ExpectedCash != 2105000 || s.CashDiff != -5000 {
		t.Fatalf("K1 seharusnya=%d selisih=%d (%+v)", s.ExpectedCash, s.CashDiff, s)
	}
}

func TestK2ReturnFromOpenDebt(t *testing.T) {
	f := setup(t)
	_, u := f.product("Beras", 60000)
	f.openShift(50000)
	s := f.sell("debt", CartLine{UnitID: u, Qty: 2})
	f.tx(func(tx *sql.Tx) error {
		_, err := CreateReturn(f.ctx, tx, ReturnInput{SaleID: s, Reason: "salah beli", Settlement: "refund_cash", UserID: 1, StationID: 1, StationCode: "K1",
			Items: []ReturnItemInput{{SaleItemID: f.item(s), Qty: 1, Condition: "sellable"}}})
		return err
	})
	if a := f.val(`SELECT amount FROM customer_debts WHERE sale_id = ?`, s); a != 60000 {
		t.Fatalf("K2 sisa utang=%d", a)
	}
	if n := f.val(`SELECT COUNT(*) FROM cash_entries WHERE method = 'cash'`); n != 0 {
		t.Fatalf("K2 laci berubah: %d entri tunai", n)
	}
}

func TestK3EditCountBeforeClose(t *testing.T) {
	f := setup(t)
	_, u := f.product("Kopi", 10000)
	f.openShift(100000)
	f.sell("cash", CartLine{UnitID: u, Qty: 1})
	id := f.val(`SELECT id FROM shifts`)
	// Tutup tanpa hitung buta ditolak.
	tx, _ := f.db.Begin()
	if _, err := CloseShift(f.ctx, tx, id, 110000, 1, false, ""); err == nil {
		t.Fatalf("K3: tutup tanpa hitungan pertama harus ditolak")
	}
	tx.Rollback()
	var s *ShiftSummary
	f.tx(func(tx *sql.Tx) error { var err error; s, err = CountShift(f.ctx, tx, id, 105000, 1, 1); return err })
	if s.ExpectedCash != 110000 || s.CashDiff != -5000 {
		t.Fatalf("K3 hitung pertama: %+v", s)
	}
	tx, _ = f.db.Begin()
	if _, err := CountShift(f.ctx, tx, id, 1, 1, 1); err == nil {
		t.Fatalf("K3: /shift/count kedua harus ditolak")
	}
	tx.Rollback()
	f.tx(func(tx *sql.Tx) error {
		var err error
		s, err = CloseShift(f.ctx, tx, id, 110000, 1, false, "")
		return err
	})
	if s.CashDiff != 0 || s.FirstCountedCash == nil || *s.FirstCountedCash != 105000 {
		t.Fatalf("K3 tutup: %+v", s)
	}
	if v := f.val(`SELECT first_counted_cash FROM shifts WHERE id = ?`, id); v != 105000 {
		t.Fatalf("K3 first_counted_cash=%d", v)
	}
	if d := f.val(`SELECT cash_diff FROM shifts WHERE id = ?`, id); d != 0 {
		t.Fatalf("K3 selisih tersimpan=%d", d)
	}
}

func TestK4NoSaleWhileClosing(t *testing.T) {
	f := setup(t)
	_, u := f.product("Gula", 18000)
	f.openShift(0)
	id := f.val(`SELECT id FROM shifts`)
	f.tx(func(tx *sql.Tx) error { _, err := CountShift(f.ctx, tx, id, 0, 1, 1); return err })
	tx, _ := f.db.Begin()
	_, err := CreateSale(f.ctx, tx, SaleInput{Lines: []CartLine{{UnitID: u, Qty: 1}}, Payment: Payment{Method: "cash", CashReceived: 18000}, UserID: 1, StationID: 1, StationCode: "K1"})
	tx.Rollback()
	if e, ok := AsError(err); !ok || e.Status != 409 {
		t.Fatalf("K4: penjualan saat closing harus 409, dapat %v", err)
	}
	// Lanjut melayani → boleh jual lagi; tutup langsung tanpa hitung ulang.
	f.tx(func(tx *sql.Tx) error { return ResumeShift(f.ctx, tx, id, 1, 1) })
	f.sell("cash", CartLine{UnitID: u, Qty: 1})
	var s *ShiftSummary
	f.tx(func(tx *sql.Tx) error {
		var err error
		s, err = CloseShift(f.ctx, tx, id, 18000, 1, false, "")
		return err
	})
	if s.ExpectedCash != 18000 || s.CashDiff != 0 || *s.FirstCountedCash != 0 {
		t.Fatalf("K4 tutup: %+v", s)
	}
}

// telur membuat barang timbang: satuan dasar gram, satuan jual kg isi 1.000.
func (f *fx) telur(pricePerKg int64) (pid, kg int64) {
	pid, g := f.product("Telur", 0)
	f.exec(`UPDATE products SET price_mode = 'open', base_unit = 'g' WHERE id = ?`, pid)
	f.exec(`UPDATE product_units SET name = 'g', active = 0 WHERE id = ?`, g)
	res, err := f.db.Exec(`INSERT INTO product_units (product_id, name, factor, price, is_base) VALUES (?, 'kg', 1000, ?, 0)`, pid, pricePerKg)
	if err != nil {
		f.t.Fatal(err)
	}
	kg, _ = res.LastInsertId()
	f.receive(1, pid, g, 5000, 22)
	return pid, kg
}

func TestH7OpenPriceTotal(t *testing.T) {
	f := setup(t)
	pid, kg := f.telur(25000)
	f.openShift(0)
	s := f.sell("cash", CartLine{UnitID: kg, OpenTotal: 32500})
	if q := f.val(`SELECT qty FROM sale_items WHERE sale_id = ?`, s); q != 1300 {
		t.Fatalf("H7 qty=%d", q)
	}
	if c := f.val(`SELECT cogs FROM sale_items WHERE sale_id = ?`, s); c != 28600 {
		t.Fatalf("H7 HPP=%d", c)
	}
	if g := f.val(`SELECT gross FROM sale_items WHERE sale_id = ?`, s); g != 32500 {
		t.Fatalf("H7 gross=%d", g)
	}
	if v := f.val(`SELECT unit_price * 10000 + price_per * 10 + factor FROM sale_items WHERE sale_id = ?`, s); v != 25000*10000+1000*10+1 {
		t.Fatalf("H7 unit_price/price_per/factor=%d", v)
	}
	if st := f.val(`SELECT stock_qty FROM products WHERE id = ?`, pid); st != 3700 {
		t.Fatalf("H7 stok=%d", st)
	}
	r, err := SaleReceipt(f.ctx, f.db, s, false)
	if err != nil || r.Lines[0].QtyText != "1,3 kg" || r.Lines[0].Price != 25000 {
		t.Fatalf("H7 struk: %+v %v", r.Lines, err)
	}
}

func TestH8OpenPriceWeight(t *testing.T) {
	f := setup(t)
	_, kg := f.telur(27500)
	pc, err := PriceCart(f.ctx, f.db, []CartLine{{UnitID: kg, OpenBaseQty: 450}}, nil)
	if err != nil || pc.Lines[0].Gross != 12375 || pc.Lines[0].Qty != 450 || pc.Total != 12375 {
		t.Fatalf("H8: %+v %v", pc, err)
	}
}

func TestH9OpenPriceTooSmall(t *testing.T) {
	f := setup(t)
	_, kg := f.telur(25000)
	_, err := PriceCart(f.ctx, f.db, []CartLine{{UnitID: kg, OpenTotal: 10}}, nil)
	if err == nil || err.Error() != "Jumlah terlalu kecil" {
		t.Fatalf("H9: err=%v", err)
	}
}
