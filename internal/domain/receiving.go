package domain

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"
)

// ReceiptItemInput adalah baris nota barang datang.
type ReceiptItemInput struct {
	ProductID     int64  `json:"product_id"`
	UnitID        int64  `json:"unit_id"`
	Qty           int64  `json:"qty"`
	UnitPrice     int64  `json:"unit_price"` // harga beli neto per satuan di nota
	Expiry        string `json:"expiry_date"`
	VatApplicable *bool  `json:"vat_applicable"` // kosong = ikut products.vat_taxable
}

// ReceiptDiscount adalah diskon nota (SA 09 §1): amount = rupiah, percent = basis poin (2,5% = 250).
type ReceiptDiscount struct {
	Kind  string `json:"kind"`
	Value int64  `json:"value"`
}

// ReceiptCost adalah satu baris biaya lainnya di nota (SA 09 §1.3): ongkir, bongkar, dll.
type ReceiptCost struct {
	Description string `json:"description"`
	Amount      int64  `json:"amount"`
	BilledTo    string `json:"billed_to"` // supplier / other
	Payee       string `json:"payee,omitempty"`
}

// ReceiptInput adalah barang datang (05 §10) atau stok awal impor.
type ReceiptInput struct {
	SupplierID  int64              `json:"supplier_id"`
	Kind        string             `json:"-"` // purchase / opening
	InvoiceNo   string             `json:"invoice_no"`
	InvoiceDate string             `json:"invoice_date"`
	Payment     string             `json:"payment"` // paid / credit
	DueDate     string             `json:"due_date"`
	Note        string             `json:"note"`
	Discount    *ReceiptDiscount   `json:"discount"`
	VatAmount   int64              `json:"vat_amount"`
	OtherCosts  []ReceiptCost      `json:"other_costs"`
	Items       []ReceiptItemInput `json:"items"`
	UserID      int64              `json:"-"`
}

// Correction adalah info koreksi stok minus untuk ditampilkan.
type Correction struct {
	ProductID int64  `json:"product_id"`
	Name      string `json:"name"`
	Qty       int64  `json:"qty"`
}

// ReceiptItemPlan adalah hasil hitung satu baris nota (SA 09 §1.2).
type ReceiptItemPlan struct {
	ProductID     int64  `json:"product_id"`
	Name          string `json:"name"`
	Kind          string `json:"kind"`
	Total         int64  `json:"total"`
	VatApplicable bool   `json:"vat_applicable"`
	DiscountAlloc int64  `json:"discount_alloc"`
	VatAlloc      int64  `json:"vat_alloc"`
	CostAlloc     int64  `json:"cost_alloc"`
	NetTotal      int64  `json:"net_total"`
	UnitCost      int64  `json:"unit_cost"` // per satuan di nota, rupiah (dibulatkan)
	factor, base  int64
	costC         int64
	track         bool
	unitPrice     int64
}

// ReceiptResult adalah hasil simpan (atau pratinjau) barang datang.
type ReceiptResult struct {
	ReceiptID      int64             `json:"receipt_id,omitempty"`
	Number         string            `json:"number,omitempty"`
	Subtotal       int64             `json:"subtotal"`
	DiscountKind   string            `json:"discount_kind,omitempty"`
	DiscountValue  int64             `json:"discount_value"`
	DiscountAmount int64             `json:"discount_amount"`
	VatAmount      int64             `json:"vat_amount"`
	OtherCosts     []ReceiptCost     `json:"other_costs"`
	CostSupplier   int64             `json:"other_cost_supplier"`
	CostOther      int64             `json:"other_cost_other"`
	Total          int64             `json:"total"`           // tagihan supplier
	InventoryTotal int64             `json:"inventory_total"` // nilai barang masuk stok
	Lines          []ReceiptItemPlan `json:"lines"`
	Corrections    []Correction      `json:"corrections"`
}

