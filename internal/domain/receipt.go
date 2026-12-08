package domain

import (
	"context"
	"crypto/sha1"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
)

// Receipt adalah JSON struk yang dikirim browser ke printer helper (03 §6).
type Receipt struct {
	Kind    string          `json:"kind"` // sale, debt_payment, return, void
	Marks   []string        `json:"marks"`
	Copies  []ReceiptCopy   `json:"copies"`
	Store   ReceiptStore    `json:"store"`
	Number  string          `json:"number"`
	Time    string          `json:"time"`
	Cashier string          `json:"cashier"`
	Station string          `json:"station"`
	Member  string          `json:"member,omitempty"`
	Debtor  *ReceiptDebtor  `json:"debtor,omitempty"`
	Lines   []ReceiptLine   `json:"lines"`
	Bundles []ReceiptBundle `json:"bundles"`
	Totals  ReceiptTotals   `json:"totals"`
	Rows    []ReceiptRow    `json:"rows"`
	Payment *ReceiptPayment `json:"payment,omitempty"`
}

// ReceiptCopy adalah satu lembar cetak.
type ReceiptCopy struct {
	Label     string `json:"label,omitempty"`
	Signature bool   `json:"signature,omitempty"`
}

// ReceiptStore adalah kop struk.
type ReceiptStore struct {
	Name     string `json:"name"`
	Address  string `json:"address"`
	Phone    string `json:"phone"`
	LogoHash string `json:"logo_hash"`
	Footer   string `json:"footer"`
}

// ReceiptDebtor adalah data pengutang.
type ReceiptDebtor struct {
	Name  string `json:"name"`
	Phone string `json:"phone"`
}

// ReceiptLine adalah satu baris barang.
type ReceiptLine struct {
	Name string `json:"name"`
	Unit string `json:"unit,omitempty"`
	Qty  int64  `json:"qty"`
	// QtyText diisi untuk barang harga diisi kasir: jumlah dalam satuan jual
	// (mis. "1,3 kg"); Qty-nya dalam satuan dasar.
	QtyText string `json:"qty_text,omitempty"`
	Price   int64  `json:"price"`
	Total   int64  `json:"total"`
	Badge   string `json:"badge,omitempty"`
	Free    int64  `json:"free_qty,omitempty"`
	// VatTaxable: barang kena PPN (ditandai * di struk) bila transaksi memakai PPN.
	VatTaxable bool `json:"vat_taxable,omitempty"`
}

// ReceiptBundle adalah baris potongan paket.
type ReceiptBundle struct {
	Name     string `json:"name"`
	Sets     int64  `json:"sets"`
	Discount int64  `json:"discount"`
}

// ReceiptTotals adalah total struk.
type ReceiptTotals struct {
	Subtotal       int64  `json:"subtotal"` // setelah promo, sebelum diskon member & PPN
	Saving         int64  `json:"saving"`
	MemberDiscount int64  `json:"member_discount"`
	VatLabel       string `json:"vat_label,omitempty"`
	VatRateBP      int64  `json:"vat_rate_bp,omitempty"`
	VatAmount      int64  `json:"vat_amount,omitempty"`
	Total          int64  `json:"total"` // termasuk PPN
	// Pembulatan tunai (SA 13 A.4): hanya terisi bila tunai dan pembulatan > 0.
	CashRounding int64 `json:"cash_rounding,omitempty"`
	CashTotal    int64 `json:"cash_total,omitempty"`
	Donation     int64 `json:"donation,omitempty"` // donasi Rp1–99 (SA 14)
	Paid         int64 `json:"paid,omitempty"`     // total + donasi, hanya bila ada donasi
	NoTotal      bool  `json:"no_total,omitempty"` // struk tukar: TOTAL tidak dicetak (memuat nilai retur)
}

// VatRateText menulis tarif basis poin sebagai persen Indonesia: 1100 -> "11%", 1150 -> "11,5%".
func VatRateText(bp int64) string {
	if bp%100 == 0 {
		return fmt.Sprintf("%d%%", bp/100)
	}
	t := strings.TrimRight(fmt.Sprintf("%d,%02d", bp/100, bp%100), "0")
	return t + "%"
}

