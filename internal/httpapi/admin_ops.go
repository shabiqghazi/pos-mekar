package httpapi

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"posmekar/internal/domain"
	"posmekar/internal/report"
)

func (s *Server) adminOpsRoutes(r chi.Router) {
	r.With(need("shift.view")).Get("/shifts", s.listShifts)
	r.With(need("shift.view")).Get("/shifts/{id}", s.getShift)
	r.With(need("shift.force_close")).Post("/shifts/{id}/force-close", s.forceClose)
	r.With(need("report.view")).Get("/sales", s.adminSales)
	r.With(need("report.view")).Get("/sales/{id}", s.adminSaleDetail)
	r.With(need("pos.reprint")).Get("/sales/{id}/receipt", s.adminSaleReceipt)
	r.With(need("pos.reprint")).Get("/sales/{id}/receipt.pdf", s.adminSaleReceiptPDF)
	r.With(need("audit.view")).Get("/audit/voids-returns", s.voidsReturns)
	r.With(need("debt.view")).Get("/debts", s.adminDebts)
	r.With(need("debt.view")).Get("/debtors/detail", s.debtorDetail)

	r.With(need("supplier.view")).Get("/suppliers/pick", s.pickSuppliers)
	r.With(need("supplier.view")).Get("/suppliers", s.listSuppliers)
	r.With(need("supplier.manage")).Post("/suppliers", s.saveSupplier)
	r.With(need("supplier.manage")).Put("/suppliers/{id}", s.saveSupplier)
	r.With(need("supplier.debt")).Get("/supplier-debts", s.supplierDebts)
	r.With(need("supplier.debt")).Post("/receipts/{id}/payments", s.addSupplierPayment)

	r.With(need("stock.receive")).Get("/receipts", s.listReceipts)
	r.With(need("stock.receive")).Get("/receipts/{id}", s.getReceipt)
	r.With(need("stock.receive")).Post("/receipts", s.createReceipt)
	r.With(need("stock.receive")).Post("/receipts/preview", s.previewReceipt)
	r.With(need("stock.receive")).Post("/receipts/{id}/cancel", s.cancelReceipt)
	r.With(need("stock.out")).Get("/stock/out", s.listStockOut)
	r.With(need("stock.out")).Post("/stock/out", s.stockOut)
	r.With(need("stock.supplier_return")).Get("/supplier-returns", s.listSupplierReturns)
	r.With(need("stock.supplier_return")).Get("/supplier-returns/options", s.supplierReturnOptions)
	r.With(need("stock.supplier_return")).Post("/supplier-returns", s.createSupplierReturn)
	r.With(need("stock.supplier_return")).Post("/supplier-returns/preview", s.previewSupplierReturn)
	r.With(need("product.view")).Get("/stock", s.stockList)
	r.With(need("product.view")).Get("/stock/{id}/movements", s.stockMovements)
}

// ---------- Beranda ----------

