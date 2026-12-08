// Package escpos merender JSON struk (docs/02-system/03 §6) menjadi perintah
// ESC/POS untuk printer thermal 58 mm (32 kolom) atau 80 mm (48 kolom).
package escpos

import (
	"bytes"
	"image"
	"strconv"
	"strings"
	"unicode/utf8"

	"posmekar/internal/domain"
)

// Perintah ESC/POS.
var (
	cmdInit        = []byte{0x1b, 0x40}
	cmdAlignLeft   = []byte{0x1b, 0x61, 0}
	cmdAlignCenter = []byte{0x1b, 0x61, 1}
	cmdBoldOn      = []byte{0x1b, 0x45, 1}
	cmdBoldOff     = []byte{0x1b, 0x45, 0}
	cmdSizeNormal  = []byte{0x1d, 0x21, 0x00}
	cmdSizeTall    = []byte{0x1d, 0x21, 0x01} // tinggi ganda
	cmdSizeBig     = []byte{0x1d, 0x21, 0x11} // lebar & tinggi ganda
	cmdCut         = []byte{0x1d, 0x56, 66, 0}
)

// Columns mengembalikan jumlah karakter per baris (font A).
func Columns(paperMM int) int {
	if paperMM == 80 {
		return 48
	}
	return 32
}

// Dots mengembalikan lebar cetak dalam titik.
func Dots(paperMM int) int {
	if paperMM == 80 {
		return 576
	}
	return 384
}

type writer struct {
	buf   bytes.Buffer
	cols  int
	plain bool // teks polos (untuk PDF): perintah printer diabaikan
}

func (w *writer) raw(b []byte) {
	if !w.plain {
		w.buf.Write(b)
	}
}

func (w *writer) line(s string) {
	w.buf.WriteString(ASCII(s))
	w.buf.WriteByte('\n')
}

// wrap memecah teks panjang menjadi beberapa baris selebar n.
func wrap(s string, n int) []string {
	s = ASCII(s)
	var out []string
	for len(s) > n {
		cut := strings.LastIndex(s[:n+1], " ")
		if cut <= 0 {
			cut = n
		}
		out = append(out, strings.TrimRight(s[:cut], " "))
		s = strings.TrimLeft(s[cut:], " ")
	}
	return append(out, s)
}

// lr menulis teks kiri dan kanan dalam satu baris (kanan diutamakan).
func (w *writer) lr(left, right string, cols int) {
	left, right = ASCII(left), ASCII(right)
	space := cols - len(right) - 1
	if space < 1 {
		space = 1
	}
	if len(left) > space {
		for _, l := range wrap(left, cols)[:len(wrap(left, cols))-1] {
			w.line(l)
		}
		parts := wrap(left, cols)
		left = parts[len(parts)-1]
		if len(left) > space {
			w.line(left)
			left = ""
		}
	}
	w.line(left + strings.Repeat(" ", cols-len(left)-len(right)) + right)
}

func (w *writer) center(s string) {
	w.raw(cmdAlignCenter)
	for _, l := range wrap(s, w.cols) {
		if w.plain && len(l) < w.cols {
			l = strings.Repeat(" ", (w.cols-len(l))/2) + l
		}
		w.line(l)
	}
	w.raw(cmdAlignLeft)
}

func (w *writer) sep() { w.line(strings.Repeat("-", w.cols)) }

