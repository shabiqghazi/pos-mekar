package report

// Laporan penjualan per transaksi (docs/02-system/12, query: laporan-12b.sql v1.10).

import (
	"database/sql"
	"fmt"
	"strings"

	"posmekar/internal/domain"
)

const trxWhere = `
WHERE s.created_at >= :from AND s.created_at < :to_excl
  AND (:user_id IS NULL OR s.user_id = :user_id)
  AND (:station_id IS NULL OR s.station_id = :station_id)
  AND (:method IS NULL OR s.payment_method = :method)
  AND (:state IS NULL OR :state = CASE WHEN s.status = 'void' THEN 'void'
            WHEN EXISTS (SELECT 1 FROM customer_returns r WHERE r.sale_id = s.id) THEN 'returned'
            WHEN s.payment_method = 'exchange' THEN 'exchange'
            ELSE 'completed' END)
  AND (:q IS NULL OR s.number LIKE '%' || :q || '%'
       OR lower(COALESCE(s.member_name, '')) LIKE '%' || lower(:q) || '%'
       OR COALESCE(m.phone, '') LIKE '%' || :q || '%'
       OR lower(COALESCE(s.debt_customer, '')) LIKE '%' || lower(:q) || '%')`

const trxListSQL = `SELECT s.id, s.number, s.created_at, u.full_name AS cashier, st.name AS station,
       s.member_name, COALESCE(m.phone, '') AS member_phone, s.payment_method, COALESCE(s.debt_customer, '') AS debt_customer,
       COALESCE(cd.status, '') AS debt_status, s.total, s.vat_amount, s.status, s.cash_rounding,
       COALESCE((SELECT SUM(r.total) FROM customer_returns r WHERE r.sale_id = s.id), 0) AS returned,
       s.reprint_count,
       CASE WHEN s.status = 'void' THEN 'void'
            WHEN EXISTS (SELECT 1 FROM customer_returns r WHERE r.sale_id = s.id) THEN 'returned'
            WHEN s.payment_method = 'exchange' THEN 'exchange'
            ELSE 'completed' END AS state
FROM sales s
JOIN users u ON u.id = s.user_id
JOIN stations st ON st.id = s.station_id
LEFT JOIN members m ON m.id = s.member_id
LEFT JOIN customer_debts cd ON cd.sale_id = s.id` + trxWhere

const trxTotalsSQL = `SELECT COUNT(*) AS trx,
       COALESCE(SUM(s.status = 'void'), 0) AS void_count,
       COALESCE(SUM(CASE WHEN s.status = 'completed' THEN s.total END), 0) AS total,
       COALESCE(SUM(CASE WHEN s.status = 'completed' THEN s.vat_amount END), 0) AS vat,
       COALESCE(SUM(CASE WHEN s.status = 'completed' THEN
                (SELECT COALESCE(SUM(r.total), 0) FROM customer_returns r WHERE r.sale_id = s.id) END), 0) AS returned
FROM sales s
LEFT JOIN members m ON m.id = s.member_id` + trxWhere

var trxStateLabel = map[string]string{"completed": "Selesai", "void": "Dibatalkan", "returned": "Ada retur", "exchange": "Tukar barang"}

func (b *builder) trxArgs() []any {
	var uid, sid, method, state any
	if b.opt.UserID != nil {
		uid = *b.opt.UserID
	}
	if b.opt.StationID != nil {
		sid = *b.opt.StationID
	}
	if b.opt.Method != "" {
		method = b.opt.Method
	}
	if b.opt.State != "" {
		state = b.opt.State
	}
	return b.rangeArgs(sql.Named("user_id", uid), sql.Named("station_id", sid), sql.Named("method", method), sql.Named("state", state), sql.Named("q", b.qArg()))
}

