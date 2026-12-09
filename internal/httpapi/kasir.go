package httpapi

import (
	"database/sql"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"posmekar/internal/domain"
)

func (s *Server) kasirRoutes(r chi.Router) {
	r.Use(s.authed("kasir"))
	r.Use(need("pos.use"))
	r.Post("/heartbeat", s.heartbeat)
	r.Get("/station", s.kasirStation)
	r.Get("/shift/current", s.shiftCurrent)
	r.Post("/shift/open", s.shiftOpen)
	r.Post("/shift/close", s.shiftClose)
	r.Post("/shift/count", s.shiftCount)
	r.Post("/shift/resume", s.shiftResume)
	r.Get("/lookup/{code}", s.lookup)
	r.Get("/bundles/{id}", s.kasirBundle)
	r.Get("/products", s.kasirSearch)
	r.Get("/units/{id}", s.kasirUnit)
	r.Post("/cart/price", s.cartPrice)
	r.Post("/sales", s.createSale)
	r.Get("/sales", s.kasirSales)
	r.Get("/sales/{id}", s.kasirSaleDetail)
	r.With(need("pos.reprint")).Get("/sales/{id}/receipt", s.saleReceipt)
	r.With(need("pos.void")).Post("/sales/{id}/void", s.voidSale)
	r.With(need("pos.return")).Post("/returns/preview", s.returnPreview)
	r.With(need("pos.return")).Post("/returns", s.createReturn)
	r.With(need("pos.reprint")).Get("/returns/{id}/receipt", s.returnReceipt)
	r.Get("/members/by-phone/{phone}", s.memberByPhone)
	r.With(need("member.create")).Post("/members", s.kasirCreateMember)
	r.With(need("pos.debt_settle")).Get("/debts", s.kasirDebts)
	r.With(need("pos.debt_settle")).Post("/debts/settle", s.settleDebts)
	r.With(need("pos.reprint")).Get("/debt-payments", s.debtPaymentList)
	r.With(need("pos.reprint")).Get("/debt-payments/{id}/receipt", s.debtPaymentReceipt)
	r.Get("/debtors/suggest", s.debtorSuggest)
	r.With(need("ingredient.open")).Get("/ingredients", s.ingredients)
	r.With(need("ingredient.open")).Post("/ingredient-openings", s.kasirOpenIngredient)
	r.With(need("ingredient.open")).Get("/ingredient-openings", s.kasirOpenings)
	r.With(need("pos.cash")).Get("/cash/categories", s.kasirCashCategories)
	r.With(need("pos.cash")).Get("/cash", s.kasirCashList)
	r.With(need("pos.cash")).Post("/cash", s.kasirCreateCash)
}

func (s *Server) heartbeat(w http.ResponseWriter, r *http.Request) {
	sess := sessionOf(r)
	ip := r.RemoteAddr
	if i := strings.LastIndex(ip, ":"); i > 0 && !strings.Contains(ip[i:], "]") {
		ip = ip[:i]
	}
	if _, err := s.DB.ExecContext(r.Context(), `UPDATE stations SET last_seen = datetime('now','localtime'), last_ip = ? WHERE id = ?`, ip, sess.StationID); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) kasirStation(w http.ResponseWriter, r *http.Request) {
	sess := sessionOf(r)
	st, err := queryMap(r.Context(), s.DB, `SELECT code, name, printer_name, paper_mm FROM stations WHERE id = ?`, sess.StationID)
	if err != nil {
		fail(w, err)
		return
	}
	store, err := domain.StoreInfo(r.Context(), s.DB)
	if err != nil {
		fail(w, err)
		return
	}
	set, _ := loadSettings(r.Context(), s.DB)
	st["store"] = store
	st["sound"] = set["kasir_sound"] != "0"
	st["cash_round_unit"] = domain.CashRoundUnit(r.Context(), s.DB)
	writeJSON(w, 200, st)
}

func (s *Server) shiftCurrent(w http.ResponseWriter, r *http.Request) {
	sess := sessionOf(r)
	sh, err := domain.OpenShiftOf(r.Context(), s.DB, sess.UserID)
	if err != nil {
		fail(w, err)
		return
	}
	if sh != nil && sh.StationID != sess.StationID {
		writeJSON(w, 200, map[string]any{"shift": nil, "elsewhere": sh.StationName})
		return
	}
	out := map[string]any{"shift": sh}
	if sh != nil && sh.Status == "closing" {
		err := s.inTx(r.Context(), func(tx *sql.Tx) error {
			sum, err := domain.ClosingSummary(r.Context(), tx, sh.ID)
			out["summary"] = sum
			return err
		})
		if err != nil {
			fail(w, err)
			return
		}
	}
	writeJSON(w, 200, out)
}

