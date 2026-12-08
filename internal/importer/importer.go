// Package importer membaca dan memvalidasi file Excel impor (docs/02-system/06 §2).
// Hasil pemeriksaan disimpan di memori 30 menit sampai disimpan (commit) oleh httpapi.
package importer

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/xuri/excelize/v2"

	"posmekar/internal/domain"
)

// MaxRows adalah batas baris data per file.
const MaxRows = 5000

// TTL adalah lama hasil pemeriksaan disimpan.
const TTL = 30 * time.Minute

// Col adalah satu kolom template.
type Col struct {
	Header   string // judul di template
	Required bool
	Text     bool // format kolom Teks (barcode, kode, HP)
	Example  string
}

// Spec menjelaskan satu jenis impor.
type Spec struct {
	Kind  string
	Title string
	Cols  []Col
	Help  []string
}

// Specs adalah semua jenis impor.
var Specs = map[string]Spec{
	"products": {Kind: "products", Title: "Barang", Cols: []Col{
		{"Kode barang", true, true, "BRG001"}, {"Nama", true, false, "Indomie Goreng"}, {"Kategori", false, false, "Mi instan"},
		{"Satuan", true, false, "pcs"}, {"Isi", true, false, "1"}, {"Barcode", false, true, "089686010947"},
		{"Harga jual", true, false, "3500"}, {"Harga member", false, false, "3400"}, {"Harga beli acuan", false, false, "2900"},
		{"Batas stok", false, false, "10"}, {"Harga diisi kasir", false, false, "T"}, {"Jenis", false, false, "Barang"}, {"Kena PPN", false, false, "Y"},
	}, Help: []string{
		"Satu baris untuk satu satuan. Satuan lain dari barang yang sama ditulis di baris baru dengan Kode barang yang sama.",
		"Isi = jumlah satuan terkecil di dalam satuan itu. Satuan terkecil isinya 1 (harus ada tepat satu).",
		"Contoh: baris 'pcs' Isi 1, baris 'dus' Isi 40 untuk barang yang sama.",
		"Barcode boleh lebih dari satu, pisahkan dengan koma. Barcode harus unik.",
		"Harga beli acuan, Batas stok, Kategori cukup diisi di baris satuan terkecil (per satuan terkecil).",
		"Harga diisi kasir: isi Y untuk barang seperti sayur/gorengan yang harganya diketik kasir (hanya satu satuan; stok tetap dihitung).",
		"Jenis: Barang, Racikan (mis. kopi seduh, stok dari bahannya), atau Koin (koin permainan). Kosong = Barang. Bahan racikan diatur di admin setelah impor.",
		"Kena PPN: Y atau T (kosong = Y untuk barang baru). Dipakai jika PPN penjualan diaktifkan di Pengaturan.",
		"Kode barang yang sudah ada akan DIPERBARUI (nama, harga, satuan, barcode baru ditambahkan).",
		"Kolom bertanda * wajib diisi. Maksimal 5.000 baris per file.",
	}},
	"opening-stock": {Kind: "opening-stock", Title: "Stok awal", Cols: []Col{
		{"Kode barang", true, true, "BRG001"}, {"Barcode", false, true, ""}, {"Jumlah", true, false, "2"}, {"Satuan", true, false, "dus"},
		{"Harga beli per satuan itu", true, false, "115000"}, {"Tanggal kedaluwarsa", false, true, "2027-06-30"},
	}, Help: []string{
		"Isi Kode barang ATAU Barcode untuk menunjuk barang (barang harus sudah ada, impor Barang dulu).",
		"Harga beli adalah harga per satuan yang ditulis di kolom Satuan (mis. harga per dus).",
		"Tanggal kedaluwarsa opsional, format 2027-06-30 atau 30/06/2027.",
		"Semua baris disimpan sebagai satu catatan 'stok awal'. Jika stok barang sedang minus, otomatis dikoreksi.",
	}},
	"members": {Kind: "members", Title: "Member", Cols: []Col{
		{"Nama", true, false, "Bu Sari"}, {"Nomor HP", true, true, "081234567890"},
	}, Help: []string{"Nomor HP harus unik. Awalan +62 atau 62 otomatis diubah jadi 0."}},
	"suppliers": {Kind: "suppliers", Title: "Supplier", Cols: []Col{
		{"Nama", true, false, "CV Sumber Rejeki"}, {"Telepon", false, true, "0274123456"}, {"Alamat", false, false, "Jl. Kaliurang 5"}, {"Catatan", false, false, "Kirim tiap Senin"},
	}, Help: []string{"Supplier dengan nama yang sama akan diperbarui."}},
}

