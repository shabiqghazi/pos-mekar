package domain

import (
	"context"
	"database/sql"
	"strings"
)

// ReturnItemInput adalah barang yang dikembalikan pembeli.
type ReturnItemInput struct {
	SaleItemID int64  `json:"sale_item_id"`
	Qty        int64  `json:"qty"`
	Condition  string `json:"condition"` // sellable / damaged
}

// ExchangeInput adalah barang pengganti untuk tukar barang.
type ExchangeInput struct {
	Lines   []CartLine `json:"lines"`
	Payment *struct {
		Method       string `json:"method"`
		CashReceived int64  `json:"cash_received"`
	} `json:"payment"`
}

// ReturnInput adalah permintaan retur pembeli.
type ReturnInput struct {
	SaleID      int64             `json:"sale_id"`
	Reason      string            `json:"reason"`
	Items       []ReturnItemInput `json:"items"`
	Settlement  string            `json:"settlement"` // refund_cash / exchange
	Exchange    *ExchangeInput    `json:"exchange"`
	UserID      int64             `json:"-"`
	StationID   int64             `json:"-"`
	StationCode string            `json:"-"`
}

// ReturnLine adalah hasil perhitungan satu baris retur.
type ReturnLine struct {
	SaleItemID int64  `json:"sale_item_id"`
	Name       string `json:"name"`
	UnitName   string `json:"unit_name"`
	Qty        int64  `json:"qty"`
	BaseQty    int64  `json:"base_qty"`
	Amount     int64  `json:"amount"`     // refund termasuk PPN
	VatAmount  int64  `json:"vat_amount"` // bagian PPN dari Amount
	Condition  string `json:"condition"`
	Kind       string `json:"kind"`
	productID  int64
	track      bool
	itemBase   int64
}

// ReturnPreview adalah ringkasan retur sebelum disimpan.
type ReturnPreview struct {
	SaleNumber     string       `json:"sale_number"`
	Lines          []ReturnLine `json:"lines"`
	ReturnTotal    int64        `json:"return_total"`
	Settlement     string       `json:"settlement"` // refund_cash / exchange / reduce_debt
	DebtOpen       bool         `json:"debt_open"`
	Exchange       *PricedCart  `json:"exchange,omitempty"`
	ExchangeTotal  int64        `json:"exchange_total"`
	CustomerPays   int64        `json:"customer_pays"`
	StoreRefunds   int64        `json:"store_refunds"` // tunai keluar
	DebtReduce     int64        `json:"debt_reduce"`
	RefundRounding int64        `json:"refund_rounding"` // pembulatan ke atas refund tunai (SA 13 A.2)
	PaysRounding   int64        `json:"pays_rounding"`   // pembulatan selisih yang dibayar tunai
	memberID       *int64
	debtID         int64
}