func (s *Server) shiftOpen(w http.ResponseWriter, r *http.Request) {
	var in struct {
		OpeningCash int64 `json:"opening_cash"`
	}
	if err := readJSON(r, &in); err != nil {
		fail(w, err)
		return
	}
	sess := sessionOf(r)
	var sh *domain.Shift
	err := s.inTx(r.Context(), func(tx *sql.Tx) error {
		var err error
		sh, err = domain.OpenShift(r.Context(), tx, sess.UserID, sess.StationID, in.OpeningCash)
		return err
	})
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"shift": sh})
}

func countedInput(w http.ResponseWriter, r *http.Request) (int64, bool) {
	var in struct {
		CountedCash *int64 `json:"counted_cash"`
	}
	if err := readJSON(r, &in); err != nil {
		fail(w, err)
		return 0, false
	}
	if in.CountedCash == nil {
		fail(w, &domain.Error{Status: 400, Msg: "Ketik hasil hitung uang di laci", Fields: map[string]string{"counted_cash": "Wajib diisi"}})
		return 0, false
	}
	return *in.CountedCash, true
}

// myShift mengembalikan shift (open/closing) pengguna di meja ini.
func myShift(r *http.Request, tx *sql.Tx) (*domain.Shift, error) {
	sess := sessionOf(r)
	sh, err := domain.OpenShiftOf(r.Context(), tx, sess.UserID)
	if err != nil {
		return nil, err
	}
	if sh == nil || sh.StationID != sess.StationID {
		return nil, domain.Conflict("no_shift", "Tidak ada shift terbuka di meja ini")
	}
	return sh, nil
}

// shiftCount: hitungan pertama (hitung buta) → shift 'closing' + rekap.
func (s *Server) shiftCount(w http.ResponseWriter, r *http.Request) {
	counted, ok := countedInput(w, r)
	if !ok {
		return
	}
	sess := sessionOf(r)
	var sum *domain.ShiftSummary
	err := s.inTx(r.Context(), func(tx *sql.Tx) error {
		sh, err := myShift(r, tx)
		if err != nil {
			return err
		}
		if sh.Status == "closing" || sh.Counted {
			// Sudah pernah dihitung: tampilkan rekap dengan hitungan pertama.
			if sh.Status == "open" {
				if _, err := tx.ExecContext(r.Context(), `UPDATE shifts SET status = 'closing' WHERE id = ?`, sh.ID); err != nil {
					return err
				}
			}
			sum, err = domain.ClosingSummary(r.Context(), tx, sh.ID)
			if err == nil {
				sum.CountedCash = counted
				sum.CashDiff = counted - sum.ExpectedCash
			}
			return err
		}
		sum, err = domain.CountShift(r.Context(), tx, sh.ID, counted, sess.UserID, sess.StationID)
		return err
	})
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, sum)
}

func (s *Server) shiftResume(w http.ResponseWriter, r *http.Request) {
	sess := sessionOf(r)
	err := s.inTx(r.Context(), func(tx *sql.Tx) error {
		sh, err := myShift(r, tx)
		if err != nil {
			return err
		}
		return domain.ResumeShift(r.Context(), tx, sh.ID, sess.UserID, sess.StationID)
	})
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) shiftClose(w http.ResponseWriter, r *http.Request) {
	counted, ok := countedInput(w, r)
	if !ok {
		return
	}
	sess := sessionOf(r)
	var sum *domain.ShiftSummary
	err := s.inTx(r.Context(), func(tx *sql.Tx) error {
		sh, err := myShift(r, tx)
		if err != nil {
			return err
		}
		sum, err = domain.CloseShift(r.Context(), tx, sh.ID, counted, sess.UserID, false, "")
		return err
	})
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, sum)
}

