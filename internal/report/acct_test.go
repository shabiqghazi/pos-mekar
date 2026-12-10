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

func stmtVal(r *Report, name string) int64 {
	for _, t := range r.Tables {
		for _, row := range t.Rows {
			if row["name"] == name || row["code"] == name {
				return i64(row["amount"])
			}
		}
	}
	return -999999
}

// Kasus uji AK2–AK6 (docs/02-system/18 §7): neraca seimbang, saldo akun sama dengan data operasional.
func TestAccountingStatements(t *testing.T) {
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
	cat := func(n string) int64 { return val(`SELECT id FROM cash_categories WHERE name = ?`, n) }
	ex(`INSERT INTO users (id, username, full_name, password_hash, role) VALUES (1, 'sri', 'Sri', 'x', 'admin')`)
	ex(`INSERT INTO suppliers (id, name) VALUES (1, 'PT Sumber')`)
	p := ex(`INSERT INTO products (name, search_name, kind, track_stock) VALUES ('Gula', 'gula', 'goods', 1)`)
	u := ex(`INSERT INTO product_units (product_id, name, factor, price, is_base) VALUES (?, 'pcs', 1, 10000, 1)`, p)
	p2 := ex(`INSERT INTO products (name, search_name, kind, track_stock) VALUES ('Teh', 'teh', 'goods', 1)`)
	u2 := ex(`INSERT INTO product_units (product_id, name, factor, price, is_base) VALUES (?, 'pcs', 1, 9950, 1)`, p2)

	receipt := func(pid, uid int64, pay string, qty, price int64) int64 {
		var id int64
		tx(func(x *sql.Tx) error {
			r, err := domain.CreateReceipt(ctx, x, domain.ReceiptInput{SupplierID: 1, Payment: pay, DueDate: "2099-01-01", UserID: 1,
				Items: []domain.ReceiptItemInput{{ProductID: pid, UnitID: uid, Qty: qty, UnitPrice: price}}})
			if r != nil {
				id = r.ReceiptID
			}
			return err
		})
		return id
	}
	sell := func(method string, cash int64, lines ...domain.CartLine) int64 {
		var id int64
		tx(func(x *sql.Tx) error {
			r, err := domain.CreateSale(ctx, x, domain.SaleInput{Lines: lines, UserID: 1, StationID: 1, StationCode: "K1",
				Payment: domain.Payment{Method: method, CashReceived: cash, DebtCustomer: "Budi", Donation: true}})
			if r != nil {
				id = r.SaleID
			}
			return err
		})
		return id
	}
	paidRec := receipt(p, u, "paid", 20, 7000)
	receipt(p2, u2, "paid", 10, 6000)
	openCredit := receipt(p, u, "credit", 10, 7000)
	tx(func(x *sql.Tx) error { _, err := domain.OpenShift(ctx, x, 1, 1, 50000); return err })
	preDebt := sell("debt", 0, domain.CartLine{UnitID: u, Qty: 2})

	// ---- Saldo awal ----
	var op *domain.Opening
	tx(func(x *sql.Tx) error {
		var err error
		op, err = domain.SaveOpening(ctx, x, domain.BooksOpeningInput{CashDrawer: 50000, CashSafe: 100000, Bank: 200000, OtherLiab: 0,
			Assets: []domain.AssetInput{{Name: "Laptop", AcquiredDate: "2025-03-01", Cost: 6000000, UsefulMonths: 60, OpeningAccum: 1000000}}}, 1)
		return err
	})
	if op.Receivable != 20000 || op.Inventory != 28*7000+10*6000 || op.Payable != 70000 {
		t.Fatalf("AK2 saldo awal otomatis %+v", op)
	}
	if op.Equity != 350000+20000+256000+6000000-1000000-70000 {
		t.Fatalf("AK2 modal awal %d", op.Equity)
	}

	// ---- Transaksi setelah saldo awal ----
	s1 := sell("cash", 30000, domain.CartLine{UnitID: u, Qty: 3})
	sTeh := sell("cash", 10000, domain.CartLine{UnitID: u2, Qty: 1}) // 9.950 + donasi 50
	_ = sTeh
	sq := sell("qris", 0, domain.CartLine{UnitID: u, Qty: 1})
	dv := sell("debt", 0, domain.CartLine{UnitID: u, Qty: 1})
	cv := sell("cash", 20000, domain.CartLine{UnitID: u, Qty: 2})
	tx(func(x *sql.Tx) error { _, err := domain.VoidSale(ctx, x, dv, "salah", 1, 1); return err })
	tx(func(x *sql.Tx) error { _, err := domain.VoidSale(ctx, x, cv, "salah", 1, 1); return err })
	debtID := val(`SELECT id FROM customer_debts WHERE sale_id = ?`, preDebt)
	tx(func(x *sql.Tx) error {
		_, err := domain.SettleDebts(ctx, x, domain.DebtSettleInput{DebtIDs: []int64{debtID}, Method: "cash", CashReceived: 20000, UserID: 1, StationID: 1, StationCode: "K1"})
		return err
	})
	item := func(sale int64) int64 { return val(`SELECT id FROM sale_items WHERE sale_id = ?`, sale) }
	tx(func(x *sql.Tx) error {
		_, err := domain.CreateReturn(ctx, x, domain.ReturnInput{SaleID: s1, Reason: "rusak", Settlement: "refund_cash", UserID: 1, StationID: 1, StationCode: "K1",
			Items: []domain.ReturnItemInput{{SaleItemID: item(s1), Qty: 1, Condition: "sellable"}}})
		return err
	})
	tx(func(x *sql.Tx) error {
		in := domain.ReturnInput{SaleID: sq, Reason: "tukar", Settlement: "exchange", UserID: 1, StationID: 1, StationCode: "K1",
			Items: []domain.ReturnItemInput{{SaleItemID: item(sq), Qty: 1, Condition: "damaged"}},
			Exchange: &domain.ExchangeInput{Lines: []domain.CartLine{{UnitID: u, Qty: 2}}}}
		in.Exchange.Payment = &struct {
			Method       string `json:"method"`
			CashReceived int64  `json:"cash_received"`
		}{Method: "cash", CashReceived: 10000}
		_, err := domain.CreateReturn(ctx, x, in)
		return err
	})
	tx(func(x *sql.Tx) error {
		_, err := domain.RecordStockOut(ctx, x, domain.StockOutInput{ProductID: p, UnitID: u, Qty: 1, ReasonKind: "rusak", UserID: 1})
		return err
	})
	receipt(p, u, "credit", 10, 7500)
	tx(func(x *sql.Tx) error {
		return domain.AddSupplierPayment(ctx, x, openCredit, domain.SupplierPaymentInput{Amount: 30000, Method: "transfer"}, 1)
	})
	ri := val(`SELECT id FROM receipt_items WHERE receipt_id = ?`, paidRec)
	tx(func(x *sql.Tx) error {
		_, err := domain.CreateSupplierReturn(ctx, x, domain.SupplierReturnInput{SupplierID: 1, Reason: "rusak", Settlement: "money", UserID: 1,
			Items: []domain.SupplierReturnItem{{ProductID: p, ReceiptItemID: ri, UnitID: u, Qty: 1}}})
		return err
	})
	add := func(in domain.CashTxnInput) int64 {
		in.UserID, in.App = 1, "admin"
		var id int64
		tx(func(x *sql.Tx) error {
			r, err := domain.CreateCashTxn(ctx, x, in)
			if r != nil {
				id = r.ID
			}
			return err
		})
		return id
	}
	add(domain.CashTxnInput{Direction: "out", CategoryID: cat("Listrik"), Amount: 50000, Source: "bank"})
	add(domain.CashTxnInput{Direction: "in", CategoryID: cat("Setoran modal"), Amount: 1000000, Source: "bank"})
	add(domain.CashTxnInput{Direction: "out", CategoryID: cat("Prive (ambil pribadi)"), Amount: 200000, Source: "safe"})
	add(domain.CashTxnInput{Direction: "out", CategoryID: cat("Plastik & kemasan"), Amount: 2000, Source: "drawer", ShiftID: 1})
	add(domain.CashTxnInput{Direction: "in", CategoryID: cat("Pendapatan lain"), Amount: 1500, Source: "safe", Note: "kardus"})
	gaji := add(domain.CashTxnInput{Direction: "out", CategoryID: cat("Gaji"), Amount: 999, Source: "safe"})
	tx(func(x *sql.Tx) error { return domain.CancelCashTxn(ctx, x, gaji, 1, "salah") })
	tx(func(x *sql.Tx) error {
		sum, err := domain.CountShift(ctx, x, 1, 0, 1, 1)
		if err != nil {
			return err
		}
		_, err = domain.CloseShift(ctx, x, 1, sum.ExpectedCash-500, 1, false, "")
		return err
	})
	tx(func(x *sql.Tx) error {
		_, err := domain.CreateAsset(ctx, x, domain.AssetInput{Name: "Printer", AcquiredDate: "2026-03-10", Cost: 1200000, UsefulMonths: 12, Source: "safe"}, 1)
		return err
	})
	tx(func(x *sql.Tx) error {
		_, _, err := domain.CreateJournal(ctx, x, domain.JournalInput{Date: "2026-03-10", Memo: "Salurkan donasi",
			Lines: []domain.JournalLine{{Account: domain.AccDonations, Debit: 50}, {Account: domain.AccCash, Credit: 50}}}, 1)
		return err
	})

	// ---- 15 Mei 2026 ----
	clock = time.Date(2026, 5, 15, 12, 0, 0, 0, time.Local)
	build := func(kind string, o Options) *Report {
		t.Helper()
		r, err := Build(ctx, conn, kind, o)
		if err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
		return r
	}
	bs := build("balance-sheet", Options{Period: "day"})
	if c := bs.Cards[3].Value; c != "Seimbang" {
		t.Fatalf("AK3 neraca %v | %+v", c, bs.Tables[0].Rows)
	}
	for _, n := range bs.Notes {
		if len(n) > 10 && n[:10] == "Perhatian:" {
			t.Fatalf("AK3 selisih sistem: %s | %+v", n, bs.Tables[0].Rows)
		}
	}
	inv := (val(`SELECT SUM(qty_remaining * unit_cost_c) FROM stock_batches`) + 50) / 100
	if v := stmtVal(bs, domain.AccInventory); v != inv {
		t.Fatalf("AK4 persediaan buku %d vs stok %d", v, inv)
	}
	if v, d := stmtVal(bs, domain.AccReceivable), val(`SELECT SUM(amount) FROM customer_debts WHERE status = 'open'`); v != d {
		t.Fatalf("AK4 piutang %d vs %d", v, d)
	}
	pay := val(`SELECT SUM(r.total - COALESCE((SELECT SUM(amount) FROM supplier_payments WHERE receipt_id = r.id),0)) FROM receipts r WHERE r.payment = 'credit' AND r.status = 'posted'`)
	if v := stmtVal(bs, domain.AccPayable); v != pay {
		t.Fatalf("AK4 utang usaha %d vs %d", v, pay)
	}
	if v := stmtVal(bs, domain.AccBank); v != 200000+10000+1000000-50000-30000 {
		t.Fatalf("AK4 bank %d", v)
	}
	// Penyusutan Maret & April: laptop 2 x 100.000, printer 2 x 100.000.
	if v := stmtVal(bs, domain.AccAccumDep); v != -(1000000 + 400000) {
		t.Fatalf("AK5 akumulasi %d", v)
	}
	if v := stmtVal(bs, domain.AccDonations); v != 0 && v != -999999 || val(`SELECT SUM(amount) FROM donations`) != 50 {
		t.Fatalf("AK4 titipan donasi %d", v)
	}
	is := build("income-statement", Options{Period: "year"})
	profit := stmtVal(is, "LABA (RUGI) BERSIH")
	if v := stmtVal(bs, domain.AccCurrentProfit); v != profit {
		t.Fatalf("AK6 laba neraca %d vs laba rugi %d", v, profit)
	}
	if v := stmtVal(is, "6-9100"); v != 400000 {
		t.Fatalf("AK5 beban penyusutan %d", v)
	}
	if v := stmtVal(is, domain.AccCashDiff); v != -500 {
		t.Fatalf("AK6 selisih kas %d", v)
	}
	ec := build("equity-changes", Options{Period: "year"})
	if end := cardVal(ec, "Modal akhir"); end != cardVal(bs, "Total ekuitas") {
		t.Fatalf("AK6 modal akhir %d vs neraca %d", end, cardVal(bs, "Total ekuitas"))
	}
	if cardVal(ec, "Modal awal") != op.Equity || cardVal(ec, "Laba bersih") != profit {
		t.Fatalf("AK6 perubahan ekuitas %+v", ec.Cards)
	}
	tb := build("trial-balance", Options{Period: "day"})
	if tb.Cards[2].Value != "Seimbang" {
		t.Fatalf("AK6 neraca saldo %+v", tb.Cards)
	}
	// Tahun berikutnya: laba & prive ditutup ke modal pemilik, neraca tetap seimbang.
	clock = time.Date(2027, 1, 5, 12, 0, 0, 0, time.Local)
	bs2 := build("balance-sheet", Options{Period: "day"})
	if bs2.Cards[3].Value != "Seimbang" || stmtVal(bs2, domain.AccDrawing) != 0 {
		t.Fatalf("AK6 tahun baru %+v", bs2.Cards)
	}
	// Tutup buku: catatan kas bertanggal sebelum tanggal kunci ditolak.
	tx(func(x *sql.Tx) error { return domain.SetLock(ctx, x, "2026-12-31", 1) })
	x, _ := conn.Begin()
	if _, err := domain.CreateCashTxn(ctx, x, domain.CashTxnInput{Direction: "out", CategoryID: cat("Air"), Amount: 1000, Source: "safe", Date: "2026-12-30", UserID: 1, App: "admin"}); err == nil {
		t.Fatal("AK7 tutup buku tidak menolak")
	}
	x.Rollback()
	if testing.Verbose() {
		for _, r := range []*Report{is, bs, ec, tb} {
			t.Log(r.Title, r.Period, r.Cards)
			for _, row := range r.Tables[0].Rows {
				t.Logf("  %-2v %-7v %-40v %v %v %v", row["_s"], row["code"], row["name"], row["amount"], row["debit"], row["credit"])
			}
		}
	}
	for _, r := range []*Report{bs, is, ec, tb} {
		if _, err := r.XLSX(); err != nil {
			t.Fatal(err)
		}
		if _, err := r.PDF(); err != nil {
			t.Fatal(err)
		}
	}
}
