package report

// Laporan keuangan v1.2.0: Laba Rugi dan Arus Kas (docs/02-system/17).

// FinanceKind: laporan yang hanya boleh dilihat pemegang izin finance.view (Admin/pemilik).
// Laba (profit-loss) boleh dilihat pemegang report.view, tetapi tanpa finance.view hanya bagian laba kotor.
func FinanceKind(kind string) bool {
	switch kind {
	case "cash-flow", "income-statement", "equity-changes", "balance-sheet", "trial-balance":
		return true
	}
	return false
}

// bsum menjalankan query (k, v) dan mengembalikan nilai per kunci periode.
func (b *builder) bsum(query string, args ...any) (map[string]int64, error) {
	list, err := b.maps(query, args...)
	if err != nil {
		return nil, err
	}
	out := map[string]int64{}
	for _, m := range list {
		out[str(m["k"])] += i64(m["v"])
	}
	return out, nil
}

func total(m map[string]int64) int64 {
	var t int64
	for _, v := range m {
		t += v
	}
	return t
}

// catSums: jumlah buku kas per kategori (dan per periode) untuk jenis kategori tertentu.
type catSum struct {
	name   string
	byK    map[string]int64
	amount int64
}

func (b *builder) cashByCategory(kinds string) ([]*catSum, map[string]int64, error) {
	list, err := b.maps(`SELECT c.name AS name, `+b.bucketExpr("t.txn_date")+` AS k, SUM(t.amount) AS v
		FROM cash_txns t JOIN cash_categories c ON c.id = t.category_id
		WHERE t.status = 'posted' AND c.kind IN (`+kinds+`) AND t.txn_date BETWEEN ? AND ?
		GROUP BY c.id, k ORDER BY c.sort, c.name`, b.rep.From, b.rep.To)
	if err != nil {
		return nil, nil, err
	}
	var out []*catSum
	idx := map[string]*catSum{}
	all := map[string]int64{}
	for _, m := range list {
		n := str(m["name"])
		c := idx[n]
		if c == nil {
			c = &catSum{name: n, byK: map[string]int64{}}
			idx[n] = c
			out = append(out, c)
		}
		v := i64(m["v"])
		c.byK[str(m["k"])] += v
		c.amount += v
		all[str(m["k"])] += v
	}
	return out, all, nil
}

