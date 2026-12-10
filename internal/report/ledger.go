package report

// Jurnal otomatis v1.3.0 (docs/02-system/18 §3). Jurnal tidak disimpan: setiap aturan di bawah
// membentuk baris debit/kredit dari data transaksi pada rentang waktu [lo, hi) lalu dijumlah per akun.
// Setiap aturan seimbang sendiri; sisa yang tidak bisa dipasangkan masuk akun 9-9999 Selisih sistem
// (seharusnya selalu 0), sehingga neraca selalu seimbang dan kesalahan data tetap terlihat.
//
// Nilai di peta: debit positif, kredit negatif.

import (
	"database/sql"
	"time"

	"posmekar/internal/domain"
)

type ledger map[string]int64

func (l ledger) add(acct string, v int64) {
	if v != 0 {
		l[acct] += v
	}
}

func (l ledger) sum() int64 {
	var s int64
	for _, v := range l {
		s += v
	}
	return s
}

// balance menutup satu aturan: selisih (seharusnya 0) dicatat ke akun selisih sistem.
func (l ledger) balance(before int64) {
	if d := l.sum() - before; d != 0 {
		l[domain.AccSuspense] -= d
	}
}

func moneyAcct(method string) string {
	switch method {
	case "qris", "transfer", "bank":
		return domain.AccBank
	}
	return domain.AccCash
}

// ledgerRange: batas jurnal. lo = waktu awal (termasuk), hi = tanggal akhir (tidak termasuk),
// t0 = waktu saldo awal ("" = tanpa saldo awal: semua transaksi dihitung).
type ledgerRange struct {
	lo, hi, t0 string
}

func (r ledgerRange) args() []any {
	t0d := ""
	if r.t0 != "" {
		t0d = r.t0[:10]
	}
	return []any{sql.Named("lo", r.lo), sql.Named("hi", r.hi), sql.Named("lod", r.lo[:10]), sql.Named("t0", r.t0), sql.Named("t0d", t0d)}
}

// after1s: waktu satu detik setelah ts (transaksi SETELAH saldo awal).
func after1s(ts string) string {
	t, err := time.ParseInLocation(domain.TimeFormat, ts, time.Local)
	if err != nil {
		return ts
	}
	return t.Add(time.Second).Format(domain.TimeFormat)
}