func (s *Server) dashboard(w http.ResponseWriter, r *http.Request) {
	sess := sessionOf(r)
	ctx := r.Context()
	out := map[string]any{}
	today := domain.Now().Format("2006-01-02")
	if sess.Can("dashboard.sales") {
		var sales, count, profit, retAmt, retCogs, openShifts int64
		_ = s.DB.QueryRowContext(ctx, `SELECT COALESCE(SUM(total),0), COUNT(*) FROM sales WHERE status = 'completed' AND date(created_at) = ?`, today).Scan(&sales, &count)
		_ = s.DB.QueryRowContext(ctx, `SELECT COALESCE(SUM(si.net - si.cogs),0) FROM sale_items si JOIN sales s ON s.id = si.sale_id
			WHERE s.status = 'completed' AND date(s.created_at) = ?`, today).Scan(&profit)
		_ = s.DB.QueryRowContext(ctx, `SELECT COALESCE(SUM(ri.amount),0), COALESCE(SUM(ri.cogs),0) FROM customer_return_items ri JOIN customer_returns r ON r.id = ri.return_id
			WHERE date(r.created_at) = ?`, today).Scan(&retAmt, &retCogs)
		_ = s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM shifts WHERE status <> 'closed'`).Scan(&openShifts)
		out["sales"] = map[string]any{"net_sales": sales - retAmt, "count": count, "gross_profit": profit - (retAmt - retCogs), "open_shifts": openShifts}
		shifts, _ := queryMaps(ctx, s.DB, `SELECT s.id, s.opened_at, s.opening_cash, st.name AS station, u.full_name AS cashier,
			(SELECT COUNT(*) FROM sales WHERE shift_id = s.id AND status = 'completed') AS sales_count,
			(SELECT COALESCE(SUM(total),0) FROM sales WHERE shift_id = s.id AND status = 'completed') AS sales_total
			FROM shifts s JOIN stations st ON st.id = s.station_id JOIN users u ON u.id = s.user_id WHERE s.status <> 'closed' ORDER BY s.opened_at`)
		out["running_shifts"] = shifts
		recent, _ := queryMaps(ctx, s.DB, report.VoidsReturnsSQL+` ORDER BY at DESC LIMIT 5`, "0000-01-01", "9999-12-31", "0000-01-01", "9999-12-31")
		out["recent_voids_returns"] = recent
		var debtTotal, supDue int64
		_ = s.DB.QueryRowContext(ctx, `SELECT COALESCE(SUM(amount),0) FROM customer_debts WHERE status = 'open'`).Scan(&debtTotal)
		_ = s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM receipts r WHERE r.payment = 'credit' AND r.status = 'posted'
			AND r.total > COALESCE((SELECT SUM(amount) FROM supplier_payments WHERE receipt_id = r.id),0)
			AND r.due_date <= date('now','localtime','+7 days')`).Scan(&supDue)
		out["customer_debt_total"] = debtTotal
		out["supplier_due_soon"] = supDue
	}
	if sess.Can("cash.manage") {
		if rec, err := recurringList(ctx, s.DB, false); err == nil {
			var due int
			for _, it := range rec {
				if it["due"] == true {
					due++
				}
			}
			out["recurring_due"] = due
		}
	}
	if sess.Can("dashboard.stock") {
		var low, neg, needPrice int64
		_ = s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM products WHERE active = 1 AND track_stock = 1 AND min_stock IS NOT NULL AND stock_qty <= min_stock`).Scan(&low)
		_ = s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM products WHERE active = 1 AND stock_qty < 0`).Scan(&neg)
		_ = s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM products p WHERE active = 1 AND price_mode = 'fixed' AND EXISTS (SELECT 1 FROM product_units WHERE product_id = p.id AND active = 1 AND price = 0)`).Scan(&needPrice)
		out["low_stock"] = low
		out["negative_stock"] = neg
		out["needs_price"] = needPrice
		if sess.Can("product.edit") {
			var empty int64
			_ = s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM products p WHERE active = 1 AND kind = 'recipe'
				AND NOT EXISTS (SELECT 1 FROM recipe_items WHERE recipe_id = p.id)`).Scan(&empty)
			out["recipe_empty"] = empty
		}
		out["low_stock_items"], _ = queryMaps(ctx, s.DB, `SELECT id, name, base_unit, stock_qty, min_stock FROM products
			WHERE active = 1 AND track_stock = 1 AND min_stock IS NOT NULL AND stock_qty <= min_stock ORDER BY stock_qty - min_stock LIMIT 10`)
		out["recent_receipts"], _ = queryMaps(ctx, s.DB, `SELECT r.id, r.number, r.created_at, r.total, COALESCE(sp.name,'Stok awal') AS supplier
			FROM receipts r LEFT JOIN suppliers sp ON sp.id = r.supplier_id WHERE r.status = 'posted' ORDER BY r.id DESC LIMIT 5`)
	}
	writeJSON(w, 200, out)
}

// ---------- Shift ----------

