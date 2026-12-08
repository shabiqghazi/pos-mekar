package report

// Laporan penjualan per barang dan analisis penjualan (docs/02-system/11, query: laporan-12b.sql).

import (
	"database/sql"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"posmekar/internal/auth"
	"posmekar/internal/domain"
)

const maxRows = 50000

// rangeArgs: parameter bernama :from dan :to_excl untuk query laporan baru.
func (b *builder) rangeArgs(extra ...any) []any {
	return append([]any{sql.Named("from", b.rep.From), sql.Named("to_excl", b.rep.ToExcl)}, extra...)
}

func (b *builder) catArg() any {
	if b.opt.CategoryID == nil {
		return nil
	}
	return *b.opt.CategoryID
}

func (b *builder) qArg() any {
	if b.opt.Q == "" {
		return nil
	}
	return b.opt.Q
}

func (b *builder) supArg() any {
	if b.opt.SupplierID == nil {
		return nil
	}
	return *b.opt.SupplierID
}

// categoryFilterText menulis filter kategori untuk dicetak ("Kategori: Mi instan"), atau "" jika tidak ada.
func (b *builder) categoryFilterText() string {
	if b.opt.CategoryID == nil {
		return ""
	}
	if *b.opt.CategoryID == 0 {
		return "Tanpa kategori"
	}
	var n string
	_ = b.db.QueryRowContext(b.ctx, `SELECT name FROM categories WHERE id = ?`, *b.opt.CategoryID).Scan(&n)
	if n == "" {
		return "Kategori tidak ada"
	}
	return n
}

func num0(v any) float64 {
	f, ok := toFloat(v)
	if !ok {
		return -1e18
	}
	return f
}

// sortRows mengurutkan baris menurut kolom key. Nilai kosong/teks "-" dianggap terkecil. Seri diurutkan menurut nama.
func sortRows(rows []map[string]any, key string, desc, numeric bool, tie string) {
	sort.SliceStable(rows, func(i, j int) bool {
		a, c := rows[i][key], rows[j][key]
		var cmp int
		if numeric {
			x, y := num0(a), num0(c)
			switch {
			case x < y:
				cmp = -1
			case x > y:
				cmp = 1
			}
		} else {
			cmp = strings.Compare(strings.ToLower(str(a)), strings.ToLower(str(c)))
		}
		if cmp == 0 {
			return strings.ToLower(str(rows[i][tie])) < strings.ToLower(str(rows[j][tie]))
		}
		if desc {
			return cmp > 0
		}
		return cmp < 0
	})
}

// order memilih kolom dan arah urutan. textKeys = kolom teks (urut naik secara bawaan).
func (b *builder) order(def string, allowed []string, textKeys ...string) (key string, desc, numeric bool) {
	key = def
	for _, a := range allowed {
		if a == b.opt.Sort {
			key = a
		}
	}
	numeric = true
	desc = true
	for _, t := range textKeys {
		if t == key {
			numeric, desc = false, false
		}
	}
	switch b.opt.Dir {
	case "asc":
		desc = false
	case "desc":
		desc = true
	}
	return
}

func decimalID(f float64) string {
	s := strconv.FormatFloat(f, 'f', 2, 64)
	s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	i := strings.Index(s, ".")
	if i < 0 {
		return Thousands(int64(f))
	}
	return Thousands(int64(f)) + "," + s[i+1:]
}

type prodMeta struct {
	id         int64
	name, kind string
	base       string
	category   string
	stock      int64
	open       bool
	track      bool
	units      []unitMeta // urut faktor naik
}

type unitMeta struct {
	id     int64
	name   string
	factor int64
	active bool
}

func (m *prodMeta) big() (string, int64) {
	var name string
	f := int64(1)
	for _, u := range m.units {
		if u.active && u.factor > f {
			name, f = u.name, u.factor
		}
	}
	return name, f
}

func (m *prodMeta) unit(id int64) *unitMeta {
	for i := range m.units {
		if m.units[i].id == id {
			return &m.units[i]
		}
	}
	return nil
}

func (m *prodMeta) stockText() string {
	switch {
	case m.kind == domain.KindRecipe, !m.track && m.kind != domain.KindCoin:
		return "-"
	case m.kind == domain.KindCoin:
		return Thousands(m.stock) + " koin"
	}
	big, f := m.big()
	return StockText(m.stock, m.base, big, f)
}