func (b *builder) profitLoss() error {
	from, to := b.rep.From, b.rep.To
	type q struct {
		dst   *map[string]int64
		query string
		n     int // jumlah pasangan (from, to)
	}
	var net, retNet, cogs, retCogs, coin, retCoin, game, opened, loss map[string]int64
	for _, x := range []q{
		{&net, `SELECT ` + b.bucketExpr("s.created_at") + ` AS k, SUM(si.net) AS v FROM sale_items si JOIN sales s ON s.id = si.sale_id
			WHERE s.status = 'completed' AND si.product_kind IN ('goods','recipe') AND date(s.created_at) BETWEEN ? AND ? GROUP BY k`, 1},
		{&cogs, `SELECT ` + b.bucketExpr("s.created_at") + ` AS k, SUM(si.cogs) AS v FROM sale_items si JOIN sales s ON s.id = si.sale_id
			WHERE s.status = 'completed' AND si.product_kind IN ('goods','recipe') AND date(s.created_at) BETWEEN ? AND ? GROUP BY k`, 1},
		{&retNet, `SELECT ` + b.bucketExpr("r.created_at") + ` AS k, SUM(ri.amount - ri.vat_amount) AS v FROM customer_return_items ri JOIN customer_returns r ON r.id = ri.return_id
			JOIN sale_items si ON si.id = ri.sale_item_id WHERE si.product_kind IN ('goods','recipe') AND date(r.created_at) BETWEEN ? AND ? GROUP BY k`, 1},
		{&retCogs, `SELECT ` + b.bucketExpr("r.created_at") + ` AS k, SUM(ri.cogs) AS v FROM customer_return_items ri JOIN customer_returns r ON r.id = ri.return_id
			JOIN sale_items si ON si.id = ri.sale_item_id WHERE si.product_kind IN ('goods','recipe') AND date(r.created_at) BETWEEN ? AND ? GROUP BY k`, 1},
		{&coin, `SELECT ` + b.bucketExpr("s.created_at") + ` AS k, SUM(si.net) AS v FROM sale_items si JOIN sales s ON s.id = si.sale_id
			WHERE s.status = 'completed' AND si.product_kind = 'coin' AND date(s.created_at) BETWEEN ? AND ? GROUP BY k`, 1},
		{&retCoin, `SELECT ` + b.bucketExpr("r.created_at") + ` AS k, SUM(ri.amount - ri.vat_amount) AS v FROM customer_return_items ri JOIN customer_returns r ON r.id = ri.return_id
			JOIN sale_items si ON si.id = ri.sale_item_id WHERE si.product_kind = 'coin' AND date(r.created_at) BETWEEN ? AND ? GROUP BY k`, 1},
		{&game, `SELECT ` + b.bucketExpr("r.created_at") + ` AS k, SUM(ri.net_total) AS v FROM receipt_items ri JOIN receipts r ON r.id = ri.receipt_id JOIN products p ON p.id = ri.product_id
			WHERE p.kind = 'coin' AND r.kind = 'purchase' AND r.status = 'posted' AND date(r.created_at) BETWEEN ? AND ? GROUP BY k`, 1},
		{&opened, `SELECT ` + b.bucketExpr("created_at") + ` AS k, SUM(value) AS v FROM ingredient_openings WHERE status = 'posted' AND date(created_at) BETWEEN ? AND ? GROUP BY k`, 1},
		{&loss, `SELECT ` + b.bucketExpr("created_at") + ` AS k, -SUM(value) AS v FROM stock_movements WHERE type = 'damage' AND date(created_at) BETWEEN ? AND ? GROUP BY k`, 1},
	} {
		m, err := b.bsum(x.query, from, to)
		if err != nil {
			return err
		}
		*x.dst = m
	}
	expenses, expK, err := b.cashByCategory(`'expense'`)
	if err != nil {
		return err
	}
	incomes, incK, err := b.cashByCategory(`'income'`)
	if err != nil {
		return err
	}
	capital, _, err := b.cashByCategory(`'capital','drawing'`)
	if err != nil {
		return err
	}

	tNet, tCogs := total(net)-total(retNet), total(cogs)-total(retCogs)
	tCoin, tGame, tOpened, tLoss := total(coin)-total(retCoin), total(game), total(opened), total(loss)
	gross := tNet - tCogs + tCoin - tGame - tOpened - tLoss
	tExp, tInc := total(expK), total(incK)
	netProfit := gross + tInc - tExp

	cats, err := b.grossByCategory()
	if err != nil {
		return err
	}
	catTable := Table{Title: "Laba kotor per kategori barang", Columns: []Column{{"category", "Kategori", Text}, {"net", "Penjualan bersih", Money}, {"cogs", "HPP", Money},
		{"profit", "Laba kotor", Money}, {"margin", "Margin", Pct}}, Rows: cats}
	noCogs := b.num(`SELECT SUM(si.net) FROM sale_items si JOIN sales s ON s.id = si.sale_id JOIN products p ON p.id = si.product_id
		WHERE s.status = 'completed' AND si.product_kind = 'goods' AND p.track_stock = 0 AND date(s.created_at) BETWEEN ? AND ?`, from, to)
	pending := b.num(`SELECT COUNT(DISTINCT product_id) FROM stock_consumptions WHERE pending = 1`)
	extraNotes := []string{}
	if noCogs != 0 {
		extraNotes = append(extraNotes, "Penjualan barang dengan harga diisi kasir ("+FormatValue(noCogs, Money)+") tidak punya HPP, jadi seluruhnya dihitung laba kotor.")
	}
	if pending > 0 {
		extraNotes = append(extraNotes, Thousands(pending)+" barang masih memakai harga beli sementara karena stoknya minus saat terjual.")
	}

	b.rep.Cards = []Card{
		{Label: "Penjualan bersih", Value: tNet + tCoin, Kind: Money, Note: "tanpa PPN, setelah retur"},
		{Label: "Laba kotor", Value: gross, Kind: Money},
		{Label: "Biaya usaha", Value: tExp, Kind: Money},
		{Label: "Laba bersih", Value: netProfit, Kind: Money, Note: "margin " + FormatValue(pct(netProfit, tNet+tCoin), Pct)},
	}

	pcol := func(v int64) map[string]any { return map[string]any{"pct": pct(v, tNet+tCoin)} }
	row := func(label string, v int64) map[string]any {
		m := pcol(v)
		m["label"], m["value"] = label, v
		return m
	}
	cols := []Column{{"label", "Keterangan", Text}, {"value", "Nilai", Money}, {"pct", "% dari penjualan", Pct}}
	grossRows := []map[string]any{row("Penjualan barang & racikan (tanpa PPN)", tNet), row("Harga pokok penjualan (HPP)", -tCogs)}
	if tCoin != 0 || tGame != 0 {
		grossRows = append(grossRows, row("Pendapatan permainan koin", tCoin), row("Biaya permainan (pembelian koin)", -tGame))
	}
	if tOpened != 0 {
		grossRows = append(grossRows, row("Biaya bahan racikan (dibuka)", -tOpened))
	}
	grossRows = append(grossRows, row("Kerugian barang keluar (rusak/hilang/kedaluwarsa)", -tLoss))
	grossTotal := row("Laba kotor", gross)

	expRows := []map[string]any{}
	for _, c := range expenses {
		expRows = append(expRows, row(c.name, c.amount))
	}
	incRows := []map[string]any{}
	for _, c := range incomes {
		incRows = append(incRows, row(c.name, c.amount))
	}
	sumRows := []map[string]any{row("Laba kotor", gross), row("Ditambah pendapatan lain", tInc), row("Dikurangi biaya usaha", -tExp)}

	// Per hari / per bulan.
	keys, labels := b.buckets()
	per := []map[string]any{}
	for _, k := range keys {
		g := net[k] - retNet[k] - cogs[k] + retCogs[k] + coin[k] - retCoin[k] - game[k] - opened[k] - loss[k]
		if g == 0 && incK[k] == 0 && expK[k] == 0 && net[k] == 0 && b.rep.PeriodKey == "day" {
			continue
		}
		per = append(per, map[string]any{"date": labels[k], "gross": g, "income": incK[k], "expense": expK[k], "net": g + incK[k] - expK[k]})
	}
	perCols := []Column{{"date", "Tanggal", Text}, {"gross", "Laba kotor", Money}, {"income", "Pendapatan lain", Money}, {"expense", "Biaya usaha", Money}, {"net", "Laba bersih", Money}}
	if b.byMonth() {
		perCols[0].Label = "Bulan"
	}

	if !b.opt.Finance { // tanpa izin finance.view (Supervisi): hanya sampai laba kotor
		b.rep.Title = "Laporan Laba Kotor"
		b.rep.Cards = []Card{
			{Label: "Penjualan bersih", Value: tNet + tCoin, Kind: Money, Note: "tanpa PPN, setelah retur"},
			{Label: "HPP", Value: tCogs, Kind: Money},
			{Label: "Laba kotor", Value: gross, Kind: Money, Note: "margin " + FormatValue(pct(gross, tNet+tCoin), Pct)},
		}
		gPer := []map[string]any{}
		for _, r := range per {
			gPer = append(gPer, map[string]any{"date": r["date"], "gross": r["gross"]})
		}
		b.rep.Tables = []Table{
			{Title: "Laba kotor", Columns: cols, Rows: grossRows, Total: grossTotal},
			catTable,
			{Title: "Per periode", Columns: perCols[:2], Rows: gPer, Total: map[string]any{"date": "Total", "gross": gross}},
		}
		b.rep.Notes = append([]string{
			"Laba kotor = penjualan tanpa PPN − HPP (FIFO) ± permainan koin − bahan racikan dibuka − barang keluar. Angka bisa berubah jika ada koreksi harga beli dari barang datang yang diinput belakangan.",
		}, extraNotes...)
		return nil
	}

	b.rep.Tables = []Table{
		{Title: "Laba kotor", Columns: cols, Rows: grossRows, Total: grossTotal},
		{Title: "Biaya usaha", Columns: cols, Rows: expRows, Total: row("Total biaya usaha", tExp)},
		{Title: "Laba bersih", Columns: cols, Rows: sumRows, Total: row("Laba bersih", netProfit)},
		catTable,
		{Title: "Per periode", Columns: perCols, Rows: per, Total: map[string]any{"date": "Total", "gross": gross, "income": tInc, "expense": tExp, "net": netProfit}},
	}
	if len(incRows) > 0 { // tabel pendapatan lain hanya jika ada
		b.rep.Tables = append(b.rep.Tables[:2], append([]Table{{Title: "Pendapatan lain", Columns: cols, Rows: incRows, Total: row("Total pendapatan lain", tInc)}}, b.rep.Tables[2:]...)...)
	}
	if len(capital) > 0 {
		capRows := []map[string]any{}
		for _, c := range capital {
			capRows = append(capRows, map[string]any{"label": c.name, "value": c.amount})
		}
		b.rep.Tables = append(b.rep.Tables, Table{Title: "Di luar laba rugi", Columns: []Column{{"label", "Keterangan", Text}, {"value", "Nilai", Money}}, Rows: capRows})
	}
	b.rep.Notes = []string{
		"Laba bersih = laba kotor + pendapatan lain − biaya usaha (pengeluaran dari menu Kas & Pengeluaran, menurut tanggal catatan).",
		"Penjualan tanpa PPN. HPP memakai FIFO, angkanya bisa berubah jika ada koreksi harga beli dari barang datang yang diinput belakangan.",
		"Setoran modal dan prive bukan pendapatan atau biaya, jadi tidak mengubah laba. Lihat laporan Arus Kas.",
		"Pembelian barang tidak langsung menjadi biaya: barang menjadi biaya (HPP) saat terjual.",
	}
	b.rep.Notes = append(b.rep.Notes, extraNotes...)
	return nil
}

