package report

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"posmekar/internal/db"
	"posmekar/internal/domain"
)

// V6 (SA 09 §6): laba kotor tidak menghitung PPN; laporan PPN dan penjualan memisahkan PPN.
func TestV6GrossProfitWithoutVat(t *testing.T) {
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
	tx := func(fn func(tx *sql.Tx) error) {
		t.Helper()
		x, _ := conn.Begin()
		if err := fn(x); err != nil {
			x.Rollback()
			t.Fatal(err)
		}
		x.Commit()
	}
	ex(`INSERT INTO users (id, username, full_name, password_hash, role) VALUES (1, 'sri', 'Sri', 'x', 'kasir')`)
	ex(`INSERT INTO suppliers (id, name) VALUES (1, 'PT Sumber')`)
	prod := func(name string, price int64, taxable int) (int64, int64) {
		p := ex(`INSERT INTO products (name, search_name, vat_taxable) VALUES (?, lower(?), ?)`, name, name, taxable)
		u := ex(`INSERT INTO product_units (product_id, name, factor, price, is_base) VALUES (?, 'pcs', 1, ?, 1)`, p, price)
		return p, u
	}
	sabun, su := prod("Sabun", 10000, 1)
	beras, bu := prod("Beras", 50000, 0)
	tx(func(x *sql.Tx) error {
		_, err := domain.CreateReceipt(ctx, x, domain.ReceiptInput{SupplierID: 1, Payment: "paid", UserID: 1,
			Items: []domain.ReceiptItemInput{{ProductID: sabun, UnitID: su, Qty: 5, UnitPrice: 5000}, {ProductID: beras, UnitID: bu, Qty: 5, UnitPrice: 40000}}})
		return err
	})
	ex(`UPDATE settings SET value = '1' WHERE key = 'vat_enabled'`)
	tx(func(x *sql.Tx) error { _, err := domain.OpenShift(ctx, x, 1, 1, 0); return err })
	lines := []domain.CartLine{{UnitID: su, Qty: 1}, {UnitID: bu, Qty: 1}}
	tx(func(x *sql.Tx) error {
		pc, err := domain.PriceCart(ctx, x, lines, nil)
		if err != nil {
			return err
		}
		_, err = domain.CreateSale(ctx, x, domain.SaleInput{Lines: lines, Payment: domain.Payment{Method: "cash", CashReceived: pc.Total}, UserID: 1, StationID: 1, StationCode: "K1"})
		return err
	})
	card := func(r *Report, label string) int64 {
		for _, c := range r.Cards {
			if c.Label == label {
				v, _ := toInt(c.Value)
				return v
			}
		}
		t.Fatalf("kartu %q tidak ada", label)
		return 0
	}
	gp, err := Build(ctx, conn, "gross-profit", Options{Period: "day"})
	if err != nil {
		t.Fatal(err)
	}
	if card(gp, "Penjualan dagangan") != 60000 || card(gp, "HPP") != 45000 || card(gp, "Laba kotor dagangan") != 15000 {
		t.Fatalf("V6 laba kotor %+v", gp.Cards)
	}
	vr, err := Build(ctx, conn, "vat", Options{Period: "day"})
	if err != nil {
		t.Fatal(err)
	}
	if card(vr, "PPN bersih") != 1100 || card(vr, "Dasar PPN") != 10000 {
		t.Fatalf("V6 laporan PPN %+v", vr.Cards)
	}
	sr, err := Build(ctx, conn, "sales", Options{Period: "day"})
	if err != nil {
		t.Fatal(err)
	}
	if card(sr, "Penjualan bersih") != 60000 || card(sr, "PPN penjualan") != 1100 {
		t.Fatalf("V6 penjualan %+v", sr.Cards)
	}
	for _, f := range []string{"xlsx", "pdf"} {
		if f == "xlsx" {
			if _, err := vr.XLSX(); err != nil {
				t.Fatal(err)
			}
		} else if _, err := vr.PDF(); err != nil {
			t.Fatal(err)
		}
	}
}