// loadProducts memuat data semua barang (nama, kategori, stok, satuan) untuk laporan.
func (b *builder) loadProducts() (map[int64]*prodMeta, error) {
	rows, err := b.maps(`SELECT p.id, p.name, p.kind, p.base_unit, p.stock_qty, p.price_mode, p.track_stock, COALESCE(c.name,'Tanpa kategori') AS cat
		FROM products p LEFT JOIN categories c ON c.id = p.category_id`)
	if err != nil {
		return nil, err
	}
	out := make(map[int64]*prodMeta, len(rows))
	for _, r := range rows {
		id := i64(r["id"])
		out[id] = &prodMeta{id: id, name: str(r["name"]), kind: str(r["kind"]), base: str(r["base_unit"]), category: str(r["cat"]),
			stock: i64(r["stock_qty"]), open: str(r["price_mode"]) == "open", track: i64(r["track_stock"]) == 1}
	}
	us, err := b.maps(`SELECT id, product_id, name, factor, active FROM product_units ORDER BY factor, id`)
	if err != nil {
		return nil, err
	}
	for _, u := range us {
		if m := out[i64(u["product_id"])]; m != nil {
			m.units = append(m.units, unitMeta{id: i64(u["id"]), name: str(u["name"]), factor: i64(u["factor"]), active: i64(u["active"]) == 1})
		}
	}
	return out, nil
}

// qtyText menulis jumlah terjual per satuan jual: "3 pcs · 1 dus". parts: unit id -> jumlah satuan jual.
func qtyText(m *prodMeta, parts map[int64]int64, baseTotal int64) string {
	if m.open { // harga diisi kasir: jumlah dasar (gram/pcs) ditulis dalam satuan terbesar, mis. 12,5 kg
		name, f := m.big()
		if f > 1 {
			return decimalID(float64(baseTotal)/float64(f)) + " " + name
		}
		return Thousands(baseTotal) + " " + m.base
	}
	var out []string
	for _, u := range m.units {
		if q := parts[u.id]; q != 0 {
			out = append(out, Thousands(q)+" "+u.name)
		}
	}
	if len(out) == 0 {
		return "0 " + m.base
	}
	return strings.Join(out, " · ")
}

const productSalesSQL = `
SELECT x.product_id, x.unit_id, SUM(x.qty) AS qty, SUM(x.base_qty) AS base_qty,
       SUM(x.net) AS net, SUM(x.cogs) AS cogs
FROM (
  SELECT si.product_id, si.unit_id, si.qty, si.base_qty, si.net, si.cogs
  FROM sale_items si JOIN sales s ON s.id = si.sale_id
  WHERE s.status = 'completed' AND si.item_type = 'product'
    AND s.created_at >= :from AND s.created_at < :to_excl
  UNION ALL
  SELECT si.product_id, si.unit_id, -ri.qty, -ri.base_qty, -(ri.amount - ri.vat_amount), -ri.cogs
  FROM customer_return_items ri
  JOIN customer_returns r ON r.id = ri.return_id
  JOIN sale_items si ON si.id = ri.sale_item_id
  WHERE r.created_at >= :from AND r.created_at < :to_excl
) x
JOIN products p ON p.id = x.product_id
WHERE (:category_id IS NULL OR COALESCE(p.category_id, 0) = :category_id)
  AND (:q IS NULL OR p.search_name LIKE '%' || lower(:q) || '%' OR p.code = :q
       OR EXISTS (SELECT 1 FROM barcodes b JOIN product_units u ON u.id = b.unit_id
                  WHERE u.product_id = p.id AND b.code = :q))
GROUP BY x.product_id, x.unit_id`

const unsoldSQL = `
SELECT p.id, p.name, c.name AS category, p.kind, p.base_unit, p.stock_qty,
       (SELECT COALESCE(SUM(b.qty_remaining * b.unit_cost_c), 0) / 100 FROM stock_batches b WHERE b.product_id = p.id) AS stock_value,
       (SELECT MAX(s.created_at) FROM sale_items si JOIN sales s ON s.id = si.sale_id
         WHERE si.product_id = p.id AND s.status = 'completed') AS last_sold,
       (SELECT MAX(r.created_at) FROM receipt_items ri JOIN receipts r ON r.id = ri.receipt_id
         WHERE ri.product_id = p.id AND r.status = 'posted') AS last_received
FROM products p LEFT JOIN categories c ON c.id = p.category_id
WHERE p.active = 1 AND p.kind IN ('goods','recipe','coin')
  AND NOT EXISTS (SELECT 1 FROM sale_items si JOIN sales s ON s.id = si.sale_id
                  WHERE si.product_id = p.id AND s.status = 'completed'
                    AND s.created_at >= :from AND s.created_at < :to_excl)
  AND (:category_id IS NULL OR COALESCE(p.category_id, 0) = :category_id)
  AND (:q IS NULL OR p.search_name LIKE '%' || lower(:q) || '%' OR p.code = :q)
ORDER BY stock_value DESC, p.name`