// buildLedger menjumlah semua jurnal otomatis + jurnal umum + aset tetap pada rentang r.
func (b *builder) buildLedger(r ledgerRange) (ledger, error) {
	L := ledger{}
	a := r.args()
	q := func(query string) ([]map[string]any, error) { return b.maps(query, a...) }

	// 1. Penjualan (saat dibuat, termasuk yang kemudian dibatalkan).
	before := L.sum()
	items, err := q(`SELECT SUM(CASE WHEN si.product_kind <> 'coin' THEN si.gross ELSE 0 END) AS gross,
		SUM(CASE WHEN si.product_kind <> 'coin' THEN si.gross - si.net ELSE 0 END) AS disc,
		SUM(CASE WHEN si.product_kind = 'coin' THEN si.net ELSE 0 END) AS coin, SUM(si.vat_amount) AS vat
		FROM sale_items si JOIN sales s ON s.id = si.sale_id WHERE s.created_at >= :lo AND s.created_at < :hi`)
	if err != nil {
		return nil, err
	}
	for _, m := range items {
		L.add(domain.AccSales, -i64(m["gross"]))
		L.add(domain.AccSalesDisc, i64(m["disc"]))
		L.add(domain.AccGameRevenue, -i64(m["coin"]))
		L.add(domain.AccVatOut, -i64(m["vat"]))
	}
	pays, err := q(`SELECT sp.method, SUM(sp.amount) AS v FROM sale_payments sp JOIN sales s ON s.id = sp.sale_id
		WHERE s.created_at >= :lo AND s.created_at < :hi GROUP BY sp.method`)
	if err != nil {
		return nil, err
	}
	for _, m := range pays {
		switch str(m["method"]) {
		case "debt":
			L.add(domain.AccReceivable, i64(m["v"]))
		case "exchange_credit":
			L.add(domain.AccExchange, i64(m["v"]))
		default:
			L.add(moneyAcct(str(m["method"])), i64(m["v"]))
		}
	}
	L.add(domain.AccRounding, -b.num(`SELECT SUM(cash_rounding) FROM sales WHERE created_at >= :lo AND created_at < :hi`, a...))
	L.balance(before)

	// 2. Pembatalan penjualan (saat dibatalkan): balik pendapatan, uang kembali / utang dihapus.
	before = L.sum()
	items, err = q(`SELECT SUM(CASE WHEN si.product_kind <> 'coin' THEN si.gross ELSE 0 END) AS gross,
		SUM(CASE WHEN si.product_kind <> 'coin' THEN si.gross - si.net ELSE 0 END) AS disc,
		SUM(CASE WHEN si.product_kind = 'coin' THEN si.net ELSE 0 END) AS coin, SUM(si.vat_amount) AS vat
		FROM sale_items si JOIN sales s ON s.id = si.sale_id WHERE s.status = 'void' AND s.voided_at >= :lo AND s.voided_at < :hi`)
	if err != nil {
		return nil, err
	}
	for _, m := range items {
		L.add(domain.AccSales, i64(m["gross"]))
		L.add(domain.AccSalesDisc, -i64(m["disc"]))
		L.add(domain.AccGameRevenue, i64(m["coin"]))
		L.add(domain.AccVatOut, i64(m["vat"]))
	}
	voids, err := q(`SELECT s.payment_method AS pm, s.total, s.cash_rounding + s.void_cash_rounding AS rnd,
		COALESCE(d.status,'') AS dstatus, COALESCE(d.amount,0) AS damount
		FROM sales s LEFT JOIN customer_debts d ON d.sale_id = s.id WHERE s.status = 'void' AND s.voided_at >= :lo AND s.voided_at < :hi`)
	if err != nil {
		return nil, err
	}
	for _, m := range voids {
		L.add(domain.AccRounding, i64(m["rnd"]))
		if str(m["pm"]) == "debt" && str(m["dstatus"]) == "void" {
			L.add(domain.AccReceivable, -i64(m["damount"]))
		}
	}
	refunds, err := q(`SELECT ce.method, SUM(ce.amount) AS v FROM cash_entries ce JOIN sales s ON s.id = ce.ref_id
		WHERE ce.ref_table = 'sales' AND ce.kind = 'void_refund' AND s.voided_at >= :lo AND s.voided_at < :hi GROUP BY ce.method`)
	if err != nil {
		return nil, err
	}
	for _, m := range refunds {
		L.add(moneyAcct(str(m["method"])), i64(m["v"]))
	}
	L.balance(before)

	// 3. Pelunasan utang pembeli.
	before = L.sum()
	dps, err := q(`SELECT method, SUM(total) AS total, SUM(cash_rounding) AS rnd FROM debt_payments
		WHERE created_at >= :lo AND created_at < :hi GROUP BY method`)
	if err != nil {
		return nil, err
	}
	for _, m := range dps {
		L.add(moneyAcct(str(m["method"])), i64(m["total"])+i64(m["rnd"]))
		L.add(domain.AccReceivable, -i64(m["total"]))
		L.add(domain.AccRounding, -i64(m["rnd"]))
	}
	L.balance(before)

	// 4. Retur pembeli: retur penjualan + PPN; uang kembali, potong utang, atau kredit tukar barang.
	before = L.sum()
	items, err = q(`SELECT SUM(CASE WHEN si.product_kind <> 'coin' THEN ri.amount - ri.vat_amount ELSE 0 END) AS ret,
		SUM(CASE WHEN si.product_kind = 'coin' THEN ri.amount - ri.vat_amount ELSE 0 END) AS coin, SUM(ri.vat_amount) AS vat
		FROM customer_return_items ri JOIN customer_returns r ON r.id = ri.return_id JOIN sale_items si ON si.id = ri.sale_item_id
		WHERE r.created_at >= :lo AND r.created_at < :hi`)
	if err != nil {
		return nil, err
	}
	for _, m := range items {
		L.add(domain.AccSalesReturn, i64(m["ret"]))
		L.add(domain.AccGameRevenue, i64(m["coin"]))
		L.add(domain.AccVatOut, i64(m["vat"]))
	}
	rets, err := q(`SELECT r.total, r.cash_rounding AS rnd, s.payment_method AS pm,
		(SELECT COALESCE(SUM(amount),0) FROM cash_entries WHERE ref_table = 'customer_returns' AND ref_id = r.id) AS money,
		(SELECT COALESCE(SUM(amount),0) FROM sale_payments WHERE sale_id = r.exchange_sale_id AND method = 'exchange_credit') AS xc
		FROM customer_returns r JOIN sales s ON s.id = r.sale_id WHERE r.created_at >= :lo AND r.created_at < :hi`)
	if err != nil {
		return nil, err
	}
	for _, m := range rets {
		money, rnd, xc := i64(m["money"]), i64(m["rnd"]), i64(m["xc"])
		L.add(domain.AccCash, money)
		L.add(domain.AccRounding, rnd)
		L.add(domain.AccExchange, -xc)
		if rest := i64(m["total"]) + rnd + money - xc; rest != 0 && str(m["pm"]) == "debt" {
			L.add(domain.AccReceivable, -rest)
		}
	}
	L.balance(before)

	// 5. Donasi (titipan): masuk saat dicatat, kembali saat dibatalkan.
	before = L.sum()
	don := b.num(`SELECT SUM(amount) FROM donations WHERE created_at >= :lo AND created_at < :hi`, a...) -
		b.num(`SELECT SUM(amount) FROM donations WHERE status = 'void' AND voided_at >= :lo AND voided_at < :hi`, a...)
	L.add(domain.AccCash, don)
	L.add(domain.AccDonations, -don)
	L.balance(before)

	// 6. Mutasi stok (HPP, racikan, barang keluar, opname, penyesuaian nilai). Barang datang,
	//    retur supplier, dan stok awal dijurnal dari dokumennya (aturan 7–9).
	before = L.sum()
	//    Koreksi harga beli stok minus (stock_consumptions.corrected_at) dicatat pada saat koreksinya,
	//    bukan di tanggal penjualan lama: nilai mutasi di tanggal asalnya memakai harga sementara
	//    (original_cost_c), selisihnya masuk periode barang datang. Periode tutup buku tidak berubah.
	movs, err := q(`SELECT type, SUM(v) AS v FROM (
		SELECT m.type, m.value + COALESCE((SELECT SUM(CAST(ROUND(c.qty * (c.unit_cost_c - c.original_cost_c) / 100.0) AS INTEGER))
			FROM stock_consumptions c WHERE c.movement_id = m.id AND c.corrected_at IS NOT NULL AND c.original_cost_c IS NOT NULL), 0) AS v
		FROM stock_movements m WHERE m.created_at >= :lo AND m.created_at < :hi
		UNION ALL
		SELECT m.type, -CAST(ROUND(c.qty * (c.unit_cost_c - c.original_cost_c) / 100.0) AS INTEGER) AS v
		FROM stock_consumptions c JOIN stock_movements m ON m.id = c.movement_id
		WHERE c.corrected_at IS NOT NULL AND c.original_cost_c IS NOT NULL AND c.corrected_at >= :lo AND c.corrected_at < :hi
	) x WHERE type NOT IN ('receipt','receipt_cancel','supplier_return','supplier_exchange_in','opening','coin_in','coin_count')
		GROUP BY type`)
	if err != nil {
		return nil, err
	}
	for _, m := range movs {
		v := i64(m["v"])
		L.add(domain.AccInventory, v)
		switch str(m["type"]) {
		case "sale", "sale_void", "customer_return":
			L.add(domain.AccCOGS, -v)
		case "ingredient_open", "ingredient_open_cancel":
			L.add(domain.AccRecipeCost, -v)
		default:
			L.add(domain.AccStockLoss, -v)
		}
	}
	L.balance(before)

	// 7. Barang datang (saat dibuat) dan pembatalannya (saat dibatalkan).
	before = L.sum()
	for _, side := range []struct {
		where string
		sign  int64
	}{{`r.created_at >= :lo AND r.created_at < :hi`, 1}, {`r.status = 'cancelled' AND r.cancelled_at >= :lo AND r.cancelled_at < :hi`, -1}} {
		inv, err := q(`SELECT SUM(CASE WHEN p.kind = 'coin' THEN ri.net_total ELSE 0 END) AS coin, SUM(CASE WHEN p.kind <> 'coin' THEN ri.net_total ELSE 0 END) AS goods
			FROM receipt_items ri JOIN receipts r ON r.id = ri.receipt_id JOIN products p ON p.id = ri.product_id WHERE ` + side.where)
		if err != nil {
			return nil, err
		}
		for _, m := range inv {
			L.add(domain.AccInventory, side.sign*i64(m["goods"]))
			L.add(domain.AccGameCost, side.sign*i64(m["coin"]))
		}
		hd, err := q(`SELECT r.kind, r.payment, SUM(r.total) AS total, SUM(r.other_cost_other) AS other, SUM(r.inventory_total) AS inv
			FROM receipts r WHERE ` + side.where + ` GROUP BY r.kind, r.payment`)
		if err != nil {
			return nil, err
		}
		for _, m := range hd {
			total, other := i64(m["total"]), i64(m["other"])
			switch str(m["kind"]) {
			case "opening":
				L.add(domain.AccCapital, -side.sign*i64(m["inv"]))
			case "supplier_exchange":
				L.add(domain.AccSupplierClaim, -side.sign*i64(m["inv"]))
			default:
				if str(m["payment"]) == "credit" {
					L.add(domain.AccPayable, -side.sign*total)
				} else {
					L.add(domain.AccCash, -side.sign*total)
				}
				L.add(domain.AccCash, -side.sign*other)
			}
		}
	}
	L.balance(before)

	// 8. Pembayaran utang supplier (tunai / transfer). Potong utang dari retur dijurnal di aturan 9.
	before = L.sum()
	sps, err := q(`SELECT method, SUM(amount) AS v FROM supplier_payments WHERE method IN ('cash','transfer') AND created_at >= :lo AND created_at < :hi GROUP BY method`)
	if err != nil {
		return nil, err
	}
	for _, m := range sps {
		L.add(domain.AccPayable, i64(m["v"]))
		L.add(moneyAcct(str(m["method"])), -i64(m["v"]))
	}
	L.balance(before)

	// 9. Retur ke supplier: persediaan keluar dengan harga beli awal.
	before = L.sum()
	srs, err := q(`SELECT settlement, SUM(total_value) AS v FROM supplier_returns WHERE created_at >= :lo AND created_at < :hi GROUP BY settlement`)
	if err != nil {
		return nil, err
	}
	for _, m := range srs {
		v := i64(m["v"])
		L.add(domain.AccInventory, -v)
		switch str(m["settlement"]) {
		case "money":
			L.add(domain.AccCash, v)
		case "offset_debt":
			L.add(domain.AccPayable, v)
		default:
			L.add(domain.AccSupplierClaim, v)
		}
	}
	L.balance(before)

	// 10. Buku kas (Kas & Pengeluaran), menurut tanggal catatan; pembatalan saat dibatalkan.
	before = L.sum()
	acctExpr := `CASE c.kind WHEN 'expense' THEN '6-' || (1000 + c.id) WHEN 'income' THEN '7-' || (1000 + c.id) WHEN 'capital' THEN '` + domain.AccCapital + `' ELSE '` + domain.AccDrawing + `' END`
	for _, side := range []struct {
		where string
		sign  int64
	}{{`(:t0 = '' OR t.created_at >= :t0) AND MAX(t.txn_date, :t0d) >= :lod AND MAX(t.txn_date, :t0d) < :hi`, 1},
		{`t.status = 'cancelled' AND t.cancelled_at >= :lo AND t.cancelled_at < :hi`, -1}} {
		cts, err := q(`SELECT ` + acctExpr + ` AS acct, t.direction, t.source, SUM(t.amount) AS v FROM cash_txns t JOIN cash_categories c ON c.id = t.category_id
			WHERE ` + side.where + ` GROUP BY acct, t.direction, t.source`)
		if err != nil {
			return nil, err
		}
		for _, m := range cts {
			v := side.sign * i64(m["v"])
			if str(m["direction"]) == "out" {
				v = -v
			}
			L.add(moneyAcct(str(m["source"])), v)
			L.add(str(m["acct"]), -v)
		}
	}
	L.balance(before)

	// 11. Selisih kas saat tutup shift.
	before = L.sum()
	diff := b.num(`SELECT SUM(cash_diff) FROM shifts WHERE status = 'closed' AND closed_at >= :lo AND closed_at < :hi`, a...)
	L.add(domain.AccCash, diff)
	L.add(domain.AccCashDiff, -diff)
	L.balance(before)

	// 12. Jurnal umum.
	before = L.sum()
	jls, err := q(`SELECT l.account_code AS acct, SUM(l.debit - l.credit) AS v FROM journal_lines l JOIN journals j ON j.id = l.journal_id
		WHERE j.status = 'posted' AND j.jdate >= :lod AND j.jdate < :hi GROUP BY l.account_code`)
	if err != nil {
		return nil, err
	}
	for _, m := range jls {
		L.add(str(m["acct"]), i64(m["v"]))
	}
	L.balance(before)

	// 13. Aset tetap: pembelian, penyusutan per akhir bulan, pelepasan.
	if err := b.assetLines(L, r); err != nil {
		return nil, err
	}
	return L, nil
}

