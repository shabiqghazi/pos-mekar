package report

// Laporan Stok Tidak Laku (v1.2.0, docs/02-system/17 §8): barang yang masih ada stoknya
// tetapi tidak terjual sejak N hari. Menggantikan tabel "Barang tidak laku" di Penjualan per Barang.

import (
	"database/sql"
	"strconv"

	"posmekar/internal/domain"
)

const stockIdleSQL = `
SELECT p.id, p.name, COALESCE(c.name,'Tanpa kategori') AS category, p.stock_qty, p.base_unit,
       (SELECT COALESCE(SUM(b.qty_remaining * b.unit_cost_c), 0) FROM stock_batches b WHERE b.product_id = p.id AND b.qty_remaining > 0) AS value_c,
       (SELECT MAX(s.created_at) FROM sale_items si JOIN sales s ON s.id = si.sale_id
         WHERE si.product_id = p.id AND s.status = 'completed') AS last_sold,
       (SELECT MAX(r.created_at) FROM receipt_items ri JOIN receipts r ON r.id = ri.receipt_id
         WHERE ri.product_id = p.id AND r.status = 'posted') AS last_received,
       (SELECT name FROM product_units WHERE product_id = p.id AND active = 1 ORDER BY factor DESC LIMIT 1) AS big_unit,
       (SELECT factor FROM product_units WHERE product_id = p.id AND active = 1 ORDER BY factor DESC LIMIT 1) AS big_factor
FROM products p LEFT JOIN categories c ON c.id = p.category_id
WHERE p.kind = 'goods' AND p.track_stock = 1 AND p.stock_qty > 0
  AND NOT EXISTS (SELECT 1 FROM sale_items si JOIN sales s ON s.id = si.sale_id
                  WHERE si.product_id = p.id AND s.status = 'completed' AND s.created_at >= :since)
  AND ` + recProdMatch

// IdleDays: pilihan "tidak terjual sejak" (hari).
var IdleDays = []int{30, 60, 90, 180}

func (b *builder) stockIdle() error {
	days := 30
	for _, d := range IdleDays {
		if d == b.opt.Days {
			days = d
		}
	}
	since := domain.Now().AddDate(0, 0, -days).Format("2006-01-02")
	list, err := b.maps(stockIdleSQL, sql.Named("since", since), sql.Named("category_id", b.catArg()), sql.Named("q", b.qArg()))
	if err != nil {
		return err
	}
	b.rep.Filters["Tidak terjual sejak"] = strconv.Itoa(days) + " hari"
	if t := b.categoryFilterText(); t != "" {
		b.rep.Filters["Kategori"] = t
	}
	if b.opt.Q != "" {
		b.rep.Filters["Pencarian"] = b.opt.Q
	}
	var tv, never int64
	rows := make([]map[string]any, 0, len(list))
	for _, p := range list {
		v := (i64(p["value_c"]) + 50) / 100
		tv += v
		ls := "Belum pernah"
		if p["last_sold"] != nil {
			ls = str(p["last_sold"])
		} else {
			never++
		}
		lr := "-"
		if p["last_received"] != nil {
			lr = str(p["last_received"])
		}
		rows = append(rows, map[string]any{"name": p["name"], "category": p["category"],
			"stock_text": StockText(i64(p["stock_qty"]), str(p["base_unit"]), str(p["big_unit"]), i64(p["big_factor"])),
			"value":      v, "last_sold": ls, "last_received": lr, "product_id": p["id"]})
	}
	key, desc, numeric := b.order("value", []string{"value", "name", "category", "last_sold", "last_received"}, "name", "category", "last_sold", "last_received")
	sortRows(rows, key, desc, numeric, "name")
	b.rep.Cards = []Card{
		{Label: "Barang tidak laku", Value: int64(len(rows)), Kind: Int, Note: "tidak terjual " + strconv.Itoa(days) + " hari terakhir"},
		{Label: "Nilai stok tertahan", Value: tv, Kind: Money, Note: "harga beli (FIFO)"},
		{Label: "Belum pernah terjual", Value: never, Kind: Int},
	}
	b.rep.Tables = []Table{{Columns: []Column{{"name", "Barang", Text}, {"category", "Kategori", Text}, {"stock_text", "Sisa stok", Text},
		{"value", "Nilai stok (FIFO)", Money}, {"last_sold", "Terakhir terjual", Text}, {"last_received", "Terakhir datang", Text}},
		Rows: rows, Total: map[string]any{"name": "Total", "value": tv}}}
	b.rep.Notes = []string{"Hanya barang yang stoknya dilacak dan masih ada (stok lebih dari 0). Urutan bawaan: nilai stok terbesar dulu, supaya uang yang paling banyak tertahan terlihat lebih dulu.",
		"Barang tanpa stok, racikan, dan barang dengan harga diisi kasir tidak ikut."}
	return nil
}