func (s *Server) listShifts(w http.ResponseWriter, r *http.Request) {
	from, to := dateRange(r)
	where := []string{"date(s.opened_at) BETWEEN ? AND ?"}
	args := []any{from, to}
	if st := qInt(r, "station", 0); st > 0 {
		where = append(where, "s.station_id = ?")
		args = append(args, st)
	}
	if u := qInt(r, "user", 0); u > 0 {
		where = append(where, "s.user_id = ?")
		args = append(args, u)
	}
	if r.URL.Query().Get("status") == "open" {
		where = []string{"s.status <> 'closed'"}
		args = nil
	}
	if r.URL.Query().Get("status") == "closed" {
		where = append(where, "s.status = 'closed'")
	}
	paged := r.URL.Query().Get("page") != ""
	var total int64
	lim, off := "LIMIT 500", []any{}
	if paged {
		if err := s.DB.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM shifts s WHERE `+strings.Join(where, " AND "), args...).Scan(&total); err != nil {
			fail(w, err)
			return
		}
		l, o := page(r)
		lim, off = "LIMIT ? OFFSET ?", []any{l, o}
	}
	rows, err := queryMaps(r.Context(), s.DB, `SELECT s.id, s.status, s.opened_at, s.closed_at, s.opening_cash, s.counted_cash, s.expected_cash, s.cash_diff,
		st.name AS station, u.full_name AS cashier, cb.full_name AS closed_by_name, s.closed_by <> s.user_id AS forced
		FROM shifts s JOIN stations st ON st.id = s.station_id JOIN users u ON u.id = s.user_id LEFT JOIN users cb ON cb.id = s.closed_by
		WHERE `+strings.Join(where, " AND ")+` ORDER BY s.opened_at DESC, s.id DESC `+lim, append(append([]any{}, args...), off...)...)
	if err != nil {
		fail(w, err)
		return
	}
	for _, row := range rows {
		sum, err := domain.LiveSummary(r.Context(), s.DB, row["id"].(int64))
		if err == nil {
			row["summary"] = sum
		}
	}
	if paged {
		l, o := page(r)
		writeJSON(w, 200, map[string]any{"items": rows, "total": total, "page": o/l + 1, "per_page": l})
		return
	}
	writeJSON(w, 200, rows)
}

func (s *Server) getShift(w http.ResponseWriter, r *http.Request) {
	id := idParam(r, "id")
	sum, err := domain.LiveSummary(r.Context(), s.DB, id)
	if err != nil {
		fail(w, err)
		return
	}
	var status string
	_ = s.DB.QueryRowContext(r.Context(), `SELECT status FROM shifts WHERE id = ?`, id).Scan(&status)
	sales, _ := queryMaps(r.Context(), s.DB, saleListCols+` WHERE s.shift_id = ? ORDER BY s.id DESC`, id)
	writeJSON(w, 200, map[string]any{"status": status, "summary": sum, "sales": sales})
}

func (s *Server) forceClose(w http.ResponseWriter, r *http.Request) {
	var in struct {
		CountedCash *int64 `json:"counted_cash"`
		Note        string `json:"note"`
	}
	if err := readJSON(r, &in); err != nil {
		fail(w, err)
		return
	}
	if in.CountedCash == nil {
		fail(w, fieldErr("counted_cash", "Ketik hasil hitung uang di laci"))
		return
	}
	sess := sessionOf(r)
	id := idParam(r, "id")
	var sum *domain.ShiftSummary
	err := s.inTx(r.Context(), func(tx *sql.Tx) error {
		var err error
		sum, err = domain.CloseShift(r.Context(), tx, id, *in.CountedCash, sess.UserID, true, in.Note)
		return err
	})
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, sum)
}

// ---------- Penjualan, batal & retur ----------

func (s *Server) adminSales(w http.ResponseWriter, r *http.Request) {
	from, to := dateRange(r)
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	where, args := "date(s.created_at) BETWEEN ? AND ?", []any{from, to}
	if q != "" {
		where, args = "s.number LIKE ?", []any{"%" + q + "%"}
	}
	s.listJSON(w, r, `SELECT COUNT(*) FROM sales s WHERE `+where, saleListCols+` WHERE `+where+` ORDER BY s.id DESC`, args...)
}

func (s *Server) adminSaleDetail(w http.ResponseWriter, r *http.Request) {
	d, err := s.saleDetailFull(r, idParam(r, "id"))
	if err != nil {
		fail(w, err)
		return
	}
	rc, _ := domain.SaleReceipt(r.Context(), s.DB, idParam(r, "id"), false)
	d["receipt"] = rc
	writeJSON(w, 200, d)
}

func (s *Server) voidsReturns(w http.ResponseWriter, r *http.Request) {
	from, to := dateRange(r)
	s.pagedAll(w, r, report.VoidsReturnsSQL+` ORDER BY at DESC`, from, to, from, to)
}

// ---------- Utang pembeli ----------

func (s *Server) adminDebts(w http.ResponseWriter, r *http.Request) {
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	status := r.URL.Query().Get("status")
	cond := "d.status = 'open'"
	if status == "all" {
		cond = "d.status IN ('open','paid')"
	}
	args := []any{}
	if q != "" {
		cond += " AND (lower(d.customer_name) LIKE ? OR d.phone LIKE ?)"
		ph := domain.NormalizePhone(q)
		if ph == "" {
			ph = "-"
		}
		args = append(args, "%"+q+"%", "%"+ph+"%")
	}
	items, err := queryMaps(r.Context(), s.DB, `SELECT MIN(d.customer_name) AS name, COALESCE(d.phone,'') AS phone,
		SUM(CASE WHEN d.status = 'open' THEN d.amount ELSE 0 END) AS open_total,
		SUM(CASE WHEN d.status = 'open' THEN 1 ELSE 0 END) AS open_count,
		CAST(julianday('now','localtime') - julianday(MIN(CASE WHEN d.status = 'open' THEN d.created_at END)) AS INTEGER) AS oldest_days,
		lower(trim(d.customer_name)) || '|' || COALESCE(d.phone,'') AS key
		FROM customer_debts d WHERE `+cond+` GROUP BY lower(trim(d.customer_name)), d.phone ORDER BY open_total DESC`, args...)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, items)
}

func (s *Server) debtorDetail(w http.ResponseWriter, r *http.Request) {
	key := r.URL.Query().Get("key")
	i := strings.LastIndex(key, "|")
	if i < 0 {
		fail(w, domain.Bad("Pengutang tidak valid"))
		return
	}
	name, phone := key[:i], key[i+1:]
	debts, err := queryMaps(r.Context(), s.DB, `SELECT d.id, d.customer_name, d.phone, d.amount, d.original, d.status, d.created_at, s.number, s.id AS sale_id,
		p.number AS payment_number, p.created_at AS paid_at, p.method AS paid_method
		FROM customer_debts d JOIN sales s ON s.id = d.sale_id LEFT JOIN debt_payments p ON p.id = d.payment_id
		WHERE lower(trim(d.customer_name)) = ? AND COALESCE(d.phone,'') = ? ORDER BY d.id DESC`, name, phone)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"debts": debts})
}

// ---------- Supplier ----------

func (s *Server) listSuppliers(w http.ResponseWriter, r *http.Request) {
	debtCol := "NULL AS debt_total"
	if sessionOf(r).Can("supplier.debt") {
		debtCol = `(SELECT COALESCE(SUM(r.total - COALESCE((SELECT SUM(amount) FROM supplier_payments WHERE receipt_id = r.id),0)),0)
			FROM receipts r WHERE r.supplier_id = sp.id AND r.payment = 'credit' AND r.status = 'posted') AS debt_total`
	}
	q := "%" + strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q"))) + "%"
	items, err := queryMaps(r.Context(), s.DB, `SELECT sp.id, sp.name, sp.phone, sp.address, sp.note, sp.active, `+debtCol+`
		FROM suppliers sp WHERE lower(sp.name) LIKE ? ORDER BY sp.active DESC, sp.name`, q)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, items)
}

func (s *Server) saveSupplier(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name, Phone, Address, Note string
		Active                     *bool
	}
	if err := readJSON(r, &in); err != nil {
		fail(w, err)
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		fail(w, fieldErr("name", "Nama supplier wajib diisi"))
		return
	}
	active := in.Active == nil || *in.Active
	id := idParam(r, "id")
	var err error
	if id == 0 {
		var res sql.Result
		res, err = s.DB.ExecContext(r.Context(), `INSERT INTO suppliers (name, phone, address, note, active) VALUES (?, ?, ?, ?, ?)`, in.Name, nullS(in.Phone), nullS(in.Address), nullS(in.Note), active)
		if err == nil {
			id, _ = res.LastInsertId()
		}
	} else {
		_, err = s.DB.ExecContext(r.Context(), `UPDATE suppliers SET name = ?, phone = ?, address = ?, note = ?, active = ? WHERE id = ?`, in.Name, nullS(in.Phone), nullS(in.Address), nullS(in.Note), active, id)
	}
	if isUniqueErr(err) {
		fail(w, fieldErr("name", "Supplier dengan nama ini sudah ada"))
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"id": id})
}

func (s *Server) supplierDebts(w http.ResponseWriter, r *http.Request) {
	where, args := "", []any{}
	if sp := qInt(r, "supplier", 0); sp > 0 {
		where = " AND r.supplier_id = ?"
		args = append(args, sp)
	}
	items, err := queryMaps(r.Context(), s.DB, `SELECT * FROM (SELECT r.id, r.number, r.invoice_no, r.invoice_date, r.due_date, r.total, sp.name AS supplier, sp.id AS supplier_id,
		r.total - COALESCE((SELECT SUM(amount) FROM supplier_payments WHERE receipt_id = r.id),0) AS rest,
		CAST(julianday(date('now','localtime')) - julianday(r.due_date) AS INTEGER) AS days_overdue
		FROM receipts r JOIN suppliers sp ON sp.id = r.supplier_id WHERE r.payment = 'credit' AND r.status = 'posted'`+where+`)
		WHERE rest > 0 ORDER BY due_date`, args...)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, items)
}

func (s *Server) addSupplierPayment(w http.ResponseWriter, r *http.Request) {
	var in domain.SupplierPaymentInput
	if err := readJSON(r, &in); err != nil {
		fail(w, err)
		return
	}
	sess := sessionOf(r)
	id := idParam(r, "id")
	err := s.inTx(r.Context(), func(tx *sql.Tx) error {
		if err := domain.AddSupplierPayment(r.Context(), tx, id, in, sess.UserID); err != nil {
			return err
		}
		return domain.Audit(r.Context(), tx, sess.UserID, 0, "supplier.payment", "receipts", id, in)
	})
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// ---------- Barang datang ----------

func (s *Server) listReceipts(w http.ResponseWriter, r *http.Request) {
	from, to := r.URL.Query().Get("from"), r.URL.Query().Get("to")
	if from == "" {
		from = "0000-01-01"
	}
	if to == "" {
		to = "9999-12-31"
	}
	s.listJSON(w, r, `SELECT COUNT(*) FROM receipts r WHERE date(r.created_at) BETWEEN ? AND ?`,
		`SELECT r.id, r.number, r.kind, r.invoice_no, r.invoice_date, r.total, r.payment, r.due_date, r.status, r.created_at,
		COALESCE(sp.name, CASE r.kind WHEN 'opening' THEN 'Stok awal' ELSE '-' END) AS supplier, u.full_name AS user,
		(SELECT COUNT(*) FROM receipt_items WHERE receipt_id = r.id) AS item_count
		FROM receipts r LEFT JOIN suppliers sp ON sp.id = r.supplier_id JOIN users u ON u.id = r.user_id
		WHERE date(r.created_at) BETWEEN ? AND ? ORDER BY r.id DESC`, from, to)
}

func (s *Server) getReceipt(w http.ResponseWriter, r *http.Request) {
	id := idParam(r, "id")
	rc, err := queryMap(r.Context(), s.DB, `SELECT r.*, COALESCE(sp.name,'') AS supplier, u.full_name AS user_name,
		r.total - COALESCE((SELECT SUM(amount) FROM supplier_payments WHERE receipt_id = r.id),0) AS rest
		FROM receipts r LEFT JOIN suppliers sp ON sp.id = r.supplier_id JOIN users u ON u.id = r.user_id WHERE r.id = ?`, id)
	if err != nil {
		fail(w, domain.NotFound("Nota tidak ditemukan"))
		return
	}
	rc["items"], _ = queryMaps(r.Context(), s.DB, `SELECT ri.*, p.name, p.base_unit, u.name AS unit_name, b.qty_remaining FROM receipt_items ri JOIN products p ON p.id = ri.product_id
		LEFT JOIN product_units u ON u.id = ri.unit_id LEFT JOIN stock_batches b ON b.id = ri.batch_id WHERE ri.receipt_id = ? ORDER BY ri.id`, id)
	rc["other_costs"], _ = queryMaps(r.Context(), s.DB, `SELECT line_no, description, amount, billed_to, COALESCE(payee,'') AS payee FROM receipt_costs WHERE receipt_id = ? ORDER BY line_no`, id)
	rc["payments"], _ = queryMaps(r.Context(), s.DB, `SELECT sp.*, u.full_name AS user_name FROM supplier_payments sp JOIN users u ON u.id = sp.user_id WHERE receipt_id = ? ORDER BY sp.id`, id)
	if !sessionOf(r).Can("supplier.debt") {
		delete(rc, "rest")
		rc["payments"] = nil
	}
	writeJSON(w, 200, rc)
}

func (s *Server) createReceipt(w http.ResponseWriter, r *http.Request) {
	var in domain.ReceiptInput
	if err := readJSON(r, &in); err != nil {
		fail(w, err)
		return
	}
	sess := sessionOf(r)
	in.UserID, in.Kind = sess.UserID, "purchase"
	var res *domain.ReceiptResult
	err := s.inTx(r.Context(), func(tx *sql.Tx) error {
		var err error
		res, err = domain.CreateReceipt(r.Context(), tx, in)
		return err
	})
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 201, res)
}

// previewReceipt menghitung ringkasan nota (diskon, PPN, harga beli neto) tanpa menyimpan.
func (s *Server) previewReceipt(w http.ResponseWriter, r *http.Request) {
	var in domain.ReceiptInput
	if err := readJSON(r, &in); err != nil {
		fail(w, err)
		return
	}
	in.Kind = "purchase"
	res, err := domain.PlanReceipt(r.Context(), s.DB, in)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, res)
}

func (s *Server) cancelReceipt(w http.ResponseWriter, r *http.Request) {
	var in struct{ Reason string }
	if err := readJSON(r, &in); err != nil {
		fail(w, err)
		return
	}
	err := s.inTx(r.Context(), func(tx *sql.Tx) error {
		return domain.CancelReceipt(r.Context(), tx, idParam(r, "id"), in.Reason, sessionOf(r).UserID)
	})
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// ---------- Barang keluar, retur supplier, stok ----------

func (s *Server) listStockOut(w http.ResponseWriter, r *http.Request) {
	from, to := r.URL.Query().Get("from"), r.URL.Query().Get("to")
	if from == "" {
		from = "0000-01-01"
	}
	if to == "" {
		to = "9999-12-31"
	}
	s.pagedAll(w, r, `SELECT m.id, m.created_at, p.name, p.base_unit, -m.qty_change AS qty, -m.value AS value, m.reason, m.ref_table, m.ref_id,
		u.full_name AS user FROM stock_movements m JOIN products p ON p.id = m.product_id LEFT JOIN users u ON u.id = m.user_id
		WHERE m.type = 'damage' AND date(m.created_at) BETWEEN ? AND ? ORDER BY m.id DESC`, from, to)
}

func (s *Server) stockOut(w http.ResponseWriter, r *http.Request) {
	var in domain.StockOutInput
	if err := readJSON(r, &in); err != nil {
		fail(w, err)
		return
	}
	in.UserID = sessionOf(r).UserID
	var res *domain.StockOutResult
	err := s.inTx(r.Context(), func(tx *sql.Tx) error {
		var err error
		res, err = domain.RecordStockOut(r.Context(), tx, in)
		return err
	})
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 201, res)
}

func (s *Server) listSupplierReturns(w http.ResponseWriter, r *http.Request) {
	s.pagedAll(w, r, `SELECT sr.id, sr.number, sr.created_at, sp.name AS supplier, sr.reason, sr.settlement, sr.total_value, u.full_name AS user,
		(SELECT group_concat(p.name || ' ×' || i.base_qty, '; ') FROM supplier_return_items i JOIN products p ON p.id = i.product_id WHERE i.return_id = sr.id) AS items
		FROM supplier_returns sr JOIN suppliers sp ON sp.id = sr.supplier_id JOIN users u ON u.id = sr.user_id ORDER BY sr.id DESC`)
}

// supplierReturnOptions: daftar nota asal barang dari supplier (terbaru di atas) dengan sisa batch.
func (s *Server) supplierReturnOptions(w http.ResponseWriter, r *http.Request) {
	items, err := queryMaps(r.Context(), s.DB, `SELECT ri.id AS receipt_item_id, rc.number, rc.invoice_no, rc.invoice_date, rc.created_at, ri.qty, ri.base_qty,
		u.name AS unit_name, ri.unit_price, b.unit_cost_c, b.qty_remaining
		FROM receipt_items ri JOIN receipts rc ON rc.id = ri.receipt_id JOIN stock_batches b ON b.id = ri.batch_id LEFT JOIN product_units u ON u.id = ri.unit_id
		WHERE rc.supplier_id = ? AND ri.product_id = ? AND rc.status = 'posted' ORDER BY rc.id DESC LIMIT 30`, qInt(r, "supplier_id", 0), qInt(r, "product_id", 0))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, items)
}

func (s *Server) createSupplierReturn(w http.ResponseWriter, r *http.Request) {
	var in domain.SupplierReturnInput
	if err := readJSON(r, &in); err != nil {
		fail(w, err)
		return
	}
	in.UserID = sessionOf(r).UserID
	var res *domain.SupplierReturnResult
	err := s.inTx(r.Context(), func(tx *sql.Tx) error {
		var err error
		res, err = domain.CreateSupplierReturn(r.Context(), tx, in)
		return err
	})
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 201, res)
}

// previewSupplierReturn menjalankan retur supplier lalu membatalkannya, agar
// layar bisa menampilkan nilai dan pembagian barang pengganti sebelum disimpan.
func (s *Server) previewSupplierReturn(w http.ResponseWriter, r *http.Request) {
	var in domain.SupplierReturnInput
	if err := readJSON(r, &in); err != nil {
		fail(w, err)
		return
	}
	in.UserID = sessionOf(r).UserID
	if strings.TrimSpace(in.Reason) == "" {
		in.Reason = "pratinjau"
	}
	tx, err := s.DB.BeginTx(r.Context(), nil)
	if err != nil {
		fail(w, err)
		return
	}
	defer tx.Rollback() //nolint:errcheck // pratinjau selalu dibatalkan
	res, err := domain.CreateSupplierReturn(r.Context(), tx, in)
	if err != nil {
		fail(w, err)
		return
	}
	res.ReturnID, res.Number = 0, ""
	writeJSON(w, 200, res)
}

func (s *Server) stockList(w http.ResponseWriter, r *http.Request) {
	cond := "p.active = 1 AND p.track_stock = 1 AND p.kind = 'goods'"
	switch r.URL.Query().Get("filter") {
	case "low":
		cond += " AND p.min_stock IS NOT NULL AND p.stock_qty <= p.min_stock"
	case "negative":
		cond += " AND p.stock_qty < 0"
	case "empty":
		cond += " AND p.stock_qty = 0"
	}
	args := []any{}
	if q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q"))); q != "" {
		cond += " AND (p.search_name LIKE ? OR p.code = ?)"
		args = append(args, "%"+q+"%", q)
	}
	s.listJSON(w, r, `SELECT COUNT(*) FROM products p WHERE `+cond,
		`SELECT p.id, p.code, p.name, c.name AS category, p.base_unit, p.stock_qty, p.min_stock, p.last_cost_c,
		(SELECT name FROM product_units WHERE product_id = p.id AND active = 1 ORDER BY factor DESC LIMIT 1) AS big_unit,
		(SELECT factor FROM product_units WHERE product_id = p.id AND active = 1 ORDER BY factor DESC LIMIT 1) AS big_factor,
		(SELECT COALESCE(SUM(qty_remaining * unit_cost_c),0) FROM stock_batches WHERE product_id = p.id) AS value_c
		FROM products p LEFT JOIN categories c ON c.id = p.category_id WHERE `+cond+` ORDER BY p.search_name`, args...)
}

func (s *Server) stockMovements(w http.ResponseWriter, r *http.Request) {
	items, err := queryMaps(r.Context(), s.DB, `SELECT m.id, m.created_at, m.type, m.qty_change, m.value, m.ref_table, m.ref_id, m.reason, u.full_name AS user
		FROM stock_movements m LEFT JOIN users u ON u.id = m.user_id WHERE m.product_id = ? ORDER BY m.id DESC LIMIT 300`, idParam(r, "id"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, items)
}

var _ = json.Marshal

// pickSuppliers: kotak cari supplier, maks. 10 baris aktif.
func (s *Server) pickSuppliers(w http.ResponseWriter, r *http.Request) {
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	items, err := queryMaps(r.Context(), s.DB, `SELECT id, name, phone FROM suppliers WHERE active = 1 AND lower(name) LIKE ?
		ORDER BY CASE WHEN lower(name) LIKE ? THEN 0 ELSE 1 END, name LIMIT 10`, "%"+q+"%", q+"%")
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, items)
}