// RowError adalah galat satu baris Excel.
type RowError struct {
	Row     int    `json:"row"`
	Message string `json:"message"`
}

// Import adalah hasil pemeriksaan satu file.
type Import struct {
	ID      string
	Kind    string
	UserID  int64
	Created time.Time
	Header  []string
	Rows    map[int][]string // baris mentah per nomor baris Excel (untuk errors.xlsx)
	Errors  []RowError
	OKRows  int
	Creates int
	Updates int
	Preview []map[string]any
	Data    any // []ProductRow, *OpeningData, []MemberRow, []SupplierRow
	mu      sync.Mutex
	done    bool
}

// Claim menandai impor sedang/sudah disimpan agar tidak tersimpan dua kali.
func (im *Import) Claim() bool {
	im.mu.Lock()
	defer im.mu.Unlock()
	if im.done {
		return false
	}
	im.done = true
	return true
}

// Release membatalkan Claim (jika simpan gagal).
func (im *Import) Release() {
	im.mu.Lock()
	im.done = false
	im.mu.Unlock()
}

// Store menyimpan hasil pemeriksaan di memori.
type Store struct {
	mu   sync.Mutex
	data map[string]*Import
}

// NewStore membuat Store kosong.
func NewStore() *Store { return &Store{data: map[string]*Import{}} }

// Put menyimpan dan memberi ID.
func (s *Store) Put(im *Import) string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	im.ID = hex.EncodeToString(b)
	im.Created = time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, v := range s.data {
		if time.Since(v.Created) > TTL {
			delete(s.data, k)
		}
	}
	s.data[im.ID] = im
	return im.ID
}

// Get mengambil impor yang belum kedaluwarsa.
func (s *Store) Get(id string) *Import {
	s.mu.Lock()
	defer s.mu.Unlock()
	im := s.data[id]
	if im == nil || time.Since(im.Created) > TTL {
		return nil
	}
	return im
}

// Delete menghapus impor.
func (s *Store) Delete(id string) {
	s.mu.Lock()
	delete(s.data, id)
	s.mu.Unlock()
}

// ---------- Template & file galat ----------

// Template membuat file xlsx template: sheet Data (header + contoh) dan sheet Petunjuk.
func Template(kind string) ([]byte, error) {
	spec, ok := Specs[kind]
	if !ok {
		return nil, domain.NotFound("Jenis impor tidak dikenal")
	}
	f := excelize.NewFile()
	defer f.Close()
	_ = f.SetSheetName("Sheet1", "Data")
	stReq, _ := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true}, Fill: excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"FFF2CC"}}})
	stOpt, _ := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: false}, Fill: excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"EEEEEE"}}})
	stText, _ := f.NewStyle(&excelize.Style{NumFmt: 49})
	for i, c := range spec.Cols {
		cell, _ := excelize.CoordinatesToCellName(i+1, 1)
		col, _ := excelize.ColumnNumberToName(i + 1)
		h := c.Header
		if c.Required {
			h += "*"
		}
		_ = f.SetCellValue("Data", cell, h)
		if c.Required {
			_ = f.SetCellStyle("Data", cell, cell, stReq)
		} else {
			_ = f.SetCellStyle("Data", cell, cell, stOpt)
		}
		if c.Text {
			_ = f.SetColStyle("Data", col, stText)
			_ = f.SetCellStyle("Data", cell, cell, map[bool]int{true: stReq, false: stOpt}[c.Required])
		}
		w := float64(len(h) + 4)
		if w < 12 {
			w = 12
		}
		_ = f.SetColWidth("Data", col, col, w)
		ex, _ := excelize.CoordinatesToCellName(i+1, 2)
		_ = f.SetCellStr("Data", ex, c.Example)
	}
	if kind == "products" {
		// Contoh satuan kedua untuk barang yang sama.
		ex := []string{"BRG001", "Indomie Goreng", "", "dus", "40", "", "135000", "", "", "", ""}
		for i, v := range ex {
			cell, _ := excelize.CoordinatesToCellName(i+1, 3)
			_ = f.SetCellStr("Data", cell, v)
		}
	}
	_ = f.SetPanes("Data", &excelize.Panes{Freeze: true, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft"})
	_, _ = f.NewSheet("Petunjuk")
	_ = f.SetCellValue("Petunjuk", "A1", "Petunjuk impor "+spec.Title)
	bold, _ := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true, Size: 13}})
	_ = f.SetCellStyle("Petunjuk", "A1", "A1", bold)
	for i, h := range append(spec.Help, "Hapus baris contoh sebelum mengisi data Anda. Jangan ubah judul kolom.") {
		_ = f.SetCellValue("Petunjuk", fmt.Sprintf("A%d", i+3), fmt.Sprintf("%d. %s", i+1, h))
	}
	_ = f.SetColWidth("Petunjuk", "A", "A", 120)
	buf, err := f.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// ErrorsXLSX membuat file berisi baris yang salah + kolom Alasan.