// unitOf mengembalikan faktor dan product_id satuan.
func unitOf(ctx context.Context, q Q, productID, unitID int64) (factor int64, err error) {
	if unitID == 0 {
		return 1, nil
	}
	var pid int64
	if err := q.QueryRowContext(ctx, `SELECT product_id, factor FROM product_units WHERE id = ?`, unitID).Scan(&pid, &factor); err != nil {
		if isNoRows(err) {
			return 0, Bad("Satuan tidak ditemukan")
		}
		return 0, err
	}
	if pid != productID {
		return 0, Bad("Satuan bukan milik barang ini")
	}
	return factor, nil
}

// SplitProportional membagi value (rupiah bulat) sebanding bobot dengan metode sisa terbesar;
// Σ hasil = value persis. Bobot 0 tidak mendapat bagian; semua bobot 0 = semua 0.
func SplitProportional(value int64, weights []int64) []int64 {
	out := make([]int64, len(weights))
	var sum int64
	for _, w := range weights {
		sum += w
	}
	if sum == 0 || value == 0 {
		return out
	}
	type rem struct {
		i int
		r int64
	}
	rems := make([]rem, 0, len(weights))
	var assigned int64
	for i, w := range weights {
		q, r := mulDiv(value, w, sum)
		out[i] = q
		assigned += q
		if w > 0 {
			rems = append(rems, rem{i, r})
		}
	}
	sort.SliceStable(rems, func(a, b int) bool { return rems[a].r > rems[b].r })
	for k := 0; assigned < value && len(rems) > 0; k = (k + 1) % len(rems) {
		out[rems[k].i]++
		assigned++
	}
	return out
}

