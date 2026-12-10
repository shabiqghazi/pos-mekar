// Package report menyusun laporan tahap 1 (docs/02-system/06 §1).
// Satu struktur Report dipakai untuk tiga keluaran: JSON (layar), Excel, dan PDF,
// sehingga isi ketiganya selalu sama.
package report

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"
	"time"

	"posmekar/internal/domain"
)

// Jenis kolom.
const (
	Text  = "text"
	Money = "money" // rupiah, bilangan bulat
	Int   = "int"
	Pct   = "pct" // persen, float64
)

// Column adalah satu kolom tabel.
type Column struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Kind  string `json:"kind"`
}

// Card adalah angka ringkas di atas laporan.
type Card struct {
	Label string `json:"label"`
	Value any    `json:"value"`
	Kind  string `json:"kind"`
	Note  string `json:"note,omitempty"`
}

// Table adalah satu tabel rincian. Total boleh nil.
type Table struct {
	Key       string           `json:"key,omitempty"`
	Style     string           `json:"style,omitempty"` // "statement": laporan keuangan (baris berkolom _s)
	TotalRows int              `json:"total_rows"`
	Page      int              `json:"page,omitempty"`
	PerPage   int              `json:"per_page,omitempty"`
	Title     string           `json:"title,omitempty"`
	Columns   []Column         `json:"columns"`
	Rows      []map[string]any `json:"rows"`
	Total     map[string]any   `json:"total,omitempty"`
}

// Report adalah hasil satu laporan.
type Report struct {
	Kind      string            `json:"kind"`
	Title     string            `json:"title"`
	Period    string            `json:"period"`     // teks periode, mis. "Desember 2026"
	PeriodKey string            `json:"period_key"` // day/week/month/year/now
	From      string            `json:"from"`       // YYYY-MM-DD
	To        string            `json:"to"`         // YYYY-MM-DD
	Store     string            `json:"store"`
	Generated string            `json:"generated"`
	Cards     []Card            `json:"cards"`
	Tables    []Table           `json:"tables"`
	Notes     []string          `json:"notes,omitempty"`
	ToExcl    string            `json:"to_excl"` // sehari setelah To (batas atas query)
	Filters   map[string]string `json:"filters"` // filter aktif, dicetak di Excel/PDF
	Charts    []Chart           `json:"charts,omitempty"`
}

// Series adalah satu deret nilai grafik.
type Series struct {
	Name   string  `json:"name"`
	Values []int64 `json:"values"`
}

// Chart adalah grafik batang sederhana (docs/02-system/11 §5).
type Chart struct {
	Title  string   `json:"title"`
	Type   string   `json:"type"` // "bar"
	Labels []string `json:"labels"`
	Series []Series `json:"series"`
}

// Kinds adalah daftar jenis laporan dan judulnya (urutan menu).
var Kinds = []struct {
	Key, Title string
	Snapshot   bool // posisi saat ini: abaikan periode
}{
	{"sales", "Ringkasan Penjualan", false},
	{"transactions", "Daftar Transaksi", false},
	{"gross-profit", "Laba Kotor", false},
	{"profit-loss", "Laba", false},
	{"income-statement", "Laba Rugi", false},
	{"equity-changes", "Perubahan Ekuitas", false},
	{"balance-sheet", "Neraca", false},
	{"trial-balance", "Neraca Saldo", false},
	{"cash-flow", "Arus Kas", false},
	{"vat", "PPN", false},
	{"stock", "Stok", true},
	{"stock-idle", "Stok Tidak Laku", true},
	{"product-sales", "Penjualan per Barang", false},
	{"sales-by-cashier", "Penjualan per Kasir", false},
	{"sales-by-hour", "Penjualan per Jam", false},
	{"sales-by-member", "Penjualan per Member", false},
	{"sales-by-payment", "Penjualan per Metode Bayar", false},
	{"customer-debts", "Utang Pembeli", true},
	{"supplier-debts", "Utang Supplier", true},
	{"shifts", "Rekap Shift", false},
	{"voids-returns", "Batal & Retur", false},
	{"stock-out", "Barang Keluar", false},
	{"receipts", "Barang Datang", false},
	{"ingredient-openings", "Buka Bahan", false},
}