// ---------- Penjualan per barang ----------

func (b *builder) productSales() error {
	prods, err := b.loadProducts()
	if err != nil {
		return err
	}
	lines, err := b.maps(productSalesSQL, b.rangeArgs(sql.Named("category_id", b.catArg()), sql.Named("q", b.qArg()))...)
	if err != nil {
		return err
	}
	byUnit := b.opt.By == "unit"
	type agg struct {
		m                   *prodMeta
		unit                *unitMeta
		parts               map[int64]int64
		base, net, cogs, qy int64
	}
	groups := map[string]*agg{}
	var order []string
	for _, l := range lines {
		m := prods[i64(l["product_id"])]
		if m == nil {
			continue
		}
		uid := i64(l["unit_id"])
		key := strconv.FormatInt(m.id, 10)
		if byUnit {
			key += "/" + strconv.FormatInt(uid, 10)
		}
		g := groups[key]
		if g == nil {
			g = &agg{m: m, parts: map[int64]int64{}}
			if byUnit {
				g.unit = m.unit(uid)
			}
			groups[key] = g
			order = append(order, key)
		}
		g.parts[uid] += i64(l["qty"])
		g.base += i64(l["base_qty"])
		g.net += i64(l["net"])
		g.cogs += i64(l["cogs"])
	}
	rows := make([]map[string]any, 0, len(groups))
	var tNet, tCogs int64
	kinds := map[int64]bool{}
	var topName, topText string
	var topBase int64 = -1
	for _, k := range order {
		g := groups[k]
		m := g.m
		var stock any
		if m.kind != domain.KindRecipe && (m.track || m.kind == domain.KindCoin) {
			stock = m.stock
		}
		text := qtyText(m, g.parts, g.base)
		r := map[string]any{"product_id": m.id, "name": m.name, "kind_label": domain.KindLabel(m.kind), "category": m.category, "qty_text": text, "qty": g.base,
			"net": g.net, "cogs": g.cogs, "profit": g.net - g.cogs, "stock": stock, "stock_text": m.stockText(), "base_unit": m.base}
		if g.net != 0 {
			r["margin"] = float64(g.net-g.cogs) * 100 / float64(g.net)
		} else {
			r["margin"] = "-"
		}
		if byUnit && g.unit != nil {
			r["unit"] = g.unit.name
		}
		rows = append(rows, r)
		tNet += g.net
		tCogs += g.cogs
		if g.base > 0 {
			kinds[m.id] = true
		}
		if g.base > topBase {
			topBase, topName, topText = g.base, m.name, text
		}
	}
	key, desc, numeric := b.order("net", []string{"name", "category", "qty", "net", "cogs", "profit", "margin", "stock"}, "name", "category")
	sortRows(rows, key, desc, numeric, "name")
	if len(rows) > maxRows {
		rows = rows[:maxRows]
		b.rep.Notes = append(b.rep.Notes, "Ditampilkan 50.000 baris pertama, persempit filter.")
	}
	var margin any = "-"
	if tNet != 0 {
		margin = float64(tNet-tCogs) * 100 / float64(tNet)
	}
	cols := []Column{{"name", "Barang", Text}, {"kind_label", "Jenis", Text}, {"category", "Kategori", Text}}
	if byUnit {
		cols = append(cols, Column{"unit", "Satuan jual", Text})
	}
	cols = append(cols, Column{"qty_text", "Terjual", Text}, Column{"qty", "Terjual (satuan dasar)", Int}, Column{"net", "Penjualan", Money}, Column{"cogs", "Harga pokok", Money},
		Column{"profit", "Laba kotor", Money}, Column{"margin", "% Laba", Pct}, Column{"stock_text", "Sisa stok", Text})
	topCard := Card{Label: "Terlaris", Value: "-", Kind: Text}
	if topBase > 0 {
		topCard = Card{Label: "Terlaris", Value: topName, Kind: Text, Note: topText}
	}
	b.rep.Cards = []Card{{Label: "Barang terjual", Value: int64(len(kinds)), Kind: Int, Note: "jenis barang"}, {Label: "Penjualan", Value: tNet, Kind: Money},
		{Label: "Laba kotor", Value: tNet - tCogs, Kind: Money}, {Label: "% Laba", Value: margin, Kind: Pct}, topCard}
	b.rep.Tables = []Table{{Title: "Barang terjual", Columns: cols, Rows: rows,
		Total: map[string]any{"name": "Total", "net": tNet, "cogs": tCogs, "profit": tNet - tCogs, "margin": margin}}}
	b.rep.Notes = append(b.rep.Notes, "Penjualan tanpa PPN, setelah semua potongan dan dikurangi retur (pada tanggal retur). Harga pokok memakai FIFO; koin tidak punya harga pokok.")
	if t := b.categoryFilterText(); t != "" {
		b.rep.Filters["Kategori"] = t
	}
	if b.opt.Q != "" {
		b.rep.Filters["Pencarian"] = b.opt.Q
	}
	if byUnit {
		b.rep.Filters["Rincian"] = "per satuan jual"
	}
	if b.opt.NoUnsold {
		return nil
	}
	un, err := b.maps(unsoldSQL, b.rangeArgs(sql.Named("category_id", b.catArg()), sql.Named("q", b.qArg()))...)
	if err != nil {
		return err
	}
	var tv int64
	for _, u := range un {
		if m := prods[i64(u["id"])]; m != nil {
			u["stock_text"] = m.stockText()
		}
		if u["category"] == nil {
			u["category"] = "Tanpa kategori"
		}
		for _, k := range []string{"last_sold", "last_received"} {
			if u[k] == nil {
				u[k] = "-"
			}
		}
		tv += i64(u["stock_value"])
	}
	if len(un) > maxRows {
		un = un[:maxRows]
	}
	b.rep.Tables = append(b.rep.Tables, Table{Title: "Barang tidak laku (tidak terjual di periode ini)", Rows: un,
		Columns: []Column{{"name", "Barang", Text}, {"category", "Kategori", Text}, {"stock_text", "Sisa stok", Text}, {"stock_value", "Nilai stok (FIFO)", Money},
			{"last_sold", "Terakhir terjual", Text}, {"last_received", "Terakhir datang", Text}},
		Total: map[string]any{"name": "Total", "stock_value": tv}})
	return nil
}