func (b *builder) openingDate() string {
	op, _ := domain.GetOpening(b.ctx, b.db)
	if op == nil {
		return ""
	}
	return op.OpenedAt[:10]
}

func (b *builder) assetLines(L ledger, r ledgerRange) error {
	assets, err := domain.ListAssets(b.ctx, b.db)
	if err != nil || len(assets) == 0 {
		return err
	}
	od := b.openingDate()
	now := domain.Now().Format(domain.TimeFormat)
	in := func(ts string) bool { return ts >= r.lo && ts < r.hi && ts <= now }
	before := L.sum()
	for i := range assets {
		as := &assets[i]
		if as.Status == "cancelled" {
			continue
		}
		if as.Source != "opening" {
			d := as.AcquiredDate
			if r.t0 != "" && d < r.t0[:10] {
				d = r.t0[:10]
			}
			if d >= r.lo[:10] && d < r.hi {
				L.add(domain.AccEquipment, as.Cost)
				L.add(moneyAcct(as.Source), -as.Cost)
			}
		}
		for _, e := range as.Schedule(od) {
			if in(e.Date + " 23:59:59") {
				L.add(domain.AccDepreciation, e.Amount)
				L.add(domain.AccAccumDep, -e.Amount)
			}
		}
		// Pelepasan di hari saldo awal (sebelum jamnya) dianggap terjadi tepat setelah saldo awal.
		dts := as.DisposedDate + " 00:00:01"
		if r.t0 != "" && dts <= r.t0 {
			dts = after1s(r.t0)
		}
		if as.Status == "disposed" && in(dts) {
			acc := as.AccumAt(od, as.DisposedDate)
			L.add(domain.AccAccumDep, acc)
			L.add(moneyAcct(as.DisposedSource), as.DisposedValue)
			L.add(domain.AccEquipment, -as.Cost)
			L.add(domain.AccDisposal, as.Cost-acc-as.DisposedValue)
		}
	}
	L.balance(before)
	return nil
}

// openingLedger: jurnal saldo awal.
func openingLedger(op *domain.Opening) ledger {
	L := ledger{}
	L.add(domain.AccCash, op.Cash)
	L.add(domain.AccBank, op.Bank)
	L.add(domain.AccReceivable, op.Receivable)
	L.add(domain.AccInventory, op.Inventory)
	L.add(domain.AccEquipment, op.Equipment)
	L.add(domain.AccAccumDep, -op.AccumDep)
	L.add(domain.AccPayable, -op.Payable)
	L.add(domain.AccOtherLiab, -op.OtherLiab)
	L.add(domain.AccDonations, -op.Donations)
	L.add(domain.AccCapital, -op.Equity)
	L.balance(0)
	return L
}

func mergeLedger(dst, src ledger) {
	for k, v := range src {
		dst.add(k, v)
	}
}
