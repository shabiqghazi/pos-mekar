package domain

// Akuntansi v1.3.0 (docs/02-system/18-laporan-keuangan.md): bagan akun, saldo awal,
// aset tetap & penyusutan, jurnal umum, dan tutup buku. Jurnal transaksi harian
// dibentuk oleh paket report dari data transaksi; di sini hanya data yang diisi manusia.

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"
	"time"
)

// Account adalah satu akun di bagan akun.
type Account struct {
	Code  string `json:"code"`
	Name  string `json:"name"`
	Group string `json:"group"` // asset, liability, equity, revenue, cogs, expense, other
	Sub   string `json:"sub"`   // judul kelompok di laporan
	Fixed bool   `json:"fixed"` // akun bawaan (bukan dari kategori kas)
}

// Kode akun bawaan.
const (
	AccCash          = "1-1100"
	AccBank          = "1-1200"
	AccReceivable    = "1-1300"
	AccSupplierClaim = "1-1350"
	AccInventory     = "1-1400"
	AccEquipment     = "1-2100"
	AccAccumDep      = "1-2190"
	AccPayable       = "2-1100"
	AccVatOut        = "2-1200"
	AccDonations     = "2-1300"
	AccExchange      = "2-1400"
	AccOtherLiab     = "2-1900"
	AccCapital       = "3-1000"
	AccDrawing       = "3-2000"
	AccCurrentProfit = "3-9000"
	AccSales         = "4-1100"
	AccSalesDisc     = "4-1200"
	AccSalesReturn   = "4-1300"
	AccGameRevenue   = "4-2100"
	AccCOGS          = "5-1100"
	AccRecipeCost    = "5-1200"
	AccStockLoss     = "5-1300"
	AccGameCost      = "5-2100"
	AccDepreciation  = "6-9100"
	AccCashDiff      = "7-9100"
	AccRounding      = "7-9200"
	AccDisposal      = "7-9300"
	AccSuspense      = "9-9999"
)

// FixedAccounts: akun bawaan, urut kode.
var FixedAccounts = []Account{
	{AccCash, "Kas (laci & brankas)", "asset", "Aset Lancar", true},
	{AccBank, "Bank (QRIS & transfer)", "asset", "Aset Lancar", true},
	{AccReceivable, "Piutang usaha (utang pembeli)", "asset", "Aset Lancar", true},
	{AccSupplierClaim, "Piutang retur supplier", "asset", "Aset Lancar", true},
	{AccInventory, "Persediaan barang dagang", "asset", "Aset Lancar", true},
	{AccEquipment, "Peralatan & perlengkapan toko", "asset", "Aset Tetap", true},
	{AccAccumDep, "Akumulasi penyusutan", "asset", "Aset Tetap", true},
	{AccPayable, "Utang usaha (supplier)", "liability", "Liabilitas Jangka Pendek", true},
	{AccVatOut, "PPN keluaran", "liability", "Liabilitas Jangka Pendek", true},
	{AccDonations, "Titipan donasi", "liability", "Liabilitas Jangka Pendek", true},
	{AccExchange, "Kredit tukar barang", "liability", "Liabilitas Jangka Pendek", true},
	{AccOtherLiab, "Utang lain-lain", "liability", "Liabilitas Jangka Pendek", true},
	{AccCapital, "Modal pemilik", "equity", "Ekuitas", true},
	{AccDrawing, "Prive", "equity", "Ekuitas", true},
	{AccCurrentProfit, "Laba tahun berjalan", "equity", "Ekuitas", true},
	{AccSales, "Penjualan", "revenue", "Pendapatan", true},
	{AccSalesDisc, "Potongan penjualan", "revenue", "Pendapatan", true},
	{AccSalesReturn, "Retur penjualan", "revenue", "Pendapatan", true},
	{AccGameRevenue, "Pendapatan permainan koin", "revenue", "Pendapatan", true},
	{AccCOGS, "Harga pokok penjualan", "cogs", "Harga Pokok Penjualan", true},
	{AccRecipeCost, "Biaya bahan racikan", "cogs", "Harga Pokok Penjualan", true},
	{AccStockLoss, "Selisih & kerugian persediaan", "cogs", "Harga Pokok Penjualan", true},
	{AccGameCost, "Biaya permainan koin", "cogs", "Harga Pokok Penjualan", true},
	{AccDepreciation, "Beban penyusutan", "expense", "Beban Operasional", true},
	{AccCashDiff, "Selisih kas kasir", "other", "Pendapatan (Beban) Lain-lain", true},
	{AccRounding, "Pembulatan tunai", "other", "Pendapatan (Beban) Lain-lain", true},
	{AccDisposal, "Laba (rugi) pelepasan aset tetap", "other", "Pendapatan (Beban) Lain-lain", true},
	{AccSuspense, "Selisih sistem (perlu diperiksa)", "liability", "Liabilitas Jangka Pendek", true},
}