// ---------- Per kasir ----------

func (b *builder) byCashier() error {
	list, err := b.maps(byCashierSQL, b.rangeArgs()...)
	if err != nil {
		return err
	}
	rows := []map[string]any{}
	var tTrx, tNet, tVoid, tRet, tDiff int64
	for _, r := range list {
		if b.opt.UserID != nil && i64(r["user_id"]) != *b.opt.UserID {
			continue
		}
		trx, net := i64(r["trx"]), i64(r["net"])
		avg := int64(0)
		if trx > 0 {
			avg = (net + trx/2) / trx
		}
		r["role_label"] = auth.RoleLabel(str(r["role"]))
		r["avg"] = avg
		r["void_text"] = fmt.Sprintf("%d · Rp%s", i64(r["void_count"]), Thousands(i64(r["void_value"])))
		r["return_text"] = fmt.Sprintf("%d · Rp%s", i64(r["return_count"]), Thousands(i64(r["return_value"])))
		rows = append(rows, r)
		tTrx += trx
		tNet += net
		tVoid += i64(r["void_value"])
		tRet += i64(r["return_value"])
		tDiff += i64(r["cash_diff"])
	}
	key, desc, numeric := b.order("net", []string{"full_name", "shifts", "trx", "net", "avg", "void_value", "return_value", "cash_diff"}, "full_name")
	sortRows(rows, key, desc, numeric, "full_name")
	avgAll := int64(0)
	if tTrx > 0 {
		avgAll = (tNet + tTrx/2) / tTrx
	}
	b.rep.Cards = []Card{{Label: "Transaksi", Value: tTrx, Kind: Int}, {Label: "Penjualan", Value: tNet, Kind: Money}, {Label: "Rata-rata / transaksi", Value: avgAll, Kind: Money},
		{Label: "Selisih kas", Value: tDiff, Kind: Money}}
	b.rep.Tables = []Table{{Columns: []Column{{"full_name", "Kasir", Text}, {"role_label", "Peran", Text}, {"shifts", "Shift", Int}, {"trx", "Transaksi", Int}, {"net", "Penjualan", Money},
		{"avg", "Rata-rata / transaksi", Money}, {"void_text", "Pembatalan (jumlah · nilai)", Text}, {"return_text", "Retur (jumlah · nilai)", Text}, {"cash_diff", "Selisih kas", Money}},
		Rows: rows, Total: map[string]any{"full_name": "Total", "trx": tTrx, "net": tNet, "avg": avgAll, "cash_diff": tDiff}}}
	b.rep.Notes = []string{"Penjualan bersih tanpa PPN. Tukar barang tidak dihitung sebagai transaksi baru. Pembatalan dan retur dicatat atas nama kasir yang memprosesnya, bukan kasir yang menjual, jadi bisa berbeda dari kasir di struk aslinya."}
	return nil
}