func (im *Import) ErrorsXLSX() ([]byte, error) {
	f := excelize.NewFile()
	defer f.Close()
	_ = f.SetSheetName("Sheet1", "Data")
	bold, _ := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true}})
	head := append(append([]string{}, im.Header...), "Alasan", "Baris asal")
	for i, h := range head {
		cell, _ := excelize.CoordinatesToCellName(i+1, 1)
		_ = f.SetCellStr("Data", cell, h)
		_ = f.SetCellStyle("Data", cell, cell, bold)
	}
	msgs := map[int][]string{}
	order := []int{}
	for _, e := range im.Errors {
		if _, ok := msgs[e.Row]; !ok {
			order = append(order, e.Row)
		}
		msgs[e.Row] = append(msgs[e.Row], e.Message)
	}
	for i, rn := range order {
		raw := im.Rows[rn]
		for j := range im.Header {
			v := ""
			if j < len(raw) {
				v = raw[j]
			}
			cell, _ := excelize.CoordinatesToCellName(j+1, i+2)
			_ = f.SetCellStr("Data", cell, v)
		}
		cell, _ := excelize.CoordinatesToCellName(len(im.Header)+1, i+2)
		_ = f.SetCellStr("Data", cell, strings.Join(msgs[rn], "; "))
		cell, _ = excelize.CoordinatesToCellName(len(im.Header)+2, i+2)
		_ = f.SetCellValue("Data", cell, rn)
	}
	col, _ := excelize.ColumnNumberToName(len(im.Header) + 1)
	_ = f.SetColWidth("Data", col, col, 60)
	buf, err := f.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// ---------- Membaca file ----------

// sheet adalah isi sheet pertama dengan kolom yang sudah dipetakan.
type sheet struct {
	header []string
	idx    map[string]int // header template -> indeks kolom
	rows   [][]string
	nums   []int // nomor baris Excel
}

func (s *sheet) get(row []string, header string) string {
	i, ok := s.idx[header]
	if !ok || i >= len(row) {
		return ""
	}
	return strings.TrimSpace(row[i])
}

func normHeader(h string) string {
	h = strings.ToLower(strings.TrimSpace(strings.ReplaceAll(h, "*", "")))
	if i := strings.Index(h, "("); i > 0 {
		h = strings.TrimSpace(h[:i])
	}
	return strings.Join(strings.Fields(h), " ")
}