// Num menulis 12500 sebagai "12.500".
func Num(n int64) string {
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

// PlainText menghasilkan struk sebagai teks polos (satu lembar per salinan),
// selebar kolom kertas, untuk dijadikan PDF.
func PlainText(r *domain.Receipt, paperMM int) string {
	w := &writer{cols: Columns(paperMM), plain: true}
	copies := r.Copies
	if len(copies) == 0 {
		copies = []domain.ReceiptCopy{{}}
	}
	for i, c := range copies {
		if i > 0 {
			w.line("")
		}
		renderOne(w, r, c, paperMM, nil)
	}
	return strings.TrimRight(w.buf.String(), "\n") + "\n"
}

// Render membuat byte ESC/POS untuk semua lembar struk. logo boleh nil.
func Render(r *domain.Receipt, paperMM int, logo image.Image) []byte {
	w := &writer{cols: Columns(paperMM)}
	copies := r.Copies
	if len(copies) == 0 {
		copies = []domain.ReceiptCopy{{}}
	}
	for _, c := range copies {
		renderOne(w, r, c, paperMM, logo)
	}
	return w.buf.Bytes()
}

func renderOne(w *writer, r *domain.Receipt, c domain.ReceiptCopy, paperMM int, logo image.Image) {
	cols := w.cols
	w.raw(cmdInit)
	if logo != nil {
		w.raw(cmdAlignCenter)
		w.raw(Raster(logo, Dots(paperMM)))
		w.raw(cmdAlignLeft)
	}
	w.raw(cmdAlignCenter)
	w.raw(cmdBoldOn)
	w.raw(cmdSizeTall)
	for _, l := range wrap(r.Store.Name, cols) {
		w.line(l)
	}
	w.raw(cmdSizeNormal)
	w.raw(cmdBoldOff)
	if r.Store.Address != "" {
		w.center(r.Store.Address)
	}
	if r.Store.Phone != "" {
		w.center("Telp " + r.Store.Phone)
	}
	w.raw(cmdAlignLeft)
	for _, m := range r.Marks {
		w.raw(cmdBoldOn)
		w.center("*** " + m + " ***")
		w.raw(cmdBoldOff)
	}
	if c.Label != "" {
		w.center(c.Label)
	}
	w.sep()
	w.lr(r.Number, "", cols)
	w.lr(dateText(r.Time), r.Station, cols)
	w.lr("Kasir: "+r.Cashier, "", cols)
	if r.Member != "" {
		w.lr("Member: "+r.Member, "", cols)
	}
	if r.Debtor != nil {
		d := "Pengutang: " + r.Debtor.Name
		if r.Debtor.Phone != "" {
			d += " (" + r.Debtor.Phone + ")"
		}
		for _, l := range wrap(d, cols) {
			w.line(l)
		}
	}
	if len(r.Lines) > 0 {
		w.sep()
	}
	for _, l := range r.Lines {
		name := l.Name
		if l.VatTaxable {
			name += " *"
		}
		if l.Badge != "" {
			name += " [" + l.Badge + "]"
		}
		for _, s := range wrap(name, cols) {
			w.line(s)
		}
		qty := "  " + Num(l.Qty)
		if l.QtyText != "" {
			qty = "  " + l.QtyText
		} else if l.Unit != "" {
			qty += " " + l.Unit
		}
		qty += " x " + Num(l.Price)
		w.lr(qty, Num(l.Total), cols)
		if l.Free > 0 {
			w.line("  (gratis " + Num(l.Free) + ")")
		}
	}
	for _, b := range r.Bundles {
		label := b.Name
		if b.Sets > 1 {
			label += " x" + Num(b.Sets)
		}
		w.lr(label, Num(b.Discount), cols)
	}
	if len(r.Lines) > 0 {
		w.sep()
		if r.Totals.VatAmount > 0 {
			w.line("* kena " + r.Totals.VatLabel)
			w.lr("Subtotal", Num(r.Totals.Subtotal), cols)
		}
		if r.Totals.Saving > 0 {
			w.lr("Anda hemat", Num(r.Totals.Saving), cols)
		}
		if r.Totals.MemberDiscount > 0 {
			w.lr("Diskon member", "-"+Num(r.Totals.MemberDiscount), cols)
		}
		if r.Totals.VatAmount > 0 {
			w.lr(r.Totals.VatLabel+" "+domain.VatRateText(r.Totals.VatRateBP), Num(r.Totals.VatAmount), cols)
		}
		if !r.Totals.NoTotal {
			w.raw(cmdBoldOn)
			w.raw(cmdSizeTall)
			w.lr("TOTAL", "Rp"+Num(r.Totals.Total), cols)
			w.raw(cmdSizeNormal)
			w.raw(cmdBoldOff)
		}
		if r.Totals.Donation > 0 {
			w.lr("Donasi", Num(r.Totals.Donation), cols)
			w.raw(cmdBoldOn)
			w.lr("Dibayar", "Rp"+Num(r.Totals.Paid), cols)
			w.raw(cmdBoldOff)
		}
		if r.Totals.CashRounding > 0 && r.Totals.CashTotal > 0 {
			w.lr("Pembulatan", Num(r.Totals.CashRounding), cols)
			w.raw(cmdBoldOn)
			w.lr("TOTAL BAYAR (TUNAI)", "Rp"+Num(r.Totals.CashTotal), cols)
			w.raw(cmdBoldOff)
		}
	}
	if len(r.Rows) > 0 {
		if len(r.Lines) == 0 {
			w.sep()
		}
		for _, row := range r.Rows {
			if row.Bold {
				w.raw(cmdBoldOn)
			}
			w.lr(row.Label, row.Value, cols)
			if row.Bold {
				w.raw(cmdBoldOff)
			}
		}
	}
	if p := r.Payment; p != nil {
		w.lr("Bayar ("+p.Method+")", Num(p.Received), cols)
		if p.Change > 0 {
			w.lr("Kembali", Num(p.Change), cols)
		}
	}
	if c.Signature {
		w.line("")
		w.line("")
		w.lr("Tanda tangan pembeli:", "", cols)
		w.line("")
		w.line("")
		w.line(strings.Repeat(".", cols/2))
	}
	w.sep()
	if r.Store.Footer != "" {
		w.center(r.Store.Footer)
	}
	w.raw([]byte("\n\n\n\n"))
	w.raw(cmdCut)
}

// dateText mengubah "2026-12-05 10:14:00" menjadi "05/12/2026 10:14".
func dateText(t string) string {
	if len(t) >= 16 {
		return t[8:10] + "/" + t[5:7] + "/" + t[0:4] + " " + t[11:16]
	}
	return t
}

var translit = map[rune]string{
	'é': "e", 'è': "e", 'ê': "e", 'ë': "e", 'É': "E", 'á': "a", 'à': "a", 'â': "a", 'ä': "a", 'å': "a", 'Á': "A",
	'í': "i", 'ì': "i", 'î': "i", 'ï': "i", 'ó': "o", 'ò': "o", 'ô': "o", 'ö': "o", 'ú': "u", 'ù': "u", 'û': "u", 'ü': "u",
	'ñ': "n", 'ç': "c", '×': "x", '–': "-", '—': "-", '−': "-", '‘': "'", '’': "'", '“': "\"", '”': "\"", '…': "...",
	'•': "*", '≥': ">=", '≤': "<=", '²': "2", '³': "3", '½': "1/2", '°': "o",
}

// ASCII mengganti karakter non-ASCII (code page printer murah tidak seragam).
func ASCII(s string) string {
	if isASCII(s) {
		return s
	}
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '\t':
			b.WriteByte(' ')
		case r < 0x20:
		case r < utf8.RuneSelf:
			b.WriteRune(r)
		default:
			if t, ok := translit[r]; ok {
				b.WriteString(t)
			} else {
				b.WriteByte('?')
			}
		}
	}
	return b.String()
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf || s[i] < 0x20 {
			return false
		}
	}
	return true
}
