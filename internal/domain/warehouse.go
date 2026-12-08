package domain

import (
	"context"
	"database/sql"
	"fmt"
	"math/big"
	"sort"
	"strings"
)

// StockOutInput adalah barang keluar rusak/hilang/kedaluwarsa (05 §3.5).
type StockOutInput struct {
	ProductID  int64  `json:"product_id"`
	UnitID     int64  `json:"unit_id"`
	Qty        int64  `json:"qty"`
	ReasonKind string `json:"reason_kind"` // rusak, hilang, kedaluwarsa
	Note       string `json:"note"`
	UserID     int64  `json:"-"`
}

// StockOutResult adalah hasil barang keluar.
type StockOutResult struct {
	Number string `json:"number"`
	Value  int64  `json:"value"`
}

var reasonKinds = map[string]string{"rusak": "Rusak", "hilang": "Hilang", "kedaluwarsa": "Kedaluwarsa"}

// RecordStockOut mencatat barang keluar. Ditolak jika melebihi stok aplikasi.
func RecordStockOut(ctx context.Context, tx *sql.Tx, in StockOutInput) (*StockOutResult, error) {
	label, ok := reasonKinds[in.ReasonKind]
	if !ok {
		return nil, Bad("Pilih alasan: rusak, hilang, atau kedaluwarsa")
	}
	if in.Qty <= 0 {
		return nil, Bad("Jumlah harus lebih dari 0")
	}
	if _, err := requireGoods(ctx, tx, in.ProductID, "dicatat barang keluar"); err != nil {
		return nil, err
	}
	factor, err := unitOf(ctx, tx, in.ProductID, in.UnitID)
	if err != nil {
		return nil, err
	}
	base := in.Qty * factor
	var stock int64
	var track bool
	if err := tx.QueryRowContext(ctx, `SELECT stock_qty, track_stock FROM products WHERE id = ?`, in.ProductID).Scan(&stock, &track); err != nil {
		return nil, NotFound("Barang tidak ditemukan")
	}
	if !track {
		return nil, Bad("Stok barang ini tidak dilacak")
	}
	if base > stock {
		return nil, Conflict("stock", "Stok di aplikasi hanya %d. Catat barang datang dulu jika barang sudah datang.", stock)
	}
	n, err := NextCounter(ctx, tx, "damage:"+today())
	if err != nil {
		return nil, err
	}
	reason := label
	if s := strings.TrimSpace(in.Note); s != "" {
		reason += ": " + s
	}
	_, costC, err := StockOut(ctx, tx, StockOutParams{ProductID: in.ProductID, BaseQty: base, Type: "damage", RefTable: "damage", RefID: n, Reason: reason, UserID: in.UserID})
	if err != nil {
		return nil, err
	}
	return &StockOutResult{Number: fmt.Sprintf("BK-%s-%03d", today(), n), Value: centsToRp(costC)}, nil
}

// SupplierReturnItem adalah barang yang diretur ke supplier.
type SupplierReturnItem struct {
	ProductID     int64 `json:"product_id"`
	ReceiptItemID int64 `json:"receipt_item_id"`
	UnitID        int64 `json:"unit_id"`
	Qty           int64 `json:"qty"`
}

// SupplierReturnInput adalah retur ke supplier (05 §3.6).
type SupplierReturnInput struct {
	SupplierID    int64                `json:"supplier_id"`
	Reason        string               `json:"reason"`
	Items         []SupplierReturnItem `json:"items"`
	Settlement    string               `json:"settlement"` // money / offset_debt / exchange
	ExchangeItems []SupplierReturnItem `json:"exchange_items"`
	Note          string               `json:"note"`
	UserID        int64                `json:"-"`
}

// SupplierReturnResult adalah hasil retur supplier.
type SupplierReturnResult struct {
	ReturnID    int64        `json:"return_id"`
	Number      string       `json:"number"`
	TotalValue  int64        `json:"total_value"`
	Corrections []Correction `json:"corrections"`
	// Tukar barang: pembagian nilai ke barang pengganti (05 §3.6, P2).
	Shares     []ExchangeShare `json:"shares,omitempty"`
	EqualSplit bool            `json:"equal_split,omitempty"` // semua bobot 0 → dibagi rata
}