// CashCategoryAccount memberi kode akun kategori kas: biaya 6-1xxx, pendapatan lain 7-1xxx,
// setoran modal = Modal pemilik, prive = Prive.
func CashCategoryAccount(kind string, id int64) string {
	switch kind {
	case "expense":
		return fmt.Sprintf("6-%d", 1000+id)
	case "income":
		return fmt.Sprintf("7-%d", 1000+id)
	case "capital":
		return AccCapital
	case "drawing":
		return AccDrawing
	}
	return AccSuspense
}

// Chart mengembalikan bagan akun lengkap (akun bawaan + akun dari kategori kas), urut kode.
func Chart(ctx context.Context, q Q) ([]Account, error) {
	out := append([]Account{}, FixedAccounts...)
	rows, err := q.QueryContext(ctx, `SELECT id, name, kind FROM cash_categories WHERE kind IN ('expense','income') ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var name, kind string
		if err := rows.Scan(&id, &name, &kind); err != nil {
			return nil, err
		}
		a := Account{Code: CashCategoryAccount(kind, id), Name: name, Group: "expense", Sub: "Beban Operasional"}
		if kind == "income" {
			a.Group, a.Sub = "other", "Pendapatan (Beban) Lain-lain"
		}
		out = append(out, a)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Code < out[j].Code })
	return out, rows.Err()
}

// ChartMap: kode -> akun.
func ChartMap(ctx context.Context, q Q) (map[string]Account, error) {
	list, err := Chart(ctx, q)
	if err != nil {
		return nil, err
	}
	m := make(map[string]Account, len(list))
	for _, a := range list {
		m[a.Code] = a
	}
	return m, nil
}

// ---------- Tutup buku ----------

// LockedUntil: tanggal tutup buku (YYYY-MM-DD) atau "".
func LockedUntil(ctx context.Context, q Q) string {
	var v string
	_ = q.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = 'books_locked_until'`).Scan(&v)
	return v
}

// CheckOpenDate menolak tanggal yang sudah masuk periode tutup buku.
func CheckOpenDate(ctx context.Context, q Q, date string) error {
	if l := LockedUntil(ctx, q); l != "" && date <= l {
		return &Error{Status: 400, Msg: "Buku sudah ditutup sampai " + DateText(l) + ". Pilih tanggal sesudahnya.", Fields: map[string]string{"date": "Periode sudah ditutup"}}
	}
	return nil
}

// DateText menulis YYYY-MM-DD sebagai "9 Desember 2026".
func DateText(d string) string {
	t, err := time.ParseInLocation("2006-01-02", d, time.Local)
	if err != nil {
		return d
	}
	return fmt.Sprintf("%d %s %d", t.Day(), monthID[t.Month()], t.Year())
}

var monthID = []string{"", "Januari", "Februari", "Maret", "April", "Mei", "Juni", "Juli", "Agustus", "September", "Oktober", "November", "Desember"}

