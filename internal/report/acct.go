package report

// Laporan keuangan akuntansi v1.3.0 (docs/02-system/18): Laba Rugi, Perubahan Ekuitas, Neraca, Neraca Saldo.
// Format mengikuti laporan konvensional (gaya MYOB/Accurate): kode akun, kelompok, subtotal, total.

import (
	"sort"
	"strings"
	"time"

	"posmekar/internal/domain"
)

// Gaya baris laporan keuangan (kolom "_s").
const (
	RowHead  = "h" // judul kelompok
	RowAcct  = "a" // baris akun
	RowSub   = "t" // subtotal
	RowGrand = "g" // total utama
	RowSpace = "s" // baris kosong
)

// Statement adalah gaya tabel laporan keuangan.
const Statement = "statement"

type stmt struct {
	rows  []map[string]any
	chart map[string]domain.Account
}

func (s *stmt) head(name string) {
	s.rows = append(s.rows, map[string]any{"code": "", "name": name, "amount": nil, "_s": RowHead})
}
func (s *stmt) acct(code string, v int64) {
	n := code
	if a, ok := s.chart[code]; ok {
		n = a.Name
	}
	s.rows = append(s.rows, map[string]any{"code": code, "name": n, "amount": v, "_s": RowAcct})
}
func (s *stmt) line(name string, v int64) {
	s.rows = append(s.rows, map[string]any{"code": "", "name": name, "amount": v, "_s": RowAcct})
}
func (s *stmt) sub(name string, v int64) {
	s.rows = append(s.rows, map[string]any{"code": "", "name": name, "amount": v, "_s": RowSub})
}
func (s *stmt) grand(name string, v int64) {
	s.rows = append(s.rows, map[string]any{"code": "", "name": name, "amount": v, "_s": RowGrand})
}
func (s *stmt) space() {
	s.rows = append(s.rows, map[string]any{"code": "", "name": "", "amount": nil, "_s": RowSpace})
}

func (s *stmt) table(title string) Table {
	return Table{Title: title, Style: Statement, Rows: s.rows,
		Columns: []Column{{"code", "Kode", Text}, {"name", "Akun", Text}, {"amount", "Nilai", Money}}}
}