// ExchangeShare adalah nilai yang diterima satu baris barang pengganti.
type ExchangeShare struct {
	ProductID int64  `json:"product_id"`
	Name      string `json:"name"`
	Qty       int64  `json:"qty"`
	BaseQty   int64  `json:"base_qty"`
	ValueC    int64  `json:"value_c"`     // sen
	Value     int64  `json:"value"`       // rupiah
	UnitCostC int64  `json:"unit_cost_c"` // per satuan dasar, sen
}

// SplitExchange membagi nilai retur (sen) ke barang pengganti sebanding
// base_qty × harga beli biasa (last_cost_c ?? ref_cost_c), metode sisa
// terbesar agar jumlahnya persis. Bobot 0 semua → dibagi per satuan dasar.
func SplitExchange(valueC int64, base, costC []int64) (shares []int64, equal bool) {
	n := len(base)
	w := make([]int64, n)
	var sum int64
	for i := range base {
		w[i] = base[i] * costC[i]
		sum += w[i]
	}
	if sum == 0 {
		equal = true
		for i := range base {
			w[i] = base[i]
			sum += w[i]
		}
	}
	shares = make([]int64, n)
	if sum == 0 {
		return shares, equal
	}
	type rem struct {
		i int
		r int64
	}
	var rems []rem
	var assigned int64
	for i := range w {
		// valueC × w bisa besar; pakai pembagian bertahap agar tidak meluap.
		q, r := mulDiv(valueC, w[i], sum)
		shares[i] = q
		assigned += q
		rems = append(rems, rem{i, r})
	}
	sort.SliceStable(rems, func(a, b int) bool { return rems[a].r > rems[b].r })
	for k := 0; assigned < valueC && k < len(rems); k++ {
		shares[rems[k].i]++
		assigned++
	}
	return shares, equal
}

// mulDiv menghitung a×b/c (hasil bagi dan sisa) tanpa meluap untuk nilai toko.
func mulDiv(a, b, c int64) (int64, int64) {
	x := new(big.Int).Mul(big.NewInt(a), big.NewInt(b))
	q, r := new(big.Int).QuoRem(x, big.NewInt(c), new(big.Int))
	return q.Int64(), r.Int64()
}