// SetLock menutup buku sampai tanggal itu (atau membuka kembali dengan "").
func SetLock(ctx context.Context, tx *sql.Tx, date string, userID int64) error {
	if date != "" {
		d, err := time.ParseInLocation("2006-01-02", date, time.Local)
		if err != nil {
			return Bad("Tanggal tidak valid")
		}
		if d.Format("2006-01-02") >= today() {
			return Bad("Tutup buku hanya untuk tanggal yang sudah lewat")
		}
		op, err := GetOpening(ctx, tx)
		if err != nil {
			return err
		}
		if op == nil {
			return Bad("Isi saldo awal dulu sebelum tutup buku")
		}
	}
	old := LockedUntil(ctx, tx)
	if _, err := tx.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES ('books_locked_until', ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, date); err != nil {
		return err
	}
	return Audit(ctx, tx, userID, 0, "books.lock", "settings", 0, map[string]any{"from": old, "to": date})
}

// ---------- Saldo awal ----------

// Opening adalah saldo awal pembukuan.
type Opening struct {
	OpenedAt   string `json:"opened_at"`
	CashDrawer int64  `json:"cash_drawer"`
	CashSafe   int64  `json:"cash_safe"`
	Cash       int64  `json:"cash"`
	Bank       int64  `json:"bank"`
	Receivable int64  `json:"receivable"`
	Inventory  int64  `json:"inventory"`
	Payable    int64  `json:"payable"`
	OtherLiab  int64  `json:"other_liab"`
	Donations  int64  `json:"donations"`
	Equipment  int64  `json:"equipment"`
	AccumDep   int64  `json:"accum_dep"`
	Equity     int64  `json:"equity"`
	Note       string `json:"note"`
	UserName   string `json:"user_name,omitempty"`
}

// GetOpening mengembalikan saldo awal yang tersimpan, atau nil.
func GetOpening(ctx context.Context, q Q) (*Opening, error) {
	o := &Opening{}
	var note sql.NullString
	err := q.QueryRowContext(ctx, `SELECT o.opened_at, o.cash_drawer, o.cash_safe, o.cash, o.bank, o.receivable, o.inventory, o.payable, o.other_liab, o.donations, o.equity, o.note, COALESCE(u.full_name,'')
		FROM acct_opening o LEFT JOIN users u ON u.id = o.user_id WHERE o.id = 1`).Scan(&o.OpenedAt, &o.CashDrawer, &o.CashSafe, &o.Cash, &o.Bank, &o.Receivable, &o.Inventory, &o.Payable,
		&o.OtherLiab, &o.Donations, &o.Equity, &note, &o.UserName)
	if isNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	o.Note = note.String
	_ = q.QueryRowContext(ctx, `SELECT COALESCE(SUM(cost),0), COALESCE(SUM(opening_accum),0) FROM fixed_assets WHERE source = 'opening' AND status <> 'cancelled'`).Scan(&o.Equipment, &o.AccumDep)
	return o, nil
}

// OpeningAuto menghitung bagian saldo awal yang diambil dari data: piutang, persediaan, utang usaha.
func OpeningAuto(ctx context.Context, q Q) (receivable, inventory, payable int64, err error) {
	if err = q.QueryRowContext(ctx, `SELECT COALESCE(SUM(amount),0) FROM customer_debts WHERE status = 'open'`).Scan(&receivable); err != nil {
		return
	}
	var invC int64
	if err = q.QueryRowContext(ctx, `SELECT COALESCE(SUM(qty_remaining * unit_cost_c),0) FROM stock_batches WHERE qty_remaining > 0`).Scan(&invC); err != nil {
		return
	}
	// Stok minus (terjual sebelum barang datang) mengurangi persediaan sebesar harga sementaranya;
	// saat barang datang, koreksi harganya dicatat di periode itu (lihat ledger aturan 6).
	var pendC int64
	if err = q.QueryRowContext(ctx, `SELECT COALESCE(SUM((qty - reversed_qty) * unit_cost_c),0) FROM stock_consumptions WHERE pending = 1`).Scan(&pendC); err != nil {
		return
	}
	inventory = centsToRp(invC - pendC)
	err = q.QueryRowContext(ctx, `SELECT COALESCE(SUM(r.total - COALESCE((SELECT SUM(amount) FROM supplier_payments WHERE receipt_id = r.id),0)),0)
		FROM receipts r WHERE r.payment = 'credit' AND r.status = 'posted'`).Scan(&payable)
	return
}