const byCashierSQL = `
SELECT u.id AS user_id, u.full_name, u.role,
  (SELECT COUNT(*) FROM sales s WHERE s.user_id = u.id AND s.status = 'completed' AND s.payment_method <> 'exchange'
     AND s.created_at >= :from AND s.created_at < :to_excl) AS trx,
  (SELECT COALESCE(SUM(s.total - s.vat_amount), 0) FROM sales s WHERE s.user_id = u.id AND s.status = 'completed'
     AND s.created_at >= :from AND s.created_at < :to_excl) AS net,
  (SELECT COUNT(*) FROM sales s WHERE s.voided_by = u.id AND s.status = 'void'
     AND s.voided_at >= :from AND s.voided_at < :to_excl) AS void_count,
  (SELECT COALESCE(SUM(s.total), 0) FROM sales s WHERE s.voided_by = u.id AND s.status = 'void'
     AND s.voided_at >= :from AND s.voided_at < :to_excl) AS void_value,
  (SELECT COUNT(*) FROM customer_returns r WHERE r.user_id = u.id
     AND r.created_at >= :from AND r.created_at < :to_excl) AS return_count,
  (SELECT COALESCE(SUM(r.total), 0) FROM customer_returns r WHERE r.user_id = u.id
     AND r.created_at >= :from AND r.created_at < :to_excl) AS return_value,
  (SELECT COUNT(*) FROM shifts sh WHERE sh.user_id = u.id AND sh.status = 'closed'
     AND sh.closed_at >= :from AND sh.closed_at < :to_excl) AS shifts,
  (SELECT COALESCE(SUM(sh.cash_diff), 0) FROM shifts sh WHERE sh.user_id = u.id AND sh.status = 'closed'
     AND sh.closed_at >= :from AND sh.closed_at < :to_excl) AS cash_diff
FROM users u
WHERE EXISTS (SELECT 1 FROM shifts sh WHERE sh.user_id = u.id
              AND sh.opened_at < :to_excl AND (sh.closed_at IS NULL OR sh.closed_at >= :from))
ORDER BY net DESC`

// ---------- Per jam ----------