// PlanReceipt menghitung nota tanpa menyimpan: subtotal, diskon, PPN, alokasi per baris (SA 09 §1.2).
func PlanReceipt(ctx context.Context, q Q, in ReceiptInput) (*ReceiptResult, error) {
	if in.Kind == "" {
		in.Kind = "purchase"
	}
	if len(in.Items) == 0 {
		return nil, Bad("Isi barang di nota dulu")
	}
	out := &ReceiptResult{Lines: []ReceiptItemPlan{}, Corrections: []Correction{}, OtherCosts: []ReceiptCost{}}
	if in.Kind == "purchase" {
		if len(in.OtherCosts) > 10 {
			return nil, Bad("Biaya lainnya maksimal 10 baris")
		}
		for i, c := range in.OtherCosts {
			c.Description = strings.TrimSpace(c.Description)
			c.Payee = strings.TrimSpace(c.Payee)
			if c.Description == "" {
				return nil, &Error{Status: 400, Msg: fmt.Sprintf("Biaya %d: keterangan wajib diisi", i+1), Fields: map[string]string{fmt.Sprintf("cost_%d", i): "Isi keterangan"}}
			}
			if c.Amount <= 0 {
				return nil, &Error{Status: 400, Msg: fmt.Sprintf("Biaya %d (%s): nilai harus lebih dari 0", i+1, c.Description), Fields: map[string]string{fmt.Sprintf("cost_%d", i): "Isi nilai"}}
			}
			switch c.BilledTo {
			case "supplier":
				c.Payee = ""
				out.CostSupplier += c.Amount
			case "other":
				out.CostOther += c.Amount
			default:
				return nil, Bad("Biaya %d: pilih ditagih supplier atau dibayar ke pihak lain", i+1)
			}
			out.OtherCosts = append(out.OtherCosts, c)
		}
	}
	for i, it := range in.Items {
		if it.Qty <= 0 || it.UnitPrice < 0 {
			return nil, Bad("Baris %d: jumlah dan harga beli harus diisi", i+1)
		}
		var l ReceiptItemPlan
		var vatTaxable bool
		if err := q.QueryRowContext(ctx, `SELECT name, track_stock, kind, vat_taxable FROM products WHERE id = ?`, it.ProductID).Scan(&l.Name, &l.track, &l.Kind, &vatTaxable); err != nil {
			return nil, Bad("Baris %d: barang tidak ditemukan", i+1)
		}
		if l.Kind == KindRecipe {
			return nil, Bad("Baris %d: %s adalah racikan dan tidak punya stok", i+1, l.Name)
		}
		if l.Kind == KindService {
			return nil, Bad("Baris %d: %s adalah jasa dan tidak punya stok", i+1, l.Name)
		}
		factor, err := unitOf(ctx, q, it.ProductID, it.UnitID)
		if err != nil {
			return nil, err
		}
		l.ProductID, l.factor, l.base = it.ProductID, factor, it.Qty*factor
		l.unitPrice = it.UnitPrice
		if l.Kind == KindCoin && in.Kind == "opening" {
			l.unitPrice = 0 // stok awal koin: hanya jumlah, harga beli bukan biaya (SA 08 §3.3)
		}
		l.Total = it.Qty * l.unitPrice
		l.VatApplicable = vatTaxable
		if it.VatApplicable != nil {
			l.VatApplicable = *it.VatApplicable
		}
		out.Subtotal += l.Total
		out.Lines = append(out.Lines, l)
	}
	if in.Kind == "purchase" {
		if d := in.Discount; d != nil && d.Value != 0 {
			switch d.Kind {
			case "amount":
				out.DiscountAmount = d.Value
			case "percent":
				if d.Value < 0 || d.Value > 10000 {
					return nil, &Error{Status: 400, Msg: "Diskon persen harus 0 sampai 100%", Fields: map[string]string{"discount": "0–100%"}}
				}
				q, r := mulDiv(out.Subtotal, d.Value, 10000)
				if r*2 >= 10000 {
					q++
				}
				out.DiscountAmount = q
			default:
				return nil, Bad("Jenis diskon nota: rupiah atau persen")
			}
			out.DiscountKind, out.DiscountValue = d.Kind, d.Value
			if out.DiscountAmount < 0 || out.DiscountAmount > out.Subtotal {
				return nil, &Error{Status: 400, Msg: "Diskon nota tidak boleh lebih dari subtotal", Fields: map[string]string{"discount": "Maksimal " + Rupiah(out.Subtotal)}}
			}
		}
		if in.VatAmount < 0 {
			return nil, Bad("PPN tidak boleh minus")
		}
		out.VatAmount = in.VatAmount
	}
	w := make([]int64, len(out.Lines))
	for i, l := range out.Lines {
		w[i] = l.Total
	}
	disc := SplitProportional(out.DiscountAmount, w)
	vw := make([]int64, len(out.Lines))
	anyVat := false
	for i := range out.Lines {
		out.Lines[i].DiscountAlloc = disc[i]
		if out.Lines[i].VatApplicable {
			anyVat = true
			vw[i] = out.Lines[i].Total - disc[i]
		}
	}
	if out.VatAmount > 0 && !anyVat {
		return nil, &Error{Status: 400, Msg: "Tidak ada barang yang kena PPN di nota ini", Fields: map[string]string{"vat_amount": "Centang Kena PPN pada barangnya"}}
	}
	if out.VatAmount > 0 {
		allZero := true
		for _, x := range vw {
			if x > 0 {
				allZero = false
			}
		}
		if allZero { // semua baris kena PPN bernilai 0: bagi rata per baris
			for i := range out.Lines {
				if out.Lines[i].VatApplicable {
					vw[i] = 1
				}
			}
		}
	}
	vat := SplitProportional(out.VatAmount, vw)
	// Biaya lainnya: dibagi sekali ke semua baris, sebanding nilai setelah diskon + PPN (SA 09 §1.3).
	cw := make([]int64, len(out.Lines))
	anyW := false
	for i, l := range out.Lines {
		cw[i] = l.Total - disc[i] + vat[i]
		if cw[i] > 0 {
			anyW = true
		}
	}
	if !anyW {
		for i := range cw {
			cw[i] = 1
		}
	}
	cost := SplitProportional(out.CostSupplier+out.CostOther, cw)
	for i := range out.Lines {
		l := &out.Lines[i]
		l.VatAlloc = vat[i]
		l.CostAlloc = cost[i]
		l.NetTotal = l.Total - l.DiscountAlloc + l.VatAlloc + l.CostAlloc
		out.InventoryTotal += l.NetTotal
		if l.base > 0 {
			l.costC = (l.NetTotal*100*2 + l.base) / (l.base * 2)
		}
		if qty := l.base / l.factor; qty > 0 {
			l.UnitCost = (l.NetTotal*2 + qty) / (qty * 2)
		}
	}
	out.Total = out.Subtotal - out.DiscountAmount + out.VatAmount + out.CostSupplier
	return out, nil
}

