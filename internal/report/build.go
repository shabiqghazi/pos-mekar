package report

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"time"

	"posmekar/internal/domain"
)

type builder struct {
	ctx context.Context
	db  *sql.DB
	rep *Report
	opt Options
}

func (b *builder) maps(query string, args ...any) ([]map[string]any, error) {
	rows, err := b.db.QueryContext(b.ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols, _ := rows.Columns()
	out := []map[string]any{}
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		m := make(map[string]any, len(cols))
		for i, c := range cols {
			if bs, ok := vals[i].([]byte); ok {
				m[c] = string(bs)
			} else {
				m[c] = vals[i]
			}
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (b *builder) num(query string, args ...any) int64 {
	var n sql.NullInt64
	_ = b.db.QueryRowContext(b.ctx, query, args...).Scan(&n)
	return n.Int64
}

func i64(v any) int64 { n, _ := toInt(v); return n }

func str(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

// byMonth: laporan tahunan dirinci per bulan.
func (b *builder) byMonth() bool { return b.rep.PeriodKey == "year" }

// bucketExpr adalah ekspresi SQL pengelompokan untuk kolom waktu col.
func (b *builder) bucketExpr(col string) string {
	if b.byMonth() {
		return "substr(" + col + ",1,7)"
	}
	return "date(" + col + ")"
}

// buckets mengembalikan semua kunci periode (tanggal atau bulan) beserta labelnya.
func (b *builder) buckets() (keys []string, labels map[string]string) {
	labels = map[string]string{}
	from, _ := time.ParseInLocation("2006-01-02", b.rep.From, time.Local)
	to, _ := time.ParseInLocation("2006-01-02", b.rep.To, time.Local)
	if b.byMonth() {
		for d := from; !d.After(to); d = d.AddDate(0, 1, 0) {
			k := d.Format("2006-01")
			keys = append(keys, k)
			labels[k] = bulan[d.Month()] + " " + d.Format("2006")
		}
		return
	}
	for d := from; !d.After(to); d = d.AddDate(0, 0, 1) {
		k := d.Format("2006-01-02")
		keys = append(keys, k)
		labels[k] = hari[d.Weekday()][:3] + ", " + DateID(d)
	}
	return
}

// keyed menjalankan query bertipe (k, kolom...) dan mengindeks hasilnya per k.
func (b *builder) keyed(query string, args ...any) (map[string]map[string]any, error) {
	list, err := b.maps(query, args...)
	if err != nil {
		return nil, err
	}
	out := map[string]map[string]any{}
	for _, m := range list {
		out[str(m["k"])] = m
	}
	return out, nil
}

func sumCol(rows []map[string]any, key string) int64 {
	var t int64
	for _, r := range rows {
		t += i64(r[key])
	}
	return t
}

func pct(part, whole int64) float64 {
	if whole == 0 {
		return 0
	}
	return float64(part) * 100 / float64(whole)
}

// ---------- Penjualan ----------

func (b *builder) sales() error {
	from, to := b.rep.From, b.rep.To
	sales, err := b.keyed(`SELECT `+b.bucketExpr("created_at")+` AS k, COUNT(*) AS cnt, SUM(gross_total) AS gross, SUM(promo_discount) AS promo,
		SUM(member_discount) AS member, SUM(total) AS total, SUM(vat_amount) AS vat
		FROM sales WHERE status = 'completed' AND date(created_at) BETWEEN ? AND ? GROUP BY k`, from, to)
	if err != nil {
		return err
	}
	rets, err := b.keyed(`SELECT `+b.bucketExpr("r.created_at")+` AS k, COUNT(*) AS cnt, SUM(r.total) AS total,
		SUM((SELECT COALESCE(SUM(vat_amount),0) FROM customer_return_items WHERE return_id = r.id)) AS vat
		FROM customer_returns r WHERE date(r.created_at) BETWEEN ? AND ? GROUP BY k`, from, to)
	if err != nil {
		return err
	}
	pays, err := b.keyed(`SELECT `+b.bucketExpr("s.created_at")+` AS k,
		SUM(CASE WHEN p.method = 'cash' THEN p.amount ELSE 0 END) AS cash,
		SUM(CASE WHEN p.method = 'qris' THEN p.amount ELSE 0 END) AS qris,
		SUM(CASE WHEN p.method = 'transfer' THEN p.amount ELSE 0 END) AS transfer,
		SUM(CASE WHEN p.method = 'debt' THEN p.amount ELSE 0 END) AS debt,
		SUM(CASE WHEN p.method = 'exchange_credit' THEN p.amount ELSE 0 END) AS credit
		FROM sale_payments p JOIN sales s ON s.id = p.sale_id
		WHERE s.status = 'completed' AND date(s.created_at) BETWEEN ? AND ? GROUP BY k`, from, to)
	if err != nil {
		return err
	}
	// Pembulatan tunai bersih (SA 13 A.5): penjualan + pelunasan utang − refund retur.
	rnd := map[string]int64{}
	for _, q := range []struct {
		sql  string
		sign int64
	}{
		{`SELECT ` + b.bucketExpr("created_at") + ` AS k, SUM(cash_rounding) AS v FROM sales WHERE status = 'completed' AND date(created_at) BETWEEN ? AND ? GROUP BY k`, 1},
		{`SELECT ` + b.bucketExpr("created_at") + ` AS k, SUM(cash_rounding) AS v FROM debt_payments WHERE date(created_at) BETWEEN ? AND ? GROUP BY k`, 1},
		{`SELECT ` + b.bucketExpr("created_at") + ` AS k, SUM(cash_rounding) AS v FROM customer_returns WHERE date(created_at) BETWEEN ? AND ? GROUP BY k`, -1},
	} {
		m, err := b.keyed(q.sql, from, to)
		if err != nil {
			return err
		}
		for k, v := range m {
			rnd[k] += q.sign * i64(v["v"])
		}
	}
	keys, labels := b.buckets()
	rows := []map[string]any{}
	for _, k := range keys {
		s, r, p := sales[k], rets[k], pays[k]
		if s == nil && r == nil {
			if b.rep.PeriodKey != "day" {
				rows = append(rows, map[string]any{"date": labels[k], "count": int64(0), "gross": int64(0), "promo": int64(0), "member": int64(0),
					"returns": int64(0), "net": int64(0), "vat": int64(0), "received": int64(0), "cash": int64(0), "qris": int64(0), "transfer": int64(0), "debt": int64(0), "rounding": int64(0)})
			}
			continue
		}
		row := map[string]any{"date": labels[k], "count": i64(s["cnt"]), "gross": i64(s["gross"]), "promo": i64(s["promo"]), "member": i64(s["member"]),
			// Penjualan bersih tanpa PPN; retur dikurangkan terpisah (nilai tanpa PPN dan PPN-nya) (SA 09 §3).
			"returns": i64(r["total"]) - i64(r["vat"]), "net": (i64(s["total"]) - i64(s["vat"])) - (i64(r["total"]) - i64(r["vat"])),
			"vat": i64(s["vat"]) - i64(r["vat"]), "received": i64(s["total"]) - i64(r["total"]),
			"cash": i64(p["cash"]), "qris": i64(p["qris"]), "transfer": i64(p["transfer"]), "debt": i64(p["debt"]), "rounding": rnd[k]}
		rows = append(rows, row)
	}
	cols := []Column{{"date", "Tanggal", Text}, {"count", "Transaksi", Int}, {"gross", "Harga normal", Money}, {"promo", "Hemat promo", Money},
		{"member", "Diskon member", Money}, {"returns", "Retur", Money}, {"net", "Penjualan bersih", Money},
		{"vat", "PPN", Money}, {"received", "Total diterima", Money},
		{"cash", "Tunai", Money}, {"qris", "QRIS", Money}, {"transfer", "Transfer", Money}, {"debt", "Utang", Money}, {"rounding", "Pembulatan tunai", Money}}
	if b.byMonth() {
		cols[0].Label = "Bulan"
	}
	total := map[string]any{"date": "Total"}
	for _, c := range cols[1:] {
		total[c.Key] = sumCol(rows, c.Key)
	}
	if i64(total["rounding"]) == 0 { // pembulatan tidak dipakai: sembunyikan kolomnya
		cols = cols[:len(cols)-1]
	}
	net, cnt := i64(total["net"]), i64(total["count"])
	avg := int64(0)
	if cnt > 0 {
		avg = (net + i64(total["returns"])) / cnt
	}
	retCount := int64(0)
	for _, r := range rets {
		retCount += i64(r["cnt"])
	}
	b.rep.Cards = []Card{
		{Label: "Penjualan bersih", Value: net, Kind: Money},
		{Label: "Jumlah transaksi", Value: cnt, Kind: Int},
		{Label: "Rata-rata per transaksi", Value: avg, Kind: Money},
		{Label: "Retur", Value: i64(total["returns"]), Kind: Money, Note: Thousands(retCount) + " kali"},
	}
	// Donasi (SA 14): bukan pendapatan, tidak masuk penjualan/laba/PPN; bersih = dibuat − dibatalkan pada periode.
	don := b.num(`SELECT SUM(amount) FROM donations WHERE date(created_at) BETWEEN ? AND ?`, from, to) -
		b.num(`SELECT SUM(amount) FROM donations WHERE status = 'void' AND date(voided_at) BETWEEN ? AND ?`, from, to)
	if don != 0 {
		b.rep.Cards = append(b.rep.Cards, Card{Label: "Donasi terkumpul", Value: don, Kind: Money, Note: "bukan pendapatan toko, tidak masuk penjualan bersih"})
	}
	if tv := i64(total["vat"]); tv != 0 {
		b.rep.Cards = append(b.rep.Cards, Card{Label: "PPN penjualan", Value: tv, Kind: Money, Note: "tidak termasuk penjualan bersih"})
	} else {
		cols = append(cols[:7], cols[9:]...) // PPN tidak dipakai: sembunyikan kolom PPN dan Total diterima
	}
	b.rep.Tables = []Table{{Columns: cols, Rows: rows, Total: total}}
	// Rincian per jenis (SA 08 §4): dagangan (barang + racikan) dan pendapatan permainan koin.
	kinds, err := b.maps(`SELECT CASE WHEN x.kind = 'coin' THEN 'coin' ELSE 'goods' END AS k, SUM(x.qty) AS qty, SUM(x.net) AS net FROM (
			SELECT si.product_kind AS kind, si.qty AS qty, si.net AS net FROM sale_items si JOIN sales s ON s.id = si.sale_id
			WHERE s.status = 'completed' AND date(s.created_at) BETWEEN ? AND ?
			UNION ALL
			SELECT si.product_kind, -ri.qty, -(ri.amount - ri.vat_amount) FROM customer_return_items ri JOIN customer_returns r ON r.id = ri.return_id
			JOIN sale_items si ON si.id = ri.sale_item_id WHERE date(r.created_at) BETWEEN ? AND ?
		) x GROUP BY k`, from, to, from, to)
	if err != nil {
		return err
	}
	var goodsNet, coinNet, coinQty int64
	for _, k := range kinds {
		if k["k"] == "coin" {
			coinNet, coinQty = i64(k["net"]), i64(k["qty"])
		} else {
			goodsNet = i64(k["net"])
		}
	}
	b.rep.Tables = append(b.rep.Tables, Table{Title: "Rincian per jenis", Columns: []Column{{"label", "Jenis", Text}, {"qty", "Jumlah koin", Int}, {"value", "Penjualan bersih", Money}},
		Rows: []map[string]any{
			{"label": "Barang dagangan", "qty": nil, "value": goodsNet},
			{"label": "Pendapatan permainan koin", "qty": coinQty, "value": coinNet},
		}, Total: map[string]any{"label": "Total penjualan", "value": goodsNet + coinNet}})
	if coinNet != 0 {
		b.rep.Cards = append(b.rep.Cards, Card{Label: "Pendapatan permainan koin", Value: coinNet, Kind: Money, Note: Thousands(coinQty) + " koin"})
	}
	b.rep.Notes = []string{"Transaksi yang dibatalkan tidak dihitung. Retur dikurangkan pada tanggal retur.",
		"Penjualan hasil tukar barang tercatat sebagai penjualan; nilai barang yang ditukar masuk kolom Retur."}
	if c := sumColAll(pays, "credit"); c > 0 {
		b.rep.Notes = append(b.rep.Notes, "Rp"+Thousands(c)+" dibayar memakai nilai barang tukar (tidak masuk kolom cara bayar).")
	}
	return nil
}

func sumColAll(m map[string]map[string]any, key string) int64 {
	var t int64
	for _, r := range m {
		t += i64(r[key])
	}
	return t
}

// ---------- Laba kotor ----------

func (b *builder) grossProfit() error {
	from, to := b.rep.From, b.rep.To
	// Laba kotor dagangan: barang + racikan saja, koin di baris terpisah (SA 08 §4).
	sales, err := b.keyed(`SELECT `+b.bucketExpr("s.created_at")+` AS k, SUM(si.net) AS net, SUM(si.cogs) AS cogs
		FROM sale_items si JOIN sales s ON s.id = si.sale_id
		WHERE s.status = 'completed' AND si.product_kind IN ('goods','recipe') AND date(s.created_at) BETWEEN ? AND ? GROUP BY k`, from, to)
	if err != nil {
		return err
	}
	rets, err := b.keyed(`SELECT `+b.bucketExpr("r.created_at")+` AS k, SUM(ri.amount - ri.vat_amount) AS amount, SUM(ri.cogs) AS cogs
		FROM customer_return_items ri JOIN customer_returns r ON r.id = ri.return_id JOIN sale_items si ON si.id = ri.sale_item_id
		WHERE si.product_kind IN ('goods','recipe') AND date(r.created_at) BETWEEN ? AND ? GROUP BY k`, from, to)
	if err != nil {
		return err
	}
	keys, labels := b.buckets()
	rows := []map[string]any{}
	for _, k := range keys {
		s, r := sales[k], rets[k]
		if s == nil && r == nil && b.rep.PeriodKey == "day" {
			continue
		}
		net := i64(s["net"]) - i64(r["amount"])
		cogs := i64(s["cogs"]) - i64(r["cogs"])
		rows = append(rows, map[string]any{"date": labels[k], "net": net, "cogs": cogs, "profit": net - cogs, "margin": pct(net-cogs, net)})
	}
	cols := []Column{{"date", "Tanggal", Text}, {"net", "Penjualan bersih", Money}, {"cogs", "HPP", Money}, {"profit", "Laba kotor", Money}, {"margin", "Margin", Pct}}
	if b.byMonth() {
		cols[0].Label = "Bulan"
	}
	tNet, tCogs := sumCol(rows, "net"), sumCol(rows, "cogs")
	total := map[string]any{"date": "Total", "net": tNet, "cogs": tCogs, "profit": tNet - tCogs, "margin": pct(tNet-tCogs, tNet)}

	cats, err := b.grossByCategory()
	if err != nil {
		return err
	}
	loss := b.num(`SELECT -SUM(value) FROM stock_movements WHERE type = 'damage' AND date(created_at) BETWEEN ? AND ?`, from, to)
	noCogs := b.num(`SELECT SUM(si.net) FROM sale_items si JOIN sales s ON s.id = si.sale_id JOIN products p ON p.id = si.product_id
		WHERE s.status = 'completed' AND si.product_kind = 'goods' AND p.track_stock = 0 AND date(s.created_at) BETWEEN ? AND ?`, from, to)
	pending := b.num(`SELECT COUNT(DISTINCT product_id) FROM stock_consumptions WHERE pending = 1`)
	opened := b.num(`SELECT SUM(value) FROM ingredient_openings WHERE status = 'posted' AND date(created_at) BETWEEN ? AND ?`, from, to)
	coinRev := b.num(`SELECT SUM(si.net) FROM sale_items si JOIN sales s ON s.id = si.sale_id
		WHERE s.status = 'completed' AND si.product_kind = 'coin' AND date(s.created_at) BETWEEN ? AND ?`, from, to) -
		b.num(`SELECT SUM(ri.amount - ri.vat_amount) FROM customer_return_items ri JOIN customer_returns r ON r.id = ri.return_id
		JOIN sale_items si ON si.id = ri.sale_item_id WHERE si.product_kind = 'coin' AND date(r.created_at) BETWEEN ? AND ?`, from, to)
	gameCost := b.num(`SELECT SUM(ri.net_total) FROM receipt_items ri JOIN receipts r ON r.id = ri.receipt_id JOIN products p ON p.id = ri.product_id
		WHERE p.kind = 'coin' AND r.kind = 'purchase' AND r.status = 'posted' AND date(r.created_at) BETWEEN ? AND ?`, from, to)

	b.rep.Cards = []Card{
		{Label: "Penjualan dagangan", Value: tNet, Kind: Money},
		{Label: "HPP", Value: tCogs, Kind: Money},
		{Label: "Laba kotor dagangan", Value: tNet - tCogs, Kind: Money},
		{Label: "Margin", Value: pct(tNet-tCogs, tNet), Kind: Pct},
	}
	if coinRev != 0 || gameCost != 0 {
		b.rep.Cards = append(b.rep.Cards, Card{Label: "Hasil bersih permainan", Value: coinRev - gameCost, Kind: Money, Note: "pendapatan koin − biaya permainan"})
	}
	other := []map[string]any{
		{"label": "Biaya bahan racikan (dibuka)", "value": opened},
		{"label": "Pendapatan permainan koin", "value": coinRev},
		{"label": "Biaya permainan (pembelian koin)", "value": gameCost},
		{"label": "Kerugian barang keluar (rusak/hilang/kedaluwarsa, termasuk retur racikan)", "value": loss},
		{"label": "Penjualan tanpa HPP (barang harga diisi kasir)", "value": noCogs},
	}
	b.rep.Tables = []Table{
		{Columns: cols, Rows: rows, Total: total},
		{Title: "Per kategori", Columns: []Column{{"category", "Kategori", Text}, {"net", "Penjualan bersih", Money}, {"cogs", "HPP", Money},
			{"profit", "Laba kotor", Money}, {"margin", "Margin", Pct}}, Rows: cats},
		{Title: "Lain-lain", Columns: []Column{{"label", "Keterangan", Text}, {"value", "Nilai", Money}}, Rows: other},
	}
	b.rep.Notes = []string{"Angka bisa berubah jika ada koreksi harga beli dari barang datang yang diinput belakangan.",
		"Penjualan dihitung tanpa PPN. HPP memakai harga beli setelah diskon nota dan PPN pembelian."}
	if pending > 0 {
		b.rep.Notes = append(b.rep.Notes, Thousands(pending)+" barang masih memakai harga beli sementara karena stoknya minus saat terjual.")
	}
	return nil
}

// grossByCategory: laba kotor dagangan (barang + racikan) per kategori barang, setelah retur.
func (b *builder) grossByCategory() ([]map[string]any, error) {
	from, to := b.rep.From, b.rep.To
	cats, err := b.maps(`SELECT COALESCE(c.name, 'Tanpa kategori') AS category,
		SUM(x.net) AS net, SUM(x.cogs) AS cogs FROM (
			SELECT si.product_id, si.net, si.cogs FROM sale_items si JOIN sales s ON s.id = si.sale_id
			WHERE s.status = 'completed' AND si.product_kind IN ('goods','recipe') AND date(s.created_at) BETWEEN ? AND ?
			UNION ALL
			SELECT si.product_id, -(ri.amount - ri.vat_amount), -ri.cogs FROM customer_return_items ri JOIN customer_returns r ON r.id = ri.return_id
			JOIN sale_items si ON si.id = ri.sale_item_id WHERE si.product_kind IN ('goods','recipe') AND date(r.created_at) BETWEEN ? AND ?
		) x LEFT JOIN products p ON p.id = x.product_id LEFT JOIN categories c ON c.id = p.category_id
		GROUP BY category ORDER BY SUM(x.net) - SUM(x.cogs) DESC`, from, to, from, to)
	if err != nil {
		return nil, err
	}
	for _, c := range cats {
		n, g := i64(c["net"]), i64(c["cogs"])
		c["net"], c["cogs"], c["profit"], c["margin"] = n, g, n-g, pct(n-g, n)
	}
	return cats, nil
}

// ---------- Stok ----------

// StockText menulis stok satuan dasar dengan satuan terbesar, mis. "2 dus 5 pcs".
func StockText(qty int64, base, big string, factor int64) string {
	if factor <= 1 || big == "" || qty < factor && qty > -factor {
		return Thousands(qty) + " " + base
	}
	neg := qty < 0
	if neg {
		qty = -qty
	}
	s := Thousands(qty/factor) + " " + big
	if r := qty % factor; r > 0 {
		s += " " + Thousands(r) + " " + base
	}
	if neg {
		s = "-" + s
	}
	return s
}

func (b *builder) stock() error {
	list, err := b.maps(`SELECT p.id, p.name, COALESCE(c.name,'') AS category, p.stock_qty, p.base_unit, p.min_stock,
		COALESCE(p.last_cost_c, p.ref_cost_c) AS cost_c,
		(SELECT COALESCE(SUM(qty_remaining * unit_cost_c),0) FROM stock_batches WHERE product_id = p.id AND qty_remaining > 0) AS value_c,
		(SELECT name FROM product_units WHERE product_id = p.id AND active = 1 ORDER BY factor DESC LIMIT 1) AS big_unit,
		(SELECT factor FROM product_units WHERE product_id = p.id AND active = 1 ORDER BY factor DESC LIMIT 1) AS big_factor
		FROM products p LEFT JOIN categories c ON c.id = p.category_id
		WHERE p.track_stock = 1 AND p.kind = 'goods' AND (p.active = 1 OR p.stock_qty <> 0) AND `+recProdMatch+`
		ORDER BY CASE WHEN p.stock_qty < 0 THEN 0 WHEN p.min_stock IS NOT NULL AND p.stock_qty <= p.min_stock THEN 1 ELSE 2 END, p.name`,
		sql.Named("category_id", b.catArg()), sql.Named("q", b.qArg()))
	if err != nil {
		return err
	}
	if t := b.categoryFilterText(); t != "" {
		b.rep.Filters["Kategori"] = t
	}
	if b.opt.Q != "" {
		b.rep.Filters["Pencarian"] = b.opt.Q
	}
	var totalValue, low, neg int64
	rows := make([]map[string]any, 0, len(list))
	for _, p := range list {
		qty := i64(p["stock_qty"])
		status := "Aman"
		switch {
		case qty < 0:
			status = "Minus"
			neg++
		case qty == 0:
			status = "Habis"
			low++
		case p["min_stock"] != nil && qty <= i64(p["min_stock"]):
			status = "Menipis"
			low++
		}
		value := (i64(p["value_c"]) + 50) / 100
		totalValue += value
		rows = append(rows, map[string]any{"name": p["name"], "category": p["category"], "qty": qty, "base_unit": p["base_unit"],
			"qty_text":  StockText(qty, str(p["base_unit"]), str(p["big_unit"]), i64(p["big_factor"])),
			"last_cost": (i64(p["cost_c"]) + 50) / 100, "value": value, "status": status, "product_id": p["id"]})
	}
	b.rep.Cards = []Card{
		{Label: "Nilai stok", Value: totalValue, Kind: Money},
		{Label: "Jumlah barang", Value: int64(len(rows)), Kind: Int},
		{Label: "Stok menipis/habis", Value: low, Kind: Int},
		{Label: "Stok minus", Value: neg, Kind: Int},
	}
	b.rep.Tables = []Table{{Columns: []Column{{"name", "Barang", Text}, {"category", "Kategori", Text}, {"qty", "Stok (satuan dasar)", Int},
		{"base_unit", "Satuan", Text}, {"qty_text", "Stok", Text}, {"last_cost", "Harga beli terakhir", Money}, {"value", "Nilai (FIFO)", Money}, {"status", "Status", Text}},
		Rows: rows, Total: map[string]any{"name": "Total", "value": totalValue}}}
	b.rep.Notes = []string{"Nilai stok = sisa tiap kedatangan × harga belinya (FIFO). Barang dengan harga diisi kasir tidak dilacak stoknya. Racikan tidak punya stok."}
	// Koin permainan (SA 08 §4): jumlah saat ini, hitung terakhir, dan riwayat hitung.
	coins, err := b.maps(`SELECT p.name, p.stock_qty AS qty,
		(SELECT created_at FROM coin_counts WHERE product_id = p.id ORDER BY id DESC LIMIT 1) AS last_at,
		(SELECT lost_qty FROM coin_counts WHERE product_id = p.id ORDER BY id DESC LIMIT 1) AS last_lost
		FROM products p WHERE p.kind = 'coin' AND (p.active = 1 OR p.stock_qty <> 0) ORDER BY p.name`)
	if err != nil {
		return err
	}
	if len(coins) > 0 {
		for _, c := range coins {
			if c["last_at"] == nil {
				c["last_at"] = "Belum pernah"
			}
			c["last_text"] = lostText(c["last_lost"])
			delete(c, "last_lost")
		}
		hist, err := b.maps(`SELECT c.created_at AS at, p.name, COALESCE(u.full_name,'') AS user, c.system_qty, c.counted_qty, c.lost_qty
			FROM coin_counts c JOIN products p ON p.id = c.product_id LEFT JOIN users u ON u.id = c.user_id ORDER BY c.id DESC LIMIT 50`)
		if err != nil {
			return err
		}
		for _, h := range hist {
			h["lost_text"] = lostText(h["lost_qty"])
		}
		b.rep.Tables = append(b.rep.Tables,
			Table{Title: "Koin permainan", Columns: []Column{{"name", "Koin", Text}, {"qty", "Jumlah saat ini", Int}, {"last_at", "Hitung terakhir", Text}, {"last_text", "Hasil hitung terakhir", Text}}, Rows: coins},
			Table{Title: "Riwayat hitung koin", Columns: []Column{{"at", "Tanggal", Text}, {"name", "Koin", Text}, {"user", "Petugas", Text}, {"system_qty", "Di aplikasi", Int},
				{"counted_qty", "Hasil hitung", Int}, {"lost_text", "Koin hilang", Text}}, Rows: hist})
	}
	return nil
}

// ---------- Utang pembeli ----------

func (b *builder) customerDebts() error {
	people, err := b.maps(`SELECT MIN(d.customer_name) AS name, MAX(COALESCE(d.phone,'')) AS phone, COUNT(*) AS count, SUM(d.amount) AS amount,
		CAST(MAX(julianday(date('now','localtime')) - julianday(date(d.created_at))) AS INTEGER) AS age
		FROM customer_debts d WHERE d.status = 'open'
		GROUP BY lower(d.customer_name), COALESCE(d.phone,'') ORDER BY amount DESC`)
	if err != nil {
		return err
	}
	trx, err := b.maps(`SELECT d.created_at AS at, s.number, d.customer_name AS name, d.original, d.amount,
		CAST(julianday(date('now','localtime')) - julianday(date(d.created_at)) AS INTEGER) AS age
		FROM customer_debts d JOIN sales s ON s.id = d.sale_id WHERE d.status = 'open' ORDER BY d.created_at`)
	if err != nil {
		return err
	}
	total := sumCol(people, "amount")
	b.rep.Cards = []Card{{Label: "Total belum lunas", Value: total, Kind: Money}, {Label: "Jumlah pengutang", Value: int64(len(people)), Kind: Int}}
	b.rep.Tables = []Table{
		{Title: "Per pengutang", Columns: []Column{{"name", "Nama", Text}, {"phone", "HP", Text}, {"count", "Transaksi", Int}, {"amount", "Sisa utang", Money}, {"age", "Umur terlama (hari)", Int}},
			Rows: people, Total: map[string]any{"name": "Total", "amount": total}},
		{Title: "Per transaksi", Columns: []Column{{"at", "Waktu", Text}, {"number", "No. struk", Text}, {"name", "Nama", Text}, {"original", "Utang awal", Money}, {"amount", "Sisa", Money}, {"age", "Umur (hari)", Int}},
			Rows: trx},
	}
	return nil
}

// ---------- Utang supplier ----------

func (b *builder) supplierDebts() error {
	rows, err := b.maps(`SELECT * FROM (SELECT sp.name AS supplier, r.number, COALESCE(r.invoice_no,'') AS invoice_no, COALESCE(r.invoice_date,'') AS invoice_date,
		COALESCE(r.due_date,'') AS due_date, r.total,
		COALESCE((SELECT SUM(amount) FROM supplier_payments WHERE receipt_id = r.id),0) AS paid
		FROM receipts r JOIN suppliers sp ON sp.id = r.supplier_id
		WHERE r.kind = 'purchase' AND r.payment = 'credit' AND r.status = 'posted') WHERE total > paid
		ORDER BY CASE WHEN due_date = '' THEN 1 ELSE 0 END, due_date, supplier`)
	if err != nil {
		return err
	}
	now := domain.Now()
	today := now.Format("2006-01-02")
	off := (int(now.Weekday()) + 6) % 7
	weekEnd := now.AddDate(0, 0, 6-off).Format("2006-01-02")
	var total, dueWeek, overdue int64
	for _, r := range rows {
		rest := i64(r["total"]) - i64(r["paid"])
		r["rest"] = rest
		total += rest
		due := str(r["due_date"])
		r["status"] = ""
		switch {
		case due != "" && due < today:
			overdue += rest
			r["status"] = "Lewat jatuh tempo"
		case due != "" && due <= weekEnd:
			dueWeek += rest
			r["status"] = "Jatuh tempo minggu ini"
		}
	}
	b.rep.Cards = []Card{{Label: "Total utang", Value: total, Kind: Money}, {Label: "Jatuh tempo minggu ini", Value: dueWeek, Kind: Money},
		{Label: "Lewat jatuh tempo", Value: overdue, Kind: Money}}
	b.rep.Tables = []Table{{Columns: []Column{{"supplier", "Supplier", Text}, {"number", "No. barang datang", Text}, {"invoice_no", "No. nota", Text},
		{"invoice_date", "Tgl nota", Text}, {"due_date", "Jatuh tempo", Text}, {"total", "Total", Money}, {"paid", "Dibayar", Money}, {"rest", "Sisa", Money}, {"status", "Keterangan", Text}},
		Rows: rows, Total: map[string]any{"supplier": "Total", "total": sumCol(rows, "total"), "paid": sumCol(rows, "paid"), "rest": total}}}
	return nil
}

// ---------- Rekap shift ----------

func (b *builder) shifts() error {
	list, err := b.maps(`SELECT sh.id, sh.status, sh.summary, sh.opened_at, sh.closed_at, sh.opening_cash, st.name AS station, u.full_name AS cashier
		FROM shifts sh JOIN stations st ON st.id = sh.station_id JOIN users u ON u.id = sh.user_id
		WHERE date(sh.opened_at) BETWEEN ? AND ? ORDER BY sh.opened_at`, b.rep.From, b.rep.To)
	if err != nil {
		return err
	}
	rows := []map[string]any{}
	var diffTotal, diffCount int64
	for _, s := range list {
		row := map[string]any{"station": s["station"], "cashier": s["cashier"], "opened_at": s["opened_at"], "closed_at": s["closed_at"],
			"opening_cash": i64(s["opening_cash"])}
		if s["status"] == "open" {
			row["note"] = "Masih buka"
			rows = append(rows, row)
			continue
		}
		var sum domain.ShiftSummary
		_ = json.Unmarshal([]byte(str(s["summary"])), &sum)
		row["sales_count"] = sum.SalesCount
		row["sales_total"] = sum.SalesTotal
		row["cash_sales"] = sum.CashSales
		row["cash_debt"] = sum.CashDebtPayment
		row["cash_refunds"] = sum.CashRefunds
		row["donation"] = sum.Donation
		row["cash_in"] = sum.CashIn
		row["cash_out"] = sum.CashOut
		row["expected"] = sum.ExpectedCash
		row["counted"] = sum.CountedCash
		row["diff"] = sum.CashDiff
		row["qris"] = sum.Qris
		row["transfer"] = sum.Transfer
		row["new_debt"] = sum.NewDebt
		notes := []string{}
		if sum.Forced {
			notes = append(notes, "Tutup paksa oleh "+sum.ClosedBy)
		}
		if sum.FirstCountedCash != nil && *sum.FirstCountedCash != sum.CountedCash {
			notes = append(notes, "Hitungan pertama Rp"+Thousands(*sum.FirstCountedCash)+", diubah jadi Rp"+Thousands(sum.CountedCash))
		}
		if sum.Note != "" {
			notes = append(notes, sum.Note)
		}
		row["note"] = strings.Join(notes, "; ")
		diffTotal += sum.CashDiff
		if sum.CashDiff != 0 {
			diffCount++
		}
		rows = append(rows, row)
	}
	cols := []Column{{"station", "Meja", Text}, {"cashier", "Kasir", Text}, {"opened_at", "Buka", Text}, {"closed_at", "Tutup", Text},
		{"sales_count", "Transaksi", Int}, {"sales_total", "Penjualan", Money}, {"opening_cash", "Modal", Money}, {"cash_sales", "Tunai jual", Money},
		{"cash_debt", "Tunai pelunasan", Money}, {"cash_refunds", "Tunai keluar", Money}, {"donation", "Donasi", Money}, {"cash_in", "Kas masuk lain", Money}, {"cash_out", "Kas keluar laci", Money}, {"expected", "Seharusnya", Money}, {"counted", "Dihitung", Money},
		{"diff", "Selisih", Money}, {"qris", "QRIS", Money}, {"transfer", "Transfer", Money}, {"new_debt", "Utang baru", Money}, {"note", "Keterangan", Text}}
	total := map[string]any{"station": "Total"}
	for _, k := range []string{"sales_count", "sales_total", "cash_sales", "cash_debt", "cash_refunds", "donation", "cash_in", "cash_out", "diff", "qris", "transfer", "new_debt"} {
		total[k] = sumCol(rows, k)
	}
	b.rep.Cards = []Card{{Label: "Jumlah shift", Value: int64(len(rows)), Kind: Int},
		{Label: "Total selisih kas", Value: diffTotal, Kind: Money, Note: Thousands(diffCount) + " shift ada selisih"}}
	b.rep.Tables = []Table{{Columns: cols, Rows: rows, Total: total}}
	b.rep.Notes = []string{"Selisih = dihitung − seharusnya. Minus berarti uang kurang."}
	return nil
}

// ---------- Batal & retur ----------

// VoidsReturnsSQL menggabungkan pembatalan dan retur (4 parameter tanggal: from, to, from, to).
const VoidsReturnsSQL = `SELECT * FROM (
	SELECT 'void' AS kind, s.voided_at AS at, s.number, NULL AS return_number, u.full_name AS cashier, st.name AS station, s.total AS amount,
		s.void_reason AS reason, s.payment_method AS detail, s.id AS sale_id,
		(SELECT group_concat(name || ' ×' || CASE WHEN open_price = 1 AND price_per > 1 THEN replace(printf('%g', qty * 1.0 / price_per), '.', ',') || ' ' || unit_name ELSE qty END, '; ') FROM sale_items WHERE sale_id = s.id) AS items, NULL AS conditions
	FROM sales s JOIN users u ON u.id = s.voided_by JOIN stations st ON st.id = s.station_id
	WHERE s.status = 'void' AND date(s.voided_at) BETWEEN ? AND ?
	UNION ALL
	SELECT CASE WHEN r.settlement = 'exchange' THEN 'exchange' ELSE 'return' END, r.created_at, s.number, r.number, u.full_name, st.name, r.total,
		r.reason, r.settlement, s.id,
		(SELECT group_concat(si.name || ' ×' || CASE WHEN si.open_price = 1 AND si.price_per > 1 THEN replace(printf('%g', ri.qty * 1.0 / si.price_per), '.', ',') || ' ' || si.unit_name ELSE ri.qty END, '; ') FROM customer_return_items ri JOIN sale_items si ON si.id = ri.sale_item_id WHERE ri.return_id = r.id),
		(SELECT group_concat(DISTINCT ri.condition) FROM customer_return_items ri WHERE ri.return_id = r.id)
	FROM customer_returns r JOIN sales s ON s.id = r.sale_id JOIN users u ON u.id = r.user_id JOIN stations st ON st.id = r.station_id
	WHERE date(r.created_at) BETWEEN ? AND ?
)`

var kindLabel = map[string]string{"void": "Batal", "return": "Retur", "exchange": "Tukar"}
var condLabel = map[string]string{"sellable": "layak jual", "damaged": "rusak"}

func (b *builder) voidsReturns() error {
	rows, err := b.maps(VoidsReturnsSQL+` ORDER BY at`, b.rep.From, b.rep.To, b.rep.From, b.rep.To)
	if err != nil {
		return err
	}
	var voids, rets, vVal, rVal int64
	for _, r := range rows {
		k := str(r["kind"])
		if k == "void" {
			voids++
			vVal += i64(r["amount"])
		} else {
			rets++
			rVal += i64(r["amount"])
		}
		r["kind_label"] = kindLabel[k]
		conds := []string{}
		for _, c := range strings.Split(str(r["conditions"]), ",") {
			if l := condLabel[c]; l != "" {
				conds = append(conds, l)
			}
		}
		r["condition_label"] = strings.Join(conds, ", ")
	}
	b.rep.Cards = []Card{{Label: "Pembatalan", Value: vVal, Kind: Money, Note: Thousands(voids) + " transaksi"},
		{Label: "Retur & tukar", Value: rVal, Kind: Money, Note: Thousands(rets) + " kali"}}
	b.rep.Tables = []Table{{Columns: []Column{{"at", "Waktu", Text}, {"kind_label", "Jenis", Text}, {"cashier", "Kasir", Text}, {"station", "Meja", Text},
		{"number", "No. struk", Text}, {"items", "Barang", Text}, {"amount", "Nilai", Money}, {"reason", "Alasan", Text}, {"condition_label", "Kondisi", Text}},
		Rows: rows, Total: map[string]any{"at": "Total", "amount": vVal + rVal}}}
	return nil
}

// ---------- Barang keluar ----------

func (b *builder) stockOut() error {
	rows, err := b.maps(`SELECT m.created_at AS at, p.name, -m.qty_change AS qty, p.base_unit, COALESCE(m.reason,'') AS reason, -m.value AS value,
		COALESCE(u.full_name,'') AS user
		FROM stock_movements m JOIN products p ON p.id = m.product_id LEFT JOIN users u ON u.id = m.user_id
		WHERE m.type = 'damage' AND date(m.created_at) BETWEEN ? AND ? ORDER BY m.created_at`, b.rep.From, b.rep.To)
	if err != nil {
		return err
	}
	total := sumCol(rows, "value")
	b.rep.Cards = []Card{{Label: "Nilai kerugian", Value: total, Kind: Money}, {Label: "Jumlah catatan", Value: int64(len(rows)), Kind: Int}}
	b.rep.Tables = []Table{{Columns: []Column{{"at", "Waktu", Text}, {"name", "Barang", Text}, {"qty", "Jumlah", Int}, {"base_unit", "Satuan", Text},
		{"reason", "Alasan", Text}, {"value", "Nilai (harga beli)", Money}, {"user", "Petugas", Text}},
		Rows: rows, Total: map[string]any{"at": "Total", "value": total}}}
	return nil
}

// ---------- Barang datang ----------

func (b *builder) receipts() error {
	rows, err := b.maps(`SELECT r.created_at AS at, r.number, COALESCE(sp.name,'') AS supplier, COALESCE(r.invoice_no,'') AS invoice_no,
		(SELECT COUNT(*) FROM receipt_items WHERE receipt_id = r.id) AS items, r.subtotal, r.discount_amount, r.vat_amount, r.other_cost_supplier, r.total, r.other_cost_other, r.inventory_total,
		(SELECT GROUP_CONCAT(description || ' Rp' || amount || CASE WHEN billed_to = 'other' THEN ' (pihak lain' || COALESCE(', ' || payee, '') || ')' ELSE '' END, '; ')
			FROM receipt_costs WHERE receipt_id = r.id) AS costs,
		(SELECT SUM(ri.net_total) FROM receipt_items ri JOIN products p ON p.id = ri.product_id WHERE ri.receipt_id = r.id AND p.kind = 'coin') AS coin_total,
		CASE r.payment WHEN 'credit' THEN 'Tempo' ELSE 'Lunas' END AS payment, COALESCE(r.due_date,'') AS due_date, COALESCE(u.full_name,'') AS user
		FROM receipts r LEFT JOIN suppliers sp ON sp.id = r.supplier_id LEFT JOIN users u ON u.id = r.user_id
		WHERE r.kind = 'purchase' AND r.status = 'posted' AND r.created_at >= :from AND r.created_at < :to_excl
		AND (:supplier_id IS NULL OR r.supplier_id = :supplier_id)
		AND ((:category_id IS NULL AND :q IS NULL) OR EXISTS (SELECT 1 FROM receipt_items ri2 JOIN products p ON p.id = ri2.product_id WHERE ri2.receipt_id = r.id AND `+recProdMatch+`))
		ORDER BY r.created_at`, b.recArgs()...)
	if err != nil {
		return err
	}
	total := sumCol(rows, "total")
	var credit int64
	for _, r := range rows {
		if r["payment"] == "Tempo" {
			credit += i64(r["total"])
		}
	}
	var game int64
	for _, r := range rows {
		var notes []string
		if c, ok := r["costs"].(string); ok && c != "" {
			notes = append(notes, "Biaya: "+costText(c))
		}
		if c := i64(r["coin_total"]); c > 0 {
			game += c
			notes = append(notes, "Biaya permainan Rp"+Thousands(c))
		}
		r["note"] = strings.Join(notes, " · ")
		delete(r, "coin_total")
		delete(r, "costs")
	}
	b.rep.Cards = []Card{{Label: "Total pembelian", Value: total, Kind: Money, Note: Thousands(int64(len(rows))) + " nota"},
		{Label: "Pembelian tempo", Value: credit, Kind: Money}}
	if game > 0 {
		b.rep.Cards = append(b.rep.Cards, Card{Label: "Biaya permainan", Value: game, Kind: Money, Note: "pembelian koin"})
	}
	b.rep.Tables = []Table{{Columns: []Column{{"at", "Waktu", Text}, {"number", "No.", Text}, {"supplier", "Supplier", Text}, {"invoice_no", "No. nota", Text},
		{"items", "Jenis barang", Int}, {"subtotal", "Subtotal", Money}, {"discount_amount", "Diskon nota", Money}, {"vat_amount", "PPN", Money}, {"other_cost_supplier", "Biaya ditagih supplier", Money}, {"total", "Total tagihan", Money},
		{"other_cost_other", "Biaya pihak lain", Money}, {"inventory_total", "Nilai masuk stok", Money}, {"payment", "Bayar", Text}, {"due_date", "Jatuh tempo", Text}, {"user", "Petugas", Text}, {"note", "Keterangan", Text}},
		Rows: rows, Total: map[string]any{"at": "Total", "subtotal": sumCol(rows, "subtotal"), "discount_amount": sumCol(rows, "discount_amount"),
			"vat_amount": sumCol(rows, "vat_amount"), "other_cost_supplier": sumCol(rows, "other_cost_supplier"), "total": total,
			"other_cost_other": sumCol(rows, "other_cost_other"), "inventory_total": sumCol(rows, "inventory_total")}}}
	b.rep.Notes = []string{"Barang datang yang dibatalkan tidak dihitung."}
	return b.receiptsExtra()
}

// costText memformat angka di rincian biaya ("Ongkir Rp20000") jadi "Ongkir Rp20.000".
func costText(s string) string {
	var out strings.Builder
	for i := 0; i < len(s); i++ {
		out.WriteByte(s[i])
		if s[i] == 'p' && i > 0 && s[i-1] == 'R' {
			j := i + 1
			for j < len(s) && s[j] >= '0' && s[j] <= '9' {
				j++
			}
			if j > i+1 {
				var n int64
				for _, c := range s[i+1 : j] {
					n = n*10 + int64(c-'0')
				}
				out.WriteString(Thousands(n))
				i = j - 1
			}
		}
	}
	return out.String()
}

func lostText(v any) string {
	if v == nil {
		return "-"
	}
	n := i64(v)
	switch {
	case n > 0:
		return Thousands(n) + " koin hilang"
	case n < 0:
		return "Lebih " + Thousands(-n) + " koin"
	}
	return "Cocok"
}

// ---------- Buka bahan (SA 08 §4) ----------

func (b *builder) ingredientOpenings() error {
	rows, err := b.maps(`SELECT o.created_at AS at, o.number, p.name, o.qty, u.name AS unit, o.value, COALESCE(us.full_name,'') AS user,
		CASE o.app WHEN 'kasir' THEN 'Kasir ' || COALESCE(st.code,'') ELSE 'Admin' END AS source,
		CASE o.status WHEN 'posted' THEN 'Tercatat' ELSE 'Dibatalkan' END AS status, o.status AS st
		FROM ingredient_openings o JOIN products p ON p.id = o.product_id JOIN product_units u ON u.id = o.unit_id
		LEFT JOIN users us ON us.id = o.user_id LEFT JOIN stations st ON st.id = o.station_id
		WHERE date(o.created_at) BETWEEN ? AND ? ORDER BY o.created_at`, b.rep.From, b.rep.To)
	if err != nil {
		return err
	}
	var total, count int64
	for _, r := range rows {
		r["qty_text"] = Thousands(i64(r["qty"])) + " " + str(r["unit"])
		if r["st"] == "posted" {
			total += i64(r["value"])
			count++
		}
		delete(r, "st")
		delete(r, "qty")
		delete(r, "unit")
	}
	b.rep.Cards = []Card{{Label: "Biaya bahan racikan", Value: total, Kind: Money}, {Label: "Jumlah buka bahan", Value: count, Kind: Int}}
	b.rep.Tables = []Table{{Columns: []Column{{"at", "Waktu", Text}, {"number", "No.", Text}, {"name", "Barang", Text}, {"qty_text", "Jumlah", Text},
		{"value", "Nilai (harga beli)", Money}, {"user", "Petugas", Text}, {"source", "Dari", Text}, {"status", "Status", Text}},
		Rows: rows, Total: map[string]any{"at": "Total (tercatat)", "value": total}}}
	b.rep.Notes = []string{"Buka bahan yang dibatalkan tidak dihitung dalam total. Nilai bisa berubah jika stok minus dikoreksi oleh barang datang berikutnya."}
	return nil
}

// ---------- PPN keluaran (SA 09 §3) ----------

func (b *builder) vat() error {
	from, to := b.rep.From, b.rep.To
	sales, err := b.keyed(`SELECT `+b.bucketExpr("s.created_at")+` AS k,
		SUM(CASE WHEN si.vat_amount > 0 OR si.vat_rate_bp > 0 THEN si.net ELSE 0 END) AS base, SUM(si.vat_amount) AS vat
		FROM sale_items si JOIN sales s ON s.id = si.sale_id
		WHERE s.status = 'completed' AND date(s.created_at) BETWEEN ? AND ? GROUP BY k`, from, to)
	if err != nil {
		return err
	}
	rets, err := b.keyed(`SELECT `+b.bucketExpr("r.created_at")+` AS k, SUM(ri.amount - ri.vat_amount) AS base, SUM(ri.vat_amount) AS vat
		FROM customer_return_items ri JOIN customer_returns r ON r.id = ri.return_id JOIN sale_items si ON si.id = ri.sale_item_id
		WHERE (si.vat_amount > 0 OR si.vat_rate_bp > 0) AND date(r.created_at) BETWEEN ? AND ? GROUP BY k`, from, to)
	if err != nil {
		return err
	}
	keys, labels := b.buckets()
	rows := []map[string]any{}
	for _, k := range keys {
		s, r := sales[k], rets[k]
		if s == nil && r == nil && b.rep.PeriodKey == "day" {
			continue
		}
		rows = append(rows, map[string]any{"date": labels[k], "base": i64(s["base"]) - i64(r["base"]), "vat": i64(s["vat"]),
			"ret": -i64(r["vat"]), "net": i64(s["vat"]) - i64(r["vat"])})
	}
	cols := []Column{{"date", "Tanggal", Text}, {"base", "Dasar PPN", Money}, {"vat", "PPN penjualan", Money}, {"ret", "PPN retur", Money}, {"net", "PPN bersih", Money}}
	if b.byMonth() {
		cols[0].Label = "Bulan"
	}
	total := map[string]any{"date": "Total"}
	for _, c := range cols[1:] {
		total[c.Key] = sumCol(rows, c.Key)
	}
	b.rep.Cards = []Card{
		{Label: "PPN bersih", Value: i64(total["net"]), Kind: Money},
		{Label: "Dasar PPN", Value: i64(total["base"]), Kind: Money},
		{Label: "PPN dari retur", Value: i64(total["ret"]), Kind: Money},
	}
	b.rep.Tables = []Table{{Columns: cols, Rows: rows, Total: total}}
	b.rep.Notes = []string{"Hanya informasi untuk pemilik, bukan laporan pajak resmi.",
		"Retur mengembalikan PPN sesuai tarif saat pembelian. Transaksi yang dibatalkan tidak dihitung."}
	return nil
}

// recProdMatch: kecocokan barang dengan filter kategori dan pencarian (alias tabel products = p).
const recProdMatch = `(:category_id IS NULL OR COALESCE(p.category_id, 0) = :category_id)
	AND (:q IS NULL OR p.search_name LIKE '%' || lower(:q) || '%' OR p.code = :q
	     OR EXISTS (SELECT 1 FROM barcodes bc JOIN product_units pu ON pu.id = bc.unit_id WHERE pu.product_id = p.id AND bc.code = :q))`

func (b *builder) recArgs() []any {
	return b.rangeArgs(sql.Named("supplier_id", b.supArg()), sql.Named("category_id", b.catArg()), sql.Named("q", b.qArg()))
}

// receiptsExtra menambah tabel per supplier dan per barang, serta teks filter (docs/02-system/11 §3).
func (b *builder) receiptsExtra() error {
	if b.opt.SupplierID != nil {
		var n string
		_ = b.db.QueryRowContext(b.ctx, `SELECT name FROM suppliers WHERE id = ?`, *b.opt.SupplierID).Scan(&n)
		b.rep.Filters["Supplier"] = n
	}
	filtered := b.opt.CategoryID != nil || b.opt.Q != ""
	if t := b.categoryFilterText(); t != "" {
		b.rep.Filters["Kategori"] = t
	}
	if b.opt.Q != "" {
		b.rep.Filters["Pencarian"] = b.opt.Q
	}
	sup, err := b.maps(`SELECT sp.id AS supplier_id, sp.name AS supplier, COUNT(DISTINCT r.id) AS notes, SUM(ri.total) AS goods, SUM(ri.discount_alloc) AS discount,
		SUM(ri.vat_alloc) AS vat, SUM(ri.cost_alloc) AS other_cost, SUM(ri.net_total) AS inventory_value
		FROM receipts r JOIN suppliers sp ON sp.id = r.supplier_id JOIN receipt_items ri ON ri.receipt_id = r.id JOIN products p ON p.id = ri.product_id
		WHERE r.kind = 'purchase' AND r.status = 'posted' AND r.created_at >= :from AND r.created_at < :to_excl
		AND (:supplier_id IS NULL OR r.supplier_id = :supplier_id) AND `+recProdMatch+`
		GROUP BY sp.id ORDER BY inventory_value DESC`, b.recArgs()...)
	if err != nil {
		return err
	}
	title := "Per supplier"
	if filtered {
		title += " (hanya barang yang cocok dengan filter)"
	}
	tot := map[string]any{"supplier": "Total", "notes": sumCol(sup, "notes"), "goods": sumCol(sup, "goods"), "discount": sumCol(sup, "discount"), "vat": sumCol(sup, "vat"),
		"other_cost": sumCol(sup, "other_cost"), "inventory_value": sumCol(sup, "inventory_value")}
	tables := []Table{{Title: title, Columns: []Column{{"supplier", "Supplier", Text}, {"notes", "Nota", Int}, {"goods", "Nilai barang", Money}, {"discount", "Diskon nota", Money},
		{"vat", "PPN", Money}, {"other_cost", "Biaya lainnya", Money}, {"inventory_value", "Nilai masuk stok", Money}}, Rows: sup, Total: tot}}
	if filtered {
		items, err := b.maps(`SELECT r.created_at AS at, COALESCE(r.invoice_no, r.number) AS invoice_no, COALESCE(sp.name,'') AS supplier, p.name AS product,
			ri.qty || ' ' || COALESCE(pu.name, p.base_unit) AS qty_text, ri.unit_price, ri.net_total
			FROM receipts r JOIN receipt_items ri ON ri.receipt_id = r.id JOIN products p ON p.id = ri.product_id
			LEFT JOIN suppliers sp ON sp.id = r.supplier_id LEFT JOIN product_units pu ON pu.id = ri.unit_id
			WHERE r.kind = 'purchase' AND r.status = 'posted' AND r.created_at >= :from AND r.created_at < :to_excl
			AND (:supplier_id IS NULL OR r.supplier_id = :supplier_id) AND `+recProdMatch+` ORDER BY r.created_at, ri.id LIMIT 5000`, b.recArgs()...)
		if err != nil {
			return err
		}
		tables = append(tables, Table{Title: "Per barang", Columns: []Column{{"at", "Tanggal", Text}, {"invoice_no", "Nota", Text}, {"supplier", "Supplier", Text}, {"product", "Barang", Text},
			{"qty_text", "Jumlah", Text}, {"unit_price", "Harga beli", Money}, {"net_total", "Nilai masuk stok", Money}}, Rows: items,
			Total: map[string]any{"at": "Total", "net_total": sumCol(items, "net_total")}})
	}
	b.rep.Tables = append(b.rep.Tables, tables...)
	return nil
}