// ReceiptRow adalah baris label–nilai tambahan (retur, pelunasan).
type ReceiptRow struct {
	Label string `json:"label"`
	Value string `json:"value"`
	Bold  bool   `json:"bold,omitempty"`
}

// ReceiptPayment adalah cara bayar.
type ReceiptPayment struct {
	Method   string `json:"method"`
	Received int64  `json:"received"`
	Change   int64  `json:"change"`
}

// StoreInfo memuat kop struk dari pengaturan.
func StoreInfo(ctx context.Context, q Q) (ReceiptStore, error) {
	rows, err := q.QueryContext(ctx, `SELECT key, value FROM settings WHERE key IN ('store_name','store_address','store_phone','receipt_footer','receipt_logo_png')`)
	if err != nil {
		return ReceiptStore{}, err
	}
	defer rows.Close()
	var s ReceiptStore
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return s, err
		}
		switch k {
		case "store_name":
			s.Name = v
		case "store_address":
			s.Address = v
		case "store_phone":
			s.Phone = v
		case "receipt_footer":
			s.Footer = v
		case "receipt_logo_png":
			if v != "" {
				h := sha1.Sum([]byte(v))
				s.LogoHash = hex.EncodeToString(h[:6])
			}
		}
	}
	return s, rows.Err()
}

func unitLabel(name string, factor int64) string {
	if factor <= 1 {
		return ""
	}
	return fmt.Sprintf("%s isi %d", strings.Title(name), factor) //nolint:staticcheck // cukup untuk satuan pendek
}

type noteJSON struct {
	Badges     []string `json:"badges"`
	FreeQty    int64    `json:"free_qty"`
	BundleDisc int64    `json:"bundle_disc"`
}

