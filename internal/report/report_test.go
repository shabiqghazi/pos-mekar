package report

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"posmekar/internal/db"
	"posmekar/internal/domain"
)

// C4 (SA 08 §5): laba kotor dagangan terpisah dari koin, biaya permainan, dan buka bahan.
func TestC4GrossProfitSeparatesCoins(t *testing.T) {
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
	prod := func(name, kind string, price int64) (int64, int64) {
		p := ex(`INSERT INTO products (name, search_name, kind, track_stock) VALUES (?, lower(?), ?, ?)`, name, name, kind, map[bool]int{true: 1}[kind == "goods"])
		u := ex(`INSERT INTO product_units (product_id, name, factor, price, is_base) VALUES (?, 'pcs', 1, ?, 1)`, p, price)
		return p, u
	}
	recv := func(pid, uid, qty, price int64) {
		tx(func(x *sql.Tx) error {
			_, err := domain.CreateReceipt(ctx, x, domain.ReceiptInput{SupplierID: 1, Payment: "credit", DueDate: "2026-12-31", UserID: 1,
				Items: []domain.ReceiptItemInput{{ProductID: pid, UnitID: uid, Qty: qty, UnitPrice: price}}})
			return err
		})
	}
	beras, berasU := prod("Beras", "goods", 100000)
	koin, koinU := prod("Koin", "coin", 2000)
	kopi, kopiU := prod("Kopi bubuk", "goods", 2000)
	recv(beras, berasU, 10, 80000)
	recv(koin, koinU, 100, 1500)
	recv(kopi, kopiU, 15, 1000)
	recv(kopi, kopiU, 20, 1100)
	tx(func(x *sql.Tx) error {
		_, err := domain.OpenIngredient(ctx, x, domain.OpeningInput{ProductID: kopi, UnitID: kopiU, Qty: 20, App: "admin", UserID: 1})
		return err
	})
	tx(func(x *sql.Tx) error { _, err := domain.OpenShift(ctx, x, 1, 1, 0); return err })
	tx(func(x *sql.Tx) error {
		_, err := domain.CreateSale(ctx, x, domain.SaleInput{Lines: []domain.CartLine{{UnitID: berasU, Qty: 10}, {UnitID: koinU, Qty: 25}},
			Payment: domain.Payment{Method: "cash", CashReceived: 1050000}, UserID: 1, StationID: 1, StationCode: "K1"})
		return err
	})

	r, err := Build(ctx, conn, "gross-profit", Options{Period: "day"})
	if err != nil {
		t.Fatal(err)
	}
	card := map[string]any{}
	for _, c := range r.Cards {
		card[c.Label] = c.Value
	}
	if card["Laba kotor dagangan"] != int64(200000) || card["Penjualan dagangan"] != int64(1000000) || card["Margin"] != float64(20) {
		t.Fatalf("C4 kartu=%v", card)
	}
	if card["Hasil bersih permainan"] != int64(50000-150000) {
		t.Fatalf("C4 hasil permainan=%v", card["Hasil bersih permainan"])
	}
	other := map[string]int64{}
	for _, row := range r.Tables[2].Rows {
		other[row["label"].(string)] = i64(row["value"])
	}
	if other["Biaya bahan racikan (dibuka)"] != 20500 || other["Pendapatan permainan koin"] != 50000 || other["Biaya permainan (pembelian koin)"] != 150000 {
		t.Fatalf("C4 lain-lain=%v", other)
	}

	s, err := Build(ctx, conn, "sales", Options{Period: "day"})
	if err != nil {
		t.Fatal(err)
	}
	k := s.Tables[1]
	if i64(k.Rows[0]["value"]) != 1000000 || i64(k.Rows[1]["value"]) != 50000 || i64(k.Rows[1]["qty"]) != 25 || i64(k.Total["value"]) != 1050000 {
		t.Fatalf("C4 penjualan per jenis=%v total=%v", k.Rows, k.Total)
	}
	for _, kind := range []string{"stock", "top-products", "receipts", "ingredient-openings"} {
		if _, err := Build(ctx, conn, kind, Options{Period: "day"}); err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
	}
	o, _ := Build(ctx, conn, "ingredient-openings", Options{Period: "day"})
	if o.Cards[0].Value != int64(20500) {
		t.Fatalf("laporan buka bahan=%v", o.Cards[0].Value)
	}
	for _, f := range []func(*Report) ([]byte, error){func(r *Report) ([]byte, error) { return r.XLSX() }, func(r *Report) ([]byte, error) { return r.PDF() }} {
		for _, rr := range []*Report{r, s, o} {
			if _, err := f(rr); err != nil {
				t.Fatalf("%s keluaran: %v", rr.Kind, err)
			}
		}
	}
}
