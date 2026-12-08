package report

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"

	"posmekar/internal/db"
)

// Kasus uji T1–T4, T9 (docs/02-system/12 §7); T5–T8 diuji lewat API (httpapi).
func TestTransactionsReportT1toT4(t *testing.T) {
	conn, err := db.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := db.Migrate(conn); err != nil {
		t.Fatal(err)
	}
	ex := func(q string, a ...any) int64 {
		r, err := conn.Exec(q, a...)
		if err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		id, _ := r.LastInsertId()
		return id
	}
	ex(`INSERT INTO users (id, username, full_name, password_hash, role) VALUES (1, 'sri', 'Sri', 'x', 'kasir'), (2, 'budi', 'Budi', 'x', 'kasir')`)
	ex(`INSERT OR IGNORE INTO stations (id, code, name) VALUES (1, 'K1', 'Kasir 1')`)
	ex(`INSERT INTO shifts (id, station_id, user_id, opened_at, opening_cash, status, closed_at) VALUES (1, 1, 1, '2026-12-05 08:00:00', 0, 'closed', '2026-12-05 12:00:00')`)
	ex(`INSERT INTO shifts (id, station_id, user_id, opened_at, opening_cash) VALUES (2, 1, 2, '2026-12-05 12:00:00', 0)`)
	ex(`INSERT INTO members (id, name, phone) VALUES (1, 'Bu Ani', '08121234567')`)
	ins := func(num string, user int64, method, status string, total, vat int64, member any, mname any, debtor any, at string) int64 {
		return ex(`INSERT INTO sales (number, station_id, shift_id, user_id, member_id, member_name, gross_total, total, payment_method, debt_customer, status, vat_amount, created_at)
			VALUES (?, 1, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, num, user, user, member, mname, total, total, method, debtor, status, vat, at)
	}
	ins("K1-0001", 1, "cash", "completed", 10000, 0, nil, nil, nil, "2026-12-05 09:00:00")
	ins("K1-0002", 1, "qris", "void", 20000, 0, nil, nil, nil, "2026-12-05 09:10:00")
	debtSale := ins("K1-0003", 2, "debt", "completed", 30000, 0, nil, nil, "Pak Budi", "2026-12-05 09:20:00")
	ex(`INSERT INTO customer_debts (sale_id, customer_name, amount, original, status) VALUES (?, 'Pak Budi', 30000, 30000, 'open')`, debtSale)
	ex(`INSERT INTO customer_returns (number, sale_id, shift_id, station_id, user_id, reason, settlement, total, created_at) VALUES ('RT-1', ?, 2, 1, 2, 'rusak', 'reduce_debt', 5000, '2026-12-06 10:00:00')`, debtSale)
	ins("K1-0004", 2, "cash", "completed", 8000, 0, 1, "Bu Ani", nil, "2026-12-05 09:30:00")
	ctx := context.Background()
	build := func(opt Options) *Report {
		t.Helper()
		opt.Period, opt.Date = "day", "2026-12-05"
		r, err := Build(ctx, conn, "transactions", opt)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	// T1
	r := build(Options{})
	tb := r.Tables[0]
	if len(tb.Rows) != 4 {
		t.Fatalf("T1 rows = %d", len(tb.Rows))
	}
	state := map[string]string{}
	for _, row := range tb.Rows {
		state[str(row["number"])] = str(row["state_label"])
	}
	if state["K1-0001"] != "Selesai" || state["K1-0002"] != "Dibatalkan" || state["K1-0003"] != "Ada retur" {
		t.Fatalf("T1 status %v", state)
	}
	if got := i64(tb.Total["total"]); got != 10000+30000+8000 {
		t.Fatalf("T1 total = %d", got)
	}
	if got := i64(tb.Total["returned"]); got != 5000 {
		t.Fatalf("T1 retur = %d", got)
	}
	for _, row := range tb.Rows {
		if str(row["number"]) == "K1-0003" && i64(row["returned"]) != 5000 {
			t.Fatalf("T1 retur di baris utang = %v", row["returned"])
		}
	}
	// T2
	d := build(Options{Method: "debt"})
	if len(d.Tables[0].Rows) != 1 || str(d.Tables[0].Rows[0]["pay_label"]) != "Utang · belum lunas" || str(d.Tables[0].Rows[0]["who"]) != "Pak Budi (utang)" {
		t.Fatalf("T2 %v", d.Tables[0].Rows)
	}
	// T3
	if q := build(Options{Q: "0812"}); len(q.Tables[0].Rows) != 1 || str(q.Tables[0].Rows[0]["number"]) != "K1-0004" {
		t.Fatalf("T3 %v", q.Tables[0].Rows)
	}
	// filter kasir (T9 data)
	uid := int64(2)
	k := build(Options{UserID: &uid})
	if len(k.Tables[0].Rows) != 2 || k.Filters["Kasir"] != "Budi" {
		t.Fatalf("T9 %v %v", k.Tables[0].Rows, k.Filters)
	}
	if _, err := k.XLSX(); err != nil {
		t.Fatal(err)
	}
	// T4: 120 transaksi, halaman 3
	for i := 0; i < 120; i++ {
		ins(fmt.Sprintf("B-%03d", i), 1, "cash", "completed", 1000, 0, nil, nil, nil, "2026-12-05 11:00:00")
	}
	b := build(Options{State: "completed", Q: "B-"})
	if len(b.Tables[0].Rows) != 120 {
		t.Fatalf("T4 rows %d", len(b.Tables[0].Rows))
	}
	b.Paginate(map[string]int{"trx": 3}, 50)
	if bt := b.Tables[0]; len(bt.Rows) != 20 || bt.Page != 3 || bt.TotalRows != 120 || i64(bt.Total["total"]) != 120000 {
		t.Fatalf("T4 page %+v", bt)
	}
}