// CreateSupplierReturn menyimpan retur supplier dengan harga beli awal.
func CreateSupplierReturn(ctx context.Context, tx *sql.Tx, in SupplierReturnInput) (*SupplierReturnResult, error) {
	in.Reason = strings.TrimSpace(in.Reason)
	if in.SupplierID == 0 {
		return nil, Bad("Pilih supplier")
	}
	if in.Reason == "" {
		return nil, &Error{Status: 400, Msg: "Alasan retur wajib diisi", Fields: map[string]string{"reason": "Wajib diisi"}}
	}
	if len(in.Items) == 0 {
		return nil, Bad("Pilih barang yang diretur")
	}
	if in.Settlement != "money" && in.Settlement != "offset_debt" && in.Settlement != "exchange" {
		return nil, Bad("Pilih penggantian: uang atau tukar barang")
	}
	type line struct {
		SupplierReturnItem
		base, costC, batch int64
	}
	var lines []line
	needPerProduct := map[int64]int64{}
	var totalC int64
	for i, it := range in.Items {
		if it.Qty <= 0 {
			return nil, Bad("Baris %d: jumlah harus lebih dari 0", i+1)
		}
		if _, err := requireGoods(ctx, tx, it.ProductID, "diretur ke supplier"); err != nil {
			return nil, err
		}
		factor, err := unitOf(ctx, tx, it.ProductID, it.UnitID)
		if err != nil {
			return nil, err
		}
		l := line{SupplierReturnItem: it, base: it.Qty * factor}
		var sup sql.NullInt64
		var batch sql.NullInt64
		err = tx.QueryRowContext(ctx, `SELECT r.supplier_id, ri.batch_id, b.unit_cost_c FROM receipt_items ri JOIN receipts r ON r.id = ri.receipt_id
			JOIN stock_batches b ON b.id = ri.batch_id WHERE ri.id = ? AND ri.product_id = ?`, it.ReceiptItemID, it.ProductID).Scan(&sup, &batch, &l.costC)
		if err != nil {
			return nil, Bad("Baris %d: pilih nota asal barang ini", i+1)
		}
		if sup.Int64 != in.SupplierID {
			return nil, Bad("Baris %d: nota asal bukan dari supplier ini", i+1)
		}
		l.batch = batch.Int64
		needPerProduct[it.ProductID] += l.base
		totalC += l.base * l.costC
		lines = append(lines, l)
	}
	for pid, need := range needPerProduct {
		var stock int64
		var name string
		_ = tx.QueryRowContext(ctx, `SELECT stock_qty, name FROM products WHERE id = ?`, pid).Scan(&stock, &name)
		if need > stock {
			return nil, Conflict("stock", "%s: stok di aplikasi hanya %d", name, stock)
		}
	}
	totalValue := centsToRp(totalC)
	number, err := docNumber(ctx, tx, "sreturn", "", "RS", 3)
	if err != nil {
		return nil, err
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO supplier_returns (number, supplier_id, reason, settlement, total_value, note, user_id, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, number, in.SupplierID, in.Reason, in.Settlement, totalValue, nullStr(in.Note), in.UserID, nowStr())
	if err != nil {
		return nil, err
	}
	rid, _ := res.LastInsertId()
	out := &SupplierReturnResult{ReturnID: rid, Number: number, TotalValue: totalValue, Corrections: []Correction{}}
	for _, l := range lines {
		value := centsToRp(l.base * l.costC)
		movID, actualC, err := StockOut(ctx, tx, StockOutParams{ProductID: l.ProductID, BaseQty: l.base, Type: "supplier_return",
			RefTable: "supplier_returns", RefID: rid, Reason: in.Reason, UserID: in.UserID, PreferBatch: l.batch})
		if err != nil {
			return nil, err
		}
		// Nilai keluar = harga beli awal. Selisih terhadap FIFO dicatat terpisah.
		if _, err := tx.ExecContext(ctx, `UPDATE stock_movements SET value = ? WHERE id = ?`, -value, movID); err != nil {
			return nil, err
		}
		if diff := value - centsToRp(actualC); diff != 0 {
			if _, err := tx.ExecContext(ctx, `INSERT INTO stock_movements (product_id, type, qty_change, value, ref_table, ref_id, reason, user_id, created_at)
				VALUES (?, 'adjust_value', 0, ?, 'supplier_returns', ?, 'Penyesuaian nilai retur supplier', ?, ?)`, l.ProductID, diff, rid, in.UserID, nowStr()); err != nil {
				return nil, err
			}
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO supplier_return_items (return_id, product_id, receipt_item_id, base_qty, unit_cost_c, value) VALUES (?, ?, ?, ?, ?, ?)`,
			rid, l.ProductID, l.ReceiptItemID, l.base, l.costC, value); err != nil {
			return nil, err
		}
	}

	switch in.Settlement {
	case "offset_debt":
		type open struct{ id, rest int64 }
		var opens []open
		var sum int64
		rows, err := tx.QueryContext(ctx, `SELECT r.id, r.total - COALESCE((SELECT SUM(amount) FROM supplier_payments WHERE receipt_id = r.id),0) AS rest
			FROM receipts r WHERE r.supplier_id = ? AND r.payment = 'credit' AND r.status = 'posted'
			ORDER BY CASE WHEN r.due_date IS NULL THEN 1 ELSE 0 END, r.due_date, r.id`, in.SupplierID)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var o open
			if err := rows.Scan(&o.id, &o.rest); err != nil {
				rows.Close()
				return nil, err
			}
			if o.rest > 0 {
				opens = append(opens, o)
				sum += o.rest
			}
		}
		rows.Close()
		if sum < totalValue {
			return nil, Conflict("debt", "Utang ke supplier ini hanya %s; pilih Dibayar tunai.", Rupiah(sum))
		}
		left := totalValue
		for _, o := range opens {
			if left == 0 {
				break
			}
			a := o.rest
			if left < a {
				a = left
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO supplier_payments (receipt_id, amount, method, supplier_return_id, paid_at, note, user_id, created_at)
				VALUES (?, ?, 'return_offset', ?, ?, ?, ?, ?)`, o.id, a, rid, Now().Format("2006-01-02"), "Potong utang retur "+number, in.UserID, nowStr()); err != nil {
				return nil, err
			}
			left -= a
		}
	case "exchange":
		if len(in.ExchangeItems) == 0 {
			return nil, Bad("Isi barang pengganti")
		}
		type ex struct {
			SupplierReturnItem
			base int64
		}
		var exs []ex
		var bases, costs []int64
		for i, it := range in.ExchangeItems {
			if it.Qty <= 0 {
				return nil, Bad("Barang pengganti baris %d: jumlah harus lebih dari 0", i+1)
			}
			if _, err := requireGoods(ctx, tx, it.ProductID, "menjadi barang pengganti retur supplier"); err != nil {
				return nil, err
			}
			factor, err := unitOf(ctx, tx, it.ProductID, it.UnitID)
			if err != nil {
				return nil, err
			}
			var c int64
			if err := tx.QueryRowContext(ctx, `SELECT COALESCE(last_cost_c, ref_cost_c, 0) FROM products WHERE id = ?`, it.ProductID).Scan(&c); err != nil {
				if isNoRows(err) {
					return nil, Bad("Barang pengganti baris %d tidak ditemukan", i+1)
				}
				return nil, err
			}
			exs = append(exs, ex{it, it.Qty * factor})
			bases = append(bases, it.Qty*factor)
			costs = append(costs, c)
		}
		valueC := totalValue * 100
		split, equal := SplitExchange(valueC, bases, costs)
		out.EqualSplit = equal
		rnum, err := docNumber(ctx, tx, "receipt", "", "BD", 3)
		if err != nil {
			return nil, err
		}
		r, err := tx.ExecContext(ctx, `INSERT INTO receipts (number, supplier_id, kind, invoice_date, total, subtotal, inventory_total, payment, note, supplier_return_id, user_id, created_at)
			VALUES (?, ?, 'supplier_exchange', ?, ?, ?, ?, 'none', ?, ?, ?, ?)`, rnum, in.SupplierID, Now().Format("2006-01-02"), totalValue, totalValue, totalValue, "Pengganti retur "+number, rid, in.UserID, nowStr())
		if err != nil {
			return nil, err
		}
		recID, _ := r.LastInsertId()
		for i, e := range exs {
			cost := roundDiv(split[i], e.base)
			factor := e.base / e.Qty
			unitPrice := centsToRp(cost * factor)
			var name string
			_ = tx.QueryRowContext(ctx, `SELECT name FROM products WHERE id = ?`, e.ProductID).Scan(&name)
			out.Shares = append(out.Shares, ExchangeShare{ProductID: e.ProductID, Name: name, Qty: e.Qty, BaseQty: e.base,
				ValueC: split[i], Value: centsToRp(split[i]), UnitCostC: cost})
			ri, err := tx.ExecContext(ctx, `INSERT INTO receipt_items (receipt_id, product_id, unit_id, qty, factor, base_qty, unit_price, total, net_total, vat_applicable)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 0)`, recID, e.ProductID, nullID(e.UnitID), e.Qty, factor, e.base, unitPrice, centsToRp(split[i]), centsToRp(split[i]))
			if err != nil {
				return nil, err
			}
			itemID, _ := ri.LastInsertId()
			batchID, corrected, err := StockIn(ctx, tx, StockInParams{ProductID: e.ProductID, BaseQty: e.base, CostC: cost, Source: "supplier_exchange",
				SourceID: recID, MoveType: "supplier_exchange_in", RefTable: "receipt_items", RefID: itemID, UserID: in.UserID})
			if err != nil {
				return nil, err
			}
			if _, err := tx.ExecContext(ctx, `UPDATE receipt_items SET batch_id = ? WHERE id = ?`, batchID, itemID); err != nil {
				return nil, err
			}
			if corrected > 0 {
				var name string
				_ = tx.QueryRowContext(ctx, `SELECT name FROM products WHERE id = ?`, e.ProductID).Scan(&name)
				out.Corrections = append(out.Corrections, Correction{ProductID: e.ProductID, Name: name, Qty: corrected})
			}
		}
	}
	if err := Audit(ctx, tx, in.UserID, 0, "supplier.return", "supplier_returns", rid, map[string]any{"number": number, "value": totalValue, "settlement": in.Settlement}); err != nil {
		return nil, err
	}
	return out, nil
}