func (b *builder) transactions() error {
	list, err := b.maps(trxListSQL, b.trxArgs()...)
	if err != nil {
		return err
	}
	tot, err := b.maps(trxTotalsSQL, b.trxArgs()...)
	if err != nil {
		return err
	}
	rows := make([]map[string]any, 0, len(list))
	vatAny, roundAny := false, false
	for _, r := range list {
		who := str(r["member_name"])
		if who != "" && str(r["member_phone"]) != "" {
			who += " · " + str(r["member_phone"])
		}
		if who == "" && str(r["debt_customer"]) != "" {
			who = str(r["debt_customer"]) + " (utang)"
		}
		if who == "" {
			who = "-"
		}
		r["who"] = who
		pm := domain.MethodLabel(str(r["payment_method"]))
		switch str(r["debt_status"]) {
		case "paid":
			pm += " · lunas"
		case "open":
			pm += " · belum lunas"
		}
		r["pay_label"] = pm
		r["state_label"] = trxStateLabel[str(r["state"])]
		r["paid"] = i64(r["total"]) + i64(r["cash_rounding"]) // tunai: total + pembulatan (SA 13 A.5)
		if i64(r["cash_rounding"]) != 0 {
			roundAny = true
		}
		if i64(r["vat_amount"]) > 0 {
			vatAny = true
		}
		rows = append(rows, r)
	}
	key, desc, numeric := b.order("created_at", []string{"created_at", "number", "total", "cashier"}, "created_at", "number", "cashier")
	if b.opt.Dir == "" && key == "created_at" {
		desc = true
	}
	sortRows(rows, key, desc, numeric, "number")
	t := map[string]any{}
	if len(tot) > 0 {
		t = tot[0]
	}
	total, ret := i64(t["total"]), i64(t["returned"])
	b.rep.Cards = []Card{{Label: "Transaksi", Value: i64(t["trx"]), Kind: Int, Note: fmt.Sprintf("%d dibatalkan", i64(t["void_count"]))},
		{Label: "Total penjualan", Value: total, Kind: Money, Note: "termasuk PPN, tanpa yang dibatalkan"}, {Label: "Retur", Value: ret, Kind: Money}, {Label: "Bersih", Value: total - ret, Kind: Money}}
	cols := []Column{{"number", "No. struk", Text}, {"created_at", "Waktu", Text}, {"cashier", "Kasir", Text}, {"station", "Meja", Text}, {"who", "Member / pengutang", Text},
		{"pay_label", "Cara bayar", Text}, {"total", "Total", Money}}
	if roundAny {
		cols = append(cols, Column{"paid", "Dibayar", Money})
	}
	if vatAny {
		cols = append(cols, Column{"vat_amount", "PPN", Money})
	}
	cols = append(cols, Column{"returned", "Retur", Money}, Column{"state_label", "Status", Text})
	b.rep.Tables = []Table{{Columns: cols, Rows: rows, Total: map[string]any{"number": "Total (semua baris)", "total": total, "vat_amount": i64(t["vat"]), "returned": ret}}}
	b.addTrxFilters()
	b.rep.Notes = []string{"Total termasuk PPN dan tidak menjumlah transaksi yang dibatalkan. Retur ditampilkan di baris transaksi asalnya; di laporan Penjualan retur dihitung pada tanggal retur, sehingga totalnya bisa berbeda."}
	return nil
}

func (b *builder) addTrxFilters() {
	var parts []string
	_ = parts
	if b.opt.UserID != nil {
		var n string
		_ = b.db.QueryRowContext(b.ctx, `SELECT full_name FROM users WHERE id = ?`, *b.opt.UserID).Scan(&n)
		b.rep.Filters["Kasir"] = n
	}
	if b.opt.StationID != nil {
		var n string
		_ = b.db.QueryRowContext(b.ctx, `SELECT name FROM stations WHERE id = ?`, *b.opt.StationID).Scan(&n)
		b.rep.Filters["Meja"] = n
	}
	if b.opt.Method != "" {
		b.rep.Filters["Cara bayar"] = domain.MethodLabel(b.opt.Method)
	}
	if b.opt.State != "" {
		b.rep.Filters["Status"] = trxStateLabel[b.opt.State]
	}
	if b.opt.Q != "" {
		b.rep.Filters["Pencarian"] = strings.TrimSpace(b.opt.Q)
	}
}
