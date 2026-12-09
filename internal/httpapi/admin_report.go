package httpapi

import (
	"context"
	"database/sql"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"posmekar/internal/auth"
	"posmekar/internal/domain"
	"posmekar/internal/importer"
	"posmekar/internal/report"
)

func (s *Server) adminReportRoutes(r chi.Router) {
	r.With(need("report.view")).Get("/reports", s.reportKinds)
	r.With(need("report.view")).Get("/reports/{kind}", s.getReport)

	r.With(need("import.run")).Get("/import/{kind}/template", s.importTemplate)
	r.With(need("import.run")).Post("/import/{kind}/check", s.importCheck)
	r.With(need("import.run")).Post("/import/{id}/commit", s.importCommit)
	r.With(need("import.run")).Get("/import/{id}/errors.xlsx", s.importErrors)
}

// ---------- Laporan ----------

func (s *Server) reportKinds(w http.ResponseWriter, r *http.Request) {
	out := []map[string]any{}
	for _, k := range report.Kinds {
		if report.FinanceKind(k.Key) && !sessionOf(r).Can("finance.view") {
			continue
		}
		out = append(out, map[string]any{"key": k.Key, "title": k.Title, "snapshot": k.Snapshot})
	}
	writeJSON(w, 200, out)
}

func sendFile(w http.ResponseWriter, name, ctype string, data []byte) {
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"; filename*=UTF-8''`+url.PathEscape(name))
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

const xlsxType = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"

func (s *Server) getReport(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	opt := report.Options{Period: q.Get("period"), Date: q.Get("date"), From: q.Get("from"), To: q.Get("to"), Sort: q.Get("sort"), Dir: q.Get("dir"),
		Q: strings.TrimSpace(q.Get("q")), By: q.Get("by"), Method: q.Get("method"), State: q.Get("state")}
	for k, dst := range map[string]**int64{"category_id": &opt.CategoryID, "supplier_id": &opt.SupplierID, "user_id": &opt.UserID, "station_id": &opt.StationID} {
		if v := q.Get(k); v != "" {
			n, err := strconv.ParseInt(v, 10, 64)
			if err != nil {
				fail(w, domain.Bad("Filter tidak valid"))
				return
			}
			*dst = &n
		}
	}
	opt.Days, _ = strconv.Atoi(q.Get("days"))
	opt.Finance = sessionOf(r).Can("finance.view")
	if report.FinanceKind(chi.URLParam(r, "kind")) && !sessionOf(r).Can("finance.view") {
		writeJSON(w, 403, apiError{Error: "Laporan ini hanya untuk Admin (pemilik)"})
		return
	}
	rep, err := report.Build(r.Context(), s.DB, chi.URLParam(r, "kind"), opt)
	if err != nil {
		fail(w, err)
		return
	}
	switch q.Get("format") {
	case "xlsx":
		data, err := rep.XLSX()
		if err != nil {
			fail(w, err)
			return
		}
		sendFile(w, rep.FileName("xlsx"), xlsxType, data)
	case "pdf":
		data, err := rep.PDF()
		if err != nil {
			fail(w, err)
			return
		}
		sendFile(w, rep.FileName("pdf"), "application/pdf", data)
	default:
		pages := map[string]int{}
		for k, v := range q {
			if strings.HasPrefix(k, "page.") && len(v) > 0 {
				n, _ := strconv.Atoi(v[0])
				pages[k[5:]] = n
			}
		}
		per, _ := strconv.Atoi(q.Get("per_page"))
		rep.Paginate(pages, per)
		writeJSON(w, 200, rep)
	}
}

// ---------- Impor ----------

func (s *Server) importTemplate(w http.ResponseWriter, r *http.Request) {
	kind := chi.URLParam(r, "kind")
	data, err := importer.Template(kind)
	if err != nil {
		fail(w, err)
		return
	}
	sendFile(w, "Template-Impor-"+strings.ReplaceAll(importer.Specs[kind].Title, " ", "-")+".xlsx", xlsxType, data)
}

func importJSON(im *importer.Import) map[string]any {
	errs := im.Errors
	if errs == nil {
		errs = []importer.RowError{}
	}
	preview := im.Preview
	if preview == nil {
		preview = []map[string]any{}
	}
	return map[string]any{"import_id": im.ID, "kind": im.Kind, "ok_rows": im.OKRows, "creates": im.Creates, "updates": im.Updates,
		"errors": errs, "error_rows": countRows(errs), "preview": preview}
}

func countRows(errs []importer.RowError) int {
	seen := map[int]bool{}
	for _, e := range errs {
		seen[e.Row] = true
	}
	return len(seen)
}

func (s *Server) importCheck(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 11<<20)
	file, _, err := r.FormFile("file")
	if err != nil {
		fail(w, domain.Bad("Pilih file Excel (.xlsx, maksimal 10 MB)"))
		return
	}
	defer file.Close()
	im, err := importer.Check(r.Context(), s.DB, chi.URLParam(r, "kind"), file, sessionOf(r).UserID)
	if err != nil {
		fail(w, err)
		return
	}
	s.Imports.Put(im)
	writeJSON(w, 200, importJSON(im))
}