func previewReturn(ctx context.Context, q Q, in ReturnInput) (*ReturnPreview, error) {
	var status, method, number string
	var memberID sql.NullInt64
	if err := q.QueryRowContext(ctx, `SELECT status, payment_method, number, member_id FROM sales WHERE id = ?`, in.SaleID).
		Scan(&status, &method, &number, &memberID); err != nil {
		if isNoRows(err) {
			return nil, NotFound("Transaksi tidak ditemukan")
		}
		return nil, err
	}
	if status != "completed" {
		return nil, Conflict("void", "Transaksi %s sudah dibatalkan", number)
	}
	pv := &ReturnPreview{SaleNumber: number, Settlement: in.Settlement}
	if memberID.Valid {
		v := memberID.Int64
		pv.memberID = &v
	}
	if method == "debt" {
		var dstatus string
		if err := q.QueryRowContext(ctx, `SELECT id, status FROM customer_debts WHERE sale_id = ?`, in.SaleID).Scan(&pv.debtID, &dstatus); err == nil && dstatus == "open" {
			pv.DebtOpen = true
		}
	}
	if len(in.Items) == 0 {
		return nil, Bad("Pilih barang yang dikembalikan")
	}
	seen := map[int64]bool{}
	for _, it := range in.Items {
		if it.Qty <= 0 {
			continue
		}
		if seen[it.SaleItemID] {
			return nil, Bad("Barang yang sama dipilih dua kali")
		}
		seen[it.SaleItemID] = true
		var l ReturnLine
		var qty, returned, net, vat, factor int64
		var productID sql.NullInt64
		var unitName sql.NullString
		err := q.QueryRowContext(ctx, `SELECT si.name, si.unit_name, si.qty, si.returned_qty, si.net, si.factor, si.product_id, COALESCE(p.track_stock, 0),
			si.product_kind, si.base_qty, si.vat_amount
			FROM sale_items si LEFT JOIN products p ON p.id = si.product_id WHERE si.id = ? AND si.sale_id = ?`, it.SaleItemID, in.SaleID).
			Scan(&l.Name, &unitName, &qty, &returned, &net, &factor, &productID, &l.track, &l.Kind, &l.itemBase, &vat)
		if err != nil {
			if isNoRows(err) {
				return nil, Bad("Barang tidak ada di transaksi ini")
			}
			return nil, err
		}
		if l.Kind == KindRecipe {
			it.Condition = "damaged" // racikan yang sudah dibuat tidak bisa dijual lagi (SA 08 §2.3)
		}
		if it.Condition != "sellable" && it.Condition != "damaged" {
			return nil, Bad("Pilih kondisi barang: layak jual atau rusak")
		}
		if it.Qty > qty-returned {
			return nil, Bad("%s: maksimal %d yang bisa dikembalikan", l.Name, qty-returned)
		}
		// Refund termasuk PPN (SA 09 §2.3): bagian dari (net + vat), baris terakhir mengambil sisa.
		var refunded, refundedVat int64
		_ = q.QueryRowContext(ctx, `SELECT COALESCE(SUM(amount),0), COALESCE(SUM(vat_amount),0) FROM customer_return_items WHERE sale_item_id = ?`, it.SaleItemID).Scan(&refunded, &refundedVat)
		paid := net + vat
		if it.Qty == qty-returned {
			l.Amount = paid - refunded
			l.VatAmount = vat - refundedVat
		} else {
			l.Amount = (paid*it.Qty*2 + qty) / (qty * 2) // pembulatan setengah ke atas
			l.VatAmount = (vat*it.Qty*2 + qty) / (qty * 2)
		}
		l.SaleItemID, l.Qty, l.BaseQty, l.Condition, l.UnitName = it.SaleItemID, it.Qty, it.Qty*factor, it.Condition, unitName.String
		l.productID = productID.Int64
		pv.Lines = append(pv.Lines, l)
		pv.ReturnTotal += l.Amount
	}
	if len(pv.Lines) == 0 {
		return nil, Bad("Pilih barang yang dikembalikan")
	}
	switch in.Settlement {
	case "refund_cash", "":
		pv.Settlement = "refund_cash"
		if pv.DebtOpen {
			pv.Settlement = "reduce_debt"
			pv.DebtReduce = pv.ReturnTotal
		} else {
			pv.StoreRefunds = pv.ReturnTotal
		}
	case "exchange":
		if in.Exchange == nil || len(in.Exchange.Lines) == 0 {
			pv.Exchange = &PricedCart{Lines: []PricedLine{}, Bundles: []AppliedBundle{}}
		} else {
			pc, err := PriceCart(ctx, q, in.Exchange.Lines, pv.memberID)
			if err != nil {
				return nil, err
			}
			matchSameProducts(pc, pv.Lines)
			pv.Exchange = pc
			pv.ExchangeTotal = pc.Total
		}
		diff := pv.ExchangeTotal - pv.ReturnTotal
		if diff > 0 {
			pv.CustomerPays = diff
		} else if diff < 0 {
			if pv.DebtOpen {
				pv.DebtReduce = -diff
			} else {
				pv.StoreRefunds = -diff
			}
		}
	default:
		return nil, Bad("Pilih penyelesaian retur")
	}
	unit := CashRoundUnit(ctx, q)
	pv.RefundRounding = RoundUpBy(pv.StoreRefunds, unit)
	pv.PaysRounding = RoundUpBy(pv.CustomerPays, unit)
	return pv, nil
}

// PreviewReturn menghitung retur tanpa menyimpan.
func PreviewReturn(ctx context.Context, q Q, in ReturnInput) (*ReturnPreview, error) {
	return previewReturn(ctx, q, in)
}

// ReturnResult adalah hasil retur tersimpan.
type ReturnResult struct {
	ReturnID       int64          `json:"return_id"`
	Number         string         `json:"number"`
	ExchangeSaleID int64          `json:"exchange_sale_id,omitempty"`
	CashOut        int64          `json:"cash_out"`
	Preview        *ReturnPreview `json:"preview"`
}