// unitJSON adalah satuan untuk kasir (termasuk satuan lain barang yang sama untuk F4).
func (s *Server) unitJSON(r *http.Request, unitID int64) (map[string]any, error) {
	u, err := queryMap(r.Context(), s.DB, `SELECT u.id AS unit_id, p.id AS product_id, p.name, u.name AS unit_name, u.factor, u.is_base,
		u.price, u.member_price, p.price_mode = 'open' AS open, p.kind, (u.active = 1 AND p.active = 1) AS active
		FROM product_units u JOIN products p ON p.id = u.product_id WHERE u.id = ?`, unitID)
	if err != nil {
		return nil, err
	}
	units, err := queryMaps(r.Context(), s.DB, `SELECT id AS unit_id, name AS unit_name, factor, is_base, price FROM product_units
		WHERE product_id = ? AND active = 1 ORDER BY factor`, u["product_id"])
	if err != nil {
		return nil, err
	}
	u["units"] = units
	return u, nil
}

func (s *Server) bundleJSON(r *http.Request, bundleID int64) (map[string]any, error) {
	b, err := queryMap(r.Context(), s.DB, `SELECT id, name, price, active FROM bundles WHERE id = ?`, bundleID)
	if err != nil {
		return nil, err
	}
	items, err := queryMaps(r.Context(), s.DB, `SELECT bi.unit_id, bi.qty, p.name, u.name AS unit_name, u.factor, u.price,
		CAST(ROUND(COALESCE(p.last_cost_c, p.ref_cost_c, 0) * u.factor / 100.0) AS INTEGER) AS unit_cost FROM bundle_items bi
		JOIN product_units u ON u.id = bi.unit_id JOIN products p ON p.id = u.product_id WHERE bi.bundle_id = ?`, bundleID)
	if err != nil {
		return nil, err
	}
	b["items"] = items
	return b, nil
}

// lookupCode mencari barcode (tabel barcodes) atau kode barang.
func (s *Server) lookupCode(r *http.Request, code string) (map[string]any, error) {
	var unitID, bundleID sql.NullInt64
	err := s.DB.QueryRowContext(r.Context(), `SELECT unit_id, bundle_id FROM barcodes WHERE code = ?`, code).Scan(&unitID, &bundleID)
	if err == sql.ErrNoRows {
		// Kode barang internal → satuan dasar.
		err = s.DB.QueryRowContext(r.Context(), `SELECT u.id FROM products p JOIN product_units u ON u.product_id = p.id AND u.is_base = 1
			WHERE p.code = ?`, code).Scan(&unitID)
	}
	if err == sql.ErrNoRows {
		return nil, domain.NotFound("Barang tidak ditemukan: %s", code)
	}
	if err != nil {
		return nil, err
	}
	if bundleID.Valid {
		b, err := s.bundleJSON(r, bundleID.Int64)
		if err != nil {
			return nil, err
		}
		return map[string]any{"type": "bundle", "bundle": b}, nil
	}
	u, err := s.unitJSON(r, unitID.Int64)
	if err != nil {
		return nil, err
	}
	return map[string]any{"type": "unit", "unit": u}, nil
}

func (s *Server) lookup(w http.ResponseWriter, r *http.Request) {
	out, err := s.lookupCode(r, strings.TrimSpace(chi.URLParam(r, "code")))
	if err != nil {
		fail(w, err)
		return
	}
	if out["type"] == "unit" && out["unit"].(map[string]any)["active"] != int64(1) {
		fail(w, domain.NotFound("Barang ini sudah tidak dijual"))
		return
	}
	writeJSON(w, 200, out)
}

func (s *Server) kasirUnit(w http.ResponseWriter, r *http.Request) {
	u, err := s.unitJSON(r, idParam(r, "id"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, u)
}

func (s *Server) kasirSearch(w http.ResponseWriter, r *http.Request) {
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	if len([]rune(q)) < 2 {
		writeJSON(w, 200, []any{})
		return
	}
	like := "%" + q + "%"
	items, err := queryMaps(r.Context(), s.DB, `SELECT * FROM (
		SELECT 'unit' AS type, u.id AS unit_id, NULL AS bundle_id, p.name, u.name AS unit_name, u.factor, u.is_base, u.price,
		       p.price_mode = 'open' AS open, p.kind, p.search_name AS sort
		FROM products p JOIN product_units u ON u.product_id = p.id
		WHERE p.active = 1 AND u.active = 1 AND (p.search_name LIKE ? OR p.code = ? OR u.id IN (SELECT unit_id FROM barcodes WHERE code = ?))
		UNION ALL
		SELECT 'bundle', NULL, b.id, b.name, 'paket', 1, 1, b.price, 0, 'bundle', lower(b.name)
		FROM bundles b WHERE b.active = 1 AND (lower(b.name) LIKE ? OR b.id IN (SELECT bundle_id FROM barcodes WHERE code = ?))
	) ORDER BY sort, factor LIMIT 8`, like, q, q, like, q)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, items)
}