// saleLines memuat baris struk penjualan dan paketnya.
func saleLines(ctx context.Context, q Q, saleID int64) ([]ReceiptLine, []ReceiptBundle, error) {
	rows, err := q.QueryContext(ctx, `SELECT si.name, COALESCE(si.unit_name,''), si.factor, si.qty, si.unit_price, si.gross, si.promo_discount,
		COALESCE(si.pricing_note,'{}'), si.bundle_id, COALESCE(b.name,''), COALESCE(si.bundle_sets,0), si.open_price, COALESCE(si.price_per,1), si.vat_rate_bp > 0
		FROM sale_items si LEFT JOIN bundles b ON b.id = si.bundle_id WHERE si.sale_id = ? ORDER BY si.line_no`, saleID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	lines := []ReceiptLine{}
	bundles := []ReceiptBundle{}
	bidx := map[int64]int{}
	for rows.Next() {
		var l ReceiptLine
		var unit, note, bname string
		var factor, gross, promo, sets, pricePer int64
		var open bool
		var bundleID sql.NullInt64
		if err := rows.Scan(&l.Name, &unit, &factor, &l.Qty, &l.Price, &gross, &promo, &note, &bundleID, &bname, &sets, &open, &pricePer, &l.VatTaxable); err != nil {
			return nil, nil, err
		}
		var n noteJSON
		_ = json.Unmarshal([]byte(note), &n)
		l.Unit = unitLabel(unit, factor)
		if open {
			l.Unit, l.QtyText = "", OpenQtyText(l.Qty, pricePer, unit)
		}
		l.Total = gross - (promo - n.BundleDisc)
		l.Free = n.FreeQty
		for _, b := range n.Badges {
			if b != "PAKET" {
				l.Badge = b
				break
			}
		}
		if bundleID.Valid {
			i, ok := bidx[bundleID.Int64]
			if !ok {
				i = len(bundles)
				bidx[bundleID.Int64] = i
				bundles = append(bundles, ReceiptBundle{Name: bname})
			}
			bundles[i].Discount -= n.BundleDisc
		}
		lines = append(lines, l)
	}
	// Jumlah set paket: ambil dari baris mana pun (sama untuk semua isi).
	for i := range bundles {
		_ = q.QueryRowContext(ctx, `SELECT MAX(bundle_sets) FROM sale_items si JOIN bundles b ON b.id = si.bundle_id WHERE si.sale_id = ? AND b.name = ?`,
			saleID, bundles[i].Name).Scan(&bundles[i].Sets)
	}
	return lines, bundles, rows.Err()
}

// SaleReceipt menyusun struk penjualan. reprint menambah tanda CETAK ULANG.
func SaleReceipt(ctx context.Context, q Q, saleID int64, reprint bool) (*Receipt, error) {
	r := &Receipt{Kind: "sale", Marks: []string{}, Copies: []ReceiptCopy{{}}, Rows: []ReceiptRow{}}
	var member, debtCust, status sql.NullString
	var method string
	var cashRecv sql.NullInt64
	var change, total, promo, memberDisc, gross, vat, vatRate, rounding int64
	err := q.QueryRowContext(ctx, `SELECT s.number, s.created_at, u.full_name, st.name, s.member_name, s.payment_method, s.cash_received, s.change_amount,
		s.total, s.promo_discount, s.member_discount, s.debt_customer, s.status, s.gross_total, s.vat_amount, s.vat_rate_bp, s.cash_rounding FROM sales s JOIN users u ON u.id = s.user_id
		JOIN stations st ON st.id = s.station_id WHERE s.id = ?`, saleID).
		Scan(&r.Number, &r.Time, &r.Cashier, &r.Station, &member, &method, &cashRecv, &change, &total, &promo, &memberDisc, &debtCust, &status, &gross, &vat, &vatRate, &rounding)
	if err != nil {
		if isNoRows(err) {
			return nil, NotFound("Transaksi tidak ditemukan")
		}
		return nil, err
	}
	if r.Store, err = StoreInfo(ctx, q); err != nil {
		return nil, err
	}
	r.Member = member.String
	if r.Lines, r.Bundles, err = saleLines(ctx, q, saleID); err != nil {
		return nil, err
	}
	r.Totals = ReceiptTotals{Subtotal: gross - promo, Saving: promo, MemberDiscount: memberDisc, Total: total}
	if rounding > 0 {
		r.Totals.CashRounding = rounding
		if method == "cash" {
			r.Totals.CashTotal = total + rounding
		}
	}
	if d := receiptDonation(ctx, q, "sales", saleID); d > 0 {
		r.Totals.Donation, r.Totals.Paid = d, total+d
	}
	if vat > 0 {
		_, label := VatSettings(ctx, q)
		r.Totals.VatLabel, r.Totals.VatRateBP, r.Totals.VatAmount = label, vatRate, vat
	} else {
		for i := range r.Lines {
			r.Lines[i].VatTaxable = false
		}
	}
	if reprint {
		r.Marks = append(r.Marks, "CETAK ULANG")
	}
	if status.String == "void" {
		r.Marks = append(r.Marks, "DIBATALKAN")
	}
	switch method {
	case "debt":
		var phone sql.NullString
		var dstatus string
		_ = q.QueryRowContext(ctx, `SELECT phone, status FROM customer_debts WHERE sale_id = ?`, saleID).Scan(&phone, &dstatus)
		r.Debtor = &ReceiptDebtor{Name: debtCust.String, Phone: phone.String}
		if dstatus == "paid" {
			r.Marks = append(r.Marks, "UTANG / SUDAH LUNAS")
		} else {
			r.Marks = append(r.Marks, "UTANG / BELUM LUNAS")
		}
		r.Copies = []ReceiptCopy{{Label: "Lembar 1: Pembeli"}, {Label: "Lembar 2: Toko", Signature: true}}
		r.Payment = &ReceiptPayment{Method: "Utang"}
	case "exchange":
		r.Marks = append(r.Marks, "TUKAR")
		rows, err := q.QueryContext(ctx, `SELECT method, amount FROM sale_payments WHERE sale_id = ? ORDER BY id`, saleID)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var m string
			var a int64
			_ = rows.Scan(&m, &a)
			label := "Bayar " + MethodLabel(m)
			if m == "exchange_credit" {
				label = "Nilai barang dikembalikan"
			}
			r.Rows = append(r.Rows, ReceiptRow{Label: label, Value: Rupiah(a)})
		}
		rows.Close()
		if cashRecv.Valid {
			r.Payment = &ReceiptPayment{Method: "Tunai", Received: cashRecv.Int64, Change: change}
		}
	default:
		r.Payment = &ReceiptPayment{Method: MethodLabel(method), Received: cashRecv.Int64, Change: change}
		if method != "cash" {
			r.Payment.Received = total
		}
	}
	return r, nil
}