func kindInfo(kind string) (title string, snapshot, ok bool) {
	if kind == "top-products" { // tautan lama
		kind = "product-sales"
	}
	for _, k := range Kinds {
		if k.Key == kind {
			return k.Title, k.Snapshot, true
		}
	}
	return "", false, false
}

// Options adalah parameter laporan.
type Options struct {
	Period string // day, week, month, year
	Date   string // YYYY-MM-DD, default hari ini
	Sort   string // nama kolom urutan
	Dir    string // asc / desc
	From   string // period=range
	To     string
	// Filter laporan penjualan per barang / barang datang.
	CategoryID *int64 // 0 = tanpa kategori
	Q          string
	By         string // product (default) / unit
	Days       int    // stock-idle: tidak terjual sejak N hari (30/60/90)
	Finance    bool   // profit-loss: tampilkan sampai laba bersih (izin finance.view)
	SupplierID *int64
	UserID     *int64
	StationID  *int64
	Method     string // transactions: cash/qris/transfer/debt/exchange
	State      string // transactions: completed/void/returned/exchange
}

var bulan = []string{"", "Januari", "Februari", "Maret", "April", "Mei", "Juni", "Juli", "Agustus", "September", "Oktober", "November", "Desember"}
var hari = []string{"Minggu", "Senin", "Selasa", "Rabu", "Kamis", "Jumat", "Sabtu"}

// DateID menulis tanggal Indonesia: "5 Desember 2026".
func DateID(t time.Time) string {
	return fmt.Sprintf("%d %s %d", t.Day(), bulan[t.Month()], t.Year())
}

// periodRange menghitung tanggal awal/akhir dan teks periode.
func periodRange(period, date, fromS, toS string) (from, to time.Time, label string, err error) {
	if period == "range" {
		from, err = time.ParseInLocation("2006-01-02", fromS, time.Local)
		if err == nil {
			to, err = time.ParseInLocation("2006-01-02", toS, time.Local)
		}
		if err != nil {
			return from, to, "", domain.Bad("Isi tanggal awal dan akhir")
		}
		if to.Before(from) {
			return from, to, "", domain.Bad("Tanggal akhir harus sesudah tanggal awal")
		}
		if to.After(from.AddDate(3, 0, 0)) {
			return from, to, "", domain.Bad("Rentang laporan maksimal 3 tahun")
		}
		return from, to, DateID(from) + " – " + DateID(to), nil
	}
	d := domain.Now()
	if date != "" {
		d, err = time.ParseInLocation("2006-01-02", date, time.Local)
		if err != nil {
			return from, to, "", domain.Bad("Tanggal tidak valid")
		}
	}
	d = time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, time.Local)
	switch period {
	case "", "day":
		return d, d, hari[d.Weekday()] + ", " + DateID(d), nil
	case "week":
		off := (int(d.Weekday()) + 6) % 7 // Senin = 0
		from = d.AddDate(0, 0, -off)
		to = from.AddDate(0, 0, 6)
		return from, to, DateID(from) + " – " + DateID(to), nil
	case "month":
		from = time.Date(d.Year(), d.Month(), 1, 0, 0, 0, 0, time.Local)
		to = from.AddDate(0, 1, -1)
		return from, to, bulan[d.Month()] + " " + strconv.Itoa(d.Year()), nil
	case "year":
		from = time.Date(d.Year(), 1, 1, 0, 0, 0, 0, time.Local)
		to = time.Date(d.Year(), 12, 31, 0, 0, 0, 0, time.Local)
		return from, to, "Tahun " + strconv.Itoa(d.Year()), nil
	}
	return from, to, "", domain.Bad("Periode tidak dikenal")
}