// codesWith: kode akun di ledger dengan awalan tertentu, urut.
func codesWith(L ledger, prefix string, always ...string) []string {
	seen := map[string]bool{}
	var out []string
	for k, v := range L {
		if strings.HasPrefix(k, prefix) && v != 0 {
			seen[k] = true
			out = append(out, k)
		}
	}
	for _, k := range always {
		if strings.HasPrefix(k, prefix) && !seen[k] {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

// profitOf: laba bersih dari akun 4–7 (kredit positif).
func profitOf(L ledger) int64 {
	var s int64
	for k, v := range L {
		if k != "" && k[0] >= '4' && k[0] <= '7' {
			s -= v
		}
	}
	return s
}

type plTotals struct {
	revenue, netSales, cogs, gross, opex, operating, other, net int64
}

// incomeStatementRows menyusun Laba Rugi dari ledger.
func incomeStatementRows(s *stmt, L ledger) plTotals {
	var t plTotals
	s.head("PENDAPATAN")
	for _, c := range []string{domain.AccSales, domain.AccSalesDisc, domain.AccSalesReturn} {
		if c == domain.AccSales || L[c] != 0 {
			s.acct(c, -L[c])
		}
		t.netSales -= L[c]
	}
	t.revenue = t.netSales
	var others []string
	for _, c := range codesWith(L, "4-") {
		if c != domain.AccSales && c != domain.AccSalesDisc && c != domain.AccSalesReturn {
			others = append(others, c)
		}
	}
	if len(others) > 0 {
		s.sub("Penjualan bersih", t.netSales)
	}
	for _, c := range others {
		s.acct(c, -L[c])
		t.revenue -= L[c]
	}
	s.sub("Total Pendapatan", t.revenue)
	s.space()
	s.head("HARGA POKOK PENJUALAN")
	for _, c := range codesWith(L, "5-", domain.AccCOGS) {
		s.acct(c, L[c])
		t.cogs += L[c]
	}
	s.sub("Total Harga Pokok Penjualan", t.cogs)
	t.gross = t.revenue - t.cogs
	s.grand("LABA KOTOR", t.gross)
	s.space()
	s.head("BEBAN OPERASIONAL")
	for _, c := range codesWith(L, "6-") {
		s.acct(c, L[c])
		t.opex += L[c]
	}
	s.sub("Total Beban Operasional", t.opex)
	t.operating = t.gross - t.opex
	s.grand("LABA OPERASIONAL", t.operating)
	if oc := codesWith(L, "7-"); len(oc) > 0 {
		s.space()
		s.head("PENDAPATAN (BEBAN) LAIN-LAIN")
		for _, c := range oc {
			s.acct(c, -L[c])
			t.other -= L[c]
		}
		s.sub("Total Pendapatan (Beban) Lain-lain", t.other)
	}
	t.net = t.operating + t.other
	s.space()
	s.grand("LABA (RUGI) BERSIH", t.net)
	return t
}

func (b *builder) chart() (map[string]domain.Account, error) {
	return domain.ChartMap(b.ctx, b.db)
}

func (b *builder) suspenseNote(L ledger) {
	if v := L[domain.AccSuspense]; v != 0 {
		b.rep.Notes = append(b.rep.Notes, "Perhatian: ada Selisih sistem "+FormatValue(-v, Money)+" (transaksi yang tidak bisa dipasangkan ke akun). Laporkan ke pengembang.")
	}
}

// ---------- Laba Rugi ----------

func (b *builder) incomeStatement() error {
	ch, err := b.chart()
	if err != nil {
		return err
	}
	b.clampToday()
	rg := ledgerRange{lo: b.rep.From, hi: b.rep.ToExcl}
	op, err := domain.GetOpening(b.ctx, b.db)
	if err != nil {
		return err
	}
	var note string
	if op != nil {
		od := op.OpenedAt[:10]
		switch {
		case b.rep.To < od:
			note = "Periode ini sebelum saldo awal (" + domain.DateText(od) + "), yaitu sebelum pembukuan dimulai. Angka hanya dari transaksi yang tercatat di aplikasi pada periode ini; kosong jika belum ada transaksi."
		default:
			rg.t0 = op.OpenedAt
			if b.rep.From <= od {
				rg.lo = after1s(op.OpenedAt)
				// Juga saat periode mulai di hari saldo awal: transaksi pagi/sore sebelum jam saldo awal sudah masuk angka saldo awal.
				note = "Pembukuan dimulai dari saldo awal " + domain.DateText(od) + " pukul " + op.OpenedAt[11:16] +
					". Transaksi sebelum itu tidak dihitung di laporan keuangan karena hasilnya (uang dan stok) sudah masuk angka saldo awal; transaksi tersebut tetap ada di laporan penjualan."
			}
		}
	}
	L, err := b.buildLedger(rg)
	if err != nil {
		return err
	}
	s := &stmt{chart: ch}
	t := incomeStatementRows(s, L)
	b.rep.Cards = []Card{
		{Label: "Penjualan bersih", Value: t.netSales, Kind: Money, Note: "tanpa PPN, setelah potongan & retur"},
		{Label: "Laba kotor", Value: t.gross, Kind: Money, Note: "margin " + FormatValue(pct(t.gross, t.revenue), Pct)},
		{Label: "Beban operasional", Value: t.opex, Kind: Money},
		{Label: "Laba bersih", Value: t.net, Kind: Money, Note: "margin " + FormatValue(pct(t.net, t.revenue), Pct)},
	}
	b.rep.Tables = []Table{s.table("")}
	b.rep.Notes = []string{
		"Disusun dari transaksi aplikasi (akrual): penjualan diakui saat transaksi, termasuk penjualan utang; pembelian barang menjadi HPP saat terjual.",
		"Beban operasional dari menu Kas & Pengeluaran menurut tanggal catatan, ditambah penyusutan aset tetap per akhir bulan.",
		"Setoran modal dan prive tidak masuk laba rugi; lihat Laporan Perubahan Ekuitas.",
	}
	if note != "" {
		b.rep.Notes = append(b.rep.Notes, note)
	}
	b.suspenseNote(L)
	return nil
}

// ---------- Neraca ----------

// position: saldo akun per akhir tanggal d, dengan tutup buku tahunan otomatis.
// before = saldo awal + transaksi sebelum 1 Januari tahun d; year = transaksi tahun berjalan s.d. d.
func (b *builder) position(d string) (op *domain.Opening, before, year ledger, err error) {
	op, err = domain.GetOpening(b.ctx, b.db)
	if err != nil {
		return
	}
	if op == nil {
		err = domain.Bad("Isi saldo awal dulu di menu Keuangan > Saldo awal.")
		return
	}
	if d < op.OpenedAt[:10] {
		err = domain.Bad("Tanggal sebelum saldo awal (" + domain.DateText(op.OpenedAt[:10]) + ").")
		return
	}
	t0 := op.OpenedAt
	lo := after1s(t0)
	ys := d[:4] + "-01-01"
	hi := nextDay(d)
	before = openingLedger(op)
	if ys > lo {
		var x ledger
		if x, err = b.buildLedger(ledgerRange{lo: lo, hi: ys, t0: t0}); err != nil {
			return
		}
		mergeLedger(before, x)
		lo = ys
	}
	year, err = b.buildLedger(ledgerRange{lo: lo, hi: hi, t0: t0})
	return
}

func nextDay(d string) string {
	t, err := time.ParseInLocation("2006-01-02", d, time.Local)
	if err != nil {
		return d
	}
	return t.AddDate(0, 0, 1).Format("2006-01-02")
}

// equityParts: modal pemilik (termasuk laba & prive tahun lalu), prive tahun ini, laba tahun berjalan.
func equityParts(before, year ledger) (capital, drawing, profit int64) {
	capital = -(before[domain.AccCapital] + year[domain.AccCapital]) + profitOf(before) - before[domain.AccDrawing]
	drawing = year[domain.AccDrawing]
	profit = profitOf(year)
	return
}

func (b *builder) clampToday() {
	if t := domain.Now().Format("2006-01-02"); b.rep.To > t {
		b.rep.To = t
		b.rep.ToExcl = nextDay(t)
	}
}

func (b *builder) balanceSheet() error {
	b.clampToday()
	d := b.rep.To
	ch, err := b.chart()
	if err != nil {
		return err
	}
	_, before, year, err := b.position(d)
	if err != nil {
		return err
	}
	all := ledger{}
	mergeLedger(all, before)
	mergeLedger(all, year)
	b.rep.Period = "Per " + domain.DateText(d)
	b.rep.PeriodKey = "date"

	s := &stmt{chart: ch}
	group := func(title string, codes []string, sign int64) int64 {
		var t int64
		for _, c := range codes {
			s.acct(c, sign*all[c])
			t += sign * all[c]
		}
		s.sub("Total "+title, t)
		return t
	}
	s.head("ASET")
	s.head("Aset Lancar")
	cur := group("Aset Lancar", codesWith(all, "1-1", domain.AccCash, domain.AccBank, domain.AccReceivable, domain.AccInventory), 1)
	s.head("Aset Tetap")
	fixed := group("Aset Tetap", codesWith(all, "1-2", domain.AccEquipment, domain.AccAccumDep), 1)
	assets := cur + fixed
	s.grand("TOTAL ASET", assets)
	s.space()
	s.head("LIABILITAS")
	s.head("Liabilitas Jangka Pendek")
	liabCodes := codesWith(all, "2-", domain.AccPayable)
	if all[domain.AccSuspense] != 0 {
		liabCodes = append(liabCodes, domain.AccSuspense)
	}
	liab := group("Liabilitas", liabCodes, -1)
	s.space()
	s.head("EKUITAS")
	capital, drawing, profit := equityParts(before, year)
	s.acct(domain.AccCapital, capital)
	s.acct(domain.AccDrawing, -drawing)
	s.acct(domain.AccCurrentProfit, profit)
	equity := capital - drawing + profit
	s.sub("Total Ekuitas", equity)
	s.grand("TOTAL LIABILITAS DAN EKUITAS", liab+equity)

	b.rep.Cards = []Card{
		{Label: "Total aset", Value: assets, Kind: Money},
		{Label: "Total liabilitas", Value: liab, Kind: Money},
		{Label: "Total ekuitas", Value: equity, Kind: Money},
		{Label: "Keseimbangan", Value: balanceText(assets - liab - equity), Kind: Text, Note: "aset = liabilitas + ekuitas"},
	}
	b.rep.Tables = []Table{s.table("")}
	b.rep.Notes = []string{
		"Modal pemilik = saldo awal + setoran modal + laba tahun-tahun sebelumnya − prive tahun-tahun sebelumnya (tutup buku akhir tahun otomatis).",
		"Persediaan memakai nilai FIFO dari transaksi. Koreksi harga beli barang yang terjual saat stok minus dicatat pada tanggal barang datang, sehingga periode yang sudah ditutup tidak berubah.",
	}
	b.suspenseNote(all)
	return nil
}

func balanceText(diff int64) string {
	if diff == 0 {
		return "Seimbang"
	}
	return "Selisih " + FormatValue(diff, Money)
}

// ---------- Perubahan Ekuitas ----------

func (b *builder) equityChanges() error {
	b.clampToday()
	op, err := domain.GetOpening(b.ctx, b.db)
	if err != nil {
		return err
	}
	if op == nil {
		return domain.Bad("Isi saldo awal dulu di menu Keuangan > Saldo awal.")
	}
	od := op.OpenedAt[:10]
	if b.rep.To < od {
		return domain.Bad("Periode sebelum saldo awal (" + domain.DateText(od) + ").")
	}
	from := b.rep.From
	if from < od {
		from = od
	}
	// Modal awal = ekuitas pada awal periode.
	var start int64
	startLabel := "Modal awal per " + domain.DateText(from)
	lo := after1s(op.OpenedAt)
	if from == od {
		start = op.Equity
		startLabel = "Modal awal (saldo awal " + domain.DateText(od) + ")"
	} else {
		prevDay := mustAddDays(from, -1)
		_, bf, yr, err := b.position(prevDay)
		if err != nil {
			return err
		}
		c, dr, p := equityParts(bf, yr)
		start = c - dr + p
		lo = from
	}
	rg := ledgerRange{lo: lo, hi: b.rep.ToExcl, t0: op.OpenedAt}
	L, err := b.buildLedger(rg)
	if err != nil {
		return err
	}
	// Koreksi modal lewat Jurnal umum dipisah dari setoran modal (kategori kas).
	koreksi := -b.num(`SELECT SUM(l.debit - l.credit) FROM journal_lines l JOIN journals j ON j.id = l.journal_id
		WHERE j.status = 'posted' AND j.jdate >= :lod AND j.jdate < :hi AND l.account_code = '`+domain.AccCapital+`'`, rg.args()...)
	setoran := -L[domain.AccCapital] - koreksi
	prive := L[domain.AccDrawing]
	profit := profitOf(L)
	end := start + setoran + koreksi + profit - prive
	s := &stmt{}
	s.sub(startLabel, start)
	s.space()
	// Gaya buku teks/MYOB: laba di penambahan, rugi di pengurangan (angka positif).
	plus, minus := setoran, prive
	s.head("Ditambah")
	s.line("Setoran modal", setoran)
	if koreksi > 0 {
		s.line("Koreksi modal (jurnal umum)", koreksi)
		plus += koreksi
	}
	if profit >= 0 {
		s.line("Laba bersih periode ini", profit)
		plus += profit
	}
	s.sub("Jumlah penambahan", plus)
	s.head("Dikurangi")
	s.line("Prive (pengambilan pribadi)", prive)
	if koreksi < 0 {
		s.line("Koreksi modal (jurnal umum)", -koreksi)
		minus -= koreksi
	}
	if profit < 0 {
		s.line("Rugi bersih periode ini", -profit)
		minus -= profit
	}
	s.sub("Jumlah pengurangan", minus)
	s.space()
	s.sub("Kenaikan (penurunan) modal", plus-minus)
	s.space()
	s.grand("Modal akhir per "+domain.DateText(b.rep.To), end)
	if from != b.rep.From {
		b.rep.Period = domain.DateText(from) + " – " + domain.DateText(b.rep.To)
	}
	b.rep.Cards = []Card{
		{Label: "Modal awal", Value: start, Kind: Money},
		{Label: "Laba bersih", Value: profit, Kind: Money},
		{Label: "Setoran − prive", Value: setoran + koreksi - prive, Kind: Money, Note: map[bool]string{true: "termasuk koreksi jurnal"}[koreksi != 0]},
		{Label: "Modal akhir", Value: end, Kind: Money, Note: "sama dengan total ekuitas di Neraca"},
	}
	b.rep.Tables = []Table{{Style: Statement, Rows: s.rows, Columns: []Column{{"code", "", Text}, {"name", "Keterangan", Text}, {"amount", "Nilai", Money}}}}
	b.rep.Notes = []string{"Setoran modal dan prive dari menu Kas & Pengeluaran (kategori Setoran modal / Prive) serta Jurnal umum ke akun Modal pemilik / Prive."}
	b.suspenseNote(L)
	return nil
}

func mustAddDays(d string, n int) string {
	t, err := time.ParseInLocation("2006-01-02", d, time.Local)
	if err != nil {
		return d
	}
	return t.AddDate(0, 0, n).Format("2006-01-02")
}

// ---------- Neraca Saldo ----------

func (b *builder) trialBalance() error {
	b.clampToday()
	d := b.rep.To
	ch, err := b.chart()
	if err != nil {
		return err
	}
	_, before, year, err := b.position(d)
	if err != nil {
		return err
	}
	b.rep.Period = "Per " + domain.DateText(d)
	b.rep.PeriodKey = "date"
	all := ledger{}
	for k, v := range before {
		if k[0] <= '3' || k[0] == '9' {
			all.add(k, v)
		}
	}
	mergeLedger(all, year)
	// laba & prive tahun lalu sudah ditutup ke modal pemilik
	all.add(domain.AccCapital, -profitOf(before)+before[domain.AccDrawing])
	all[domain.AccDrawing] = year[domain.AccDrawing]
	codes := make([]string, 0, len(all))
	for k, v := range all {
		if v != 0 {
			codes = append(codes, k)
		}
	}
	sort.Strings(codes)
	var rows []map[string]any
	var td, tc int64
	for _, c := range codes {
		n := c
		if a, ok := ch[c]; ok {
			n = a.Name
		}
		r := map[string]any{"code": c, "name": n, "debit": nil, "credit": nil}
		if v := all[c]; v > 0 {
			r["debit"] = v
			td += v
		} else {
			r["credit"] = -v
			tc -= v
		}
		rows = append(rows, r)
	}
	b.rep.Cards = []Card{
		{Label: "Total debit", Value: td, Kind: Money},
		{Label: "Total kredit", Value: tc, Kind: Money},
		{Label: "Keseimbangan", Value: balanceText(td - tc), Kind: Text},
	}
	b.rep.Tables = []Table{{Columns: []Column{{"code", "Kode", Text}, {"name", "Akun", Text}, {"debit", "Debit", Money}, {"credit", "Kredit", Money}},
		Rows: rows, Total: map[string]any{"name": "Total", "debit": td, "credit": tc}}}
	b.rep.Notes = []string{"Saldo semua akun per tanggal itu. Akun pendapatan dan beban berisi tahun berjalan saja; tahun sebelumnya sudah ditutup ke Modal pemilik."}
	b.suspenseNote(all)
	return nil
}