// AssetInput adalah satu aset tetap.
type AssetInput struct {
	Name         string `json:"name"`
	AcquiredDate string `json:"acquired_date"`
	Cost         int64  `json:"cost"`
	Salvage      int64  `json:"salvage"`
	UsefulMonths int64  `json:"useful_months"`
	OpeningAccum int64  `json:"opening_accum"`
	Source       string `json:"source"` // opening / safe / bank
	Note         string `json:"note"`
}

// BooksOpeningInput adalah isian saldo awal.
type BooksOpeningInput struct {
	CashDrawer int64        `json:"cash_drawer"`
	CashSafe   int64        `json:"cash_safe"`
	Bank       int64        `json:"bank"`
	OtherLiab  int64        `json:"other_liab"`
	Donations  int64        `json:"donations"`
	Note       string       `json:"note"`
	Assets     []AssetInput `json:"assets"`
}

// SaveOpening menyimpan saldo awal (sekali). Piutang, persediaan, dan utang usaha diambil dari data saat ini.
func SaveOpening(ctx context.Context, tx *sql.Tx, in BooksOpeningInput, userID int64) (*Opening, error) {
	if op, err := GetOpening(ctx, tx); err != nil {
		return nil, err
	} else if op != nil {
		return nil, Conflict("opened", "Saldo awal sudah disimpan pada %s. Koreksi lewat Jurnal umum.", op.OpenedAt)
	}
	f := map[string]string{}
	for k, v := range map[string]int64{"cash_drawer": in.CashDrawer, "cash_safe": in.CashSafe, "bank": in.Bank, "other_liab": in.OtherLiab, "donations": in.Donations} {
		if v < 0 {
			f[k] = "Tidak boleh minus"
		}
	}
	if len(f) > 0 {
		return nil, &Error{Status: 400, Msg: "Periksa isian yang ditandai", Fields: f}
	}
	rec, inv, pay, err := OpeningAuto(ctx, tx)
	if err != nil {
		return nil, err
	}
	now := nowStr()
	var equip, accum int64
	for i, a := range in.Assets {
		a.Source = "opening"
		if a.AcquiredDate == "" {
			a.AcquiredDate = today()
		}
		if err := checkAsset(&a, true); err != nil {
			err.Msg = fmt.Sprintf("Aset baris %d: %s", i+1, err.Msg)
			return nil, err
		}
		if _, err := insertAsset(ctx, tx, a, userID, now); err != nil {
			return nil, err
		}
		equip += a.Cost
		accum += a.OpeningAccum
	}
	cash := in.CashDrawer + in.CashSafe
	equity := cash + in.Bank + rec + inv + equip - accum - pay - in.OtherLiab - in.Donations
	if _, err := tx.ExecContext(ctx, `INSERT INTO acct_opening (id, opened_at, cash, cash_drawer, cash_safe, bank, receivable, inventory, payable, other_liab, donations, equity, note, user_id, created_at)
		VALUES (1, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, now, cash, in.CashDrawer, in.CashSafe, in.Bank, rec, inv, pay, in.OtherLiab, in.Donations, equity, nullStr(strings.TrimSpace(in.Note)), userID, now); err != nil {
		return nil, err
	}
	if err := Audit(ctx, tx, userID, 0, "books.opening", "acct_opening", 1, map[string]any{"equity": equity, "cash": cash, "bank": in.Bank}); err != nil {
		return nil, err
	}
	return GetOpening(ctx, tx)
}

// ---------- Aset tetap ----------

func checkAsset(a *AssetInput, opening bool) *Error {
	a.Name = strings.TrimSpace(a.Name)
	a.Note = strings.TrimSpace(a.Note)
	f := map[string]string{}
	if a.Name == "" {
		f["name"] = "Wajib diisi"
	}
	if _, err := time.ParseInLocation("2006-01-02", a.AcquiredDate, time.Local); err != nil {
		f["acquired_date"] = "Tanggal tidak valid"
	} else if a.AcquiredDate > today() {
		f["acquired_date"] = "Tidak boleh tanggal yang akan datang"
	}
	if a.Cost <= 0 {
		f["cost"] = "Isi harga perolehan"
	}
	if a.Salvage < 0 || a.Salvage >= a.Cost && a.Cost > 0 {
		f["salvage"] = "Nilai sisa harus lebih kecil dari harga perolehan"
	}
	if a.UsefulMonths < 1 || a.UsefulMonths > 600 {
		f["useful_months"] = "Umur 1 sampai 600 bulan"
	}
	if opening {
		if a.OpeningAccum < 0 || a.OpeningAccum > a.Cost-a.Salvage {
			f["opening_accum"] = "Akumulasi antara 0 dan harga perolehan dikurangi nilai sisa"
		}
	} else {
		a.OpeningAccum = 0
		if a.Source != "safe" && a.Source != "bank" {
			f["source"] = "Pilih dibayar dari kas toko atau bank"
		}
	}
	if len(f) > 0 {
		return &Error{Status: 400, Msg: "Periksa isian aset", Fields: f}
	}
	return nil
}

func insertAsset(ctx context.Context, tx *sql.Tx, a AssetInput, userID int64, now string) (int64, error) {
	var n int64
	_ = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM fixed_assets`).Scan(&n)
	number := fmt.Sprintf("AT-%03d", n+1)
	res, err := tx.ExecContext(ctx, `INSERT INTO fixed_assets (number, name, acquired_date, cost, salvage, useful_months, opening_accum, source, note, user_id, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, number, a.Name, a.AcquiredDate, a.Cost, a.Salvage, a.UsefulMonths, a.OpeningAccum, a.Source, nullStr(a.Note), userID, now)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// CreateAsset mencatat pembelian aset tetap setelah saldo awal (dibayar dari kas toko / bank).
func CreateAsset(ctx context.Context, tx *sql.Tx, a AssetInput, userID int64) (int64, error) {
	op, err := GetOpening(ctx, tx)
	if err != nil {
		return 0, err
	}
	if op == nil {
		return 0, Bad("Isi saldo awal dulu. Peralatan yang sudah dimiliki dimasukkan di saldo awal.")
	}
	if e := checkAsset(&a, false); e != nil {
		return 0, e
	}
	if a.AcquiredDate < op.OpenedAt[:10] {
		return 0, &Error{Status: 400, Msg: "Tanggal beli sebelum saldo awal. Masukkan lewat Jurnal umum.", Fields: map[string]string{"acquired_date": "Sebelum saldo awal"}}
	}
	if err := CheckOpenDate(ctx, tx, a.AcquiredDate); err != nil {
		return 0, err
	}
	id, err := insertAsset(ctx, tx, a, userID, nowStr())
	if err != nil {
		return 0, err
	}
	return id, Audit(ctx, tx, userID, 0, "asset.create", "fixed_assets", id, map[string]any{"name": a.Name, "cost": a.Cost})
}

// AssetRow adalah aset tetap beserta penyusutannya.
type AssetRow struct {
	ID             int64  `json:"id"`
	Number         string `json:"number"`
	Name           string `json:"name"`
	AcquiredDate   string `json:"acquired_date"`
	Cost           int64  `json:"cost"`
	Salvage        int64  `json:"salvage"`
	UsefulMonths   int64  `json:"useful_months"`
	OpeningAccum   int64  `json:"opening_accum"`
	Source         string `json:"source"`
	Note           string `json:"note"`
	Status         string `json:"status"`
	DisposedDate   string `json:"disposed_date"`
	DisposedValue  int64  `json:"disposed_value"`
	DisposedSource string `json:"disposed_source"`
	CreatedAt      string `json:"created_at"`
	Monthly        int64  `json:"monthly"`
	Accum          int64  `json:"accum"`      // akumulasi s.d. hari ini
	BookValue      int64  `json:"book_value"` // nilai buku hari ini
}

// DepEntry: penyusutan satu bulan (tanggal akhir bulan).
type DepEntry struct {
	Date   string
	Amount int64
}

// Schedule menghitung penyusutan garis lurus per bulan. Mulai akhir bulan perolehan
// (aset saldo awal: akhir bulan saldo awal), berhenti saat habis atau sebelum bulan pelepasan.
func (a *AssetRow) Schedule(openingDate string) []DepEntry {
	if a.Status == "cancelled" {
		return nil
	}
	base := a.Cost - a.Salvage
	monthly := base / a.UsefulMonths
	if monthly <= 0 {
		monthly = 1
	}
	left := base - a.OpeningAccum
	start := a.AcquiredDate
	if a.Source == "opening" {
		start = openingDate
	}
	t, err := time.ParseInLocation("2006-01-02", start[:10], time.Local)
	if err != nil {
		return nil
	}
	m := time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.Local)
	var out []DepEntry
	for i := 0; left > 0 && i < 1200; i++ {
		end := m.AddDate(0, 1, -1).Format("2006-01-02")
		if a.Status == "disposed" && a.DisposedDate != "" && end >= a.DisposedDate {
			break
		}
		v := monthly
		if v > left || i == int(a.UsefulMonths)-1 && a.Source != "opening" {
			v = left
		}
		out = append(out, DepEntry{Date: end, Amount: v})
		left -= v
		m = m.AddDate(0, 1, 0)
	}
	return out
}

// AccumAt: akumulasi penyusutan s.d. tanggal (termasuk akumulasi saldo awal).
func (a *AssetRow) AccumAt(openingDate, date string) int64 {
	s := a.OpeningAccum
	for _, e := range a.Schedule(openingDate) {
		if e.Date <= date {
			s += e.Amount
		}
	}
	return s
}

// ListAssets memuat semua aset tetap (termasuk yang dilepas/dibatalkan).
func ListAssets(ctx context.Context, q Q) ([]AssetRow, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, number, name, acquired_date, cost, salvage, useful_months, opening_accum, source, COALESCE(note,''), status,
		COALESCE(disposed_date,''), disposed_value, COALESCE(disposed_source,''), created_at FROM fixed_assets ORDER BY acquired_date, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AssetRow
	for rows.Next() {
		var a AssetRow
		if err := rows.Scan(&a.ID, &a.Number, &a.Name, &a.AcquiredDate, &a.Cost, &a.Salvage, &a.UsefulMonths, &a.OpeningAccum, &a.Source, &a.Note, &a.Status,
			&a.DisposedDate, &a.DisposedValue, &a.DisposedSource, &a.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	op, err := GetOpening(ctx, q)
	if err != nil {
		return nil, err
	}
	od := today()
	if op != nil {
		od = op.OpenedAt[:10]
	}
	for i := range out {
		a := &out[i]
		a.Monthly = (a.Cost - a.Salvage) / a.UsefulMonths
		upto := today()
		if a.Status == "disposed" && a.DisposedDate != "" {
			upto = a.DisposedDate
		}
		a.Accum = a.AccumAt(od, upto)
		a.BookValue = a.Cost - a.Accum
		if a.Status != "active" {
			a.BookValue = 0
		}
	}
	return out, nil
}

// DisposeInput melepas aset (dijual atau dibuang).
type DisposeInput struct {
	Date   string `json:"date"`
	Value  int64  `json:"value"`  // uang hasil jual, 0 = dibuang
	Source string `json:"source"` // safe / bank (jika ada uang)
	Note   string `json:"note"`
}

// DisposeAsset mencatat aset dijual/dibuang.
func DisposeAsset(ctx context.Context, tx *sql.Tx, id int64, in DisposeInput, userID int64) error {
	var status, acq, created string
	if err := tx.QueryRowContext(ctx, `SELECT status, acquired_date, created_at FROM fixed_assets WHERE id = ?`, id).Scan(&status, &acq, &created); err != nil {
		if isNoRows(err) {
			return NotFound("Aset tidak ditemukan")
		}
		return err
	}
	if status != "active" {
		return Conflict("status", "Aset ini sudah tidak aktif")
	}
	f := map[string]string{}
	if _, err := time.ParseInLocation("2006-01-02", in.Date, time.Local); err != nil {
		f["date"] = "Tanggal tidak valid"
	} else if in.Date > today() || in.Date < acq || in.Date < created[:10] {
		f["date"] = "Antara tanggal perolehan/dicatat dan hari ini"
	}
	if in.Value < 0 {
		f["value"] = "Tidak boleh minus"
	}
	if in.Value > 0 && in.Source != "safe" && in.Source != "bank" {
		f["source"] = "Pilih uang masuk ke kas toko atau bank"
	}
	if len(f) > 0 {
		return &Error{Status: 400, Msg: "Periksa isian yang ditandai", Fields: f}
	}
	if err := CheckOpenDate(ctx, tx, in.Date); err != nil {
		return err
	}
	if in.Value == 0 {
		in.Source = ""
	}
	if _, err := tx.ExecContext(ctx, `UPDATE fixed_assets SET status = 'disposed', disposed_date = ?, disposed_value = ?, disposed_source = ?, disposed_note = ? WHERE id = ?`,
		in.Date, in.Value, nullStr(in.Source), nullStr(strings.TrimSpace(in.Note)), id); err != nil {
		return err
	}
	return Audit(ctx, tx, userID, 0, "asset.dispose", "fixed_assets", id, in)
}

// CancelAsset membatalkan aset yang salah input (bukan aset saldo awal; periode belum ditutup).
func CancelAsset(ctx context.Context, tx *sql.Tx, id int64, userID int64) error {
	var status, acq, source string
	if err := tx.QueryRowContext(ctx, `SELECT status, acquired_date, source FROM fixed_assets WHERE id = ?`, id).Scan(&status, &acq, &source); err != nil {
		if isNoRows(err) {
			return NotFound("Aset tidak ditemukan")
		}
		return err
	}
	if source == "opening" {
		return Conflict("opening", "Aset saldo awal tidak bisa dibatalkan. Koreksi lewat Jurnal umum.")
	}
	if status == "cancelled" {
		return Conflict("status", "Aset sudah dibatalkan")
	}
	if err := CheckOpenDate(ctx, tx, acq); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE fixed_assets SET status = 'cancelled', cancelled_at = ? WHERE id = ?`, nowStr(), id); err != nil {
		return err
	}
	return Audit(ctx, tx, userID, 0, "asset.cancel", "fixed_assets", id, nil)
}