// Build menyusun laporan.
func Build(ctx context.Context, db *sql.DB, kind string, opt Options) (*Report, error) {
	title, snapshot, ok := kindInfo(kind)
	if !ok {
		return nil, domain.NotFound("Jenis laporan tidak dikenal")
	}
	now := domain.Now()
	if kind == "top-products" { // alias: Terlaris = penjualan per barang urut jumlah
		kind = "product-sales"
		if opt.Sort == "value" {
			opt.Sort = "net"
		} else if opt.Sort == "" {
			opt.Sort = "qty"
		}
	}
	rep := &Report{Kind: kind, Title: "Laporan " + title, Generated: now.Format(domain.TimeFormat)}
	if kind == "balance-sheet" || kind == "trial-balance" {
		rep.Title = title
	}
	var st struct{ name string }
	_ = db.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = 'store_name'`).Scan(&st.name)
	rep.Store = st.name
	if snapshot {
		rep.PeriodKey = "now"
		rep.Period = "Posisi " + DateID(now) + " pukul " + now.Format("15:04")
		rep.From, rep.To = now.Format("2006-01-02"), now.Format("2006-01-02")
	} else {
		from, to, label, err := periodRange(opt.Period, opt.Date, opt.From, opt.To)
		if err != nil {
			return nil, err
		}
		if opt.Period == "" {
			opt.Period = "day"
		}
		rep.PeriodKey = opt.Period
		rep.Period = label
		rep.From, rep.To = from.Format("2006-01-02"), to.Format("2006-01-02")
	}
	to, _ := time.ParseInLocation("2006-01-02", rep.To, time.Local)
	rep.ToExcl = to.AddDate(0, 0, 1).Format("2006-01-02")
	rep.Filters = map[string]string{}
	b := &builder{ctx: ctx, db: db, rep: rep, opt: opt}
	var err error
	switch kind {
	case "sales":
		err = b.sales()
	case "vat":
		err = b.vat()
	case "gross-profit":
		err = b.grossProfit()
	case "profit-loss":
		err = b.profitLoss()
	case "cash-flow":
		err = b.cashFlow()
	case "income-statement":
		err = b.incomeStatement()
	case "equity-changes":
		err = b.equityChanges()
	case "balance-sheet":
		err = b.balanceSheet()
	case "trial-balance":
		err = b.trialBalance()
	case "stock":
		err = b.stock()
	case "stock-idle":
		err = b.stockIdle()
	case "product-sales", "top-products":
		err = b.productSales()
	case "transactions":
		err = b.transactions()
	case "sales-by-cashier":
		err = b.byCashier()
	case "sales-by-hour":
		err = b.byHour()
	case "sales-by-member":
		err = b.byMember()
	case "sales-by-payment":
		err = b.byPayment()
	case "customer-debts":
		err = b.customerDebts()
	case "supplier-debts":
		err = b.supplierDebts()
	case "shifts":
		err = b.shifts()
	case "voids-returns":
		err = b.voidsReturns()
	case "stock-out":
		err = b.stockOut()
	case "receipts":
		err = b.receipts()
	case "ingredient-openings":
		err = b.ingredientOpenings()
	}
	if err != nil {
		return nil, err
	}
	for i := range rep.Tables {
		if rep.Tables[i].Rows == nil {
			rep.Tables[i].Rows = []map[string]any{}
		}
	}
	return rep, nil
}

// FileName membuat nama file unduhan, mis. Laporan-Penjualan-2026-12.xlsx.
func (r *Report) FileName(ext string) string {
	name := strings.NewReplacer(" & ", "-", " ", "-").Replace(r.Title)
	var suffix string
	switch r.PeriodKey {
	case "month":
		suffix = r.From[:7]
	case "year":
		suffix = r.From[:4]
	case "range":
		suffix = r.From + "-sd-" + r.To
	case "week":
		suffix = r.From + "-sd-" + r.To
	case "date":
		suffix = r.To
	default:
		suffix = r.From
	}
	return name + "-" + suffix + "." + ext
}

// FormatValue menulis nilai sel sebagai teks (untuk PDF).
func FormatValue(v any, kind string) string {
	switch kind {
	case Money, Int:
		n, ok := toInt(v)
		if !ok {
			return fmt.Sprint(valueOrEmpty(v))
		}
		return Thousands(n)
	case Pct:
		f, ok := toFloat(v)
		if !ok {
			return fmt.Sprint(valueOrEmpty(v))
		}
		return strings.Replace(strconv.FormatFloat(f, 'f', 1, 64), ".", ",", 1) + "%"
	}
	return fmt.Sprint(valueOrEmpty(v))
}

// AcctValue menulis angka gaya laporan keuangan: minus dalam kurung, nol sebagai "-".
func AcctValue(v any) string {
	n, ok := toInt(v)
	if !ok {
		return fmt.Sprint(valueOrEmpty(v))
	}
	if n == 0 {
		return "-"
	}
	if n < 0 {
		return "(" + Thousands(-n) + ")"
	}
	return Thousands(n)
}

func valueOrEmpty(v any) any {
	if v == nil {
		return ""
	}
	return v
}

// Thousands menulis 12500 sebagai "12.500".
func Thousands(n int64) string {
	neg := n < 0
	if neg {
		n = -n
	}
	s := strconv.FormatInt(n, 10)
	var b strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(c)
	}
	if neg {
		return "-" + b.String()
	}
	return b.String()
}

func toInt(v any) (int64, bool) {
	switch x := v.(type) {
	case int64:
		return x, true
	case int:
		return int64(x), true
	case float64:
		return int64(x), true
	}
	return 0, false
}

func toFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case int64:
		return float64(x), true
	case int:
		return float64(x), true
	}
	return 0, false
}

// tableKey memberi kunci tabel: product-sales memakai sold/unsold, lainnya
// dari judul (huruf kecil, tanpa spasi) atau t<indeks>.
func tableKey(kind string, i int, title string) string {
	if kind == "transactions" {
		return "trx"
	}
	if kind == "product-sales" {
		if i == 0 {
			return "sold"
		}
		if i == 1 {
			return "unsold"
		}
	}
	var b []rune
	for _, c := range strings.ToLower(title) {
		switch {
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9':
			b = append(b, c)
		case c == ' ' || c == '-':
			if len(b) > 0 && b[len(b)-1] != '-' {
				b = append(b, '-')
			}
		}
	}
	k := strings.Trim(string(b), "-")
	if k == "" {
		k = fmt.Sprintf("t%d", i)
	}
	return k
}

// Paginate memotong baris tiap tabel sesuai halaman (pages[key], mulai 1) dan
// per halaman. Baris Total dan kartu tetap dari seluruh baris. Hanya untuk
// JSON layar; ekspor memakai laporan utuh.
func (r *Report) Paginate(pages map[string]int, per int) {
	if per != 25 && per != 100 {
		per = 50
	}
	for i := range r.Tables {
		t := &r.Tables[i]
		t.Key = tableKey(r.Kind, i, t.Title)
		t.TotalRows = len(t.Rows)
		if t.Style == Statement { // laporan keuangan: satu halaman utuh
			t.PerPage, t.Page = len(t.Rows)+1, 1
			continue
		}
		t.PerPage = per
		pg := pages[t.Key]
		if pg < 1 {
			pg = 1
		}
		if max := (len(t.Rows) + per - 1) / per; pg > max && max > 0 {
			pg = max
		}
		t.Page = pg
		lo, hi := (pg-1)*per, pg*per
		if lo > len(t.Rows) {
			lo = len(t.Rows)
		}
		if hi > len(t.Rows) {
			hi = len(t.Rows)
		}
		t.Rows = t.Rows[lo:hi]
	}
}