func (b *builder) cashFlow() error {
	from, to := b.rep.From, b.rep.To
	bk := b.bucketExpr
	type line struct {
		label string
		in    bool
		query string
		byK   map[string]int64
	}
	lines := []*line{
		{label: "Penjualan tunai", in: true, query: `SELECT ` + bk("created_at") + ` AS k, SUM(amount) AS v FROM cash_entries
			WHERE kind IN ('sale','exchange_diff') AND amount > 0 AND method = 'cash' AND date(created_at) BETWEEN ? AND ? GROUP BY k`},
		{label: "Penjualan QRIS", in: true, query: `SELECT ` + bk("created_at") + ` AS k, SUM(amount) AS v FROM cash_entries
			WHERE kind IN ('sale','exchange_diff') AND amount > 0 AND method = 'qris' AND date(created_at) BETWEEN ? AND ? GROUP BY k`},
		{label: "Penjualan transfer", in: true, query: `SELECT ` + bk("created_at") + ` AS k, SUM(amount) AS v FROM cash_entries
			WHERE kind IN ('sale','exchange_diff') AND amount > 0 AND method = 'transfer' AND date(created_at) BETWEEN ? AND ? GROUP BY k`},
		{label: "Pelunasan utang pembeli", in: true, query: `SELECT ` + bk("created_at") + ` AS k, SUM(amount) AS v FROM cash_entries
			WHERE kind = 'debt_payment' AND date(created_at) BETWEEN ? AND ? GROUP BY k`},
		{label: "Donasi pembeli (titipan, untuk disalurkan)", in: true, query: `SELECT ` + bk("created_at") + ` AS k, SUM(amount) AS v FROM cash_entries
			WHERE kind IN ('donation','donation_void') AND date(created_at) BETWEEN ? AND ? GROUP BY k`},
		{label: "Uang kembali dari retur ke supplier", in: true, query: `SELECT ` + bk("created_at") + ` AS k, SUM(total_value) AS v FROM supplier_returns
			WHERE settlement = 'money' AND date(created_at) BETWEEN ? AND ? GROUP BY k`},
		{label: "Pengembalian uang ke pembeli (batal/retur/tukar)", query: `SELECT ` + bk("created_at") + ` AS k, -SUM(amount) AS v FROM cash_entries
			WHERE kind IN ('void_refund','return_refund','exchange_diff') AND amount < 0 AND date(created_at) BETWEEN ? AND ? GROUP BY k`},
		{label: "Pembelian barang dibayar lunas", query: `SELECT ` + bk("created_at") + ` AS k, SUM(total) AS v FROM receipts
			WHERE kind = 'purchase' AND status = 'posted' AND payment = 'paid' AND date(created_at) BETWEEN ? AND ? GROUP BY k`},
		{label: "Biaya lain barang datang (ongkir dll. ke pihak lain)", query: `SELECT ` + bk("created_at") + ` AS k, SUM(other_cost_other) AS v FROM receipts
			WHERE kind = 'purchase' AND status = 'posted' AND date(created_at) BETWEEN ? AND ? GROUP BY k`},
		{label: "Pembayaran utang supplier", query: `SELECT ` + bk("paid_at") + ` AS k, SUM(amount) AS v FROM supplier_payments
			WHERE method IN ('cash','transfer') AND date(paid_at) BETWEEN ? AND ? GROUP BY k`},
	}
	for _, l := range lines {
		m, err := b.bsum(l.query, from, to)
		if err != nil {
			return err
		}
		l.byK = m
	}
	cats, err := b.maps(`SELECT c.name AS name, t.direction AS dir, `+bk("t.txn_date")+` AS k, SUM(t.amount) AS v
		FROM cash_txns t JOIN cash_categories c ON c.id = t.category_id
		WHERE t.status = 'posted' AND t.txn_date BETWEEN ? AND ? GROUP BY c.id, t.direction, k ORDER BY c.sort, c.name`, from, to)
	if err != nil {
		return err
	}
	catIdx := map[string]*line{}
	var catLines []*line
	for _, m := range cats {
		key := str(m["dir"]) + "|" + str(m["name"])
		l := catIdx[key]
		if l == nil {
			lbl := str(m["name"])
			l = &line{label: lbl, in: str(m["dir"]) == "in", byK: map[string]int64{}}
			catIdx[key] = l
			catLines = append(catLines, l)
		}
		l.byK[str(m["k"])] += i64(m["v"])
	}
	all := append(lines, catLines...)
	inRows, outRows := []map[string]any{}, []map[string]any{}
	var tIn, tOut int64
	inK, outK := map[string]int64{}, map[string]int64{}
	for _, l := range all {
		t := total(l.byK)
		if t == 0 {
			continue
		}
		if l.in {
			inRows = append(inRows, map[string]any{"label": l.label, "value": t})
			tIn += t
			for k, v := range l.byK {
				inK[k] += v
			}
		} else {
			outRows = append(outRows, map[string]any{"label": l.label, "value": t})
			tOut += t
			for k, v := range l.byK {
				outK[k] += v
			}
		}
	}
	b.rep.Cards = []Card{
		{Label: "Kas masuk", Value: tIn, Kind: Money},
		{Label: "Kas keluar", Value: tOut, Kind: Money},
		{Label: "Arus kas bersih", Value: tIn - tOut, Kind: Money, Note: "masuk − keluar"},
	}
	keys, labels := b.buckets()
	per := []map[string]any{}
	for _, k := range keys {
		if inK[k] == 0 && outK[k] == 0 && b.rep.PeriodKey == "day" {
			continue
		}
		per = append(per, map[string]any{"date": labels[k], "in": inK[k], "out": outK[k], "net": inK[k] - outK[k]})
	}
	perCols := []Column{{"date", "Tanggal", Text}, {"in", "Masuk", Money}, {"out", "Keluar", Money}, {"net", "Bersih", Money}}
	if b.byMonth() {
		perCols[0].Label = "Bulan"
	}
	src, err := b.maps(`SELECT source, COALESCE(SUM(CASE WHEN direction = 'in' THEN amount END),0) AS "in",
		COALESCE(SUM(CASE WHEN direction = 'out' THEN amount END),0) AS "out" FROM cash_txns
		WHERE status = 'posted' AND txn_date BETWEEN ? AND ? GROUP BY source ORDER BY source = 'drawer' DESC, source = 'safe' DESC`, from, to)
	if err != nil {
		return err
	}
	srcLabel := map[string]string{"drawer": "Kas laci", "safe": "Kas toko / brankas", "bank": "Rekening"}
	for _, m := range src {
		m["source"] = srcLabel[str(m["source"])]
		m["net"] = i64(m["in"]) - i64(m["out"])
	}
	lc := []Column{{"label", "Keterangan", Text}, {"value", "Jumlah", Money}}
	b.rep.Tables = []Table{
		{Title: "Kas masuk", Columns: lc, Rows: inRows, Total: map[string]any{"label": "Total kas masuk", "value": tIn}},
		{Title: "Kas keluar", Columns: lc, Rows: outRows, Total: map[string]any{"label": "Total kas keluar", "value": tOut}},
		{Title: "Per periode", Columns: perCols, Rows: per, Total: map[string]any{"date": "Total", "in": tIn, "out": tOut, "net": tIn - tOut}},
		{Title: "Buku kas per sumber uang", Columns: []Column{{"source", "Sumber", Text}, {"in", "Masuk", Money}, {"out", "Keluar", Money}, {"net", "Bersih", Money}}, Rows: src},
	}
	b.rep.Notes = []string{
		"Arus kas menghitung uang yang benar-benar masuk dan keluar (tunai, QRIS, transfer), termasuk pembelian barang, pelunasan utang, setoran modal, dan prive.",
		"Penjualan secara utang belum dihitung sampai dilunasi. Barang datang secara utang dihitung saat utang supplier dibayar.",
		"Donasi pembeli adalah titipan untuk disalurkan, bukan pendapatan toko.",
	}
	return nil
}