func (b *builder) byHour() error {
	list, err := b.maps(`SELECT CAST(strftime('%H', s.created_at) AS INTEGER) AS hour,
		COUNT(*) FILTER (WHERE s.payment_method <> 'exchange') AS trx, SUM(s.total - s.vat_amount) AS net
		FROM sales s WHERE s.status = 'completed' AND s.created_at >= :from AND s.created_at < :to_excl GROUP BY hour ORDER BY hour`, b.rangeArgs()...)
	if err != nil {
		return err
	}
	from, _ := time.ParseInLocation("2006-01-02", b.rep.From, time.Local)
	to, _ := time.ParseInLocation("2006-01-02", b.rep.To, time.Local)
	days := int64(to.Sub(from).Hours()/24+0.5) + 1
	rows := []map[string]any{}
	var chart Chart
	chart = Chart{Title: "Transaksi per jam", Type: "bar", Series: []Series{{Name: "Transaksi"}}}
	if len(list) > 0 {
		byH := map[int64]map[string]any{}
		for _, r := range list {
			byH[i64(r["hour"])] = r
		}
		lo, hi := i64(list[0]["hour"]), i64(list[len(list)-1]["hour"])
		var totalTrx, totalNet int64
		for _, r := range list {
			totalTrx += i64(r["trx"])
			totalNet += i64(r["net"])
		}
		var busyH, bestH int64 = -1, -1
		var busyT, bestN int64 = -1, -1
		for h := lo; h <= hi; h++ {
			r := byH[h]
			trx, net := int64(0), int64(0)
			if r != nil {
				trx, net = i64(r["trx"]), i64(r["net"])
			}
			avg := int64(0)
			if trx > 0 {
				avg = (net + trx/2) / trx
			}
			rows = append(rows, map[string]any{"hour": h, "label": fmt.Sprintf("%02d.00–%02d.59", h, h), "trx": trx, "net": net, "avg": avg,
				"per_day": decimalID(float64(trx) / float64(days)), "share": pct(trx, totalTrx)})
			chart.Labels = append(chart.Labels, fmt.Sprintf("%02d", h))
			chart.Series[0].Values = append(chart.Series[0].Values, trx)
			if trx > busyT {
				busyT, busyH = trx, h
			}
			if net > bestN {
				bestN, bestH = net, h
			}
		}
		b.rep.Cards = []Card{{Label: "Jam paling ramai", Value: fmt.Sprintf("%02d.00–%02d.59", busyH, busyH), Kind: Text, Note: Thousands(busyT) + " transaksi"},
			{Label: "Jam penjualan terbesar", Value: fmt.Sprintf("%02d.00–%02d.59", bestH, bestH), Kind: Text, Note: "Rp" + Thousands(bestN)},
			{Label: "Transaksi", Value: totalTrx, Kind: Int}, {Label: "Penjualan", Value: totalNet, Kind: Money}}
		b.rep.Tables = []Table{{Columns: []Column{{"label", "Jam", Text}, {"trx", "Transaksi", Int}, {"net", "Penjualan", Money}, {"avg", "Rata-rata transaksi", Money},
			{"per_day", "Transaksi per hari", Text}, {"share", "% dari total transaksi", Pct}}, Rows: rows,
			Total: map[string]any{"label": "Total", "trx": totalTrx, "net": totalNet}}}
		b.rep.Charts = []Chart{chart}
	} else {
		b.rep.Cards = []Card{{Label: "Transaksi", Value: int64(0), Kind: Int}}
		b.rep.Tables = []Table{{Columns: []Column{{"label", "Jam", Text}, {"trx", "Transaksi", Int}, {"net", "Penjualan", Money}}, Rows: rows}}
	}
	b.rep.Notes = []string{"Penjualan tanpa PPN. Tukar barang tidak dihitung sebagai transaksi baru. Transaksi per hari = transaksi pada jam itu dibagi " + strconv.FormatInt(days, 10) + " hari periode."}
	return nil
}

// ---------- Per member ----------