// CreateReturn menyimpan retur / tukar barang (05 §5).
func CreateReturn(ctx context.Context, tx *sql.Tx, in ReturnInput) (*ReturnResult, error) {
	in.Reason = strings.TrimSpace(in.Reason)
	if in.Reason == "" {
		return nil, &Error{Status: 400, Msg: "Alasan retur wajib diisi", Fields: map[string]string{"reason": "Wajib diisi"}}
	}
	shift, err := RequireShift(ctx, tx, in.UserID, in.StationID)
	if err != nil {
		return nil, err
	}
	pv, err := previewReturn(ctx, tx, in)
	if err != nil {
		return nil, err
	}
	if pv.Settlement == "exchange" && (pv.Exchange == nil || len(pv.Exchange.Lines) == 0) {
		return nil, Bad("Scan barang pengganti dulu")
	}
	number, err := docNumber(ctx, tx, "return", in.StationCode, "RT", 3)
	if err != nil {
		return nil, err
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO customer_returns (number, sale_id, shift_id, station_id, user_id, reason, settlement, total, cash_out, created_at, cash_rounding)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, number, in.SaleID, shift.ID, in.StationID, in.UserID, in.Reason, pv.Settlement, pv.ReturnTotal, pv.StoreRefunds, nowStr(), pv.RefundRounding)
	if err != nil {
		return nil, err
	}
	retID, _ := res.LastInsertId()

	for _, l := range pv.Lines {
		damage := ""
		if l.Kind == KindRecipe {
			damage = "Retur racikan: " + in.Reason
		} else if l.Condition == "damaged" {
			damage = "Retur pembeli rusak: " + in.Reason
		}
		costC, err := reverseSaleItem(ctx, tx, l.SaleItemID, l.itemBase, l.BaseQty, "customer_return", "customer_returns", retID, in.UserID, damage)
		if err != nil {
			return nil, err
		}
		cogs := centsToRp(costC)
		if _, err := tx.ExecContext(ctx, `INSERT INTO customer_return_items (return_id, sale_item_id, qty, base_qty, amount, condition, cogs, vat_amount)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, retID, l.SaleItemID, l.Qty, l.BaseQty, l.Amount, l.Condition, cogs, l.VatAmount); err != nil {
			return nil, err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE sale_items SET returned_qty = returned_qty + ? WHERE id = ?`, l.Qty, l.SaleItemID); err != nil {
			return nil, err
		}
	}

	out := &ReturnResult{ReturnID: retID, Number: number, Preview: pv, CashOut: pv.StoreRefunds + pv.RefundRounding}
	reduceDebt := func(amount int64) error {
		if amount <= 0 {
			return nil
		}
		_, err := tx.ExecContext(ctx, `UPDATE customer_debts SET amount = amount - ?,
			status = CASE WHEN amount - ? <= 0 THEN 'paid' ELSE status END WHERE id = ?`, amount, amount, pv.debtID)
		return err
	}

	switch pv.Settlement {
	case "reduce_debt":
		err = reduceDebt(pv.DebtReduce)
	case "refund_cash":
		err = cashEntry(ctx, tx, shift.ID, "return_refund", "cash", -(pv.ReturnTotal + pv.RefundRounding), "customer_returns", retID)
	case "exchange":
		pc := pv.Exchange
		h := saleHeader{stationID: in.StationID, shiftID: shift.ID, userID: in.UserID, stationCode: in.StationCode,
			memberID: pv.memberID, method: "exchange", sourceReturnID: retID}
		payMethod := ""
		var received int64
		payDue := pv.CustomerPays // yang diterima di laci untuk selisih (tunai: dibulatkan)
		if pv.CustomerPays > 0 {
			if in.Exchange.Payment == nil {
				return nil, Bad("Pilih cara bayar selisih")
			}
			payMethod = in.Exchange.Payment.Method
			switch payMethod {
			case "cash":
				received = in.Exchange.Payment.CashReceived
				payDue = pv.CustomerPays + pv.PaysRounding
				if received < payDue {
					return nil, Bad("Uang kurang %s", Rupiah(payDue-received))
				}
				h.cashReceived = &received
				h.change = received - payDue
				h.cashRounding = pv.PaysRounding
			case "qris", "transfer":
			default:
				return nil, Bad("Selisih dibayar tunai, QRIS, atau transfer")
			}
		}
		saleID, _, err := insertSale(ctx, tx, h, pc)
		if err != nil {
			return nil, err
		}
		credit := pv.ReturnTotal
		if pc.Total < credit {
			credit = pc.Total
		}
		if credit > 0 {
			if _, err := tx.ExecContext(ctx, `INSERT INTO sale_payments (sale_id, method, amount) VALUES (?, 'exchange_credit', ?)`, saleID, credit); err != nil {
				return nil, err
			}
		}
		if pv.CustomerPays > 0 {
			if _, err := tx.ExecContext(ctx, `INSERT INTO sale_payments (sale_id, method, amount) VALUES (?, ?, ?)`, saleID, payMethod, payDue); err != nil {
				return nil, err
			}
			if err := cashEntry(ctx, tx, shift.ID, "exchange_diff", payMethod, payDue, "sales", saleID); err != nil {
				return nil, err
			}
		}
		if pv.StoreRefunds > 0 {
			if err := cashEntry(ctx, tx, shift.ID, "exchange_diff", "cash", -(pv.StoreRefunds + pv.RefundRounding), "customer_returns", retID); err != nil {
				return nil, err
			}
		}
		if err := reduceDebt(pv.DebtReduce); err != nil {
			return nil, err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE customer_returns SET exchange_sale_id = ? WHERE id = ?`, saleID, retID); err != nil {
			return nil, err
		}
		out.ExchangeSaleID = saleID
	}
	if err != nil {
		return nil, err
	}
	if err := Audit(ctx, tx, in.UserID, in.StationID, "sale.return", "customer_returns", retID, map[string]any{
		"number": number, "sale": pv.SaleNumber, "reason": in.Reason, "total": pv.ReturnTotal, "settlement": pv.Settlement}); err != nil {
		return nil, err
	}
	return out, nil
}

// matchSameProducts: bila barang pengganti persis sama dengan yang dikembalikan (produk dan jumlah dasar sama),
// nilainya disamakan dengan yang dulu dibayar (keputusan klien 6 Des 2026) sehingga selisihnya Rp0.
// Produk berbeda tetap memakai harga berlaku sekarang.
func matchSameProducts(pc *PricedCart, ret []ReturnLine) {
	want := map[int64]int64{}
	amount := map[int64]int64{}
	vat := map[int64]int64{}
	for _, l := range ret {
		want[l.productID] += l.BaseQty
		amount[l.productID] += l.Amount
		vat[l.productID] += l.VatAmount
	}
	got := map[int64]int64{}
	for _, l := range pc.Lines {
		got[l.ProductID] += l.BaseQty
	}
	if len(want) == 0 || len(want) != len(got) {
		return
	}
	for p, q := range want {
		if got[p] != q {
			return
		}
	}
	type target struct{ net, vat int64 }
	targets := make([]target, len(pc.Lines))
	for p := range want {
		var idx []int
		var baseSum int64
		for i, l := range pc.Lines {
			if l.ProductID == p {
				idx = append(idx, i)
				baseSum += l.BaseQty
			}
		}
		restA, restV := amount[p], vat[p]
		for k, i := range idx {
			a, v := restA, restV
			if k < len(idx)-1 {
				a = (amount[p]*pc.Lines[i].BaseQty*2 + baseSum) / (baseSum * 2)
				v = (vat[p]*pc.Lines[i].BaseQty*2 + baseSum) / (baseSum * 2)
				restA -= a
				restV -= v
			}
			targets[i] = target{net: a - v, vat: v}
		}
	}
	for i, l := range pc.Lines {
		if l.Gross-l.MemberDiscount-targets[i].net < 0 {
			return // harga lama lebih tinggi dari harga kini: biarkan hitungan biasa
		}
	}
	var promo, vatSum, net int64
	for i := range pc.Lines {
		l := &pc.Lines[i]
		l.Net = targets[i].net
		l.VatAmount = targets[i].vat
		l.PromoDiscount = l.Gross - l.MemberDiscount - l.Net
		promo += l.PromoDiscount
		vatSum += l.VatAmount
		net += l.Net
	}
	pc.PromoDiscount = promo
	pc.Subtotal = pc.GrossTotal - promo
	pc.VatAmount = vatSum
	pc.Total = net + vatSum
}