type cartReq struct {
	MemberID *int64            `json:"member_id"`
	Lines    []domain.CartLine `json:"lines"`
}

func (s *Server) cartPrice(w http.ResponseWriter, r *http.Request) {
	var in cartReq
	if err := readJSON(r, &in); err != nil {
		fail(w, err)
		return
	}
	pc, err := domain.PriceCart(r.Context(), s.DB, in.Lines, in.MemberID)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, pc)
}

func (s *Server) createSale(w http.ResponseWriter, r *http.Request) {
	var in domain.SaleInput
	if err := readJSON(r, &in); err != nil {
		fail(w, err)
		return
	}
	sess := sessionOf(r)
	in.UserID, in.StationID, in.StationCode = sess.UserID, sess.StationID, sess.StationCode
	var res *domain.SaleResult
	err := s.inTx(r.Context(), func(tx *sql.Tx) error {
		var err error
		res, err = domain.CreateSale(r.Context(), tx, in)
		return err
	})
	if err != nil {
		fail(w, err)
		return
	}
	rc, err := domain.SaleReceipt(r.Context(), s.DB, res.SaleID, false)
	if err != nil {
		fail(w, err)
		return
	}
	sale, _ := queryMap(r.Context(), s.DB, `SELECT id, number, total, payment_method, cash_received, change_amount, debt_customer FROM sales WHERE id = ?`, res.SaleID)
	status := 201
	if res.Existing {
		status = 200
	}
	writeJSON(w, status, map[string]any{"sale": sale, "receipt": rc, "price_changed": res.PriceChanged, "existing": res.Existing})
}

const saleListCols = `SELECT s.id, s.number, s.created_at, s.total, s.payment_method, s.status, s.debt_customer, s.member_name,
	st.code AS station, u.full_name AS cashier,
	(SELECT COUNT(*) FROM customer_returns WHERE sale_id = s.id) AS return_count,
	(SELECT status FROM customer_debts WHERE sale_id = s.id) AS debt_status
	FROM sales s JOIN stations st ON st.id = s.station_id JOIN users u ON u.id = s.user_id`

func (s *Server) kasirSales(w http.ResponseWriter, r *http.Request) {
	sess := sessionOf(r)
	switch r.URL.Query().Get("scope") {
	case "mine":
		s.kasirSalesPaged(w, r, true)
		return
	case "all":
		// Riwayat kasir (docs/02-system/12 §5): semua kasir; filter ?cashier=mine = hanya pengguna sesi.
		s.kasirSalesPaged(w, r, r.URL.Query().Get("cashier") == "mine")
		return
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	var items []map[string]any
	var err error
	if q != "" {
		items, err = queryMaps(r.Context(), s.DB, saleListCols+` WHERE s.number LIKE ? ORDER BY s.id DESC LIMIT 30`, "%"+q+"%")
	} else {
		sh, _ := domain.OpenShiftOf(r.Context(), s.DB, sess.UserID)
		if sh == nil {
			writeJSON(w, 200, []any{})
			return
		}
		items, err = queryMaps(r.Context(), s.DB, saleListCols+` WHERE s.shift_id = ? ORDER BY s.id DESC LIMIT 200`, sh.ID)
	}
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, items)
}

