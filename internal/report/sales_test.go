package report

import (
	"bytes"
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"

	"posmekar/internal/db"
	"posmekar/internal/domain"
)

// Kasus uji L1–L11 (docs/02-system/11 §8).
func TestSalesReportsL1toL11(t *testing.T) {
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
	ex(`INSERT INTO users (id, username, full_name, password_hash, role) VALUES (1, 'sri', 'Sri', 'x', 'kasir'), (2, 'budi', 'Budi', 'x', 'supervisi')`)
	ex(`INSERT INTO suppliers (id, name) VALUES (1, 'PT Sumber'), (2, 'CV Makmur')`)
	ex(`INSERT INTO categories (id, name) VALUES (1, 'Mi instan')`)
	prod := func(name string, cat any, price int64) (int64, int64) {
		p := ex(`INSERT INTO products (name, search_name, kind, track_stock, category_id) VALUES (?, lower(?), 'goods', 1, ?)`, name, name, cat)
		u := ex(`INSERT INTO product_units (product_id, name, factor, price, is_base) VALUES (?, 'pcs', 1, ?, 1)`, p, price)
		return p, u
	}
	indomie, indoU := prod("Indomie Goreng", 1, 3500)
	dusU := ex(`INSERT INTO product_units (product_id, name, factor, price) VALUES (?, 'dus', 40, 132000)`, indomie)
	ex(`INSERT INTO barcodes (code, unit_id) VALUES ('8990001', ?)`, dusU)
	sabun, sabunU := prod("Sabun", nil, 6000)
	teh, tehU := prod("Teh Botol", nil, 4000)
	recv := func(sup, pid, uid, qty, price int64) int64 {
		var id int64
		tx(func(x *sql.Tx) error {
			r, err := domain.CreateReceipt(ctx, x, domain.ReceiptInput{SupplierID: sup, Payment: "paid", UserID: 1,
				Items: []domain.ReceiptItemInput{{ProductID: pid, UnitID: uid, Qty: qty, UnitPrice: price}}})
			if r != nil {
				id = r.ReceiptID
			}
			return err
		})
		return id
	}
	r1 := recv(1, indomie, indoU, 100, 2800)
	r2 := recv(2, sabun, sabunU, 50, 4000)
	recv(2, teh, tehU, 10, 2000)
	ex(`UPDATE receipts SET created_at = '2026-12-05 09:00:00' WHERE id IN (?, ?)`, r1, r2)
	ex(`UPDATE receipts SET created_at = '2026-11-01 09:00:00' WHERE id = 3`)
	ex(`INSERT INTO members (id, name, phone) VALUES (1, 'Pak Joko', '0811')`)
	tx(func(x *sql.Tx) error { _, err := domain.OpenShift(ctx, x, 1, 1, 0); return err })
	tx(func(x *sql.Tx) error { _, err := domain.OpenShift(ctx, x, 2, 2, 0); return err })
	sell := func(at string, member *int64, method string, recvd int64, lines ...domain.CartLine) int64 {
		var id int64
		tx(func(x *sql.Tx) error {
			r, err := domain.CreateSale(ctx, x, domain.SaleInput{Lines: lines, MemberID: member, UserID: 1, StationID: 1, StationCode: "K1",
				Payment: domain.Payment{Method: method, CashReceived: recvd}})
			if r != nil {
				id = r.SaleID
			}
			return err
		})
		ex(`UPDATE sales SET created_at = ? WHERE id = ?`, at, id)
		return id
	}
	joko := int64(1)
	sell("2026-12-10 08:15:00", nil, "cash", 10500, domain.CartLine{UnitID: indoU, Qty: 3})
	sell("2026-12-10 10:20:00", &joko, "qris", 0, domain.CartLine{UnitID: dusU, Qty: 1})
	s3 := sell("2026-12-01 09:00:00", nil, "cash", 30000, domain.CartLine{UnitID: sabunU, Qty: 5})
	s4 := sell("2026-12-10 14:00:00", nil, "cash", 6000, domain.CartLine{UnitID: sabunU, Qty: 1})
	sell("2026-12-10 10:30:00", &joko, "cash", 6000, domain.CartLine{UnitID: sabunU, Qty: 1})
	s6 := sell("2026-12-10 10:40:00", &joko, "cash", 6000, domain.CartLine{UnitID: sabunU, Qty: 1})
	ex(`UPDATE sales SET payment_method = 'exchange' WHERE id = ?`, s6)
	ex(`UPDATE sale_payments SET method = 'exchange_credit' WHERE sale_id = ?`, s6)
	ex(`DELETE FROM cash_entries WHERE ref_table = 'sales' AND ref_id = ?`, s6) // penjualan tukar tidak membawa uang tunai
	tx(func(x *sql.Tx) error { _, err := domain.VoidSale(ctx, x, s4, "salah", 2, 2); return err })
	ex(`UPDATE sales SET voided_at = '2026-12-10 14:05:00' WHERE id = ?`, s4)
	var item int64
	_ = conn.QueryRow(`SELECT id FROM sale_items WHERE sale_id = ?`, s3).Scan(&item)
	tx(func(x *sql.Tx) error {
		_, err := domain.CreateReturn(ctx, x, domain.ReturnInput{SaleID: s3, Reason: "rusak", Settlement: "refund_cash", UserID: 1, StationID: 1, StationCode: "K1",
			Items: []domain.ReturnItemInput{{SaleItemID: item, Qty: 2, Condition: "sellable"}}})
		return err
	})
	ex(`UPDATE customer_returns SET created_at = '2026-12-03 11:00:00'`)
	ex(`UPDATE cash_entries SET created_at = (SELECT created_at FROM sales WHERE id = ref_id) WHERE ref_table = 'sales'`)
	ex(`UPDATE cash_entries SET created_at = '2026-12-03 11:00:00' WHERE ref_table = 'customer_returns'`)

	build := func(kind string, o Options) *Report {
		t.Helper()
		if o.Period == "" {
			o.Period, o.From, o.To = "range", "2026-12-01", "2026-12-15"
		}
		r, err := Build(ctx, conn, kind, o)
		if err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
		return r
	}
	rowOf := func(tb Table, name string) map[string]any {
		t.Helper()
		for _, r := range tb.Rows {
			if r["name"] == name {
				return r
			}
		}
		t.Fatalf("baris %q tidak ada di %v", name, tb.Rows)
		return nil
	}

	// L1
	ps := build("product-sales", Options{})
	r := rowOf(ps.Tables[0], "Indomie Goreng")
	if r["qty_text"] != "3 pcs · 1 dus" || i64(r["qty"]) != 43 || i64(r["net"]) != 142500 || i64(r["profit"]) != 22100 {
		t.Fatalf("L1 %v", r)
	}
	if m, _ := r["margin"].(float64); int(m*10+0.5) != 155 {
		t.Fatalf("L1 margin %v", r["margin"])
	}
	// L2
	if r := rowOf(build("product-sales", Options{From: "2026-12-01", To: "2026-12-02", Period: "range"}).Tables[0], "Sabun"); i64(r["qty"]) != 5 {
		t.Fatalf("L2 tgl 1-2: %v", r)
	}
	if r := rowOf(build("product-sales", Options{From: "2026-12-03", To: "2026-12-03", Period: "range"}).Tables[0], "Sabun"); i64(r["qty"]) != -2 {
		t.Fatalf("L2 tgl 3: %v", r)
	}
	// L3: Teh tidak pernah terjual, 10 x 2000 -> masuk laporan Stok Tidak Laku; Indomie terjual 9 hari lalu.
	if len(ps.Tables) != 1 {
		t.Fatalf("L3 product-sales tidak boleh berisi tabel barang tidak laku lagi: %d tabel", len(ps.Tables))
	}
	defer func(f func() time.Time) { domain.Now = f }(domain.Now)
	domain.Now = func() time.Time { return time.Date(2026, 12, 10, 12, 0, 0, 0, time.Local) }
	idle := build("stock-idle", Options{})
	if r := rowOf(idle.Tables[0], "Teh Botol"); i64(r["value"]) != 20000 || r["last_sold"] != "Belum pernah" {
		t.Fatalf("L3 %v", r)
	}
	for _, r := range idle.Tables[0].Rows {
		if r["name"] == "Indomie Goreng" {
			t.Fatalf("L3 Indomie terjual 30 hari terakhir, tidak boleh tampil")
		}
	}
	if idle.Filters["Tidak terjual sejak"] != "30 hari" || idle.PeriodKey != "now" {
		t.Fatalf("L3 filter %v", idle.Filters)
	}
	// L3b: 90 hari ke depan -> Indomie (terakhir terjual awal Desember) belum masuk; geser jam 100 hari -> masuk.
	domain.Now = func() time.Time { return time.Date(2027, 3, 20, 12, 0, 0, 0, time.Local) }
	if far := build("stock-idle", Options{Days: 90}); len(far.Tables[0].Rows) < 2 {
		t.Fatalf("L3b %v", far.Tables[0].Rows)
	}
	// L4: barcode dus -> hanya Indomie, semua satuan
	q := build("product-sales", Options{Q: "8990001"})
	if len(q.Tables) != 1 || len(q.Tables[0].Rows) != 1 || i64(q.Tables[0].Rows[0]["qty"]) != 43 || q.Filters["Pencarian"] != "8990001" {
		t.Fatalf("L4 %v %v", q.Tables[0].Rows, q.Filters)
	}
	cat := build("product-sales", Options{CategoryID: new(int64)})
	if len(cat.Tables[0].Rows) != 1 || cat.Tables[0].Rows[0]["name"] != "Sabun" || cat.Filters["Kategori"] != "Tanpa kategori" {
		t.Fatalf("filter tanpa kategori %v", cat.Tables[0].Rows)
	}
	// L5: urut laba naik, Excel mengikuti layar
	asc := build("product-sales", Options{Sort: "profit", Dir: "asc"})
	if len(asc.Tables[0].Rows) < 2 || i64(asc.Tables[0].Rows[0]["profit"]) > i64(asc.Tables[0].Rows[1]["profit"]) {
		t.Fatalf("L5 urutan %v", asc.Tables[0].Rows)
	}
	data, err := asc.XLSX()
	if err != nil {
		t.Fatal(err)
	}
	f, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	cells, _ := f.GetRows("Laporan")
	var firstName string
	for i, row := range cells {
		if len(row) > 0 && row[0] == "Barang" && i+1 < len(cells) {
			firstName = cells[i+1][0]
			break
		}
	}
	if firstName != asc.Tables[0].Rows[0]["name"] {
		t.Fatalf("L5 Excel urutan %q vs %v", firstName, asc.Tables[0].Rows[0]["name"])
	}
	if _, err := asc.PDF(); err != nil {
		t.Fatal(err)
	}
	// top-products tetap diterima (alias, urut jumlah)
	if tp := build("top-products", Options{}); tp.Kind != "product-sales" || tp.Tables[0].Rows[0]["name"] != "Indomie Goreng" {
		t.Fatalf("alias terlaris %v", tp.Tables[0].Rows)
	}
	// L6
	cs := build("sales-by-cashier", Options{})
	var budi map[string]any
	for _, r := range cs.Tables[0].Rows {
		if r["full_name"] == "Budi" {
			budi = r
		}
	}
	if budi == nil || i64(budi["void_count"]) != 1 || i64(budi["void_value"]) != 6000 {
		t.Fatalf("L6 %v", cs.Tables[0].Rows)
	}
	// L7
	h := build("sales-by-hour", Options{From: "2026-12-10", To: "2026-12-10", Period: "range"})
	var labels []string
	for _, r := range h.Tables[0].Rows {
		labels = append(labels, r["label"].(string))
	}
	if len(labels) != 3 || labels[1] != "09.00–09.59" || i64(h.Tables[0].Rows[1]["trx"]) != 0 || i64(h.Tables[0].Rows[2]["trx"]) != 2 || len(h.Charts) != 1 || len(h.Charts[0].Labels) != 3 {
		t.Fatalf("L7 %v charts=%v", h.Tables[0].Rows, h.Charts)
	}
	if _, err := h.XLSX(); err != nil {
		t.Fatal(err)
	}
	if _, err := h.PDF(); err != nil {
		t.Fatal(err)
	}
	// L8: Joko 2 kunjungan + 1 tukar barang; total = 132000 + 6000 + 6000 (penjualan tanpa PPN)
	mb := build("sales-by-member", Options{})
	var j map[string]any
	for _, r := range mb.Tables[0].Rows {
		if r["name"] == "Pak Joko" {
			j = r
		}
	}
	if j == nil || i64(j["visits"]) != 2 || i64(j["total"]) != 144000 || mb.Tables[0].Rows[len(mb.Tables[0].Rows)-1]["name"] != "Bukan member" {
		t.Fatalf("L8 %v", mb.Tables[0].Rows)
	}
	// L9: tunai 10.500 + 30.000 + 6.000 (s4) − 6.000 (batal) − 12.000 (retur) + 6.000 (s5) + 6.000 (s6 exchange_credit tidak tunai)
	bp := build("sales-by-payment", Options{})
	cards := map[string]any{}
	for _, c := range bp.Cards {
		cards[c.Label] = c.Value
	}
	if i64(cards["QRIS bersih"]) != 132000 || i64(cards["Tunai bersih"]) != 10500+30000+6000-6000-12000+6000 {
		t.Fatalf("L9 kartu %v", cards)
	}
	if len(bp.Tables) != 3 || len(bp.Tables[2].Rows) != 2 {
		t.Fatalf("L9 uang keluar %v", bp.Tables[2].Rows)
	}
	// L10
	rc := build("receipts", Options{SupplierID: new(int64)})
	_ = rc
	one := int64(1)
	rc = build("receipts", Options{SupplierID: &one})
	if len(rc.Tables[0].Rows) != 1 || len(rc.Tables[1].Rows) != 1 || rc.Tables[1].Rows[0]["supplier"] != "PT Sumber" || rc.Filters["Supplier"] != "PT Sumber" {
		t.Fatalf("L10 %v | %v", rc.Tables[0].Rows, rc.Tables[1].Rows)
	}
	all := build("receipts", Options{})
	if len(all.Tables[1].Rows) != 2 {
		t.Fatalf("L10 semua supplier %v", all.Tables[1].Rows)
	}
	cr := build("receipts", Options{CategoryID: &one})
	if len(cr.Tables) != 3 || len(cr.Tables[2].Rows) != 1 {
		t.Fatalf("receipts filter kategori %d tabel", len(cr.Tables))
	}
	// L11
	if ps.Period != "1 Desember 2026 – 15 Desember 2026" || ps.ToExcl != "2026-12-16" || ps.PeriodKey != "range" {
		t.Fatalf("L11 %q %q", ps.Period, ps.ToExcl)
	}
	if _, err := Build(ctx, conn, "sales-by-hour", Options{Period: "range", From: "2026-01-01", To: "2029-06-01"}); err == nil {
		t.Fatal("rentang > 3 tahun harus ditolak")
	}
}