func (s *Server) importErrors(w http.ResponseWriter, r *http.Request) {
	im := s.Imports.Get(chi.URLParam(r, "id"))
	if im == nil {
		fail(w, domain.NotFound("Hasil pemeriksaan sudah kedaluwarsa. Unggah file lagi."))
		return
	}
	data, err := im.ErrorsXLSX()
	if err != nil {
		fail(w, err)
		return
	}
	sendFile(w, "Baris-Salah-Impor-"+im.Kind+".xlsx", xlsxType, data)
}

func (s *Server) importCommit(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	im := s.Imports.Get(id)
	if im == nil {
		fail(w, domain.NotFound("Hasil pemeriksaan sudah kedaluwarsa. Unggah file lagi."))
		return
	}
	sess := sessionOf(r)
	if im.UserID != sess.UserID {
		fail(w, domain.Bad("Impor ini diperiksa oleh pengguna lain"))
		return
	}
	if im.OKRows == 0 {
		fail(w, domain.Bad("Tidak ada baris yang benar untuk disimpan"))
		return
	}
	if !im.Claim() {
		fail(w, domain.Conflict("import_done", "Impor ini sudah disimpan"))
		return
	}
	out := map[string]any{"saved": im.OKRows, "creates": im.Creates, "updates": im.Updates}
	err := s.inTx(r.Context(), func(tx *sql.Tx) error {
		ctx := r.Context()
		switch data := im.Data.(type) {
		case []importer.ProductRow:
			canPrice := sess.Can("price.edit")
			for _, p := range data {
				if err := importProduct(ctx, tx, sess, p, canPrice); err != nil {
					if e, ok := domain.AsError(err); ok {
						return domain.Bad("Barang %s: %s", p.Code, e.Msg)
					}
					return err
				}
			}
		case []importer.OpeningItem:
			items := make([]domain.ReceiptItemInput, len(data))
			for i, it := range data {
				items[i] = domain.ReceiptItemInput{ProductID: it.ProductID, UnitID: it.UnitID, Qty: it.Qty, UnitPrice: it.UnitPrice, Expiry: it.Expiry}
			}
			res, err := domain.CreateReceipt(ctx, tx, domain.ReceiptInput{Kind: "opening", Note: "Impor stok awal", Items: items, UserID: sess.UserID})
			if err != nil {
				return err
			}
			// Stok awal mengisi harga beli terakhir hanya jika masih kosong (CreateReceipt sudah mengisinya).
			out["receipt_id"] = res.ReceiptID
			out["number"] = res.Number
			out["corrections"] = res.Corrections
		case []importer.MemberRow:
			for _, m := range data {
				if _, err := tx.ExecContext(ctx, `INSERT INTO members (name, phone, created_by) VALUES (?, ?, ?)`, m.Name, m.Phone, sess.UserID); err != nil {
					if isUniqueErr(err) {
						return domain.Bad("Nomor HP %s sudah terdaftar", m.Phone)
					}
					return err
				}
			}
		case []importer.SupplierRow:
			for _, sp := range data {
				var err error
				if sp.ExistingID != 0 {
					_, err = tx.ExecContext(ctx, `UPDATE suppliers SET name = ?, phone = COALESCE(?, phone), address = COALESCE(?, address), note = COALESCE(?, note), active = 1 WHERE id = ?`,
						sp.Name, nullS(sp.Phone), nullS(sp.Address), nullS(sp.Note), sp.ExistingID)
				} else {
					_, err = tx.ExecContext(ctx, `INSERT INTO suppliers (name, phone, address, note) VALUES (?, ?, ?, ?)`, sp.Name, nullS(sp.Phone), nullS(sp.Address), nullS(sp.Note))
				}
				if err != nil {
					return err
				}
			}
		default:
			return domain.Bad("Data impor tidak dikenal")
		}
		return domain.Audit(ctx, tx, sess.UserID, 0, "import."+im.Kind, "import", 0, map[string]any{"rows": im.OKRows, "creates": im.Creates, "updates": im.Updates, "error_rows": countRows(im.Errors)})
	})
	if err != nil {
		im.Release()
		fail(w, err)
		return
	}
	s.Imports.Delete(id)
	writeJSON(w, 200, out)
}

// categoryID mencari kategori menurut nama, membuatnya jika belum ada.
func categoryID(ctx context.Context, tx *sql.Tx, name string) (*int64, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, nil
	}
	var id int64
	err := tx.QueryRowContext(ctx, `SELECT id FROM categories WHERE name = ?`, name).Scan(&id)
	if err == sql.ErrNoRows {
		res, err := tx.ExecContext(ctx, `INSERT INTO categories (name) VALUES (?)`, name)
		if err != nil {
			return nil, err
		}
		id, _ = res.LastInsertId()
		return &id, nil
	}
	return &id, err
}