func (b *builder) byMember() error {
	list, err := b.maps(`SELECT m.id, m.name, m.phone,
		COUNT(*) FILTER (WHERE s.payment_method <> 'exchange') AS visits, SUM(s.total - s.vat_amount) AS net, SUM(s.member_discount) AS member_discount, MAX(s.created_at) AS last_visit,
		COALESCE((SELECT SUM(ri.amount - ri.vat_amount) FROM customer_return_items ri
		          JOIN customer_returns r ON r.id = ri.return_id JOIN sales s2 ON s2.id = r.sale_id
		          WHERE s2.member_id = m.id AND r.created_at >= :from AND r.created_at < :to_excl), 0) AS returned
		FROM sales s JOIN members m ON m.id = s.member_id
		WHERE s.status = 'completed' AND s.created_at >= :from AND s.created_at < :to_excl GROUP BY m.id ORDER BY net DESC`, b.rangeArgs()...)
	if err != nil {
		return err
	}
	rows := []map[string]any{}
	needle := strings.ToLower(b.opt.Q)
	var mVisits, mTotal int64
	for _, r := range list {
		if needle != "" && !strings.Contains(strings.ToLower(str(r["name"])), needle) && !strings.Contains(str(r["phone"]), needle) {
			continue
		}
		total := i64(r["net"]) - i64(r["returned"])
		visits := i64(r["visits"])
		avg := int64(0)
		if visits > 0 {
			avg = (total + visits/2) / visits
		}
		r["total"] = total
		r["avg"] = avg
		rows = append(rows, r)
		mVisits += visits
		mTotal += total
	}
	key, desc, numeric := b.order("total", []string{"name", "visits", "total", "avg", "member_discount", "last_visit"}, "name", "last_visit")
	sortRows(rows, key, desc, numeric, "name")
	var nm struct{ visits, net, returned int64 }
	err = b.db.QueryRowContext(b.ctx, `SELECT COUNT(*) FILTER (WHERE payment_method <> 'exchange'), COALESCE(SUM(total - vat_amount), 0) FROM sales
		WHERE member_id IS NULL AND status = 'completed' AND created_at >= ? AND created_at < ?`, b.rep.From, b.rep.ToExcl).Scan(&nm.visits, &nm.net)
	if err != nil {
		return err
	}
	_ = b.db.QueryRowContext(b.ctx, `SELECT COALESCE(SUM(ri.amount - ri.vat_amount), 0) FROM customer_return_items ri JOIN customer_returns r ON r.id = ri.return_id
		JOIN sales s ON s.id = r.sale_id WHERE s.member_id IS NULL AND r.created_at >= ? AND r.created_at < ?`, b.rep.From, b.rep.ToExcl).Scan(&nm.returned)
	nmTotal := nm.net - nm.returned
	var tail []map[string]any
	if needle == "" {
		avg := int64(0)
		if nm.visits > 0 {
			avg = (nmTotal + nm.visits/2) / nm.visits
		}
		tail = append(tail, map[string]any{"name": "Bukan member", "phone": "", "visits": nm.visits, "total": nmTotal, "avg": avg, "member_discount": nil, "last_visit": ""})
	}
	if len(rows)+len(tail) > maxRows {
		rows = rows[:maxRows-len(tail)]
	}
	rows = append(rows, tail...)
	b.rep.Cards = []Card{{Label: "Member berbelanja", Value: int64(len(list)), Kind: Int}, {Label: "Kunjungan member", Value: mVisits, Kind: Int},
		{Label: "Belanja member", Value: mTotal, Kind: Money}, {Label: "% penjualan dari member", Value: pct(mTotal, mTotal+nmTotal), Kind: Pct}}
	b.rep.Tables = []Table{{Columns: []Column{{"name", "Member", Text}, {"phone", "Nomor HP", Text}, {"visits", "Kunjungan", Int}, {"total", "Total belanja", Money},
		{"avg", "Rata-rata / kunjungan", Money}, {"member_discount", "Diskon member diterima", Money}, {"last_visit", "Kunjungan terakhir", Text}}, Rows: rows}}
	b.rep.Notes = []string{"Total belanja tanpa PPN, setelah retur (tanggal retur). Tukar barang tidak dihitung sebagai kunjungan baru. Member tanpa kunjungan di periode ini tidak ditampilkan."}
	if b.opt.Q != "" {
		b.rep.Filters["Pencarian"] = b.opt.Q
	}
	return nil
}

// ---------- Per metode bayar ----------

var methodLabel = map[string]string{"cash": "Tunai", "qris": "QRIS", "transfer": "Transfer", "debt": "Utang", "exchange_credit": "Tukar barang"}
var outKindLabel = map[string]string{"void_refund": "Pengembalian pembatalan", "return_refund": "Pengembalian retur", "exchange_diff": "Selisih tukar barang", "donation_void": "Donasi dikembalikan"}