// CreateReceipt menyimpan barang datang: batch per baris (nilai neto setelah diskon nota & PPN) + koreksi stok minus.
func CreateReceipt(ctx context.Context, tx *sql.Tx, in ReceiptInput) (*ReceiptResult, error) {
	if in.Kind == "" {
		in.Kind = "purchase"
	}
	pay := in.Payment
	if in.Kind == "opening" {
		pay = "none"
	} else {
		if in.SupplierID == 0 {
			return nil, &Error{Status: 400, Msg: "Pilih supplier", Fields: map[string]string{"supplier_id": "Wajib dipilih"}}
		}
		if pay != "paid" && pay != "credit" {
			return nil, Bad("Pilih pembayaran: lunas atau tempo")
		}
		if pay == "credit" && strings.TrimSpace(in.DueDate) == "" {
			return nil, &Error{Status: 400, Msg: "Isi tanggal jatuh tempo", Fields: map[string]string{"due_date": "Wajib untuk tempo"}}
		}
	}
	out, err := PlanReceipt(ctx, tx, in)
	if err != nil {
		return nil, err
	}
	number, err := docNumber(ctx, tx, "receipt", "", "BD", 3)
	if err != nil {
		return nil, err
	}
	if in.InvoiceDate == "" {
		in.InvoiceDate = Now().Format("2006-01-02")
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO receipts (number, supplier_id, kind, invoice_no, invoice_date, total, payment, due_date, note, user_id, created_at,
		subtotal, discount_kind, discount_value, discount_amount, vat_amount, other_cost_supplier, other_cost_other, inventory_total)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, number, nullID(in.SupplierID), in.Kind, nullStr(in.InvoiceNo), in.InvoiceDate, out.Total, pay,
		nullStr(in.DueDate), nullStr(in.Note), in.UserID, nowStr(), out.Subtotal, nullStr(out.DiscountKind), out.DiscountValue, out.DiscountAmount, out.VatAmount,
		out.CostSupplier, out.CostOther, out.InventoryTotal)
	if err != nil {
		return nil, err
	}
	rid, _ := res.LastInsertId()
	out.ReceiptID, out.Number = rid, number
	for i, c := range out.OtherCosts {
		if _, err := tx.ExecContext(ctx, `INSERT INTO receipt_costs (receipt_id, line_no, description, amount, billed_to, payee) VALUES (?, ?, ?, ?, ?, ?)`,
			rid, i+1, c.Description, c.Amount, c.BilledTo, nullStr(c.Payee)); err != nil {
			return nil, err
		}
	}
	for i, it := range in.Items {
		l := out.Lines[i]
		r, err := tx.ExecContext(ctx, `INSERT INTO receipt_items (receipt_id, product_id, unit_id, qty, factor, base_qty, unit_price, total, expiry_date,
			vat_applicable, discount_alloc, vat_alloc, cost_alloc, net_total)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, rid, it.ProductID, nullID(it.UnitID), it.Qty, l.factor, l.base, l.unitPrice, l.Total, nullStr(it.Expiry),
			l.VatApplicable, l.DiscountAlloc, l.VatAlloc, l.CostAlloc, l.NetTotal)
		if err != nil {
			return nil, err
		}
		itemID, _ := r.LastInsertId()
		if l.Kind == KindCoin {
			// Koin: tanpa batch/FIFO; net_total baris = Biaya permainan (SA 08 §3.3, 09 §1.2).
			if _, err := tx.ExecContext(ctx, `INSERT INTO stock_movements (product_id, type, qty_change, value, ref_table, ref_id, user_id, created_at)
				VALUES (?, 'coin_in', ?, 0, 'receipt_items', ?, ?, ?)`, it.ProductID, l.base, itemID, in.UserID, nowStr()); err != nil {
				return nil, err
			}
			if _, err := tx.ExecContext(ctx, `UPDATE products SET stock_qty = stock_qty + ?, updated_at = ? WHERE id = ?`, l.base, nowStr(), it.ProductID); err != nil {
				return nil, err
			}
			continue
		}
		if !l.track { // barang harga diisi kasir: dicatat sebagai pembelian saja
			continue
		}
		src, mt := "receipt", "receipt"
		if in.Kind == "opening" {
			src, mt = "opening", "opening"
		}
		batchID, corrected, err := StockIn(ctx, tx, StockInParams{ProductID: it.ProductID, BaseQty: l.base, CostC: l.costC, Source: src, SourceID: rid,
			Expiry: it.Expiry, MoveType: mt, RefTable: "receipt_items", RefID: itemID, UserID: in.UserID})
		if err != nil {
			return nil, err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE receipt_items SET batch_id = ? WHERE id = ?`, batchID, itemID); err != nil {
			return nil, err
		}
		if in.Kind == "purchase" {
			_, err = tx.ExecContext(ctx, `UPDATE products SET last_cost_c = ? WHERE id = ?`, l.costC, it.ProductID)
		} else {
			_, err = tx.ExecContext(ctx, `UPDATE products SET last_cost_c = COALESCE(last_cost_c, ?) WHERE id = ?`, l.costC, it.ProductID)
		}
		if err != nil {
			return nil, err
		}
		if corrected > 0 {
			out.Corrections = append(out.Corrections, Correction{ProductID: it.ProductID, Name: l.Name, Qty: corrected})
		}
	}
	return out, nil
}