// loadProductReq membaca barang yang ada sebagai productReq (untuk digabung dengan isi file impor).
func loadProductReq(ctx context.Context, tx *sql.Tx, id int64) (productReq, error) {
	var p productReq
	var code, mode string
	var cat, minStock sql.NullInt64
	var refC int64
	var active bool
	err := tx.QueryRowContext(ctx, `SELECT COALESCE(code,''), name, category_id, price_mode, ref_cost_c, min_stock, active FROM products WHERE id = ?`, id).
		Scan(&code, &p.Name, &cat, &mode, &refC, &minStock, &active)
	if err != nil {
		return p, err
	}
	p.Code, p.PriceMode, p.RefCost, p.Active = code, mode, float64(refC)/100, &active
	if cat.Valid {
		v := cat.Int64
		p.CategoryID = &v
	}
	if minStock.Valid {
		v := minStock.Int64
		p.MinStock = &v
	}
	units, err := queryMaps(ctx, tx, `SELECT id, name, factor, price, member_price FROM product_units WHERE product_id = ? AND active = 1 ORDER BY factor`, id)
	if err != nil {
		return p, err
	}
	for _, u := range units {
		ur := unitReq{ID: u["id"].(int64), Name: u["name"].(string), Factor: u["factor"].(int64), Price: u["price"].(int64)}
		if mp, ok := u["member_price"].(int64); ok {
			ur.MemberPrice = &mp
		}
		bcs, err := queryMaps(ctx, tx, `SELECT code FROM barcodes WHERE unit_id = ?`, ur.ID)
		if err != nil {
			return p, err
		}
		for _, b := range bcs {
			ur.Barcodes = append(ur.Barcodes, b["code"].(string))
		}
		ws, err := queryMaps(ctx, tx, `SELECT min_qty, promo_price FROM promotions WHERE type = 'wholesale' AND active = 1 AND unit_id = ? ORDER BY min_qty`, ur.ID)
		if err != nil {
			return p, err
		}
		for _, x := range ws {
			ur.Wholesale = append(ur.Wholesale, wholesaleReq{MinQty: x["min_qty"].(int64), Price: x["promo_price"].(int64)})
		}
		p.Units = append(p.Units, ur)
	}
	return p, nil
}

func importProduct(ctx context.Context, tx *sql.Tx, sess *auth.Session, row importer.ProductRow, canPrice bool) error {
	catID, err := categoryID(ctx, tx, row.Category)
	if err != nil {
		return err
	}
	mode := "fixed"
	if row.Open {
		mode = "open"
	}
	if row.ExistingID == 0 {
		req := productReq{Code: row.Code, Name: row.Name, CategoryID: catID, PriceMode: mode, MinStock: row.MinStock, Kind: row.Kind, VatTaxable: row.VatTaxable}
		if row.RefCost != nil {
			req.RefCost = *row.RefCost
		}
		for _, u := range row.Units {
			req.Units = append(req.Units, unitReq{Name: u.Name, Factor: u.Factor, Price: u.Price, MemberPrice: u.MemberPrice, Barcodes: u.Barcodes})
		}
		_, err := SaveProductTx(ctx, tx, sess, 0, req, canPrice)
		return err
	}
	req, err := loadProductReq(ctx, tx, row.ExistingID)
	if err != nil {
		return err
	}
	req.Name = row.Name
	req.PriceMode = mode
	if row.VatTaxable != nil {
		req.VatTaxable = row.VatTaxable
	}
	if row.Kind != "" {
		req.Kind = row.Kind
	}
	if catID != nil {
		req.CategoryID = catID
	}
	if row.RefCost != nil {
		req.RefCost = *row.RefCost
	}
	if row.MinStock != nil {
		req.MinStock = row.MinStock
	}
	for _, u := range row.Units {
		found := false
		for i := range req.Units {
			ex := &req.Units[i]
			if strings.EqualFold(ex.Name, u.Name) {
				ex.Name, ex.Factor, ex.Price, ex.MemberPrice = u.Name, u.Factor, u.Price, u.MemberPrice
				for _, bc := range u.Barcodes {
					dup := false
					for _, o := range ex.Barcodes {
						if o == bc {
							dup = true
						}
					}
					if !dup {
						ex.Barcodes = append(ex.Barcodes, bc)
					}
				}
				found = true
				break
			}
		}
		if !found {
			req.Units = append(req.Units, unitReq{Name: u.Name, Factor: u.Factor, Price: u.Price, MemberPrice: u.MemberPrice, Barcodes: u.Barcodes})
		}
	}
	_, err = SaveProductTx(ctx, tx, sess, row.ExistingID, req, canPrice)
	return err
}