func (b *builder) byPayment() error {
	pay, err := b.maps(`SELECT sp.method, COUNT(DISTINCT sp.sale_id) AS trx, SUM(sp.amount) AS amount FROM sale_payments sp JOIN sales s ON s.id = sp.sale_id
		WHERE s.status = 'completed' AND s.created_at >= :from AND s.created_at < :to_excl GROUP BY sp.method`, b.rangeArgs()...)
	if err != nil {
		return err
	}
	set, err := b.maps(`SELECT dp.method, COUNT(*) AS cnt, SUM(dp.total + dp.cash_rounding) AS amount FROM debt_payments dp WHERE dp.created_at >= :from AND dp.created_at < :to_excl GROUP BY dp.method`, b.rangeArgs()...)
	if err != nil {
		return err
	}
	out, err := b.maps(`SELECT ce.kind, ce.method, COUNT(*) AS cnt, -SUM(ce.amount) AS amount FROM cash_entries ce WHERE ce.amount < 0 AND ce.created_at >= :from AND ce.created_at < :to_excl GROUP BY ce.kind, ce.method`, b.rangeArgs()...)
	if err != nil {
		return err
	}
	// Kartu Tunai/QRIS/Transfer diambil langsung dari buku kas (cash_entries): sama dengan rekap shift (SA 13 B.1).
	book, err := b.maps(`SELECT ce.method, SUM(ce.amount) AS net FROM cash_entries ce WHERE ce.created_at >= :from AND ce.created_at < :to_excl GROUP BY ce.method`, b.rangeArgs()...)
	if err != nil {
		return err
	}
	order := map[string]int{"cash": 0, "qris": 1, "transfer": 2, "debt": 3, "exchange_credit": 4}
	byOrder := func(rows []map[string]any) {
		sort.SliceStable(rows, func(i, j int) bool { return order[str(rows[i]["method"])] < order[str(rows[j]["method"])] })
	}
	byOrder(pay)
	byOrder(set)
	byOrder(out)
	var total int64
	var debtNew int64
	for _, r := range pay {
		a := i64(r["amount"])
		m := str(r["method"])
		if m != "exchange_credit" { // nilai retur yang dipakai membayar bukan uang masuk: tidak masuk Total
			total += a
		}
		if m == "debt" {
			debtNew += a
		}
	}
	for _, r := range pay {
		r["label"] = methodLabel[str(r["method"])]
		if str(r["method"]) != "exchange_credit" {
			r["share"] = pct(i64(r["amount"]), total)
		}
	}
	var tSet, tOut int64
	for _, r := range set {
		r["label"] = methodLabel[str(r["method"])]
		tSet += i64(r["amount"])
	}
	for _, r := range out {
		r["label"] = methodLabel[str(r["method"])]
		k := str(r["kind"])
		if l, ok := outKindLabel[k]; ok {
			r["kind_label"] = l
		} else {
			r["kind_label"] = k
		}
		tOut += i64(r["amount"])
	}
	in := map[string]int64{}
	for _, r := range book {
		in[str(r["method"])] = i64(r["net"])
	}
	var donNet int64
	if d, err := b.maps(`SELECT SUM(amount) AS net FROM cash_entries WHERE kind IN ('donation','donation_void') AND created_at >= :from AND created_at < :to_excl`, b.rangeArgs()...); err == nil && len(d) > 0 {
		donNet = i64(d[0]["net"])
	}
	cashNote := "dari buku kas: penjualan + pelunasan − uang keluar"
	if donNet != 0 {
		cashNote += ", termasuk donasi Rp" + Thousands(donNet)
	}
	b.rep.Cards = []Card{{Label: "Tunai bersih", Value: in["cash"], Kind: Money, Note: cashNote}, {Label: "QRIS bersih", Value: in["qris"], Kind: Money},
		{Label: "Transfer bersih", Value: in["transfer"], Kind: Money}, {Label: "Utang baru", Value: debtNew, Kind: Money}}
	b.rep.Tables = []Table{
		{Title: "Penjualan per cara bayar", Columns: []Column{{"label", "Cara bayar", Text}, {"trx", "Transaksi", Int}, {"amount", "Nominal (termasuk PPN)", Money}, {"share", "%", Pct}}, Rows: pay,
			Total: map[string]any{"label": "Total", "amount": total}},
		{Title: "Pelunasan utang", Columns: []Column{{"label", "Cara bayar", Text}, {"cnt", "Pelunasan", Int}, {"amount", "Nominal", Money}}, Rows: set, Total: map[string]any{"label": "Total", "amount": tSet}},
		{Title: "Uang keluar", Columns: []Column{{"kind_label", "Jenis", Text}, {"label", "Cara bayar", Text}, {"cnt", "Jumlah", Int}, {"amount", "Nominal", Money}}, Rows: out, Total: map[string]any{"kind_label": "Total", "amount": tOut}},
	}
	b.rep.Notes = []string{"Nominal termasuk PPN; untuk penjualan tanpa PPN lihat laporan Penjualan. Tukar barang = nilai retur yang dipakai membayar (ditampilkan, tidak dihitung ke Total). Tunai sudah termasuk donasi.", "Kartu dihitung dari buku kas; pembatalan transaksi di periode yang sama tampil di Uang keluar dan penjualannya sudah tidak dihitung, sehingga rincian bisa tidak sama persis dengan kartu."}
	return nil
}