// VoidReceipt menyusun struk pembatalan.
func VoidReceipt(ctx context.Context, q Q, saleID int64, cashOut int64) (*Receipt, error) {
	r, err := SaleReceipt(ctx, q, saleID, false)
	if err != nil {
		return nil, err
	}
	r.Kind = "void"
	r.Copies = []ReceiptCopy{{}}
	r.Payment = nil
	var reason string
	_ = q.QueryRowContext(ctx, `SELECT COALESCE(void_reason,'') FROM sales WHERE id = ?`, saleID).Scan(&reason)
	r.Rows = append(r.Rows, ReceiptRow{Label: "Alasan", Value: reason})
	if cashOut > 0 {
		r.Rows = append(r.Rows, ReceiptRow{Label: "Uang dikembalikan", Value: Rupiah(cashOut), Bold: true})
	}
	return r, nil
}

// DebtPaymentReceipt menyusun struk pelunasan (LUNAS).
func DebtPaymentReceipt(ctx context.Context, q Q, paymentID int64) (*Receipt, error) {
	r := &Receipt{Kind: "debt_payment", Marks: []string{"LUNAS"}, Copies: []ReceiptCopy{{}}, Rows: []ReceiptRow{}, Bundles: []ReceiptBundle{}}
	var method string
	var cash sql.NullInt64
	var change, total, rounding int64
	var name string
	err := q.QueryRowContext(ctx, `SELECT p.number, p.created_at, u.full_name, st.name, p.customer_name, p.method, p.cash_received, p.change_amount, p.total, p.cash_rounding
		FROM debt_payments p JOIN users u ON u.id = p.user_id JOIN stations st ON st.id = p.station_id WHERE p.id = ?`, paymentID).
		Scan(&r.Number, &r.Time, &r.Cashier, &r.Station, &name, &method, &cash, &change, &total, &rounding)
	if err != nil {
		if isNoRows(err) {
			return nil, NotFound("Pelunasan tidak ditemukan")
		}
		return nil, err
	}
	if r.Store, err = StoreInfo(ctx, q); err != nil {
		return nil, err
	}
	r.Debtor = &ReceiptDebtor{Name: name}
	rows, err := q.QueryContext(ctx, `SELECT s.number, substr(s.created_at,1,10), d.amount, COALESCE(d.phone,'') FROM customer_debts d JOIN sales s ON s.id = d.sale_id
		WHERE d.payment_id = ? ORDER BY s.id`, paymentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	r.Lines = []ReceiptLine{}
	for rows.Next() {
		var num, date, phone string
		var amt int64
		if err := rows.Scan(&num, &date, &amt, &phone); err != nil {
			return nil, err
		}
		r.Debtor.Phone = phone
		r.Lines = append(r.Lines, ReceiptLine{Name: "Utang " + num + " (" + date + ")", Qty: 1, Price: amt, Total: amt})
	}
	r.Totals = ReceiptTotals{Total: total}
	if rounding > 0 && method == "cash" {
		r.Totals.CashRounding, r.Totals.CashTotal = rounding, total+rounding
	}
	if d := receiptDonation(ctx, q, "debt_payments", paymentID); d > 0 {
		r.Totals.Donation, r.Totals.Paid = d, total+rounding+d
	}
	r.Payment = &ReceiptPayment{Method: MethodLabel(method), Received: total + rounding, Change: change}
	if cash.Valid {
		r.Payment.Received = cash.Int64
	}
	return r, nil
}

// ReturnReceipt menyusun struk retur / tukar.
func ReturnReceipt(ctx context.Context, q Q, returnID int64) (*Receipt, error) {
	r := &Receipt{Kind: "return", Marks: []string{"RETUR"}, Copies: []ReceiptCopy{{}}, Rows: []ReceiptRow{}, Bundles: []ReceiptBundle{}, Lines: []ReceiptLine{}}
	var settlement, reason, saleNo string
	var total, cashOut, refundRound int64
	var exSale sql.NullInt64
	err := q.QueryRowContext(ctx, `SELECT r.number, r.created_at, u.full_name, st.name, r.settlement, r.reason, r.total, r.cash_out, r.exchange_sale_id, s.number, r.cash_rounding
		FROM customer_returns r JOIN users u ON u.id = r.user_id JOIN stations st ON st.id = r.station_id JOIN sales s ON s.id = r.sale_id WHERE r.id = ?`, returnID).
		Scan(&r.Number, &r.Time, &r.Cashier, &r.Station, &settlement, &reason, &total, &cashOut, &exSale, &saleNo, &refundRound)
	if err != nil {
		if isNoRows(err) {
			return nil, NotFound("Retur tidak ditemukan")
		}
		return nil, err
	}
	if r.Store, err = StoreInfo(ctx, q); err != nil {
		return nil, err
	}
	rows, err := q.QueryContext(ctx, `SELECT si.name, COALESCE(si.unit_name,''), si.factor, ri.qty, ri.amount, ri.condition, si.open_price,
		COALESCE(si.price_per,1), si.unit_price FROM customer_return_items ri
		JOIN sale_items si ON si.id = ri.sale_item_id WHERE ri.return_id = ? ORDER BY ri.id`, returnID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var l ReceiptLine
		var unit, cond string
		var factor, pricePer, unitPrice int64
		var open bool
		if err := rows.Scan(&l.Name, &unit, &factor, &l.Qty, &l.Total, &cond, &open, &pricePer, &unitPrice); err != nil {
			rows.Close()
			return nil, err
		}
		l.Unit = unitLabel(unit, factor)
		if l.Qty > 0 {
			l.Price = l.Total / l.Qty
		}
		if open {
			l.Unit, l.QtyText, l.Price = "", OpenQtyText(l.Qty, pricePer, unit), unitPrice
		}
		l.Badge = "RETUR"
		if cond == "damaged" {
			l.Badge = "RETUR RUSAK"
		}
		r.Lines = append(r.Lines, l)
	}
	rows.Close()
	r.Rows = append(r.Rows, ReceiptRow{Label: "Struk asal", Value: saleNo}, ReceiptRow{Label: "Alasan", Value: reason},
		ReceiptRow{Label: "Nilai retur", Value: Rupiah(total), Bold: true})
	r.Totals = ReceiptTotals{Total: total}
	switch settlement {
	case "refund_cash":
		if refundRound > 0 {
			r.Rows = append(r.Rows, ReceiptRow{Label: "Pembulatan", Value: Rupiah(refundRound)})
		}
		r.Rows = append(r.Rows, ReceiptRow{Label: "Uang dikembalikan", Value: Rupiah(cashOut + refundRound), Bold: true})
	case "reduce_debt":
		r.Rows = append(r.Rows, ReceiptRow{Label: "Mengurangi utang", Value: Rupiah(total), Bold: true})
	case "exchange":
		r.Marks = []string{"RETUR", "TUKAR"}
		if exSale.Valid {
			ex, err := SaleReceipt(ctx, q, exSale.Int64, false)
			if err != nil {
				return nil, err
			}
			// Baris retur memakai nilai termasuk PPN: samakan baris pengganti (QA tukar barang).
			var vats []int64
			if vr, err := q.QueryContext(ctx, `SELECT vat_amount FROM sale_items WHERE sale_id = ? ORDER BY line_no`, exSale.Int64); err == nil {
				for vr.Next() {
					var v int64
					_ = vr.Scan(&v)
					vats = append(vats, v)
				}
				vr.Close()
			}
			for i, l := range ex.Lines {
				l.Badge = "PENGGANTI"
				if i < len(vats) && vats[i] > 0 {
					l.Total += vats[i]
					if l.QtyText == "" && l.Qty > 0 && l.Free == 0 {
						l.Price = l.Total / l.Qty
					}
				}
				r.Lines = append(r.Lines, l)
			}
			r.Bundles = ex.Bundles
			r.Totals.NoTotal = true
			r.Rows = append(r.Rows, ReceiptRow{Label: "Nilai pengganti", Value: Rupiah(ex.Totals.Total)})
			if ex.Totals.VatAmount > 0 {
				r.Rows = append(r.Rows, ReceiptRow{Label: "  termasuk " + ex.Totals.VatLabel + " " + VatRateText(ex.Totals.VatRateBP), Value: Rupiah(ex.Totals.VatAmount)})
			}
			diff := ex.Totals.Total - total
			switch {
			case diff > 0:
				if ex.Totals.CashRounding > 0 {
					r.Rows = append(r.Rows, ReceiptRow{Label: "Selisih", Value: Rupiah(diff)}, ReceiptRow{Label: "Pembulatan", Value: Rupiah(ex.Totals.CashRounding)})
					diff += ex.Totals.CashRounding
				}
				r.Rows = append(r.Rows, ReceiptRow{Label: "Pembeli bayar", Value: Rupiah(diff), Bold: true})
				r.Payment = ex.Payment
				if r.Payment == nil {
					var m string
					if q.QueryRowContext(ctx, `SELECT method FROM sale_payments WHERE sale_id = ? AND method <> 'exchange_credit' ORDER BY id LIMIT 1`, exSale.Int64).Scan(&m) == nil {
						r.Payment = &ReceiptPayment{Method: MethodLabel(m), Received: diff}
					}
				}
			case diff < 0 && cashOut > 0:
				if refundRound > 0 {
					r.Rows = append(r.Rows, ReceiptRow{Label: "Pembulatan", Value: Rupiah(refundRound)})
				}
				r.Rows = append(r.Rows, ReceiptRow{Label: "Uang dikembalikan", Value: Rupiah(cashOut + refundRound), Bold: true})
			case diff < 0:
				r.Rows = append(r.Rows, ReceiptRow{Label: "Mengurangi utang", Value: Rupiah(-diff), Bold: true})
			}
			r.Rows = append(r.Rows, ReceiptRow{Label: "Struk pengganti", Value: ex.Number})
		}
	}
	return r, nil
}

// OpenQtyText menampilkan jumlah satuan dasar dalam satuan jual, mis.
// 1300 g dengan isi 1000 → "1,3 kg" (05 §7).
func OpenQtyText(base, per int64, unit string) string {
	if per <= 1 {
		return strings.TrimSpace(fmt.Sprintf("%d %s", base, unit))
	}
	whole, frac := base/per, base%per
	s := fmt.Sprintf("%d", whole)
	if frac != 0 {
		// tiga angka desimal cukup untuk gram per kg; buang nol di belakang.
		d := fmt.Sprintf("%03d", frac*1000/per)
		s += "," + strings.TrimRight(d, "0")
		if strings.HasSuffix(s, ",") {
			s = strings.TrimSuffix(s, ",")
		}
	}
	return strings.TrimSpace(s + " " + unit)
}

// receiptDonation: donasi sebuah transaksi (apa pun statusnya, agar cetak ulang konsisten).
func receiptDonation(ctx context.Context, q Q, refTable string, refID int64) int64 {
	var a int64
	_ = q.QueryRowContext(ctx, `SELECT amount FROM donations WHERE ref_table = ? AND ref_id = ?`, refTable, refID).Scan(&a)
	return a
}
