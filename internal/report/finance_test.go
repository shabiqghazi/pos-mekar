package report

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"posmekar/internal/db"
	"posmekar/internal/domain"
)

func cardVal(r *Report, label string) int64 {
	for _, c := range r.Cards {
		if c.Label == label {
			return i64(c.Value)
		}
	}
	return -999999
}

func rowVal(t *Table, label string) int64 {
	for _, r := range t.Rows {
		if r["label"] == label {
			return i64(r["value"])
		}
	}
	return -999999
}

// Kasus uji LR1 (laba rugi) dan AK1 (arus kas), SA 17 §6.
func TestProfitLossAndCashFlow(t *testing.T) {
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
	cat := func(n string) int64 {
		var id int64
		_ = conn.QueryRow(`SELECT id FROM cash_categories WHERE name = ?`, n).Scan(&id)
		return id
	}
	ex(`INSERT INTO users (id, username, full_name, password_hash, role) VALUES (1, 'sri', 'Sri', 'x', 'admin')`)
	ex(`INSERT INTO suppliers (id, name) VALUES (1, 'PT Sumber')`)
	p := ex(`INSERT INTO products (name, search_name, kind, track_stock) VALUES ('Gula', 'gula', 'goods', 1)`)
	u := ex(`INSERT INTO product_units (product_id, name, factor, price, is_base) VALUES (?, 'pcs', 1, 10000, 1)`, p)
	// Barang datang lunas 10 x 7.000 = 70.000; tempo 5 x 7.000 = 35.000, dibayar 20.000 transfer.
	tx(func(x *sql.Tx) error {
		_, err := domain.CreateReceipt(ctx, x, domain.ReceiptInput{SupplierID: 1, Payment: "paid", UserID: 1,
			Items: []domain.ReceiptItemInput{{ProductID: p, UnitID: u, Qty: 10, UnitPrice: 7000}}})
		return err
	})
	var credit int64
	tx(func(x *sql.Tx) error {
		r, err := domain.CreateReceipt(ctx, x, domain.ReceiptInput{SupplierID: 1, Payment: "credit", DueDate: "2099-01-01", UserID: 1,
			Items: []domain.ReceiptItemInput{{ProductID: p, UnitID: u, Qty: 5, UnitPrice: 7000}}})
		if r != nil {
			credit = r.ReceiptID
		}
		return err
	})
	tx(func(x *sql.Tx) error {
		return domain.AddSupplierPayment(ctx, x, credit, domain.SupplierPaymentInput{Amount: 20000, Method: "transfer"}, 1)
	})
	tx(func(x *sql.Tx) error { _, err := domain.OpenShift(ctx, x, 1, 1, 50000); return err })
	sell := func(method string, qty int64) {
		tx(func(x *sql.Tx) error {
			_, err := domain.CreateSale(ctx, x, domain.SaleInput{Lines: []domain.CartLine{{UnitID: u, Qty: qty}}, UserID: 1, StationID: 1, StationCode: "K1",
				Payment: domain.Payment{Method: method, CashReceived: qty * 10000}})
			return err
		})
	}
	sell("cash", 3) // 30.000, HPP 21.000
	sell("qris", 1) // 10.000, HPP 7.000
	shiftID := int64(1)
	add := func(in domain.CashTxnInput) {
		in.UserID = 1
		if in.App == "" {
			in.App = "admin"
		}
		tx(func(x *sql.Tx) error { _, err := domain.CreateCashTxn(ctx, x, in); return err })
	}
	add(domain.CashTxnInput{Direction: "out", CategoryID: cat("Listrik"), Amount: 8000, Source: "bank"})
	add(domain.CashTxnInput{Direction: "out", CategoryID: cat("Plastik & kemasan"), Amount: 2000, Source: "drawer", ShiftID: shiftID})
	add(domain.CashTxnInput{Direction: "in", CategoryID: cat("Pendapatan lain"), Amount: 1500, Source: "safe", Note: "jual kardus"})
	add(domain.CashTxnInput{Direction: "in", CategoryID: cat("Setoran modal"), Amount: 100000, Source: "bank"})
	add(domain.CashTxnInput{Direction: "out", CategoryID: cat("Prive (ambil pribadi)"), Amount: 25000, Source: "safe"})
	var cancelID int64
	tx(func(x *sql.Tx) error {
		r, err := domain.CreateCashTxn(ctx, x, domain.CashTxnInput{Direction: "out", CategoryID: cat("Gaji"), Amount: 999999, Source: "safe", UserID: 1, App: "admin"})
		if r != nil {
			cancelID = r.ID
		}
		return err
	})
	tx(func(x *sql.Tx) error { return domain.CancelCashTxn(ctx, x, cancelID, 1, "salah") })

	// LR1: laba kotor 40.000 − 28.000 = 12.000; + 1.500 − (8.000 + 2.000) = 3.500.
	pl, err := Build(ctx, conn, "profit-loss", Options{Period: "day", Finance: true})
	if err != nil {
		t.Fatal(err)
	}
	if v := cardVal(pl, "Penjualan bersih"); v != 40000 {
		t.Fatalf("LR1 penjualan=%d", v)
	}
	if v := cardVal(pl, "Laba kotor"); v != 12000 {
		t.Fatalf("LR1 laba kotor=%d", v)
	}
	if v := cardVal(pl, "Biaya usaha"); v != 10000 {
		t.Fatalf("LR1 biaya=%d", v)
	}
	if v := cardVal(pl, "Laba bersih"); v != 3500 {
		t.Fatalf("LR1 laba bersih=%d", v)
	}
	if v := rowVal(&pl.Tables[1], "Listrik"); v != 8000 {
		t.Fatalf("LR1 listrik=%d", v)
	}
	if len(pl.Tables) != 7 || rowVal(&pl.Tables[6], "Setoran modal") != 100000 || pl.Tables[4].Title != "Laba kotor per kategori barang" {
		t.Fatalf("LR1 tabel di luar laba rugi: %+v", pl.Tables)
	}
	if i64(pl.Tables[5].Total["net"]) != 3500 || pl.Tables[2].Title != "Pendapatan lain" {
		t.Fatalf("LR1 per periode total=%v", pl.Tables[5].Total)
	}
	// LR2: tanpa finance.view (Supervisi) hanya sampai laba kotor.
	sv, err := Build(ctx, conn, "profit-loss", Options{Period: "day"})
	if err != nil {
		t.Fatal(err)
	}
	if cardVal(sv, "Laba kotor") != 12000 || len(sv.Cards) != 3 || len(sv.Tables) != 3 || sv.Title != "Laporan Laba Kotor" {
		t.Fatalf("LR2 %+v", sv)
	}
	for _, tb := range sv.Tables {
		for _, c := range tb.Columns {
			if c.Key == "expense" || c.Key == "net" && tb.Title == "Per periode" {
				t.Fatalf("LR2 kolom biaya bocor: %+v", tb)
			}
		}
	}

	// AK1: masuk 30.000 + 10.000 + 1.500 + 100.000 = 141.500;
	// keluar 70.000 (lunas) + 20.000 (utang supplier) + 8.000 + 2.000 + 25.000 = 125.000.
	cf, err := Build(ctx, conn, "cash-flow", Options{Period: "day"})
	if err != nil {
		t.Fatal(err)
	}
	if v := cardVal(cf, "Kas masuk"); v != 141500 {
		t.Fatalf("AK1 masuk=%d %+v", v, cf.Tables[0].Rows)
	}
	if v := cardVal(cf, "Kas keluar"); v != 125000 {
		t.Fatalf("AK1 keluar=%d %+v", v, cf.Tables[1].Rows)
	}
	if v := rowVal(&cf.Tables[1], "Pembayaran utang supplier"); v != 20000 {
		t.Fatalf("AK1 utang supplier=%d", v)
	}
	if v := rowVal(&cf.Tables[0], "Penjualan QRIS"); v != 10000 {
		t.Fatalf("AK1 qris=%d", v)
	}
	// Excel & PDF jalan.
	if _, err := pl.XLSX(); err != nil {
		t.Fatal(err)
	}
	if _, err := cf.PDF(); err != nil {
		t.Fatal(err)
	}
	if !FinanceKind("cash-flow") || FinanceKind("profit-loss") || FinanceKind("gross-profit") {
		t.Fatal("FinanceKind")
	}
}