// saleDetail mengembalikan transaksi + baris (dengan sisa yang bisa diretur).
func (s *Server) saleDetail(r *http.Request, id int64) (map[string]any, error) {
	sale, err := queryMap(r.Context(), s.DB, saleListCols+` WHERE s.id = ?`, id)
	if err != nil {
		return nil, domain.NotFound("Transaksi tidak ditemukan")
	}
	more, _ := queryMap(r.Context(), s.DB, `SELECT gross_total, promo_discount, member_discount, cash_received, change_amount, void_reason, voided_at, source_return_id, member_id, vat_amount, vat_rate_bp FROM sales WHERE id = ?`, id)
	for k, v := range more {
		sale[k] = v
	}
	items, err := queryMaps(r.Context(), s.DB, `SELECT id, line_no, name, unit_name, factor, qty, unit_price, gross, promo_discount, member_discount, net,
		returned_qty, qty - returned_qty AS returnable, open_price, price_per, product_kind, cogs, pricing_note, vat_amount, vat_rate_bp FROM sale_items WHERE sale_id = ? ORDER BY line_no`, id)
	if err != nil {
		return nil, err
	}
	sale["items"] = items
	// Uang kembali bila dibatalkan (SA 13 A.2/A.7): tunai = persis yang dibayar; utang lunas dihitung dari pelunasannya.
	if st, _ := sale["status"].(string); st == "completed" {
		var cr int64
		var method string
		var total int64
		_ = s.DB.QueryRowContext(r.Context(), `SELECT cash_rounding, payment_method, total FROM sales WHERE id = ?`, id).Scan(&cr, &method, &total)
		sale["cash_rounding"] = cr
		refund := total
		if method == "cash" {
			refund = total + cr
			if d := domain.SaleDonation(r.Context(), s.DB, "sales", id); d > 0 {
				sale["donation"] = d
				refund += d
			}
		} else if method == "debt" {
			var amount int64
			var dstatus string
			var payID sql.NullInt64
			if s.DB.QueryRowContext(r.Context(), `SELECT amount, status, payment_id FROM customer_debts WHERE sale_id = ?`, id).Scan(&amount, &dstatus, &payID) == nil && dstatus == "paid" {
				if rf, _, pm, err := domain.PaidDebtRefund(r.Context(), s.DB, id, amount, payID); err == nil {
					refund = rf
					sale["void_refund_method"] = pm
					if pm == "cash" && payID.Valid {
						var remaining int64
						_ = s.DB.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM customer_debts d JOIN sales x ON x.id = d.sale_id WHERE d.payment_id = ? AND x.status = 'completed' AND x.id <> ?`, payID.Int64, id).Scan(&remaining)
						if remaining == 0 {
							refund += domain.SaleDonation(r.Context(), s.DB, "debt_payments", payID.Int64)
						}
					}
				}
			}
		}
		sale["void_refund"] = refund
	}
	pays, _ := queryMaps(r.Context(), s.DB, `SELECT method, amount FROM sale_payments WHERE sale_id = ?`, id)
	sale["payments"] = pays
	rets, _ := queryMaps(r.Context(), s.DB, `SELECT id, number, created_at, total, settlement, reason FROM customer_returns WHERE sale_id = ?`, id)
	sale["returns"] = rets
	debt, err := queryMap(r.Context(), s.DB, `SELECT id, customer_name, phone, amount, original, status FROM customer_debts WHERE sale_id = ?`, id)
	if err == nil {
		sale["debt"] = debt
	}
	return sale, nil
}

func (s *Server) kasirSaleDetail(w http.ResponseWriter, r *http.Request) {
	id := idParam(r, "id")
	mine := r.URL.Query().Get("scope") == "mine"
	if mine && !s.ownSale(r, id) {
		fail(w, domain.NotFound("Transaksi tidak ditemukan"))
		return
	}
	var d map[string]any
	var err error
	if mine {
		d, err = s.saleDetailFull(r, id)
	} else {
		d, err = s.saleDetail(r, id)
	}
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, d)
}

// ownSale: transaksi dibuat oleh pengguna sesi ini.
func (s *Server) ownSale(r *http.Request, id int64) bool {
	var uid int64
	if s.DB.QueryRowContext(r.Context(), `SELECT user_id FROM sales WHERE id = ?`, id).Scan(&uid) != nil {
		return false
	}
	return uid == sessionOf(r).UserID
}

// dateWhere: klausa periode untuk kolom col (YYYY-MM-DD). ?all_dates=1 (dipakai saat
// kasir mencari nomor/nama) melewati periode.
func dateWhere(r *http.Request, col string) (string, []any) {
	if r.URL.Query().Get("all_dates") == "1" {
		return "", nil
	}
	from, to := dateRange(r)
	return "date(" + col + ") BETWEEN ? AND ?", []any{from, to}
}

// kasirSalesPaged: riwayat transaksi, periode bebas, 50 baris per halaman.
// onlyMine: hanya milik pengguna sesi (user_id dari browser selalu diabaikan).
// Cetak ulang struk boleh untuk transaksi kasir mana pun; ini hanya daftar.
func (s *Server) kasirSalesPaged(w http.ResponseWriter, r *http.Request, onlyMine bool) {
	sess := sessionOf(r)
	q := r.URL.Query()
	where, args := []string{"1=1"}, []any{}
	if onlyMine {
		where = append(where, "s.user_id = ?")
		args = append(args, sess.UserID)
	}
	if c, a := dateWhere(r, "s.created_at"); c != "" {
		where = append(where, c)
		args = append(args, a...)
	}
	if m := q.Get("method"); m != "" {
		where = append(where, "s.payment_method = ?")
		args = append(args, m)
	}
	if st := q.Get("state"); st != "" {
		where = append(where, `? = CASE WHEN s.status = 'void' THEN 'void' WHEN EXISTS (SELECT 1 FROM customer_returns r WHERE r.sale_id = s.id) THEN 'returned'
			WHEN s.payment_method = 'exchange' THEN 'exchange' ELSE 'completed' END`)
		args = append(args, st)
	}
	if t := strings.TrimSpace(q.Get("q")); t != "" {
		where = append(where, `(s.number LIKE ? OR lower(COALESCE(s.member_name,'')) LIKE ? OR lower(COALESCE(s.debt_customer,'')) LIKE ?)`)
		args = append(args, "%"+t+"%", "%"+strings.ToLower(t)+"%", "%"+strings.ToLower(t)+"%")
	}
	s.listPaged(w, r, saleListCols+` WHERE `+strings.Join(where, " AND ")+` ORDER BY s.created_at DESC, s.id DESC`, args...)
}

func (s *Server) saleReceipt(w http.ResponseWriter, r *http.Request) {
	id := idParam(r, "id")
	if r.URL.Query().Get("scope") == "mine" && !s.ownSale(r, id) {
		fail(w, domain.NotFound("Transaksi tidak ditemukan"))
		return
	}
	reprint := r.URL.Query().Get("reprint") == "1"
	sess := sessionOf(r)
	if reprint {
		if _, err := s.DB.ExecContext(r.Context(), `UPDATE sales SET reprint_count = reprint_count + 1 WHERE id = ?`, id); err != nil {
			fail(w, err)
			return
		}
		_ = domain.Audit(r.Context(), s.DB, sess.UserID, sess.StationID, "sale.reprint", "sales", id, nil)
	}
	rc, err := domain.SaleReceipt(r.Context(), s.DB, id, reprint)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, rc)
}

func (s *Server) voidSale(w http.ResponseWriter, r *http.Request) {
	var in struct{ Reason string }
	if err := readJSON(r, &in); err != nil {
		fail(w, err)
		return
	}
	sess := sessionOf(r)
	id := idParam(r, "id")
	var res *domain.VoidResult
	err := s.inTx(r.Context(), func(tx *sql.Tx) error {
		var err error
		res, err = domain.VoidSale(r.Context(), tx, id, in.Reason, sess.UserID, sess.StationID)
		return err
	})
	if err != nil {
		fail(w, err)
		return
	}
	rc, _ := domain.VoidReceipt(r.Context(), s.DB, id, res.CashOut)
	writeJSON(w, 200, map[string]any{"result": res, "cash_out": res.CashOut, "receipt": rc})
}

func (s *Server) returnInput(r *http.Request) (domain.ReturnInput, error) {
	var in domain.ReturnInput
	if err := readJSON(r, &in); err != nil {
		return in, err
	}
	sess := sessionOf(r)
	in.UserID, in.StationID, in.StationCode = sess.UserID, sess.StationID, sess.StationCode
	return in, nil
}

func (s *Server) returnPreview(w http.ResponseWriter, r *http.Request) {
	in, err := s.returnInput(r)
	if err != nil {
		fail(w, err)
		return
	}
	pv, err := domain.PreviewReturn(r.Context(), s.DB, in)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, pv)
}

func (s *Server) createReturn(w http.ResponseWriter, r *http.Request) {
	in, err := s.returnInput(r)
	if err != nil {
		fail(w, err)
		return
	}
	var res *domain.ReturnResult
	err = s.inTx(r.Context(), func(tx *sql.Tx) error {
		var err error
		res, err = domain.CreateReturn(r.Context(), tx, in)
		return err
	})
	if err != nil {
		fail(w, err)
		return
	}
	rc, _ := domain.ReturnReceipt(r.Context(), s.DB, res.ReturnID)
	writeJSON(w, 201, map[string]any{"return": res, "cash_out": res.CashOut, "receipt": rc})
}

func (s *Server) returnReceipt(w http.ResponseWriter, r *http.Request) {
	rc, err := domain.ReturnReceipt(r.Context(), s.DB, idParam(r, "id"))
	if err != nil {
		fail(w, err)
		return
	}
	if r.URL.Query().Get("reprint") == "1" {
		rc.Marks = append([]string{"CETAK ULANG"}, rc.Marks...)
	}
	writeJSON(w, 200, rc)
}

func (s *Server) memberByPhone(w http.ResponseWriter, r *http.Request) {
	phone := domain.NormalizePhone(chi.URLParam(r, "phone"))
	m, err := queryMap(r.Context(), s.DB, `SELECT id, name, phone FROM members WHERE phone = ? AND active = 1`, phone)
	if err != nil {
		fail(w, domain.NotFound("Nomor %s belum terdaftar.", phone))
		return
	}
	writeJSON(w, 200, m)
}

type memberReq struct {
	Name   string `json:"name"`
	Phone  string `json:"phone"`
	Active *bool  `json:"active"`
}

func (s *Server) insertMember(r *http.Request, in memberReq) (map[string]any, error) {
	in.Name = strings.TrimSpace(in.Name)
	phone := domain.NormalizePhone(in.Phone)
	if in.Name == "" {
		return nil, &domain.Error{Status: 400, Msg: "Nama member wajib diisi", Fields: map[string]string{"name": "Wajib diisi"}}
	}
	if len(phone) < 8 {
		return nil, &domain.Error{Status: 400, Msg: "Nomor HP tidak valid", Fields: map[string]string{"phone": "Nomor HP tidak valid"}}
	}
	sess := sessionOf(r)
	res, err := s.DB.ExecContext(r.Context(), `INSERT INTO members (name, phone, created_by, created_at) VALUES (?, ?, ?, ?)`, in.Name, phone, sess.UserID, domain.Now().Format(domain.TimeFormat))
	if isUniqueErr(err) {
		var other string
		_ = s.DB.QueryRowContext(r.Context(), `SELECT name FROM members WHERE phone = ?`, phone).Scan(&other)
		return nil, &domain.Error{Status: 409, Code: "phone_used", Msg: "Nomor " + phone + " sudah dipakai member " + other, Fields: map[string]string{"phone": "Sudah dipakai " + other}}
	}
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	_ = domain.Audit(r.Context(), s.DB, sess.UserID, sess.StationID, "member.create", "members", id, map[string]any{"name": in.Name, "phone": phone})
	return map[string]any{"id": id, "name": in.Name, "phone": phone}, nil
}

func (s *Server) kasirCreateMember(w http.ResponseWriter, r *http.Request) {
	var in memberReq
	if err := readJSON(r, &in); err != nil {
		fail(w, err)
		return
	}
	m, err := s.insertMember(r, in)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 201, m)
}

func (s *Server) kasirDebts(w http.ResponseWriter, r *http.Request) {
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	if q == "" {
		writeJSON(w, 200, []any{})
		return
	}
	phone := domain.NormalizePhone(q)
	if phone == "" {
		phone = "-"
	}
	items, err := queryMaps(r.Context(), s.DB, `SELECT d.id, d.customer_name, COALESCE(d.phone,'') AS phone, d.amount, d.original, d.created_at,
		s.number, s.id AS sale_id FROM customer_debts d JOIN sales s ON s.id = d.sale_id
		WHERE d.status = 'open' AND (lower(d.customer_name) LIKE ? OR d.phone LIKE ?) ORDER BY lower(trim(d.customer_name)), d.phone, d.id`,
		"%"+q+"%", "%"+phone+"%")
	if err != nil {
		fail(w, err)
		return
	}
	// Kelompokkan per pengutang.
	type group struct {
		Key   string           `json:"key"`
		Name  string           `json:"name"`
		Phone string           `json:"phone"`
		Total int64            `json:"total"`
		Debts []map[string]any `json:"debts"`
	}
	var groups []*group
	idx := map[string]*group{}
	for _, it := range items {
		name, ph := it["customer_name"].(string), it["phone"].(string)
		k := domain.DebtorKey(name, ph)
		g := idx[k]
		if g == nil {
			g = &group{Key: k, Name: name, Phone: ph}
			idx[k] = g
			groups = append(groups, g)
		}
		g.Total += it["amount"].(int64)
		g.Debts = append(g.Debts, it)
	}
	if groups == nil {
		groups = []*group{}
	}
	writeJSON(w, 200, groups)
}

func (s *Server) settleDebts(w http.ResponseWriter, r *http.Request) {
	var in domain.DebtSettleInput
	if err := readJSON(r, &in); err != nil {
		fail(w, err)
		return
	}
	sess := sessionOf(r)
	in.UserID, in.StationID, in.StationCode = sess.UserID, sess.StationID, sess.StationCode
	var res *domain.DebtSettleResult
	err := s.inTx(r.Context(), func(tx *sql.Tx) error {
		var err error
		res, err = domain.SettleDebts(r.Context(), tx, in)
		return err
	})
	if err != nil {
		fail(w, err)
		return
	}
	rc, _ := domain.DebtPaymentReceipt(r.Context(), s.DB, res.PaymentID)
	writeJSON(w, 201, map[string]any{"payment": res, "receipt": rc})
}

// debtPaymentList: riwayat pelunasan untuk cetak ulang, dipaginasi 50 baris/halaman.
// Tidak terikat shift: pelunasan lama dan dari kasir lain tetap bisa dicetak ulang.
// Filter: from/to (default hari ini), all_dates=1, cashier=mine, method, q (nomor/nama).
func (s *Server) debtPaymentList(w http.ResponseWriter, r *http.Request) {
	sess := sessionOf(r)
	qs := r.URL.Query()
	where, args := []string{"1=1"}, []any{}
	if c, a := dateWhere(r, "p.created_at"); c != "" {
		where = append(where, c)
		args = append(args, a...)
	}
	if qs.Get("cashier") == "mine" {
		where = append(where, "p.user_id = ?")
		args = append(args, sess.UserID)
	}
	if m := qs.Get("method"); m != "" {
		where = append(where, "p.method = ?")
		args = append(args, m)
	}
	if t := strings.TrimSpace(qs.Get("q")); t != "" {
		where = append(where, "(p.number LIKE ? OR lower(p.customer_name) LIKE ?)")
		args = append(args, "%"+t+"%", "%"+strings.ToLower(t)+"%")
	}
	s.listPaged(w, r, `SELECT p.id, p.number, p.created_at, p.customer_name, p.method, p.total, u.full_name AS cashier, st.code AS station
		FROM debt_payments p JOIN users u ON u.id = p.user_id JOIN stations st ON st.id = p.station_id WHERE `+strings.Join(where, " AND ")+` ORDER BY p.created_at DESC, p.id DESC`, args...)
}

func (s *Server) debtPaymentReceipt(w http.ResponseWriter, r *http.Request) {
	rc, err := domain.DebtPaymentReceipt(r.Context(), s.DB, idParam(r, "id"))
	if err != nil {
		fail(w, err)
		return
	}
	if r.URL.Query().Get("reprint") == "1" {
		rc.Marks = append([]string{"CETAK ULANG"}, rc.Marks...)
	}
	writeJSON(w, 200, rc)
}

func (s *Server) debtorSuggest(w http.ResponseWriter, r *http.Request) {
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	if len(q) < 2 {
		writeJSON(w, 200, []any{})
		return
	}
	items, err := queryMaps(r.Context(), s.DB, `SELECT customer_name AS name, COALESCE(phone,'') AS phone, SUM(CASE WHEN status='open' THEN amount ELSE 0 END) AS open_total
		FROM customer_debts WHERE lower(customer_name) LIKE ? GROUP BY lower(trim(customer_name)), phone ORDER BY MAX(id) DESC LIMIT 6`, "%"+q+"%")
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, items)
}

func (s *Server) kasirBundle(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		writeJSON(w, 404, map[string]any{"error": "Paket tidak ditemukan"})
		return
	}
	b, err := s.bundleJSON(r, id)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"type": "bundle", "bundle": b})
}