// CancelReceipt membatalkan nota yang salah input, hanya jika batch masih utuh dan belum dibayar.
func CancelReceipt(ctx context.Context, tx *sql.Tx, receiptID int64, reason string, userID int64) error {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return Bad("Alasan pembatalan wajib diisi")
	}
	var status, number, kind string
	if err := tx.QueryRowContext(ctx, `SELECT status, number, kind FROM receipts WHERE id = ?`, receiptID).Scan(&status, &number, &kind); err != nil {
		if isNoRows(err) {
			return NotFound("Nota tidak ditemukan")
		}
		return err
	}
	if status != "posted" {
		return Conflict("cancelled", "Nota %s sudah dibatalkan", number)
	}
	if kind == "supplier_exchange" {
		return Conflict("exchange", "Barang pengganti retur supplier tidak bisa dibatalkan di sini")
	}
	var paid, used int64
	_ = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM supplier_payments WHERE receipt_id = ?`, receiptID).Scan(&paid)
	_ = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM receipt_items ri JOIN stock_batches b ON b.id = ri.batch_id
		WHERE ri.receipt_id = ? AND b.qty_remaining <> b.qty_in`, receiptID).Scan(&used)
	if paid > 0 {
		return Conflict("paid", "Nota sudah ada pembayaran. Koreksi lewat retur supplier.")
	}
	if used > 0 {
		return Conflict("used", "Sebagian barang dari nota ini sudah terjual atau keluar. Koreksi lewat retur supplier atau barang keluar.")
	}
	rows, err := tx.QueryContext(ctx, `SELECT ri.id, ri.product_id, b.id, b.qty_in, b.unit_cost_c FROM receipt_items ri
		JOIN stock_batches b ON b.id = ri.batch_id WHERE ri.receipt_id = ?`, receiptID)
	if err != nil {
		return err
	}
	type x struct{ item, product, batch, qty, cost int64 }
	var list []x
	for rows.Next() {
		var v x
		if err := rows.Scan(&v.item, &v.product, &v.batch, &v.qty, &v.cost); err != nil {
			rows.Close()
			return err
		}
		list = append(list, v)
	}
	rows.Close()
	now := nowStr()
	// Baris koin: kurangi jumlah koin kembali (SA 08 §3.3).
	crow, err := tx.QueryContext(ctx, `SELECT ri.id, ri.product_id, ri.base_qty, p.stock_qty, p.name FROM receipt_items ri
		JOIN products p ON p.id = ri.product_id WHERE ri.receipt_id = ? AND p.kind = 'coin'`, receiptID)
	if err != nil {
		return err
	}
	type cx struct {
		item, product, qty, stock int64
		name                      string
	}
	var coins []cx
	for crow.Next() {
		var v cx
		if err := crow.Scan(&v.item, &v.product, &v.qty, &v.stock, &v.name); err != nil {
			crow.Close()
			return err
		}
		coins = append(coins, v)
	}
	crow.Close()
	left := map[int64]int64{}
	for _, v := range coins {
		if _, ok := left[v.product]; !ok {
			left[v.product] = v.stock
		}
		left[v.product] -= v.qty
		if left[v.product] < 0 {
			return Conflict("coin", "Jumlah koin di aplikasi sudah lebih kecil; hitung koin dulu")
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO stock_movements (product_id, type, qty_change, value, ref_table, ref_id, reason, user_id, created_at)
			VALUES (?, 'receipt_cancel', ?, 0, 'receipt_items', ?, ?, ?, ?)`, v.product, -v.qty, v.item, reason, userID, now); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE products SET stock_qty = stock_qty - ? WHERE id = ?`, v.qty, v.product); err != nil {
			return err
		}
	}
	for _, v := range list {
		if _, err := tx.ExecContext(ctx, `UPDATE stock_batches SET qty_remaining = 0 WHERE id = ?`, v.batch); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO stock_movements (product_id, type, qty_change, value, ref_table, ref_id, reason, user_id, created_at)
			VALUES (?, 'receipt_cancel', ?, ?, 'receipt_items', ?, ?, ?, ?)`, v.product, -v.qty, -centsToRp(v.qty*v.cost), v.item, reason, userID, now); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE products SET stock_qty = stock_qty - ? WHERE id = ?`, v.qty, v.product); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE receipts SET status = 'cancelled', cancel_reason = ?, cancelled_at = ? WHERE id = ?`, reason, now, receiptID); err != nil {
		return err
	}
	return Audit(ctx, tx, userID, 0, "receipt.cancel", "receipts", receiptID, map[string]any{"number": number, "reason": reason})
}

// SupplierPaymentInput adalah pembayaran utang supplier (boleh bertahap).
type SupplierPaymentInput struct {
	Amount int64  `json:"amount"`
	Method string `json:"method"` // cash / transfer
	PaidAt string `json:"paid_at"`
	Note   string `json:"note"`
}

// ReceiptOutstanding mengembalikan sisa utang nota.
func ReceiptOutstanding(ctx context.Context, q Q, receiptID int64) (int64, error) {
	var rest int64
	err := q.QueryRowContext(ctx, `SELECT r.total - COALESCE((SELECT SUM(amount) FROM supplier_payments WHERE receipt_id = r.id), 0)
		FROM receipts r WHERE r.id = ? AND r.payment = 'credit' AND r.status = 'posted'`, receiptID).Scan(&rest)
	if isNoRows(err) {
		return 0, NotFound("Nota tempo tidak ditemukan")
	}
	return rest, err
}

// AddSupplierPayment mencatat pembayaran utang supplier.
func AddSupplierPayment(ctx context.Context, tx *sql.Tx, receiptID int64, in SupplierPaymentInput, userID int64) error {
	if in.Method != "cash" && in.Method != "transfer" {
		return Bad("Cara bayar: tunai atau transfer")
	}
	rest, err := ReceiptOutstanding(ctx, tx, receiptID)
	if err != nil {
		return err
	}
	if in.Amount <= 0 || in.Amount > rest {
		return Bad("Nominal harus antara Rp1 dan sisa utang %s", Rupiah(rest))
	}
	if in.PaidAt == "" {
		in.PaidAt = Now().Format("2006-01-02")
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO supplier_payments (receipt_id, amount, method, paid_at, note, user_id, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		receiptID, in.Amount, in.Method, in.PaidAt, nullStr(in.Note), userID, nowStr())
	return err
}