func readSheet(r io.Reader, spec Spec) (*sheet, error) {
	data, err := io.ReadAll(io.LimitReader(r, 10<<20+1))
	if err != nil {
		return nil, err
	}
	if len(data) > 10<<20 {
		return nil, domain.Bad("File terlalu besar (maksimal 10 MB)")
	}
	f, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		return nil, domain.Bad("File tidak bisa dibaca. Pastikan formatnya Excel (.xlsx)")
	}
	defer f.Close()
	sheets := f.GetSheetList()
	if len(sheets) == 0 {
		return nil, domain.Bad("File kosong")
	}
	rows, err := f.GetRows(sheets[0])
	if err != nil {
		return nil, domain.Bad("Sheet pertama tidak bisa dibaca")
	}
	if len(rows) == 0 {
		return nil, domain.Bad("File kosong")
	}
	s := &sheet{header: rows[0], idx: map[string]int{}}
	for i, h := range rows[0] {
		n := normHeader(h)
		for _, c := range spec.Cols {
			if n == normHeader(c.Header) {
				if _, dup := s.idx[c.Header]; !dup {
					s.idx[c.Header] = i
				}
			}
		}
	}
	missing := []string{}
	for _, c := range spec.Cols {
		if _, ok := s.idx[c.Header]; !ok && c.Required {
			missing = append(missing, c.Header)
		}
	}
	// Stok awal: Kode barang boleh diganti Barcode.
	if spec.Kind == "opening-stock" && len(missing) > 0 && missing[0] == "Kode barang" {
		if _, ok := s.idx["Barcode"]; ok {
			missing = missing[1:]
		}
	}
	if len(missing) > 0 {
		return nil, domain.Bad("Kolom wajib tidak ditemukan: %s. Pakai template dari tombol Unduh template.", strings.Join(missing, ", "))
	}
	for i, row := range rows[1:] {
		empty := true
		for _, v := range row {
			if strings.TrimSpace(v) != "" {
				empty = false
				break
			}
		}
		if empty {
			continue
		}
		s.rows = append(s.rows, row)
		s.nums = append(s.nums, i+2)
	}
	if len(s.rows) == 0 {
		return nil, domain.Bad("Tidak ada baris data di file")
	}
	if len(s.rows) > MaxRows {
		return nil, domain.Bad("Terlalu banyak baris (%d). Maksimal %d baris per file.", len(s.rows), MaxRows)
	}
	return s, nil
}

func newImport(kind string, userID int64, s *sheet) *Import {
	im := &Import{Kind: kind, UserID: userID, Header: s.header, Rows: map[int][]string{}}
	for i, rn := range s.nums {
		im.Rows[rn] = s.rows[i]
	}
	return im
}

func (im *Import) fail(row int, format string, a ...any) {
	im.Errors = append(im.Errors, RowError{Row: row, Message: fmt.Sprintf(format, a...)})
}

// ---------- Pembersih nilai ----------

var sciRe = regexp.MustCompile(`^[0-9.,]+[eE][+-]?[0-9]+$`)

// ParseInt membaca angka bulat: "Rp3.500", "3,500", "3500".
func ParseInt(s string) (int64, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false
	}
	neg := strings.HasPrefix(s, "-")
	clean := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, cutDecimals(s))
	if clean == "" {
		return 0, false
	}
	n, err := strconv.ParseInt(clean, 10, 64)
	if err != nil {
		return 0, false
	}
	if neg {
		n = -n
	}
	return n, true
}

// cutDecimals membuang ",00" atau ".00" di akhir (nilai desimal nol dari Excel).
func cutDecimals(s string) string {
	for _, suf := range []string{",00", ".00", ",0", ".0"} {
		if strings.HasSuffix(s, suf) {
			return strings.TrimSuffix(s, suf)
		}
	}
	return s
}

// ParseDecimal membaca angka yang boleh pecahan: "2.900", "2.912,5", "2912.5".
func ParseDecimal(s string) (float64, bool) {
	s = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(s), "Rp"))
	s = strings.ReplaceAll(s, " ", "")
	if s == "" {
		return 0, false
	}
	lastDot, lastComma := strings.LastIndex(s, "."), strings.LastIndex(s, ",")
	sep := lastDot
	if lastComma > sep {
		sep = lastComma
	}
	intPart, frac := s, ""
	// Pemisah terakhir dianggap desimal hanya jika diikuti 1-2 digit.
	if sep >= 0 && len(s)-sep-1 <= 2 && len(s)-sep-1 >= 1 {
		intPart, frac = s[:sep], s[sep+1:]
	}
	intPart = strings.NewReplacer(".", "", ",", "").Replace(intPart)
	v, err := strconv.ParseFloat(intPart+"."+frac+"0", 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

// ParseDate menerima 2027-06-30, 30/06/2027, 30-06-2027.
func ParseDate(s string) (string, bool) {
	s = strings.TrimSpace(s)
	for _, layout := range []string{"2006-01-02", "02/01/2006", "2/1/2006", "02-01-2006", "2-1-2006"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.Format("2006-01-02"), true
		}
	}
	return "", false
}

func splitBarcodes(s string) []string {
	out := []string{}
	for _, p := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ';' || r == '\n' }) {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