// ---------- Jurnal umum ----------

// JournalLine adalah satu baris jurnal.
type JournalLine struct {
	Account string `json:"account"`
	Debit   int64  `json:"debit"`
	Credit  int64  `json:"credit"`
	Note    string `json:"note"`
}

// JournalInput adalah jurnal umum.
type JournalInput struct {
	Date  string        `json:"date"`
	Memo  string        `json:"memo"`
	Lines []JournalLine `json:"lines"`
}

// CreateJournal mencatat jurnal umum yang seimbang.
func CreateJournal(ctx context.Context, tx *sql.Tx, in JournalInput, userID int64) (int64, string, error) {
	in.Memo = strings.TrimSpace(in.Memo)
	f := map[string]string{}
	if in.Memo == "" {
		f["memo"] = "Tulis keterangan jurnal"
	}
	if _, err := time.ParseInLocation("2006-01-02", in.Date, time.Local); err != nil {
		f["date"] = "Tanggal tidak valid"
	} else if in.Date > today() {
		f["date"] = "Tidak boleh tanggal yang akan datang"
	}
	op, err := GetOpening(ctx, tx)
	if err != nil {
		return 0, "", err
	}
	if op == nil {
		return 0, "", Bad("Isi saldo awal dulu sebelum membuat jurnal umum")
	}
	if f["date"] == "" && in.Date < op.OpenedAt[:10] {
		f["date"] = "Sebelum tanggal saldo awal"
	}
	chart, err := ChartMap(ctx, tx)
	if err != nil {
		return 0, "", err
	}
	var dr, cr int64
	var lines []JournalLine
	for i, l := range in.Lines {
		if l.Account == "" && l.Debit == 0 && l.Credit == 0 {
			continue
		}
		if _, ok := chart[l.Account]; !ok || l.Account == AccCurrentProfit || l.Account == AccSuspense {
			f[fmt.Sprintf("lines.%d.account", i)] = "Pilih akun"
		}
		if l.Debit < 0 || l.Credit < 0 || (l.Debit > 0) == (l.Credit > 0) {
			f[fmt.Sprintf("lines.%d.amount", i)] = "Isi debit ATAU kredit"
		}
		dr += l.Debit
		cr += l.Credit
		l.Note = strings.TrimSpace(l.Note)
		lines = append(lines, l)
	}
	if len(lines) < 2 {
		f["lines"] = "Minimal dua baris"
	} else if dr != cr {
		f["lines"] = "Debit " + Rupiah(dr) + " dan kredit " + Rupiah(cr) + " harus sama"
	}
	if len(f) > 0 {
		return 0, "", &Error{Status: 400, Msg: "Periksa isian jurnal", Fields: f}
	}
	if err := CheckOpenDate(ctx, tx, in.Date); err != nil {
		return 0, "", err
	}
	number, err := docNumber(ctx, tx, "journal", "", "JU", 3)
	if err != nil {
		return 0, "", err
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO journals (number, jdate, memo, user_id, created_at) VALUES (?, ?, ?, ?, ?)`, number, in.Date, in.Memo, userID, nowStr())
	if err != nil {
		return 0, "", err
	}
	id, _ := res.LastInsertId()
	for i, l := range lines {
		if _, err := tx.ExecContext(ctx, `INSERT INTO journal_lines (journal_id, line_no, account_code, debit, credit, note) VALUES (?, ?, ?, ?, ?, ?)`,
			id, i+1, l.Account, l.Debit, l.Credit, nullStr(l.Note)); err != nil {
			return 0, "", err
		}
	}
	return id, number, Audit(ctx, tx, userID, 0, "journal.create", "journals", id, map[string]any{"number": number, "total": dr})
}

// CancelJournal membatalkan jurnal umum (periode belum ditutup).
func CancelJournal(ctx context.Context, tx *sql.Tx, id int64, reason string, userID int64) error {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return &Error{Status: 400, Msg: "Alasan wajib diisi", Fields: map[string]string{"reason": "Wajib diisi"}}
	}
	var status, date string
	if err := tx.QueryRowContext(ctx, `SELECT status, jdate FROM journals WHERE id = ?`, id).Scan(&status, &date); err != nil {
		if isNoRows(err) {
			return NotFound("Jurnal tidak ditemukan")
		}
		return err
	}
	if status != "posted" {
		return Conflict("status", "Jurnal sudah dibatalkan")
	}
	if err := CheckOpenDate(ctx, tx, date); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE journals SET status = 'cancelled', cancel_reason = ?, cancelled_by = ?, cancelled_at = ? WHERE id = ?`, reason, userID, nowStr(), id); err != nil {
		return err
	}
	return Audit(ctx, tx, userID, 0, "journal.cancel", "journals", id, map[string]any{"reason": reason})
}
