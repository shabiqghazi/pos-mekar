package report

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"posmekar/internal/db"
	"posmekar/internal/domain"
)

// AK8 (docs/02-system/18 §4a): barang terjual saat stok minus (harga sementara), lalu barang datang
// mengoreksi harga belinya. Koreksi masuk periode barang datang; periode tutup buku tidak berubah;
// persediaan buku tetap sama dengan nilai batch, termasuk stok minus yang terjadi sebelum saldo awal.
func TestAccountingNegativeStockCorrection(t *testing.T) {
	clock := time.Date(2026, 3, 10, 9, 0, 0, 0, time.Local)
	defer func(f func() time.Time) { domain.Now = f }(domain.Now)
	domain.Now = func() time.Time { clock = clock.Add(time.Second); return clock }
	conn, err := db.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := db.Migrate(conn); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	ex := func(q string, a ...any) int64 {
		r, err := conn.Exec(q, a...)
		if err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		id, _ := r.LastInsertId()
		return id
	}
	val := func(q string, a ...any) int64 {
		var v sql.NullInt64
		if err := conn.QueryRow(q, a...).Scan(&v); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		return v.Int64
	}
	tx := func(fn func(tx *sql.Tx) error) {
		t.Helper()
		x, _ := conn.Begin()
		if err := fn(x); err != nil {
			x.Rollback()
			t.Fatal(err)
		}
		if err := x.Commit(); err != nil {
			t.Fatal(err)
		}
	}
	build := func(kind string, o Options) *Report {
		t.Helper()
		r, err := Build(ctx, conn, kind, o)
		if err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
		return r
	}
	ex(`INSERT INTO users (id, username, full_name, password_hash, role) VALUES (1, 'sri', 'Sri', 'x', 'admin')`)
	ex(`INSERT INTO suppliers (id, name) VALUES (1, 'PT Sumber')`)
	p := ex(`INSERT INTO products (name, search_name, kind, track_stock, ref_cost_c) VALUES ('Gula', 'gula', 'goods', 1, 500000)`)
	u := ex(`INSERT INTO product_units (product_id, name, factor, price, is_base) VALUES (?, 'pcs', 1, 10000, 1)`, p)
	sell := func(qty int64) {
		tx(func(x *sql.Tx) error {
			_, err := domain.CreateSale(ctx, x, domain.SaleInput{Lines: []domain.CartLine{{UnitID: u, Qty: qty}}, UserID: 1, StationID: 1, StationCode: "K1",
				Payment: domain.Payment{Method: "cash", CashReceived: qty * 10000}})
			return err
		})
	}
	tx(func(x *sql.Tx) error { _, err := domain.OpenShift(ctx, x, 1, 1, 0); return err })
	sell(2) // sebelum saldo awal, stok minus 2 @ Rp5.000 sementara
	var op *domain.Opening
	tx(func(x *sql.Tx) error {
		var err error
		op, err = domain.SaveOpening(ctx, x, domain.BooksOpeningInput{CashDrawer: 20000}, 1)
		return err
	})
	if op.Inventory != -10000 {
		t.Fatalf("AK8 persediaan saldo awal harus -10.000 (stok minus), dapat %d", op.Inventory)
	}
	sell(3) // Maret, stok minus 5
	clock = time.Date(2026, 4, 5, 9, 0, 0, 0, time.Local)
	tx(func(x *sql.Tx) error { return domain.SetLock(ctx, x, "2026-03-31", 1) })
	march := Options{Period: "month", Date: "2026-03-15"}
	before := stmtVal(build("income-statement", march), "LABA (RUGI) BERSIH")
	if hpp := stmtVal(build("income-statement", march), domain.AccCOGS); hpp != 15000 {
		t.Fatalf("AK8 HPP Maret %d", hpp)
	}
	tx(func(x *sql.Tx) error { // barang datang 10 @ Rp7.000: koreksi 5 pcs x Rp2.000
		_, err := domain.CreateReceipt(ctx, x, domain.ReceiptInput{SupplierID: 1, Payment: "paid", UserID: 1,
			Items: []domain.ReceiptItemInput{{ProductID: p, UnitID: u, Qty: 10, UnitPrice: 7000}}})
		return err
	})
	clock = time.Date(2026, 4, 20, 9, 0, 0, 0, time.Local)
	if after := stmtVal(build("income-statement", march), "LABA (RUGI) BERSIH"); after != before {
		t.Fatalf("AK8 laba Maret (sudah tutup buku) berubah %d -> %d", before, after)
	}
	if hpp := stmtVal(build("income-statement", Options{Period: "month", Date: "2026-04-10"}), domain.AccCOGS); hpp != 10000 {
		t.Fatalf("AK8 koreksi HPP di April harus 5 x 2.000 = 10.000 (termasuk 2 pcs sebelum saldo awal), dapat %d", hpp)
	}
	bs := build("balance-sheet", Options{Period: "day"})
	if c := bs.Cards[3].Value; c != "Seimbang" {
		t.Fatalf("AK8 neraca %v", c)
	}
	if v := stmtVal(bs, domain.AccSuspense); v != 0 && v != -999999 {
		t.Fatalf("AK8 selisih sistem %d", v)
	}
	inv := val(`SELECT SUM(qty_remaining * unit_cost_c) FROM stock_batches`) / 100
	if v := stmtVal(bs, domain.AccInventory); v != inv || inv != 5*7000 {
		t.Fatalf("AK8 persediaan buku %d vs batch %d", v, inv)
	}
}
